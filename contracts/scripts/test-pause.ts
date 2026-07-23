import { ethers } from "hardhat";
const MM_ABI = [
  "function pause() external",
  "function unpause() external",
  "function getStats() external view returns (tuple(uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bool,address))",
];
async function main() {
  const [s] = await ethers.getSigners();
  const mm = new ethers.Contract(process.env.MARKET_MAKER_ADDRESS!, MM_ABI, s);
  const before = (await mm.getStats())[10]; // isPaused = index 10
  console.log("isPaused before:", before);
  const tx1 = await mm.pause(); await tx1.wait();
  console.log("pause tx:", tx1.hash);
  const mid = (await mm.getStats())[10];
  console.log("isPaused after pause:", mid);
  const tx2 = await mm.unpause(); await tx2.wait();
  console.log("unpause tx:", tx2.hash);
  const after = (await mm.getStats())[10];
  console.log("isPaused after unpause:", after);
  if (!mid || after) throw new Error("pause/unpause 行为异常");
  console.log("✓ pause/unpause 验证通过");
}
main().catch(e => { console.error(e.shortMessage || e.message); process.exitCode = 1; });
