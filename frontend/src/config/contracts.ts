// 合约地址集中配置,部署产物出来后填入,避免散落在各组件里硬编码。
export const CONTRACTS = {
  // 阶段1 合约部署后填入
  marketMaker: (import.meta.env.VITE_MARKET_MAKER_ADDRESS || "") as `0x${string}`,
  atm: "0x39f29De40cc684f717163f2256489eB999999999" as const,
  dts: "0x10c878b8933d5a72c76360be42a14e3888888888" as const,
  usdt: "0x55d398326f99059fF775485246999027B3197955" as const, // BSC-Peg USDT
} as const;

// Keeper API 基础地址(统计/参数配置走这里,不是链上交易)
export const KEEPER_API_BASE_URL = import.meta.env.VITE_KEEPER_API_BASE_URL || "http://localhost:8080";
