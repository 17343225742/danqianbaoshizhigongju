package strategy

import "github.com/shopspring/decimal"

// Band 表示当日调控生效的价格区间:基准价、上限、下限。
type Band struct {
	Baseline decimal.Decimal
	Upper    decimal.Decimal
	Lower    decimal.Decimal
}

// ComputeBand 用当日基准价和涨跌幅百分比算出当日价格上下限区间。
// upPct/downPct 用小数表示(如 0.05 代表 5%),精度支持到 0.0001(即0.01%),
// 由调用方保证传入值的精度,本函数不做四舍五入。
func ComputeBand(baseline, upPct, downPct decimal.Decimal) Band {
	one := decimal.NewFromInt(1)
	return Band{
		Baseline: baseline,
		Upper:    baseline.Mul(one.Add(upPct)),
		Lower:    baseline.Mul(one.Sub(downPct)),
	}
}
