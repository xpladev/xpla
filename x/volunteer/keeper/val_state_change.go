package keeper

import (
	"context"
	"errors"
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

func (k Keeper) VolunteerValidatorCommissionProcess(ctx context.Context) error {
	volunteerValidators, err := k.GetVolunteerValidators(ctx)
	if err != nil {
		return err
	}

	for strValAddr := range volunteerValidators {
		valAddr, err := sdk.ValAddressFromBech32(strValAddr)
		if err != nil {
			return err
		}

		if _, err := k.stakingKeeper.GetValidator(ctx, valAddr); err != nil {
			if !errors.Is(err, stakingtypes.ErrNoValidatorFound) {
				return fmt.Errorf("get volunteer validator %s: %w", strValAddr, err)
			}
			if err := k.DeleteVolunteerValidator(ctx, valAddr); err != nil {
				return err
			}
			continue
		}

		recipient, err := k.distKeeper.GetDelegatorWithdrawAddr(ctx, sdk.AccAddress(valAddr))
		if err != nil {
			return err
		}
		commissions, err := k.distKeeper.WithdrawValidatorCommission(ctx, valAddr)
		if errors.Is(err, distrtypes.ErrNoValidatorCommission) {
			continue
		}
		if err != nil {
			return fmt.Errorf("withdraw volunteer commission %s: %w", strValAddr, err)
		}

		err = k.distKeeper.FundCommunityPool(ctx, commissions, recipient)
		if err != nil {
			return err
		}
	}

	return nil
}
