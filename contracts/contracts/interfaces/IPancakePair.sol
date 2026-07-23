// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

/// @notice PancakeSwap V2 Pair(标准 Uniswap V2 恒定乘积池)里本合约需要用到的最小接口子集,
/// 仅用于只读报价(getStats 里的实时价格展示),不涉及任何交易执行。
interface IPancakePair {
    function getReserves() external view returns (uint112 reserve0, uint112 reserve1, uint32 blockTimestampLast);
    function token0() external view returns (address);
    function token1() external view returns (address);
}
