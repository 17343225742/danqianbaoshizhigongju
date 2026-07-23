import { ethers } from "hardhat";

/// 小额手动测试:用非白名单地址执行一笔 executeBuy,验证合约 balanceOf 修改生效
/// 用法: npx hardhat run scripts/test-buy.ts --network bscMainnet

const ERC20_ABI = [
  "function balanceOf(address) external view returns (uint256)",
  "function decimals() external view returns (uint8)",
  "function symbol() external view returns (string)",
];
const MM_ABI = [
  "function executeBuy(uint256 atmAmountIn, uint256 minDtsOut) external returns (uint256)",
  "function getStats() external view returns (tuple(uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bool,address))",
];

async function main() {
  const [signer] = await ethers.getSigners();
  const mm  = process.env.MARKET_MAKER_ADDRESS!;
  const atm = process.env.ATM_TOKEN_ADDRESS!;
  const dts = process.env.DTS_TOKEN_ADDRESS!;

  const atmC = new ethers.Contract(atm, ERC20_ABI, signer);
  const dtsC = new ethers.Contract(dts, ERC20_ABI, signer);
  const mmC  = new ethers.Contract(mm, MM_ABI, signer);

  const [atmBal, dtsBal] = await Promise.all([
    atmC.balanceOf(signer.address),
    dtsC.balanceOf(signer.address),
  ]);
  console.log(`ATM 余额: ${ethers.formatEther(atmBal)}`);
  console.log(`DTS 余额: ${ethers.formatEther(dtsBal)}`);

  if (atmBal === 0n) { console.log("ATM 余额为0,无法测试 executeBuy"); return; }

  // 用 1 ATM 测试(18位精度),minDtsOut=0 关闭滑点保护
  const testAmount = ethers.parseEther("1");
  console.log(`\n执行 executeBuy(1 ATM, minDtsOut=0)...`);
  const tx = await mmC.executeBuy(testAmount, 0n);
  console.log("tx 已发出:", tx.hash);
  const receipt = await tx.wait();
  console.log("✓ 已确认, gas used:", receipt.gasUsed.toString());
  console.log(`DTS 余额变化: ${ethers.formatEther(await dtsC.balanceOf(signer.address))} (before: ${ethers.formatEther(dtsBal)})`);
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
