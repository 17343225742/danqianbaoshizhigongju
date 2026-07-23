import { ethers } from "hardhat";

/// 部署 DtsAtmMarketMaker。所有地址通过环境变量传入,不硬编码。
/// 用法: BSC_MAINNET_RPC_URL=... DEPLOYER_PRIVATE_KEY=... npx hardhat run scripts/deploy.ts --network bscMainnet
async function main() {
  const fundWallet = requireEnv("FUND_WALLET_ADDRESS");
  const atmToken = requireEnv("ATM_TOKEN_ADDRESS");
  const dtsToken = requireEnv("DTS_TOKEN_ADDRESS");
  const usdtToken = process.env.USDT_TOKEN_ADDRESS || ethers.ZeroAddress; // 可选,见合约注释
  const pancakeRouter = requireEnv("PANCAKE_ROUTER_ADDRESS");
  const initialOwner = process.env.INITIAL_OWNER_ADDRESS; // 缺省用部署账户自己

  const [deployer] = await ethers.getSigners();
  const owner = initialOwner || deployer.address;

  console.log("部署账户:", deployer.address);
  console.log("initialOwner:", owner);
  console.log("fundWallet:", fundWallet);
  console.log("atmToken:", atmToken);
  console.log("dtsToken:", dtsToken);
  console.log("usdtToken:", usdtToken);
  console.log("pancakeRouter:", pancakeRouter);

  const Factory = await ethers.getContractFactory("DtsAtmMarketMaker");
  const marketMaker = await Factory.deploy(owner, fundWallet, atmToken, dtsToken, usdtToken, pancakeRouter);
  await marketMaker.waitForDeployment();

  const address = await marketMaker.getAddress();
  console.log("DtsAtmMarketMaker 部署完成:", address);
  console.log("下一步(见 docs/deployment-checklist.md):");
  console.log("  1. owner 把", address, "加入 ATM 和 DTS 的税收白名单");
  console.log("  2. 资金地址对 ATM/DTS 执行 approve(marketMaker, type(uint256).max)");
  console.log("  3. owner 调用 setKeeper(keeperAddress, true) 授权链下执行地址");
}

function requireEnv(key: string): string {
  const v = process.env[key];
  if (!v) throw new Error(`缺少环境变量: ${key}`);
  return v;
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
