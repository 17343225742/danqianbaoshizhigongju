package scheduler

import (
	"time"

	"github.com/shopspring/decimal"
)

// pctScale 是随机采样涨跌幅的整数域精度:1/pctScale = 0.01%,与前端/API的精度
// 约定一致(configDTO 里 upPct 等字段本来就"精度支持到0.01%")。
const pctScale = 10_000

// pickInRange 在 [min,max] 区间内(含端点)用注入的随机源均匀选取一个 decimal
// 值。换算到整数域(基点)采样再转回decimal,不用 float64 做区间插值——项目里
// "金额不用float,避免精度污染统计口径"的既有约定同样适用于涨跌幅这类精度
// 敏感字段。min==max 时直接返回定值,不浪费一次随机数调用,也是"浮动区间"
// 退化成"固定值"这个用法的自然实现。
func pickInRange(rnd Rand, min, max decimal.Decimal) decimal.Decimal {
	if min.Equal(max) {
		return min
	}
	minBps := min.Mul(decimal.NewFromInt(pctScale)).IntPart()
	maxBps := max.Mul(decimal.NewFromInt(pctScale)).IntPart()
	picked := minBps + rnd.Int63n(maxBps-minBps+1)
	return decimal.New(picked, -4)
}

// pickIntervalInRange 在 [min,max] 区间内(含端点,精度到秒)选取一个调控间隔,
// 用于"每次tick完成后随机等待一段时间再检查"这个动态间隔机制。
func pickIntervalInRange(rnd Rand, min, max time.Duration) time.Duration {
	if min == max {
		return min
	}
	minSec := int64(min / time.Second)
	maxSec := int64(max / time.Second)
	picked := minSec + rnd.Int63n(maxSec-minSec+1)
	return time.Duration(picked) * time.Second
}
