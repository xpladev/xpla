package ics20

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	cmn "github.com/cosmos/evm/precompiles/common"
	ics20precompile "github.com/cosmos/evm/precompiles/ics20"
	"github.com/ethereum/go-ethereum/core/vm"

	pcommon "github.com/xpladev/xpla/precompile/common"
)

// Precompile preserves gas charges when a native ICS20 action fails.
type Precompile struct {
	*ics20precompile.Precompile
}

// NewPrecompile creates an ICS20 precompile with failed execution gas settlement.
func NewPrecompile(
	bankKeeper cmn.BankKeeper,
	stakingKeeper cmn.StakingKeeper,
	transferKeeper cmn.TransferKeeper,
	channelKeeper cmn.ChannelKeeper,
	erc20Keeper cmn.ERC20Keeper,
) Precompile {
	return Precompile{
		Precompile: ics20precompile.NewPrecompile(bankKeeper, stakingKeeper, transferKeeper, channelKeeper, erc20Keeper),
	}
}

func (p Precompile) Run(evm *vm.EVM, contract *vm.Contract, readonly bool) ([]byte, error) {
	return p.RunNativeAction(evm, contract, func(ctx sdk.Context) ([]byte, error) {
		initialGas := ctx.GasMeter().GasConsumed()
		bz, err := p.Execute(ctx, evm.StateDB, contract, readonly)
		if err != nil {
			pcommon.ChargeFailedExecutionGas(contract, ctx.GasMeter().GasConsumed()-initialGas)
		}
		return bz, err
	})
}
