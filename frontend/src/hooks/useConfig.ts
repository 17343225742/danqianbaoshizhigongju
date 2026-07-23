// GET/PUT /api/config 的 react-query 包装。PUT 走 SIWE 鉴权,401时通过
// onUnauthorized 回调交给 useAuth 清理失效token——两个hook解耦,本文件不需要
// 知道token怎么存的。
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, getConfig, updateConfig } from "../config/api";
import { isMockMode, mockConfig } from "../lib/mock";
import type { ConfigDTO } from "../types/api";

export function useConfigQuery() {
  return useQuery({
    queryKey: ["config"],
    queryFn: () =>
      isMockMode() ? Promise.resolve(mockConfig()) : getConfig(),
  });
}

export function useUpdateConfig(
  token: string | null,
  onUnauthorized: () => void
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (config: ConfigDTO) => {
      if (isMockMode()) {
        // mock模式下没有真实后端校验,直接回显提交的值,方便本地走查表单交互。
        return config;
      }
      if (!token) {
        throw new Error("请先登录");
      }
      try {
        return await updateConfig(config, token);
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          onUnauthorized();
        }
        throw err;
      }
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["config"], data);
    },
  });
}
