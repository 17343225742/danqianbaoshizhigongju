package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/strategy"
)

// Scheduler 是 Keeper 的编排核心,见包注释。
type Scheduler struct {
	priceFeed     PriceFeed
	executor      Executor
	baselines     BaselineStore
	recorder      ExecutionRecorder // 允许为nil:Stats模块落地前,Scheduler也能先跑起来验证主流程
	alerter       Alerter           // 允许为nil:Alert模块落地前,只是不发告警,不影响主流程
	priceRecorder PriceRecorder     // 允许为nil:不配置就是K线图暂时没有数据,不影响调控主流程
	clock         Clock
	rnd           Rand

	atmDecimals uint8
	dtsDecimals uint8

	cfgMu sync.RWMutex
	cfg   Config

	// baselineMu 保证同一时刻只有一次基准价采集/写入在进行,避免多个并发触发的
	// Tick(理论上不会发生,见 Run() 的串行循环,但 Tick 本身是导出方法,外部
	// 未来可能有"立即执行一次"的手动触发场景)同时判定"今天基准价缺失"从而
	// 重复采集写入。
	baselineMu sync.Mutex

	// tickMu 保证同一时刻最多一个 Tick 在执行——Run() 的循环本身已经是串行的
	// (下一轮不会在上一轮 Tick 返回前开始),这里再加一层是为了防止外部代码
	// (未来的"立即执行一次"手动触发接口)与 Run() 的自动循环并发调用 Tick,
	// 导致同一次价格偏离被重复判定、下两笔重复的买卖单。
	tickMu sync.Mutex
}

// New 创建生产环境用的 Scheduler,Clock/Rand 固定为真实实现。
func New(priceFeed PriceFeed, executor Executor, baselines BaselineStore, recorder ExecutionRecorder, alerter Alerter, priceRecorder PriceRecorder, atmDecimals, dtsDecimals uint8, cfg Config) (*Scheduler, error) {
	return newScheduler(priceFeed, executor, baselines, recorder, alerter, priceRecorder, realClock{}, realRand{}, atmDecimals, dtsDecimals, cfg)
}

func newScheduler(priceFeed PriceFeed, executor Executor, baselines BaselineStore, recorder ExecutionRecorder, alerter Alerter, priceRecorder PriceRecorder, clock Clock, rnd Rand, atmDecimals, dtsDecimals uint8, cfg Config) (*Scheduler, error) {
	if priceFeed == nil {
		return nil, errors.New("scheduler: priceFeed 不能为空")
	}
	if executor == nil {
		return nil, errors.New("scheduler: executor 不能为空")
	}
	if baselines == nil {
		return nil, errors.New("scheduler: baselines 不能为空(每日基准价崩溃重启自愈依赖持久化)")
	}
	if cfg.TickIntervalMin <= 0 {
		return nil, errors.New("scheduler: TickIntervalMin 必须大于0")
	}
	if cfg.TickIntervalMax < cfg.TickIntervalMin {
		return nil, errors.New("scheduler: TickIntervalMax 不能小于 TickIntervalMin")
	}
	if cfg.UpPctMax.LessThan(cfg.UpPctMin) {
		return nil, errors.New("scheduler: UpPctMax 不能小于 UpPctMin")
	}
	if cfg.DownPctMax.LessThan(cfg.DownPctMin) {
		return nil, errors.New("scheduler: DownPctMax 不能小于 DownPctMin")
	}
	if cfg.PriceMode != PriceModeDtsAtm && cfg.PriceMode != PriceModeAtmUsdt {
		return nil, fmt.Errorf("scheduler: PriceMode 必须是 %q 或 %q,实际: %q", PriceModeDtsAtm, PriceModeAtmUsdt, cfg.PriceMode)
	}
	return &Scheduler{
		priceFeed:     priceFeed,
		executor:      executor,
		baselines:     baselines,
		recorder:      recorder,
		alerter:       alerter,
		priceRecorder: priceRecorder,
		clock:         clock,
		rnd:           rnd,
		atmDecimals:   atmDecimals,
		dtsDecimals:   dtsDecimals,
		cfg:           cfg,
	}, nil
}

// GetConfig 返回当前生效的配置快照(值拷贝,调用方修改不影响 Scheduler 内部状态)。
func (s *Scheduler) GetConfig() Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// UpdateConfig 热更新配置,供 API 模块在老大通过前端表单修改参数后调用。
// 下一次 Tick(以及 Run() 循环的下一轮等待间隔)开始生效,不需要重启进程。
func (s *Scheduler) UpdateConfig(cfg Config) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	s.cfg = cfg
}

// Run 阻塞运行调度循环,直到 ctx 被取消。启动时先立即跑一次 Tick(而不是等一个完整
// 间隔)——这是"崩溃重启自愈"在调度层面的体现:进程刚重启时应该马上检查一次今天的
// 基准价是不是缺失,不需要干等到下一个调控间隔才发现问题。每轮循环结束后都在
// [TickIntervalMin, TickIntervalMax] 区间内重新随机选一个等待间隔,不是固定值。
func (s *Scheduler) Run(ctx context.Context) {
	if err := s.Tick(ctx); err != nil {
		log.Printf("scheduler: 启动后首次tick失败: %v", err)
	}

	for {
		cfg := s.GetConfig()
		interval := pickIntervalInRange(s.rnd, cfg.TickIntervalMin, cfg.TickIntervalMax)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err := s.Tick(ctx); err != nil {
				log.Printf("scheduler: tick失败: %v", err)
			}
		}
	}
}

// Tick 是一次完整的调控检查周期:①确保今天的基准锚点存在(缺失则采集补上,含
// 当天随机选定的实际生效涨跌幅)②取实时价、记录价格快照(供K线聚合,与是否在
// 交易时段无关)③检查是否在允许交易的时间段内④按 PriceMode 选定的计价单位算
// 区间、判断是否有效触达边界⑤触达则换算实际下单量并执行(换算永远用同一套
// atmInUsdt/dtsInAtm 公式,与 PriceMode 无关)。任何一步失败都会调用 Alerter
// (如果配置了)并返回 error,不会 panic。
func (s *Scheduler) Tick(ctx context.Context) error {
	s.tickMu.Lock()
	defer s.tickMu.Unlock()

	cfg := s.GetConfig()

	anchor, err := s.ensureBaseline(ctx, cfg)
	if err != nil {
		wrapped := fmt.Errorf("获取/采集基准价失败: %w", err)
		s.alert(ctx, wrapped.Error())
		return wrapped
	}

	price, source, err := s.priceFeed.GetPrice(ctx)
	if err != nil {
		wrapped := fmt.Errorf("取实时价格失败: %w", err)
		s.alert(ctx, wrapped.Error())
		return wrapped
	}

	// 价格快照记录跟"是否在交易时间段内"无关——即使当前时段不允许下单,K线图
	// 依然应该展示连续的价格走势,不能因为不在交易时段就在图上开一个天窗,
	// 所以这一步故意放在交易时间段判断之前。
	s.recordSnapshot(ctx, price.DtsInAtm, price.AtmInUsdt, source)

	if !strategy.IsWithinTradingWindow(s.clock.Now(), cfg.TradingWindows) {
		return nil // 不在交易时间段内,静默跳过,不是异常,不告警
	}

	// 触发判断用哪个价格,由 PriceMode 决定;下面下单量换算永远走同一套
	// atmInUsdt/dtsInAtm 公式,不受 PriceMode 影响——这是两件独立的事,分开
	// 判断,不要混在一起写。
	baselinePrice, livePrice := anchor.DtsInAtm, price.DtsInAtm
	if cfg.PriceMode == PriceModeAtmUsdt {
		if price.AtmInUsdt.Sign() <= 0 {
			wrapped := fmt.Errorf("金本位模式下ATM/USDT价格不可用(取价源:%s),无法判断是否需要调控,本次已跳过", source)
			s.alert(ctx, wrapped.Error())
			return wrapped
		}
		baselinePrice, livePrice = anchor.AtmInUsdt, price.AtmInUsdt
	}

	band := strategy.ComputeBand(baselinePrice, anchor.UpPct, anchor.DownPct)
	breach := strategy.CheckBreach(livePrice, band, cfg.TickUnitPct, cfg.Hops)
	if breach.Side == strategy.None {
		return nil
	}

	usdtAmount := strategy.ComputeAmount(breach.DeviationRatio, cfg.Sizing)

	// 自适应/固定金额都是以 USDT 计价("金本位"),要换算成实际要下单的 ATM/DTS
	// 数量,必须要有 ATM/USDT 参考价。这一步和上面 PriceMode 的触发判断是独立
	// 的两件事(哪怕 dts_atm 模式触发了信号,下单量换算依然需要这个价格)——
	// 拿不到就真的没法安全换算出实际下单量,与其瞎下单,不如跳过并告警。
	if price.AtmInUsdt.Sign() <= 0 {
		wrapped := fmt.Errorf("判定需要%s操作但ATM/USDT金本位价格不可用(取价源:%s),无法把%s U的目标金额换算成实际下单量,本次调控已跳过", breach.Side, source, usdtAmount)
		s.alert(ctx, wrapped.Error())
		return wrapped
	}

	switch breach.Side {
	case strategy.Buy:
		return s.executeBuy(ctx, usdtAmount, price.AtmInUsdt, price.DtsInAtm, cfg.MaxSlippageBps)
	case strategy.Sell:
		return s.executeSell(ctx, usdtAmount, price.AtmInUsdt, price.DtsInAtm, cfg.MaxSlippageBps)
	default:
		return nil
	}
}

// ensureBaseline 确保当前"北京08:00~次日08:00"周期对应的基准锚点存在,不存在就
// 立即用实时价补采(含当天随机选定的实际生效涨跌幅)并落库。这一个函数同时覆盖
// 三种场景,处理方式完全一样、天然幂等:
//  1. 正常的每日基准价快照(新周期开始后的第一次 Tick 发现缺失,采集补上)
//  2. 进程崩溃重启后的自愈(不管重启发生在周期内的哪个时间点,缺失即补采)
//  3. Keeper 首次上线当天(同样是"缺失"这一种情况)
func (s *Scheduler) ensureBaseline(ctx context.Context, cfg Config) (DailyAnchor, error) {
	dayKey := strategy.BaselineDayKey(s.clock.Now())

	s.baselineMu.Lock()
	defer s.baselineMu.Unlock()

	anchor, ok, err := s.baselines.GetBaseline(ctx, dayKey)
	if err != nil {
		return DailyAnchor{}, fmt.Errorf("读取基准价失败: %w", err)
	}
	if ok {
		return anchor, nil
	}

	live, source, err := s.priceFeed.GetPrice(ctx)
	if err != nil {
		return DailyAnchor{}, fmt.Errorf("采集基准价失败(取价源:%s): %w", source, err)
	}

	newAnchor := DailyAnchor{
		DtsInAtm:  live.DtsInAtm,
		AtmInUsdt: live.AtmInUsdt,
		UpPct:     pickInRange(s.rnd, cfg.UpPctMin, cfg.UpPctMax),
		DownPct:   pickInRange(s.rnd, cfg.DownPctMin, cfg.DownPctMax),
	}
	if err := s.baselines.SaveBaseline(ctx, dayKey, newAnchor); err != nil {
		return DailyAnchor{}, fmt.Errorf("保存基准价失败: %w", err)
	}
	return newAnchor, nil
}

// GetTodayBaseline 返回当前基准周期对应的锚点,纯读、无副作用,供API层展示
// "当天AVE划线价格"。缺失时ok=false——正常运行中几乎不会出现这个状态(Run()
// 启动时会立即跑一次Tick确保基准价存在),只有进程刚起、Run()那次首启动Tick
// 还没跑完的极短窗口内才可能发生,调用方要诚实展示"还没有"而不是显示0充当
// 真实值。
func (s *Scheduler) GetTodayBaseline(ctx context.Context) (DailyAnchor, bool, error) {
	dayKey := strategy.BaselineDayKey(s.clock.Now())
	return s.baselines.GetBaseline(ctx, dayKey)
}

// executeBuy 把 USDT 计价的目标金额换算成实际的 ATM 下单量(wei)+ 滑点保护下限,
// 交给 Executor 执行,执行结果尽力落库(落库失败只告警,不影响已经上链的交易)。
func (s *Scheduler) executeBuy(ctx context.Context, usdtAmount, atmInUsdt, dtsInAtm decimal.Decimal, maxSlippageBps int) error {
	atmAmount := usdtAmount.Div(atmInUsdt)   // USDT 目标金额换算成 ATM 数量
	expectedDtsOut := atmAmount.Div(dtsInAtm) // 1 DTS = dtsInAtm ATM,反推预期能买到多少 DTS
	minDtsOut := applySlippage(expectedDtsOut, maxSlippageBps)

	atmAmountWei := strategy.ToTokenWei(atmAmount, s.atmDecimals)
	minDtsOutWei := strategy.ToTokenWei(minDtsOut, s.dtsDecimals)

	result, err := s.executor.ExecuteBuy(ctx, atmAmountWei, minDtsOutWei)
	if err != nil {
		wrapped := fmt.Errorf("执行买入失败: %w", err)
		s.alert(ctx, wrapped.Error())
		return wrapped
	}

	if s.recorder != nil {
		if err := s.recorder.RecordBuy(ctx, result); err != nil {
			s.alert(ctx, fmt.Sprintf("买入执行成功但落库失败(txHash=%s): %v", result.TxHash.Hex(), err))
		}
	}
	return nil
}

// executeSell 与 executeBuy 对称。
func (s *Scheduler) executeSell(ctx context.Context, usdtAmount, atmInUsdt, dtsInAtm decimal.Decimal, maxSlippageBps int) error {
	dtsAmount := usdtAmount.Div(atmInUsdt).Div(dtsInAtm) // USDT -> ATM -> DTS(1 DTS = dtsInAtm ATM)
	expectedAtmOut := dtsAmount.Mul(dtsInAtm)
	minAtmOut := applySlippage(expectedAtmOut, maxSlippageBps)

	dtsAmountWei := strategy.ToTokenWei(dtsAmount, s.dtsDecimals)
	minAtmOutWei := strategy.ToTokenWei(minAtmOut, s.atmDecimals)

	result, err := s.executor.ExecuteSell(ctx, dtsAmountWei, minAtmOutWei)
	if err != nil {
		wrapped := fmt.Errorf("执行卖出失败: %w", err)
		s.alert(ctx, wrapped.Error())
		return wrapped
	}

	if s.recorder != nil {
		if err := s.recorder.RecordSell(ctx, result); err != nil {
			s.alert(ctx, fmt.Sprintf("卖出执行成功但落库失败(txHash=%s): %v", result.TxHash.Hex(), err))
		}
	}
	return nil
}

// applySlippage 用预期成交量算出滑点保护下限。maxSlippageBps<=0 表示彻底关闭滑点
// 保护,返回0(等价于 minOut=0,合约层面完全放行),与"完全由keeper决定、可传0"的
// 既定设计保持一致。
func applySlippage(expected decimal.Decimal, maxSlippageBps int) decimal.Decimal {
	if maxSlippageBps <= 0 {
		return decimal.Zero
	}
	factor := decimal.NewFromInt(10_000 - int64(maxSlippageBps)).Div(decimal.NewFromInt(10_000))
	return expected.Mul(factor)
}

func (s *Scheduler) alert(ctx context.Context, message string) {
	if s.alerter != nil {
		s.alerter.Alert(ctx, message)
	}
}

// recordSnapshot 尽力记录一次价格快照(供K线聚合),priceRecorder 未配置时直接
// no-op。落库失败只告警,不影响 Tick 的返回值——一个价格采集点没记上,不该让
// 整个调控周期被判定为失败。
func (s *Scheduler) recordSnapshot(ctx context.Context, dtsInAtm, atmInUsdt decimal.Decimal, source string) {
	if s.priceRecorder == nil {
		return
	}
	if err := s.priceRecorder.RecordSnapshot(ctx, dtsInAtm, atmInUsdt, source, s.clock.Now()); err != nil {
		s.alert(ctx, fmt.Sprintf("记录价格快照失败: %v", err))
	}
}
