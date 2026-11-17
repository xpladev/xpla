package keeper_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
	"github.com/xpladev/xpla/x/volunteer/types"
)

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
