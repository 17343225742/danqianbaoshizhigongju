// Command keeper 是 DTS-ATM 市值管理工具的链下执行 Bot 入口。
//
// 架构原则(与 DtsAtmMarketMaker.sol 对齐):所有策略决策——基准价计算、
// 涨跌幅区间判断、2跳缓冲、自适应买卖金额——全部在这里(internal/strategy)完成,
// 合约本身不承载任何策略逻辑,只负责接收本进程下达的具体买卖指令并执行链上兑换。
//
// 启动流程:加载配置 -> 连接RPC -> 组装 Executor/PriceFeed/Stats/Alerter/Scheduler/
// API Server -> 后台跑 Scheduler.Run 循环 + HTTP服务 -> 收到 SIGINT/SIGTERM 优雅关闭。
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"

	"dts-atm-keeper/internal/alert"
	"dts-atm-keeper/internal/api"
	"dts-atm-keeper/internal/api/auth"
	"dts-atm-keeper/internal/backfill"
	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/config"
	"dts-atm-keeper/internal/pricefeed"
	"dts-atm-keeper/internal/scheduler"
	"dts-atm-keeper/internal/stats"
	"dts-atm-keeper/internal/strategy"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// ctx 在收到 SIGINT/SIGTERM 时被取消,驱动 Scheduler.Run 循环退出并触发下面的
	// 优雅关闭流程。
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	client, err := ethclient.DialContext(ctx, cfg.BscRpcURL)
	if err != nil {
		log.Fatalf("连接 RPC 失败(%s): %v", cfg.BscRpcURL, err)
	}
	defer client.Close()

	executor, err := chain.NewExecutor(client, cfg.MarketMakerAddress, cfg.KeeperPrivateKey, cfg.ChainID)
	if err != nil {
		log.Fatalf("创建 Executor 失败: %v", err)
	}
	log.Printf("keeper 签名地址: %s", executor.KeeperAddress().Hex())

	// 启动自检:确认这个地址已经在合约的 keeper 白名单里。false 时只告警不致命退出——
	// 这只是自检,老大随时可能事后在合约上补配置,不应该让进程直接起不来。
	if isKeeper, err := executor.IsKeeper(ctx); err != nil {
		log.Printf("警告:查询 keeper 白名单状态失败: %v", err)
	} else if !isKeeper {
		log.Printf("警告:地址 %s 尚未加入合约 keeper 白名单,executeBuy/executeSell 会失败", executor.KeeperAddress().Hex())
	}

	owner, err := executor.Owner(ctx)
	if err != nil {
		log.Fatalf("查询合约 owner 失败: %v", err)
	}
	contractStats, err := executor.GetStats(ctx)
	if err != nil {
		log.Fatalf("查询合约初始统计失败: %v", err)
	}
	fundWallet := contractStats.FundWallet
	log.Printf("合约owner=%s, 资金地址=%s", owner.Hex(), fundWallet.Hex())

	authorizedAddrs := append([]common.Address{owner, fundWallet}, cfg.ExtraAuthorizedAddresses...)

	onchainSource := pricefeed.NewOnChainSource(client, cfg.DtsTokenAddress, cfg.AtmTokenAddress, cfg.UsdtTokenAddress)
	// AVE.ai(cloud.ave.ai 官方开放数据API)是主源,排在链上兜底源前面——Feed 按
	// 优先级从高到低依次尝试,主源正常时不会白跑兜底源的请求。未配置 AVE_API_KEY
	// 时只用链上源,不影响调控主流程,只是价格来源从"AVE聚合价"降级成"链上实时价"。
	sources := []pricefeed.Source{onchainSource}
	if cfg.AveAPIKey != "" {
		aveSource := pricefeed.NewAveSource(cfg.AveAPIKey, cfg.DtsTokenAddress, cfg.AtmTokenAddress)
		sources = append([]pricefeed.Source{aveSource}, sources...)
	} else {
		log.Println("未配置 AVE_API_KEY,价格主源已禁用,仅使用链上兜底源")
	}
	priceFeed, err := pricefeed.NewFeed(sources...)
	if err != nil {
		log.Fatalf("创建 PriceFeed 失败: %v", err)
	}

	statsStore, err := stats.Open(cfg.SqlitePath)
	if err != nil {
		log.Fatalf("打开统计数据库失败: %v", err)
	}
	defer statsStore.Close()

	// 历史K线回填：启动时若 price_snapshots 为空，从 GeckoTerminal 拉取过去7天
	// 的历史数据（15分钟粒度，约672条）写入本地，让K线图开箱即有完整历史走势。
	// 失败时只打 warn 日志，不影响调控主流程（见 backfill.FromGeckoTerminal）。
	go backfill.FromGeckoTerminal(ctx, client, cfg.DtsTokenAddress, statsStore, 672)

	// alerter 是 scheduler.Alerter 接口,允许为 nil(未配置 Telegram 时 Scheduler 只是
	// 不发告警,不影响调控主流程,见 scheduler.Scheduler.alert)。
	var alerter scheduler.Alerter
	if cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		telegramAlerter, err := alert.NewTelegramAlerter(cfg.TelegramBotToken, cfg.TelegramChatID)
		if err != nil {
			log.Fatalf("创建 Telegram 告警失败: %v", err)
		}
		alerter = telegramAlerter
	} else {
		log.Println("未配置 TELEGRAM_BOT_TOKEN/TELEGRAM_CHAT_ID,告警已禁用")
	}

	initialCfg := toSchedulerConfig(cfg.InitialStrategyConfig)
	sched, err := scheduler.New(priceFeed, executor, statsStore, statsStore, alerter, statsStore, cfg.AtmDecimals, cfg.DtsDecimals, initialCfg)
	if err != nil {
		log.Fatalf("创建 Scheduler 失败: %v", err)
	}

	tokens, err := auth.NewTokenManager(cfg.JwtSecret)
	if err != nil {
		log.Fatalf("创建 TokenManager 失败: %v", err)
	}
	apiServer, err := api.NewServer(executor, statsStore, sched, sched, executor, tokens, authorizedAddrs, owner, cfg.ChainID)
	if err != nil {
		log.Fatalf("创建 API Server 失败: %v", err)
	}

	httpServer := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: apiServer.Handler(),
	}

	go sched.Run(ctx)

	go func() {
		log.Printf("API 服务监听于 %s", cfg.ListenAddr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 服务异常退出: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("收到退出信号,开始优雅关闭...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP 服务关闭异常: %v", err)
	}
	log.Println("Keeper 已退出")
}

// toSchedulerConfig 把配置层的 StrategyConfig 转换成 scheduler.Config——两者字段
// 一一对应,分成两个类型是为了让 internal/config 不需要反过来依赖 internal/scheduler
// 之外的 strategy.SizingMode 枚举细节,转换逻辑集中在 main 包这一处。
func toSchedulerConfig(sc config.StrategyConfig) scheduler.Config {
	mode := strategy.Adaptive
	if sc.SizingMode == "fixed" {
		mode = strategy.Fixed
	}
	return scheduler.Config{
		TickIntervalMin: time.Duration(sc.TickIntervalMinSeconds) * time.Second,
		TickIntervalMax: time.Duration(sc.TickIntervalMaxSeconds) * time.Second,
		PriceMode:       scheduler.PriceMode(sc.PriceMode),
		UpPctMin:        sc.UpPctMin,
		UpPctMax:        sc.UpPctMax,
		DownPctMin:      sc.DownPctMin,
		DownPctMax:      sc.DownPctMax,
		TickUnitPct:     sc.TickUnitPct,
		Hops:            sc.Hops,
		Sizing: strategy.SizingConfig{
			Mode:      mode,
			MinAmount: sc.MinAmount,
			MaxAmount: sc.MaxAmount,
		},
		MaxSlippageBps: sc.MaxSlippageBps,
		TradingWindows: sc.TradingWindows,
	}
}
