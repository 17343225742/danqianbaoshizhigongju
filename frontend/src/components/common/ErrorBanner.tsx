import styles from "./ErrorBanner.module.css";

interface ErrorBannerProps {
  message: string;
  onRetry?: () => void;
}

/** 统一的错误提示条,API请求失败时各组件复用同一个视觉样式,不必各自造轮子。 */
export function ErrorBanner({ message, onRetry }: ErrorBannerProps) {
  return (
    <div className={styles.banner}>
      <span>⚠️ {message}</span>
      {onRetry && (
        <button
          type="button"
          className={styles.retryButton}
          onClick={onRetry}
        >
          重试
        </button>
      )}
    </div>
  );
}
