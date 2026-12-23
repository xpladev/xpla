package v1_16_test

import (
	"testing"
	"time"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	xplaapp "github.com/xpladev/xpla/app"
	apphelpers "github.com/xpladev/xpla/app/helpers"
	"github.com/xpladev/xpla/app/upgrades/v1_16"
	"github.com/xpladev/xpla/precompile/wasm"
)

func TestApplyUpgradeMigratesActiveBankAddress(t *testing.T) {
	originalHome := xplaapp.DefaultNodeHome
	xplaapp.DefaultNodeHome = t.TempDir()
	t.Cleanup(func() { xplaapp.DefaultNodeHome = originalHome })

	app := apphelpers.Setup(t, "v1-16-upgrade")
	_, err := app.Commit()
	require.NoError(t, err)

	const upgradeHeight int64 = 100
	const oldBankAddress = "0x1000000000000000000000000000000000000001"
	ctx := app.NewUncachedContext(false, tmproto.Header{
		Height: upgradeHeight,
		Time:   time.Unix(upgradeHeight, 0).UTC(),
	})

	params := app.EvmKeeper.GetParams(ctx)
	params.ActiveStaticPrecompiles = []string{
		evmtypes.StakingPrecompileAddress,
		oldBankAddress,
		wasm.Address.Hex(),
	}
	require.NoError(t, app.EvmKeeper.SetParams(ctx, params))
	require.True(t, app.UpgradeKeeper.HasHandler(v1_16.UpgradeName))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{
		Name:   v1_16.UpgradeName,
		Height: upgradeHeight,
	}))

	params.ActiveStaticPrecompiles = []string{
		evmtypes.StakingPrecompileAddress,
		evmtypes.BankPrecompileAddress,
		wasm.Address.Hex(),
	}
	actual := app.EvmKeeper.GetParams(ctx)
	require.Equal(t, params, actual)
	_, found, err := app.EvmKeeper.GetStaticPrecompileInstance(&actual, common.HexToAddress(evmtypes.BankPrecompileAddress))
	require.NoError(t, err)
	require.True(t, found)
	_, found, err = app.EvmKeeper.GetStaticPrecompileInstance(&actual, common.HexToAddress(oldBankAddress))
	require.NoError(t, err)
	require.False(t, found)
}
