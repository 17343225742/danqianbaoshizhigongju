// Package scheduler 是 Keeper 的编排层:按浮动周期检查价格、判断是否需要调控、
// 换算出实际下单量并交给 Chain/Executor 执行,同时负责"每日北京时间08:00基准价快照"
// 与崩溃重启后的自愈补采。本包自己不做任何策略判断的数学计算(那些全部在
// internal/strategy 的纯函数里),只做"什么时候调用谁、结果怎么处理"的流程编排。
package scheduler

import (
	"context"
	"math/big"
	"math/rand"
	"time"

	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/pricefeed"
	"dts-atm-keeper/internal/strategy"
)

// PriceFeed 是 Scheduler 依赖的取价能力,与 *pricefeed.Feed 的方法签名完全一致
// (结构化类型,不需要显式实现)。单独声明这个接口是为了单测时不需要真实网络/RPC。
type PriceFeed interface {
	GetPrice(ctx context.Context) (pricefeed.Price, string, error)
}

// Executor 是 Scheduler 依赖的链上执行能力,是 *chain.Executor 的方法子集
// (Scheduler 不需要 IsKeeper/Pause/GetStats,那些是启动自检/告警模块的职责)。
type Executor interface {
	ExecuteBuy(ctx context.Context, atmAmountIn, minDtsOut *big.Int) (*chain.BuyResult, error)
	ExecuteSell(ctx context.Context, dtsAmountIn, minAtmOut *big.Int) (*chain.SellResult, error)
}

// PriceMode 决定"用哪个计价单位判断是否需要调控"。DTS/ATM 比值和 ATM/USDT
// (金本位)在 ATM 本身相对 USDT 波动时会得出不同的调控结论——DTS/ATM 比值
// 没变不代表 DTS 用美元计价的市值没变,两者不是等价的选择,由老大按业务
// 需要二选一(见实现方案"十一、一、1.2")。
type PriceMode string

const (
	PriceModeDtsAtm  PriceMode = "dts_atm"
	PriceModeAtmUsdt PriceMode = "atm_usdt"
)

// DailyAnchor 是当天(北京08:00~次日08:00周期)确定的锚点。两个计价单位的
// 基准价在同一次 GetPrice 调用里原子采集(见 ensureBaseline),连同当天随机
// 选定、全天不再变化的实际生效涨跌幅一起存——这三样东西是"当日生成后不再
// 变更"这同一条设计原则的三个具体体现,一起存、一起读,不拆开管理。切换
// PriceMode 不需要重新采集,两个锚点从一开始就原子地在同一份 DailyAnchor 里。
type DailyAnchor struct {
	DtsInAtm, AtmInUsdt decimal.Decimal
	UpPct, DownPct      decimal.Decimal
}

// BaselineStore 是每日基准锚点的持久化能力,具体实现(SQLite)由 Stats 模块提供。
// Scheduler 只关心"这个 BaselineDayKey 有没有存过、存的是什么",不关心存储介质。
type BaselineStore interface {
	// GetBaseline 查询指定 BaselineDayKey 的基准锚点,不存在时 ok=false。
	GetBaseline(ctx context.Context, dayKey int64) (anchor DailyAnchor, ok bool, err error)
	// SaveBaseline 保存指定 BaselineDayKey 的基准锚点。同一个 dayKey 理论上只会
	// 被保存一次(Scheduler 内部用互斥锁保证),具体实现是否允许覆盖写入自行决定。
	SaveBaseline(ctx context.Context, dayKey int64, anchor DailyAnchor) error
}

// ExecutionRecorder 是每次调控执行记录的持久化能力,由 Stats 模块实现。落库失败
// 不应该让 Tick 报错——交易已经真实上链,不能因为记录失败就让调用方以为这次调控
// 没有发生,Scheduler 只会把落库失败当告警处理,不阻断主流程也不重试。
type ExecutionRecorder interface {
	RecordBuy(ctx context.Context, result *chain.BuyResult) error
	RecordSell(ctx context.Context, result *chain.SellResult) error
}

// Alerter 是异常告警能力,由 Alert 模块实现(Telegram 通知)。告警本身发送失败
// 不应该影响 Scheduler 主流程,这个职责由 Alerter 的具体实现自己承担。
type Alerter interface {
	Alert(ctx context.Context, message string)
}

// PriceRecorder 持久化每次取到的实时价格快照,由 Stats 模块实现,是"多周期K线聚合"
// 的唯一数据来源。允许为nil(Stats模块的实现还没接入时,Scheduler也能先跑,只是
// K线图暂时没有数据,不影响调控主流程)。落库失败只会告警,不阻断 Tick——见
// Scheduler.recordSnapshot。
type PriceRecorder interface {
	RecordSnapshot(ctx context.Context, dtsInAtm, atmInUsdt decimal.Decimal, source string, at time.Time) error
}

// Clock 抽象出"现在几点"以便测试注入固定时间,不需要真的等到北京时间08:00
// 或某个调控间隔才能验证 Scheduler 的调度/自愈逻辑。
type Clock interface {
	Now() time.Time
}

// realClock 是生产环境用的 Clock 实现,直接返回 time.Now()。
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Rand 抽象出随机数生成能力,以便测试注入固定序列的假实现——涨跌幅浮动区间
// (UpPctMin/Max 等)和调控间隔浮动区间的采样都依赖它,和 Clock 解决"现在几点"
// 不能真等到北京08:00才能测试是同一个道理。
type Rand interface {
	// Int63n 返回 [0,n) 的随机整数,n必须大于0。
	Int63n(n int64) int64
}

// realRand 是生产环境用的 Rand 实现,直接调用 math/rand 顶层函数。
type realRand struct{}

func (realRand) Int63n(n int64) int64 { return rand.Int63n(n) }

// Config 是 Scheduler 运行所需的全部策略/调度参数,支持运行时热更新
// (API 模块允许老大通过表单修改这些参数,不需要重启 Keeper 进程生效,
// 见 Scheduler.UpdateConfig)。
type Config struct {
	// TickIntervalMin/Max 是调控节点检查间隔的浮动区间,例如 5~30 分钟之间
	// 随机检查一次是否需要调控。每次 Tick 完成后重新在区间内随机选一个具体
	// 间隔再等待(不是每天选一次)。Min==Max 等价于固定间隔。
	TickIntervalMin, TickIntervalMax time.Duration

	// PriceMode 决定基准价/触发判断用哪个计价单位,见 PriceMode 类型注释。
	PriceMode PriceMode

	// UpPctMin/Max、DownPctMin/Max 是当日涨跌幅的浮动区间(小数表示,如 0.05
	// 代表5%,精度支持到 0.0001即0.01%)。每天基准锚点确定的同一时刻(见
	// Scheduler.ensureBaseline)随机选定当天实际生效值,当天不再变化——即使
	// 期间老大改了这个区间配置,已经选定的当天数值不受影响,下一个周期才会
	// 用新区间重新随机。Min==Max 等价于固定涨跌幅(不需要浮动时的退化用法)。
	UpPctMin, UpPctMax     decimal.Decimal
	DownPctMin, DownPctMax decimal.Decimal

	// TickUnitPct/Hops 是"插针缓冲"跳数配置——这和"金本位2跳换算"(见
	// PriceMode)是两个完全不同的概念,只是都用了"跳"这个字:这里特指"一跳"
	// = band 宽度的一个可配置百分比,"N跳缓冲" = 价格要偏离边界够远才算真正
	// 有效触达,否则视为插针/瞬时波动过滤掉,不触发调控。
	TickUnitPct decimal.Decimal
	Hops        int

	// Sizing 是自适应/固定买卖金额配置,单位为 USDT 计价,直接传给 strategy.ComputeAmount。
	Sizing strategy.SizingConfig

	// MaxSlippageBps 是滑点保护基点(1万分之一),用于从预期成交量算出 minOut。
	// 传0表示彻底关闭滑点保护(minOut=0),与合约"完全由 keeper 决定、可传0"的
	// 设计保持一致——这不是合约层面的强制要求,只是 Keeper 一侧的默认稳妥选择。
	MaxSlippageBps int

	// TradingWindows 是允许触发调控的时间段(北京时间),空表示全天不限制。
	TradingWindows []strategy.TimeSegment
}
