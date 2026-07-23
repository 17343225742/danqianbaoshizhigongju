// 区间输入组件:两个数字 input 并排,中间用"~"分隔,视觉上表达"最小值~最大值"
// 的范围概念。用于调控间隔、涨跌幅区间、买卖金额区间等所有 min/max 字段。
import styles from "./RangeField.module.css";

interface RangeFieldProps {
  label: string;
  minValue: string;
  maxValue: string;
  onMinChange: (v: string) => void;
  onMaxChange: (v: string) => void;
  disabled?: boolean;
  step?: string;
  min?: string;
  /** 展示在两侧输入框后的单位说明,如"秒"、"%"、"USDT" */
  suffix?: string;
}

export function RangeField({
  label,
  minValue,
  maxValue,
  onMinChange,
  onMaxChange,
  disabled = false,
  step,
  min,
  suffix,
}: RangeFieldProps) {
  return (
    <div className={styles.field}>
      <span className={styles.label}>
        {label}
        {suffix && <span className={styles.suffix}>{suffix}</span>}
      </span>
      <div className={styles.row}>
        <input
          type="number"
          className={styles.input}
          value={minValue}
          disabled={disabled}
          step={step}
          min={min}
          onChange={(e) => onMinChange(e.target.value)}
          placeholder="最小"
          aria-label={`${label}最小值`}
        />
        <span className={styles.sep}>~</span>
        <input
          type="number"
          className={styles.input}
          value={maxValue}
          disabled={disabled}
          step={step}
          min={min}
          onChange={(e) => onMaxChange(e.target.value)}
          placeholder="最大"
          aria-label={`${label}最大值`}
        />
      </div>
    </div>
  );
}
