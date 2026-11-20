package precompile

import (
	"fmt"
	"maps"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	distributionkeeper "github.com/cosmos/cosmos-sdk/x/distribution/keeper"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	slashingkeeper "github.com/cosmos/cosmos-sdk/x/slashing/keeper"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	evmaddress "github.com/cosmos/evm/encoding/address"
	bankprecompile "github.com/cosmos/evm/precompiles/bank"
	"github.com/cosmos/evm/precompiles/bech32"
	distprecompile "github.com/cosmos/evm/precompiles/distribution"
	govprecompile "github.com/cosmos/evm/precompiles/gov"
	ics20precompile "github.com/cosmos/evm/precompiles/ics20"
	"github.com/cosmos/evm/precompiles/p256"
	slashingprecompile "github.com/cosmos/evm/precompiles/slashing"
	stakingprecompile "github.com/cosmos/evm/precompiles/staking"
	evmprecompiletypes "github.com/cosmos/evm/precompiles/types"
	evmkeeper "github.com/cosmos/evm/x/vm/keeper"

	ibctransferkeeper "github.com/cosmos/ibc-go/v10/modules/apps/transfer/keeper"
	channelkeeper "github.com/cosmos/ibc-go/v10/modules/core/04-channel/keeper"

	pauth "github.com/xpladev/xpla/precompile/auth"
	pbank "github.com/xpladev/xpla/precompile/bank"
	pwasm "github.com/xpladev/xpla/precompile/wasm"
	xplawasmkeeper "github.com/xpladev/xpla/x/wasm/keeper"
)

const bech32PrecompileBaseGas = 6_000

var PrecompiledAddressesXpla = []common.Address{
	pwasm.Address, pauth.Address,
}

// NewAvailableStaticPrecompiles returns the list of all available static precompiled contracts from Cosmos EVM.
// NOTE: this should only be used during initialization of the Keeper.
func NewAvailableStaticPrecompiles(
	stakingKeeper stakingkeeper.Keeper,
	stakingMsgServer stakingtypes.MsgServer,
	distributionKeeper distributionkeeper.Keeper,
	transferKeeper ibctransferkeeper.Keeper,
	channelKeeper *channelkeeper.Keeper,
	evmKeeper *evmkeeper.Keeper,
	govKeeper govkeeper.Keeper,
	slashingKeeper slashingkeeper.Keeper,
	wasmKeeper *xplawasmkeeper.Keeper,
	bk bankkeeper.BaseKeeper,
	authAk pauth.AccountKeeper,
	codec codec.Codec,
	opts ...evmprecompiletypes.Option,
) map[common.Address]vm.PrecompiledContract {
	options := defaultOptionals()
	for _, opt := range opts {
		opt(&options)
	}

	// Clone the mapping from the latest EVM fork.
	precompiles := maps.Clone(vm.PrecompiledContractsPrague)

	// secp256r1 precompile as per EIP-7212
	p256Precompile := &p256.Precompile{}

	bech32Precompile, err := bech32.NewPrecompile(bech32PrecompileBaseGas)
	if err != nil {
		panic(fmt.Errorf("failed to instantiate bech32 precompile: %w", err))
	}

	stakingPrecompile := stakingprecompile.NewPrecompile(
		stakingKeeper,
		stakingMsgServer,
		stakingkeeper.NewQuerier(&stakingKeeper),
		bk,
		options.AddressCodec,
	)
	stakingPrecompile.BalanceHandlerFactory = pbank.NewExactBalanceHandlerFactory(bk)

	distributionPrecompile := distprecompile.NewPrecompile(
		distributionKeeper,
		distributionkeeper.NewMsgServerImpl(distributionKeeper),
		distributionkeeper.NewQuerier(distributionKeeper),
		stakingKeeper,
		bk,
		options.AddressCodec,
	)
	distributionPrecompile.BalanceHandlerFactory = pbank.NewExactBalanceHandlerFactory(bk)

	ibcTransferPrecompile := ics20precompile.NewPrecompile(
		bk,
		stakingKeeper,
		transferKeeper,
		channelKeeper,
		MockERC20Keeper{},
	)
	ibcTransferPrecompile.BalanceHandlerFactory = pbank.NewExactBalanceHandlerFactory(bk)

	govPrecompile := govprecompile.NewPrecompile(
		govkeeper.NewMsgServerImpl(&govKeeper),
		govkeeper.NewQueryServer(&govKeeper),
		bk,
		codec,
		options.AddressCodec,
	)
	govPrecompile.BalanceHandlerFactory = pbank.NewExactBalanceHandlerFactory(bk)

	slashingPrecompile := slashingprecompile.NewPrecompile(
		slashingKeeper,
		slashingkeeper.NewMsgServerImpl(slashingKeeper),
		bk,
		options.ValidatorAddrCodec,
		options.ConsensusAddrCodec,
	)
	slashingPrecompile.BalanceHandlerFactory = pbank.NewExactBalanceHandlerFactory(bk)

	// Stateless precompiles
	precompiles[bech32Precompile.Address()] = bech32Precompile
	precompiles[p256Precompile.Address()] = p256Precompile

	// XPLA has no ERC-20 token pairs, so the Bank precompile returns no mapped coins.
	bankPrecompile := bankprecompile.NewPrecompile(bk, MockERC20Keeper{})
	precompiles[bankPrecompile.Address()] = bankPrecompile

	// Stateful precompiles
	precompiles[stakingPrecompile.Address()] = stakingPrecompile
	precompiles[distributionPrecompile.Address()] = distributionPrecompile
	precompiles[ibcTransferPrecompile.Address()] = ibcTransferPrecompile
	precompiles[govPrecompile.Address()] = govPrecompile
	precompiles[slashingPrecompile.Address()] = slashingPrecompile

	// xpla precompiles
	precompiles[pwasm.Address] = pwasm.NewPrecompiledWasm(xplawasmkeeper.NewMsgServerImpl(wasmKeeper), wasmKeeper, bk)
	precompiles[pauth.Address] = pauth.NewPrecompiledAuth(authAk, wasmKeeper)

	return precompiles
}

func defaultOptionals() evmprecompiletypes.Optionals {
	return evmprecompiletypes.Optionals{
		AddressCodec:       evmaddress.NewEvmCodec(sdk.GetConfig().GetBech32AccountAddrPrefix()),
		ValidatorAddrCodec: evmaddress.NewEvmCodec(sdk.GetConfig().GetBech32ValidatorAddrPrefix()),
		ConsensusAddrCodec: evmaddress.NewEvmCodec(sdk.GetConfig().GetBech32ConsensusAddrPrefix()),
	}
}
