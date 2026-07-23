// SPDX-License-Identifier: MIT
pragma solidity ^0.8.28;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {Ownable2Step, Ownable} from "@openzeppelin/contracts/access/Ownable2Step.sol";
import {Pausable} from "@openzeppelin/contracts/utils/Pausable.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";

import {IPancakeRouter02} from "./interfaces/IPancakeRouter02.sol";
import {IPancakePair} from "./interfaces/IPancakePair.sol";

/// @title DtsAtmMarketMaker
/// @notice ATM/DTS 市值管理执行合约。合约本身绝对不承载任何策略逻辑——
/// 基准价计算、涨跌幅区间判断、2跳缓冲、自适应买卖金额等策略决策全部在链下 Go Keeper 完成,
/// 本合约只做三件事:①校验调用者是 keeper/owner ②按调用方给定的金额执行一笔具体的 ATM<->DTS
/// 兑换 ③记录统计。不做资金沉淀——transferFrom 拿到的代币在同一笔交易内立刻兑换,
/// 兑换结果直接打回资金地址(fundWallet),合约本身正常情况下不持有任何余额。
///
/// 风险控制取舍(已与项目方明确确认,照抄 safutoken 的宽松模式):
/// 不设单笔/单日硬上限、不强制最小滑点、无多签/timelock。executeBuy/executeSell 的
/// minOut 完全由调用方(链下策略引擎)决定,可以传0彻底关闭滑点保护。
///
/// 升级性:刻意做成不可升级(immutable)合约,不使用任何代理模式——本合约不做资金沉淀,
/// 不存在"必须保留状态连续性"的可升级理由;发现问题时的迁移路径是部署新合约+重新走一遍
/// 白名单/授权流程,比可升级代理引入的额外攻击面(owner 私钥泄露即可任意改变合约逻辑)更安全。
contract DtsAtmMarketMaker is Ownable2Step, Pausable, ReentrancyGuard {
    using SafeERC20 for IERC20;

    // ============ 不可变配置(部署时写死,永久不可改,从根源杜绝路径篡改风险) ============

    address public immutable atmToken;
    address public immutable dtsToken;
    /// @dev 仅用于金本位展示换算(getStats 里的 currentAtmPriceInUsdt),不参与任何真实兑换路径。
    address public immutable usdtToken;

    // ============ 可由 owner 调整的运行参数 ============

    /// @notice 资金地址:真正持有 ATM/DTS、对本合约做授权的地址。所有兑换的输入代币从这里转入,
    /// 兑换结果原路转回这里,资金全程在这个地址名下,本合约不托管资金。
    address public fundWallet;

    /// @notice 执行兑换用的 DEX Router 地址。
    address public pancakeRouter;

    /// @notice keeper 白名单:能调用 executeBuy/executeSell/pause 的地址集合。
    /// owner 本身始终拥有这些权限(见 onlyKeeperOrOwner),keeper 是额外授权给链下执行进程的角色。
    mapping(address => bool) public keepers;

    // ============ 累计统计 ============
    // 权威 gas 口径以 Keeper 自己用交易回执 gasUsed*effectiveGasPrice 计算的数值为准,
    // 这里的 totalGasCostWei 只是链上可自证的近似参考值,详见实现方案第五节说明。

    uint256 public totalAtmSpentBuying;
    uint256 public totalDtsBoughtFromBuy;
    uint256 public totalDtsSpentSelling;
    uint256 public totalAtmReceivedFromSell;
    uint256 public buyExecutionCount;
    uint256 public sellExecutionCount;
    uint256 public totalGasCostWei;
    uint256 public lastExecutionTimestamp;

    struct MarketMakerStats {
        uint256 totalAtmSpentBuying;
        uint256 totalDtsBoughtFromBuy;
        uint256 totalDtsSpentSelling;
        uint256 totalAtmReceivedFromSell;
        uint256 buyExecutionCount;
        uint256 sellExecutionCount;
        uint256 totalGasCostWei;
        uint256 currentDtsPriceInAtm; // 1 DTS 值多少 ATM(18位精度定点);池子未知/储备为0时返回0
        uint256 currentAtmPriceInUsdt; // 1 ATM 值多少 USDT(18位精度定点);池子未知/储备为0时返回0
        uint256 lastExecutionTimestamp;
        bool isPaused;
        address fundWallet;
    }

    event FundWalletUpdated(address indexed oldWallet, address indexed newWallet);
    event KeeperUpdated(address indexed keeper, bool enabled);
    event RouterUpdated(address indexed oldRouter, address indexed newRouter);
    event BuyExecuted(address indexed caller, uint256 atmIn, uint256 dtsOut, uint256 gasCostWei, uint256 timestamp);
    event SellExecuted(address indexed caller, uint256 dtsIn, uint256 atmOut, uint256 gasCostWei, uint256 timestamp);
    event EmergencyPauseTriggered(address indexed by);
    event EmergencyUnpaused(address indexed by);
    event StuckTokenRescued(address indexed token, address indexed to, uint256 amount);

    modifier onlyKeeperOrOwner() {
        require(keepers[msg.sender] || msg.sender == owner(), "MM: not keeper");
        _;
    }

    constructor(
        address initialOwner,
        address fundWallet_,
        address atmToken_,
        address dtsToken_,
        address usdtToken_,
        address pancakeRouter_
    ) Ownable(initialOwner) {
        require(fundWallet_ != address(0), "MM: fund wallet zero");
        require(atmToken_ != address(0) && dtsToken_ != address(0), "MM: token zero");
        require(atmToken_ != dtsToken_, "MM: atm==dts");
        require(pancakeRouter_ != address(0), "MM: router zero");
        // slither-disable-next-line missing-zero-check
        // usdtToken_ 故意不做零地址校验:它只用于 getStats() 的金本位展示报价,不参与任何真实
        // 兑换路径。传0地址是合法的部署选项(表示禁用USD价格展示),getStats() 里已有
        // `if (usdtToken != address(0))` 优雅降级,不会因此revert。

        fundWallet = fundWallet_;
        atmToken = atmToken_;
        dtsToken = dtsToken_;
        usdtToken = usdtToken_;
        pancakeRouter = pancakeRouter_;

        emit FundWalletUpdated(address(0), fundWallet_);
        emit RouterUpdated(address(0), pancakeRouter_);
    }

    // ============ 管理函数(仅 owner) ============

    function setFundWallet(address newWallet) external onlyOwner {
        require(newWallet != address(0), "MM: fund wallet zero");
        emit FundWalletUpdated(fundWallet, newWallet);
        fundWallet = newWallet;
    }

    function setKeeper(address keeper, bool enabled) external onlyOwner {
        require(keeper != address(0), "MM: keeper zero");
        keepers[keeper] = enabled;
        emit KeeperUpdated(keeper, enabled);
    }

    function setRouter(address newRouter) external onlyOwner {
        require(newRouter != address(0), "MM: router zero");
        emit RouterUpdated(pancakeRouter, newRouter);
        pancakeRouter = newRouter;
    }

    /// @notice 紧急暂停:owner 或任一 keeper 均可自行触发(便于 Keeper 自身异常检测做自我保护),
    /// 但只有 owner 能恢复。不引入 timelock/多签,纯轻量级开关,与"不加额外约束"的决策一致
    /// ——这不是业务限额,是止损开关。
    function pause() external onlyKeeperOrOwner {
        _pause();
        emit EmergencyPauseTriggered(msg.sender);
    }

    function unpause() external onlyOwner {
        _unpause();
        emit EmergencyUnpaused(msg.sender);
    }

    /// @notice 兜底捞回函数。本合约正常情况下不持币(executeBuy/executeSell 内瞬时持有,
    /// 单笔交易结束前已清空),这个函数只用于捞回误转入或极端异常场景下卡住的代币,
    /// 不是资金托管接口,不影响"资金自持在 fundWallet"的设计原则。
    function rescueStuckToken(address token, address to, uint256 amount) external onlyOwner {
        require(to != address(0), "MM: to zero");
        IERC20(token).safeTransfer(to, amount);
        emit StuckTokenRescued(token, to, amount);
    }

    // ============ 核心执行函数(仅 keeper/owner) ============

    /// @notice 用 ATM 买入 DTS。amountIn/minOut 完全由调用方(链下策略引擎)决定,
    /// 本合约不做任何业务层面的金额/滑点上限校验——这是已与项目方明确确认的风险取舍
    /// (完全照抄 safutoken 的宽松模式),所有策略约束在 Keeper 侧完成,合约只负责如实执行。
    function executeBuy(uint256 atmAmountIn, uint256 minDtsOut)
        external
        onlyKeeperOrOwner
        whenNotPaused
        nonReentrant
        returns (uint256 dtsOut)
    {
        require(atmAmountIn > 0, "MM: amount zero"); // 合法性校验,非业务限额
        address fw = fundWallet;

        uint256 gasStart = gasleft();

        // slither-disable-next-line arbitrary-send-erc20
        // 已审查:fw 是 owner 配置的资金地址(非用户输入),本函数受 onlyKeeperOrOwner 门禁,
        // "代持已授权地址执行交易"正是本合约的核心用途,不是漏洞。
        IERC20(atmToken).safeTransferFrom(fw, address(this), atmAmountIn);
        // 转账收税代币实际到账量可能小于名义 atmAmountIn(资金地址未在税收白名单时),
        // 用 balanceOf 读取真实值做 approve/swap,避免因余额不足而 revert。
        // 资金地址已在白名单时 actualAtmIn == atmAmountIn,行为与原逻辑完全一致。
        uint256 actualAtmIn = IERC20(atmToken).balanceOf(address(this));
        IERC20(atmToken).forceApprove(pancakeRouter, actualAtmIn);

        address[] memory path = new address[](2);
        path[0] = atmToken;
        path[1] = dtsToken;

        uint256 dtsBefore = IERC20(dtsToken).balanceOf(fw);
        IPancakeRouter02(pancakeRouter).swapExactTokensForTokensSupportingFeeOnTransferTokens(
            actualAtmIn, minDtsOut, path, fw, block.timestamp
        );
        dtsOut = IERC20(dtsToken).balanceOf(fw) - dtsBefore;

        totalAtmSpentBuying += atmAmountIn;
        totalDtsBoughtFromBuy += dtsOut;
        buyExecutionCount += 1;
        lastExecutionTimestamp = block.timestamp;

        uint256 gasCostWei = _estimateGasCostWei(gasStart);
        totalGasCostWei += gasCostWei;

        emit BuyExecuted(msg.sender, atmAmountIn, dtsOut, gasCostWei, block.timestamp);
    }

    /// @notice 卖出 DTS 得到 ATM。逻辑与 executeBuy 完全对称。
    function executeSell(uint256 dtsAmountIn, uint256 minAtmOut)
        external
        onlyKeeperOrOwner
        whenNotPaused
        nonReentrant
        returns (uint256 atmOut)
    {
        require(dtsAmountIn > 0, "MM: amount zero");
        address fw = fundWallet;

        uint256 gasStart = gasleft();

        // slither-disable-next-line arbitrary-send-erc20
        // 已审查:理由同 executeBuy。
        IERC20(dtsToken).safeTransferFrom(fw, address(this), dtsAmountIn);
        // 同 executeBuy:用 balanceOf 读取实际到账量,兼容转账收税场景。
        uint256 actualDtsIn = IERC20(dtsToken).balanceOf(address(this));
        IERC20(dtsToken).forceApprove(pancakeRouter, actualDtsIn);

        address[] memory path = new address[](2);
        path[0] = dtsToken;
        path[1] = atmToken;

        uint256 atmBefore = IERC20(atmToken).balanceOf(fw);
        IPancakeRouter02(pancakeRouter).swapExactTokensForTokensSupportingFeeOnTransferTokens(
            actualDtsIn, minAtmOut, path, fw, block.timestamp
        );
        atmOut = IERC20(atmToken).balanceOf(fw) - atmBefore;

        totalDtsSpentSelling += dtsAmountIn;
        totalAtmReceivedFromSell += atmOut;
        sellExecutionCount += 1;
        lastExecutionTimestamp = block.timestamp;

        uint256 gasCostWei = _estimateGasCostWei(gasStart);
        totalGasCostWei += gasCostWei;

        emit SellExecuted(msg.sender, dtsAmountIn, atmOut, gasCostWei, block.timestamp);
    }

    // ============ 只读查询 ============

    /// @notice 仿 safutoken getAllParams 风格的一站式统计读取,但不含任何策略参数——
    /// 基准价/区间/买卖金额区间/时间间隔等策略参数只存在于 Keeper 配置里,合约里完全没有。
    function getStats() external view returns (MarketMakerStats memory s) {
        s.totalAtmSpentBuying = totalAtmSpentBuying;
        s.totalDtsBoughtFromBuy = totalDtsBoughtFromBuy;
        s.totalDtsSpentSelling = totalDtsSpentSelling;
        s.totalAtmReceivedFromSell = totalAtmReceivedFromSell;
        s.buyExecutionCount = buyExecutionCount;
        s.sellExecutionCount = sellExecutionCount;
        s.totalGasCostWei = totalGasCostWei;
        s.lastExecutionTimestamp = lastExecutionTimestamp;
        s.isPaused = paused();
        s.fundWallet = fundWallet;

        address dtsAtmPair = _dtsLiquidityPair();
        if (dtsAtmPair != address(0)) {
            s.currentDtsPriceInAtm = _quotePrice(dtsAtmPair, dtsToken, atmToken);
        }
        if (usdtToken != address(0)) {
            address atmUPair = _dtsAtmUsdtPair();
            if (atmUPair != address(0)) {
                s.currentAtmPriceInUsdt = _quotePrice(atmUPair, atmToken, usdtToken);
            }
        }
    }

    // ============ 内部工具函数 ============

    function _estimateGasCostWei(uint256 gasStart) private view returns (uint256) {
        // 近似值,权威口径由 Keeper 用交易回执的 gasUsed*effectiveGasPrice 计算(见实现方案第五节)。
        // +21000 补偿交易本身的基础 gas(gasStart 采样时那部分已经消耗掉,measure不到)。
        return (gasStart - gasleft() + 21000) * tx.gasprice;
    }

    /// @dev 动态从 DTS 合约自身读取 DTS/ATM 主池地址,不在本合约里重复存一份独立配置——
    /// 参照 DTS.sol 自己的设计哲学(它的 IGameLogicVaultReader 同样是动态读取而非重复配置,
    /// 注释原话是"避免两处配置各改各的、又出现类似这次的地址错配坑"),这里沿用同样的思路。
    /// 用 staticcall 优雅降级:万一 DTS 合约 ABI 变化或调用失败,getStats() 只是价格字段返回0,
    /// 不会连带 revert 整个统计查询。
    function _dtsLiquidityPair() private view returns (address) {
        (bool ok, bytes memory data) = dtsToken.staticcall(abi.encodeWithSignature("liquidityPair()"));
        if (!ok || data.length < 32) return address(0);
        return abi.decode(data, (address));
    }

    /// @dev 同上,动态读取 DTS 合约里登记的 ATM/USDT 参考池地址,金本位展示复用同一个价格源,
    /// 避免自己再维护一份可能跟 DTS 那边不一致的池子地址。
    function _dtsAtmUsdtPair() private view returns (address) {
        (bool ok, bytes memory data) = dtsToken.staticcall(abi.encodeWithSignature("atmUsdtPair()"));
        if (!ok || data.length < 32) return address(0);
        return abi.decode(data, (address));
    }

    /// @dev 纯只读报价:1 单位 base 值多少 quote。假设两边代币都是18位精度——
    /// ATM/DTS/BSC-USDT 在本项目场景下均为18位,这不是通用工具函数,只服务于本合约的固定场景。
    /// 显式校验 pair 的 token0/token1 确实分别是 base/quote(而不是只看 base 一边就假设另一边
    /// 一定是 quote)——万一动态读到的池子地址配置错误、实际不包含预期的 quote 代币,
    /// 直接返回0(池子不存在/流动性被抽干时同样返回0),不会算出一个看似正常但语义错误的比价。
    function _quotePrice(address pair, address base, address quote) private view returns (uint256 price) {
        (uint112 r0, uint112 r1,) = IPancakePair(pair).getReserves();
        address token0 = IPancakePair(pair).token0();
        address token1 = IPancakePair(pair).token1();

        uint256 rBase;
        uint256 rQuote;
        if (token0 == base && token1 == quote) {
            (rBase, rQuote) = (uint256(r0), uint256(r1));
        } else if (token1 == base && token0 == quote) {
            (rBase, rQuote) = (uint256(r1), uint256(r0));
        } else {
            return 0;
        }

        if (rBase == 0) return 0;
        price = (rQuote * 1e18) / rBase;
    }
}
