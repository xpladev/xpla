import hre from 'hardhat'
import { expect } from 'chai'
import {
  WASM_PRECOMPILE_ADDRESS,
  LARGE_GAS_LIMIT,
  findEvent,
} from '../common.js'

const { ethers } = await hre.network.connect()
const COUNTER_WASM_CODE_ID = BigInt(process.env.COUNTER_WASM_CODE_ID ?? '1')

describe('native wasm precompile accounting', function () {
  let wasm

  before(async function () {
    wasm = await ethers.getContractAt('IWasm', WASM_PRECOMPILE_ADDRESS)
  })

  async function instantiateFreshCounter() {
    const [deployer] = await ethers.getSigners()
    const receipt = await (await wasm.instantiateContract(
      deployer.address,
      ethers.ZeroAddress,
      COUNTER_WASM_CODE_ID,
      'fresh_counter',
      ethers.toUtf8Bytes('{}'),
      [],
      { gasLimit: LARGE_GAS_LIMIT }
    )).wait()
    const event = findEvent(receipt.logs, wasm.interface, 'InstantiateContract')
    expect(event, 'InstantiateContract event must be emitted').to.exist
    return event.args.contractAddress
  }

  async function getCounter(address) {
    const data = await wasm.smartContractState.staticCall(
      address,
      ethers.toUtf8Bytes('{"get_count":{}}')
    )
    const decoded = JSON.parse(ethers.toUtf8String(data))
    return BigInt(decoded.counter ?? decoded.count)
  }

  async function expectNoWasmLogs(receipt) {
    expect(receipt.logs.filter(
      (log) => log.address.toLowerCase() === WASM_PRECOMPILE_ADDRESS.toLowerCase()
    )).to.have.length(0)
    expect(await ethers.provider.getLogs({
      address: WASM_PRECOMPILE_ADDRESS,
      fromBlock: receipt.blockNumber,
      toBlock: receipt.blockNumber,
    })).to.have.length(0)
  }

  it('keeps native funds accounting visible after wasm execution', async function () {
    const [deployer] = await ethers.getSigners()
    const Caller = await ethers.getContractFactory('NativeWasmCaller')
    const caller = await Caller.deploy()
    await caller.waitForDeployment()
    const counter = await instantiateFreshCounter()
    const amount = ethers.parseEther('1')
    await (await deployer.sendTransaction({
      to: await caller.getAddress(),
      value: amount,
    })).wait()

    await (await caller.executeWasmNativeFundsAndAssertBalance(
      counter,
      ethers.toUtf8Bytes('{"increment":{}}'),
      amount,
      { gasLimit: LARGE_GAS_LIMIT }
    )).wait()

    expect(await getCounter(counter)).to.equal(3n)
    expect(await wasm.balance.staticCall(counter, 'axpla')).to.equal(amount)
    expect(await ethers.provider.getBalance(await caller.getAddress())).to.equal(0n)
  })

  it('settles regular SDK gas exhaustion and discards the Wasm cache', async function () {
    const Caller = await ethers.getContractFactory('NativeWasmCaller')
    const caller = await Caller.deploy()
    await caller.waitForDeployment()
    const successCounter = await instantiateFreshCounter()
    const successReceipt = await (await caller.tryExecuteWasmSDKGas(
      successCounter, 1_000_000n, { gasLimit: 2_000_000n }
    )).wait()
    const success = findEvent(successReceipt.logs, caller.interface, 'WasmFundsCallResult')
    expect(success.args.success).to.equal(true)
    expect(await getCounter(successCounter)).to.equal(3n)

    const failedCounter = await instantiateFreshCounter()
    const budget = 150_000n
    const receipt = await (await caller.tryExecuteWasmSDKGas(
      failedCounter, budget, { gasLimit: 2_000_000n }
    )).wait()
    expect(receipt.status).to.equal(1)
    const result = findEvent(receipt.logs, caller.interface, 'WasmFundsCallResult')
    const gas = findEvent(receipt.logs, caller.interface, 'WasmFundsGasProbe')
    expect(result.args.success).to.equal(false)
    expect(result.args.returnData).to.equal('0x')
    const used = gas.args.gasBeforeCall - gas.args.gasAfterCall
    expect(used >= budget).to.equal(true)
    expect(used < budget + 10_000n).to.equal(true)
    expect(gas.args.gasAfterCall > 1_000_000n).to.equal(true)
    expect(await getCounter(failedCounter)).to.equal(0n)
    await expectNoWasmLogs(receipt)
  })

  it('preserves regular wasm errors and discards native funds and logs', async function () {
    const [deployer] = await ethers.getSigners()
    const Caller = await ethers.getContractFactory('NativeWasmCaller')
    const caller = await Caller.deploy()
    await caller.waitForDeployment()
    const counter = await instantiateFreshCounter()
    const sender = await caller.getAddress()
    const amount = ethers.parseEther('1')
    await (await deployer.sendTransaction({ to: sender, value: amount })).wait()
    const senderBefore = await ethers.provider.getBalance(sender)
    const counterBefore = await wasm.balance.staticCall(counter, 'axpla')

    const receipt = await (await caller.tryExecuteWasmFunds(
      counter,
      ethers.toUtf8Bytes('{"unknown_execute_variant":{}}'),
      amount,
      { gasLimit: LARGE_GAS_LIMIT }
    )).wait()
    const result = findEvent(receipt.logs, caller.interface, 'WasmFundsCallResult')
    expect(result.args.success).to.equal(false)
    expect(ethers.dataSlice(result.args.returnData, 0, 4)).to.equal('0x08c379a0')
    const [reason] = ethers.AbiCoder.defaultAbiCoder().decode(
      ['string'],
      ethers.dataSlice(result.args.returnData, 4)
    )
    expect(reason).to.include('unknown variant')
    expect(reason.toLowerCase()).not.to.include('out of gas')
    const gas = findEvent(receipt.logs, caller.interface, 'WasmFundsGasProbe')
    expect(gas.args.gasAfterCall > gas.args.gasBeforeCall / 2n).to.equal(true)
    expect(receipt.gasUsed >= gas.args.gasBeforeCall - gas.args.gasAfterCall).to.equal(true)
    expect(await ethers.provider.getBalance(sender)).to.equal(senderBefore)
    expect(await wasm.balance.staticCall(counter, 'axpla')).to.equal(counterBefore)
    expect(await getCounter(counter)).to.equal(0n)
    await expectNoWasmLogs(receipt)
  })
})
