// Keeper 后端 RPC 热切换面板:仅 owner 登录后可见,允许在不重启 Keeper
// 进程的情况下切换 BSC 节点,切换效果是内存态(重启后回退到.env配置)。
import { useState } from "react";
import { Card } from "./common/Card";
import { ServerIcon } from "./common/Icons";
import { ErrorBanner } from "./common/ErrorBanner";
import { ApiError, updateKeeperRPC } from "../config/api";
import styles from "./RpcSettingsPanel.module.css";

interface RpcSettingsPanelProps {
  /** 仅 owner 才能操作:requireOwner 中间件在后端已强制,前端也按 isOwner
   *  控制面板可见性,避免非 owner 看到一个永远返回403的功能入口。 */
  isOwner: boolean;
  token: string | null;
}

/** Keeper 后端 RPC 热切换。输入新节点 URL → PUT /api/settings/keeper-rpc
 *  → 后端 Executor.Reconnect 热切换 ethclient,当前节点挂了也能用这里救活。
 *  切换是纯内存态,重启后回退到环境变量,面板展示 note 说明此行为。 */
export function RpcSettingsPanel({ isOwner, token }: RpcSettingsPanelProps) {
  const [rpcURL, setRpcURL] = useState("");
  const [isPending, setIsPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);

  if (!isOwner) return null;

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    const url = rpcURL.trim();
    if (!url) { setError("RPC URL 不能为空"); return; }
    if (!url.startsWith("http://") && !url.startsWith("https://") && !url.startsWith("wss://") && !url.startsWith("ws://")) {
      setError("RPC URL 必须以 http:// / https:// / ws:// / wss:// 开头");
      return;
    }
    if (!token) { setError("请先以 Owner 身份登录"); return; }
    setError(null);
    setSuccess(null);
    setIsPending(true);
    try {
      const resp = await updateKeeperRPC(url, token);
      setSuccess(
        resp.connected
          ? `✅ 切换成功 → ${resp.rpcURL}${resp.note ? `（${resp.note}）` : ""}`
          : `⚠️ 节点返回但连接测试失败，请检查 URL`
      );
      setRpcURL("");
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.status === 403 ? "权限不足（需要 Owner 身份）" : err.message);
      } else {
        setError(err instanceof Error ? err.message : "切换失败");
      }
    } finally {
      setIsPending(false);
    }
  }

  return (
    <Card title="节点设置" icon={<ServerIcon />}>
      <form onSubmit={handleSubmit} className={styles.form}>
        <p className={styles.hint}>
          热切换 Keeper 后端 BSC 节点，无需重启进程。切换为内存态，Keeper 重启后回退到环境变量配置。
        </p>
        <div className={styles.row}>
          <input
            type="text"
            className={styles.input}
            placeholder="https://bsc-dataseed1.binance.org"
            value={rpcURL}
            onChange={(e) => setRpcURL(e.target.value)}
            disabled={isPending}
            aria-label="新 RPC 节点 URL"
          />
          <button
            type="submit"
            className={styles.button}
            disabled={isPending}
          >
            {isPending ? "切换中…" : "切换节点"}
          </button>
        </div>
        {error && <ErrorBanner message={error} />}
        {success && <p className={styles.successNote}>{success}</p>}
      </form>
    </Card>
  );
}
