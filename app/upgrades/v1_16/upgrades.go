package v1_16

import (
	"context"
	"slices"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"github.com/xpladev/xpla/app/keepers"
	"github.com/xpladev/xpla/app/upgrades"
)

const UpgradeName = "v1_16"

const legacyBankPrecompileAddress = "0x1000000000000000000000000000000000000001"

var Upgrade = upgrades.Upgrade{
	UpgradeName:          UpgradeName,
	CreateUpgradeHandler: CreateUpgradeHandler,
}

func CreateUpgradeHandler(
	mm *module.Manager,
	configurator module.Configurator,
	appKeepers *keepers.AppKeepers,
	_ codec.BinaryCodec,
) upgradetypes.UpgradeHandler {
	return func(c context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		ctx := sdk.UnwrapSDKContext(c)
		vm, err := mm.RunMigrations(ctx, configurator, fromVM)
		if err != nil {
			return nil, err
		}

		params := appKeepers.EvmKeeper.GetParams(ctx)
		addresses := params.ActiveStaticPrecompiles
		if !slices.Contains(addresses, legacyBankPrecompileAddress) {
			return vm, nil
		}

		addresses = slices.DeleteFunc(addresses, func(address string) bool {
			return address == legacyBankPrecompileAddress
		})
		if !slices.Contains(addresses, evmtypes.BankPrecompileAddress) {
			addresses = append(addresses, evmtypes.BankPrecompileAddress)
		}
		slices.Sort(addresses)
		params.ActiveStaticPrecompiles = addresses
		if err := appKeepers.EvmKeeper.SetParams(ctx, params); err != nil {
			return nil, err
		}
		return vm, nil
	}
}
