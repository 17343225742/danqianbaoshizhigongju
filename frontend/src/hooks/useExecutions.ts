// GET /api/executions 的 react-query 包装,分页拉取执行历史记录。
import { useQuery } from "@tanstack/react-query";
import { getExecutions } from "../config/api";
import { isMockMode, mockExecutions } from "../lib/mock";

export function useExecutions(limit = 20, offset = 0) {
  return useQuery({
    queryKey: ["executions", limit, offset],
    queryFn: () =>
      isMockMode()
        ? Promise.resolve(mockExecutions(limit, offset))
        : getExecutions(limit, offset),
    refetchInterval: 30_000,
  });
}
