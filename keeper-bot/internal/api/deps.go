package api

import (
	"context"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/scheduler"
	"dts-atm-keeper/internal/stats"
)

// StatsSource 是 API 依赖的合约状态查询能力,是 *chain.Executor 的方法子集。
// 单独声明这个接口是为了单测时不需要真实链交互。
type StatsSource interface {
	GetStats(ctx context.Context) (*chain.Stats, error)
	Owner(ctx context.Context) (common.Address, error)
}

// HistoryStore 是 API 依赖的历史数据查询能力,是 *stats.Store 的方法子集。
type HistoryStore interface {
	ListExecutions(ctx context.Context, limit, offset int) ([]stats.ExecutionRecord, error)
	GetKline(ctx context.Context, period time.Duration, from, to time.Time) ([]stats.Candle, error)
}

// SchedulerControl 是 API 依赖的调控参数读写能力,是 *scheduler.Scheduler 的
// 方法子集。参数修改接口(PUT /api/config)必须经过 SIWE 鉴权后才能调用。
type SchedulerControl interface {
	GetConfig() scheduler.Config
	UpdateConfig(cfg scheduler.Config)
}

// BaselineReader 供只读接口展示"当天AVE划线基准价",是 *scheduler.Scheduler
// 的方法子集,与调控主流程解耦——统计展示不应该依赖能修改参数的那部分能力。
type BaselineReader interface {
	GetTodayBaseline(ctx context.Context) (scheduler.DailyAnchor, bool, error)
}

// RPCManager 是 API 依赖的 Keeper 后台RPC热切换能力,是 *chain.Executor 的方法
// 子集。这个操作风险等级高于普通调参数(见 requireOwner),单独声明接口方便
// 单测注入假实现,不需要真实拨号网络。
type RPCManager interface {
	Reconnect(ctx context.Context, rpcURL string, expectedChainID *big.Int) error
}
