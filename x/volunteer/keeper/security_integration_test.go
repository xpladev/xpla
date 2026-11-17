package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer/types"
)

func volunteerFixture(t *testing.T) (testutil.TestInput, sdk.ValAddress) {
	t.Helper()
	input := testutil.CreateTestInput(t)
	valAddr := sdk.ValAddress(testutil.Pks[0].Address())
	require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(valAddr),
		sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
	input.StakingHandler.CreateValidator(valAddr, testutil.Pks[0], sdkmath.NewInt(100), true)
	require.NoError(t, input.VolunteerKeeper.SetVolunteerValidator(input.Ctx, valAddr, types.NewVolunteerValidator(valAddr, 0)))
	return input, valAddr
}
