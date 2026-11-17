package util

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"reflect"

	"github.com/ethereum/go-ethereum/common"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	cmn "github.com/cosmos/evm/precompiles/common"
)

const (
	argsOffset = 4
)

func SplitInput(input []byte) (method []byte, args []byte) {
	return input[:argsOffset], input[argsOffset:]
}

func GetBool(src interface{}) (bool, error) {
	res, ok := src.(bool)
	if !ok {
		return false, errors.New("invalid bool")
	}
	return res, nil
}

func GetAccAddress(src interface{}) (sdk.AccAddress, error) {
	res, ok := src.(common.Address)
	if !ok {
		return nil, errors.New("invalid addr")
	}
	return sdk.AccAddress(res.Bytes()), nil
}

func GetBigInt(src interface{}) (sdkmath.Int, error) {
	res, ok := src.(*big.Int)
	if !ok {
		return sdkmath.ZeroInt(), errors.New("invalid big int")
	}
	return sdkmath.NewIntFromBigInt(res), nil
}

func GetUint64(src interface{}) (uint64, error) {
	res, ok := src.(uint64)
	if !ok {
		return 0, errors.New("invalid uint64")
	}
	return res, nil
}

func GetString(src interface{}) (string, error) {
	res, ok := src.(string)
	if !ok {
		return "", errors.New("invalid string")
	}
	return res, nil
}

func GetByteArray(src interface{}) ([]byte, error) {
	res, ok := src.([]byte)
	if !ok {
		return []byte{}, errors.New("invalid byte array")
	}
	return res, nil
}

func GetCoin(src interface{}) (sdk.Coin, error) {
	val := reflect.ValueOf(src)
	if val.Kind() != reflect.Struct {
		return sdk.Coin{}, errors.New("invalid coin / struct")
	}

	var fields [2]reflect.Value
	for i, name := range []string{"Denom", "Amount"} {
		field, ok := val.Type().FieldByName(name)
		if !ok {
			return sdk.Coin{}, errors.New("invalid coin / field")
		}
		value, err := val.FieldByIndexErr(field.Index)
		if err != nil || !value.CanInterface() {
			return sdk.Coin{}, errors.New("invalid coin / field")
		}
		fields[i] = value
	}

	denom, ok := fields[0].Interface().(string)
	if !ok {
		return sdk.Coin{}, errors.New("invalid coin / denom")
	}
	amount, ok := fields[1].Interface().(*big.Int)
	if !ok || amount == nil {
		return sdk.Coin{}, errors.New("invalid coin / amount")
	}
	if amount.BitLen() > sdkmath.MaxBitLen {
		return sdk.Coin{}, errors.New("invalid coin / amount exceeds 256 bits")
	}

	coins, err := cmn.NewSdkCoinsFromCoins([]cmn.Coin{{Denom: denom, Amount: amount}})
	if err != nil {
		return sdk.Coin{}, err
	}
	return coins[0], nil
}

func GetCoins(src interface{}) (sdk.Coins, error) {
	val := reflect.ValueOf(src)

	if val.Kind() != reflect.Slice && val.Kind() != reflect.Array {
		return nil, errors.New("invalid coins / not array-like input")
	}

	coins := make(sdk.Coins, 0, val.Len())
	denoms := make(map[string]int, val.Len())

	for i := 0; i < val.Len(); i++ {
		item := val.Index(i)

		coin, err := GetCoin(item.Interface())
		if err != nil {
			return nil, err
		}
		if index, exists := denoms[coin.Denom]; exists {
			amount, err := coins[index].Amount.SafeAdd(coin.Amount)
			if err != nil {
				return nil, fmt.Errorf("coin amount overflow for denomination %s: %w", coin.Denom, err)
			}
			coins[index].Amount = amount
			continue
		}
		denoms[coin.Denom] = len(coins)
		coins = append(coins, coin)
	}

	return sdk.NewCoins(coins...), nil
}

func ValidateSigner(sender sdk.AccAddress, caller common.Address) error {
	if !bytes.Equal(sender.Bytes(), caller.Bytes()) {
		return errors.New("invalid signer")
	}
	return nil
}
