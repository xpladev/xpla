package keeper_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtestutil "github.com/cosmos/cosmos-sdk/x/gov/testutil"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	burnkeeper "github.com/xpladev/xpla/x/burn/keeper"
	burntypes "github.com/xpladev/xpla/x/burn/types"
)

type burnGovFixture struct {
	ctx      sdk.Context
	bank     bankkeeper.BaseKeeper
	gov      *govkeeper.Keeper
	burn     burnkeeper.Keeper
	hooks    burnkeeper.BankGovHooks
	msg      v1.MsgServer
	proposer sdk.AccAddress
	voter    sdk.AccAddress
	funds    sdk.Coins
}

func newBurnGovFixture(t *testing.T) *burnGovFixture {
	t.Helper()
	keys := storetypes.NewKVStoreKeys(authtypes.StoreKey, banktypes.StoreKey, govtypes.StoreKey, burntypes.StoreKey)
	ctx := testutil.DefaultContextWithKeys(keys, nil, nil).WithBlockTime(time.Unix(1_700_000_000, 0).UTC())
	enc := moduletestutil.MakeTestEncodingConfig()
	authtypes.RegisterInterfaces(enc.InterfaceRegistry)
	banktypes.RegisterInterfaces(enc.InterfaceRegistry)
	v1.RegisterInterfaces(enc.InterfaceRegistry)
	burntypes.RegisterInterfaces(enc.InterfaceRegistry)
	authority := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	ak := authkeeper.NewAccountKeeper(enc.Codec, runtime.NewKVStoreService(keys[authtypes.StoreKey]),
		authtypes.ProtoBaseAccount, map[string][]string{
			govtypes.ModuleName:  {authtypes.Burner},
			burntypes.ModuleName: {authtypes.Burner},
			"mint":               {authtypes.Minter},
		}, address.NewBech32Codec("cosmos"), "cosmos", authority)
	require.NoError(t, ak.Params.Set(ctx, authtypes.DefaultParams()))
	bk := bankkeeper.NewBaseKeeper(enc.Codec, runtime.NewKVStoreService(keys[banktypes.StoreKey]),
		ak, nil, authority, log.NewNopLogger())
	require.NoError(t, bk.SetParams(ctx, banktypes.DefaultParams()))
	voter := sdk.AccAddress(bytes.Repeat([]byte{1}, 20))
	valCodec := address.NewBech32Codec("cosmosvaloper")
	operator, err := valCodec.BytesToString(voter)
	require.NoError(t, err)
	validator := stakingtypes.Validator{
		OperatorAddress: operator, Status: stakingtypes.Bonded,
		Tokens: math.NewInt(100), DelegatorShares: math.LegacyNewDec(100),
	}
	sk := govtestutil.NewMockStakingKeeper(gomock.NewController(t))
	sk.EXPECT().ValidatorAddressCodec().Return(valCodec).AnyTimes()
	sk.EXPECT().TotalBondedTokens(gomock.Any()).Return(math.NewInt(100), nil).AnyTimes()
	sk.EXPECT().IterateBondedValidatorsByPower(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, cb func(int64, stakingtypes.ValidatorI) bool) error {
			cb(0, validator)
			return nil
		}).AnyTimes()
	sk.EXPECT().IterateDelegations(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	router := baseapp.NewMsgServiceRouter()
	router.SetInterfaceRegistry(enc.InterfaceRegistry)
	gk := govkeeper.NewKeeper(enc.Codec, runtime.NewKVStoreService(keys[govtypes.StoreKey]),
		ak, bk, sk, nil, router, govtypes.DefaultConfig(), authority)
	burn := burnkeeper.NewKeeper(enc.Codec, runtime.NewKVStoreService(keys[burntypes.StoreKey]), ak, bk, authority)
	hooks := burnkeeper.NewGovHooksForBurn(burn, bk, govkeeper.NewQueryServer(gk))
	gk.SetHooks(govtypes.NewMultiGovHooks(hooks))
	burntypes.RegisterMsgServer(router, burnkeeper.NewMsgServerImpl(burn))
	banktypes.RegisterMsgServer(router, bankkeeper.NewMsgServerImpl(bk))
	params := v1.DefaultParams()
	depositPeriod, votingPeriod, expeditedPeriod := time.Hour, 2*time.Hour, time.Hour
	params.MinDeposit = sdk.NewCoins(sdk.NewInt64Coin("stake", 100))
	params.ExpeditedMinDeposit = sdk.NewCoins(sdk.NewInt64Coin("stake", 200))
	params.MaxDepositPeriod, params.VotingPeriod, params.ExpeditedVotingPeriod = &depositPeriod, &votingPeriod, &expeditedPeriod
	params.BurnProposalDepositPrevote, params.BurnVoteQuorum, params.BurnVoteVeto = false, false, false
	require.NoError(t, gk.Params.Set(ctx, params))
	require.NoError(t, gk.ProposalID.Set(ctx, 1))
	proposer := sdk.AccAddress(bytes.Repeat([]byte{2}, 20))
	funds := sdk.NewCoins(sdk.NewInt64Coin("alpha", 1000), sdk.NewInt64Coin("beta", 1000), sdk.NewInt64Coin("stake", 10000))
	require.NoError(t, bk.MintCoins(ctx, "mint", funds))
	require.NoError(t, bk.SendCoinsFromModuleToAccount(ctx, "mint", proposer, funds))
	return &burnGovFixture{ctx: ctx, bank: bk, gov: gk, burn: burn, hooks: hooks,
		msg: govkeeper.NewMsgServerImpl(gk), proposer: proposer, voter: voter, funds: funds}
}

func (f *burnGovFixture) submit(t *testing.T, expedited bool, messages ...sdk.Msg) uint64 {
	t.Helper()
	deposit := int64(1)
	if expedited {
		deposit = 2
	}
	req, err := v1.NewMsgSubmitProposal(messages, sdk.NewCoins(sdk.NewInt64Coin("stake", deposit)),
		f.proposer.String(), "", "burn", "burn escrow", expedited)
	require.NoError(t, err)
	cache, write := f.ctx.CacheContext()
	res, err := f.msg.SubmitProposal(cache, req)
	require.NoError(t, err)
	write()
	return res.ProposalId
}

func (f *burnGovFixture) burnMessages() []sdk.Msg {
	return []sdk.Msg{
		&burntypes.MsgBurn{Authority: f.gov.GetAuthority(), Amount: sdk.NewCoins(sdk.NewInt64Coin("alpha", 30))},
		&burntypes.MsgBurn{Authority: f.gov.GetAuthority(), Amount: sdk.NewCoins(sdk.NewInt64Coin("alpha", 20), sdk.NewInt64Coin("beta", 70))},
	}
}

func (f *burnGovFixture) activate(t *testing.T, id uint64) {
	t.Helper()
	_, err := f.msg.Deposit(f.ctx, &v1.MsgDeposit{
		ProposalId: id, Depositor: f.proposer.String(), Amount: sdk.NewCoins(sdk.NewInt64Coin("stake", 200)),
	})
	require.NoError(t, err)
}

func (f *burnGovFixture) vote(t *testing.T, id uint64, option v1.VoteOption) {
	t.Helper()
	_, err := f.msg.Vote(f.ctx, &v1.MsgVote{ProposalId: id, Voter: f.voter.String(), Option: option})
	require.NoError(t, err)
}

func (f *burnGovFixture) expire(t *testing.T, id uint64) {
	t.Helper()
	proposal, err := f.gov.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	end := proposal.DepositEndTime
	if proposal.Status == v1.StatusVotingPeriod {
		end = proposal.VotingEndTime
	}
	f.ctx = f.ctx.WithBlockTime(end.Add(time.Second)).WithEventManager(sdk.NewEventManager())
	require.NoError(t, gov.EndBlocker(f.ctx, f.gov))
}

func escrowTotal() sdk.Coins {
	return sdk.NewCoins(sdk.NewInt64Coin("alpha", 50), sdk.NewInt64Coin("beta", 70))
}

func (f *burnGovFixture) balance() sdk.Coins {
	return f.bank.GetAllBalances(f.ctx, authtypes.NewModuleAddress(burntypes.ModuleName))
}

func burnEvents(ctx sdk.Context) sdk.Events {
	var events sdk.Events
	for _, event := range ctx.EventManager().Events() {
		if event.Type == banktypes.EventTypeCoinBurn {
			events = append(events, event)
		}
	}
	return events
}
