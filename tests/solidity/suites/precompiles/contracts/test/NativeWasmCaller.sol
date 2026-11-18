// SPDX-License-Identifier: MIT
pragma solidity ^0.8.18;

import {Coin} from "cosmos-evm-contracts/precompiles/common/Types.sol";
import {IWasm, WASM_PRECOMPILE_ADDRESS} from "../xpla/wasm/IWasm.sol";

contract NativeWasmCaller {
    IWasm private constant WASM = IWasm(WASM_PRECOMPILE_ADDRESS);

    event WasmFundsGasProbe(uint256 gasBeforeCall, uint256 gasAfterCall);
    event WasmFundsCallResult(bool success, bytes returnData);

    receive() external payable {}

    function tryExecuteWasmFunds(
        address wasmContract,
        bytes calldata wasmMsg,
        uint256 amount
    ) external returns (bool success, bytes memory returnData) {
        Coin[] memory funds = new Coin[](1);
        funds[0] = Coin({denom: "axpla", amount: amount});
        uint256 gasBeforeCall = gasleft();
        (success, returnData) = WASM_PRECOMPILE_ADDRESS.call(
            abi.encodeCall(
                IWasm.executeContract,
                (address(this), wasmContract, wasmMsg, funds)
            )
        );
        emit WasmFundsGasProbe(gasBeforeCall, gasleft());
        emit WasmFundsCallResult(success, returnData);
    }

    function tryExecuteWasmSDKGas(
        address wasmContract,
        uint256 gasBudget
    ) external returns (bool success, bytes memory returnData) {
        Coin[] memory funds = new Coin[](0);
        bytes memory input = abi.encodeCall(
            IWasm.executeContract,
            (address(this), wasmContract, bytes('{"increment":{}}'), funds)
        );
        uint256 gasBeforeCall = gasleft();
        (success, returnData) = WASM_PRECOMPILE_ADDRESS.call{gas: gasBudget}(input);
        emit WasmFundsGasProbe(gasBeforeCall, gasleft());
        emit WasmFundsCallResult(success, returnData);
    }

    function executeWasmNativeFundsAndAssertBalance(
        address wasmContract,
        bytes calldata wasmMsg,
        uint256 nativeAmount
    ) external {
        uint256 senderBalanceBefore = address(this).balance;
        uint256 wasmBalanceBefore = WASM.balance(wasmContract, "axpla");
        require(senderBalanceBefore >= nativeAmount, "insufficient native seed");

        Coin[] memory funds = new Coin[](1);
        funds[0] = Coin({denom: "axpla", amount: nativeAmount});
        WASM.executeContract(address(this), wasmContract, wasmMsg, funds);

        require(
            address(this).balance == senderBalanceBefore - nativeAmount,
            "native sender balance not updated"
        );
        require(
            WASM.balance(wasmContract, "axpla") == wasmBalanceBefore + nativeAmount,
            "native wasm balance not updated"
        );
    }
}
