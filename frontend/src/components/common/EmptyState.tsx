import type { ReactNode } from "react";
import styles from "./EmptyState.module.css";

interface EmptyStateProps {
  icon?: ReactNode;
  title: string;
  hint?: string;
}

/** 统一的"空状态/占位状态"展示,合约未部署、未连接钱包、暂无数据等场景
 * 复用,保证视觉风格一致——不是每个组件各写一行灰字草草了事,尤其是并排
 * 卡片场景下,饱满的空状态比一行文字更不容易显得"这个板块坏了/漏了"。 */
export function EmptyState({ icon = "📭", title, hint }: EmptyStateProps) {
  return (
    <div className={styles.wrapper}>
      <span className={styles.icon}>{icon}</span>
      <p className={styles.title}>{title}</p>
      {hint && <p className={styles.hint}>{hint}</p>}
    </div>
  );
}
