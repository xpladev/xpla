package reward

import (
	"context"
	"errors"

	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	disttypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/xpladev/xpla/x/reward/keeper"
	"github.com/xpladev/xpla/x/reward/types"
)

func BeginBlocker(ctx context.Context, k keeper.Keeper, bk types.BankKeeper, sk types.StakingKeeper, dk types.DistributionKeeper) error {
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}

	if params.RewardDistributeAccount == "" {
		return nil
	}
	// Stored legacy parameters must be repaired explicitly before enabling
	// distribution. Never invent an address or panic while decoding them.
	if err := params.ValidateBasic(); err != nil {
		return err
	}

	total := params.TotalRate()

	rewardDistributeAccount, err := sdk.AccAddressFromBech32(params.RewardDistributeAccount)
	if err != nil {
		return err
	}
	cacheCtx, write := sdk.UnwrapSDKContext(ctx).CacheContext()
	ctx = cacheCtx
	recipient, err := dk.GetDelegatorWithdrawAddr(ctx, rewardDistributeAccount)
	if err != nil {
		return err
	}

	totalRewards := sdk.NewMapCoins(sdk.NewCoins())

	iterationErr := sk.IterateDelegations(ctx, rewardDistributeAccount, func(index int64, delegation stakingtypes.DelegationI) (stop bool) {
		valAddr, e := sk.ValidatorAddressCodec().StringToBytes(delegation.GetValidatorAddr())
		if e != nil {
			err = e
			return true
		}

		reward, e := dk.WithdrawDelegationRewards(ctx, rewardDistributeAccount, sdk.ValAddress(valAddr))
		if errors.Is(e, disttypes.ErrEmptyDelegationDistInfo) {
			return false
		} else if e != nil {
			err = e
			return true
		}

		for _, coin := range reward {
			if coin.Amount.IsZero() {
				continue
			}

			totalRewards.Add(coin)
		}

		return false
	})
	if iterationErr != nil {
		return iterationErr
	}
	if err != nil {
		return err
	}

	feePoolRewards := sdk.NewCoins()
	communityPoolRewards := sdk.NewCoins()
	reserveRewards := sdk.NewCoins()

	feePoolRate := params.FeePoolRate.Mul(total)
	reserveRate := params.ReserveRate.Mul(total)
	for _, totalReward := range totalRewards.ToCoins() {
		denom := totalReward.Denom
		feePoolReward := sdk.NewCoin(denom, feePoolRate.MulInt(totalReward.Amount).TruncateInt())
		feePoolRewards = feePoolRewards.Add(feePoolReward)

		reserveReward := sdk.NewCoin(denom, reserveRate.MulInt(totalReward.Amount).TruncateInt())
		reserveRewards = reserveRewards.Add(reserveReward)

		communityPoolReward := sdk.NewCoin(denom, totalReward.Amount.Sub(feePoolReward.Amount).Sub(reserveReward.Amount))
		communityPoolRewards = communityPoolRewards.Add(communityPoolReward)
	}

	// fee pool
	if len(feePoolRewards) > 0 {
		err = bk.SendCoinsFromAccountToModule(ctx, recipient, types.ModuleName, feePoolRewards)
		if err != nil {
			return distributionPaymentError(ctx, k, err)
		}

	}
	rewardAccount := k.GetRewardAccount(ctx)
	balances := bk.GetAllBalances(ctx, rewardAccount.GetAddress())
	blockPerYear, err := k.GetBlocksPerYear(ctx)
	if err != nil {
		return err
	}
	for index, balance := range balances {
		balances[index].Amount = balance.Amount.Quo(sdkmath.NewInt(int64(blockPerYear)))
	}
	balances = sdk.NewCoins(balances...)

	if !balances.IsZero() {
		err = bk.SendCoinsFromModuleToModule(ctx, types.ModuleName, authtypes.FeeCollectorName, balances)
		if err != nil {
			return err
		}
	}

	// community
	if len(communityPoolRewards) > 0 {
		err = dk.FundCommunityPool(ctx, communityPoolRewards, recipient)
		if err != nil {
			return distributionPaymentError(ctx, k, err)
		}
	}

	// reserve
	if len(reserveRewards) > 0 && params.ReserveAccount != "" {
		reserveAccount, err := sdk.AccAddressFromBech32(params.ReserveAccount)
		if err != nil {
			return err
		}
		if err := bk.SendCoins(ctx, recipient, reserveAccount, reserveRewards); err != nil {
			return distributionPaymentError(ctx, k, err)
		}
	}

	write()
	return nil
}

func distributionPaymentError(ctx context.Context, k keeper.Keeper, err error) error {
	// Known payment rejections discard the cache and defer distribution.
	// All other errors propagate.
	if errors.Is(err, sdkerrors.ErrInsufficientFunds) ||
		errors.Is(err, sdkerrors.ErrUnauthorized) ||
		errors.Is(err, banktypes.ErrSendDisabled) {
		k.Logger(ctx).Error("reward distribution deferred after payment rejection", "error", err)
		return nil
	}
	return err
}
