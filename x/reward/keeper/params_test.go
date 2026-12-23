package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/reward/keeper"
	"github.com/xpladev/xpla/x/reward/types"
)

func TestUpdateParamsRejectsInvalidInputWithoutChangingState(t *testing.T) {
	for _, field := range []string{"reward address", "fee rate"} {
		t.Run(field, func(t *testing.T) {
			input := testutil.CreateTestInput(t)
			before, err := input.RewardKeeper.GetParams(input.Ctx)
			require.NoError(t, err)
			params := before
			switch field {
			case "reward address":
				params.RewardDistributeAccount = "invalid"
			case "fee rate":
				params.FeePoolRate = sdkmath.LegacyDec{}
			}
			require.NotPanics(t, func() {
				_, err = keeper.NewMsgServerImpl(input.RewardKeeper).UpdateParams(input.Ctx, &types.MsgUpdateParams{
					Authority: input.RewardKeeper.GetAuthority(), Params: params,
				})
			})
			require.Error(t, err)
			after, err := input.RewardKeeper.GetParams(input.Ctx)
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}
