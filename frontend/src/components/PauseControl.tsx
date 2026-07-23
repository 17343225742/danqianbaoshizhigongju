import { useEffect, useState } from "react";
import type { Address } from "viem";
import { useWaitForTransactionReceipt, useWriteContract } from "wagmi";
import { marketMakerAbi } from "../config/marketMakerAbi";
import { CONTRACTS } from "../config/contracts";
import styles from "./PauseControl.module.css";

interface PauseControlProps {
  isPaused: boolean;
  isOwner: boolean;
  isKeeperAddress: boolean;
  onDone: () => void;
}

/** 紧急暂停/恢复操作按钮。合约层面 pause() 允许 keeper 或 owner 调用,
 * unpause() 仅 owner(见 DtsAtmMarketMaker.sol)——这是市值管理工具的紧急
 * 干预手段:链下Keeper异常、价格剧烈异动等场景下能立刻掐断
 * executeBuy/executeSell,不需要等owner也在场。点击后要求二次确认,避免
 * 手滑误触改变运行状态。 */
export function PauseControl({
  isPaused,
  isOwner,
  isKeeperAddress,
  onDone,
}: PauseControlProps) {
  const [confirming, setConfirming] = useState(false);
  const {
    writeContract,
    data: txHash,
    isPending,
    error,
  } = useWriteContract();
  const { isSuccess: isConfirmed } = useWaitForTransactionReceipt({
    hash: txHash,
  });

  useEffect(() => {
    if (isConfirmed) {
      onDone();
      setConfirming(false);
    }
    // onDone 每次渲染都是新引用,不放进依赖数组,只在交易确认状态变化时触发。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isConfirmed]);

  // unpause 仅owner;pause 允许owner或keeper——和合约修饰符逐条对齐,不多开口子。
  const canOperate = isPaused ? isOwner : isOwner || isKeeperAddress;
  if (!canOperate || !CONTRACTS.marketMaker) return null;

  function trigger() {
    if (!CONTRACTS.marketMaker) return;
    writeContract({
      address: CONTRACTS.marketMaker as Address,
      abi: marketMakerAbi,
      functionName: isPaused ? "unpause" : "pause",
    });
  }

  if (confirming) {
    return (
      <span className={styles.confirmRow}>
        <span className={styles.confirmText}>
          {isPaused ? "确定恢复调控?" : "确定紧急暂停?"}
        </span>
        <button
          type="button"
          className={styles.confirmButton}
          disabled={isPending}
          onClick={trigger}
        >
          {isPending ? "处理中…" : "确认"}
        </button>
        <button
          type="button"
          className={styles.cancelButton}
          disabled={isPending}
          onClick={() => setConfirming(false)}
        >
          取消
        </button>
      </span>
    );
  }

  return (
    <span className={styles.wrapper}>
      <button
        type="button"
        className={isPaused ? styles.resumeButton : styles.pauseButton}
        onClick={() => setConfirming(true)}
      >
        {isPaused ? "▶️ 恢复调控" : "⏸ 紧急暂停"}
      </button>
      {error && <span className={styles.error}>{error.message}</span>}
    </span>
  );
}
