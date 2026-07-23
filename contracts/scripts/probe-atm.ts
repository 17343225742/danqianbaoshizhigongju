import { ethers } from "hardhat";

/// 探查 ATM 合约可以调用的公开写函数,找到白名单设置入口
const atm = "0x39f29De40cc684f717163f2256489eB999999999";

// 常见白名单函数签名枚举
const CANDIDATES = [
  "setWhitelist(address,bool)",
  "setTaxWhitelist(address,bool)",
  "setExempt(address,bool)",
  "setFeeExempt(address,bool)",
  "excludeFromFee(address)",
  "excludeFromFees(address,bool)",
  "setIsFeeExempt(address,bool)",
  "setExcludedFromFees(address,bool)",
  "addToWhitelist(address)",
  "setBotBlacklist(address,bool)",
  "whitelistAddress(address,bool)",
  "setMarketPairStatus(address,bool)",
];

async function main() {
  const provider = ethers.provider;
  const code = await provider.getCode(atm);
  console.log("ATM 合约代码长度:", code.length, "字节");

  console.log("\n=== 在字节码中搜索函数选择器 ===");
  for (const sig of CANDIDATES) {
    const selector = ethers.id(sig).slice(0, 10); // 4字节 = 10字符 (0x + 8)
    if (code.includes(selector.slice(2))) {
      console.log(`✓ 命中: ${sig}  selector=${selector}`);
    }
  }

  // 还读取 ATM 合约的 owner
  const ownerABI = [
    "function owner() external view returns (address)",
    "function getOwner() external view returns (address)",
  ];
  for (const abi of ownerABI) {
    try {
      const c = new ethers.Contract(atm, [abi], provider);
      const fn = abi.split("(")[0].replace("function ", "");
      const o = await (c as any)[fn]();
      console.log(`\n${fn}():`, o);
    } catch {}
  }
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
