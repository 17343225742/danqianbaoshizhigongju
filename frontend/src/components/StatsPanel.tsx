import { useEffect, useState, type ReactNode } from "react";
import { Card } from "./common/Card";
import { Skeleton } from "./common/Skeleton";
import { StatusBadge } from "./common/StatusBadge";
import { PauseControl } from "./PauseControl";
import { formatUnits } from "viem";
import {
  formatDecimalString,
  formatTokenAmount,
  formatUnixTime,
} from "../lib/format";
import type { StatsResponse } from "../types/api";
import { ChartBarIcon } from "./common/Icons";
import styles from "./StatsPanel.module.css";

interface StatsPanelProps {
  stats?: StatsResponse;
  isLoading: boolean;
  isOwner: boolean;
  isKeeperAddress: boolean;
  onRefetch: () => void;
}

// ATM/DTS 均为 18 位精度代币(见实现方案第三节代币技术事实)。
const ATM_DECIMALS = 18;
const DTS_DECIMALS = 18;

// 8项,能被4/2整除,固定列数网格不会出现"最后一行凑不满"的参差——资金地址
// 余额已经挪到 WalletStatusCard(那本来就是"资金地址"的属性,不是"调控统计"),
// 数量凑巧从10降到8,顺带解决了排版问题。
function StatItem({
  label,
  value,
  tone,
}: {
  label: string;
  value: ReactNode;
  tone?: "buy" | "sell";
}) {
  return (
    <div className={styles.item}>
      <span className={styles.label}>{label}</span>
      <span className={`${styles.value} ${tone ? styles[tone] : ""}`}>
        {value}
      </span>
    </div>
  );
}

// 将小数格式的百分比字符串("0.052")转成展示用的百分比字符串("5.2%"),
// 带2位有效小数,末尾0不留。
function fmtPct(raw: string): string {
  const n = Number(raw) * 100;
  if (!Number.isFinite(n)) return raw;
  return `${parseFloat(n.toFixed(2))}%`;
}

/** 今日基准锚点信息带:展示每天08:00北京时间冻结的基准价 + 当日涨跌幅上下限 + 当前偏离。
 *  `available=false` 时显示"计算中"占位,不展示空值迷惑用户。 */
function BaselineBar({ stats }: { stats: StatsResponse }) {
  const isDtsAtm = stats.priceMode === "dts_atm";
  const modeLabel = isDtsAtm ? "DTS/ATM 模式" : "ATM/USDT · 金本位";

  if (!stats.todayBaselineAvailable) {
    return (
      <div className={styles.baselineBar}>
        <span className={styles.baselineTitle}>今日基准锚点</span>
        <span className={styles.baselinePending}>
          计算中（等待今日 08:00 北京时间生成）
        </span>
        <span className={styles.baselineMode}>{modeLabel}</span>
      </div>
    );
  }

  const anchorPrice = isDtsAtm
    ? formatDecimalString(stats.todayBaselineDtsInAtm)
    : `$${formatDecimalString(stats.todayBaselineAtmInUsdt)}`;
  const anchorLabel = isDtsAtm ? "DTS/ATM" : "ATM/USDT";

  // ② 当前价格相对今日锚点的偏离百分比
  // currentDtsPriceInAtm / currentAtmPriceInUsdt 是链上 uint256（1e18精度），
  // 需要除以 1e18 才能和 baseline（shopspring decimal 字符串）比较。
  const rawChainPrice = isDtsAtm ? stats.currentDtsPriceInAtm : stats.currentAtmPriceInUsdt;
  const currentPrice = Number(formatUnits(BigInt(rawChainPrice || "0"), 18));
  const baseline = Number(isDtsAtm ? stats.todayBaselineDtsInAtm : stats.todayBaselineAtmInUsdt);
  const upBand = Number(stats.todayUpPct);
  const downBand = Number(stats.todayDownPct);
  const deviation = baseline > 0 ? (currentPrice - baseline) / baseline : 0;
  const deviationStr = `${deviation >= 0 ? "+" : ""}${(deviation * 100).toFixed(2)}%`;
  const inBand = deviation >= -downBand && deviation <= upBand;

  return (
    <div className={styles.baselineBar}>
      <span className={styles.baselineTitle}>今日基准锚点</span>
      <span className={styles.baselinePrice}>
        <span className={styles.baselinePriceLabel}>{anchorLabel}</span>
        <span className={styles.baselinePriceValue}>{anchorPrice}</span>
      </span>
      <span className={styles.baselineBand}>
        <span className={styles.bandUp}>+{fmtPct(stats.todayUpPct)}</span>
        <span className={styles.bandSep}>/</span>
        <span className={styles.bandDown}>−{fmtPct(stats.todayDownPct)}</span>
        <span className={styles.bandNote}>今日区间（全天冻结）</span>
      </span>
      {/* 当前偏离锚点的实时百分比：绿=区间内正常，红=已超出需要调控 */}
      <span className={inBand ? styles.deviationIn : styles.deviationOut}>
        偏离 {deviationStr}
      </span>
      <span className={styles.baselineMode}>{modeLabel}</span>
    </div>
  );
}

/** 合约统计面板,对齐 statsResponse 全部字段(除下述一项)。
 *
 * 注:方案原文列了"成功率"这一项,但 Keeper API(见 dto.go)只落库成功执行的
 * 记录,不统计失败次数,没有数据源可以算出这个指标——不编造数字,这里不展示
 * 该项;如果后续需要,得先在 Keeper 侧补失败计数的落库逻辑。 */
export function StatsPanel({
  stats,
  isLoading,
  isOwner,
  isKeeperAddress,
  onRefetch,
}: StatsPanelProps) {
  // ① 实时更新距上次执行的经过时间，每秒刷新一次
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  function formatElapsed(tsSecs: string): string {
    const secs = Math.max(0, Math.floor((now - Number(tsSecs) * 1000) / 1000));
    if (secs < 60) return `${secs}s 前`;
    if (secs < 3600) return `${Math.floor(secs / 60)}m ${secs % 60}s 前`;
    return `${Math.floor(secs / 3600)}h 前`;
  }
  return (
    <Card
      title="合约统计"
      icon={<ChartBarIcon />}
      actions={
        stats && (
          <div className={styles.headerMeta}>
            <span className={styles.lastExecTime}>
              最后执行 {formatUnixTime(stats.lastExecutionTimestamp)}
            </span>
            {/* ① 经过时间实时倒计时 */}
            <span className={styles.elapsed}>
              {formatElapsed(stats.lastExecutionTimestamp)}
            </span>
            <PauseControl
              isPaused={stats.isPaused}
              isOwner={isOwner}
              isKeeperAddress={isKeeperAddress}
              onDone={onRefetch}
            />
            <StatusBadge tone={stats.isPaused ? "danger" : "success"}>
              {stats.isPaused ? "已暂停" : "运行中"}
            </StatusBadge>
          </div>
        )
      }
    >
      {isLoading || !stats ? (
        <div className={styles.grid}>
          {Array.from({ length: 8 }).map((_, i) => (
            <Skeleton key={i} height={52} />
          ))}
        </div>
      ) : (
        <>
          <div className={styles.grid}>
            <StatItem
              label="买入花费ATM"
              value={formatTokenAmount(stats.totalAtmSpentBuying, ATM_DECIMALS)}
              tone="buy"
            />
            <StatItem
              label="买入得到DTS"
              value={formatTokenAmount(stats.totalDtsBoughtFromBuy, DTS_DECIMALS)}
              tone="buy"
            />
            <StatItem
              label="卖出得到ATM"
              value={formatTokenAmount(stats.totalAtmReceivedFromSell, ATM_DECIMALS)}
              tone="sell"
            />
            <StatItem
              label="卖出DTS数量"
              value={formatTokenAmount(stats.totalDtsSpentSelling, DTS_DECIMALS)}
              tone="sell"
            />
            <StatItem
              label="DTS/USDT价格"
              value={`$${(
                Number(formatUnits(BigInt(stats.currentDtsPriceInAtm || "0"), 18)) *
                Number(formatUnits(BigInt(stats.currentAtmPriceInUsdt || "0"), 18))
              ).toFixed(6)}`}
            />
            <StatItem
              label="ATM/USDT(金本位)"
              value={`$${formatTokenAmount(stats.currentAtmPriceInUsdt, 18, 6)}`}
            />
            <StatItem
              label="调控次数(买/卖)"
              value={`${stats.buyExecutionCount} / ${stats.sellExecutionCount}`}
            />
            <StatItem
              label="累计Gas消耗"
              value={`${formatTokenAmount(stats.totalGasCostWei, 18, 5)} BNB`}
            />
          </div>
          <BaselineBar stats={stats} />
        </>
      )}
    </Card>
  );
}
