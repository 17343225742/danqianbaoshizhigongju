package api

import (
	"errors"
	"math/big"
	"net/http"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"dts-atm-keeper/internal/api/auth"
)

// Server 持有 API 的全部依赖并组装路由。
type Server struct {
	statsSource StatsSource
	history     HistoryStore
	control     SchedulerControl
	baselines   BaselineReader
	rpcManager  RPCManager
	nonces      *auth.NonceStore
	tokens      *auth.TokenManager

	// allowlist 是允许通过 SIWE 登录、修改调控参数的地址集合。启动时由合约的
	// owner + fundWallet 组成(见 NewServer 的 authorizedAddrs 参数)。用集合
	// 而不是每次请求都现查合约:一是省掉每次鉴权的RPC往返,二是即使RPC临时
	// 抖动也不影响已登录会话的鉴权判断。owner 变更是极低频事件,重启进程刷新
	// 即可,不值得为它引入实时查询的复杂度。
	allowlist map[common.Address]bool

	// ownerAddr 是合约owner地址,单独存(不能从allowlist反推出谁是owner)——
	// 部分高风险操作(比如切换Keeper后台RPC)要求精确等于owner,不能只是
	// "在允许改参数的白名单里"这么宽松,见 requireOwner。
	ownerAddr common.Address

	// chainID 是目标链ID,Keeper后台RPC热切换时要校验新RPC返回的链ID与这个
	// 值一致,防止运维手滑填错链的RPC却通过连通性检查。
	chainID *big.Int

	clock func() time.Time
}

// NewServer 组装一个 API Server。authorizedAddrs 是允许登录/改参数的地址白名单
// (通常是 owner 和 fundWallet),为空会导致没有任何人能通过鉴权——这种情况
// 直接报错而不是放行,避免"忘了配置白名单"被误解成"允许所有人"这种危险的
// 默认行为。ownerAddr 单独传入,供 requireOwner 做更严格的精确匹配。
func NewServer(statsSource StatsSource, history HistoryStore, control SchedulerControl, baselines BaselineReader, rpcManager RPCManager, tokens *auth.TokenManager, authorizedAddrs []common.Address, ownerAddr common.Address, chainID *big.Int) (*Server, error) {
	if statsSource == nil || history == nil || control == nil || baselines == nil || rpcManager == nil || tokens == nil {
		return nil, errors.New("api: statsSource/history/control/baselines/rpcManager/tokens 都不能为空")
	}
	if len(authorizedAddrs) == 0 {
		return nil, errors.New("api: 授权地址白名单不能为空(否则没有人能修改调控参数)")
	}
	if chainID == nil {
		return nil, errors.New("api: chainID 不能为空")
	}
	allowlist := make(map[common.Address]bool, len(authorizedAddrs))
	for _, a := range authorizedAddrs {
		allowlist[a] = true
	}
	return &Server{
		statsSource: statsSource,
		history:     history,
		control:     control,
		baselines:   baselines,
		rpcManager:  rpcManager,
		nonces:      auth.NewNonceStore(),
		tokens:      tokens,
		allowlist:   allowlist,
		ownerAddr:   ownerAddr,
		chainID:     chainID,
		clock:       time.Now,
	}, nil
}

// Handler 返回组装好路由的 http.Handler。只读接口(stats/kline/executions/
// 登录流程)公开访问;PUT /api/config 走 requireAuth 中间件保护(owner或
// fundWallet均可);PUT /api/settings/keeper-rpc 走更严格的 requireOwner
// (只有精确等于owner的地址才能切换Keeper后台实际下单用的RPC连接,见
// requireOwner 注释)。
//
// 只读接口是否也该鉴权:这里选择公开。市值调控数据本身不是敏感信息,前端
// 展示大盘也不希望强制登录才能看;真正需要保护的是"修改参数"这个写操作。
// 如果以后要连查看也收敛成登录可见,在这里给只读路由也套上 requireAuth 即可。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/stats", s.handleGetStats)
	mux.HandleFunc("GET /api/executions", s.handleListExecutions)
	mux.HandleFunc("GET /api/kline", s.handleGetKline)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)

	mux.HandleFunc("GET /api/auth/nonce", s.handleGetNonce)
	mux.HandleFunc("POST /api/auth/verify", s.handleVerify)

	mux.Handle("PUT /api/config", s.requireAuth(http.HandlerFunc(s.handleUpdateConfig)))
	mux.Handle("PUT /api/settings/keeper-rpc", s.requireOwner(http.HandlerFunc(s.handleUpdateKeeperRPC)))

	return corsMiddleware(mux)
}

// corsMiddleware 允许前端跨域访问 API。
// 生产部署时建议将 * 收窄为前端的实际域名。
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
