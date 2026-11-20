package keeper_test

import (
	"context"
	"errors"
	"testing"

	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer/keeper"
	"github.com/xpladev/xpla/x/volunteer/types"
)

var errStore = errors.New("volunteer store unavailable")

func TestVolunteerRegistryEnumerationInCacheContext(t *testing.T) {
	for _, populated := range []bool{false, true} {
		name := "empty"
		if populated {
			name = "populated"
		}
		t.Run(name, func(t *testing.T) {
			input := testutil.CreateTestInput(t)
			ctx, _ := input.Ctx.CacheContext()
			valAddr := sdk.ValAddress(testutil.Pks[0].Address())
			want := make(map[string]types.VolunteerValidator)
			if populated {
				validator := types.NewVolunteerValidator(valAddr, 0)
				require.NoError(t, input.VolunteerKeeper.SetVolunteerValidator(ctx, valAddr, validator))
				want[valAddr.String()] = validator
			}

			got, err := input.VolunteerKeeper.GetVolunteerValidators(ctx)

			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}

type unavailableDelegation struct {
	types.StakingKeeper
}

func (unavailableDelegation) GetDelegation(context.Context, sdk.AccAddress, sdk.ValAddress) (stakingtypes.Delegation, error) {
	return stakingtypes.Delegation{}, errStore
}

func TestUnregisterPropagatesDelegationReadError(t *testing.T) {
	input, valAddr := volunteerFixture(t)
	k := keeper.NewKeeper(runtime.NewKVStoreService(input.App.GetKey(types.StoreKey)), input.App.AppCodec(),
		unavailableDelegation{input.StakingKeeper}, input.DistrKeeper, input.VolunteerKeeper.GetAuthority())

	_, err := keeper.NewMsgServerImpl(k).UnregisterVolunteerValidator(input.Ctx, &types.MsgUnregisterVolunteerValidator{
		Authority: k.GetAuthority(), ValidatorAddress: valAddr.String(),
	})
	require.ErrorIs(t, err, errStore)

	_, err = input.VolunteerKeeper.GetVolunteerValidator(input.Ctx, valAddr)
	require.NoError(t, err)
}
