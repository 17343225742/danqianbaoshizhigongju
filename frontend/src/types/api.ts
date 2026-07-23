// 与 keeper-bot/internal/api/dto.go 的响应体逐字段对齐。凡是链上原始整数
// (wei级别金额、大整数计数)后端一律用 string 承载(JS number 是 float64,
// 超过 2^53 的整数精度会丢失),这里的类型定义原样保留 string,格式化在
// lib/format.ts 里统一处理,不在类型层面转换。

export interface StatsResponse {
  totalAtmSpentBuying: string;
  totalDtsBoughtFromBuy: string;
  totalDtsSpentSelling: string;
  totalAtmReceivedFromSell: string;
  buyExecutionCount: string;
  sellExecutionCount: string;
  totalGasCostWei: string;
  currentDtsPriceInAtm: string;
  currentAtmPriceInUsdt: string;
  lastExecutionTimestamp: string;
  isPaused: boolean;
  fundWallet: string;
  owner: string;
  // 价格模式与当天基准锚点(08:00北京时间生成后全天冻结)
  priceMode: PriceMode;
  todayBaselineAvailable: boolean;
  todayBaselineDtsInAtm: string;
  todayBaselineAtmInUsdt: string;
  todayUpPct: string;
  todayDownPct: string;
}

export interface ExecutionResponse {
  id: number;
  side: "buy" | "sell";
  txHash: string;
  blockNumber: number;
  caller: string;
  amountIn: string;
  amountOut: string;
  gasCostWei: string;
  actualGasCostWei: string;
  executedAt: number; // unix秒
  recordedAt: number;
}

export interface CandleResponse {
  timestamp: number; // 桶起始时间,unix秒
  open: string;
  high: string;
  low: string;
  close: string;
}

export type KlinePeriod = "1m" | "5m" | "15m" | "1h" | "4h" | "1d";

export interface TimeSegmentDTO {
  startMinute: number;
  endMinute: number;
}

export type SizingMode = "adaptive" | "fixed";

// "dts_atm": 以DTS/ATM比值为锚(链上原生)
// "atm_usdt": 以ATM/USDT为锚(金本位,需2跳 DTS→ATM→USDT)
export type PriceMode = "dts_atm" | "atm_usdt";

export interface ConfigDTO {
  // 调控间隔为随机区间:每次tick后随机选取 [min, max] 之间的秒数等待
  tickIntervalMinSeconds: number;
  tickIntervalMaxSeconds: number;
  priceMode: PriceMode;
  // 每天08:00北京时间,在 [min, max] 区间内随机确定当日涨跌幅,全天冻结
  upPctMin: string;
  upPctMax: string;
  downPctMin: string;
  downPctMax: string;
  tickUnitPct: string;
  hops: number;
  sizingMode: SizingMode;
  minAmount: string;
  maxAmount: string;
  maxSlippageBps: number;
  tradingWindows: TimeSegmentDTO[];
}

export interface NonceResponse {
  message: string;
}

export interface VerifyResponse {
  token: string;
}

export interface ApiErrorBody {
  error: string;
}
