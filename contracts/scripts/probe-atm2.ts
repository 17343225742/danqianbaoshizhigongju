import { ethers } from "hardhat";

/// 深度探查 ATM 合约：
/// 1. 扫描前32个存储 slot，找 extension 合约地址（delegatecall target）
/// 2. 在 extension 合约字节码里搜索白名单函数选择器
/// 3. impersonate ATM owner 在 fork 里尝试调用

const ATM   = "0x39f29De40cc684f717163f2256489eB999999999";
const OWNER = "0x6DF7C5A8b5a3a2b514e602C6126D883Ad42D1352";

const WHITELIST_SIGS = [
  "setWhitelist(address,bool)",
  "setTaxWhitelist(address,bool)",
  "setExempt(address,bool)",
  "setFeeExempt(address,bool)",
  "excludeFromFee(address)",
  "excludeFromFees(address,bool)",
  "setIsFeeExempt(address,bool)",
  "setExcludedFromFees(address,bool)",
  "addToWhitelist(address)",
  "whitelistAddress(address,bool)",
  "setFeeExclusion(address,bool)",
  "setIsExcludedFromFee(address,bool)",
  "setSwapBackSettings(bool,uint256)",
  "setBuyFee(uint256,uint256,uint256)",
  "setExcludeFromAll(address,bool)",
  "setExcluded(address,bool)",
  "manage_FeeExemptions(address[],bool)",
];

async function main() {
  const provider = ethers.provider;

  // ── 1. 扫描 ATM 存储，找 extension 地址 ──
  console.log("=== 扫描 ATM 存储 slot 0~63，找地址型值 ===");
  const extAddresses: string[] = [];
  for (let i = 0; i < 64; i++) {
    const raw = await provider.getStorage(ATM, i);
    // 如果高12字节是0且低20字节不全是0，可能是地址
    if (raw.startsWith("0x000000000000000000000000") && raw !== "0x" + "0".repeat(64)) {
      const addr = "0x" + raw.slice(26);
      if (addr !== "0x0000000000000000000000000000000000000000") {
        const code = await provider.getCode(addr);
        const isContract = code !== "0x";
        console.log(`  slot[${i}]: ${addr}  ${isContract ? "← 合约" : "(EOA)"}`);
        if (isContract) extAddresses.push(addr);
      }
    }
  }

  // ── 2. 在每个找到的合约字节码里搜索白名单选择器 ──
  for (const ext of extAddresses) {
    const code = await provider.getCode(ext);
    console.log(`\n=== 搜索 ${ext}（${code.length/2}字节）===`);
    for (const sig of WHITELIST_SIGS) {
      const sel = ethers.id(sig).slice(2, 10);
      if (code.includes(sel)) {
        console.log(`  ✓ 命中: ${sig}  0x${sel}`);
      }
    }
  }

  // ── 3. 同时搜索 ATM 合约自身字节码里的4字节选择器（dump所有出现的4字节块）──
  const atmCode = await provider.getCode(ATM);
  console.log("\n=== ATM 字节码中 所有 4字节模式（去重，供参考）===");
  const seen = new Set<string>();
  // 从跳表（JUMPDEST 附近）提取可能的选择器
  for (let i = 0; i < atmCode.length - 10; i += 2) {
    // 找 PUSH4 (0x63) 指令
    if (atmCode.slice(i, i+2) === "63") {
      const sel = atmCode.slice(i+2, i+10);
      seen.add(sel);
    }
  }
  // 与白名单签名对照
  const whitelistSelSet = new Set(WHITELIST_SIGS.map(s => ethers.id(s).slice(2, 10)));
  const matched = [...seen].filter(s => whitelistSelSet.has(s));
  if (matched.length) {
    const reverse = Object.fromEntries(WHITELIST_SIGS.map(s => [ethers.id(s).slice(2,10), s]));
    matched.forEach(s => console.log(`  PUSH4命中: 0x${s} = ${reverse[s]}`));
  } else {
    console.log("  未命中已知白名单选择器");
    console.log("  PUSH4 指令出现的选择器（前20个供参考）:", [...seen].slice(0, 20).map(s=>"0x"+s).join(" "));
  }
}

main().catch((e) => { console.error(e); process.exitCode = 1; });
