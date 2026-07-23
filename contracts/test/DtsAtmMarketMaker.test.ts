import { expect } from "chai";
import { ethers } from "hardhat";
import { loadFixture } from "@nomicfoundation/hardhat-toolbox/network-helpers";
import { anyValue } from "@nomicfoundation/hardhat-chai-matchers/withArgs";

const ONE = 10n ** 18n;
const MAX_UINT256 = ethers.MaxUint256;

async function deployFixture() {
  const [owner, keeper, stranger, fundWallet, newOwner] = await ethers.getSigners();

  const MockERC20 = await ethers.getContractFactory("MockERC20");
  const atm = await MockERC20.deploy("Mock ATM", "ATM", 18);
  const usdt = await MockERC20.deploy("Mock USDT", "USDT", 18);

  const MockDtsToken = await ethers.getContractFactory("MockDtsToken");
  const dts = await MockDtsToken.deploy(0); // 默认0税,单独测试里再调高

  const MockPancakeRouter = await ethers.getContractFactory("MockPancakeRouter");
  const router = await MockPancakeRouter.deploy();

  const MarketMaker = await ethers.getContractFactory("DtsAtmMarketMaker");
  const marketMaker = await MarketMaker.deploy(
    owner.address,
    fundWallet.address,
    await atm.getAddress(),
    await dts.getAddress(),
    await usdt.getAddress(),
    await router.getAddress()
  );

  // 默认按 1:1 汇率打通买卖两个方向
  await router.setRate(await atm.getAddress(), await dts.getAddress(), ONE);
  await router.setRate(await dts.getAddress(), await atm.getAddress(), ONE);

  // 给资金地址铸造初始余额,并对市值合约做无限额度授权(对齐生产环境的真实操作)
  await atm.mint(fundWallet.address, 1_000n * ONE);
  await dts.mint(fundWallet.address, 1_000n * ONE);
  await atm.connect(fundWallet).approve(await marketMaker.getAddress(), MAX_UINT256);
  await dts.connect(fundWallet).approve(await marketMaker.getAddress(), MAX_UINT256);

  // 给 mock router 充值"池子储备"用于往外付款
  await atm.mint(await router.getAddress(), 10_000n * ONE);
  await dts.mint(await router.getAddress(), 10_000n * ONE);

  await marketMaker.connect(owner).setKeeper(keeper.address, true);

  return { owner, keeper, stranger, fundWallet, newOwner, atm, dts, usdt, router, marketMaker };
}

describe("DtsAtmMarketMaker", function () {
  describe("部署与构造函数校验", function () {
    it("正确写入不可变配置和初始 owner/fundWallet/router", async function () {
      const { marketMaker, owner, fundWallet, atm, dts, usdt, router } = await loadFixture(deployFixture);
      expect(await marketMaker.owner()).to.equal(owner.address);
      expect(await marketMaker.fundWallet()).to.equal(fundWallet.address);
      expect(await marketMaker.atmToken()).to.equal(await atm.getAddress());
      expect(await marketMaker.dtsToken()).to.equal(await dts.getAddress());
      expect(await marketMaker.usdtToken()).to.equal(await usdt.getAddress());
      expect(await marketMaker.pancakeRouter()).to.equal(await router.getAddress());
    });

    it("fundWallet 为零地址时拒绝部署", async function () {
      const { owner, atm, dts, usdt, router } = await loadFixture(deployFixture);
      const MarketMaker = await ethers.getContractFactory("DtsAtmMarketMaker");
      await expect(
        MarketMaker.deploy(
          owner.address,
          ethers.ZeroAddress,
          await atm.getAddress(),
          await dts.getAddress(),
          await usdt.getAddress(),
          await router.getAddress()
        )
      ).to.be.revertedWith("MM: fund wallet zero");
    });

    it("ATM/DTS 地址相同时拒绝部署(防止把同一个代币配成两个角色)", async function () {
      const { owner, fundWallet, atm, usdt, router } = await loadFixture(deployFixture);
      const MarketMaker = await ethers.getContractFactory("DtsAtmMarketMaker");
      await expect(
        MarketMaker.deploy(
          owner.address,
          fundWallet.address,
          await atm.getAddress(),
          await atm.getAddress(),
          await usdt.getAddress(),
          await router.getAddress()
        )
      ).to.be.revertedWith("MM: atm==dts");
    });

    it("router 为零地址时拒绝部署", async function () {
      const { owner, fundWallet, atm, dts, usdt } = await loadFixture(deployFixture);
      const MarketMaker = await ethers.getContractFactory("DtsAtmMarketMaker");
      await expect(
        MarketMaker.deploy(
          owner.address,
          fundWallet.address,
          await atm.getAddress(),
          await dts.getAddress(),
          await usdt.getAddress(),
          ethers.ZeroAddress
        )
      ).to.be.revertedWith("MM: router zero");
    });
  });

  describe("权限管理", function () {
    it("非 owner 不能 setFundWallet/setKeeper/setRouter/unpause/rescueStuckToken", async function () {
      const { marketMaker, stranger, fundWallet, atm } = await loadFixture(deployFixture);
      await expect(
        marketMaker.connect(stranger).setFundWallet(stranger.address)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
      await expect(
        marketMaker.connect(stranger).setKeeper(stranger.address, true)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
      await expect(
        marketMaker.connect(stranger).setRouter(stranger.address)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
      await expect(
        marketMaker.connect(stranger).unpause()
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
      await expect(
        marketMaker.connect(stranger).rescueStuckToken(await atm.getAddress(), stranger.address, 1n)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
      void fundWallet;
    });

    it("非 keeper/owner 不能调用 executeBuy/executeSell/pause", async function () {
      const { marketMaker, stranger } = await loadFixture(deployFixture);
      await expect(marketMaker.connect(stranger).executeBuy(1n, 0n)).to.be.revertedWith("MM: not keeper");
      await expect(marketMaker.connect(stranger).executeSell(1n, 0n)).to.be.revertedWith("MM: not keeper");
      await expect(marketMaker.connect(stranger).pause()).to.be.revertedWith("MM: not keeper");
    });

    it("owner 可以在没有 keeper 身份的情况下直接调用 executeBuy/executeSell/pause", async function () {
      const { marketMaker, owner } = await loadFixture(deployFixture);
      await expect(marketMaker.connect(owner).executeBuy(10n * ONE, 0n)).to.not.be.reverted;
      await expect(marketMaker.connect(owner).pause()).to.not.be.reverted;
    });

    it("setKeeper 可以正确启用/关闭 keeper 身份", async function () {
      const { marketMaker, owner, keeper } = await loadFixture(deployFixture);
      await marketMaker.connect(owner).setKeeper(keeper.address, false);
      await expect(marketMaker.connect(keeper).executeBuy(1n, 0n)).to.be.revertedWith("MM: not keeper");
      await marketMaker.connect(owner).setKeeper(keeper.address, true);
      await expect(marketMaker.connect(keeper).executeBuy(1n, 0n)).to.not.be.reverted;
    });

    it("Ownable2Step:transferOwnership 后旧 owner 仍保留权限,需 acceptOwnership 才真正转移", async function () {
      const { marketMaker, owner, newOwner, keeper } = await loadFixture(deployFixture);
      await marketMaker.connect(owner).transferOwnership(newOwner.address);
      // 尚未 accept,owner() 仍是旧地址,旧 owner 依然能操作
      expect(await marketMaker.owner()).to.equal(owner.address);
      await expect(marketMaker.connect(owner).setKeeper(keeper.address, true)).to.not.be.reverted;
      // 新地址尚未 accept 前不能以 owner 身份操作
      await expect(
        marketMaker.connect(newOwner).setKeeper(keeper.address, true)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");

      await marketMaker.connect(newOwner).acceptOwnership();
      expect(await marketMaker.owner()).to.equal(newOwner.address);
      await expect(
        marketMaker.connect(owner).setKeeper(keeper.address, true)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");
    });
  });

  describe("暂停机制", function () {
    it("暂停后 executeBuy/executeSell 被 whenNotPaused 拦截", async function () {
      const { marketMaker, keeper } = await loadFixture(deployFixture);
      await marketMaker.connect(keeper).pause();
      await expect(marketMaker.connect(keeper).executeBuy(1n, 0n)).to.be.revertedWithCustomError(
        marketMaker,
        "EnforcedPause"
      );
      await expect(marketMaker.connect(keeper).executeSell(1n, 0n)).to.be.revertedWithCustomError(
        marketMaker,
        "EnforcedPause"
      );
    });

    it("只有 owner 能 unpause,keeper 不行", async function () {
      const { marketMaker, owner, keeper } = await loadFixture(deployFixture);
      await marketMaker.connect(keeper).pause();
      await expect(marketMaker.connect(keeper).unpause()).to.be.revertedWithCustomError(
        marketMaker,
        "OwnableUnauthorizedAccount"
      );
      await marketMaker.connect(owner).unpause();
      expect(await (await marketMaker.getStats()).isPaused).to.equal(false);
    });
  });

  describe("executeBuy / executeSell 核心逻辑", function () {
    it("executeBuy:正确转账、兑换、统计更新、事件参数", async function () {
      const { marketMaker, keeper, fundWallet, atm, dts } = await loadFixture(deployFixture);
      const atmBefore = await atm.balanceOf(fundWallet.address);
      const dtsBefore = await dts.balanceOf(fundWallet.address);

      const amountIn = 50n * ONE;
      await expect(marketMaker.connect(keeper).executeBuy(amountIn, 0n))
        .to.emit(marketMaker, "BuyExecuted")
        .withArgs(keeper.address, amountIn, amountIn, anyValue, anyValue); // 1:1汇率、0税,dtsOut应等于amountIn

      expect(await atm.balanceOf(fundWallet.address)).to.equal(atmBefore - amountIn);
      expect(await dts.balanceOf(fundWallet.address)).to.equal(dtsBefore + amountIn);

      const stats = await marketMaker.getStats();
      expect(stats.totalAtmSpentBuying).to.equal(amountIn);
      expect(stats.totalDtsBoughtFromBuy).to.equal(amountIn);
      expect(stats.buyExecutionCount).to.equal(1n);

      // 合约本身不应该留存任何代币(不做资金沉淀)
      expect(await atm.balanceOf(await marketMaker.getAddress())).to.equal(0n);
      expect(await dts.balanceOf(await marketMaker.getAddress())).to.equal(0n);
    });

    it("executeSell:正确转账、兑换、统计更新", async function () {
      const { marketMaker, keeper, fundWallet, atm, dts } = await loadFixture(deployFixture);
      const atmBefore = await atm.balanceOf(fundWallet.address);
      const dtsBefore = await dts.balanceOf(fundWallet.address);

      const amountIn = 30n * ONE;
      await marketMaker.connect(keeper).executeSell(amountIn, 0n);

      expect(await dts.balanceOf(fundWallet.address)).to.equal(dtsBefore - amountIn);
      expect(await atm.balanceOf(fundWallet.address)).to.equal(atmBefore + amountIn);

      const stats = await marketMaker.getStats();
      expect(stats.totalDtsSpentSelling).to.equal(amountIn);
      expect(stats.totalAtmReceivedFromSell).to.equal(amountIn);
      expect(stats.sellExecutionCount).to.equal(1n);
    });

    it("金额为0时 revert(合法性校验,不是业务限额)", async function () {
      const { marketMaker, keeper } = await loadFixture(deployFixture);
      await expect(marketMaker.connect(keeper).executeBuy(0n, 0n)).to.be.revertedWith("MM: amount zero");
      await expect(marketMaker.connect(keeper).executeSell(0n, 0n)).to.be.revertedWith("MM: amount zero");
    });

    it("minOut 未达标时整笔 revert(minOut 完全由调用方决定,合约只是如实转发)", async function () {
      const { marketMaker, keeper } = await loadFixture(deployFixture);
      const amountIn = 10n * ONE;
      await expect(
        marketMaker.connect(keeper).executeBuy(amountIn, amountIn + 1n) // 要求比1:1汇率能给的还多
      ).to.be.revertedWith("MockRouter: INSUFFICIENT_OUTPUT_AMOUNT");
    });

    it("minOut 传0时彻底不设滑点保护——即使输出严重缩水也不会 revert", async function () {
      const { marketMaker, keeper, router, atm, dts } = await loadFixture(deployFixture);
      // 模拟一次极端滑点:输出侧再扣99%,只剩1%
      await router.setOutputFeeBps(9_900);
      const amountIn = 10n * ONE;
      await expect(marketMaker.connect(keeper).executeBuy(amountIn, 0n)).to.not.be.reverted;
      const stats = await marketMaker.getStats();
      expect(stats.totalDtsBoughtFromBuy).to.equal(amountIn / 100n); // 只拿到1%,但因为minOut=0所以不会revert
      void atm;
      void dts;
    });

    it("DEX 执行失败时整笔 revert(不吞掉底层错误)", async function () {
      const { marketMaker, keeper, router } = await loadFixture(deployFixture);
      await router.setShouldRevert(true);
      await expect(marketMaker.connect(keeper).executeBuy(1n * ONE, 0n)).to.be.revertedWith(
        "MockRouter: forced revert"
      );
    });

    it("即使目标代币本身在到账环节被抽税,合约也按 balanceOf 前后差值正确记账(不相信名义 amountIn)", async function () {
      const { marketMaker, owner, keeper, fundWallet, atm, dts, router } = await loadFixture(deployFixture);
      // DTS 开3%税,且不给 fundWallet/marketMaker 设免税——模拟"万一白名单配置疏漏"的极端场景
      await dts.setFeeBps(300);
      const amountIn = 100n * ONE;

      const dtsBefore = await dts.balanceOf(fundWallet.address);
      await marketMaker.connect(keeper).executeBuy(amountIn, 0n);
      const dtsAfter = await dts.balanceOf(fundWallet.address);

      // mock router 按1:1把100 ATM换成100 DTS转给fundWallet,但DTS自身转账收3%税,
      // 实际到账应该是 100 * 0.97 = 97,而不是100。
      const actualReceived = dtsAfter - dtsBefore;
      expect(actualReceived).to.equal((amountIn * 9700n) / 10000n);

      const stats = await marketMaker.getStats();
      expect(stats.totalDtsBoughtFromBuy).to.equal(actualReceived); // 统计口径必须是实收,不是名义值
      void owner;
      void router;
    });
  });

  describe("getStats 报价逻辑", function () {
    it("DTS 合约未设置 liquidityPair 时,currentDtsPriceInAtm 优雅返回0而不是revert", async function () {
      const { marketMaker } = await loadFixture(deployFixture);
      const stats = await marketMaker.getStats();
      expect(stats.currentDtsPriceInAtm).to.equal(0n);
      expect(stats.currentAtmPriceInUsdt).to.equal(0n);
    });

    it("正确设置 DTS/ATM 池后能算出正确报价", async function () {
      const { marketMaker, dts, atm } = await loadFixture(deployFixture);
      const MockPair = await ethers.getContractFactory("MockPancakePair");
      // token0=DTS, token1=ATM,储备 1000 DTS : 2000 ATM => 1 DTS = 2 ATM
      const pair = await MockPair.deploy(await dts.getAddress(), await atm.getAddress());
      await pair.setReserves(1000n * ONE, 2000n * ONE);
      await dts.setLiquidityPair(await pair.getAddress());

      const stats = await marketMaker.getStats();
      expect(stats.currentDtsPriceInAtm).to.equal(2n * ONE);
    });

    it("池子地址配置错误(不包含预期代币)时优雅返回0,不会算出错误比价", async function () {
      const { marketMaker, dts, atm, usdt } = await loadFixture(deployFixture);
      const MockPair = await ethers.getContractFactory("MockPancakePair");
      // 故意用一个不含 DTS 的池子(ATM/USDT)冒充 liquidityPair
      const wrongPair = await MockPair.deploy(await atm.getAddress(), await usdt.getAddress());
      await wrongPair.setReserves(1000n * ONE, 1000n * ONE);
      await dts.setLiquidityPair(await wrongPair.getAddress());

      const stats = await marketMaker.getStats();
      expect(stats.currentDtsPriceInAtm).to.equal(0n);
    });

    it("池子储备为0时返回0,不 revert", async function () {
      const { marketMaker, dts, atm } = await loadFixture(deployFixture);
      const MockPair = await ethers.getContractFactory("MockPancakePair");
      const pair = await MockPair.deploy(await dts.getAddress(), await atm.getAddress());
      // 不设置储备,默认0
      await dts.setLiquidityPair(await pair.getAddress());
      const stats = await marketMaker.getStats();
      expect(stats.currentDtsPriceInAtm).to.equal(0n);
    });

    it("反序 token(base 是 token1、quote 是 token0)时也能正确算出报价", async function () {
      const { marketMaker, dts, atm } = await loadFixture(deployFixture);
      const MockPair = await ethers.getContractFactory("MockPancakePair");
      // token0=ATM, token1=DTS(和其他用例故意反过来),储备 3000 ATM : 1000 DTS => 1 DTS = 3 ATM
      const pair = await MockPair.deploy(await atm.getAddress(), await dts.getAddress());
      await pair.setReserves(3000n * ONE, 1000n * ONE);
      await dts.setLiquidityPair(await pair.getAddress());

      const stats = await marketMaker.getStats();
      expect(stats.currentDtsPriceInAtm).to.equal(3n * ONE);
    });

    it("正确设置 ATM/USDT 参考池后,金本位价格 currentAtmPriceInUsdt 能正确算出", async function () {
      const { marketMaker, dts, atm, usdt } = await loadFixture(deployFixture);
      const MockPair = await ethers.getContractFactory("MockPancakePair");
      // token0=ATM, token1=USDT,储备 1000 ATM : 500 USDT => 1 ATM = 0.5 USDT
      const pair = await MockPair.deploy(await atm.getAddress(), await usdt.getAddress());
      await pair.setReserves(1000n * ONE, 500n * ONE);
      await dts.setAtmUsdtPair(await pair.getAddress());

      const stats = await marketMaker.getStats();
      expect(stats.currentAtmPriceInUsdt).to.equal(ONE / 2n);
    });
  });

  describe("兜底捞回函数", function () {
    it("owner 能捞回误转入合约的代币,非 owner 不能", async function () {
      const { marketMaker, owner, stranger, atm } = await loadFixture(deployFixture);
      await atm.mint(await marketMaker.getAddress(), 5n * ONE);
      await expect(
        marketMaker.connect(stranger).rescueStuckToken(await atm.getAddress(), stranger.address, 5n * ONE)
      ).to.be.revertedWithCustomError(marketMaker, "OwnableUnauthorizedAccount");

      await expect(
        marketMaker.connect(owner).rescueStuckToken(await atm.getAddress(), owner.address, 5n * ONE)
      )
        .to.emit(marketMaker, "StuckTokenRescued")
        .withArgs(await atm.getAddress(), owner.address, 5n * ONE);
      expect(await atm.balanceOf(owner.address)).to.equal(5n * ONE);
    });
  });

  describe("管理函数校验", function () {
    it("setFundWallet/setKeeper/setRouter 拒绝零地址", async function () {
      const { marketMaker, owner } = await loadFixture(deployFixture);
      await expect(marketMaker.connect(owner).setFundWallet(ethers.ZeroAddress)).to.be.revertedWith(
        "MM: fund wallet zero"
      );
      await expect(marketMaker.connect(owner).setKeeper(ethers.ZeroAddress, true)).to.be.revertedWith(
        "MM: keeper zero"
      );
      await expect(marketMaker.connect(owner).setRouter(ethers.ZeroAddress)).to.be.revertedWith("MM: router zero");
    });

    it("setRouter 成功更新后,新交易走新 router,旧 router 不再被调用", async function () {
      const { marketMaker, owner, keeper, atm, dts, fundWallet } = await loadFixture(deployFixture);
      const oldRouterAddr = await marketMaker.pancakeRouter();

      const MockPancakeRouter = await ethers.getContractFactory("MockPancakeRouter");
      const newRouter = await MockPancakeRouter.deploy();
      await newRouter.setRate(await atm.getAddress(), await dts.getAddress(), ONE);
      await dts.mint(await newRouter.getAddress(), 1_000n * ONE);

      await expect(marketMaker.connect(owner).setRouter(await newRouter.getAddress()))
        .to.emit(marketMaker, "RouterUpdated")
        .withArgs(oldRouterAddr, await newRouter.getAddress());
      expect(await marketMaker.pancakeRouter()).to.equal(await newRouter.getAddress());

      const dtsBefore = await dts.balanceOf(fundWallet.address);
      await marketMaker.connect(keeper).executeBuy(10n * ONE, 0n);
      expect(await dts.balanceOf(fundWallet.address)).to.equal(dtsBefore + 10n * ONE);
      // 新 router 收到了 ATM,旧 router 完全没被动过
      expect(await atm.balanceOf(await newRouter.getAddress())).to.equal(10n * ONE);
      expect(await atm.balanceOf(oldRouterAddr)).to.equal(10_000n * ONE); // fixture 里给旧router铸的初始储备,未变动
    });

    it("setFundWallet 生效后,后续 executeBuy 从新地址转账", async function () {
      const { marketMaker, owner, keeper, fundWallet, newOwner, atm, dts } = await loadFixture(deployFixture);
      await atm.mint(newOwner.address, 100n * ONE);
      await atm.connect(newOwner).approve(await marketMaker.getAddress(), MAX_UINT256);
      await marketMaker.connect(owner).setFundWallet(newOwner.address);

      const oldBalance = await atm.balanceOf(fundWallet.address);
      await marketMaker.connect(keeper).executeBuy(10n * ONE, 0n);
      expect(await atm.balanceOf(fundWallet.address)).to.equal(oldBalance); // 旧资金地址不受影响
      expect(await atm.balanceOf(newOwner.address)).to.equal(90n * ONE);
      void dts;
    });
  });
});
