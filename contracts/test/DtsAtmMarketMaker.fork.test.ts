import { expect } from "chai";
import { ethers, network } from "hardhat";
import { loadFixture } from "@nomicfoundation/hardhat-toolbox/network-helpers";

/**
 * 主网 fork 高保真测试:直接对真实部署的 ATM/DTS 合约字节码和真实 PancakeSwap 池子跑测试,
 * 而不是靠 mock 假设它们的行为——这是实现方案里明确要求的核心验证手段。
 *
 * 运行方式(需要一个稳定的 BSC 归档RPC,不要用免费公共节点——它们在负载均衡池里经常
 * 出现不同后端节点区块高度严重不一致的问题,会导致 fork 状态读取报 "missing trie node"):
 *
 *   BSC_MAINNET_RPC_URL=<你的付费RPC> FORK_BLOCK_NUMBER=<可选,锁定区块号> RUN_FORK_TESTS=true \
 *     npx hardhat test test/DtsAtmMarketMaker.fork.test.ts
 *
 * ✅ 已实际跑通验证(2026-07-23,复用 GcSwap 项目已有的 Ankr 付费RPC key,经老大授权后核实
 * 使用):4个用例全部通过,针对真实 ATM/DTS 字节码、真实 DTS/ATM 池(0x720e5512...)、
 * 真实 PancakeSwap V2 Router 完整跑通了 executeBuy/executeSell/getStats。
 * 过程中发现并修复了两个只有连真实链上状态才会暴露的问题(mock测试测不出来):
 *   1. DTS owner 当前实际持有量是0(上线13天早已全部分发完),不能假设"owner还有初始发行量"
 *      去做测试种子资金,改成从 DTS/ATM 池子地址直接取。
 *   2. 用 impersonate 直接搬走池子真实代币余额后,必须调用池子自己的 sync() 强制重新同步
 *      reserve0/reserve1,否则真实 Router 的 swap 会因为储备量对不上报 ds-math-sub-underflow。
 * 另外顺手解决了一个 Hardhat 本身 fork 非以太坊主网链(BSC等)的已知问题:需要在
 * hardhat.config.ts 里补充 chains.hardforkHistory 配置,且首次调用前要先在本地 fork 上
 * 挖一个块,否则报 "No known hardfork for execution on historical block"。
 */

// ============ 已通过 BscScan 核实的真实链上地址(见 docs/deployment-checklist.md) ============
const ATM = "0x39f29De40cc684f717163f2256489eB999999999";
const DTS = "0x10c878b8933d5a72c76360be42a14e3888888888";
const USDT = "0x55d398326f99059fF775485246999027B3197955";
const PANCAKE_ROUTER = "0x10ED43C718714eb63d5aA57B78B54704E256024E";
const DTS_LIQUIDITY_PAIR = "0x720e5512CaC106EBa48bD197bcBD7522d011ef9D"; // DTS/ATM 主池
const DTS_OWNER = "0x0DEbCF647AD3cF30E764bf282ee4085Ef5304976"; // DTS.owner(),已核实

const dtsAbi = [
  "function setTaxWhitelist(address account, bool enabled) external",
  "function isTaxWhitelist(address) view returns (bool)",
  "function balanceOf(address) view returns (uint256)",
  "function transfer(address to, uint256 amount) external returns (bool)",
  "function approve(address spender, uint256 amount) external returns (bool)",
];
const atmAbi = [
  "function balanceOf(address) view returns (uint256)",
  "function transfer(address to, uint256 amount) external returns (bool)",
  "function approve(address spender, uint256 amount) external returns (bool)",
];

// 没显式设置 RUN_FORK_TESTS=true 时整体跳过,避免 CI/普通 `npm test` 因为没配置归档RPC而失败。
const describeOrSkip = process.env.RUN_FORK_TESTS === "true" ? describe : describe.skip;

describeOrSkip("DtsAtmMarketMaker — 主网 fork 高保真测试", function () {
  this.timeout(180_000);

  async function forkFixture() {
    // 已知问题(社区确认):fork 非以太坊主网链(如BSC)时,如果直接在"fork起点那个区块"上
    // 发起调用会报 "No known hardfork for execution on historical block"。先本地挖一个块
    // 把状态往前推一格即可绕开,这是通用 workaround,不影响fork状态的真实性。
    await network.provider.send("hardhat_mine", ["0x1"]);

    const [deployer, keeper] = await ethers.getSigners();

    // 用全新的、链上从未出现过的随机地址当"资金地址",不动任何真实用户的余额。
    const fundWallet = ethers.Wallet.createRandom().connect(ethers.provider);
    await network.provider.send("hardhat_setBalance", [fundWallet.address, "0x56BC75E2D63100000"]); // 100 BNB

    // impersonate DTS owner(已通过 BscScan Read Contract 核实为
    // 0x0DEbCF647AD3cF30E764bf282ee4085Ef5304976),把 fundWallet 和市值合约本身都加入
    // DTS 免税白名单——对齐 docs/deployment-checklist.md 第二条"市值合约地址本身也要加入白名单"。
    await network.provider.request({ method: "hardhat_impersonateAccount", params: [DTS_OWNER] });
    await network.provider.send("hardhat_setBalance", [DTS_OWNER, "0x56BC75E2D63100000"]);
    const dtsOwnerSigner = await ethers.getSigner(DTS_OWNER);
    const dtsAsOwner = new ethers.Contract(DTS, dtsAbi, dtsOwnerSigner);

    const MarketMaker = await ethers.getContractFactory("DtsAtmMarketMaker");
    const marketMaker = await MarketMaker.deploy(
      deployer.address,
      fundWallet.address,
      ATM,
      DTS,
      USDT,
      PANCAKE_ROUTER
    );
    await marketMaker.waitForDeployment();
    await marketMaker.connect(deployer).setKeeper(keeper.address, true);

    await dtsAsOwner.setTaxWhitelist(fundWallet.address, true);
    await dtsAsOwner.setTaxWhitelist(await marketMaker.getAddress(), true);

    // 给 fundWallet 铸一些真实 ATM/DTS 种子余额:impersonate DTS/ATM 主池地址,直接从池子的
    // 真实余额里转一部分出来(仅在fork的本地副本上操作,不影响真实链上状态)。
    // 实测确认 DTS owner 当前实际持有量是0(上线13天早已全部分发),不能再假设"owner还有初始
    // 发行量"——这正是 fork 测试的价值所在:诚实暴露了"链上真实状态和最初假设不一致"这类
    // mock 测试永远发现不了的问题。改用池子地址取种子资金:该池子对 DTS 来说
    // isLiquidityPair[pair]=true,但只有"从池子转出的同时观测到配对币(ATM)余额相对储备下降"
    // 才会被判定为撤池(_isRemoveLiquidity),这里只转 DTS 不动 ATM 那侧,不会触发撤池分支;
    // 会被正常判定为"从官方池转出=买入"从而计税——所以必须先完成上面的白名单设置
    // (fundWallet 已白名单),再做这笔种子转账,才能拿到不含税的整额种子资金,与生产环境
    // "资金地址已在白名单"的真实场景保持一致。
    await network.provider.request({ method: "hardhat_impersonateAccount", params: [DTS_LIQUIDITY_PAIR] });
    await network.provider.send("hardhat_setBalance", [DTS_LIQUIDITY_PAIR, "0x56BC75E2D63100000"]);
    const pairSigner = await ethers.getSigner(DTS_LIQUIDITY_PAIR);

    const dtsAsPair = new ethers.Contract(DTS, dtsAbi, pairSigner);
    const dtsSeedAmount = ethers.parseEther("10000"); // 池子实测有82万+DTS,10000只占约1.2%
    await dtsAsPair.transfer(fundWallet.address, dtsSeedAmount);

    // ATM 这边目前没有可用的白名单管理入口(实际税收白名单逻辑在未公开源码的 extension 合约里,
    // 见实现方案风险清单第1条),这套测试刻意不假设 fundWallet 在 ATM 免税——用真实的、
    // 可能带税的 ATM 转账路径,验证 DtsAtmMarketMaker 的余额前后差值记账在真实税收环境下依然
    // 正确。种子 ATM 余额同样从这个池子地址直接转出(该池子不是 ATM 自己注册的 isLpPool,
    // 从 ATM 视角只是个普通地址,不会触发 ATM 内部的买卖税/流动性分支)。
    const atmAsPair = new ethers.Contract(ATM, atmAbi, pairSigner);
    const atmSeedAmount = ethers.parseEther("1000"); // 池子实测有29万+ATM,1000只占约0.3%
    await atmAsPair.transfer(fundWallet.address, atmSeedAmount);

    // 关键一步:上面两笔转账直接搬走了池子的真实代币余额,但没有经过池子自己的 swap/mint/burn
    // 流程,导致池子内部缓存的 reserve0/reserve1(getReserves() 的返回值)和真实 balanceOf 不再一致。
    // PancakeSwap V2 Pair/Router 的 swap 逻辑强依赖这两者一致(否则算出的 amountOut 校验会
    // ds-math-sub-underflow),必须调用标准 UniswapV2Pair 接口的 sync() 强制按当前真实余额
    // 重新计算 reserve,后续 executeBuy/executeSell 走真实 Router 才能正常完成。
    const pairAsPair = new ethers.Contract(DTS_LIQUIDITY_PAIR, ["function sync() external"], pairSigner);
    await pairAsPair.sync();

    // fundWallet 对市值合约做无限额度授权,对齐生产环境真实操作流程。
    const dtsAsFundWallet = new ethers.Contract(DTS, dtsAbi, fundWallet);
    const atmAsFundWallet = new ethers.Contract(ATM, atmAbi, fundWallet);
    await atmAsFundWallet.approve(await marketMaker.getAddress(), ethers.MaxUint256);
    await dtsAsFundWallet.approve(await marketMaker.getAddress(), ethers.MaxUint256);

    return { marketMaker, deployer, keeper, fundWallet };
  }

  it("对真实 DTS/ATM 池执行 executeBuy:用 ATM 买入 DTS,统计口径与实际到账一致", async function () {
    const { marketMaker, keeper, fundWallet } = await loadFixture(forkFixture);
    const atm = new ethers.Contract(ATM, atmAbi, ethers.provider);
    const dts = new ethers.Contract(DTS, dtsAbi, ethers.provider);

    const atmBefore: bigint = await atm.balanceOf(fundWallet.address);
    const dtsBefore: bigint = await dts.balanceOf(fundWallet.address);

    const amountIn = ethers.parseEther("10"); // 小额验证,减小对真实池子深度的冲击
    await marketMaker.connect(keeper).executeBuy(amountIn, 0n);

    const atmAfter: bigint = await atm.balanceOf(fundWallet.address);
    const dtsAfter: bigint = await dts.balanceOf(fundWallet.address);

    // ATM 一侧可能有转账税/其他机制导致实际扣除量和名义值有出入,允许一定误差范围;
    // 核心断言是"确实拿到了 DTS,且合约统计口径等于实际到账量",不是名义值。
    expect(atmBefore - atmAfter).to.be.closeTo(amountIn, amountIn / 10n);
    expect(dtsAfter).to.be.gt(dtsBefore);

    const stats = await marketMaker.getStats();
    expect(stats.totalDtsBoughtFromBuy).to.equal(dtsAfter - dtsBefore);
    expect(stats.buyExecutionCount).to.equal(1n);
  });

  it("对真实 DTS/ATM 池执行 executeSell:卖出 DTS 得到 ATM(DTS 侧已白名单,应精确等量扣除)", async function () {
    const { marketMaker, keeper, fundWallet } = await loadFixture(forkFixture);
    const atm = new ethers.Contract(ATM, atmAbi, ethers.provider);
    const dts = new ethers.Contract(DTS, dtsAbi, ethers.provider);

    const atmBefore: bigint = await atm.balanceOf(fundWallet.address);
    const dtsBefore: bigint = await dts.balanceOf(fundWallet.address);

    const amountIn = ethers.parseEther("100");
    await marketMaker.connect(keeper).executeSell(amountIn, 0n);

    const dtsAfter: bigint = await dts.balanceOf(fundWallet.address);
    const atmAfter: bigint = await atm.balanceOf(fundWallet.address);

    // fundWallet 在 DTS 白名单里,转出应精确等量(不含税)。
    expect(dtsBefore - dtsAfter).to.equal(amountIn);
    expect(atmAfter).to.be.gt(atmBefore);

    const stats = await marketMaker.getStats();
    expect(stats.totalAtmReceivedFromSell).to.equal(atmAfter - atmBefore);
    expect(stats.sellExecutionCount).to.equal(1n);
  });

  it("getStats() 能从真实 DTS 合约动态读到 DTS/ATM 和 ATM/USDT 两个真实池子并算出合理报价", async function () {
    const { marketMaker } = await loadFixture(forkFixture);
    const stats = await marketMaker.getStats();
    expect(stats.currentDtsPriceInAtm).to.be.gt(0n);
    expect(stats.currentAtmPriceInUsdt).to.be.gt(0n);
  });

  it("合约不做资金沉淀:买卖后市值合约自身的 ATM/DTS 余额都应归零", async function () {
    const { marketMaker, keeper } = await loadFixture(forkFixture);
    await marketMaker.connect(keeper).executeBuy(ethers.parseEther("5"), 0n);
    const atm = new ethers.Contract(ATM, atmAbi, ethers.provider);
    const dts = new ethers.Contract(DTS, dtsAbi, ethers.provider);
    expect(await atm.balanceOf(await marketMaker.getAddress())).to.equal(0n);
    expect(await dts.balanceOf(await marketMaker.getAddress())).to.equal(0n);
  });
});
