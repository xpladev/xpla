package keeper_test

import (
	"context"
	"errors"
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer"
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

func seedCommission(t *testing.T, input testutil.TestInput, valAddr sdk.ValAddress) {
	t.Helper()
	coins := sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 17))
	rewards := sdk.NewDecCoinsFromCoins(coins...)
	require.NoError(t, input.BankKeeper.MintCoins(input.Ctx, minttypes.ModuleName, coins))
	require.NoError(t, input.BankKeeper.SendCoinsFromModuleToModule(input.Ctx, minttypes.ModuleName, distrtypes.ModuleName, coins))
	require.NoError(t, input.DistrKeeper.SetValidatorAccumulatedCommission(input.Ctx, valAddr,
		distrtypes.ValidatorAccumulatedCommission{Commission: rewards}))
	require.NoError(t, input.DistrKeeper.SetValidatorOutstandingRewards(input.Ctx, valAddr,
		distrtypes.ValidatorOutstandingRewards{Rewards: rewards}))
}

func TestCommissionUsesWithdrawRecipient(t *testing.T) {
	for _, balance := range []int64{0, 31} {
		t.Run(sdkmath.NewInt(balance).String(), func(t *testing.T) {
			input, valAddr := volunteerFixture(t)
			operator := sdk.AccAddress(valAddr)
			recipient := sdk.AccAddress(testutil.Pks[1].Address())
			if balance != 0 {
				require.NoError(t, input.InitAccountWithCoins(operator, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, balance))))
			}
			require.NoError(t, input.DistrKeeper.SetWithdrawAddr(input.Ctx, operator, recipient))
			seedCommission(t, input, valAddr)

			require.NoError(t, input.VolunteerKeeper.VolunteerValidatorCommissionProcess(input.Ctx))

			require.Equal(t, balance, input.BankKeeper.GetBalance(input.Ctx, operator, sdk.DefaultBondDenom).Amount.Int64())
			require.True(t, input.BankKeeper.GetBalance(input.Ctx, recipient, sdk.DefaultBondDenom).IsZero())
			pool, err := input.DistrKeeper.FeePool.Get(input.Ctx)
			require.NoError(t, err)
			require.Equal(t, sdkmath.LegacyNewDec(17), pool.CommunityPool.AmountOf(sdk.DefaultBondDenom))
		})
	}
}

var errSettlement = errors.New("settlement write failed")

type failingSettlement struct {
	types.DistributionKeeper
}

func (failingSettlement) FundCommunityPool(context.Context, sdk.Coins, sdk.AccAddress) error {
	return errSettlement
}

func TestCommissionSettlementFailurePropagatesFromBeginBlock(t *testing.T) {
	input, valAddr := volunteerFixture(t)
	seedCommission(t, input, valAddr)
	k := keeper.NewKeeper(runtime.NewKVStoreService(input.App.GetKey(types.StoreKey)), input.App.AppCodec(),
		input.StakingKeeper, failingSettlement{input.DistrKeeper}, input.VolunteerKeeper.GetAuthority())

	require.ErrorIs(t, volunteer.BeginBlocker(input.Ctx, k), errSettlement)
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
