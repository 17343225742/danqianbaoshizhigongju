package config

import (
	"testing"

	"github.com/shopspring/decimal"
)

func mustDec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// requiredEnv 是 Load() 成功所需的最小合法环境变量集合,每个测试基于这份基线
// 做局部修改(设置某个变量为空/非法值),而不是每个用例重复列出全部20多个变量。
func requiredEnv() map[string]string {
	return map[string]string{
		"BSC_RPC_URL":            "https://bsc-rpc.example.com",
		"KEEPER_PRIVATE_KEY":     "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcd",
		"MARKET_MAKER_ADDRESS":   "0x1111111111111111111111111111111111111111",
		"ATM_TOKEN_ADDRESS":      "0x2222222222222222222222222222222222222222",
		"DTS_TOKEN_ADDRESS":      "0x3333333333333333333333333333333333333333",
		"CHAIN_ID":               "56",
		"JWT_SECRET":             "0123456789abcdef0123456789abcdef",
		"TICK_INTERVAL_MIN_SECONDS": "60",
		"TICK_INTERVAL_MAX_SECONDS": "1800",
		"PRICE_MODE":                "atm_usdt",
		"UP_PCT_MIN":                "0.045",
		"UP_PCT_MAX":                "0.055",
		"DOWN_PCT_MIN":              "0.045",
		"DOWN_PCT_MAX":              "0.055",
		"TICK_UNIT_PCT":             "0.005",
		"HOPS":                      "2",
		"SIZING_MODE":               "adaptive",
		"MIN_AMOUNT":                "100",
		"MAX_AMOUNT":                "1000",
	}
}

// setEnv 把给定的环境变量集合设置进当前测试进程,用 t.Setenv 保证测试结束后
// 自动还原,不污染其他测试。
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestLoad_HappyPath(t *testing.T) {
	setEnv(t, requiredEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load失败: %v", err)
	}
	if cfg.ChainID.Int64() != 56 {
		t.Errorf("ChainID = %v, want 56", cfg.ChainID)
	}
	if cfg.AtmDecimals != 18 || cfg.DtsDecimals != 18 {
		t.Errorf("默认decimals不对: atm=%d dts=%d", cfg.AtmDecimals, cfg.DtsDecimals)
	}
	if cfg.InitialStrategyConfig.MaxSlippageBps != 300 {
		t.Errorf("默认MaxSlippageBps = %d, want 300", cfg.InitialStrategyConfig.MaxSlippageBps)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("默认ListenAddr = %s, want :8080", cfg.ListenAddr)
	}
	if cfg.InitialStrategyConfig.SizingMode != "adaptive" {
		t.Errorf("SizingMode = %s, want adaptive", cfg.InitialStrategyConfig.SizingMode)
	}
	if cfg.InitialStrategyConfig.PriceMode != "atm_usdt" {
		t.Errorf("PriceMode = %s, want atm_usdt", cfg.InitialStrategyConfig.PriceMode)
	}
	if cfg.InitialStrategyConfig.TickIntervalMinSeconds != 60 || cfg.InitialStrategyConfig.TickIntervalMaxSeconds != 1800 {
		t.Errorf("间隔区间不对: min=%d max=%d, want 60/1800", cfg.InitialStrategyConfig.TickIntervalMinSeconds, cfg.InitialStrategyConfig.TickIntervalMaxSeconds)
	}
	if !cfg.InitialStrategyConfig.UpPctMin.Equal(mustDec("0.045")) || !cfg.InitialStrategyConfig.UpPctMax.Equal(mustDec("0.055")) {
		t.Errorf("涨幅区间不对: min=%s max=%s, want 0.045/0.055", cfg.InitialStrategyConfig.UpPctMin, cfg.InitialStrategyConfig.UpPctMax)
	}
	if len(cfg.InitialStrategyConfig.TradingWindows) != 0 {
		t.Errorf("未配置TradingWindows时应为空,实际: %+v", cfg.InitialStrategyConfig.TradingWindows)
	}
}

// TestLoad_RejectsMissingRequired 逐项验证:任何一个必填环境变量缺失都会被
// Load() 拒绝,而不是静默用空值启动。
func TestLoad_RejectsMissingRequired(t *testing.T) {
	requiredKeys := []string{
		"BSC_RPC_URL", "KEEPER_PRIVATE_KEY", "MARKET_MAKER_ADDRESS",
		"ATM_TOKEN_ADDRESS", "DTS_TOKEN_ADDRESS", "CHAIN_ID", "JWT_SECRET",
		"TICK_INTERVAL_MIN_SECONDS", "TICK_INTERVAL_MAX_SECONDS", "PRICE_MODE",
		"UP_PCT_MIN", "UP_PCT_MAX", "DOWN_PCT_MIN", "DOWN_PCT_MAX", "TICK_UNIT_PCT",
		"HOPS", "SIZING_MODE", "MIN_AMOUNT", "MAX_AMOUNT",
	}
	for _, key := range requiredKeys {
		t.Run(key, func(t *testing.T) {
			env := requiredEnv()
			delete(env, key)
			setEnv(t, env)
			// 显式清空,防止测试进程环境本身意外带有同名变量导致误判通过。
			t.Setenv(key, "")
			if _, err := Load(); err == nil {
				t.Errorf("缺少 %s 应该报错", key)
			}
		})
	}
}

func TestLoad_RejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		modify func(map[string]string)
	}{
		{"MARKET_MAKER_ADDRESS非法地址", func(e map[string]string) { e["MARKET_MAKER_ADDRESS"] = "不是地址" }},
		{"ATM_TOKEN_ADDRESS非法地址", func(e map[string]string) { e["ATM_TOKEN_ADDRESS"] = "不是地址" }},
		{"DTS_TOKEN_ADDRESS非法地址", func(e map[string]string) { e["DTS_TOKEN_ADDRESS"] = "不是地址" }},
		{"CHAIN_ID不是数字", func(e map[string]string) { e["CHAIN_ID"] = "abc" }},
		{"JWT_SECRET太短", func(e map[string]string) { e["JWT_SECRET"] = "太短了" }},
		{"TICK_INTERVAL_MIN_SECONDS不是数字", func(e map[string]string) { e["TICK_INTERVAL_MIN_SECONDS"] = "abc" }},
		{"TICK_INTERVAL_MIN_SECONDS太短", func(e map[string]string) { e["TICK_INTERVAL_MIN_SECONDS"] = "5" }},
		{"TICK_INTERVAL_MAX_SECONDS不是数字", func(e map[string]string) { e["TICK_INTERVAL_MAX_SECONDS"] = "abc" }},
		{"TICK_INTERVAL_MAX小于MIN", func(e map[string]string) { e["TICK_INTERVAL_MAX_SECONDS"] = "30" }}, // min默认60
		{"PRICE_MODE非法", func(e map[string]string) { e["PRICE_MODE"] = "乱填" }},
		{"UP_PCT_MIN不是数字", func(e map[string]string) { e["UP_PCT_MIN"] = "abc" }},
		{"UP_PCT_MAX超过1", func(e map[string]string) { e["UP_PCT_MAX"] = "1.5" }},
		{"UP_PCT_MAX小于MIN", func(e map[string]string) { e["UP_PCT_MAX"] = "0.01" }}, // min默认0.045
		{"DOWN_PCT_MIN为负", func(e map[string]string) { e["DOWN_PCT_MIN"] = "-0.1" }},
		{"DOWN_PCT_MAX小于MIN", func(e map[string]string) { e["DOWN_PCT_MAX"] = "0.01" }}, // min默认0.045
		{"TICK_UNIT_PCT不是数字", func(e map[string]string) { e["TICK_UNIT_PCT"] = "abc" }},
		{"HOPS不是数字", func(e map[string]string) { e["HOPS"] = "abc" }},
		{"HOPS为0", func(e map[string]string) { e["HOPS"] = "0" }},
		{"SIZING_MODE非法", func(e map[string]string) { e["SIZING_MODE"] = "乱填" }},
		{"MIN_AMOUNT不是数字", func(e map[string]string) { e["MIN_AMOUNT"] = "abc" }},
		{"MIN_AMOUNT为负", func(e map[string]string) { e["MIN_AMOUNT"] = "-1" }},
		{"MAX_AMOUNT不是数字", func(e map[string]string) { e["MAX_AMOUNT"] = "abc" }},
		{"MAX_AMOUNT小于MIN_AMOUNT", func(e map[string]string) { e["MAX_AMOUNT"] = "1" }},
		{"USDT_TOKEN_ADDRESS非法地址", func(e map[string]string) { e["USDT_TOKEN_ADDRESS"] = "不是地址" }},
		{"ATM_DECIMALS不是数字", func(e map[string]string) { e["ATM_DECIMALS"] = "abc" }},
		{"DTS_DECIMALS不是数字", func(e map[string]string) { e["DTS_DECIMALS"] = "abc" }},
		{"MAX_SLIPPAGE_BPS不是数字", func(e map[string]string) { e["MAX_SLIPPAGE_BPS"] = "abc" }},
		{"MAX_SLIPPAGE_BPS超过上限", func(e map[string]string) { e["MAX_SLIPPAGE_BPS"] = "10001" }},
		{"EXTRA_AUTHORIZED_ADDRESSES非法地址", func(e map[string]string) { e["EXTRA_AUTHORIZED_ADDRESSES"] = "不是地址" }},
		{"TRADING_WINDOWS_JSON非法JSON", func(e map[string]string) { e["TRADING_WINDOWS_JSON"] = "不是json" }},
		{"TRADING_WINDOWS_JSON分钟超范围", func(e map[string]string) {
			e["TRADING_WINDOWS_JSON"] = `[{"startMinute":0,"endMinute":1440}]`
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := requiredEnv()
			c.modify(env)
			setEnv(t, env)
			if _, err := Load(); err == nil {
				t.Errorf("%s: 期望报错,实际没报错", c.name)
			}
		})
	}
}

func TestLoad_OptionalFieldsApplied(t *testing.T) {
	env := requiredEnv()
	env["USDT_TOKEN_ADDRESS"] = "0x4444444444444444444444444444444444444444"
	env["ATM_DECIMALS"] = "6"
	env["DTS_DECIMALS"] = "9"
	env["MAX_SLIPPAGE_BPS"] = "500"
	env["EXTRA_AUTHORIZED_ADDRESSES"] = " 0x5555555555555555555555555555555555555555 , 0x6666666666666666666666666666666666666666 "
	env["TRADING_WINDOWS_JSON"] = `[{"startMinute":480,"endMinute":1200}]`
	env["LISTEN_ADDR"] = ":9090"
	env["SQLITE_PATH"] = "/tmp/keeper.db"
	env["AVE_API_KEY"] = "test-ave-key"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load失败: %v", err)
	}
	if cfg.UsdtTokenAddress.Hex() != "0x4444444444444444444444444444444444444444" {
		t.Errorf("UsdtTokenAddress = %s", cfg.UsdtTokenAddress.Hex())
	}
	if cfg.AtmDecimals != 6 || cfg.DtsDecimals != 9 {
		t.Errorf("decimals不对: atm=%d dts=%d", cfg.AtmDecimals, cfg.DtsDecimals)
	}
	if cfg.InitialStrategyConfig.MaxSlippageBps != 500 {
		t.Errorf("MaxSlippageBps = %d, want 500", cfg.InitialStrategyConfig.MaxSlippageBps)
	}
	if len(cfg.ExtraAuthorizedAddresses) != 2 {
		t.Fatalf("ExtraAuthorizedAddresses长度 = %d, want 2", len(cfg.ExtraAuthorizedAddresses))
	}
	if len(cfg.InitialStrategyConfig.TradingWindows) != 1 || cfg.InitialStrategyConfig.TradingWindows[0].StartMinute != 480 {
		t.Errorf("TradingWindows转换不对: %+v", cfg.InitialStrategyConfig.TradingWindows)
	}
	if cfg.ListenAddr != ":9090" || cfg.SqlitePath != "/tmp/keeper.db" {
		t.Errorf("ListenAddr/SqlitePath覆盖不对: %s / %s", cfg.ListenAddr, cfg.SqlitePath)
	}
	if cfg.AveAPIKey != "test-ave-key" {
		t.Errorf("AveAPIKey = %s, want test-ave-key", cfg.AveAPIKey)
	}
}

func TestLoad_AveAPIKeyDefaultsEmpty(t *testing.T) {
	setEnv(t, requiredEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load失败: %v", err)
	}
	if cfg.AveAPIKey != "" {
		t.Errorf("未配置AVE_API_KEY时应为空字符串,实际: %q", cfg.AveAPIKey)
	}
}

func TestLoad_EmptyAddressListIsNil(t *testing.T) {
	env := requiredEnv()
	env["EXTRA_AUTHORIZED_ADDRESSES"] = " , , "
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load失败: %v", err)
	}
	if len(cfg.ExtraAuthorizedAddresses) != 0 {
		t.Errorf("全是空白/逗号应该解析出0个地址,实际: %+v", cfg.ExtraAuthorizedAddresses)
	}
}
