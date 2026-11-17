package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer/keeper"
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

func TestUnregisterPreservesThirdPartyDelegation(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, existing)
			thirdParty := sdk.AccAddress(testutil.Pks[1].Address())
			validator, err := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
			require.NoError(t, err)
			_, err = input.StakingKeeper.Delegate(input.Ctx, thirdParty, sdkmath.NewInt(40), stakingtypes.Unbonded, validator, true)
			require.NoError(t, err)

			_, err = keeper.NewMsgServerImpl(input.VolunteerKeeper).UnregisterVolunteerValidator(input.Ctx,
				&types.MsgUnregisterVolunteerValidator{Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String()})
			require.NoError(t, err)

			after, err := input.StakingKeeper.GetDelegation(input.Ctx, thirdParty, valAddr)
			require.NoError(t, err)
			wantShares := int64(40)
			if existing {
				wantShares = 60
			}
			require.Equal(t, sdkmath.LegacyNewDec(wantShares), after.Shares)
			_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
			require.EqualError(t, err, "no volunteer validator found")
			_, err = input.StakingKeeper.GetDelegation(input.Ctx, sdk.AccAddress(valAddr), valAddr)
			require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
		})
	}
}

func TestUnregisterDeletesMissingValidatorRecord(t *testing.T) {
	input := testutil.CreateTestInput(t)
	valAddr := sdk.ValAddress(testutil.Pks[0].Address())
	require.NoError(t, input.VolunteerKeeper.SetVolunteerValidator(input.Ctx, valAddr, types.NewVolunteerValidator(valAddr, 0)))

	_, err := keeper.NewMsgServerImpl(input.VolunteerKeeper).UnregisterVolunteerValidator(input.Ctx,
		&types.MsgUnregisterVolunteerValidator{Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String()})
	require.NoError(t, err)

	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.Error(t, err)
}

func TestValidatorRemovalAndRecreationCannotResurrectVolunteer(t *testing.T) {
	input, valAddr := volunteerFixture(t)
	_, _, err := input.StakingKeeper.Undelegate(input.Ctx, sdk.AccAddress(valAddr), valAddr, sdkmath.LegacyNewDec(100))
	require.NoError(t, err)
	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.Error(t, err)

	require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(valAddr), sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
	input.StakingHandler.CreateValidator(valAddr, testutil.Pks[0], sdkmath.NewInt(100), true)
	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.Error(t, err)
}
