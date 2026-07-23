import { useState } from "react";
import { Card } from "./common/Card";
import { Skeleton } from "./common/Skeleton";
import { ErrorBanner } from "./common/ErrorBanner";
import { EmptyState } from "./common/EmptyState";
import { StatusBadge } from "./common/StatusBadge";
import { HistoryIcon, InboxEmptyIcon } from "./common/Icons";
import { useExecutions } from "../hooks/useExecutions";
import { formatTokenAmount, formatUnixTime, shortenAddress } from "../lib/format";
import styles from "./ExecutionHistory.module.css";

const PAGE_SIZE = 10;

/** 执行历史表格。方案原文的板块清单没有明确列出这个,但 Keeper API 已经
 * 提供了 GET /api/executions,补上作为增强项:能看到统计面板之外的逐笔明细,
 * 对核对Gas/滑点是否符合预期有直接帮助。 */
export function ExecutionHistory() {
  const [page, setPage] = useState(0);
  const { data, isLoading, isError, refetch } = useExecutions(
    PAGE_SIZE,
    page * PAGE_SIZE
  );

  return (
    <Card title="执行历史" icon={<HistoryIcon />}>
      {isLoading ? (
        <Skeleton height={240} />
      ) : isError ? (
        <ErrorBanner message="加载执行历史失败" onRetry={() => refetch()} />
      ) : !data || data.length === 0 ? (
        <EmptyState icon={<InboxEmptyIcon size={32} />} title="暂无执行记录" />
      ) : (
        <>
          <div className={styles.tableWrapper}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>方向</th>
                  <th>投入</th>
                  <th>得到</th>
                  <th>实际Gas</th>
                  <th>执行时间</th>
                  <th>交易哈希</th>
                </tr>
              </thead>
              <tbody>
                {data.map((r) => (
                  <tr key={r.id}>
                    <td>
                      <StatusBadge tone={r.side === "buy" ? "success" : "danger"}>
                        {r.side === "buy" ? "买入" : "卖出"}
                      </StatusBadge>
                    </td>
                    <td className="mono">
                      {formatTokenAmount(r.amountIn, 18)}{" "}
                      <span style={{ color: "var(--text-dim)", fontSize: 11 }}>
                        {r.side === "buy" ? "ATM" : "DTS"}
                      </span>
                    </td>
                    <td className="mono">
                      {formatTokenAmount(r.amountOut, 18)}{" "}
                      <span style={{ color: "var(--text-dim)", fontSize: 11 }}>
                        {r.side === "buy" ? "DTS" : "ATM"}
                      </span>
                    </td>
                    <td className="mono">
                      {formatTokenAmount(r.actualGasCostWei, 18, 5)} BNB
                    </td>
                    <td>{formatUnixTime(r.executedAt)}</td>
                    <td className="mono">
                      <a
                        href={`https://bscscan.com/tx/${r.txHash}`}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {shortenAddress(r.txHash)}
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className={styles.pagination}>
            <button
              type="button"
              disabled={page === 0}
              onClick={() => setPage((p) => p - 1)}
            >
              ← 上一页
            </button>
            <span>第 {page + 1} 页</span>
            <button
              type="button"
              disabled={data.length < PAGE_SIZE}
              onClick={() => setPage((p) => p + 1)}
            >
              下一页 →
            </button>
          </div>
        </>
      )}
    </Card>
  );
}
