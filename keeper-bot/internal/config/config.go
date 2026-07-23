// Package config 负责从环境变量加载 Keeper 运行所需的全部配置。
// 私钥、RPC地址等敏感信息一律通过环境变量注入,不硬编码、不写入日志。
package config

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/strategy"
)

// Config 是 Keeper 进程启动时需要的全部配置项。
//
// 分组原则:涨跌幅区间/金额区间/跳数/调控间隔这几项直接决定"单笔调控实际会花多少钱、
// 多容易被触发",全部设为必填、缺失直接拒绝启动——不给这些参数编一个看起来合理的
// 默认值,避免部署时因为默认值不当而在没人留意的情况下触发一笔非预期的真实资金操作。
// 滑点保护/交易时段这类"缺省即更保守"的参数才给默认值。
type Config struct {
	// BscRpcURL 是主 RPC 节点地址,建议用付费稳定节点(Ankr/QuickNode/dRPC),不要用公共免费RPC。
	BscRpcURL string
	// BscRpcFallbackURL 是备用 RPC,预留字段(当前 main.go 尚未接入自动切换,主节点故障时
	// 需要人工介入更换 BSC_RPC_URL 重启进程;真正的自动故障转移复杂度超出当前项目规模,
	// 与"温备份代替真双活热备"是同一个取舍)。
	BscRpcFallbackURL string
	// ChainID 是目标链ID,BSC主网是56。做成可配置(不硬编码56)是为了支持指向本地
	// fork节点联调测试。
	ChainID *big.Int
	// KeeperPrivateKey 是 keeper 签名私钥(十六进制,不带0x前缀均可,签名前统一处理)。
	// 唯一链上权限是调用 DtsAtmMarketMaker 的 executeBuy/executeSell,不持有资金地址私钥。
	KeeperPrivateKey string
	// MarketMakerAddress 是已部署的 DtsAtmMarketMaker 合约地址。
	MarketMakerAddress common.Address
	// AtmTokenAddress/DtsTokenAddress 是市值合约实际调控的两个代币地址,供链上兜底
	// 价源(pricefeed.OnChainSource)使用。
	AtmTokenAddress common.Address
	DtsTokenAddress common.Address
	// UsdtTokenAddress 是"金本位"展示价参考的 USDT 地址,可以不配置(零地址)——
	// 不影响核心的 DTS/ATM 调控逻辑,只是前端少一个展示字段。
	UsdtTokenAddress common.Address
	// AtmDecimals/DtsDecimals 是两个代币的精度,标准 ERC20 惯例是18位,给默认值
	// 而不强制必填——这是纯技术参数,不是资金体量决策。
	AtmDecimals uint8
	DtsDecimals uint8

	// ListenAddr 是 API 服务监听地址,例如 ":8080"。
	ListenAddr string
	// SqlitePath 是统计数据库文件路径。
	SqlitePath string
	// JwtSecret 是签发/校验登录会话token的HMAC密钥,auth.NewTokenManager 会再次校验
	// 长度(至少32字节),这里提前读出来方便在配置加载阶段就给出清晰的错误提示。
	JwtSecret []byte
	// ExtraAuthorizedAddresses 是额外允许登录改参数的地址(逗号分隔),在自动获取的
	// owner+fundWallet 之外追加——多数情况下不需要配置,预留给运营上确实需要多人
	// 登录管理的场景。
	ExtraAuthorizedAddresses []common.Address

	// TelegramBotToken/TelegramChatID 两者都非空时才启用 Telegram 告警,任一缺失
	// 就跳过(只记一条启动日志说明未启用),不阻塞整个进程启动——告警是锦上添花的
	// 能力,不应该成为"没配置好Telegram就不能跑Keeper"这种本末倒置的硬依赖。
	TelegramBotToken string
	TelegramChatID   string

	// AveAPIKey 是 AVE.ai 开放数据API(cloud.ave.ai注册获取)的Key,作为价格主源。
	// 可以不配置——不配置时 Feed 里只有链上兜底源(pricefeed.OnChainSource)在跑,
	// 不影响核心调控逻辑,只是价格来源从"AVE聚合价"降级成"链上实时价"。
	AveAPIKey string

	// InitialStrategyConfig 是 Scheduler 启动时生效的初始调控参数,后续可通过
	// PUT /api/config 热更新,不需要重启进程。
	InitialStrategyConfig StrategyConfig
}

// StrategyConfig 是从环境变量解析出的初始策略参数,字段命名/校验规则与
// internal/api 的 configDTO.toConfig() 保持一致(同一套参数,只是这里的输入源
// 是环境变量而不是HTTP请求体),转换成 scheduler.Config 时用同样的规则。
type StrategyConfig struct {
	// TickIntervalMinSeconds/TickIntervalMaxSeconds 是调控检查间隔的浮动区间,
	// 每次tick完成后在区间内重新随机选一个间隔再等待。两者相等时等价于固定间隔。
	TickIntervalMinSeconds int64
	TickIntervalMaxSeconds int64
	// PriceMode 决定基准价/触发判断用哪个计价单位:"dts_atm"(DTS/ATM比值)或
	// "atm_usdt"(金本位,按ATM/USDT美元计价判断涨跌)。
	PriceMode string
	// UpPctMin/Max、DownPctMin/Max 是当日涨跌幅的浮动区间,每天基准锚点确定的
	// 同一时刻随机选定当天实际生效值,当天不再变化。两者相等时等价于固定涨跌幅。
	UpPctMin, UpPctMax     decimal.Decimal
	DownPctMin, DownPctMax decimal.Decimal
	TickUnitPct            decimal.Decimal
	Hops                   int
	SizingMode             string // "adaptive" 或 "fixed"
	MinAmount              decimal.Decimal
	MaxAmount              decimal.Decimal
	MaxSlippageBps         int
	TradingWindows         []strategy.TimeSegment
}

// Load 从环境变量读取配置,缺失必填项时返回明确的错误而不是静默使用空值,
// 避免"配置漏填但进程正常启动、直到调用时才报错"这种排查成本高的情况。
func Load() (*Config, error) {
	var missing []string
	requireStr := func(key string) string {
		v := os.Getenv(key)
		if v == "" {
			missing = append(missing, key)
		}
		return v
	}

	bscRpcURL := requireStr("BSC_RPC_URL")
	keeperPrivateKey := requireStr("KEEPER_PRIVATE_KEY")
	marketMakerAddrStr := requireStr("MARKET_MAKER_ADDRESS")
	atmTokenAddrStr := requireStr("ATM_TOKEN_ADDRESS")
	dtsTokenAddrStr := requireStr("DTS_TOKEN_ADDRESS")
	chainIDStr := requireStr("CHAIN_ID")
	jwtSecretStr := requireStr("JWT_SECRET")

	tickIntervalMinStr := requireStr("TICK_INTERVAL_MIN_SECONDS")
	tickIntervalMaxStr := requireStr("TICK_INTERVAL_MAX_SECONDS")
	priceMode := requireStr("PRICE_MODE")
	upPctMinStr := requireStr("UP_PCT_MIN")
	upPctMaxStr := requireStr("UP_PCT_MAX")
	downPctMinStr := requireStr("DOWN_PCT_MIN")
	downPctMaxStr := requireStr("DOWN_PCT_MAX")
	tickUnitPctStr := requireStr("TICK_UNIT_PCT")
	hopsStr := requireStr("HOPS")
	sizingMode := requireStr("SIZING_MODE")
	minAmountStr := requireStr("MIN_AMOUNT")
	maxAmountStr := requireStr("MAX_AMOUNT")

	if len(missing) > 0 {
		return nil, fmt.Errorf("缺少必填环境变量: %v", missing)
	}

	cfg := &Config{
		BscRpcURL:         bscRpcURL,
		BscRpcFallbackURL: os.Getenv("BSC_RPC_FALLBACK_URL"),
		KeeperPrivateKey:  keeperPrivateKey,
		ListenAddr:        getEnvDefault("LISTEN_ADDR", ":8080"),
		SqlitePath:        getEnvDefault("SQLITE_PATH", "./data/keeper.db"),
		JwtSecret:         []byte(jwtSecretStr),
		TelegramBotToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID:    os.Getenv("TELEGRAM_CHAT_ID"),
		AveAPIKey:         os.Getenv("AVE_API_KEY"),
		AtmDecimals:       18,
		DtsDecimals:       18,
	}

	if !common.IsHexAddress(marketMakerAddrStr) {
		return nil, fmt.Errorf("MARKET_MAKER_ADDRESS 不是合法地址: %q", marketMakerAddrStr)
	}
	cfg.MarketMakerAddress = common.HexToAddress(marketMakerAddrStr)

	if !common.IsHexAddress(atmTokenAddrStr) {
		return nil, fmt.Errorf("ATM_TOKEN_ADDRESS 不是合法地址: %q", atmTokenAddrStr)
	}
	cfg.AtmTokenAddress = common.HexToAddress(atmTokenAddrStr)

	if !common.IsHexAddress(dtsTokenAddrStr) {
		return nil, fmt.Errorf("DTS_TOKEN_ADDRESS 不是合法地址: %q", dtsTokenAddrStr)
	}
	cfg.DtsTokenAddress = common.HexToAddress(dtsTokenAddrStr)

	if v := os.Getenv("USDT_TOKEN_ADDRESS"); v != "" {
		if !common.IsHexAddress(v) {
			return nil, fmt.Errorf("USDT_TOKEN_ADDRESS 不是合法地址: %q", v)
		}
		cfg.UsdtTokenAddress = common.HexToAddress(v)
	}

	chainID, ok := new(big.Int).SetString(chainIDStr, 10)
	if !ok {
		return nil, fmt.Errorf("CHAIN_ID 不是合法整数: %q", chainIDStr)
	}
	cfg.ChainID = chainID

	if len(cfg.JwtSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET 至少需要32字节,当前只有%d字节", len(cfg.JwtSecret))
	}

	if v := os.Getenv("ATM_DECIMALS"); v != "" {
		d, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return nil, fmt.Errorf("ATM_DECIMALS 不合法: %w", err)
		}
		cfg.AtmDecimals = uint8(d)
	}
	if v := os.Getenv("DTS_DECIMALS"); v != "" {
		d, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return nil, fmt.Errorf("DTS_DECIMALS 不合法: %w", err)
		}
		cfg.DtsDecimals = uint8(d)
	}

	if v := os.Getenv("EXTRA_AUTHORIZED_ADDRESSES"); v != "" {
		addrs, err := parseAddressList(v)
		if err != nil {
			return nil, fmt.Errorf("EXTRA_AUTHORIZED_ADDRESSES 不合法: %w", err)
		}
		cfg.ExtraAuthorizedAddresses = addrs
	}

	strategyCfg, err := parseStrategyConfig(tickIntervalMinStr, tickIntervalMaxStr, priceMode, upPctMinStr, upPctMaxStr, downPctMinStr, downPctMaxStr, tickUnitPctStr, hopsStr, sizingMode, minAmountStr, maxAmountStr)
	if err != nil {
		return nil, err
	}
	cfg.InitialStrategyConfig = strategyCfg

	return cfg, nil
}

// parseStrategyConfig 解析初始策略参数,校验规则与 api.configDTO.toConfig() 保持
// 一致——两处入口(启动时的环境变量、运行时的PUT /api/config)必须接受同样的合法值
// 范围,不能出现"启动能过、运行时改不了"或反过来的不一致。
func parseStrategyConfig(tickIntervalMinStr, tickIntervalMaxStr, priceMode, upPctMinStr, upPctMaxStr, downPctMinStr, downPctMaxStr, tickUnitPctStr, hopsStr, sizingMode, minAmountStr, maxAmountStr string) (StrategyConfig, error) {
	var cfg StrategyConfig

	tickIntervalMin, err := strconv.ParseInt(tickIntervalMinStr, 10, 64)
	if err != nil {
		return cfg, fmt.Errorf("TICK_INTERVAL_MIN_SECONDS 不是合法整数: %q", tickIntervalMinStr)
	}
	if tickIntervalMin < 10 {
		return cfg, fmt.Errorf("TICK_INTERVAL_MIN_SECONDS 至少为10秒,实际: %d", tickIntervalMin)
	}
	tickIntervalMax, err := strconv.ParseInt(tickIntervalMaxStr, 10, 64)
	if err != nil {
		return cfg, fmt.Errorf("TICK_INTERVAL_MAX_SECONDS 不是合法整数: %q", tickIntervalMaxStr)
	}
	if tickIntervalMax < tickIntervalMin {
		return cfg, fmt.Errorf("TICK_INTERVAL_MAX_SECONDS(%d) 不能小于 TICK_INTERVAL_MIN_SECONDS(%d)", tickIntervalMax, tickIntervalMin)
	}
	cfg.TickIntervalMinSeconds = tickIntervalMin
	cfg.TickIntervalMaxSeconds = tickIntervalMax

	if priceMode != "dts_atm" && priceMode != "atm_usdt" {
		return cfg, fmt.Errorf("PRICE_MODE 必须是 dts_atm 或 atm_usdt,实际: %q", priceMode)
	}
	cfg.PriceMode = priceMode

	upPctMin, err := parsePercent("UP_PCT_MIN", upPctMinStr)
	if err != nil {
		return cfg, err
	}
	upPctMax, err := parsePercent("UP_PCT_MAX", upPctMaxStr)
	if err != nil {
		return cfg, err
	}
	if upPctMax.LessThan(upPctMin) {
		return cfg, fmt.Errorf("UP_PCT_MAX(%s) 不能小于 UP_PCT_MIN(%s)", upPctMax, upPctMin)
	}
	cfg.UpPctMin, cfg.UpPctMax = upPctMin, upPctMax

	downPctMin, err := parsePercent("DOWN_PCT_MIN", downPctMinStr)
	if err != nil {
		return cfg, err
	}
	downPctMax, err := parsePercent("DOWN_PCT_MAX", downPctMaxStr)
	if err != nil {
		return cfg, err
	}
	if downPctMax.LessThan(downPctMin) {
		return cfg, fmt.Errorf("DOWN_PCT_MAX(%s) 不能小于 DOWN_PCT_MIN(%s)", downPctMax, downPctMin)
	}
	cfg.DownPctMin, cfg.DownPctMax = downPctMin, downPctMax

	tickUnitPct, err := parsePercent("TICK_UNIT_PCT", tickUnitPctStr)
	if err != nil {
		return cfg, err
	}
	cfg.TickUnitPct = tickUnitPct

	hops, err := strconv.Atoi(hopsStr)
	if err != nil {
		return cfg, fmt.Errorf("HOPS 不是合法整数: %q", hopsStr)
	}
	if hops <= 0 {
		return cfg, fmt.Errorf("HOPS 必须大于0,实际: %d", hops)
	}
	cfg.Hops = hops

	if sizingMode != "adaptive" && sizingMode != "fixed" {
		return cfg, fmt.Errorf("SIZING_MODE 必须是 adaptive 或 fixed,实际: %q", sizingMode)
	}
	cfg.SizingMode = sizingMode

	minAmount, err := parseNonNegativeDecimal("MIN_AMOUNT", minAmountStr)
	if err != nil {
		return cfg, err
	}
	cfg.MinAmount = minAmount

	maxAmount, err := parseNonNegativeDecimal("MAX_AMOUNT", maxAmountStr)
	if err != nil {
		return cfg, err
	}
	if maxAmount.LessThan(minAmount) {
		return cfg, fmt.Errorf("MAX_AMOUNT(%s) 不能小于 MIN_AMOUNT(%s)", maxAmount, minAmount)
	}
	cfg.MaxAmount = maxAmount

	// MaxSlippageBps 给一个行业惯例默认值(300=3%):即使老大没显式配置,也有基本的
	// 滑点保护,而不是默认0(彻底关闭滑点保护)让首次启动就暴露在三明治攻击风险下。
	cfg.MaxSlippageBps = 300
	if v := os.Getenv("MAX_SLIPPAGE_BPS"); v != "" {
		bps, err := strconv.Atoi(v)
		if err != nil {
			return cfg, fmt.Errorf("MAX_SLIPPAGE_BPS 不是合法整数: %q", v)
		}
		if bps < 0 || bps > 10_000 {
			return cfg, fmt.Errorf("MAX_SLIPPAGE_BPS 必须在 [0, 10000] 之间,实际: %d", bps)
		}
		cfg.MaxSlippageBps = bps
	}

	// TradingWindows 缺省为空表示全天不限制,是安全默认(不影响单笔资金体量,只影响
	// 什么时段允许调控)。
	if v := os.Getenv("TRADING_WINDOWS_JSON"); v != "" {
		windows, err := parseTradingWindows(v)
		if err != nil {
			return cfg, fmt.Errorf("TRADING_WINDOWS_JSON 不合法: %w", err)
		}
		cfg.TradingWindows = windows
	}

	return cfg, nil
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

func parseTradingWindows(raw string) ([]strategy.TimeSegment, error) {
	var segments []struct {
		StartMinute int `json:"startMinute"`
		EndMinute   int `json:"endMinute"`
	}
	if err := json.Unmarshal([]byte(raw), &segments); err != nil {
		return nil, fmt.Errorf("不是合法的JSON数组: %w", err)
	}
	windows := make([]strategy.TimeSegment, len(segments))
	for i, s := range segments {
		if s.StartMinute < 0 || s.StartMinute >= 1440 || s.EndMinute < 0 || s.EndMinute >= 1440 {
			return nil, fmt.Errorf("第%d个时间段的分钟数必须在 [0, 1440) 之间", i)
		}
		windows[i] = strategy.TimeSegment{StartMinute: s.StartMinute, EndMinute: s.EndMinute}
	}
	return windows, nil
}

func parseAddressList(raw string) ([]common.Address, error) {
	var addrs []common.Address
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !common.IsHexAddress(part) {
			return nil, fmt.Errorf("不是合法地址: %q", part)
		}
		addrs = append(addrs, common.HexToAddress(part))
	}
	return addrs, nil
}

func getEnvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
