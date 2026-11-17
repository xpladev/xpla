package keeper_test

import (
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/cosmos/gogoproto/proto"
	hosttypes "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/host/types"
	icatypes "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	"github.com/stretchr/testify/require"

	"github.com/xpladev/xpla/tests/integration/testutil"
)

func TestICAHostExecutionRejectsVolunteerDelegation(t *testing.T) {
	for name, existing := range map[string]bool{"initial": false, "additional": true} {
		t.Run(name, func(t *testing.T) {
			input, valAddr := delegationEntryFixture(t, existing)
			delegator := sdk.AccAddress(testutil.Pks[1].Address())
			msg := testutil.NewMsgDelegate(delegator, valAddr, sdkmath.NewInt(10))
			const controllerPort = "icacontroller-volunteer-test"
			const channelID = "channel-7"
			metadata := icatypes.NewDefaultMetadataString("connection-0", "connection-0")
			input.App.IBCKeeper.ChannelKeeper.SetChannel(input.Ctx, icatypes.HostPortID, channelID, channeltypes.NewChannel(
				channeltypes.OPEN, channeltypes.ORDERED, channeltypes.NewCounterparty(controllerPort, channelID),
				[]string{"connection-0"}, metadata))
			input.App.ICAHostKeeper.SetParams(input.Ctx, hosttypes.Params{
				HostEnabled: true, AllowMessages: []string{sdk.MsgTypeURL(msg)},
			})
			input.App.ICAHostKeeper.SetInterchainAccountAddress(input.Ctx, "connection-0", controllerPort, delegator.String())
			txData, err := icatypes.SerializeCosmosTx(input.App.AppCodec(), []proto.Message{msg}, icatypes.EncodingProtobuf)
			require.NoError(t, err)
			data := icatypes.InterchainAccountPacketData{Type: icatypes.EXECUTE_TX, Data: txData}
			packet := channeltypes.Packet{
				Data: data.GetBytes(), SourcePort: controllerPort, SourceChannel: channelID,
				DestinationPort: icatypes.HostPortID, DestinationChannel: channelID,
			}

			_, err = input.App.ICAHostKeeper.OnRecvPacket(input.Ctx, packet)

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
