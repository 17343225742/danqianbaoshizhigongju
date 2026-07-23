// SIWE(简化版)登录流程:GET nonce -> 钱包签名 -> POST verify 换 token。
// 对齐后端 keeper-bot/internal/api/auth/siwe.go 的消息格式与流程顺序。
import { useCallback, useEffect, useState } from "react";
import { useAccount, useSignMessage } from "wagmi";
import { ApiError, getAuthNonce, verifySignature } from "../config/api";

const TOKEN_STORAGE_KEY = "dts-atm-keeper-token";

interface StoredSession {
  token: string;
  address: string;
}

function loadStoredSession(): StoredSession | null {
  try {
    const raw = sessionStorage.getItem(TOKEN_STORAGE_KEY);
    return raw ? (JSON.parse(raw) as StoredSession) : null;
  } catch {
    return null;
  }
}

function saveStoredSession(session: StoredSession | null) {
  if (session) {
    sessionStorage.setItem(TOKEN_STORAGE_KEY, JSON.stringify(session));
  } else {
    sessionStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

/** token 存 sessionStorage(不用localStorage,关闭标签页需要重新登录,契合
 * "老大偶尔改一次参数"这种低频运营场景、降低token长期滞留风险),并与当前
 * 连接地址绑定——切换钱包地址后自动失效,避免"用A地址登录后切到B地址,界面
 * 却仍显示已登录"这种误导。 */
export function useAuth() {
  const { address } = useAccount();
  const { signMessageAsync } = useSignMessage();
  const [token, setToken] = useState<string | null>(null);
  const [isLoggingIn, setIsLoggingIn] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // 连接地址变化(含断开连接)时,如果本地存的token不是给这个地址签发的,
  // 立即清空,不信任"曾经登录过"这个状态。
  useEffect(() => {
    const stored = loadStoredSession();
    if (
      !address ||
      !stored ||
      stored.address.toLowerCase() !== address.toLowerCase()
    ) {
      setToken(null);
      return;
    }
    setToken(stored.token);
  }, [address]);

  const login = useCallback(async () => {
    if (!address) {
      setError("请先连接钱包");
      return;
    }
    setIsLoggingIn(true);
    setError(null);
    try {
      const { message } = await getAuthNonce();
      const signature = await signMessageAsync({ message });
      const { token: newToken } = await verifySignature(message, signature);
      setToken(newToken);
      saveStoredSession({ token: newToken, address });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "登录失败,请重试");
    } finally {
      setIsLoggingIn(false);
    }
  }, [address, signMessageAsync]);

  const logout = useCallback(() => {
    setToken(null);
    saveStoredSession(null);
  }, []);

  // 供 useUpdateConfig 在收到 401 时调用:清空失效token并提示重新登录。
  const handleUnauthorized = useCallback(() => {
    setToken(null);
    saveStoredSession(null);
    setError("登录凭证已过期,请重新登录");
  }, []);

  return {
    token,
    isLoggedIn: !!token,
    isLoggingIn,
    error,
    login,
    logout,
    handleUnauthorized,
  };
}
