package keeper_test

import (
	"math/big"
	"testing"

	sdkmath "cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	wasmkeeper "github.com/CosmWasm/wasmd/x/wasm/keeper"
	wasmvmtypes "github.com/CosmWasm/wasmvm/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	stakingprecompile "github.com/cosmos/evm/precompiles/staking"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
)

func TestWasmStakingDispatchRejectsVolunteerDelegation(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, existing)
			contractAddr := sdk.AccAddress(testutil.Pks[1].Address())
			handler := wasmkeeper.NewSDKMessageHandler(input.App.AppCodec(), input.App.MsgServiceRouter(),
				wasmkeeper.DefaultEncoders(input.App.AppCodec(), nil))

			_, _, _, err := handler.DispatchMsg(input.Ctx, contractAddr, "", wasmvmtypes.CosmosMsg{
				Staking: &wasmvmtypes.StakingMsg{Delegate: &wasmvmtypes.DelegateMsg{
					Validator: valAddr.String(), Amount: wasmvmtypes.Coin{Denom: sdk.DefaultBondDenom, Amount: "10"},
				}},
			})
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)

			require.Equal(t, int64(50), input.BankKeeper.GetBalance(input.Ctx, contractAddr, sdk.DefaultBondDenom).Amount.Int64())
			delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, contractAddr, valAddr)
			if existing {
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(20), delegation.Shares)
			} else {
				require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
			}
		})
	}
}

func TestProductionEVMStakingPrecompileEnforcesVolunteerDelegationPolicy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
		operator bool
		ordinary bool
	}{
		{name: "initial"},
		{name: "additional", existing: true},
		{name: "operator", operator: true},
		{name: "ordinary", ordinary: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, tc.existing)
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			if tc.operator {
				delegator = sdk.AccAddress(valAddr)
				require.NoError(t, input.InitAccountWithCoins(delegator,
					sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 50))))
			}
			if tc.ordinary {
				require.NoError(t, input.VolunteerKeeper.DeleteVolunteerValidator(input.Ctx, valAddr))
			}
			caller := common.BytesToAddress(delegator)
			const budget = uint64(2_000_000)
			ctx := input.Ctx.WithGasMeter(storetypes.NewGasMeter(budget)).WithEventManager(sdk.NewEventManager())
			params := input.App.EvmKeeper.GetParams(ctx)
			params.ActiveStaticPrecompiles = append(params.ActiveStaticPrecompiles, evmtypes.StakingPrecompileAddress)
			p, found, err := input.App.EvmKeeper.GetStaticPrecompileInstance(&params, common.HexToAddress(evmtypes.StakingPrecompileAddress))
			require.NoError(t, err)
			require.True(t, found)
			db := statedb.New(ctx, input.App.EvmKeeper, statedb.NewEmptyTxConfig())
			evm := vm.NewEVM(vm.BlockContext{BlockNumber: big.NewInt(1)}, db, evmtypes.GetEthChainConfig(), vm.Config{})
			evm.Origin = caller
			contract := vm.NewContract(caller, common.HexToAddress(evmtypes.StakingPrecompileAddress), uint256.NewInt(0), budget, nil)
			contract.Input, err = stakingprecompile.ABI.Pack("delegate", caller, valAddr.String(), big.NewInt(10))
			require.NoError(t, err)

			result, err := p.Run(evm, contract, false)

			allowed := tc.operator || tc.ordinary
			if allowed {
				require.NoError(t, err)
				output, err := stakingprecompile.ABI.Unpack("delegate", result)
				require.NoError(t, err)
				require.Len(t, output, 1)
				require.Equal(t, true, output[0])
			} else {
				require.ErrorIs(t, err, vm.ErrExecutionReverted)
				reason, err := abi.UnpackRevert(result)
				require.NoError(t, err)
				require.Contains(t, reason, "cannot delegate to volunteer validator")
				require.Empty(t, db.Logs())
			}
			require.NoError(t, db.Commit())
			wantBalance := int64(50)
			if allowed {
				wantBalance = 40
			}
			require.Equal(t, wantBalance, input.BankKeeper.GetBalance(input.Ctx, delegator, sdk.DefaultBondDenom).Amount.Int64())
			delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
			switch {
			case tc.operator:
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(110), delegation.Shares)
			case tc.ordinary:
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(10), delegation.Shares)
			case tc.existing:
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(20), delegation.Shares)
			default:
				require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
			}
		})
	}
}
