package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"
)

func TestBurnCancellationRefundsEscrow(t *testing.T) {
	for _, voting := range []bool{false, true} {
		name := "deposit"
		if voting {
			name = "voting"
		}
		t.Run(name, func(t *testing.T) {
			f := newBurnGovFixture(t)
			id := f.submit(t, false, f.burnMessages()...)
			other := f.submit(t, false, f.burnMessages()...)
			fee := int64(0)
			if voting {
				f.activate(t, id)
				f.vote(t, id, v1.OptionYes)
				fee = 100 // floor(201stake * the SDK's default 0.5 cancellation ratio)
			}
			f.ctx = f.ctx.WithEventManager(sdk.NewEventManager())
			cache, write := f.ctx.CacheContext()
			_, err := f.msg.CancelProposal(cache, &v1.MsgCancelProposal{ProposalId: id, Proposer: f.proposer.String()})
			require.NoError(t, err)
			write()
			require.Equal(t, escrowTotal(), f.balance())
			_, err = f.burn.OngoingBurnProposals.Get(f.ctx, id)
			require.ErrorIs(t, err, collections.ErrNotFound)
			record, err := f.burn.OngoingBurnProposals.Get(f.ctx, other)
			require.NoError(t, err)
			require.Equal(t, escrowTotal(), record.Amount)
			_, err = f.gov.Proposals.Get(f.ctx, id)
			require.ErrorIs(t, err, collections.ErrNotFound)
			_, err = f.gov.Deposits.Get(f.ctx, collections.Join(id, f.proposer))
			require.ErrorIs(t, err, collections.ErrNotFound)
			if voting {
				_, err = f.gov.Votes.Get(f.ctx, collections.Join(id, f.voter))
				require.ErrorIs(t, err, collections.ErrNotFound)
			}
			balance := f.bank.GetAllBalances(f.ctx, f.proposer)
			require.Equal(t, f.funds.Sub(escrowTotal()...).Sub(sdk.NewInt64Coin("stake", fee+1)), balance)
			require.Equal(t, sdk.NewInt64Coin("stake", 1),
				f.bank.GetBalance(f.ctx, authtypes.NewModuleAddress(govtypes.ModuleName), "stake"))
			require.Equal(t, sdk.NewInt64Coin("stake", 10000-fee), f.bank.GetSupply(f.ctx, "stake"))
			require.Contains(t, f.ctx.EventManager().Events(), banktypes.NewCoinReceivedEvent(f.proposer, escrowTotal()))
			if voting {
				require.Equal(t, sdk.Events{banktypes.NewCoinBurnEvent(
					authtypes.NewModuleAddress(govtypes.ModuleName), sdk.NewCoins(sdk.NewInt64Coin("stake", fee)),
				)}, burnEvents(f.ctx))
			} else {
				require.Empty(t, burnEvents(f.ctx))
			}
			_, err = f.msg.CancelProposal(f.ctx, &v1.MsgCancelProposal{ProposalId: id, Proposer: f.proposer.String()})
			require.ErrorIs(t, err, collections.ErrNotFound)
			require.Equal(t, balance, f.bank.GetAllBalances(f.ctx, f.proposer))
		})
	}
}

func TestBurnCancellationRefundErrorLeavesChangesUncommitted(t *testing.T) {
	f := newBurnGovFixture(t)
	id := f.submit(t, false, f.burnMessages()...)
	f.activate(t, id)
	f.vote(t, id, v1.OptionYes)
	// An unreconciled record must fail cancellation rather than losing the
	// proposal and charging its deposit while leaving the escrow behind.
	record, err := f.burn.OngoingBurnProposals.Get(f.ctx, id)
	require.NoError(t, err)
	record.Proposer = "invalid-address"
	require.NoError(t, f.burn.OngoingBurnProposals.Set(f.ctx, id, record))
	balance := f.bank.GetAllBalances(f.ctx, f.proposer)
	proposal, err := f.gov.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	f.ctx = f.ctx.WithEventManager(sdk.NewEventManager())
	cache, _ := f.ctx.CacheContext()
	_, err = f.msg.CancelProposal(cache, &v1.MsgCancelProposal{ProposalId: id, Proposer: f.proposer.String()})
	require.ErrorContains(t, err, "decoding bech32")
	// The error occurs after real deposit charging and vote deletion in the
	// transaction cache. None of these writes may reach the parent context.
	_, err = f.gov.Deposits.Get(cache, collections.Join(id, f.proposer))
	require.ErrorIs(t, err, collections.ErrNotFound)
	_, err = f.gov.Votes.Get(cache, collections.Join(id, f.voter))
	require.ErrorIs(t, err, collections.ErrNotFound)
	require.Equal(t, sdk.NewInt64Coin("stake", 9900), f.bank.GetSupply(cache, "stake"))
	retained, err := f.gov.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, proposal, retained)
	vote, err := f.gov.Votes.Get(f.ctx, collections.Join(id, f.voter))
	require.NoError(t, err)
	require.Equal(t, v1.OptionYes, vote.Options[0].Option)
	require.Equal(t, balance, f.bank.GetAllBalances(f.ctx, f.proposer))
	require.Equal(t, escrowTotal(), f.balance())
	require.Equal(t, sdk.NewInt64Coin("stake", 10000), f.bank.GetSupply(f.ctx, "stake"))
	deposit, err := f.gov.Deposits.Get(f.ctx, collections.Join(id, f.proposer))
	require.NoError(t, err)
	require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin("stake", 201)), sdk.Coins(deposit.Amount))
	retainedRecord, err := f.burn.OngoingBurnProposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, record, retainedRecord)
	require.Empty(t, f.ctx.EventManager().Events())
}
