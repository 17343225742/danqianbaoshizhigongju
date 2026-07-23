import styles from "./Skeleton.module.css";

interface SkeletonProps {
  width?: string | number;
  height?: string | number;
}

/** 数据加载中的占位骨架屏,统计卡片/表格首次拉取数据时用它顶位置,避免布局
 * 跳动(CLS)。 */
export function Skeleton({ width = "100%", height = 16 }: SkeletonProps) {
  return <span className={styles.skeleton} style={{ width, height }} />;
}
