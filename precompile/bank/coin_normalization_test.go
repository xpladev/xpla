package bank_test

import (
	"encoding/binary"
	"math/big"
	"testing"

	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/evm/x/vm/statedb"
	vmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	pbank "github.com/xpladev/xpla/precompile/bank"
	"github.com/xpladev/xpla/precompile/util"
	"github.com/xpladev/xpla/tests/integration/testutil"
	xplatypes "github.com/xpladev/xpla/types"
)

// Exercise coin normalization through CALL, the native wrapper and the real
// bank keeper. The outer bytecode catches failures and returns normally.
func TestBankCoinNormalizationThroughEVM(t *testing.T) {
	for _, tc := range []struct {
		name   string
		coins  []util.Coin
		reason string
		sent   int64
	}{
		{"invalid denom", []util.Coin{{Denom: "!", Amount: big.NewInt(1)}}, "invalid denom", 0},
		{"duplicate denom", []util.Coin{{Denom: "axpla", Amount: big.NewInt(1)}, {Denom: "axpla", Amount: big.NewInt(2)}}, "", 3},
		{"duplicate zero denom", []util.Coin{{Denom: "axpla", Amount: big.NewInt(0)}, {Denom: "axpla", Amount: big.NewInt(2)}}, "", 2},
		{"empty amount", []util.Coin{}, "invalid coins", 0},
		{"zero amount", []util.Coin{{Denom: "axpla", Amount: big.NewInt(0)}}, "invalid coins", 0},
		{"duplicate amount overflow", []util.Coin{
			{Denom: "axpla", Amount: new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))},
			{Denom: "axpla", Amount: big.NewInt(1)},
		}, "overflow", 0},
		{"maximum uint256 reaches balance check", []util.Coin{{
			Denom:  "axpla",
			Amount: new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)),
		}}, "insufficient funds", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := testutil.CreateTestInput(t)
			sender := common.HexToAddress("0x1234")
			outer := common.HexToAddress("0x9999")
			recipient := common.HexToAddress("0x5678")
			funds := sdk.NewCoins(sdk.NewInt64Coin(xplatypes.DefaultDenom, 100))
			require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(outer.Bytes()), funds))
			supply := input.BankKeeper.GetSupply(input.Ctx, xplatypes.DefaultDenom)
			const childGas, outerGas = uint64(1_000_000), uint64(2_000_000)
			ctx := input.Ctx.WithGasMeter(storetypes.NewGasMeter(outerGas)).WithEventManager(sdk.NewEventManager())
			db := statedb.New(ctx, input.App.EvmKeeper, statedb.NewEmptyTxConfig())
			p := pbank.NewPrecompiledBank(input.BankKeeper)
			data, err := pbank.ABI.Pack("send", outer, recipient, tc.coins)
			require.NoError(t, err)

			var childErr error
			var childOutput []byte
			var childGasUsed uint64
			childDepth := -1
			tracer := &tracing.Hooks{
				OnEnter: func(depth int, _ byte, _, to common.Address, _ []byte, _ uint64, _ *big.Int) {
					if to == pbank.Address {
						childDepth = depth
					}
				},
				OnExit: func(depth int, output []byte, gasUsed uint64, err error, _ bool) {
					if depth == childDepth {
						childErr, childOutput, childGasUsed = err, output, gasUsed
						childDepth = -1
					}
				},
			}
			evm := vm.NewEVM(vm.BlockContext{
				BlockNumber: big.NewInt(1),
				Time:        1,
				Difficulty:  new(big.Int),
				BaseFee:     new(big.Int),
				GasLimit:    outerGas,
				CanTransfer: func(vm.StateDB, common.Address, *uint256.Int) bool { return true },
				Transfer:    func(vm.StateDB, common.Address, common.Address, *uint256.Int) {},
			}, db, vmtypes.GetEthChainConfig(), vm.Config{Tracer: tracer})
			evm.Origin = sender
			evm.SetPrecompiles(vm.PrecompiledContracts{pbank.Address: p})
			// Copy calldata, CALL the bank, save its success flag in memory,
			// then SSTORE a continuation marker and return the success flag.
			code := []byte{
				byte(vm.CALLDATASIZE), byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.CALLDATACOPY),
				byte(vm.PUSH1), 0, byte(vm.PUSH1), 0,
				byte(vm.CALLDATASIZE), byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.PUSH20),
			}
			code = append(code, pbank.Address.Bytes()...)
			var gasBytes [8]byte
			binary.BigEndian.PutUint64(gasBytes[:], childGas)
			code = append(code, byte(vm.PUSH8))
			code = append(code, gasBytes[:]...)
			code = append(code,
				byte(vm.CALL), byte(vm.PUSH1), 0, byte(vm.MSTORE),
				byte(vm.PUSH1), 1, byte(vm.PUSH1), 0, byte(vm.SSTORE),
				byte(vm.PUSH1), 32, byte(vm.PUSH1), 0, byte(vm.RETURN),
			)
			db.SetCode(outer, code)

			var ret []byte
			var left uint64
			require.NotPanics(t, func() {
				ret, left, err = evm.Call(sender, outer, data, outerGas, uint256.NewInt(0))
			})

			require.NoError(t, err)
			require.Len(t, ret, 32)
			if tc.reason == "" {
				require.Equal(t, big.NewInt(1), new(big.Int).SetBytes(ret))
				require.NoError(t, childErr)
				require.Len(t, db.Logs(), 1)
			} else {
				require.Zero(t, new(big.Int).SetBytes(ret).Sign(), "the outer contract must observe CALL failure and continue")
				require.ErrorIs(t, childErr, vm.ErrExecutionReverted)
				reason, err := abi.UnpackRevert(childOutput)
				require.NoError(t, err)
				require.Contains(t, reason, tc.reason)
				require.Empty(t, db.Logs())
			}
			require.GreaterOrEqual(t, childGasUsed, p.RequiredGas(data))
			require.Less(t, childGasUsed, childGas, "the child call must return unused gas")
			require.Greater(t, left, outerGas-childGas, "the outer frame must recover unused child gas")
			require.Less(t, left, outerGas)
			require.Equal(t, common.BigToHash(big.NewInt(1)), db.GetState(outer, common.Hash{}),
				"the outer contract must persist a state change after the child call")
			cacheCtx, err := db.GetCacheContext()
			require.NoError(t, err)
			require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(xplatypes.DefaultDenom, 100-tc.sent)),
				input.BankKeeper.GetAllBalances(cacheCtx, sdk.AccAddress(outer.Bytes())))
			require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(xplatypes.DefaultDenom, tc.sent)),
				input.BankKeeper.GetAllBalances(cacheCtx, sdk.AccAddress(recipient.Bytes())))
			require.Equal(t, supply, input.BankKeeper.GetSupply(cacheCtx, xplatypes.DefaultDenom))
		})
	}
}
