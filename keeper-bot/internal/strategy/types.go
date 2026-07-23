// Package strategy 承载 DTS-ATM 市值管理工具的全部策略决策逻辑——基准价区间判断、
// 2跳缓冲、自适应买卖金额、交易时间窗口判断。这是"合约绝对不承载策略逻辑"这一架构
// 原则的核心落地:本包全部是不接触链、不接触网络的纯函数,任何输入组合的结果都是
// 确定性的,可以用 table-driven 测试穷举边界情况。
package strategy

// Side 表示一次调控决策的方向。
type Side int

const (
	// None 表示价格在区间内,判定为无操作,进入自由市场。
	None Side = iota
	// Buy 表示价格低于下限,判定为买入操作(用 ATM 买 DTS,托底价格)。
	Buy
	// Sell 表示价格高于上限,判定为卖出操作(卖 DTS 换 ATM,压制价格)。
	Sell
)

func (s Side) String() string {
	switch s {
	case Buy:
		return "buy"
	case Sell:
		return "sell"
	default:
		return "none"
	}
}
