package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
)

func delegationEntryFixture(t *testing.T, existing bool) (testutil.TestInput, sdk.ValAddress) {
	t.Helper()
	input, valAddr := volunteerFixture(t)
	delegator := sdk.AccAddress(testutil.Pks[1].Address())
	balance := int64(50)
	if existing {
		balance = 70
	}
	require.NoError(t, input.InitAccountWithCoins(delegator, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, balance))))
	if existing {
		validator, err := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
		require.NoError(t, err)
		_, err = input.StakingKeeper.Delegate(input.Ctx, delegator, sdkmath.NewInt(20), stakingtypes.Unbonded, validator, true)
		require.NoError(t, err)
	}
	return input, valAddr
}

func TestIncomingRedelegationToVolunteerIsRejected(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, dst := delegationEntryFixture(t, existing)
			src := sdk.ValAddress(testutil.Pks[2].Address())
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(src),
				sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
			input.StakingHandler.CreateValidator(src, testutil.Pks[2], sdkmath.NewInt(100), true)
			server := stakingkeeper.NewMsgServerImpl(input.StakingKeeper.Keeper)
			_, err := server.Delegate(input.Ctx, testutil.NewMsgDelegate(delegator, src, sdkmath.NewInt(40)))
			require.NoError(t, err)
			msg := stakingtypes.NewMsgBeginRedelegate(delegator.String(), src.String(), dst.String(), sdk.NewInt64Coin(sdk.DefaultBondDenom, 10))

			_, err = input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)

			source, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, src)
			require.NoError(t, err)
			require.Equal(t, sdkmath.LegacyNewDec(40), source.Shares)
			destination, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, dst)
			if existing {
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(20), destination.Shares)
			} else {
				require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
			}
		})
	}
}

func TestCancelUnbondingCannotIncreaseVolunteerDelegation(t *testing.T) {
	input, valAddr := delegationEntryFixture(t, true)
	input.Ctx = input.Ctx.WithBlockHeight(1)
	delegator := sdk.AccAddress(testutil.Pks[1].Address())
	server := stakingkeeper.NewMsgServerImpl(input.StakingKeeper.Keeper)
	_, err := server.Undelegate(input.Ctx, stakingtypes.NewMsgUndelegate(
		delegator.String(), valAddr.String(), sdk.NewInt64Coin(sdk.DefaultBondDenom, 10)))
	require.NoError(t, err)
	beforeUnbonding, err := input.StakingKeeper.GetUnbondingDelegation(input.Ctx, delegator, valAddr)
	require.NoError(t, err)
	require.Len(t, beforeUnbonding.Entries, 1)
	require.Equal(t, sdkmath.NewInt(10), beforeUnbonding.Entries[0].Balance)

	msg := &stakingtypes.MsgCancelUnbondingDelegation{
		DelegatorAddress: delegator.String(), ValidatorAddress: valAddr.String(),
		Amount: sdk.NewInt64Coin(sdk.DefaultBondDenom, 5), CreationHeight: 1,
	}
	_, err = input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)

	delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
	require.NoError(t, err)
	require.Equal(t, sdkmath.LegacyNewDec(10), delegation.Shares)
	afterUnbonding, err := input.StakingKeeper.GetUnbondingDelegation(input.Ctx, delegator, valAddr)
	require.NoError(t, err)
	require.Len(t, afterUnbonding.Entries, 1)
	require.Equal(t, beforeUnbonding, afterUnbonding)
}
