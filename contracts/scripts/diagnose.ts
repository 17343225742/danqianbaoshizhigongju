import { ethers } from "hardhat";

/// 诊断 executeBuy revert 根因:逐步调用每个子操作,定位具体在哪一步失败
const ERC20_ABI = [
  "function balanceOf(address) external view returns (uint256)",
  "function allowance(address, address) external view returns (uint256)",
  "function transfer(address, uint256) external returns (bool)",
];
const MM_ABI = [
  "function fundWallet() external view returns (address)",
  "function pancakeRouter() external view returns (address)",
  "function keepers(address) external view returns (bool)",
];
const ROUTER_ABI = [
  "function getAmountsOut(uint256, address[]) external view returns (uint256[])",
];

async function main() {
  const [signer] = await ethers.getSigners();
  const mm  = process.env.MARKET_MAKER_ADDRESS!;
  const atm = process.env.ATM_TOKEN_ADDRESS!;
  const dts = process.env.DTS_TOKEN_ADDRESS!;
  const router = "0x10ED43C718714eb63d5aA57B78B54704E256024E";

  const atmC  = new ethers.Contract(atm, ERC20_ABI, signer);
  const mmC   = new ethers.Contract(mm, MM_ABI, signer);
  const routerC = new ethers.Contract(router, ROUTER_ABI, signer);

  console.log("=== 合约状态 ===");
  console.log("fundWallet:", await mmC.fundWallet());
  console.log("pancakeRouter:", await mmC.pancakeRouter());
  console.log("isKeeper(signer):", await mmC.keepers(signer.address));

  console.log("\n=== 余额 & 授权 ===");
  const atmBal = await atmC.balanceOf(signer.address);
  console.log("ATM 余额:", ethers.formatEther(atmBal));
  const allowanceToMM = await atmC.allowance(signer.address, mm);
  console.log("ATM allowance(fw→marketMaker):", ethers.formatEther(allowanceToMM));

  console.log("\n=== 模拟 transferFrom(fw→marketMaker, 1 ATM) ===");
  try {
    // staticCall 模拟,不广播交易
    await atmC.transfer.staticCall(mm, ethers.parseEther("0.001"));
    console.log("✓ ATM.transfer(marketMaker, 0.001) 静态调用通过");
  } catch (e: any) {
    console.log("✗ ATM.transfer 静态调用失败:", e.shortMessage || e.message);
    console.log("→ 根因: ATM 合约对非白名单地址禁止转账(不只是扣税)");
  }

  console.log("\n=== 路由报价(参考) ===");
  try {
    const amounts = await routerC.getAmountsOut(ethers.parseEther("1"), [atm, dts]);
    console.log("1 ATM → DTS 理论输出:", ethers.formatEther(amounts[1]));
  } catch (e: any) {
    console.log("报价查询失败:", e.shortMessage || e.message);
  }
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
