// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";

/// @notice 极简 PancakeRouter 桩合约:按固定汇率(18位精度定点)把 path[0] 换成 path[path.length-1],
/// 可配置一个"输出侧税率"来模拟目标代币本身也收税、实际到账比表面算出来的 amountOut 少的场景——
/// 专门用来验证 DtsAtmMarketMaker 是否老老实实用 balanceOf 前后差值记账,而不是相信任何名义计算值。
/// 需要预先给本合约转入足够的输出代币余额模拟"池子储备"。
contract MockPancakeRouter {
    using SafeERC20 for IERC20;

    /// @dev rate 表示 1 单位 tokenIn 能换多少单位 tokenOut(18位精度定点,例如 1e18 = 1:1)。
    mapping(address => mapping(address => uint256)) public rateOf; // rateOf[tokenIn][tokenOut]

    /// @dev 模拟输出代币在到账环节再扣一道税(bps),验证调用方是否正确处理"到账比算出来的少"。
    uint16 public outputFeeBps;

    bool public shouldRevert;

    function setRate(address tokenIn, address tokenOut, uint256 rate) external {
        rateOf[tokenIn][tokenOut] = rate;
    }

    function setOutputFeeBps(uint16 bps) external {
        outputFeeBps = bps;
    }

    function setShouldRevert(bool v) external {
        shouldRevert = v;
    }

    function swapExactTokensForTokensSupportingFeeOnTransferTokens(
        uint256 amountIn,
        uint256 amountOutMin,
        address[] calldata path,
        address to,
        uint256 /* deadline */
    ) external {
        require(!shouldRevert, "MockRouter: forced revert");
        require(path.length >= 2, "MockRouter: bad path");
        address tokenIn = path[0];
        address tokenOut = path[path.length - 1];

        IERC20(tokenIn).safeTransferFrom(msg.sender, address(this), amountIn);

        uint256 rate = rateOf[tokenIn][tokenOut];
        require(rate > 0, "MockRouter: rate unset");
        uint256 grossOut = (amountIn * rate) / 1e18;
        uint256 netOut = grossOut - (grossOut * outputFeeBps) / 10_000;

        require(netOut >= amountOutMin, "MockRouter: INSUFFICIENT_OUTPUT_AMOUNT");
        IERC20(tokenOut).safeTransfer(to, netOut);
    }
}
