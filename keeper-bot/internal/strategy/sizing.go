package strategy

import "github.com/shopspring/decimal"

// SizingMode 决定买卖金额是按偏离度自适应插值,还是使用固定金额。
type SizingMode int

const (
	// Adaptive 按偏离度在 MinAmount~MaxAmount 之间线性插值,偏离越大金额越接近上限。
	Adaptive SizingMode = iota
	// Fixed 每次调控固定使用 MaxAmount 这个金额(约定:Fixed 模式下 MinAmount 不生效)。
	Fixed
)

// SizingConfig 是买卖金额计算的配置,单位为 U(USDT 计价)。
type SizingConfig struct {
	Mode      SizingMode
	MinAmount decimal.Decimal
	MaxAmount decimal.Decimal
}

// ComputeAmount 根据 CheckBreach 算出的偏离度(0~1),计算本次调控应该使用的交易金额(U计价)。
func ComputeAmount(deviationRatio decimal.Decimal, cfg SizingConfig) decimal.Decimal {
	if cfg.Mode == Fixed {
		return cfg.MaxAmount
	}
	spread := cfg.MaxAmount.Sub(cfg.MinAmount)
	return cfg.MinAmount.Add(spread.Mul(deviationRatio))
}
