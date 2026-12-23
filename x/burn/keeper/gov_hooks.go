package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1types "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	"github.com/xpladev/xpla/x/burn/types"
)

var _ govtypes.GovHooks = BankGovHooks{}

// BankGovHooks implements govtypes.GovHooks
type BankGovHooks struct {
	keeper     Keeper
	bankKeeper types.BankKeeper
	govKeeper  types.GovKeeper
}

// NewGovHooksForBank creates new gov hooks for bank keeper
func NewGovHooksForBurn(k Keeper, bk types.BankKeeper, gk types.GovKeeper) BankGovHooks {
	return BankGovHooks{keeper: k, bankKeeper: bk, govKeeper: gk}
}

// AfterProposalSubmission implements govtypes.GovHooks
func (h BankGovHooks) AfterProposalSubmission(ctx context.Context, proposalID uint64) error {
	res, err := h.govKeeper.Proposal(ctx, &govv1types.QueryProposalRequest{ProposalId: proposalID})
	if err != nil {
		return err
	}

	proposer, err := sdk.AccAddressFromBech32(res.Proposal.Proposer)
	if err != nil {
		return err
	}

	amount := sdk.NewCoins()
	for _, msg := range res.Proposal.Messages {
		if msg.TypeUrl != sdk.MsgTypeURL(&types.MsgBurn{}) {
			continue
		}
		msgBurn, err := types.UnpackMsgBurn(h.keeper.cdc, msg)
		if err != nil {
			return err
		}
		if !msgBurn.Amount.IsValid() || !msgBurn.Amount.IsAllPositive() {
			return sdkerrors.ErrInvalidCoins.Wrap(msgBurn.Amount.String())
		}
		amount = amount.Add(msgBurn.Amount...)
	}
	if amount.Empty() {
		return nil
	}

	if err := h.bankKeeper.SendCoinsFromAccountToModule(ctx, proposer, types.ModuleName, amount); err != nil {
		return err
	}

	return h.keeper.OngoingBurnProposals.Set(ctx, proposalID, types.BurnProposal{
		ProposalId: proposalID,
		Proposer:   proposer.String(),
		Amount:     amount,
	})
}

// AfterProposalDeposit implements govtypes.GovHooks
func (h BankGovHooks) AfterProposalDeposit(ctx context.Context, proposalID uint64, depositorAddr sdk.AccAddress) error {
	return nil
}

// AfterProposalVote implements govtypes.GovHooks
func (h BankGovHooks) AfterProposalVote(ctx context.Context, proposalID uint64, voterAddr sdk.AccAddress) error {
	return nil
}

// AfterProposalFailedMinDeposit implements govtypes.GovHooks
func (h BankGovHooks) AfterProposalFailedMinDeposit(ctx context.Context, proposalID uint64) error {
	return h.refundProposal(ctx, proposalID)
}

// AfterProposalCanceled refunds escrow in the same transaction as cancellation.
func (h BankGovHooks) AfterProposalCanceled(ctx context.Context, proposalID uint64) error {
	return h.refundProposal(ctx, proposalID)
}

// refundProposal consumes the stored escrow exactly once, including when gov has
// already deleted the proposal. The caller's cached context makes transfer and
// record removal atomic.
func (h BankGovHooks) refundProposal(ctx context.Context, proposalID uint64) error {
	burnProposal, err := h.keeper.OngoingBurnProposals.Get(ctx, proposalID)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	proposer, err := sdk.AccAddressFromBech32(burnProposal.Proposer)
	if err != nil {
		return err
	}

	if err := h.bankKeeper.SendCoinsFromModuleToAccount(ctx, types.ModuleName, proposer, burnProposal.Amount); err != nil {
		return err
	}

	if err := h.keeper.OngoingBurnProposals.Remove(ctx, proposalID); err != nil {
		return err
	}

	return nil
}

// AfterProposalVotingPeriodEnded implements govtypes.GovHooks
func (h BankGovHooks) AfterProposalVotingPeriodEnded(ctx context.Context, proposalID uint64) error {
	// Check if this is a burn proposal first
	has, err := h.keeper.OngoingBurnProposals.Has(ctx, proposalID)
	if err != nil {
		return err
	}
	if !has {
		return nil
	}

	// Get proposal details
	res, err := h.govKeeper.Proposal(ctx, &govv1types.QueryProposalRequest{ProposalId: proposalID})
	if err != nil {
		return err
	}

	switch res.Proposal.Status {
	case govv1types.StatusDepositPeriod, govv1types.StatusVotingPeriod:
		// An expedited proposal can return to regular voting.
		return nil
	case govv1types.StatusPassed:
		// SDK executes all proposal messages in one cache before this hook.
		// Successful burns have already consumed the escrow; a later failing
		// message rolls those burns back and produces StatusFailed instead.
		return h.keeper.OngoingBurnProposals.Remove(ctx, proposalID)
	case govv1types.StatusRejected, govv1types.StatusFailed:
		return h.refundProposal(ctx, proposalID)
	default:
		return govtypes.ErrInvalidProposal.Wrapf("unexpected burn proposal status %s", res.Proposal.Status)
	}
}
