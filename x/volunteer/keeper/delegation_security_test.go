package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	"github.com/cosmos/cosmos-sdk/x/authz"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/xpladev/xpla/tests/integration/testutil"
)

func TestCosmosMsgServerRejectsVolunteerDelegation(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, valAddr := volunteerFixture(t)
			pubKey := secp256k1.GenPrivKeyFromSecret([]byte("volunteer third-party")).PubKey()
			delegator := sdk.AccAddress(pubKey.Address())
			balance := int64(50)
			if existing {
				balance = 70
			}
			require.NoError(t, input.InitAccountWithCoins(delegator,
				sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, balance))))
			if existing {
				validator, err := input.StakingKeeper.GetValidator(input.Ctx, valAddr)
				require.NoError(t, err)
				_, err = input.StakingKeeper.Delegate(input.Ctx, delegator, sdkmath.NewInt(20), stakingtypes.Unbonded, validator, true)
				require.NoError(t, err)
			}
			msg := testutil.NewMsgDelegate(delegator, valAddr, sdkmath.NewInt(10))
			builder := input.App.GetTxConfig().NewTxBuilder()
			require.NoError(t, builder.SetMsgs(msg))
			builder.SetGasLimit(2_000_000)
			require.NoError(t, builder.SetSignatures(signing.SignatureV2{
				PubKey: pubKey,
				Data:   &signing.SingleSignatureData{SignMode: signing.SignMode_SIGN_MODE_DIRECT},
			}))
			ctx := input.Ctx.WithBlockHeight(1).WithGasMeter(storetypes.NewGasMeter(2_000_000))
			ctx = ctx.WithConsensusParams(input.App.GetConsensusParams(ctx))

			// Simulation executes the app's real ante chain without a private key.
			ctx, err := input.App.AnteHandler()(ctx, builder.GetTx(), true)
			require.NoError(t, err)
			_, err = input.App.MsgServiceRouter().Handler(msg)(ctx, msg)
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)

			require.Equal(t, int64(50), input.BankKeeper.GetBalance(ctx, delegator, sdk.DefaultBondDenom).Amount.Int64())
			delegation, err := input.StakingKeeper.GetDelegation(ctx, delegator, valAddr)
			if existing {
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(20), delegation.Shares)
			} else {
				require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
			}
		})
	}
}

func TestAuthorizedMsgExecRejectsVolunteerDelegation(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, existing)
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			grantee := sdk.AccAddress(testutil.Pks[2].Address())
			msg := testutil.NewMsgDelegate(delegator, valAddr, sdkmath.NewInt(10))
			require.NoError(t, input.App.AuthzKeeper.SaveGrant(input.Ctx, grantee, delegator,
				authz.NewGenericAuthorization(sdk.MsgTypeURL(msg)), nil))
			exec := authz.NewMsgExec(grantee, []sdk.Msg{msg})

			_, err := input.App.AuthzKeeper.Exec(input.Ctx, &exec)
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)

			require.Equal(t, int64(50), input.BankKeeper.GetBalance(input.Ctx, delegator, sdk.DefaultBondDenom).Amount.Int64())
			delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
			if existing {
				require.NoError(t, err)
				require.Equal(t, sdkmath.LegacyNewDec(20), delegation.Shares)
			} else {
				require.ErrorIs(t, err, stakingtypes.ErrNoDelegation)
			}
		})
	}
}

func TestThirdPartyCannotUndelegateOrRedelegateVolunteer(t *testing.T) {
	for _, redelegate := range []bool{false, true} {
		name := "undelegate"
		if redelegate {
			name = "redelegate"
		}
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, true)
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			var msg sdk.Msg = stakingtypes.NewMsgUndelegate(delegator.String(), valAddr.String(), sdk.NewInt64Coin(sdk.DefaultBondDenom, 10))
			if redelegate {
				dst := sdk.ValAddress(testutil.Pks[2].Address())
				require.NoError(t, input.InitAccountWithCoins(sdk.AccAddress(dst),
					sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 100))))
				input.StakingHandler.CreateValidator(dst, testutil.Pks[2], sdkmath.NewInt(100), true)
				msg = stakingtypes.NewMsgBeginRedelegate(delegator.String(), valAddr.String(), dst.String(), sdk.NewInt64Coin(sdk.DefaultBondDenom, 10))
			}
			handler := input.App.MsgServiceRouter().Handler(msg)
			_, err := handler(input.Ctx, msg)
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
			delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, delegator, valAddr)
			require.NoError(t, err)
			require.Equal(t, sdkmath.LegacyNewDec(20), delegation.Shares)
		})
	}
}

func TestVolunteerOperatorCanIncreaseSelfDelegation(t *testing.T) {
	input, valAddr := volunteerFixture(t)
	operator := sdk.AccAddress(valAddr)
	require.NoError(t, input.InitAccountWithCoins(operator, sdk.NewCoins(sdk.NewInt64Coin(sdk.DefaultBondDenom, 10))))
	msg := testutil.NewMsgDelegate(operator, valAddr, sdkmath.NewInt(10))
	_, err := input.App.MsgServiceRouter().Handler(msg)(input.Ctx, msg)
	require.NoError(t, err)

	delegation, err := input.StakingKeeper.GetDelegation(input.Ctx, operator, valAddr)
	require.NoError(t, err)
	require.Equal(t, sdkmath.LegacyNewDec(110), delegation.Shares)
}
