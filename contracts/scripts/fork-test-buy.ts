import { ethers, network } from "hardhat";

/// Hardhat fork 全流程测试:
/// 1. hardhat_setStorageAt 强写 ATM baseSlot=55 白名单 → MM 开白名单(不需要任何权限)
/// 2. impersonate fundWallet → DTS approve(MM, MAX)
/// 3. 执行 executeBuy / executeSell,验证统计更新
///
/// 运行前先启动带 fork 的 hardhat 节点:
///   BSC_MAINNET_RPC_URL=<支持archive的RPC> npx hardhat node
/// 然后:
///   npx hardhat run scripts/fork-test-buy.ts --network localhost

const ATM = "0x39f29De40cc684f717163f2256489eB999999999";
const DTS = "0x10c878b8933d5a72c76360be42a14e3888888888";
const MM  = process.env.MARKET_MAKER_ADDRESS!;
const FW  = "0x63c9ea0e8fFDC29f6b2dB3a41c1Ba8b953eAFA76";

const ERC20 = [
  "function balanceOf(address) view returns (uint256)",
  "function approve(address,uint256) returns (bool)",
  "function allowance(address,address) view returns (uint256)",
];
const MM_ABI = [
  "function executeBuy(uint256,uint256) returns (uint256)",
  "function executeSell(uint256,uint256) returns (uint256)",
  "function getStats() view returns (tuple(uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bool,address))",
];

function whitelistSlot(addr: string, base: number): string {
  return ethers.keccak256(
    ethers.AbiCoder.defaultAbiCoder().encode(["address","uint256"], [addr, base])
  );
}

async function main() {
  const [signer] = await ethers.getSigners();
  console.log("signer:", signer.address);

  // ── 1. 强写 ATM 白名单 ──
  const BASE = 55;
  const mmSlot = whitelistSlot(MM, BASE);
  await network.provider.send("hardhat_setStorageAt", [
    ATM, mmSlot, "0x" + "0".repeat(63) + "1",
  ]);
  console.log("✓ ATM whitelist[MM] 强写为 true");

  // ── 2. impersonate FW，approve MM 操作 DTS ──
  await network.provider.request({ method: "hardhat_impersonateAccount", params: [FW] });
  await network.provider.send("hardhat_setBalance", [FW, "0x" + (10n ** 18n).toString(16)]);
  const fwSigner = await ethers.getSigner(FW);

  const atmC = new ethers.Contract(ATM, ERC20, fwSigner);
  const dtsC = new ethers.Contract(DTS, ERC20, fwSigner);
  const mmC  = new ethers.Contract(MM, MM_ABI, fwSigner);

  await atmC.approve(MM, ethers.MaxUint256);
  await dtsC.approve(MM, ethers.MaxUint256);
  console.log("✓ ATM & DTS approve(MM, MAX)");

  const atmBefore = await atmC.balanceOf(FW);
  const dtsBefore = await dtsC.balanceOf(FW);
  console.log("ATM before:", ethers.formatEther(atmBefore));
  console.log("DTS before:", ethers.formatEther(dtsBefore));

  // ── 3. executeBuy 1 ATM ──
  console.log("\n→ executeBuy(1 ATM, minDtsOut=0)");
  const buyTx = await mmC.executeBuy(ethers.parseEther("1"), 0n);
  await buyTx.wait();
  const atmAfter  = await atmC.balanceOf(FW);
  const dtsAfter  = await dtsC.balanceOf(FW);
  const atmSpent  = atmBefore - atmAfter;
  const dtsGained = dtsAfter - dtsBefore;
  console.log("✓ executeBuy 完成");
  console.log("  ATM 花费:", ethers.formatEther(atmSpent));
  console.log("  DTS 到账:", ethers.formatEther(dtsGained));

  if (dtsGained === 0n) {
    console.error("✗ DTS 到账为0,swap 可能失败");
  }

  // ── 4. getStats 验证 ──
  const stats = await mmC.getStats();
  console.log("\ngetStats():");
  console.log("  buyExecutionCount:", stats[4].toString());
  console.log("  totalAtmSpentBuying:", ethers.formatEther(stats[0]));
  console.log("  totalDtsBoughtFromBuy:", ethers.formatEther(stats[1]));
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
