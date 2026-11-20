package reward_test

import (
	"context"
	"errors"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/x/reward"
	"github.com/xpladev/xpla/x/reward/types"
)

type failingRewardDistribution struct {
	types.DistributionKeeper
	withdrawErr  error
	communityErr error
	addressErr   error
}

func (d failingRewardDistribution) GetDelegatorWithdrawAddr(ctx context.Context, delegator sdk.AccAddress) (sdk.AccAddress, error) {
	if d.addressErr != nil {
		return nil, d.addressErr
	}
	return d.DistributionKeeper.GetDelegatorWithdrawAddr(ctx, delegator)
}

func (d failingRewardDistribution) WithdrawDelegationRewards(ctx context.Context, delegator sdk.AccAddress, val sdk.ValAddress) (sdk.Coins, error) {
	coins, err := d.DistributionKeeper.WithdrawDelegationRewards(ctx, delegator, val)
	if err != nil {
		return nil, err
	}
	if d.withdrawErr != nil {
		return nil, d.withdrawErr
	}
	return coins, nil
}

func (d failingRewardDistribution) FundCommunityPool(ctx context.Context, coins sdk.Coins, sender sdk.AccAddress) error {
	if err := d.DistributionKeeper.FundCommunityPool(ctx, coins, sender); err != nil {
		return err
	}
	return d.communityErr
}

type failingRewardStaking struct {
	types.StakingKeeper
	err error
}

func (s failingRewardStaking) IterateDelegations(ctx context.Context, delegator sdk.AccAddress, fn func(int64, stakingtypes.DelegationI) bool) error {
	if err := s.StakingKeeper.IterateDelegations(ctx, delegator, fn); err != nil {
		return err
	}
	return s.err
}

func TestBeginBlockerPropagatesInternalFailuresAndRollsBack(t *testing.T) {
	internalErr := errors.New("injected invariant or storage error")
	for _, stage := range []string{"withdraw address", "withdrawal", "withdrawal insufficient funds", "community", "iteration"} {
		t.Run(stage, func(t *testing.T) {
			f := newRewardFixture(t)
			before := f.state(t)
			distribution := failingRewardDistribution{DistributionKeeper: f.DistrKeeper}
			staking := failingRewardStaking{StakingKeeper: f.StakingKeeper}
			want := internalErr
			switch stage {
			case "withdraw address":
				distribution.addressErr = internalErr
			case "withdrawal":
				distribution.withdrawErr = internalErr
			case "withdrawal insufficient funds":
				distribution.withdrawErr = sdkerrors.ErrInsufficientFunds
				want = sdkerrors.ErrInsufficientFunds
			case "community":
				distribution.communityErr = internalErr
			case "iteration":
				staking.err = internalErr
			}
			err := reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, staking, distribution)
			require.ErrorIs(t, err, want)
			require.Equal(t, before, f.state(t))
		})
	}
}

func TestBeginBlockerDefersOnlyKnownCommunityPaymentRejections(t *testing.T) {
	for _, paymentErr := range []error{sdkerrors.ErrInsufficientFunds, sdkerrors.ErrUnauthorized, banktypes.ErrSendDisabled} {
		t.Run(paymentErr.Error(), func(t *testing.T) {
			f := newRewardFixture(t)
			before := f.state(t)
			distribution := failingRewardDistribution{DistributionKeeper: f.DistrKeeper, communityErr: paymentErr}
			require.NoError(t, reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, distribution))
			require.Equal(t, before, f.state(t))
		})
	}
}

func TestBeginBlockerRejectsInvalidLegacyParamsWithoutPanic(t *testing.T) {
	for _, field := range []string{"reward", "reserve"} {
		t.Run(field, func(t *testing.T) {
			f := newRewardFixture(t)
			params, err := f.RewardKeeper.GetParams(f.Ctx)
			require.NoError(t, err)
			wantError := "reserve account:"
			if field == "reward" {
				params.RewardDistributeAccount = "invalid"
				wantError = "reward distribute account:"
			} else {
				params.ReserveAccount = "invalid"
			}
			f.Ctx.KVStore(f.App.GetKey(types.StoreKey)).Set(types.ParamsKey, f.App.AppCodec().MustMarshal(&params))
			before := f.state(t)
			require.NotPanics(t, func() {
				err = reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, f.DistrKeeper)
			})
			require.ErrorContains(t, err, wantError)
			require.Equal(t, before, f.state(t))
		})
	}
}
