package keeper

import (
	"bytes"
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

type msgServer struct {
	stakingtypes.MsgServer
	*Keeper
}

var _ stakingtypes.MsgServer = msgServer{}

func NewMsgServerImpl(k *Keeper) stakingtypes.MsgServer {
	return &msgServer{
		MsgServer: stakingkeeper.NewMsgServerImpl(k.Keeper),
		Keeper:    k,
	}
}

func (k msgServer) Delegate(ctx context.Context, msg *stakingtypes.MsgDelegate) (*stakingtypes.MsgDelegateResponse, error) {
	if err := k.checkVolunteerDelegation(ctx, msg.DelegatorAddress, msg.ValidatorAddress); err != nil {
		return nil, err
	}
	return k.MsgServer.Delegate(ctx, msg)
}

func (k msgServer) BeginRedelegate(ctx context.Context, msg *stakingtypes.MsgBeginRedelegate) (*stakingtypes.MsgBeginRedelegateResponse, error) {
	if err := k.checkVolunteerDelegation(ctx, msg.DelegatorAddress, msg.ValidatorSrcAddress, msg.ValidatorDstAddress); err != nil {
		return nil, err
	}
	return k.MsgServer.BeginRedelegate(ctx, msg)
}

func (k msgServer) Undelegate(ctx context.Context, msg *stakingtypes.MsgUndelegate) (*stakingtypes.MsgUndelegateResponse, error) {
	if err := k.checkVolunteerDelegation(ctx, msg.DelegatorAddress, msg.ValidatorAddress); err != nil {
		return nil, err
	}
	return k.MsgServer.Undelegate(ctx, msg)
}

func (k msgServer) CancelUnbondingDelegation(ctx context.Context, msg *stakingtypes.MsgCancelUnbondingDelegation) (*stakingtypes.MsgCancelUnbondingDelegationResponse, error) {
	if err := k.checkVolunteerDelegation(ctx, msg.DelegatorAddress, msg.ValidatorAddress); err != nil {
		return nil, err
	}
	return k.MsgServer.CancelUnbondingDelegation(ctx, msg)
}

func (k msgServer) checkVolunteerDelegation(ctx context.Context, delegatorAddress string, validatorAddresses ...string) error {
	delegator, err := k.authKeeper.AddressCodec().StringToBytes(delegatorAddress)
	if err != nil {
		return sdkerrors.ErrInvalidAddress.Wrapf("invalid delegator address: %s", err)
	}

	volunteers, err := k.volunteerKeeper.GetVolunteerValidators(ctx)
	if err != nil {
		return err
	}

	for _, validatorAddress := range validatorAddresses {
		validator, err := k.ValidatorAddressCodec().StringToBytes(validatorAddress)
		if err != nil {
			return sdkerrors.ErrInvalidAddress.Wrapf("invalid validator address: %s", err)
		}
		if _, exists := volunteers[sdk.ValAddress(validator).String()]; exists && !bytes.Equal(delegator, validator) {
			return sdkerrors.ErrInvalidRequest.Wrap("cannot delegate to volunteer validator")
		}
	}
	return nil
}
