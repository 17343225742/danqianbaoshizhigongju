// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {MockFeeOnTransferERC20} from "./MockFeeOnTransferERC20.sol";

/// @notice 在收税代币基础上补上真实 DTS.sol 暴露的 liquidityPair()/atmUsdtPair() 两个 getter,
/// 供 DtsAtmMarketMaker._dtsLiquidityPair()/_dtsAtmUsdtPair() 的 staticcall 探测测试使用。
contract MockDtsToken is MockFeeOnTransferERC20 {
    address public liquidityPair;
    address public atmUsdtPair;

    constructor(uint16 feeBps_) MockFeeOnTransferERC20("Mock DTS", "DTS", feeBps_) {}

    function setLiquidityPair(address pair) external {
        liquidityPair = pair;
    }

    function setAtmUsdtPair(address pair) external {
        atmUsdtPair = pair;
    }
}
