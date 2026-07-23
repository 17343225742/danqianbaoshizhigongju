import { ethers } from "hardhat";

const MM_ABI = ["function executeBuy(uint256, uint256) external returns (uint256)"];

async function main() {
  const [signer] = await ethers.getSigners();
  const mm = process.env.MARKET_MAKER_ADDRESS!;
  const mmC = new ethers.Contract(mm, MM_ABI, signer);

  try {
    await mmC.executeBuy.staticCall(ethers.parseEther("1"), 0n);
    console.log("staticCall 通过");
  } catch (e: any) {
    console.log("revert reason:", e.reason);
    console.log("revert data  :", e.data);
    console.log("shortMsg     :", e.shortMessage);
    if (e.info?.error) {
      console.log("rpc error    :", JSON.stringify(e.info.error));
    }
  }
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
