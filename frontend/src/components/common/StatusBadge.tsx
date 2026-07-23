import type { ReactNode } from "react";
import styles from "./StatusBadge.module.css";

type StatusTone = "success" | "danger" | "neutral" | "warning";

interface StatusBadgeProps {
  tone: StatusTone;
  children: ReactNode;
}

/** 连接状态/暂停状态一类的语义徽标,tone 决定颜色(绿=正常/成功,红=暂停/
 * 异常,黄=警告,灰=中性/未连接)。 */
export function StatusBadge({ tone, children }: StatusBadgeProps) {
  return <span className={`${styles.badge} ${styles[tone]}`}>{children}</span>;
}
