package keeper_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"
)

func TestBurnSubmissionAggregatesMessages(t *testing.T) {
	f := newBurnGovFixture(t)
	id := f.submit(t, false, f.burnMessages()...)
	record, err := f.burn.OngoingBurnProposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, escrowTotal(), record.Amount)
	require.Equal(t, escrowTotal(), f.balance())
	require.Equal(t, f.funds.Sub(escrowTotal()...).Sub(sdk.NewInt64Coin("stake", 1)),
		f.bank.GetAllBalances(f.ctx, f.proposer))
}

func TestBurnMinDepositExpirationRefundsTotal(t *testing.T) {
	f := newBurnGovFixture(t)
	id := f.submit(t, false, f.burnMessages()...)
	f.expire(t, id)
	require.Empty(t, f.balance())
	require.Equal(t, f.funds, f.bank.GetAllBalances(f.ctx, f.proposer))
	tracked, err := f.burn.OngoingBurnProposals.Has(f.ctx, id)
	require.NoError(t, err)
	require.False(t, tracked)
	require.NoError(t, f.hooks.AfterProposalFailedMinDeposit(f.ctx, id))
	require.Equal(t, f.funds, f.bank.GetAllBalances(f.ctx, f.proposer))
}

func TestBurnExpeditedConversionPreservesEscrow(t *testing.T) {
	for _, option := range []v1.VoteOption{v1.OptionYes, v1.OptionNo} {
		t.Run(option.String(), func(t *testing.T) {
			f := newBurnGovFixture(t)
			id := f.submit(t, true, f.burnMessages()...)
			other := f.submit(t, false, f.burnMessages()...)
			f.activate(t, id)
			f.activate(t, other)
			f.vote(t, id, v1.OptionNo)
			f.expire(t, id)
			proposal, err := f.gov.Proposals.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, v1.StatusVotingPeriod, proposal.Status)
			require.False(t, proposal.Expedited)
			require.Equal(t, escrowTotal().Add(escrowTotal()...), f.balance())
			tracked, err := f.burn.OngoingBurnProposals.Has(f.ctx, id)
			require.NoError(t, err)
			require.True(t, tracked)
			f.vote(t, id, option)
			f.vote(t, other, v1.OptionNo)
			f.expire(t, id)
			proposal, err = f.gov.Proposals.Get(f.ctx, id)
			require.NoError(t, err)
			expected, refund := v1.StatusPassed, f.funds.Sub(escrowTotal()...)
			if option == v1.OptionNo {
				expected, refund = v1.StatusRejected, f.funds
			}
			require.Equal(t, expected, proposal.Status)
			require.Empty(t, f.balance())
			require.Empty(t, f.burn.GetAllOngoingBurnProposals(f.ctx))
			require.Equal(t, refund, f.bank.GetAllBalances(f.ctx, f.proposer))
			if option == v1.OptionYes {
				require.Equal(t, sdk.NewInt64Coin("alpha", 950), f.bank.GetSupply(f.ctx, "alpha"))
				require.Equal(t, sdk.NewInt64Coin("beta", 930), f.bank.GetSupply(f.ctx, "beta"))
				require.Len(t, burnEvents(f.ctx), 2)
			} else {
				require.Equal(t, sdk.NewInt64Coin("alpha", 1000), f.bank.GetSupply(f.ctx, "alpha"))
				require.Equal(t, sdk.NewInt64Coin("beta", 1000), f.bank.GetSupply(f.ctx, "beta"))
				require.Empty(t, burnEvents(f.ctx))
			}
			require.NoError(t, f.hooks.AfterProposalVotingPeriodEnded(f.ctx, id))
			require.Equal(t, refund, f.bank.GetAllBalances(f.ctx, f.proposer))
		})
	}
}

func TestBurnLaterMessageFailureRollsBackAndRefunds(t *testing.T) {
	f := newBurnGovFixture(t)
	messages := append(f.burnMessages(), &banktypes.MsgSend{
		FromAddress: f.gov.GetAuthority(),
		ToAddress:   authtypes.NewModuleAddress("recipient").String(),
		Amount:      sdk.NewCoins(sdk.NewInt64Coin("missing", 1)),
	})
	id := f.submit(t, false, messages...)
	f.activate(t, id)
	f.vote(t, id, v1.OptionYes)
	f.expire(t, id)
	proposal, err := f.gov.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1.StatusFailed, proposal.Status)
	require.Contains(t, proposal.FailedReason, "insufficient funds")
	require.Empty(t, f.balance())
	require.Empty(t, f.burn.GetAllOngoingBurnProposals(f.ctx))
	require.Equal(t, f.funds, f.bank.GetAllBalances(f.ctx, f.proposer))
	require.Equal(t, sdk.NewInt64Coin("alpha", 1000), f.bank.GetSupply(f.ctx, "alpha"))
	require.Equal(t, sdk.NewInt64Coin("beta", 1000), f.bank.GetSupply(f.ctx, "beta"))
	require.Empty(t, burnEvents(f.ctx))
	require.NoError(t, f.hooks.AfterProposalVotingPeriodEnded(f.ctx, id))
	require.Equal(t, f.funds, f.bank.GetAllBalances(f.ctx, f.proposer))
}

