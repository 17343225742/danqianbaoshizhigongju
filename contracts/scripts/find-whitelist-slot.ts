import { ethers } from "hardhat";

/// 找 ATM 白名单 mapping 的存储 slot:
/// Solidity mapping 存储在 keccak256(abi.encode(key, baseSlot))。
/// 对 ATM owner(已知在白名单)枚举 baseSlot 0~200,找到值为 1 的 slot 即为白名单 mapping。
/// 找到后:在 hardhat fork 里用 hardhat_setStorageAt 给 marketMaker 设置同样的 slot。

const ATM         = "0x39f29De40cc684f717163f2256489eB999999999";
const ATM_OWNER   = "0x6DF7C5A8b5a3a2b514e602C6126D883Ad42D1352";
const MM          = process.env.MARKET_MAKER_ADDRESS!;

function mappingSlot(key: string, baseSlot: number): string {
  return ethers.keccak256(
    ethers.AbiCoder.defaultAbiCoder().encode(["address", "uint256"], [key, baseSlot])
  );
}

async function main() {
  const provider = ethers.provider;
  console.log("扫描 ATM 白名单 mapping slot（枚举 baseSlot 0~200）...");
  const found: number[] = [];

  for (let base = 0; base <= 200; base++) {
    const slot = mappingSlot(ATM_OWNER, base);
    const val  = await provider.getStorage(ATM, slot);
    if (val !== "0x" + "0".repeat(64)) {
      console.log(`baseSlot=${base} → value=${val}`);
      if (val === "0x" + "0".repeat(63) + "1") found.push(base);
    }
  }

  if (found.length === 0) {
    console.log("\n未找到 bool=true 的 slot，尝试用 extension 合约存储...");
    return;
  }

  console.log("\n候选白名单 baseSlot:", found);

  // 检查 marketMaker 在这些 slot 里的当前值
  for (const base of found) {
    const slot = mappingSlot(MM, base);
    const val  = await provider.getStorage(ATM, slot);
    console.log(`MM[baseSlot=${base}] = ${val}`);
  }

  console.log("\n要在 hardhat fork 里给 MM 开白名单，运行 set-whitelist-fork.ts");
  console.log("WHITELIST_BASE_SLOT=" + found[0]);
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
