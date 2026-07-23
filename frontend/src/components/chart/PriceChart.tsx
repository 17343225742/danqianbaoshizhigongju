// "游龙丝滑"K线的技术落地点:lightweight-charts 的 BaselineSeries + Curved
// 曲线插值,不用传统蜡烛图——用收盘价连成平滑曲线,基准线(围绕当根K线的开盘价)
// 上方涨色、下方跌色分区填充。周期切换对应 Keeper GET /api/kline?period=
// 支持的 1m/5m/15m/1h/4h/1d。
import { useEffect, useRef, useState } from "react";
import {
  BaselineSeries,
  LineType,
  createChart,
  type IChartApi,
  type ISeriesApi,
  type UTCTimestamp,
} from "lightweight-charts";
import { Card } from "../common/Card";
import { LineChartIcon } from "../common/Icons";
import { Skeleton } from "../common/Skeleton";
import { useKline } from "../../hooks/useKline";
import type { KlinePeriod } from "../../types/api";
import styles from "./PriceChart.module.css";

const PERIODS: { value: KlinePeriod; label: string }[] = [
  { value: "1m", label: "1分钟" },
  { value: "5m", label: "5分钟" },
  { value: "15m", label: "15分钟" },
  { value: "1h", label: "1小时" },
  { value: "4h", label: "4小时" },
  { value: "1d", label: "1天" },
];

const CHART_HEIGHT = 360;

export function PriceChart() {
  const [period, setPeriod] = useState<KlinePeriod>("15m");
  const { data: candles, isLoading, isError } = useKline(period);
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const seriesRef = useRef<ISeriesApi<"Baseline"> | null>(null);

  // 图表实例只在挂载时创建一次,容器宽度变化交给 ResizeObserver,不依赖
  // React重渲染去调整——lightweight-charts是命令式API,混进React渲染周期
  // 反而容易产生"每次数据更新都整个重建图表"这种性能问题。
  useEffect(() => {
    if (!containerRef.current) return;
    const chart = createChart(containerRef.current, {
      layout: {
        background: { color: "transparent" },
        textColor: "#9ca3af",
      },
      grid: {
        vertLines: { color: "rgba(255,255,255,0.04)" },
        horzLines: { color: "rgba(255,255,255,0.04)" },
      },
      rightPriceScale: { borderColor: "#262633" },
      timeScale: { borderColor: "#262633" },
      height: CHART_HEIGHT,
    });
    const series = chart.addSeries(BaselineSeries, {
      baseValue: { type: "price", price: 0 },
      lineType: LineType.Curved,
      lineWidth: 2,
      topLineColor: "#22c55e",
      topFillColor1: "rgba(34, 197, 94, 0.28)",
      topFillColor2: "rgba(34, 197, 94, 0.02)",
      bottomLineColor: "#ef4444",
      bottomFillColor1: "rgba(239, 68, 68, 0.02)",
      bottomFillColor2: "rgba(239, 68, 68, 0.28)",
      priceFormat: { type: "price", precision: 6, minMove: 0.000001 },
    });
    chartRef.current = chart;
    seriesRef.current = series;

    const resizeObserver = new ResizeObserver((entries) => {
      const { width } = entries[0].contentRect;
      chart.applyOptions({ width });
    });
    resizeObserver.observe(containerRef.current);

    return () => {
      resizeObserver.disconnect();
      chart.remove();
      chartRef.current = null;
      seriesRef.current = null;
    };
  }, []);

  // K线数据变化时更新曲线。baseValue取当根序列首根的开盘价作基准,围绕它
  // 判断曲线在基准线上方(涨,绿色区)还是下方(跌,红色区)。
  useEffect(() => {
    if (!seriesRef.current || !candles || candles.length === 0) return;
    const points = candles.map((c) => ({
      time: c.timestamp as UTCTimestamp,
      value: Number(c.close),
    }));
    const baseValue = Number(candles[0].open);
    seriesRef.current.applyOptions({
      baseValue: { type: "price", price: baseValue },
    });
    seriesRef.current.setData(points);
    chartRef.current?.timeScale().fitContent();
  }, [candles]);

  const showEmpty = !isLoading && !isError && candles && candles.length === 0;

  return (
    <Card
      title="价格走势"
      icon={<LineChartIcon />}
      actions={
        <div className={styles.periodTabs}>
          {PERIODS.map((p) => (
            <button
              key={p.value}
              type="button"
              className={`${styles.periodButton} ${
                period === p.value ? styles.active : ""
              }`}
              onClick={() => setPeriod(p.value)}
            >
              {p.label}
            </button>
          ))}
        </div>
      }
    >
      <div className={styles.chartWrapper}>
        {isLoading && !candles && (
          <div className={styles.overlay}>
            <Skeleton height={CHART_HEIGHT} />
          </div>
        )}
        {isError && <div className={styles.overlay}>K线数据加载失败</div>}
        {showEmpty && <div className={styles.overlay}>暂无K线数据</div>}
        <div ref={containerRef} className={styles.chartContainer} />
      </div>
    </Card>
  );
}
