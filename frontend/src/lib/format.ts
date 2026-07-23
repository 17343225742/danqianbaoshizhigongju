// 数值/地址/时间的展示格式化工具。后端 DTO(见 keeper-bot/internal/api/dto.go)
// 里但凡链上原始整数(wei级别金额、执行次数计数)一律用 string 承载,避免 JS
// number(float64)处理超过 2^53 的大整数时精度丢失——这里的格式化函数统一
// 接手"string -> 人类可读展示"这一步,不在组件里散落 Number() 转换。
import { formatUnits } from "viem";

/** 地址缩写展示,如 0x1234...abcd。 */
export function shortenAddress(address: string, chars = 4): string {
  if (!address || address.length < 2 + chars * 2) return address;
  return `${address.slice(0, 2 + chars)}...${address.slice(-chars)}`;
}

/** wei级别的字符串(累计买卖金额/Gas消耗)转成带精度的十进制展示,用 viem
 * formatUnits 做大整数除法,避免精度丢失。 */
export function formatTokenAmount(
  weiString: string,
  decimals: number,
  fractionDigits = 4
): string {
  try {
    const value = formatUnits(BigInt(weiString), decimals);
    return Number(value).toLocaleString("zh-CN", {
      maximumFractionDigits: fractionDigits,
      minimumFractionDigits: 0,
    });
  } catch {
    return weiString;
  }
}

/** 已经是"美元/代币比价"这类小数字符串(shopspring decimal 的 String() 输出,
 * 非wei),直接格式化展示,不做单位换算。 */
export function formatDecimalString(value: string, fractionDigits = 6): string {
  const num = Number(value);
  if (Number.isNaN(num)) return value;
  return num.toLocaleString("zh-CN", {
    maximumFractionDigits: fractionDigits,
    minimumFractionDigits: 0,
  });
}

/** [0,1]区间的小数转百分比展示,如 "0.05" -> "5.00%"。 */
export function formatPercent(value: string, fractionDigits = 2): string {
  const num = Number(value);
  if (Number.isNaN(num)) return value;
  return `${(num * 100).toFixed(fractionDigits)}%`;
}

/** unix秒转北京时间展示字符串。0/空值表示"尚未发生"(如 LastExecutionTimestamp
 * 的初始值)。 */
export function formatUnixTime(unixSeconds: number | string): string {
  const seconds =
    typeof unixSeconds === "string" ? Number(unixSeconds) : unixSeconds;
  if (!seconds) return "—";
  return new Date(seconds * 1000).toLocaleString("zh-CN", {
    timeZone: "Asia/Shanghai",
    hour12: false,
  });
}

/** 分钟数([0,1440))转 "HH:MM" 展示,供交易时间段表单/展示复用。 */
export function minuteToHHMM(minute: number): string {
  const h = Math.floor(minute / 60)
    .toString()
    .padStart(2, "0");
  const m = (minute % 60).toString().padStart(2, "0");
  return `${h}:${m}`;
}

/** "HH:MM" 转分钟数,minuteToHHMM 的逆操作,供表单输入解析。 */
export function hhmmToMinute(hhmm: string): number {
  const [h, m] = hhmm.split(":").map(Number);
  return h * 60 + m;
}
