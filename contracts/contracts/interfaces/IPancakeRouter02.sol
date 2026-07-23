// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

/// @notice PancakeSwap V2 Router 里本合约需要用到的最小接口子集。
/// 只声明用到的函数,不引入完整的官方接口文件,降低耦合。
interface IPancakeRouter02 {
    /// @notice 精确输入兑换,兼容转账收税(fee-on-transfer)代币。
    /// ATM、DTS 均为转账收税代币,即便资金地址已在两边免税白名单、
    /// 实际执行时不会被扣税,仍统一走这个接口作防御性最佳实践——
    /// 万一未来白名单状态被意外变更,也不会因为用了不兼容的 swap 函数而导致资金卡在池子里。
    function swapExactTokensForTokensSupportingFeeOnTransferTokens(
        uint256 amountIn,
        uint256 amountOutMin,
        address[] calldata path,
        address to,
        uint256 deadline
    ) external;
}
