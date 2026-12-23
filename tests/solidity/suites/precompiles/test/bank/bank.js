import hre from 'hardhat';
import {expect} from 'chai';
import bankAbi from 'cosmos-evm-contracts/abi/precompiles/bank/IBank.json' with { type: 'json' };
import { BANK_PRECOMPILE_ADDRESS } from '../common.js';

const { ethers } = await hre.network.connect();

describe('Bank', function () {
    it('omits native balances without an ERC-20 pair', async function () {
        const bank = await ethers.getContractAt(bankAbi, BANK_PRECOMPILE_ADDRESS);
        const [signer] = await ethers.getSigners();
        expect(await ethers.provider.getBalance(signer.address)).to.be.greaterThan(0n);
        expect(await bank.balances(signer.address)).to.have.lengthOf(0);
    });

    it('reports no supply for unregistered ERC-20 tokens', async function () {
        const bank = await ethers.getContractAt(bankAbi, BANK_PRECOMPILE_ADDRESS);
        expect(await bank.totalSupply()).to.have.lengthOf(0);
        expect(await bank.supplyOf(ethers.ZeroAddress)).to.equal(0n);
    });
});
