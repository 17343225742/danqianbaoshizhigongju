// GET /api/stats 的 react-query 包装,轮询展示合约统计+当前价格+暂停状态。
// 只读接口,不需要鉴权。
import { useQuery } from "@tanstack/react-query";
import { getStats } from "../config/api";
import { isMockMode, mockStats } from "../lib/mock";

const STATS_POLL_INTERVAL_MS = 20_000;

export function useStats() {
  return useQuery({
    queryKey: ["stats"],
    queryFn: () => (isMockMode() ? Promise.resolve(mockStats()) : getStats()),
    refetchInterval: STATS_POLL_INTERVAL_MS,
  });
}
