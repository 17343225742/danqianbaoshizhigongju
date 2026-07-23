// Keeper REST API 的 fetch 封装。所有请求走这里,统一处理 base URL、错误
// 提取(读后端 { error: string } 结构)、超大响应体这类横切逻辑,hooks 层
// 不重复写 fetch 样板代码。
import { KEEPER_API_BASE_URL } from "./contracts";
import type {
  CandleResponse,
  ConfigDTO,
  ExecutionResponse,
  KlinePeriod,
  NonceResponse,
  StatsResponse,
  VerifyResponse,
} from "../types/api";

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
    this.name = "ApiError";
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${KEEPER_API_BASE_URL}${path}`, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...init?.headers,
    },
  });

  if (!res.ok) {
    let message = `请求失败(HTTP ${res.status})`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body?.error) message = body.error;
    } catch {
      // 响应体不是JSON(比如网关502返回HTML),保留上面的默认message。
    }
    throw new ApiError(res.status, message);
  }

  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export function getStats(): Promise<StatsResponse> {
  return request("/api/stats");
}

export function getExecutions(
  limit = 50,
  offset = 0
): Promise<ExecutionResponse[]> {
  return request(`/api/executions?limit=${limit}&offset=${offset}`);
}

export function getKline(
  period: KlinePeriod,
  from?: number,
  to?: number
): Promise<CandleResponse[]> {
  const params = new URLSearchParams({ period });
  if (from !== undefined) params.set("from", String(from));
  if (to !== undefined) params.set("to", String(to));
  return request(`/api/kline?${params.toString()}`);
}

export function getConfig(): Promise<ConfigDTO> {
  return request("/api/config");
}

export function updateConfig(
  config: ConfigDTO,
  token: string
): Promise<ConfigDTO> {
  return request("/api/config", {
    method: "PUT",
    headers: { Authorization: `Bearer ${token}` },
    body: JSON.stringify(config),
  });
}

export function getAuthNonce(): Promise<NonceResponse> {
  return request("/api/auth/nonce");
}

export function verifySignature(
  message: string,
  signature: string
): Promise<VerifyResponse> {
  return request("/api/auth/verify", {
    method: "POST",
    body: JSON.stringify({ message, signature }),
  });
}

export interface UpdateKeeperRPCResponse {
  rpcURL: string;
  connected: boolean;
  persisted: boolean;
  note: string;
}

/** 热切换 Keeper 后端 RPC 节点(纯内存态,重启后回退到环境变量)。
 *  需要 owner 级别的 JWT token(requireOwner 中间件)。 */
export function updateKeeperRPC(
  rpcURL: string,
  token: string
): Promise<UpdateKeeperRPCResponse> {
  return request("/api/settings/keeper-rpc", {
    method: "PUT",
    headers: { Authorization: `Bearer ${token}` },
    body: JSON.stringify({ rpcURL }),
  });
}
