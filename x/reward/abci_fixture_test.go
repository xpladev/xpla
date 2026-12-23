package reward_test

import (
	"context"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	disttypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/reward/types"
)

const rewardIBCDenom = "ibc/0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"

type rewardFixture struct {
	testutil.TestInput
	delegator  sdk.AccAddress
	recipient  sdk.AccAddress
	reserve    sdk.AccAddress
	validators []sdk.ValAddress
}

func newRewardFixture(t *testing.T) rewardFixture {
	t.Helper()
	input := testutil.CreateTestInput(t)
	input.StakingHandler.Commission = stakingtypes.NewCommissionRates(
		sdkmath.LegacyZeroDec(), sdkmath.LegacyOneDec(), sdkmath.LegacyOneDec())
	f := rewardFixture{
		TestInput: input,
		delegator: sdk.AccAddress(testutil.Pks[testutil.ValidatorSettlementIndex].Address()),
		recipient: sdk.AccAddress(testutil.Pks[testutil.TempIndex].Address()),
		reserve:   sdk.AccAddress(testutil.Pks[testutil.ReserveIndex].Address()),
	}
	require.NoError(t, f.InitAccountWithCoins(f.delegator, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 200))))
	for i := 0; i < 2; i++ {
		addr := sdk.AccAddress(testutil.Pks[i].Address())
		val := sdk.ValAddress(addr)
		require.NoError(t, f.InitAccountWithCoins(addr, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
		f.StakingHandler.CreateValidator(val, testutil.Pks[i], sdkmath.NewInt(100), true)
		f.StakingHandler.Delegate(f.delegator, val, sdkmath.NewInt(100))
		f.validators = append(f.validators, val)
	}
	params := types.DefaultParams()
	params.RewardDistributeAccount = f.delegator.String()
	params.ReserveAccount = f.reserve.String()
	params.CommunityPoolRate = sdkmath.LegacyNewDecWithPrec(70, 2)
	params.ReserveRate = sdkmath.LegacyNewDecWithPrec(10, 2)
	require.NoError(t, f.RewardKeeper.SetParams(f.Ctx, params))
	require.NoError(t, f.DistrKeeper.SetWithdrawAddr(f.Ctx, f.delegator, f.recipient))
	mp, err := f.App.MintKeeper.Params.Get(f.Ctx)
	require.NoError(t, err)
	mp.BlocksPerYear = 10
	require.NoError(t, f.App.MintKeeper.Params.Set(f.Ctx, mp))
	// Each validator has equal self and delegator shares, so each withdrawal
	// receives exactly 101 stake and 7 IBC tokens.
	allocation := sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 202), sdk.NewInt64Coin(rewardIBCDenom, 14))
	for _, valAddr := range f.validators {
		require.NoError(t, f.BankKeeper.MintCoins(f.Ctx, minttypes.ModuleName, allocation))
		require.NoError(t, f.BankKeeper.SendCoinsFromModuleToModule(f.Ctx, minttypes.ModuleName, disttypes.ModuleName, allocation))
		val, err := f.StakingKeeper.GetValidator(f.Ctx, valAddr)
		require.NoError(t, err)
		require.NoError(t, f.DistrKeeper.AllocateTokensToValidator(f.Ctx, val, sdk.NewDecCoinsFromCoins(allocation...)))
	}
	pool := sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 1000), sdk.NewInt64Coin(rewardIBCDenom, 1000))
	require.NoError(t, f.BankKeeper.MintCoins(f.Ctx, minttypes.ModuleName, pool))
	require.NoError(t, f.BankKeeper.SendCoinsFromModuleToModule(f.Ctx, minttypes.ModuleName, types.ModuleName, pool))
	f.Ctx = f.Ctx.WithBlockHeight(f.Ctx.BlockHeight() + 1).WithEventManager(sdk.NewEventManager())
	return f
}

type failingRewardBank struct {
	types.BankKeeper
	err error
}

func (b failingRewardBank) SendCoins(ctx context.Context, from, to sdk.AccAddress, coins sdk.Coins) error {
	// Fail after a real balance change and event, to prove the enclosing cache
	// discards both even when a payment implementation partially writes.
	if err := b.BankKeeper.SendCoins(ctx, from, to, coins); err != nil {
		return err
	}
	return b.err
}

type rewardState struct {
	balances    map[string]string
	outstanding []disttypes.ValidatorOutstandingRewards
	current     []disttypes.ValidatorCurrentRewards
	starting    []disttypes.DelegatorStartingInfo
	feePool     disttypes.FeePool
	events      sdk.Events
}

func (f rewardFixture) state(t *testing.T) rewardState {
	t.Helper()
	s := rewardState{balances: map[string]string{}, events: append(sdk.Events{}, f.Ctx.EventManager().Events()...)}
	for _, addr := range []sdk.AccAddress{
		f.delegator, f.recipient, f.reserve,
		f.AccountKeeper.GetModuleAddress(types.ModuleName),
		f.AccountKeeper.GetModuleAddress(disttypes.ModuleName),
		f.AccountKeeper.GetModuleAddress(authtypes.FeeCollectorName),
	} {
		s.balances[addr.String()] = f.BankKeeper.GetAllBalances(f.Ctx, addr).String()
	}
	for _, val := range f.validators {
		outstanding, err := f.DistrKeeper.GetValidatorOutstandingRewards(f.Ctx, val)
		require.NoError(t, err)
		current, err := f.DistrKeeper.GetValidatorCurrentRewards(f.Ctx, val)
		require.NoError(t, err)
		starting, err := f.DistrKeeper.GetDelegatorStartingInfo(f.Ctx, val, f.delegator)
		require.NoError(t, err)
		s.outstanding = append(s.outstanding, outstanding)
		s.current = append(s.current, current)
		s.starting = append(s.starting, starting)
	}
	var err error
	s.feePool, err = f.DistrKeeper.FeePool.Get(f.Ctx)
	require.NoError(t, err)
	return s
}
