package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
	stakingkeeper "github.com/xpladev/xpla/x/staking/keeper"
	volunteertypes "github.com/xpladev/xpla/x/volunteer/types"
)

func TestStakingMsgServerAllowsOperatorAndOrdinaryOperations(t *testing.T) {
	for role, operations := range map[string][]string{
		"operator": {"undelegate", "redelegate", "cancel"},
		"ordinary": {"delegate", "undelegate", "redelegate", "cancel"},
	} {
		for _, operation := range operations {
			t.Run(role+"/"+operation, func(t *testing.T) {
				input, valAddr := delegationEntryFixture(t, true)
				input.Ctx = input.Ctx.WithBlockHeight(1)
				delegator := sdk.AccAddress(testutil.Pks[1].Address())
				wantShares := int64(20)
				if role == "operator" {
					delegator = sdk.AccAddress(valAddr)
					wantShares = 100
				} else {
					require.NoError(t, input.VolunteerKeeper.DeleteVolunteerValidator(input.Ctx, valAddr))
				}

				var msg sdk.Msg
				var dst sdk.ValAddress
				amount := sdk.NewInt64Coin(sdk.DefaultBondDenom, 10)
				switch operation {
				case "delegate":
					msg = stakingtypes.NewMsgDelegate(delegator.String(), valAddr.String(), amount)
					wantShares += 10
				case "undelegate":
					msg = stakingtypes.NewMsgUndelegate(delegator.String(), valAddr.String(), amount)
					wantShares -= 10
				case "redelegate":
					dst = sdk.ValAddress(testutil.Pks[2].Address())
					require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(dst),
						sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
					input.StakingHandler.CreateValidator(dst, testutil.Pks[2], sdkmath.NewInt(100), true)
					msg = stakingtypes.NewMsgBeginRedelegate(delegator.String(), valAddr.String(), dst.String(), amount)
					wantShares -= 10
				case "cancel":
					// Seed an existing unbonding entry through the internal keeper path.
					_, _, err := input.StakingKeeper.Undelegate(input.Ctx, delegator, valAddr, sdkmath.LegacyNewDec(10))
					require.NoError(t, err)
					msg = &stakingtypes.MsgCancelUnbondingDelegation{
						DelegatorAddress: delegator.String(), ValidatorAddress: valAddr.String(),
						Amount: sdk.NewInt64Coin(sdk.DefaultBondDenom, 5), CreationHeight: 1,
					}
					wantShares -= 5
				}

				_, err := input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)
				require.NoError(t, err)

				delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(wantShares), delegation.Shares)
				if operation == "redelegate" {
					destination, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, dst)
					require.NoError(t, err)
					require.Equal(t, sdkmath.LegacyNewDec(10), destination.Shares)
				}
				if operation == "cancel" {
					unbonding, err := input.StakingKeeper.GetUnbondingDelegation(input.Ctx, delegator, valAddr)
					require.NoError(t, err)
					require.Len(t, unbonding.Entries, 1)
					require.Equal(t, sdkmath.NewInt(5), unbonding.Entries[0].Balance)
				}
			})
		}
	}
}

func TestStakingMsgServerRejectsInvalidDelegationAddresses(t *testing.T) {
	for _, invalidDelegator := range []bool{false, true} {
		name := "validator"
		if invalidDelegator {
			name = "delegator"
		}
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, false)
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			msg := testutil.NewMsgDelegate(delegator, valAddr, sdkmath.NewInt(10))
			if invalidDelegator {
				msg.DelegatorAddress = "invalid"
			} else {
				msg.ValidatorAddress = "invalid"
			}

			_, err := stakingkeeper.NewMsgServerImpl(input.StakingKeeper).Delegate(input.Ctx, msg)

			require.ErrorIs(t, err, sdkerrors.ErrInvalidAddress)
			require.Equal(t, int64(50), input.BankKeeper.GetBalance(input.Ctx, delegator, sdk.DefaultBondDenom).Amount.Int64())
		})
	}
}

func TestStakingMsgServerPropagatesVolunteerRegistryErrors(t *testing.T) {
	input, valAddr := delegationEntryFixture(t, false)
	delegator := sdk.AccAddress(testutil.Pks[1].Address())
	store := runtime.NewKVStoreService(input.App.GetKey(volunteertypes.StoreKey)).OpenKVStore(input.Ctx)
	require.NoError(t, store.Set(volunteertypes.GetVolunteerValidatorKey(valAddr), []byte{0xff}))
	msg := testutil.NewMsgDelegate(delegator, valAddr, sdkmath.NewInt(10))

	_, err := input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)

	require.Error(t, err)
	require.NotErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	require.Equal(t, int64(50), input.BankKeeper.GetBalance(input.Ctx, delegator, sdk.DefaultBondDenom).Amount.Int64())
	_, err = input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
	require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
}

func TestVolunteerPolicyDoesNotBlockRedelegationSlashing(t *testing.T) {
	input, dst := volunteerFixture(t)
	input.Ctx = input.Ctx.WithBlockHeight(1)
	src := sdk.ValAddress(testutil.Pks[2].Address())
	stake := input.StakingKeeper.TokensFromConsensusPower(input.Ctx, 100)
	require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(src),
		sdk.NewCoins(sdk.NewCoin(sdk.DefaultBondDenom, stake))))
	input.StakingHandler.CreateValidator(src, testutil.Pks[2], stake, true)
	delegator := sdk.AccAddress(testutil.Pks[1].Address())
	require.NoError(t, input.InitAccountWithCoins(delegator,
		sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 40))))
	msg := testutil.NewMsgDelegate(delegator, src, sdkmath.NewInt(40))
	_, err := input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)
	require.NoError(t, err)
	_, err = input.StakingKeeper.ApplyAndReturnValidatorSetUpdates(input.Ctx)
	require.NoError(t, err)

	// Existing redelegations can predate the message policy.
	_, err = input.StakingKeeper.BeginRedelegation(input.Ctx, delegator, src, dst, sdkmath.LegacyNewDec(20))
	require.NoError(t, err)
	redelegation, err := input.StakingKeeper.GetRedelegation(input.Ctx, delegator, src, dst)
	require.NoError(t, err)
	source, err := input.StakingKeeper.GetValidator(input.Ctx, src)
	require.NoError(t, err)

	slashed, err := input.StakingKeeper.SlashRedelegation(input.Ctx, source, redelegation, 1, sdkmath.LegacyNewDecWithPrec(5, 1))

	require.NoError(t, err)
	require.Equal(t, sdkmath.NewInt(10), slashed)
	delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, dst)
	require.NoError(t, err)
	require.Equal(t, sdkmath.LegacyNewDec(10), delegation.Shares)
	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, dst)
	require.NoError(t, err)
}
