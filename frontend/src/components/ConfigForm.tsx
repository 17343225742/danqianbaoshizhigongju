import type { FormEvent } from "react";
import { useEffect, useState } from "react";
import { Card } from "./common/Card";
import { Skeleton } from "./common/Skeleton";
import { ErrorBanner } from "./common/ErrorBanner";
import { RangeField } from "./common/RangeField";
import { SlidersIcon } from "./common/Icons";
import { hhmmToMinute, minuteToHHMM } from "../lib/format";
import { useConfigQuery, useUpdateConfig } from "../hooks/useConfig";
import type { ConfigDTO, PriceMode, SizingMode, TimeSegmentDTO } from "../types/api";
import styles from "./ConfigForm.module.css";

interface ConfigFormProps {
  isAuthorized: boolean;
  token: string | null;
  isLoggingIn: boolean;
  onRequireLogin: () => void;
  onUnauthorized: () => void;
}

// 表单内部带稳定 id 的时间段（id 只用于 React key，不上报给后端）
interface FormWindow extends TimeSegmentDTO {
  id: string;
}

// 表单内部展示态:百分比字段用"5"表示5%(而不是后端小数"0.05"),提交前再转换。
// 区间字段拆成 min/max 两个独立 string state 便于 input 受控。
interface FormState {
  tickIntervalMinSeconds: string;
  tickIntervalMaxSeconds: string;
  priceMode: PriceMode;
  upPctMinPercent: string;
  upPctMaxPercent: string;
  downPctMinPercent: string;
  downPctMaxPercent: string;
  tickUnitPctPercent: string;
  hops: string;
  sizingMode: SizingMode;
  minAmount: string;
  maxAmount: string;
  maxSlippageBps: string;
  tradingWindows: FormWindow[];
}

function toFormState(dto: ConfigDTO): FormState {
  // toPrecision(12) 消除 0.04*100=4.000000000000001 这类 JS 浮点噪音
  const pct = (s: string) => String(parseFloat((Number(s) * 100).toPrecision(12)));
  return {
    tickIntervalMinSeconds: String(dto.tickIntervalMinSeconds),
    tickIntervalMaxSeconds: String(dto.tickIntervalMaxSeconds),
    priceMode: dto.priceMode,
    upPctMinPercent: pct(dto.upPctMin),
    upPctMaxPercent: pct(dto.upPctMax),
    downPctMinPercent: pct(dto.downPctMin),
    downPctMaxPercent: pct(dto.downPctMax),
    tickUnitPctPercent: pct(dto.tickUnitPct),
    hops: String(dto.hops),
    sizingMode: dto.sizingMode,
    minAmount: dto.minAmount,
    maxAmount: dto.maxAmount,
    maxSlippageBps: String(dto.maxSlippageBps),
    tradingWindows: dto.tradingWindows.map((w) => ({
      ...w,
      id: crypto.randomUUID(),
    })),
  };
}

// 校验与后端 configDTO.toConfig()(keeper-bot/internal/api/dto.go)逐项对齐。
// 前端提前给出错误提示改善体验,真正的强校验仍在后端边界执行。
function validate(form: FormState): string | null {
  const minInterval = Number(form.tickIntervalMinSeconds);
  const maxInterval = Number(form.tickIntervalMaxSeconds);
  if (!Number.isFinite(minInterval) || minInterval < 10) return "调控间隔最小值至少为10秒";
  if (!Number.isFinite(maxInterval) || maxInterval < minInterval) return "调控间隔最大值不能小于最小值";

  const inRange = (v: number) => Number.isFinite(v) && v >= 0 && v <= 1;
  const upMin = Number(form.upPctMinPercent) / 100;
  const upMax = Number(form.upPctMaxPercent) / 100;
  const downMin = Number(form.downPctMinPercent) / 100;
  const downMax = Number(form.downPctMaxPercent) / 100;
  if (![upMin, upMax, downMin, downMax].every(inRange)) return "涨跌幅必须在 0~100% 之间";
  if (upMax < upMin) return "涨幅上限不能小于涨幅下限";
  if (downMax < downMin) return "跌幅上限不能小于跌幅下限";

  const tickUnitPct = Number(form.tickUnitPctPercent) / 100;
  if (!inRange(tickUnitPct)) return "单跳宽度必须在 0~100% 之间";

  const hops = Number(form.hops);
  if (!Number.isInteger(hops) || hops <= 0) return "缓冲跳数必须是大于0的整数";

  const minAmt = Number(form.minAmount);
  const maxAmt = Number(form.maxAmount);
  if (!Number.isFinite(minAmt) || minAmt < 0) return "最小金额不能为负";
  if (!Number.isFinite(maxAmt) || maxAmt < minAmt) return "最大金额不能小于最小金额";

  const slippage = Number(form.maxSlippageBps);
  if (!Number.isInteger(slippage) || slippage < 0 || slippage > 10_000) {
    return "滑点保护必须在 0~10000 基点之间";
  }
  for (const w of form.tradingWindows) {
    if (w.startMinute < 0 || w.startMinute >= 1440 || w.endMinute < 0 || w.endMinute >= 1440) {
      return "交易时间段必须在 00:00~23:59 之间";
    }
  }
  return null;
}

function toConfigDTO(form: FormState): ConfigDTO {
  const fromPct = (s: string) => (Number(s) / 100).toString();
  return {
    tickIntervalMinSeconds: Number(form.tickIntervalMinSeconds),
    tickIntervalMaxSeconds: Number(form.tickIntervalMaxSeconds),
    priceMode: form.priceMode,
    upPctMin: fromPct(form.upPctMinPercent),
    upPctMax: fromPct(form.upPctMaxPercent),
    downPctMin: fromPct(form.downPctMinPercent),
    downPctMax: fromPct(form.downPctMaxPercent),
    tickUnitPct: fromPct(form.tickUnitPctPercent),
    hops: Number(form.hops),
    sizingMode: form.sizingMode,
    minAmount: form.minAmount,
    maxAmount: form.maxAmount,
    maxSlippageBps: Number(form.maxSlippageBps),
    // 提交前去掉仅用于 React key 的内部 id
    tradingWindows: form.tradingWindows.map(({ id: _id, ...w }) => w),
  };
}

/** 调控参数设置表单。仅 owner/资金地址登录后可编辑,未登录时全部字段只读
 * 展示当前生效值(遵照 CLAUDE.md 数字输入规范:onChange只做值更新,校验规则
 * 只在提交时跑,不在每次按键时报错打断输入)。 */
export function ConfigForm({
  isAuthorized,
  token,
  isLoggingIn,
  onRequireLogin,
  onUnauthorized,
}: ConfigFormProps) {
  const configQuery = useConfigQuery();
  const updateMutation = useUpdateConfig(token, onUnauthorized);
  const [form, setForm] = useState<FormState | null>(null);
  const [validationError, setValidationError] = useState<string | null>(null);

  // 保存成功3秒后自动重置，避免提示一直挂着
  useEffect(() => {
    if (!updateMutation.isSuccess) return;
    const timer = setTimeout(() => updateMutation.reset(), 3000);
    return () => clearTimeout(timer);
  }, [updateMutation.isSuccess]); // eslint-disable-line react-hooks/exhaustive-deps

  // 拿到服务端当前生效配置后初始化本地表单state;之后服务端轮询刷新不再
  // 覆盖用户正在编辑的草稿,避免"改到一半突然被刷新的服务端数据打断"。
  useEffect(() => {
    if (configQuery.data && !form) {
      setForm(toFormState(configQuery.data));
    }
  }, [configQuery.data, form]);

  const editable = isAuthorized && !!token;

  function updateField<K extends keyof FormState>(key: K, value: FormState[K]) {
    setForm((prev) => (prev ? { ...prev, [key]: value } : prev));
  }

  function addTradingWindow() {
    setForm((prev) =>
      prev
        ? { ...prev, tradingWindows: [...prev.tradingWindows, { id: crypto.randomUUID(), startMinute: 480, endMinute: 1200 }] }
        : prev
    );
  }

  function removeTradingWindow(id: string) {
    setForm((prev) =>
      prev ? { ...prev, tradingWindows: prev.tradingWindows.filter((w) => w.id !== id) } : prev
    );
  }

  function updateTradingWindow(id: string, field: "startMinute" | "endMinute", hhmm: string) {
    setForm((prev) => {
      if (!prev) return prev;
      return {
        ...prev,
        tradingWindows: prev.tradingWindows.map((w) =>
          w.id === id ? { ...w, [field]: hhmmToMinute(hhmm) } : w
        ),
      };
    });
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!form) return;
    const error = validate(form);
    if (error) { setValidationError(error); return; }
    setValidationError(null);
    updateMutation.mutate(toConfigDTO(form));
  }

  return (
    <Card
      title="调控参数设置"
      icon={<SlidersIcon />}
      actions={
        !editable && (
          <button
            type="button"
            className={styles.loginButton}
            onClick={onRequireLogin}
            disabled={isLoggingIn}
          >
            {isLoggingIn ? "登录中…" : "登录以编辑"}
          </button>
        )
      }
    >
      {configQuery.isLoading || !form ? (
        <Skeleton height={320} />
      ) : configQuery.isError ? (
        <ErrorBanner message="加载调控参数失败" onRetry={() => configQuery.refetch()} />
      ) : (
        <form onSubmit={handleSubmit} className={styles.form}>
          {/* ③ 检测到授权地址但尚未登录时给出引导提示 */}
          {isAuthorized && !token && (
            <p className={styles.loginHint}>
              ✓ 检测到授权地址，点击右上角"登录以编辑"即可修改参数
            </p>
          )}

          {/* 价格基准模式 */}
          <div className={styles.section}>
            <span className={styles.sectionLabel}>价格基准模式</span>
            <div className={styles.radioGroup}>
              {(["dts_atm", "atm_usdt"] as PriceMode[]).map((mode) => (
                <label key={mode} className={styles.radioLabel}>
                  <input
                    type="radio"
                    name="priceMode"
                    value={mode}
                    checked={form.priceMode === mode}
                    disabled={!editable}
                    onChange={() => updateField("priceMode", mode)}
                  />
                  {mode === "dts_atm" ? "DTS/ATM（链上比值）" : "ATM/USDT（金本位 · 2跳）"}
                </label>
              ))}
            </div>
          </div>

          {/* 区间参数 */}
          <div className={styles.grid}>
            <RangeField
              label="调控间隔"
              suffix="秒"
              minValue={form.tickIntervalMinSeconds}
              maxValue={form.tickIntervalMaxSeconds}
              onMinChange={(v) => updateField("tickIntervalMinSeconds", v)}
              onMaxChange={(v) => updateField("tickIntervalMaxSeconds", v)}
              disabled={!editable}
              step="1"
              min="10"
            />
            <RangeField
              label="每日涨幅区间"
              suffix="%"
              minValue={form.upPctMinPercent}
              maxValue={form.upPctMaxPercent}
              onMinChange={(v) => updateField("upPctMinPercent", v)}
              onMaxChange={(v) => updateField("upPctMaxPercent", v)}
              disabled={!editable}
              step="0.1"
              min="0"
            />
            <RangeField
              label="每日跌幅区间"
              suffix="%"
              minValue={form.downPctMinPercent}
              maxValue={form.downPctMaxPercent}
              onMinChange={(v) => updateField("downPctMinPercent", v)}
              onMaxChange={(v) => updateField("downPctMaxPercent", v)}
              disabled={!editable}
              step="0.1"
              min="0"
            />
            <RangeField
              label="买卖金额区间"
              suffix="USDT"
              minValue={form.minAmount}
              maxValue={form.maxAmount}
              onMinChange={(v) => updateField("minAmount", v)}
              onMaxChange={(v) => updateField("maxAmount", v)}
              disabled={!editable}
              step="1"
              min="0"
            />
          </div>

          {/* 单值字段 */}
          <div className={styles.grid}>
            <label className={styles.field}>
              <span>单跳宽度(%)</span>
              <input
                type="number"
                step="0.01"
                disabled={!editable}
                value={form.tickUnitPctPercent}
                onChange={(e) => updateField("tickUnitPctPercent", e.target.value)}
              />
            </label>
            <label className={styles.field}>
              <span>缓冲跳数</span>
              <input
                type="number"
                min={1}
                step={1}
                disabled={!editable}
                value={form.hops}
                onChange={(e) => updateField("hops", e.target.value)}
              />
            </label>
            <label className={styles.field}>
              <span>金额模式</span>
              <select
                disabled={!editable}
                value={form.sizingMode}
                onChange={(e) => updateField("sizingMode", e.target.value as SizingMode)}
              >
                <option value="adaptive">自适应</option>
                <option value="fixed">固定</option>
              </select>
            </label>
            <label className={styles.field}>
              <span>滑点保护(基点)</span>
              <input
                type="number"
                min={0}
                max={10000}
                step={1}
                disabled={!editable}
                value={form.maxSlippageBps}
                onChange={(e) => updateField("maxSlippageBps", e.target.value)}
              />
            </label>
          </div>

          {/* 时间段 */}
          <div className={styles.windowsSection}>
            <div className={styles.windowsHeader}>
              <span>允许调控的时间段（北京时间，不填=全天不限制）</span>
              {editable && (
                <button type="button" className={styles.addButton} onClick={addTradingWindow}>
                  + 添加时段
                </button>
              )}
            </div>
            {form.tradingWindows.length === 0 ? (
              <p className={styles.windowsEmpty}>全天不限制</p>
            ) : (
              form.tradingWindows.map((w) => (
                <div key={w.id} className={styles.windowRow}>
                  <input
                    type="time"
                    disabled={!editable}
                    value={minuteToHHMM(w.startMinute)}
                    onChange={(e) => updateTradingWindow(w.id, "startMinute", e.target.value)}
                  />
                  <span>至</span>
                  <input
                    type="time"
                    disabled={!editable}
                    value={minuteToHHMM(w.endMinute)}
                    onChange={(e) => updateTradingWindow(w.id, "endMinute", e.target.value)}
                  />
                  {editable && (
                    <button type="button" className={styles.removeButton} onClick={() => removeTradingWindow(w.id)}>
                      ✕
                    </button>
                  )}
                </div>
              ))
            )}
          </div>

          {validationError && <ErrorBanner message={validationError} />}
          {updateMutation.isError && (
            <ErrorBanner
              message={updateMutation.error instanceof Error ? updateMutation.error.message : "保存失败"}
            />
          )}
          {updateMutation.isSuccess && (
            <p className={styles.successNote}>✅ 参数已保存，下一次调控节点起生效</p>
          )}

          {editable && (
            <button type="submit" className={styles.submitButton} disabled={updateMutation.isPending}>
              {updateMutation.isPending ? "保存中…" : "💾 保存修改"}
            </button>
          )}
        </form>
      )}
    </Card>
  );
}
