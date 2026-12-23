package bank_test

import (
	"bytes"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
)

func TestBankUsesStoredBalancesForAllDenoms(t *testing.T) {
	for _, denom := range []string{
		"axpla",
		"xerc20:" + common.HexToAddress("0x1234").Hex(),
		"xcw20:" + sdk.AccAddress(bytes.Repeat([]byte{0x33}, 32)).String(),
	} {
		t.Run(denom, func(t *testing.T) {
			input := testutil.CreateTestInput(t)
			sender := sdk.AccAddress(testutil.Pks[0].Address())
			recipient := sdk.AccAddress(testutil.Pks[1].Address())
			require.NoError(t, input.InitAccountWithCoins(sender, sdk.NewCoins(sdk.NewInt64Coin(denom, 100))))

			require.Equal(t, int64(100), input.BankKeeper.GetBalance(input.Ctx, sender, denom).Amount.Int64())
			msg := banktypes.NewMsgSend(sender, recipient, sdk.NewCoins(sdk.NewInt64Coin(denom, 40)))
			handler := input.App.MsgServiceRouter().Handler(msg)
			require.NotNil(t, handler)
			_, err := handler(input.Ctx, msg)
			require.NoError(t, err)

			balance, err := input.BankKeeper.Balance(input.Ctx, &banktypes.QueryBalanceRequest{
				Address: recipient.String(),
				Denom:   denom,
			})
			require.NoError(t, err)
			require.Equal(t, sdk.NewInt64Coin(denom, 40), *balance.Balance)
			require.Equal(t, int64(60), input.BankKeeper.GetBalance(input.Ctx, sender, denom).Amount.Int64())
			require.Equal(t, int64(100), input.BankKeeper.GetSupply(input.Ctx, denom).Amount.Int64())
		})
	}
}
