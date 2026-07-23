// Package api 是 Keeper 的 REST API 层:给前端提供统计/K线/执行历史的只读接口,
// 以及需要 SIWE 鉴权的调控参数修改接口。
//
// 路由用标准库 net/http.ServeMux 的方法+路径模式匹配(Go 1.22+ 特性),不引入
// 第三方路由框架——这个模块的路由数量不多,标准库已经够用,减少一个外部依赖。
package api

import (
	"fmt"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/scheduler"
	"dts-atm-keeper/internal/stats"
	"dts-atm-keeper/internal/strategy"
)

// 以下 DTO 里凡是链上原始整数(wei级别的金额、区块号量级以上的计数)一律用
// string 承载,不用 JSON number——JS 的 number 是 float64,超过 2^53 的整数
// 精度会丢失,而 ATM/DTS 是 18 位精度代币,wei 级别的数值远超这个安全范围。
// decimal.Decimal 同理用 String() 转成字符串,不依赖它自身的 JSON 序列化行为。

// statsResponse 是 GET /api/stats 的响应体,在合约原始统计(chain.Stats)基础上
// 附加 owner 地址——前端"参数是否可编辑"的判断依据是"当前连接地址是不是
// owner或fundWallet",owner 地址合约里能查到但 chain.Stats 本身不含这个字段。
type statsResponse struct {
	TotalAtmSpentBuying      string `json:"totalAtmSpentBuying"`
	TotalDtsBoughtFromBuy    string `json:"totalDtsBoughtFromBuy"`
	TotalDtsSpentSelling     string `json:"totalDtsSpentSelling"`
	TotalAtmReceivedFromSell string `json:"totalAtmReceivedFromSell"`
	BuyExecutionCount        string `json:"buyExecutionCount"`
	SellExecutionCount       string `json:"sellExecutionCount"`
	TotalGasCostWei          string `json:"totalGasCostWei"`
	CurrentDtsPriceInAtm     string `json:"currentDtsPriceInAtm"`
	CurrentAtmPriceInUsdt    string `json:"currentAtmPriceInUsdt"`
	LastExecutionTimestamp   string `json:"lastExecutionTimestamp"`
	IsPaused                 bool   `json:"isPaused"`
	FundWallet               string `json:"fundWallet"`
	Owner                    string `json:"owner"`

	// 当天基准锚点(AVE划线价/链上采集价),供前端在实时价旁边并排展示对比。
	// TodayBaselineAvailable=false 时(进程刚起、首次Tick还没跑完的极短窗口)
	// 其余基准价字段无意义,前端要展示"计算中"而不是把空字符串/0当成真实基准价。
	PriceMode              string `json:"priceMode"`
	TodayBaselineAvailable bool   `json:"todayBaselineAvailable"`
	TodayBaselineDtsInAtm  string `json:"todayBaselineDtsInAtm"`
	TodayBaselineAtmInUsdt string `json:"todayBaselineAtmInUsdt"`
	TodayUpPct             string `json:"todayUpPct"`
	TodayDownPct           string `json:"todayDownPct"`
}

func newStatsResponse(s *chain.Stats, owner common.Address, priceMode string, anchor scheduler.DailyAnchor, anchorOK bool) statsResponse {
	resp := statsResponse{
		TotalAtmSpentBuying:      s.TotalAtmSpentBuying.String(),
		TotalDtsBoughtFromBuy:    s.TotalDtsBoughtFromBuy.String(),
		TotalDtsSpentSelling:     s.TotalDtsSpentSelling.String(),
		TotalAtmReceivedFromSell: s.TotalAtmReceivedFromSell.String(),
		BuyExecutionCount:        s.BuyExecutionCount.String(),
		SellExecutionCount:       s.SellExecutionCount.String(),
		TotalGasCostWei:          s.TotalGasCostWei.String(),
		CurrentDtsPriceInAtm:     s.CurrentDtsPriceInAtm.String(),
		CurrentAtmPriceInUsdt:    s.CurrentAtmPriceInUsdt.String(),
		LastExecutionTimestamp:   s.LastExecutionTimestamp.String(),
		IsPaused:                 s.IsPaused,
		FundWallet:               s.FundWallet.Hex(),
		Owner:                    owner.Hex(),
		PriceMode:                priceMode,
		TodayBaselineAvailable:   anchorOK,
	}
	if anchorOK {
		resp.TodayBaselineDtsInAtm = anchor.DtsInAtm.String()
		resp.TodayBaselineAtmInUsdt = anchor.AtmInUsdt.String()
		resp.TodayUpPct = anchor.UpPct.String()
		resp.TodayDownPct = anchor.DownPct.String()
	}
	return resp
}

// executionResponse 是执行历史列表里的一条记录。
type executionResponse struct {
	ID               int64  `json:"id"`
	Side             string `json:"side"`
	TxHash           string `json:"txHash"`
	BlockNumber      uint64 `json:"blockNumber"`
	Caller           string `json:"caller"`
	AmountIn         string `json:"amountIn"`
	AmountOut        string `json:"amountOut"`
	GasCostWei       string `json:"gasCostWei"`
	ActualGasCostWei string `json:"actualGasCostWei"`
	ExecutedAt       int64  `json:"executedAt"` // unix秒,前端自行格式化时区展示
	RecordedAt       int64  `json:"recordedAt"`
}

func newExecutionResponse(r stats.ExecutionRecord) executionResponse {
	return executionResponse{
		ID:               r.ID,
		Side:             r.Side,
		TxHash:           r.TxHash,
		BlockNumber:      r.BlockNumber,
		Caller:           r.Caller,
		AmountIn:         r.AmountIn.String(),
		AmountOut:        r.AmountOut.String(),
		GasCostWei:       r.GasCostWei.String(),
		ActualGasCostWei: r.ActualGasCostWei.String(),
		ExecutedAt:       r.ExecutedAt.Unix(),
		RecordedAt:       r.RecordedAt.Unix(),
	}
}

// candleResponse 是K线接口的一根蜡烛。
type candleResponse struct {
	Timestamp int64  `json:"timestamp"` // 桶起始时间,unix秒
	Open      string `json:"open"`
	High      string `json:"high"`
	Low       string `json:"low"`
	Close     string `json:"close"`
}

func newCandleResponse(c stats.Candle) candleResponse {
	return candleResponse{
		Timestamp: c.Timestamp.Unix(),
		Open:      c.Open.String(),
		High:      c.High.String(),
		Low:       c.Low.String(),
		Close:     c.Close.String(),
	}
}

// timeSegmentDTO 对应 strategy.TimeSegment,字段名沿用"分钟数"这个内部表示,
// 不转换成"HH:MM"字符串——转换格式是前端展示层的事,后端保持跟内部模型一致
// 反而更不容易出现两边格式解析对不上的bug。
type timeSegmentDTO struct {
	StartMinute int `json:"startMinute"`
	EndMinute   int `json:"endMinute"`
}

// configResponse/configRequest 镜像 scheduler.Config,小数/时长字段转换成
// 前端好处理的类型(小数转字符串,时长转秒数)。GET和PUT共用同一个结构体,
// 减少来回转换的重复代码。
type configDTO struct {
	// 调控间隔浮动区间(秒)。两者相等等价于固定间隔。
	TickIntervalMinSeconds int64 `json:"tickIntervalMinSeconds"`
	TickIntervalMaxSeconds int64 `json:"tickIntervalMaxSeconds"`
	// PriceMode:"dts_atm"(DTS/ATM比值计价)或 "atm_usdt"(金本位,ATM/USDT美元计价)。
	PriceMode string `json:"priceMode"`
	// 涨跌幅浮动区间(小数表示,如"0.05"=5%),每天随机选定当天生效值。Min=Max等价于固定值。
	UpPctMin       string           `json:"upPctMin"`
	UpPctMax       string           `json:"upPctMax"`
	DownPctMin     string           `json:"downPctMin"`
	DownPctMax     string           `json:"downPctMax"`
	TickUnitPct    string           `json:"tickUnitPct"`
	Hops           int              `json:"hops"`
	SizingMode     string           `json:"sizingMode"` // "adaptive" 或 "fixed"
	MinAmount      string           `json:"minAmount"`
	MaxAmount      string           `json:"maxAmount"`
	MaxSlippageBps int              `json:"maxSlippageBps"`
	TradingWindows []timeSegmentDTO `json:"tradingWindows"`
}

func newConfigDTO(cfg scheduler.Config) configDTO {
	mode := "adaptive"
	if cfg.Sizing.Mode == strategy.Fixed {
		mode = "fixed"
	}
	windows := make([]timeSegmentDTO, len(cfg.TradingWindows))
	for i, w := range cfg.TradingWindows {
		windows[i] = timeSegmentDTO{StartMinute: w.StartMinute, EndMinute: w.EndMinute}
	}
	return configDTO{
		TickIntervalMinSeconds: int64(cfg.TickIntervalMin / time.Second),
		TickIntervalMaxSeconds: int64(cfg.TickIntervalMax / time.Second),
		PriceMode:              string(cfg.PriceMode),
		UpPctMin:               cfg.UpPctMin.String(),
		UpPctMax:               cfg.UpPctMax.String(),
		DownPctMin:             cfg.DownPctMin.String(),
		DownPctMax:             cfg.DownPctMax.String(),
		TickUnitPct:            cfg.TickUnitPct.String(),
		Hops:                   cfg.Hops,
		SizingMode:             mode,
		MinAmount:              cfg.Sizing.MinAmount.String(),
		MaxAmount:              cfg.Sizing.MaxAmount.String(),
		MaxSlippageBps:         cfg.MaxSlippageBps,
		TradingWindows:         windows,
	}
}

// toConfig 把请求体转换成 scheduler.Config,做系统边界的输入校验(CLAUDE.md
// 3.3:输入验证在系统边界做——这里就是外部输入进入系统的边界)。任何一项不合法
// 都立即报错,不做"尽量猜一个合理值"这种静默纠正,避免老大以为自己填的参数
// 生效了、实际却被悄悄改写成了别的值。
func (dto configDTO) toConfig() (scheduler.Config, error) {
	var mode strategy.SizingMode
	switch dto.SizingMode {
	case "adaptive":
		mode = strategy.Adaptive
	case "fixed":
		mode = strategy.Fixed
	default:
		return scheduler.Config{}, fmt.Errorf("sizingMode 必须是 adaptive 或 fixed,实际: %q", dto.SizingMode)
	}

	var priceMode scheduler.PriceMode
	switch dto.PriceMode {
	case "dts_atm":
		priceMode = scheduler.PriceModeDtsAtm
	case "atm_usdt":
		priceMode = scheduler.PriceModeAtmUsdt
	default:
		return scheduler.Config{}, fmt.Errorf("priceMode 必须是 dts_atm 或 atm_usdt,实际: %q", dto.PriceMode)
	}

	if dto.TickIntervalMinSeconds < 10 {
		return scheduler.Config{}, fmt.Errorf("tickIntervalMinSeconds 至少为10秒,实际: %d", dto.TickIntervalMinSeconds)
	}
	if dto.TickIntervalMaxSeconds < dto.TickIntervalMinSeconds {
		return scheduler.Config{}, fmt.Errorf("tickIntervalMaxSeconds(%d) 不能小于 tickIntervalMinSeconds(%d)", dto.TickIntervalMaxSeconds, dto.TickIntervalMinSeconds)
	}

	upPctMin, err := parsePercent("upPctMin", dto.UpPctMin)
	if err != nil {
		return scheduler.Config{}, err
	}
	upPctMax, err := parsePercent("upPctMax", dto.UpPctMax)
	if err != nil {
		return scheduler.Config{}, err
	}
	if upPctMax.LessThan(upPctMin) {
		return scheduler.Config{}, fmt.Errorf("upPctMax(%s) 不能小于 upPctMin(%s)", upPctMax, upPctMin)
	}
	downPctMin, err := parsePercent("downPctMin", dto.DownPctMin)
	if err != nil {
		return scheduler.Config{}, err
	}
	downPctMax, err := parsePercent("downPctMax", dto.DownPctMax)
	if err != nil {
		return scheduler.Config{}, err
	}
	if downPctMax.LessThan(downPctMin) {
		return scheduler.Config{}, fmt.Errorf("downPctMax(%s) 不能小于 downPctMin(%s)", downPctMax, downPctMin)
	}
	tickUnitPct, err := parsePercent("tickUnitPct", dto.TickUnitPct)
	if err != nil {
		return scheduler.Config{}, err
	}
	if dto.Hops <= 0 {
		return scheduler.Config{}, fmt.Errorf("hops 必须大于0,实际: %d", dto.Hops)
	}

	minAmount, err := parseNonNegativeDecimal("minAmount", dto.MinAmount)
	if err != nil {
		return scheduler.Config{}, err
	}
	maxAmount, err := parseNonNegativeDecimal("maxAmount", dto.MaxAmount)
	if err != nil {
		return scheduler.Config{}, err
	}
	if maxAmount.LessThan(minAmount) {
		return scheduler.Config{}, fmt.Errorf("maxAmount(%s) 不能小于 minAmount(%s)", maxAmount, minAmount)
	}

	if dto.MaxSlippageBps < 0 || dto.MaxSlippageBps > 10_000 {
		return scheduler.Config{}, fmt.Errorf("maxSlippageBps 必须在 [0, 10000] 之间,实际: %d", dto.MaxSlippageBps)
	}

	windows := make([]strategy.TimeSegment, len(dto.TradingWindows))
	for i, w := range dto.TradingWindows {
		if w.StartMinute < 0 || w.StartMinute >= 1440 || w.EndMinute < 0 || w.EndMinute >= 1440 {
			return scheduler.Config{}, fmt.Errorf("tradingWindows[%d] 的分钟数必须在 [0, 1440) 之间", i)
		}
		windows[i] = strategy.TimeSegment{StartMinute: w.StartMinute, EndMinute: w.EndMinute}
	}

	return scheduler.Config{
		TickIntervalMin: time.Duration(dto.TickIntervalMinSeconds) * time.Second,
		TickIntervalMax: time.Duration(dto.TickIntervalMaxSeconds) * time.Second,
		PriceMode:       priceMode,
		UpPctMin:        upPctMin,
		UpPctMax:        upPctMax,
		DownPctMin:      downPctMin,
		DownPctMax:      downPctMax,
		TickUnitPct:     tickUnitPct,
		Hops:            dto.Hops,
		Sizing: strategy.SizingConfig{
			Mode:      mode,
			MinAmount: minAmount,
			MaxAmount: maxAmount,
		},
		MaxSlippageBps: dto.MaxSlippageBps,
		TradingWindows: windows,
	}, nil
}

func parsePercent(field, raw string) (decimal.Decimal, error) {
	v, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, fmt.Errorf("%s 不是合法的数字: %q", field, raw)
	}
	if v.Sign() < 0 || v.GreaterThan(decimal.NewFromInt(1)) {
		return decimal.Zero, fmt.Errorf("%s 必须在 [0, 1] 之间(小数表示的百分比),实际: %s", field, v)
	}
	return v, nil
}

func parseNonNegativeDecimal(field, raw string) (decimal.Decimal, error) {
	v, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, fmt.Errorf("%s 不是合法的数字: %q", field, raw)
	}
	if v.Sign() < 0 {
		return decimal.Zero, fmt.Errorf("%s 不能为负数,实际: %s", field, v)
	}
	return v, nil
}

// nonceResponse / verifyRequest / verifyResponse 是登录流程的请求/响应体。
type nonceResponse struct {
	Message string `json:"message"`
}

type verifyRequest struct {
	Message   string `json:"message"`
	Signature string `json:"signature"` // "0x"开头的十六进制,65字节
}

type verifyResponse struct {
	Token string `json:"token"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// updateKeeperRPCRequest / updateKeeperRPCResponse 是切换 Keeper 后台实际下单
// 用的RPC连接的请求/响应体。响应里 Persisted 恒为 false 并附一句说明——切换是
// 纯内存态的,重启后回退到 .env 里的默认值,不持久化(避免把可能含API Key的
// RPC URL写进数据库文件),前端要如实提示老大这一点,不能让人以为点了就永久生效。
type updateKeeperRPCRequest struct {
	RpcURL string `json:"rpcUrl"`
}

type updateKeeperRPCResponse struct {
	RpcURL    string `json:"rpcUrl"`
	Connected bool   `json:"connected"`
	Persisted bool   `json:"persisted"`
	Note      string `json:"note"`
}
