package util

import (
	"math/big"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
)

func TestGetCoinRejectsMalformedInputs(t *testing.T) {
	// Negative and oversized integers, nil fields and malformed Go structures
	// cannot be produced by ABI uint256 decoding, but are accepted by this API.
	for _, tc := range []struct {
		name  string
		input interface{}
	}{
		{"invalid denom", Coin{Denom: "!", Amount: big.NewInt(1)}},
		{"empty denom", Coin{Denom: "", Amount: big.NewInt(0)}},
		{"nil amount", Coin{Denom: "axpla"}},
		{"negative amount", Coin{Denom: "axpla", Amount: big.NewInt(-1)}},
		{"oversized amount", Coin{Denom: "axpla", Amount: new(big.Int).Lsh(big.NewInt(1), 256)}},
		{"nil input", nil},
		{"pointer input", &Coin{Denom: "axpla", Amount: big.NewInt(1)}},
		{"missing fields", struct{}{}},
		{"wrong denom type", struct {
			Denom  int
			Amount *big.Int
		}{Denom: 1, Amount: big.NewInt(1)}},
		{"wrong amount type", struct {
			Denom  string
			Amount int
		}{Denom: "axpla", Amount: 1}},
		{"nil embedded coin", struct{ *Coin }{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() {
				_, err = GetCoin(tc.input)
			})
			require.Error(t, err)
		})
	}
}

func TestGetCoinDecodesUint256(t *testing.T) {
	maxUint256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	for _, amount := range []*big.Int{big.NewInt(0), big.NewInt(42), maxUint256} {
		t.Run(amount.String(), func(t *testing.T) {
			coin, err := GetCoin(Coin{Denom: "axpla", Amount: amount})
			require.NoError(t, err)
			require.Equal(t, "axpla", coin.Denom)
			require.Equal(t, amount, coin.Amount.BigInt())
		})
	}
}

func TestGetCoinsRejectsMalformedInputs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input interface{}
	}{
		{"nil input", nil},
		{"non array", Coin{Denom: "axpla", Amount: big.NewInt(1)}},
		{"invalid element", []interface{}{nil}},
		{"invalid denom", []Coin{{Denom: "!", Amount: big.NewInt(1)}}},
		{"duplicate amount overflow", []Coin{
			{Denom: "axpla", Amount: new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))},
			{Denom: "axpla", Amount: big.NewInt(1)},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() {
				_, err = GetCoins(tc.input)
			})
			require.Error(t, err)
		})
	}
}

func TestGetCoinsPreservesNormalization(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input interface{}
		want  sdk.Coins
	}{
		{"empty slice", []Coin{}, sdk.Coins{}},
		{"nil slice", []Coin(nil), sdk.Coins{}},
		{"empty array", [0]Coin{}, sdk.Coins{}},
		{"zero coin", []Coin{{Denom: "axpla", Amount: big.NewInt(0)}}, sdk.Coins{}},
		{"duplicate denom", []Coin{
			{Denom: "axpla", Amount: big.NewInt(1)},
			{Denom: "axpla", Amount: big.NewInt(2)},
		}, sdk.Coins{{Denom: "axpla", Amount: sdkmath.NewInt(3)}}},
		{"duplicate zero denom", []Coin{
			{Denom: "axpla", Amount: big.NewInt(0)},
			{Denom: "axpla", Amount: big.NewInt(2)},
		}, sdk.Coins{{Denom: "axpla", Amount: sdkmath.NewInt(2)}}},
		{"duplicate zero coins", []Coin{
			{Denom: "axpla", Amount: big.NewInt(0)},
			{Denom: "axpla", Amount: big.NewInt(0)},
		}, sdk.Coins{}},
		{"unsorted duplicate denoms", []Coin{
			{Denom: "zcoin", Amount: big.NewInt(2)},
			{Denom: "axpla", Amount: big.NewInt(1)},
			{Denom: "zcoin", Amount: big.NewInt(3)},
			{Denom: "axpla", Amount: big.NewInt(4)},
		}, sdk.Coins{
			{Denom: "axpla", Amount: sdkmath.NewInt(5)},
			{Denom: "zcoin", Amount: sdkmath.NewInt(5)},
		}},
		{"sorts and removes zeros", []Coin{
			{Denom: "zcoin", Amount: big.NewInt(2)},
			{Denom: "empty", Amount: big.NewInt(0)},
			{Denom: "axpla", Amount: big.NewInt(1)},
		}, sdk.Coins{
			{Denom: "axpla", Amount: sdkmath.NewInt(1)},
			{Denom: "zcoin", Amount: sdkmath.NewInt(2)},
		}},
		{"array", [1]Coin{{Denom: "axpla", Amount: big.NewInt(1)}}, sdk.Coins{{Denom: "axpla", Amount: sdkmath.NewInt(1)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coins, err := GetCoins(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, coins)
		})
	}
}
