// GET /api/kline 的 react-query 包装,按选中周期参数化请求。
import { useQuery } from "@tanstack/react-query";
import { getKline } from "../config/api";
import { isMockMode, mockKline } from "../lib/mock";
import type { KlinePeriod } from "../types/api";

const KLINE_POLL_INTERVAL_MS = 30_000;

export function useKline(period: KlinePeriod, from?: number, to?: number) {
  return useQuery({
    queryKey: ["kline", period, from, to],
    queryFn: () =>
      isMockMode()
        ? Promise.resolve(mockKline(period, from, to))
        : getKline(period, from, to),
    refetchInterval: KLINE_POLL_INTERVAL_MS,
  });
}
