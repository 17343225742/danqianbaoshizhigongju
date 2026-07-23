package scheduler

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/pricefeed"
	"dts-atm-keeper/internal/strategy"
)

func d(s string) decimal.Decimal {
	v, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return v
}

// ---- 测试用假实现 ----

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{now: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

type fakePriceFeed struct {
	mu     sync.Mutex
	price  pricefeed.Price
	source string
	err    error
	calls  int
}

func (f *fakePriceFeed) GetPrice(_ context.Context) (pricefeed.Price, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return pricefeed.Price{}, "", f.err
	}
	return f.price, f.source, nil
}

func (f *fakePriceFeed) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeBaselineStore struct {
	mu        sync.Mutex
	data      map[int64]DailyAnchor
	getErr    error
	saveErr   error
	getCalls  int
	saveCalls int
}

func newFakeBaselineStore() *fakeBaselineStore {
	return &fakeBaselineStore{data: map[int64]DailyAnchor{}}
}

func (b *fakeBaselineStore) GetBaseline(_ context.Context, dayKey int64) (DailyAnchor, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.getCalls++
	if b.getErr != nil {
		return DailyAnchor{}, false, b.getErr
	}
	a, ok := b.data[dayKey]
	return a, ok, nil
}

func (b *fakeBaselineStore) SaveBaseline(_ context.Context, dayKey int64, anchor DailyAnchor) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saveCalls++
	if b.saveErr != nil {
		return b.saveErr
	}
	b.data[dayKey] = anchor
	return nil
}

// fakeRand 是可注入的确定性随机源:seq 是预置的返回序列(按调用顺序取用),
// 取完后循环复用最后一个值。这样测试能精确断言"随机选出来的涨跌幅/间隔到底
// 是多少",而不是被 math/rand 的不确定性搞得无法验证选取逻辑。
type fakeRand struct {
	mu   sync.Mutex
	seq  []int64
	next int
}

func newFakeRand(seq ...int64) *fakeRand {
	if len(seq) == 0 {
		seq = []int64{0} // 默认恒返回0:pickInRange 会选到区间下界,行为完全确定
	}
	return &fakeRand{seq: seq}
}

// Int63n 忽略上界 n 直接返回预置序列里的值——测试只关心"给定随机数时选取逻辑
// 对不对",不关心 math/rand 自身的均匀性;返回值超过 n 的场景由调用方保证不发生
// (预置序列都是按具体区间宽度设计的合法值)。
func (r *fakeRand) Int63n(n int64) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.seq[r.next]
	if r.next < len(r.seq)-1 {
		r.next++
	}
	if v >= n {
		return n - 1 // 兜底夹紧,避免预置序列不小心越界导致 panic
	}
	return v
}

type fakeExecutor struct {
	mu sync.Mutex

	buyResult *chain.BuyResult
	buyErr    error
	buyCalls  int
	lastAtmIn, lastMinDtsOut *big.Int

	sellResult *chain.SellResult
	sellErr    error
	sellCalls  int
	lastDtsIn, lastMinAtmOut *big.Int

	// 用于互斥锁测试:故意在 ExecuteBuy 里制造窗口期,观察并发调用是否真的串行。
	delay               bool
	concurrentCount     int
	maxConcurrent       int
}

func (e *fakeExecutor) ExecuteBuy(_ context.Context, atmAmountIn, minDtsOut *big.Int) (*chain.BuyResult, error) {
	e.mu.Lock()
	e.buyCalls++
	e.lastAtmIn, e.lastMinDtsOut = atmAmountIn, minDtsOut
	e.concurrentCount++
	if e.concurrentCount > e.maxConcurrent {
		e.maxConcurrent = e.concurrentCount
	}
	delay := e.delay
	e.mu.Unlock()

	if delay {
		time.Sleep(30 * time.Millisecond)
	}

	e.mu.Lock()
	e.concurrentCount--
	err := e.buyErr
	result := e.buyResult
	e.mu.Unlock()

	if err != nil {
		return nil, err
	}
	return result, nil
}

func (e *fakeExecutor) ExecuteSell(_ context.Context, dtsAmountIn, minAtmOut *big.Int) (*chain.SellResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sellCalls++
	e.lastDtsIn, e.lastMinAtmOut = dtsAmountIn, minAtmOut
	if e.sellErr != nil {
		return nil, e.sellErr
	}
	return e.sellResult, nil
}

type fakeRecorder struct {
	mu            sync.Mutex
	buyCalls      int
	sellCalls     int
	recordBuyErr  error
	recordSellErr error
}

func (r *fakeRecorder) RecordBuy(_ context.Context, _ *chain.BuyResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buyCalls++
	return r.recordBuyErr
}

func (r *fakeRecorder) RecordSell(_ context.Context, _ *chain.SellResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sellCalls++
	return r.recordSellErr
}

type fakeAlerter struct {
	mu       sync.Mutex
	messages []string
}

func (a *fakeAlerter) Alert(_ context.Context, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = append(a.messages, message)
}

func (a *fakeAlerter) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.messages)
}

type recordedSnapshot struct {
	dtsInAtm, atmInUsdt decimal.Decimal
	source              string
	at                  time.Time
}

type fakePriceRecorder struct {
	mu        sync.Mutex
	snapshots []recordedSnapshot
	err       error
}

func (p *fakePriceRecorder) RecordSnapshot(_ context.Context, dtsInAtm, atmInUsdt decimal.Decimal, source string, at time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.snapshots = append(p.snapshots, recordedSnapshot{dtsInAtm: dtsInAtm, atmInUsdt: atmInUsdt, source: source, at: at})
	return nil
}

func (p *fakePriceRecorder) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.snapshots)
}

// ---- 通用测试装置 ----

// testDeps 打包一整套假依赖,baseline已经预先写好、band/buffer都用干净数值,
// 方便各测试只需要调整 livePrice 就能覆盖 none/buy/sell 三种分支。
type testDeps struct {
	priceFeed     *fakePriceFeed
	baselines     *fakeBaselineStore
	executor      *fakeExecutor
	recorder      *fakeRecorder
	alerter       *fakeAlerter
	priceRecorder *fakePriceRecorder
	clock         *fakeClock
}

func newTestScheduler(t *testing.T, cfg Config, atmInUsdt, dtsInAtm decimal.Decimal) (*Scheduler, *testDeps) {
	t.Helper()
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC) // 北京时间18:00,落在常规交易时段内
	clock := newFakeClock(now)

	baselines := newFakeBaselineStore()
	// 预先写好当天锚点(DtsInAtm=100, AtmInUsdt=2, 涨跌幅各5%),大多数测试不需要
	// 再验证补采逻辑,直接用这个确定的锚点算区间(Upper=105, Lower=95)。
	baselines.data[strategy.BaselineDayKey(now)] = DailyAnchor{
		DtsInAtm:  d("100"),
		AtmInUsdt: d("2"),
		UpPct:     d("0.05"),
		DownPct:   d("0.05"),
	}

	priceFeed := &fakePriceFeed{
		price:  pricefeed.Price{DtsInAtm: dtsInAtm, AtmInUsdt: atmInUsdt},
		source: "onchain",
	}
	executor := &fakeExecutor{
		buyResult:  &chain.BuyResult{TxHash: common.HexToHash("0x01")},
		sellResult: &chain.SellResult{TxHash: common.HexToHash("0x02")},
	}
	recorder := &fakeRecorder{}
	alerter := &fakeAlerter{}
	priceRecorder := &fakePriceRecorder{}

	sched, err := newScheduler(priceFeed, executor, baselines, recorder, alerter, priceRecorder, clock, newFakeRand(), 18, 18, cfg)
	if err != nil {
		t.Fatalf("newScheduler失败: %v", err)
	}
	return sched, &testDeps{priceFeed: priceFeed, baselines: baselines, executor: executor, recorder: recorder, alerter: alerter, priceRecorder: priceRecorder, clock: clock}
}

// baseCfg 是本测试文件通用的干净配置:涨跌幅区间退化成固定5%(Min=Max),间隔
// 退化成固定1分钟,PriceMode=dts_atm(大多数已有测试是按DTS/ATM比值触发设计的)。
// 这样配合 newTestScheduler 预置的锚点:Upper=105, Lower=95, buffer=0.1,
// Sizing在Adaptive模式下 100~1000 U,滑点保护3%(300bps)。
func baseCfg() Config {
	return Config{
		TickIntervalMin: time.Minute,
		TickIntervalMax: time.Minute,
		PriceMode:       PriceModeDtsAtm,
		UpPctMin:        d("0.05"),
		UpPctMax:        d("0.05"),
		DownPctMin:      d("0.05"),
		DownPctMax:      d("0.05"),
		TickUnitPct:     d("0.005"),
		Hops:            2,
		Sizing:          strategy.SizingConfig{Mode: strategy.Adaptive, MinAmount: d("100"), MaxAmount: d("1000")},
		MaxSlippageBps:  300,
	}
}

// ---- New() 参数校验 ----

func TestNew_RejectsNilPriceFeed(t *testing.T) {
	_, err := New(nil, &fakeExecutor{}, newFakeBaselineStore(), nil, nil, nil, 18, 18, baseCfg())
	if err == nil {
		t.Fatal("priceFeed为nil时应该报错")
	}
}

func TestNew_RejectsNilExecutor(t *testing.T) {
	_, err := New(&fakePriceFeed{}, nil, newFakeBaselineStore(), nil, nil, nil, 18, 18, baseCfg())
	if err == nil {
		t.Fatal("executor为nil时应该报错")
	}
}

func TestNew_RejectsNilBaselineStore(t *testing.T) {
	_, err := New(&fakePriceFeed{}, &fakeExecutor{}, nil, nil, nil, nil, 18, 18, baseCfg())
	if err == nil {
		t.Fatal("baselines为nil时应该报错(基准价崩溃自愈依赖持久化)")
	}
}

func TestNew_RejectsNonPositiveTickInterval(t *testing.T) {
	cfg := baseCfg()
	cfg.TickIntervalMin = 0
	cfg.TickIntervalMax = 0
	_, err := New(&fakePriceFeed{}, &fakeExecutor{}, newFakeBaselineStore(), nil, nil, nil, 18, 18, cfg)
	if err == nil {
		t.Fatal("TickIntervalMin<=0时应该报错")
	}
}

func TestNew_RejectsMaxLessThanMin(t *testing.T) {
	cfg := baseCfg()
	cfg.TickIntervalMin = 2 * time.Minute
	cfg.TickIntervalMax = time.Minute
	_, err := New(&fakePriceFeed{}, &fakeExecutor{}, newFakeBaselineStore(), nil, nil, nil, 18, 18, cfg)
	if err == nil {
		t.Fatal("TickIntervalMax<Min时应该报错")
	}
}

func TestNew_RejectsInvalidPriceMode(t *testing.T) {
	cfg := baseCfg()
	cfg.PriceMode = "bogus"
	_, err := New(&fakePriceFeed{}, &fakeExecutor{}, newFakeBaselineStore(), nil, nil, nil, 18, 18, cfg)
	if err == nil {
		t.Fatal("非法PriceMode时应该报错")
	}
}

func TestNew_ValidParamsSucceeds(t *testing.T) {
	sched, err := New(&fakePriceFeed{}, &fakeExecutor{}, newFakeBaselineStore(), nil, nil, nil, 18, 18, baseCfg())
	if err != nil {
		t.Fatalf("合法参数不应该报错: %v", err)
	}
	if sched == nil {
		t.Fatal("返回的Scheduler不应该为nil")
	}
}

// ---- Tick():无操作/触达买入/触达卖出 ----

func TestScheduler_Tick_NoBreach_NoOp(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("100")) // 实时价=基准价,在区间内
	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if deps.executor.buyCalls != 0 || deps.executor.sellCalls != 0 {
		t.Errorf("价格在区间内不应该触发任何买卖,实际buy=%d sell=%d", deps.executor.buyCalls, deps.executor.sellCalls)
	}
	if deps.alerter.count() != 0 {
		t.Errorf("正常无操作不应该告警,实际告警%d条", deps.alerter.count())
	}
	if deps.priceRecorder.count() != 1 {
		t.Errorf("无论有没有触达边界,每次Tick都应该记录1次价格快照,实际%d次", deps.priceRecorder.count())
	}
}

// ---- 价格快照记录(供K线聚合) ----

func TestScheduler_Tick_NoPriceRecorderConfigured_NoOp(t *testing.T) {
	// priceRecorder允许为nil(Stats模块的实现还没接入时),不应该panic或报错。
	cfg := baseCfg()
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(now)
	baselines := newFakeBaselineStore()
	baselines.data[strategy.BaselineDayKey(now)] = DailyAnchor{DtsInAtm: d("100"), AtmInUsdt: d("2"), UpPct: d("0.05"), DownPct: d("0.05")}
	priceFeed := &fakePriceFeed{price: pricefeed.Price{DtsInAtm: d("100"), AtmInUsdt: d("2")}, source: "onchain"}
	executor := &fakeExecutor{}

	sched, err := newScheduler(priceFeed, executor, baselines, nil, nil, nil, clock, newFakeRand(), 18, 18, cfg)
	if err != nil {
		t.Fatalf("newScheduler失败: %v", err)
	}
	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("priceRecorder为nil时Tick不应该报错: %v", err)
	}
}

func TestScheduler_Tick_SnapshotRecordFailure_AlertsButDoesNotFailTick(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("100")) // 无breach,纯粹验证快照记录失败的容错
	deps.priceRecorder.err = errors.New("sqlite: disk full")

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("价格快照记录失败不应该让Tick报错,实际报错: %v", err)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("快照记录失败应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_SnapshotUsesCurrentPriceAndSource(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("100"))
	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if len(deps.priceRecorder.snapshots) != 1 {
		t.Fatalf("应该记录1条快照,实际%d条", len(deps.priceRecorder.snapshots))
	}
	got := deps.priceRecorder.snapshots[0]
	if !got.dtsInAtm.Equal(d("100")) || !got.atmInUsdt.Equal(d("2")) {
		t.Errorf("快照价格 = (dtsInAtm=%s, atmInUsdt=%s), want (100, 2)", got.dtsInAtm, got.atmInUsdt)
	}
	if got.source != "onchain" {
		t.Errorf("快照来源 = %s, want onchain", got.source)
	}
}

func TestScheduler_Tick_BuyBreach_ExecutesBuyWithCorrectAmounts(t *testing.T) {
	// livePrice=80,低于Lower=95,偏离15>=buffer0.1,deviationRatio clamp到1 -> 金额=MaxAmount=1000U
	// atmInUsdt=2 -> atmAmount=500 ATM;expectedDtsOut=500/80=6.25;minDtsOut=6.25*0.97=6.0625
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("80"))

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if deps.executor.buyCalls != 1 {
		t.Fatalf("应该恰好触发1次买入,实际%d次", deps.executor.buyCalls)
	}
	if deps.executor.sellCalls != 0 {
		t.Errorf("不应该触发卖出,实际%d次", deps.executor.sellCalls)
	}

	wantAtmIn, _ := new(big.Int).SetString("500000000000000000000", 10)
	wantMinDtsOut, _ := new(big.Int).SetString("6062500000000000000", 10)
	if deps.executor.lastAtmIn.Cmp(wantAtmIn) != 0 {
		t.Errorf("atmAmountIn = %s, want %s", deps.executor.lastAtmIn, wantAtmIn)
	}
	if deps.executor.lastMinDtsOut.Cmp(wantMinDtsOut) != 0 {
		t.Errorf("minDtsOut = %s, want %s", deps.executor.lastMinDtsOut, wantMinDtsOut)
	}
	if deps.recorder.buyCalls != 1 {
		t.Errorf("应该落库1次买入记录,实际%d次", deps.recorder.buyCalls)
	}
}

func TestScheduler_Tick_SellBreach_ExecutesSellWithCorrectAmounts(t *testing.T) {
	// livePrice=125,高于Upper=105,偏离20>=buffer0.1,deviationRatio clamp到1 -> 金额=1000U
	// atmInUsdt=2 -> ATM等值=500;dtsAmount=500/125=4 DTS;expectedAtmOut=4*125=500;minAtmOut=500*0.97=485
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("125"))

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if deps.executor.sellCalls != 1 {
		t.Fatalf("应该恰好触发1次卖出,实际%d次", deps.executor.sellCalls)
	}
	if deps.executor.buyCalls != 0 {
		t.Errorf("不应该触发买入,实际%d次", deps.executor.buyCalls)
	}

	wantDtsIn, _ := new(big.Int).SetString("4000000000000000000", 10)
	wantMinAtmOut, _ := new(big.Int).SetString("485000000000000000000", 10)
	if deps.executor.lastDtsIn.Cmp(wantDtsIn) != 0 {
		t.Errorf("dtsAmountIn = %s, want %s", deps.executor.lastDtsIn, wantDtsIn)
	}
	if deps.executor.lastMinAtmOut.Cmp(wantMinAtmOut) != 0 {
		t.Errorf("minAtmOut = %s, want %s", deps.executor.lastMinAtmOut, wantMinAtmOut)
	}
	if deps.recorder.sellCalls != 1 {
		t.Errorf("应该落库1次卖出记录,实际%d次", deps.recorder.sellCalls)
	}
}

func TestScheduler_Tick_MinorDeviation_WithinBuffer_NoOp(t *testing.T) {
	// livePrice=94.95,低于Lower=95但偏离0.05<buffer0.1,视为插针,不应该触发。
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("94.95"))
	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if deps.executor.buyCalls != 0 || deps.executor.sellCalls != 0 {
		t.Errorf("缓冲区内的偏离不应该触发买卖")
	}
}

func TestScheduler_Tick_OutsideTradingWindow_SkipsSilently(t *testing.T) {
	cfg := baseCfg()
	// 交易时段设为8:00-9:00(北京),测试用的固定时钟是北京18:00,不在段内。
	cfg.TradingWindows = []strategy.TimeSegment{{StartMinute: 8 * 60, EndMinute: 9 * 60}}
	sched, deps := newTestScheduler(t, cfg, d("2"), d("80")) // 80会触发买入,但时间窗口应该挡住它

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("不在交易时段内应该静默跳过而不是报错: %v", err)
	}
	if deps.executor.buyCalls != 0 {
		t.Errorf("不在交易时段内不应该执行买入,实际%d次", deps.executor.buyCalls)
	}
	if deps.alerter.count() != 0 {
		t.Errorf("不在交易时段内是正常跳过,不应该告警")
	}
	// 即使不在交易时段内、不允许下单,K线图依然需要连续的价格走势——价格快照
	// 记录跟交易时段判断无关,不应该因为这次跳过下单就漏记。
	if deps.priceRecorder.count() != 1 {
		t.Errorf("不在交易时段内也应该记录1次价格快照,实际%d次", deps.priceRecorder.count())
	}
}

func TestScheduler_Tick_MissingAtmInUsdt_SkipsAndAlerts(t *testing.T) {
	// AtmInUsdt=0(取不到金本位价):即使触达买入边界,也无法安全换算实际下单量。
	sched, deps := newTestScheduler(t, baseCfg(), decimal.Zero, d("80"))

	err := sched.Tick(context.Background())
	if err == nil {
		t.Fatal("ATM/USDT价格不可用时应该报错")
	}
	if deps.executor.buyCalls != 0 {
		t.Errorf("不应该在缺少金本位价格时贸然下单,实际调用了%d次买入", deps.executor.buyCalls)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_LiveGetPriceFails(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("100"))
	deps.priceFeed.err = errors.New("rpc超时")

	err := sched.Tick(context.Background())
	if err == nil {
		t.Fatal("取实时价失败时Tick应该报错")
	}
	if deps.alerter.count() != 1 {
		t.Errorf("应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_ExecuteBuyFails(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("80"))
	deps.executor.buyErr = errors.New("execution reverted: MM: not keeper")

	err := sched.Tick(context.Background())
	if err == nil {
		t.Fatal("ExecuteBuy失败时Tick应该报错")
	}
	if deps.recorder.buyCalls != 0 {
		t.Errorf("买入没有成功,不应该落库,实际落库%d次", deps.recorder.buyCalls)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_RecordBuyFailure_DoesNotFailTick(t *testing.T) {
	// 交易已经真实上链,落库失败不能让调用方误以为这次调控没有发生。
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("80"))
	deps.recorder.recordBuyErr = errors.New("sqlite: disk full")

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("落库失败不应该让Tick报错,实际报错: %v", err)
	}
	if deps.executor.buyCalls != 1 {
		t.Errorf("买入本身应该已经执行,实际%d次", deps.executor.buyCalls)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("落库失败应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_ExecuteSellFails(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("125"))
	deps.executor.sellErr = errors.New("execution reverted: MM: not keeper")

	err := sched.Tick(context.Background())
	if err == nil {
		t.Fatal("ExecuteSell失败时Tick应该报错")
	}
	if deps.recorder.sellCalls != 0 {
		t.Errorf("卖出没有成功,不应该落库,实际落库%d次", deps.recorder.sellCalls)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("应该告警1次,实际%d次", deps.alerter.count())
	}
}

func TestScheduler_Tick_RecordSellFailure_DoesNotFailTick(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("125"))
	deps.recorder.recordSellErr = errors.New("sqlite: disk full")

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("落库失败不应该让Tick报错,实际报错: %v", err)
	}
	if deps.executor.sellCalls != 1 {
		t.Errorf("卖出本身应该已经执行,实际%d次", deps.executor.sellCalls)
	}
	if deps.alerter.count() != 1 {
		t.Errorf("落库失败应该告警1次,实际%d次", deps.alerter.count())
	}
}

// ---- 基准价:缺失补采 / 崩溃重启自愈 ----

func TestEnsureBaseline_MissingBackfillsFromLivePrice(t *testing.T) {
	cfg := baseCfg()
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(now)
	baselines := newFakeBaselineStore() // 故意留空,不预先写入
	priceFeed := &fakePriceFeed{price: pricefeed.Price{DtsInAtm: d("100"), AtmInUsdt: d("2")}, source: "onchain"}
	executor := &fakeExecutor{buyResult: &chain.BuyResult{}, sellResult: &chain.SellResult{}}

	sched, err := newScheduler(priceFeed, executor, baselines, nil, nil, nil, clock, newFakeRand(), 18, 18, cfg)
	if err != nil {
		t.Fatalf("newScheduler失败: %v", err)
	}

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}

	dayKey := strategy.BaselineDayKey(now)
	got, ok := baselines.data[dayKey]
	if !ok {
		t.Fatal("基准价缺失时应该自动补采并落库")
	}
	if !got.DtsInAtm.Equal(d("100")) || !got.AtmInUsdt.Equal(d("2")) {
		t.Errorf("补采的基准锚点 = %+v, want DtsInAtm=100 AtmInUsdt=2", got)
	}
	// 补采基准价用了一次GetPrice,Tick自身判断实时价又用了一次,一共2次。
	if priceFeed.callCount() != 2 {
		t.Errorf("priceFeed.GetPrice调用次数 = %d, want 2(1次补采基准价+1次实时价)", priceFeed.callCount())
	}

	// 第二次Tick:基准价已经缓存,不应该再次触发补采(SaveBaseline调用次数不变)。
	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("第二次Tick失败: %v", err)
	}
	if baselines.saveCalls != 1 {
		t.Errorf("基准价只应该被保存1次,实际%d次", baselines.saveCalls)
	}
	if priceFeed.callCount() != 3 {
		t.Errorf("第二次Tick只应该多产生1次实时价查询(基准价命中缓存),实际总调用次数=%d, want 3", priceFeed.callCount())
	}
}

func TestEnsureBaseline_GetBaselineFails(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("100"))
	deps.baselines.getErr = errors.New("sqlite: locked")

	err := sched.Tick(context.Background())
	if err == nil {
		t.Fatal("读取基准价失败时Tick应该报错")
	}
	if deps.executor.buyCalls+deps.executor.sellCalls != 0 {
		t.Error("基准价都读取失败了,不应该有任何买卖执行")
	}
}

func TestEnsureBaseline_BackfillPriceFeedFails(t *testing.T) {
	cfg := baseCfg()
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(now)
	baselines := newFakeBaselineStore()
	priceFeed := &fakePriceFeed{err: errors.New("全部价格源均失败")}
	executor := &fakeExecutor{}

	sched, err := newScheduler(priceFeed, executor, baselines, nil, nil, nil, clock, newFakeRand(), 18, 18, cfg)
	if err != nil {
		t.Fatalf("newScheduler失败: %v", err)
	}
	if err := sched.Tick(context.Background()); err == nil {
		t.Fatal("基准价缺失且取价失败时应该报错")
	}
	if len(baselines.data) != 0 {
		t.Error("取价失败不应该写入任何基准价")
	}
}

func TestEnsureBaseline_SaveBaselineFails(t *testing.T) {
	cfg := baseCfg()
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(now)
	baselines := newFakeBaselineStore()
	baselines.saveErr = errors.New("sqlite: disk full")
	priceFeed := &fakePriceFeed{price: pricefeed.Price{DtsInAtm: d("100"), AtmInUsdt: d("2")}, source: "onchain"}
	executor := &fakeExecutor{}

	sched, err := newScheduler(priceFeed, executor, baselines, nil, nil, nil, clock, newFakeRand(), 18, 18, cfg)
	if err != nil {
		t.Fatalf("newScheduler失败: %v", err)
	}
	if err := sched.Tick(context.Background()); err == nil {
		t.Fatal("基准价缺失且落库失败时应该报错(这次跟RecordBuy/RecordSell落库失败不同——基准价还没真正生效,不能假装成功)")
	}
}

// ---- 并发:同一时刻最多一个 Tick 在执行 ----

func TestScheduler_Tick_ConcurrentCallsSerialize(t *testing.T) {
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("80")) // 会触发买入
	deps.executor.delay = true

	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			_ = sched.Tick(context.Background())
		}()
	}
	wg.Wait()

	if deps.executor.maxConcurrent > 1 {
		t.Errorf("观察到%d个Tick同时执行ExecuteBuy,tickMu没有生效", deps.executor.maxConcurrent)
	}
	if deps.executor.buyCalls != 2 {
		t.Errorf("两次并发Tick都应该各自完整执行,实际共%d次买入", deps.executor.buyCalls)
	}
}

// ---- 配置热更新 ----

func TestScheduler_UpdateConfig_TakesEffect(t *testing.T) {
	sched, _ := newTestScheduler(t, baseCfg(), d("2"), d("100"))

	newCfg := baseCfg()
	newCfg.UpPctMin = d("0.10")
	newCfg.UpPctMax = d("0.10")
	newCfg.TickIntervalMin = 2 * time.Minute
	newCfg.TickIntervalMax = 2 * time.Minute
	sched.UpdateConfig(newCfg)

	got := sched.GetConfig()
	if !got.UpPctMax.Equal(d("0.10")) {
		t.Errorf("UpdateConfig后 UpPctMax = %s, want 0.10", got.UpPctMax)
	}
	if got.TickIntervalMin != 2*time.Minute {
		t.Errorf("UpdateConfig后 TickIntervalMin = %s, want 2m", got.TickIntervalMin)
	}
}

func TestScheduler_UpdateConfig_DoesNotChangeTodayFrozenBand(t *testing.T) {
	// 这是老大明确要求的关键语义:当天涨跌幅在基准锚点生成时就随机定死并落库,
	// 中途改配置区间【不影响当天】,下一个北京08:00新周期才用新区间重新随机。
	// 验证方式:newTestScheduler 预置的当天锚点 UpPct=0.05(Upper=105),
	// livePrice=108 会触发卖出;把配置放宽到20%后再Tick,由于当天锚点已冻结、
	// band 仍来自锚点的0.05,108 依旧越界,应该【继续】触发卖出(累计2次),
	// 而不是被中途的配置放宽"救回"到区间内。
	sched, deps := newTestScheduler(t, baseCfg(), d("2"), d("108"))

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("Tick失败: %v", err)
	}
	if deps.executor.sellCalls != 1 {
		t.Fatalf("默认5%%区间下108应该触发卖出,实际%d次", deps.executor.sellCalls)
	}

	widened := baseCfg()
	widened.UpPctMin = d("0.20")
	widened.UpPctMax = d("0.20")
	sched.UpdateConfig(widened)

	if err := sched.Tick(context.Background()); err != nil {
		t.Fatalf("第二次Tick失败: %v", err)
	}
	if deps.executor.sellCalls != 2 {
		t.Errorf("中途放宽配置不应该改变当天已冻结的band,108仍应越界继续触发卖出(累计2次),实际%d次", deps.executor.sellCalls)
	}
}

// ---- applySlippage 纯函数 ----

func TestApplySlippage(t *testing.T) {
	cases := []struct {
		name     string
		expected string
		bps      int
		want     string
	}{
		{"关闭滑点保护(bps=0)", "100", 0, "0"},
		{"负数bps同样视为关闭", "100", -1, "0"},
		{"3%滑点保护", "100", 300, "97"},
		{"2.5%滑点保护", "100", 250, "97.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := applySlippage(d(tc.expected), tc.bps)
			if !got.Equal(d(tc.want)) {
				t.Errorf("applySlippage(%s, %d) = %s, want %s", tc.expected, tc.bps, got, tc.want)
			}
		})
	}
}

// ---- Run():响应 context 取消 ----

func TestScheduler_Run_ExitsOnContextCancelAndTicksImmediately(t *testing.T) {
	cfg := baseCfg()
	cfg.TickIntervalMin = time.Hour // 故意设很长,确保循环内不会真的等到下一轮
	cfg.TickIntervalMax = time.Hour
	sched, deps := newTestScheduler(t, cfg, d("2"), d("100"))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		sched.Run(ctx)
		close(done)
	}()

	// 给启动时的立即执行留出时间,再取消。
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run没有在context取消后及时退出")
	}

	if deps.baselines.getCalls < 1 {
		t.Error("Run启动时应该立即执行一次Tick(体现崩溃重启自愈),但没有观察到基准价查询")
	}
}

func TestScheduler_Run_TicksRepeatedlyOnInterval(t *testing.T) {
	cfg := baseCfg()
	cfg.TickIntervalMin = 20 * time.Millisecond // 故意设很短,确保循环内的定时器分支真的会触发
	cfg.TickIntervalMax = 20 * time.Millisecond
	sched, deps := newTestScheduler(t, cfg, d("2"), d("100"))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		sched.Run(ctx)
		close(done)
	}()

	// 留出足够时间让定时器至少触发几轮(启动时的立即执行 + 定时器循环)。
	time.Sleep(120 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run没有在context取消后及时退出")
	}

	if deps.baselines.getCalls < 3 {
		t.Errorf("间隔20ms、运行120ms应该观察到多轮Tick,实际只观察到%d次基准价查询", deps.baselines.getCalls)
	}
}

func TestScheduler_Run_LogsInitialTickFailureButKeepsRunning(t *testing.T) {
	cfg := baseCfg()
	cfg.TickIntervalMin = time.Hour
	cfg.TickIntervalMax = time.Hour
	sched, deps := newTestScheduler(t, cfg, d("2"), d("100"))
	deps.baselines.getErr = errors.New("sqlite: locked") // 让启动时的立即执行必然失败

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		sched.Run(ctx) // Run内部对Tick的错误只是log.Printf,不应该导致Run提前退出或panic
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("即使首次Tick失败,Run也应该正常进入循环并在context取消后退出")
	}
}
