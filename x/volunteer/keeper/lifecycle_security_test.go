package keeper_test

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer/keeper"
	"github.com/xpladev/xpla/x/volunteer/types"
)

func TestUnregisterWithoutOperatorDelegationPreservesOthers(t *testing.T) {
	input, valAddr := volunteerFixture(t)
	thirdParty := sdk.AccAddress(testutil.Pks[1].Address())
	require.NoError(t, input.InitAccountWithCoins(thirdParty, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 40))))
	validator, err := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
	require.NoError(t, err)
	_, err = input.StakingKeeper.Delegate(input.Ctx, thirdParty, sdkmath.NewInt(40), stakingtypes.Unbonded, validator, true)
	require.NoError(t, err)
	_, _, err = input.StakingKeeper.Undelegate(input.Ctx, sdk.AccAddress(valAddr), valAddr, sdkmath.LegacyNewDec(100))
	require.NoError(t, err)

	_, err = keeper.NewMsgServerImpl(input.VolunteerKeeper).UnregisterVolunteerValidator(input.Ctx,
		&types.MsgUnregisterVolunteerValidator{Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String()})
	require.NoError(t, err)

	delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, thirdParty, valAddr)
	require.NoError(t, err)
	require.Equal(t, sdkmath.LegacyNewDec(40), delegation.Shares)
	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.EqualError(t, err, "no volunteer validator found")
}

func TestCommissionProcessCleansOrphanStatus(t *testing.T) {
	input := testutil.CreateTestInput(t)
	valAddr := sdk.ValAddress(testutil.Pks[0].Address())
	require.NoError(t, input.VolunteerKeeper.SetVolunteerValidator(input.Ctx, valAddr, types.NewVolunteerValidator(valAddr, 0)))

	require.NoError(t, input.VolunteerKeeper.VolunteerValidatorCommissionProcess(input.Ctx))

	_, err := input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.EqualError(t, err, "no volunteer validator found")
}

type unavailableCommission struct {
	types.DistributionKeeper
}

func (k unavailableCommission) WithdrawValidatorCommission(context.Context, sdk.ValAddress) (sdk.Coins, error) {
	return nil, errStore
}

func TestCommissionPropagatesUnexpectedWithdrawalError(t *testing.T) {
	input, _ := volunteerFixture(t)
	k := keeper.NewKeeper(runtime.NewKVStoreService(input.App.GetKey(types.StoreKey)), input.App.AppCodec(),
		input.StakingKeeper, unavailableCommission{input.DistrKeeper}, input.VolunteerKeeper.GetAuthority())

	require.ErrorIs(t, k.VolunteerValidatorCommissionProcess(input.Ctx), errStore)
}

func TestGovVolunteerMessagesExecuteAtomically(t *testing.T) {
	for _, tc := range []struct {
		name         string
		funded       bool
		laterFailure bool
		unregister   bool
		failure      string
	}{
		{name: "insufficient funds", failure: "insufficient funds"},
		{name: "later message failure", funded: true, laterFailure: true, failure: stakingtypes.ErrValidatorOwnerExists.Error()},
		{name: "unregister later message failure", funded: true, laterFailure: true, unregister: true, failure: "no volunteer validator found"},
		{name: "success", funded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := testutil.CreateTestInput(t)
			voter := sdk.AccAddress(testutil.Pks[1].Address())
			voterStake := input.StakingKeeper.TokensFromConsensusPower(input.Ctx, 100)
			require.NoError(t, input.InitAccountWithCoins(voter, sdk.NewCoins(sdk.NewCoin(sdk.DefaultBondDenom, voterStake))))
			input.StakingHandler.CreateValidator(sdk.ValAddress(voter), testutil.Pks[1], voterStake, true)
			_, err := input.StakingKeeper.ApplyAndReturnValidatorSetUpdates(input.Ctx)
			require.NoError(t, err)
			require.NoError(t, input.App.GovKeeper.Params.Set(input.Ctx, govtypes.DefaultParams()))

			valAddr := sdk.ValAddress(testutil.Pks[0].Address())
			operator := sdk.AccAddress(valAddr)
			if tc.funded {
				require.NoError(t, input.InitAccountWithCoins(operator,
					sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
			}
			createMsg := testutil.NewMsgCreateValidator(valAddr, testutil.Pks[0], sdkmath.NewInt(100))
			register := &types.MsgRegisterVolunteerValidator{
				Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String(), DelegatorAddress: operator.String(),
				Pubkey: createMsg.Pubkey, Amount: createMsg.Value, ValidatorDescription: createMsg.Description,
			}
			var message sdk.Msg = register
			if tc.unregister {
				_, err := keeper.NewMsgServerImpl(input.VolunteerKeeper).RegisterVolunteerValidator(input.Ctx, register)
				require.NoError(t, err)
				message = &types.MsgUnregisterVolunteerValidator{
					Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String(),
				}
			}
			messages := []sdk.Msg{message}
			if tc.laterFailure {
				messages = append(messages, message)
			}
			startTime := input.Ctx.BlockTime()
			endTime := startTime.Add(time.Second)
			proposal, err := govtypes.NewProposal(messages, 1, startTime, endTime, "", "Register volunteer", "Register volunteer", voter, false)
			require.NoError(t, err)
			proposal.Status = govtypes.StatusVotingPeriod
			proposal.VotingStartTime = &startTime
			proposal.VotingEndTime = &endTime
			require.NoError(t, input.App.GovKeeper.SetProposal(input.Ctx, proposal))
			require.NoError(t, input.App.GovKeeper.ActiveProposalsQueue.Set(input.Ctx, collections.Join(endTime, proposal.Id), proposal.Id))
			require.NoError(t, input.App.GovKeeper.AddVote(input.Ctx, proposal.Id, voter, govtypes.NewNonSplitVoteOption(govtypes.OptionYes), ""))
			input.Ctx = input.Ctx.WithBlockTime(endTime.Add(time.Second))
			beforeEventCount := len(input.Ctx.EventManager().Events())

			require.NoError(t, gov.EndBlocker(input.Ctx, input.App.GovKeeper))

			result, err := input.App.GovKeeper.Proposals.Get(input.Ctx, proposal.Id)
			require.NoError(t, err)
			validator, validatorErr := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
			_, registryErr := input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
			if tc.failure == "" {
				require.Equal(t, govtypes.StatusPassed, result.Status)
				require.NoError(t, validatorErr)
				require.NoError(t, registryErr)
				require.Equal(t, sdkmath.NewInt(100), validator.Tokens)
				require.True(t, input.BankKeeper.GetBalance(input.Ctx, operator, sdk.DefaultBondDenom).IsZero())
			} else if tc.unregister {
				require.Equal(t, govtypes.StatusFailed, result.Status)
				require.Contains(t, result.FailedReason, tc.failure)
				require.NoError(t, validatorErr)
				require.NoError(t, registryErr)
				delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, operator, valAddr)
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(100), delegation.Shares)
				_, err = input.StakingKeeper.GetUnbondingDelegation(input.Ctx, operator, valAddr)
				require.ErrorIs(t, err, stakingtypes.ErrNoUnbondingDelegation)
			} else {
				require.Equal(t, govtypes.StatusFailed, result.Status)
				require.Contains(t, result.FailedReason, tc.failure)
				require.ErrorIs(t, validatorErr, stakingtypes.ErrNoValidatorFound)
				require.EqualError(t, registryErr, "no volunteer validator found")
				wantBalance := int64(0)
				if tc.funded {
					wantBalance = 100
				}
				require.Equal(t, wantBalance, input.BankKeeper.GetBalance(input.Ctx, operator, sdk.DefaultBondDenom).Amount.Int64())
			}
			if tc.failure != "" {
				for _, event := range input.Ctx.EventManager().Events()[beforeEventCount:] {
					require.NotEqual(t, stakingtypes.EventTypeCreateValidator, event.Type)
					require.NotEqual(t, stakingtypes.EventTypeDelegate, event.Type)
					require.NotEqual(t, stakingtypes.EventTypeUnbond, event.Type)
				}
			}
		})
	}
}

func TestRegistrationCreatesVolunteerValidator(t *testing.T) {
	input := testutil.CreateTestInput(t)
	valAddr := sdk.ValAddress(testutil.Pks[0].Address())
	require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(valAddr),
		sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
	createMsg := testutil.NewMsgCreateValidator(valAddr, testutil.Pks[0], sdkmath.NewInt(100))

	_, err := keeper.NewMsgServerImpl(input.VolunteerKeeper).RegisterVolunteerValidator(input.Ctx, &types.MsgRegisterVolunteerValidator{
		Authority: input.VolunteerKeeper.GetAuthority(), ValidatorAddress: valAddr.String(), DelegatorAddress: sdk.AccAddress(valAddr).String(),
		Pubkey: createMsg.Pubkey, Amount: createMsg.Value, ValidatorDescription: createMsg.Description,
	})
	require.NoError(t, err)

	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.NoError(t, err)
	validator, err := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
	require.NoError(t, err)
	require.Equal(t, sdkmath.LegacyOneDec(), validator.Commission.Rate)
	require.Equal(t, sdkmath.LegacyNewDec(100), validator.DelegatorShares)
}
