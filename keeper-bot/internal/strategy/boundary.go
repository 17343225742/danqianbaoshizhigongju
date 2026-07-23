package strategy

import "github.com/shopspring/decimal"

// BreachResult 描述一次价格检测的结果。
type BreachResult struct {
	Side Side
	// Deviation 是"超出2跳缓冲后线"的绝对偏离量,仅在 Side != None 时有意义。
	Deviation decimal.Decimal
	// DeviationRatio 是 Deviation 相对 band 宽度的归一化比例,截断在 [0,1],
	// 供 ComputeAmount 做自适应金额线性插值使用。
	DeviationRatio decimal.Decimal
}

// CheckBreach 判断当前价格是否"有效触达"区间边界。
//
// 原始需求里的"2跳缓冲"字面指 Uniswap V3 式的离散 tick,但 ATM/DTS 实际交易池是标准
// PancakeSwap V2 恒定乘积池,没有原生 tick 概念,因此把"一跳"重新定义为 band 宽度的一个
// 可配置百分比(tickUnitPct,默认建议 0.005 = 0.5%),"N跳缓冲" = tickUnitPct * hops * band宽度。
// 只有价格偏离边界的绝对值达到这个缓冲阈值,才判定为有效触达、触发调控,否则视为插针/瞬时波动,
// 不操作——这正是原始需求"不立即触发交易、先看差值是否够格"这条规则的等价实现。
func CheckBreach(livePrice decimal.Decimal, band Band, tickUnitPct decimal.Decimal, hops int) BreachResult {
	bandWidth := band.Upper.Sub(band.Lower)
	if bandWidth.Sign() <= 0 || hops <= 0 {
		return BreachResult{Side: None}
	}
	buffer := bandWidth.Mul(tickUnitPct).Mul(decimal.NewFromInt(int64(hops)))

	if livePrice.GreaterThan(band.Upper) {
		deviation := livePrice.Sub(band.Upper)
		if deviation.GreaterThanOrEqual(buffer) {
			return BreachResult{Side: Sell, Deviation: deviation, DeviationRatio: clampRatio(deviation, bandWidth)}
		}
		return BreachResult{Side: None}
	}
	if livePrice.LessThan(band.Lower) {
		deviation := band.Lower.Sub(livePrice)
		if deviation.GreaterThanOrEqual(buffer) {
			return BreachResult{Side: Buy, Deviation: deviation, DeviationRatio: clampRatio(deviation, bandWidth)}
		}
		return BreachResult{Side: None}
	}
	return BreachResult{Side: None}
}

// clampRatio 把偏离量相对 band 宽度归一化,并截断到 [0,1] 区间——偏离量理论上可能超过
// band 宽度本身(极端行情/插针),但 ComputeAmount 的线性插值只在 [0,1] 内有意义,
// 超过部分统一按"拉满到最大金额"处理,不做无界外推。
func clampRatio(deviation, bandWidth decimal.Decimal) decimal.Decimal {
	if bandWidth.Sign() <= 0 {
		return decimal.Zero
	}
	ratio := deviation.Div(bandWidth)
	one := decimal.NewFromInt(1)
	if ratio.GreaterThan(one) {
		return one
	}
	return ratio
}
