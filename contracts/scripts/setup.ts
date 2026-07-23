import { ethers } from "hardhat";

/// 部署后初始化:
/// 1. setKeeper(keeperAddress, true) — 授权链下执行地址
/// 2. ATM.approve(marketMaker, type(uint256).max) — 资金地址授权
/// 3. DTS.approve(marketMaker, type(uint256).max) — 资金地址授权
///
/// 用法: npx hardhat run scripts/setup.ts --network bscMainnet
/// 前提: contracts/.env 已填写 DEPLOYER_PRIVATE_KEY / MARKET_MAKER_ADDRESS /
///        ATM_TOKEN_ADDRESS / DTS_TOKEN_ADDRESS / KEEPER_ADDRESS(可选,缺省同deployer)

const ERC20_ABI = [
  "function approve(address spender, uint256 amount) external returns (bool)",
  "function allowance(address owner, address spender) external view returns (uint256)",
];

const MARKET_MAKER_ABI = [
  "function setKeeper(address keeper, bool enabled) external",
  "function keepers(address) external view returns (bool)",
  "function owner() external view returns (address)",
];

function requireEnv(key: string): string {
  const v = process.env[key];
  if (!v) throw new Error(`缺少环境变量: ${key}`);
  return v;
}

async function main() {
  const [deployer] = await ethers.getSigners();
  console.log("执行账户:", deployer.address);

  const marketMakerAddr = requireEnv("MARKET_MAKER_ADDRESS");
  const atmAddr         = requireEnv("ATM_TOKEN_ADDRESS");
  const dtsAddr         = requireEnv("DTS_TOKEN_ADDRESS");
  // KEEPER_ADDRESS 不填则默认使用 deployer 地址(测试阶段同一个钱包)
  const keeperAddr = process.env.KEEPER_ADDRESS || deployer.address;

  console.log("合约地址:", marketMakerAddr);
  console.log("Keeper 地址:", keeperAddr);
  console.log("ATM:", atmAddr);
  console.log("DTS:", dtsAddr);

  const mm  = new ethers.Contract(marketMakerAddr, MARKET_MAKER_ABI, deployer);
  const atm = new ethers.Contract(atmAddr, ERC20_ABI, deployer);
  const dts = new ethers.Contract(dtsAddr, ERC20_ABI, deployer);

  const MAX = ethers.MaxUint256;

  // ---- 1. setKeeper ----
  const alreadyKeeper = await mm.keepers(keeperAddr);
  if (alreadyKeeper) {
    console.log("✓ keeper 已授权，跳过");
  } else {
    console.log("setKeeper...");
    const tx = await mm.setKeeper(keeperAddr, true);
    await tx.wait();
    console.log("✓ setKeeper 完成, tx:", tx.hash);
  }

  // ---- 2. ATM approve ----
  const atmAllowance = await atm.allowance(deployer.address, marketMakerAddr);
  if (atmAllowance >= MAX / 2n) {
    console.log("✓ ATM allowance 已充足，跳过");
  } else {
    console.log("ATM approve...");
    const tx = await atm.approve(marketMakerAddr, MAX);
    await tx.wait();
    console.log("✓ ATM approve 完成, tx:", tx.hash);
  }

  // ---- 3. DTS approve ----
  const dtsAllowance = await dts.allowance(deployer.address, marketMakerAddr);
  if (dtsAllowance >= MAX / 2n) {
    console.log("✓ DTS allowance 已充足，跳过");
  } else {
    console.log("DTS approve...");
    const tx = await dts.approve(marketMakerAddr, MAX);
    await tx.wait();
    console.log("✓ DTS approve 完成, tx:", tx.hash);
  }

  console.log("\n===== 初始化完成 =====");
  console.log("下一步(部署checklist 阻断项):");
  console.log("  ATM 白名单: 需要 ATM 合约的 coldWallet 把", marketMakerAddr, "加入免税白名单");
  console.log("  DTS 白名单: owner 调用 DTS.setTaxWhitelist(", marketMakerAddr, ", true)");
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
