// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";

/// @notice 模拟 ATM/DTS 那种转账收税代币,普通 transfer/transferFrom 按 feeBps 扣税(税进合约自身销毁,
/// 这里简化为直接烧掉,不影响测试要验证的"合约必须用 before/after 余额差而不是相信名义金额"这个点)。
/// 白名单地址(isFeeExempt)转账不收税,用来模拟"资金地址已在白名单"的真实场景。
contract MockFeeOnTransferERC20 is ERC20 {
    uint16 public feeBps; // 例如 300 = 3%
    mapping(address => bool) public isFeeExempt;

    constructor(string memory name_, string memory symbol_, uint16 feeBps_) ERC20(name_, symbol_) {
        feeBps = feeBps_;
    }

    function mint(address to, uint256 amount) external {
        _mint(to, amount);
    }

    function setFeeExempt(address account, bool exempt) external {
        isFeeExempt[account] = exempt;
    }

    function setFeeBps(uint16 feeBps_) external {
        feeBps = feeBps_;
    }

    function _update(address from, address to, uint256 value) internal override {
        if (from == address(0) || to == address(0) || feeBps == 0 || isFeeExempt[from] || isFeeExempt[to]) {
            super._update(from, to, value);
            return;
        }
        uint256 fee = (value * feeBps) / 10_000;
        uint256 net = value - fee;
        super._update(from, address(0), fee); // 税直接销毁,简化模型
        super._update(from, to, net);
    }
}
