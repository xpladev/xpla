package reward_test

import (
	"errors"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/x/reward"
	"github.com/xpladev/xpla/x/reward/types"
)

func TestBeginBlockerUsesWithdrawRecipient(t *testing.T) {
	for _, originalBalance := range []int64{0, 999} {
		t.Run(sdkmath.NewInt(originalBalance).String(), func(t *testing.T) {
			f := newRewardFixture(t)
			originalFunds := sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, originalBalance), sdk.NewInt64Coin(rewardIBCDenom, originalBalance))
			if !originalFunds.IsZero() {
				require.NoError(t, f.InitAccountWithCoins(f.delegator, originalFunds))
			}
			require.NoError(t, f.InitAccountWithCoins(f.recipient, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 17))))
			require.NoError(t, reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, f.DistrKeeper))
			require.Equal(t, originalFunds, f.BankKeeper.GetAllBalances(f.Ctx, f.delegator))
			require.Equal(t, "17stake", f.BankKeeper.GetAllBalances(f.Ctx, f.recipient).String())
			require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 20), sdk.NewInt64Coin(rewardIBCDenom, 1)), f.BankKeeper.GetAllBalances(f.Ctx, f.reserve))
			require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 936), sdk.NewInt64Coin(rewardIBCDenom, 902)), f.RewardKeeper.PoolBalances(f.Ctx))
			feeCollector := f.AccountKeeper.GetModuleAddress(authtypes.FeeCollectorName)
			require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 104), sdk.NewInt64Coin(rewardIBCDenom, 100)), f.BankKeeper.GetAllBalances(f.Ctx, feeCollector))
			pool, err := f.DistrKeeper.FeePool.Get(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, sdk.NewDecCoinsFromCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 142), sdk.NewInt64Coin(rewardIBCDenom, 11)), pool.CommunityPool)
			require.NotEmpty(t, f.Ctx.EventManager().Events())
		})
	}
}

func TestBeginBlockerReserveFailureRollsBack(t *testing.T) {
	storageErr := errors.New("injected storage failure")
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"external insufficient funds", sdkerrors.ErrInsufficientFunds, true},
		{"storage error", storageErr, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRewardFixture(t)
			// Use the original withdraw address here to reach the reserve-send
			// bug independently of the recipient bug.
			require.NoError(t, f.DistrKeeper.SetWithdrawAddr(f.Ctx, f.delegator, f.delegator))
			f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
			before := f.state(t)
			bank := failingRewardBank{BankKeeper: f.BankKeeper, err: tc.err}
			err := reward.BeginBlocker(f.Ctx, f.RewardKeeper, bank, f.StakingKeeper, f.DistrKeeper)
			if tc.retry {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.err)
			}
			require.Equal(t, before, f.state(t), "withdrawals, split, payout, outstanding and events must all roll back")
			require.NoError(t, reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, f.DistrKeeper))
			require.Equal(t, sdkmath.NewInt(20), f.BankKeeper.GetBalance(f.Ctx, f.reserve, sdk.DefaultBondDenom).Amount)
		})
	}
}

func TestBeginBlockerDisabledPreservesPool(t *testing.T) {
	f := newRewardFixture(t)
	require.NoError(t, f.RewardKeeper.SetParams(f.Ctx, types.DefaultParams()))
	before := f.state(t)
	require.NoError(t, reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, f.DistrKeeper))
	require.Equal(t, before, f.state(t))
}

func TestBeginBlockerPreservesRateMath(t *testing.T) {
	f := newRewardFixture(t)
	params, err := f.RewardKeeper.GetParams(f.Ctx)
	require.NoError(t, err)
	params.CommunityPoolRate = sdkmath.LegacyNewDecWithPrec(20, 2)
	require.NoError(t, f.RewardKeeper.SetParams(f.Ctx, params))
	require.NoError(t, reward.BeginBlocker(f.Ctx, f.RewardKeeper, f.BankKeeper, f.StakingKeeper, f.DistrKeeper))
	require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 10)), f.BankKeeper.GetAllBalances(f.Ctx, f.reserve))
	pool, err := f.DistrKeeper.FeePool.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, sdk.NewDecCoinsFromCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 172), sdk.NewInt64Coin(rewardIBCDenom, 13)), pool.CommunityPool)
}
