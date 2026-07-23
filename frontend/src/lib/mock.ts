// 阶段3开发期专用的假数据源。合约尚未部署(VITE_MARKET_MAKER_ADDRESS为空)、
// Keeper 也未必总在本地跑着,VITE_USE_MOCK_DATA=true 时各 hooks 走这里而非
// 真实 fetch,让UI开发不依赖后端/合约进度。
//
// !!! 这是开发期临时脚手架,不是生产降级能力,阶段4三端联调开始后应删除本
// 文件及各 hooks 里对应的 mock 分支(见实现方案"十、风险点1")。
import type {
  CandleResponse,
  ConfigDTO,
  ExecutionResponse,
  KlinePeriod,
  StatsResponse,
} from "../types/api";

export function isMockMode(): boolean {
  return import.meta.env.VITE_USE_MOCK_DATA === "true";
}

const MOCK_FUND_WALLET = "0xE2c71234567890AbCdEf1234567890aBcDeF1510"; // 标准40位
const MOCK_OWNER = "0x1234567890AbCdEf1234567890aBcDeF12345670";       // 标准40位

export function mockStats(): StatsResponse {
  return {
    totalAtmSpentBuying: "211164970000000000000000",
    totalDtsBoughtFromBuy: "11313066170000000000000000",
    totalDtsSpentSelling: "0",
    totalAtmReceivedFromSell: "0",
    buyExecutionCount: "128",
    sellExecutionCount: "94",
    totalGasCostWei: "45000000000000000",
    currentDtsPriceInAtm: "0.689193",
    currentAtmPriceInUsdt: "0.024923",
    lastExecutionTimestamp: String(Math.floor(Date.now() / 1000) - 180),
    isPaused: false,
    fundWallet: MOCK_FUND_WALLET,
    owner: MOCK_OWNER,
    // 基准锚点:模拟今日08:00已生成的情况
    priceMode: "atm_usdt",
    todayBaselineAvailable: true,
    todayBaselineDtsInAtm: "0.689193",
    todayBaselineAtmInUsdt: "0.024923",
    todayUpPct: "0.052",
    todayDownPct: "0.047",
  };
}

export function mockExecutions(
  limit: number,
  offset: number
): ExecutionResponse[] {
  const now = Math.floor(Date.now() / 1000);
  const all: ExecutionResponse[] = Array.from({ length: 200 }, (_, i) => {
    const side = i % 2 === 0 ? "buy" : "sell";
    const executedAt = now - i * 300;
    return {
      id: 200 - i,
      side,
      txHash: `0x${(i + 1).toString(16).padStart(64, "0")}`,
      blockNumber: 40000000 + i,
      caller: MOCK_FUND_WALLET,
      amountIn:
        side === "buy" ? "500000000000000000000" : "700000000000000000000",
      amountOut:
        side === "buy" ? "720000000000000000000" : "490000000000000000000",
      gasCostWei: "350000000000000",
      actualGasCostWei: "342000000000000",
      executedAt,
      recordedAt: executedAt + 2,
    };
  });
  return all.slice(offset, offset + limit);
}

const PERIOD_SECONDS: Record<KlinePeriod, number> = {
  "1m": 60,
  "5m": 300,
  "15m": 900,
  "1h": 3600,
  "4h": 14400,
  "1d": 86400,
};

// 用简单随机游走生成一段看起来真实的K线序列,围绕当前价上下漂移,方便本地
// 走查K线图曲线渲染效果与周期切换交互,不追求数值精确。
export function mockKline(
  period: KlinePeriod,
  from?: number,
  to?: number
): CandleResponse[] {
  const stepSeconds = PERIOD_SECONDS[period];
  const now = Math.floor(Date.now() / 1000);
  const toTs = to ?? now;
  const fromTs = from ?? toTs - 24 * 3600;
  const bucketCount = Math.max(1, Math.floor((toTs - fromTs) / stepSeconds));

  let price = 0.68; // 围绕 DTS/ATM 当前价格附近漂移
  const candles: CandleResponse[] = [];
  for (let i = 0; i < bucketCount; i++) {
    const open = price;
    const drift = (Math.random() - 0.5) * 0.01;
    const close = Math.max(0.01, open + drift);
    const high = Math.max(open, close) + Math.random() * 0.003;
    const low = Math.max(0.001, Math.min(open, close) - Math.random() * 0.003);
    candles.push({
      timestamp: fromTs + i * stepSeconds,
      open: open.toFixed(6),
      high: high.toFixed(6),
      low: low.toFixed(6),
      close: close.toFixed(6),
    });
    price = close;
  }
  return candles;
}

export function mockConfig(): ConfigDTO {
  return {
    tickIntervalMinSeconds: 60,
    tickIntervalMaxSeconds: 1800,
    priceMode: "atm_usdt",
    upPctMin: "0.045",
    upPctMax: "0.055",
    downPctMin: "0.04",
    downPctMax: "0.05",
    tickUnitPct: "0.005",
    hops: 2,
    sizingMode: "adaptive",
    minAmount: "100",
    maxAmount: "1000",
    maxSlippageBps: 300,
    tradingWindows: [],
  };
}
