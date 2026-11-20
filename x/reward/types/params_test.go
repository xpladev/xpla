package types_test

import (
	"bytes"
	"testing"

	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/bech32"
	"github.com/stretchr/testify/require"
	"github.com/xpladev/xpla/x/reward/types"
)

func TestParms_ValidateBasic(t *testing.T) {
	reserveAccount := sdk.AccAddress(bytes.Repeat([]byte{1}, 20)).String()
	tests := []struct {
		name    string
		fields  types.Params
		wantErr bool
	}{
		{"success", types.Params{sdkmath.LegacyNewDecWithPrec(20, 2), sdkmath.LegacyNewDecWithPrec(80, 2), sdkmath.LegacyNewDecWithPrec(0, 2), "", ""}, false},
		{"empty reserve account with reserver account rate ", types.Params{sdkmath.LegacyNewDecWithPrec(20, 2), sdkmath.LegacyNewDecWithPrec(79, 2), sdkmath.LegacyNewDecWithPrec(1, 2), "", ""}, true},
		{"nagative fee pool rate", types.Params{sdkmath.LegacyNewDecWithPrec(-20, 2), sdkmath.LegacyNewDecWithPrec(79, 2), sdkmath.LegacyNewDecWithPrec(0, 2), "", ""}, true},
		{"nagative community pool rate", types.Params{sdkmath.LegacyNewDecWithPrec(20, 2), sdkmath.LegacyNewDecWithPrec(-79, 2), sdkmath.LegacyNewDecWithPrec(0, 2), "", ""}, true},
		{"nagative reserve pool rate", types.Params{sdkmath.LegacyNewDecWithPrec(20, 2), sdkmath.LegacyNewDecWithPrec(79, 2), sdkmath.LegacyNewDecWithPrec(-1, 2), "aaaa", ""}, true},
		{"total rate is more than one", types.Params{sdkmath.LegacyNewDecWithPrec(20, 2), sdkmath.LegacyNewDecWithPrec(79, 2), sdkmath.LegacyNewDecWithPrec(2, 2), reserveAccount, ""}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.fields.ValidateBasic(); (err != nil) != tt.wantErr {
				t.Errorf("ValidateBasic() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDefaultParams(t *testing.T) {
	require.NoError(t, types.DefaultParams().ValidateBasic())
}

func TestParamsRejectInvalidAddressesAndNilRates(t *testing.T) {
	prefix := sdk.GetConfig().GetBech32AccountAddrPrefix()
	valid, err := bech32.ConvertAndEncode(prefix, bytes.Repeat([]byte{1}, 20))
	require.NoError(t, err)
	wrongPrefix, err := bech32.ConvertAndEncode(prefix+"wrong", bytes.Repeat([]byte{1}, 20))
	require.NoError(t, err)
	tooLong, err := bech32.ConvertAndEncode(prefix, bytes.Repeat([]byte{1}, 256))
	require.NoError(t, err)
	badChecksum := valid[:len(valid)-1] + "q"
	if badChecksum == valid {
		badChecksum = valid[:len(valid)-1] + "p"
	}

	for _, field := range []string{"reward", "reserve"} {
		for _, tc := range []struct {
			name    string
			address string
		}{
			{"prefix", wrongPrefix},
			{"checksum", badChecksum},
			{"length", tooLong},
		} {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				params := types.DefaultParams()
				if field == "reward" {
					params.RewardDistributeAccount = tc.address
				} else {
					params.ReserveAccount = tc.address
				}
				require.Error(t, params.ValidateBasic())
			})
		}
	}
	for _, field := range []string{"fee", "community", "reserve"} {
		t.Run("nil/"+field, func(t *testing.T) {
			params := types.DefaultParams()
			switch field {
			case "fee":
				params.FeePoolRate = sdkmath.LegacyDec{}
			case "community":
				params.CommunityPoolRate = sdkmath.LegacyDec{}
			case "reserve":
				params.ReserveRate = sdkmath.LegacyDec{}
			}
			require.NotPanics(t, func() { require.Error(t, params.ValidateBasic()) })
		})
	}
	for _, tc := range []struct {
		name        string
		reward      string
		reserve     string
		reserveRate sdkmath.LegacyDec
	}{
		{"reward only", valid, "", sdkmath.LegacyZeroDec()},
		{"unused reserve", valid, valid, sdkmath.LegacyZeroDec()},
		{"disabled with reserve", "", valid, sdkmath.LegacyNewDecWithPrec(1, 2)},
		{"enabled with reserve", valid, valid, sdkmath.LegacyNewDecWithPrec(1, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := types.DefaultParams()
			params.RewardDistributeAccount = tc.reward
			params.ReserveAccount = tc.reserve
			params.ReserveRate = tc.reserveRate
			params.CommunityPoolRate = params.CommunityPoolRate.Sub(tc.reserveRate)
			require.NoError(t, params.ValidateBasic())
		})
	}
}
