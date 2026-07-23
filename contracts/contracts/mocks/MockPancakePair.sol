// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

/// @notice 极简 PancakePair 桩合约,只实现 getStats() 报价逻辑需要的三个只读函数。
/// 储备值可自由设置,用来测试各种价格计算和"储备为0"的边界情况。
contract MockPancakePair {
    address public token0;
    address public token1;
    uint112 public reserve0;
    uint112 public reserve1;

    constructor(address token0_, address token1_) {
        // 与真实 PancakeSwap 一致:按地址大小排序决定 token0/token1,这里为测试简单起见按传入顺序。
        token0 = token0_;
        token1 = token1_;
    }

    function setReserves(uint112 r0, uint112 r1) external {
        reserve0 = r0;
        reserve1 = r1;
    }

    function getReserves() external view returns (uint112, uint112, uint32) {
        return (reserve0, reserve1, uint32(block.timestamp));
    }
}
