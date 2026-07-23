// Package pricefeed 负责给 Strategy 层提供"当前价格"。
//
// 设计说明:方案里提到的"GetBaselinePrice()/GetLivePrice() 统一接口",
// 在取价机制上其实是同一件事——某一时刻的实时价格,没有本质区别。
// 真正的区别在于"什么时候采集、采集完是否落库且当天不再变更",这属于
// Scheduler/Stats 层的职责(每天北京时间08:00调用一次 GetPrice 并持久化,
// 当日基准价一旦生成不再变;其余时间调用则是实时价,直接判断偏离)。
// 所以本包只提供一个 GetPrice(),不拆成两个方法,避免看起来像漏做了什么。
package pricefeed

import (
	"context"

	"github.com/shopspring/decimal"
)

// Price 是一次取价的结果。用 decimal.Decimal(而不是 float/string)
// 与 strategy 包保持一致,取到的价格可以直接传给 strategy.CheckBreach,
// 不需要在调用方再做一次字符串/浮点转换。
type Price struct {
	// DtsInAtm 是核心交易对价格:1 DTS = 多少 ATM。策略判断偏离全部基于这个字段。
	DtsInAtm decimal.Decimal
	// AtmInUsdt 是仅用于前端"金本位"展示的参考价,取不到时为零值,
	// 不影响 DtsInAtm 的有效性——USDT 展示价从来不是必需品。
	AtmInUsdt decimal.Decimal
}

// Source 是价格源的统一接口。PriceFeed 支持多源按优先级降级
// (计划中的 AVE.ai 主源 + 链上兜底),每个 Source 只需要知道怎么取自己的价,
// 优先级编排交给 Feed。
type Source interface {
	// Name 用于日志/告警标识价格来自哪个源,便于区分"正常取价"和"已降级"。
	Name() string
	GetPrice(ctx context.Context) (Price, error)
}
