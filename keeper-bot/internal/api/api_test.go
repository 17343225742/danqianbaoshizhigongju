package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/api/auth"
	"dts-atm-keeper/internal/chain"
	"dts-atm-keeper/internal/scheduler"
	"dts-atm-keeper/internal/stats"
	"dts-atm-keeper/internal/strategy"
)

// ---- 测试用假实现 ----

type fakeStatsSource struct {
	stats    *chain.Stats
	statsErr error
	owner    common.Address
	ownerErr error
}

func (f *fakeStatsSource) GetStats(_ context.Context) (*chain.Stats, error) {
	if f.statsErr != nil {
		return nil, f.statsErr
	}
	return f.stats, nil
}

func (f *fakeStatsSource) Owner(_ context.Context) (common.Address, error) {
	if f.ownerErr != nil {
		return common.Address{}, f.ownerErr
	}
	return f.owner, nil
}

type fakeHistory struct {
	executions    []stats.ExecutionRecord
	executionsErr error
	candles       []stats.Candle
	klineErr      error
	lastLimit     int
	lastOffset    int
	lastPeriod    time.Duration
}

func (f *fakeHistory) ListExecutions(_ context.Context, limit, offset int) ([]stats.ExecutionRecord, error) {
	f.lastLimit, f.lastOffset = limit, offset
	if f.executionsErr != nil {
		return nil, f.executionsErr
	}
	return f.executions, nil
}

func (f *fakeHistory) GetKline(_ context.Context, period time.Duration, _, _ time.Time) ([]stats.Candle, error) {
	f.lastPeriod = period
	if f.klineErr != nil {
		return nil, f.klineErr
	}
	return f.candles, nil
}

type fakeControl struct {
	cfg     scheduler.Config
	updated *scheduler.Config
}

func (f *fakeControl) GetConfig() scheduler.Config {
	if f.updated != nil {
		return *f.updated
	}
	return f.cfg
}

func (f *fakeControl) UpdateConfig(cfg scheduler.Config) {
	f.updated = &cfg
}

// ---- 通用测试装置 ----

func defaultConfig() scheduler.Config {
	return scheduler.Config{
		TickIntervalMin: time.Minute,
		TickIntervalMax: 30 * time.Minute,
		PriceMode:       scheduler.PriceModeAtmUsdt,
		UpPctMin:        decimal.RequireFromString("0.045"),
		UpPctMax:        decimal.RequireFromString("0.055"),
		DownPctMin:      decimal.RequireFromString("0.045"),
		DownPctMax:      decimal.RequireFromString("0.055"),
		TickUnitPct:     decimal.RequireFromString("0.005"),
		Hops:            2,
		Sizing:          strategy.SizingConfig{Mode: strategy.Adaptive, MinAmount: decimal.RequireFromString("100"), MaxAmount: decimal.RequireFromString("1000")},
		MaxSlippageBps:  300,
	}
}

// fakeBaselineReader / fakeRPCManager 是 BaselineReader / RPCManager 的假实现,
// 供 NewServer 组装用。默认 anchorOK=false(进程刚起、还没有当天基准价的常见
// 状态),需要验证基准价展示的测试再单独设置 anchor。
type fakeBaselineReader struct {
	anchor   scheduler.DailyAnchor
	anchorOK bool
	err      error
}

func (f *fakeBaselineReader) GetTodayBaseline(_ context.Context) (scheduler.DailyAnchor, bool, error) {
	if f.err != nil {
		return scheduler.DailyAnchor{}, false, f.err
	}
	return f.anchor, f.anchorOK, nil
}

type fakeRPCManager struct {
	lastURL string
	err     error
}

func (f *fakeRPCManager) Reconnect(_ context.Context, rpcURL string, _ *big.Int) error {
	f.lastURL = rpcURL
	return f.err
}

// errNewRPCUnreachable 模拟 Reconnect 连不上新节点时返回的错误,
// 供 TestHandleUpdateKeeperRPC_ReconnectFailsReturns502 用。
var errNewRPCUnreachable = errors.New("dial tcp: connection refused")

func fakeStats() *chain.Stats {
	return &chain.Stats{
		TotalAtmSpentBuying:      big.NewInt(1000),
		TotalDtsBoughtFromBuy:    big.NewInt(2000),
		TotalDtsSpentSelling:     big.NewInt(3000),
		TotalAtmReceivedFromSell: big.NewInt(1500),
		BuyExecutionCount:        big.NewInt(5),
		SellExecutionCount:       big.NewInt(3),
		TotalGasCostWei:          big.NewInt(700),
		CurrentDtsPriceInAtm:     big.NewInt(100),
		CurrentAtmPriceInUsdt:    big.NewInt(2),
		LastExecutionTimestamp:   big.NewInt(1700000000),
		IsPaused:                 false,
		FundWallet:               common.HexToAddress("0xfund"),
	}
}

// testDeps 打包 testServer 返回的全部依赖,包括授权私钥本身——登录流程测试
// 需要用这把私钥真的签一条消息,不是只知道对应的地址。
type testDeps struct {
	statsSource    *fakeStatsSource
	history        *fakeHistory
	control        *fakeControl
	baselines      *fakeBaselineReader
	rpcManager     *fakeRPCManager
	tokens         *auth.TokenManager
	authorizedKey  *ecdsa.PrivateKey
	authorizedAddr common.Address
	ownerKey       *ecdsa.PrivateKey
	ownerAddr      common.Address
}

// testServer 组装一个带真实 TokenManager 的 Server,授权白名单里放一把测试私钥
// 对应的地址,返回 server + 全部依赖,方便测试既能走只读接口也能走完整登录流程。
func testServer(t *testing.T) (*Server, *testDeps) {
	t.Helper()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	authorizedAddr := crypto.PubkeyToAddress(key.PublicKey)

	// owner 单独一把私钥/地址,和 authorizedAddr(相当于fundWallet角色)区分开——
	// requireOwner 保护的接口只认 owner,requireAuth 保护的接口两者都认,分开
	// 才能测出这个权限差异。
	ownerKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成owner私钥失败: %v", err)
	}
	ownerAddr := crypto.PubkeyToAddress(ownerKey.PublicKey)

	statsSource := &fakeStatsSource{stats: fakeStats(), owner: ownerAddr}
	history := &fakeHistory{}
	control := &fakeControl{cfg: defaultConfig()}
	baselines := &fakeBaselineReader{}
	rpcManager := &fakeRPCManager{}

	tokens, err := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}

	// 白名单里同时放 authorizedAddr 和 ownerAddr:两者都能改普通参数(requireAuth),
	// 但只有 ownerAddr 能过 requireOwner。
	server, err := NewServer(statsSource, history, control, baselines, rpcManager, tokens, []common.Address{authorizedAddr, ownerAddr}, ownerAddr, big.NewInt(56))
	if err != nil {
		t.Fatalf("NewServer失败: %v", err)
	}
	return server, &testDeps{
		statsSource: statsSource, history: history, control: control,
		baselines: baselines, rpcManager: rpcManager, tokens: tokens,
		authorizedKey: key, authorizedAddr: authorizedAddr,
		ownerKey: ownerKey, ownerAddr: ownerAddr,
	}
}

// ---- NewServer 校验 ----

func TestNewServer_RejectsNilDeps(t *testing.T) {
	tokens, _ := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"))
	addrs := []common.Address{common.HexToAddress("0x01")}
	if _, err := NewServer(nil, &fakeHistory{}, &fakeControl{}, &fakeBaselineReader{}, &fakeRPCManager{}, tokens, addrs, common.HexToAddress("0x01"), big.NewInt(56)); err == nil {
		t.Fatal("statsSource为nil应该报错")
	}
}

func TestNewServer_RejectsEmptyAllowlist(t *testing.T) {
	tokens, _ := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"))
	if _, err := NewServer(&fakeStatsSource{}, &fakeHistory{}, &fakeControl{}, &fakeBaselineReader{}, &fakeRPCManager{}, tokens, nil, common.HexToAddress("0x01"), big.NewInt(56)); err == nil {
		t.Fatal("空白名单应该报错(否则没人能改参数)")
	}
}

// ---- 只读接口 ----

func TestHandleGetStats_HappyPath(t *testing.T) {
	server, deps := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/stats", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var resp statsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp.TotalAtmSpentBuying != "1000" {
		t.Errorf("TotalAtmSpentBuying = %s, want 1000", resp.TotalAtmSpentBuying)
	}
	if resp.Owner != deps.ownerAddr.Hex() {
		t.Errorf("Owner = %s, want %s", resp.Owner, deps.ownerAddr.Hex())
	}
	// 默认 fakeBaselineReader.anchorOK=false(进程刚起还没当天基准价的常见状态),
	// 前端要能据此展示"计算中"而不是把空值当真实基准价。
	if resp.TodayBaselineAvailable {
		t.Errorf("默认无当天锚点时 TodayBaselineAvailable 应为 false")
	}
	if resp.PriceMode != "atm_usdt" {
		t.Errorf("PriceMode = %s, want atm_usdt", resp.PriceMode)
	}
}

// TestHandleGetStats_WithBaseline 覆盖有当天基准锚点时,基准价字段被正确带出。
func TestHandleGetStats_WithBaseline(t *testing.T) {
	server, deps := testServer(t)
	deps.baselines.anchorOK = true
	deps.baselines.anchor = scheduler.DailyAnchor{
		DtsInAtm:  decimal.RequireFromString("0.68"),
		AtmInUsdt: decimal.RequireFromString("0.024"),
		UpPct:     decimal.RequireFromString("0.05"),
		DownPct:   decimal.RequireFromString("0.045"),
	}
	rec := doRequest(t, server, http.MethodGet, "/api/stats", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rec.Code)
	}
	var resp statsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !resp.TodayBaselineAvailable {
		t.Fatal("有当天锚点时 TodayBaselineAvailable 应为 true")
	}
	if resp.TodayBaselineAtmInUsdt != "0.024" || resp.TodayUpPct != "0.05" {
		t.Errorf("基准价字段不对: atmInUsdt=%s upPct=%s", resp.TodayBaselineAtmInUsdt, resp.TodayUpPct)
	}
}

func TestHandleGetStats_StatsError(t *testing.T) {
	server, deps := testServer(t)
	deps.statsSource.statsErr = errors.New("rpc炸了")
	rec := doRequest(t, server, http.MethodGet, "/api/stats", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d, want 503", rec.Code)
	}
}

func TestHandleGetStats_OwnerError(t *testing.T) {
	server, deps := testServer(t)
	deps.statsSource.ownerErr = errors.New("owner查询失败")
	rec := doRequest(t, server, http.MethodGet, "/api/stats", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d, want 503", rec.Code)
	}
}

func TestHandleListExecutions_HappyPath(t *testing.T) {
	server, deps := testServer(t)
	history := deps.history
	history.executions = []stats.ExecutionRecord{
		{ID: 1, Side: "buy", TxHash: "0xaa", BlockNumber: 10, Caller: "0xbb",
			AmountIn: big.NewInt(100), AmountOut: big.NewInt(200), GasCostWei: big.NewInt(3), ActualGasCostWei: big.NewInt(4),
			ExecutedAt: time.Unix(1700000000, 0), RecordedAt: time.Unix(1700000001, 0)},
	}
	rec := doRequest(t, server, http.MethodGet, "/api/executions?limit=10&offset=5", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rec.Code)
	}
	if history.lastLimit != 10 || history.lastOffset != 5 {
		t.Errorf("limit/offset 透传不对: limit=%d offset=%d", history.lastLimit, history.lastOffset)
	}
	var resp []executionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp) != 1 || resp[0].AmountIn != "100" {
		t.Errorf("响应不对: %+v", resp)
	}
}

func TestHandleListExecutions_DefaultLimit(t *testing.T) {
	server, deps := testServer(t)
	doRequest(t, server, http.MethodGet, "/api/executions", "", nil)
	if deps.history.lastLimit != defaultExecutionsLimit {
		t.Errorf("默认limit = %d, want %d", deps.history.lastLimit, defaultExecutionsLimit)
	}
}

func TestHandleListExecutions_RejectsBadLimit(t *testing.T) {
	server, _ := testServer(t)
	for _, q := range []string{"?limit=0", "?limit=99999", "?limit=abc", "?offset=-1"} {
		rec := doRequest(t, server, http.MethodGet, "/api/executions"+q, "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s 应该返回400,实际%d", q, rec.Code)
		}
	}
}

func TestHandleListExecutions_QueryError(t *testing.T) {
	server, deps := testServer(t)
	deps.history.executionsErr = errors.New("db炸了")
	rec := doRequest(t, server, http.MethodGet, "/api/executions", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d, want 503", rec.Code)
	}
}

func TestHandleGetKline_HappyPath(t *testing.T) {
	server, deps := testServer(t)
	history := deps.history
	history.candles = []stats.Candle{
		{Timestamp: time.Unix(0, 0), Open: decimal.RequireFromString("100"), High: decimal.RequireFromString("110"), Low: decimal.RequireFromString("90"), Close: decimal.RequireFromString("105")},
	}
	rec := doRequest(t, server, http.MethodGet, "/api/kline?period=15m&from=0&to=86400", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if history.lastPeriod != 15*time.Minute {
		t.Errorf("period 透传不对: %v", history.lastPeriod)
	}
	var resp []candleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp) != 1 || resp[0].Open != "100" || resp[0].High != "110" {
		t.Errorf("响应不对: %+v", resp)
	}
}

func TestHandleGetKline_RejectsBadPeriod(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/kline?period=7m", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法period应该返回400,实际%d", rec.Code)
	}
}

func TestHandleGetKline_RejectsInvertedRange(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/kline?from=86400&to=0", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("to早于from应该返回400,实际%d", rec.Code)
	}
}

func TestHandleGetKline_RejectsTooWideRange(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/kline?from=0&to=99999999999", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("超宽时间跨度应该返回400,实际%d", rec.Code)
	}
}

func TestHandleGetKline_RejectsBadToParam(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/kline?to=abc", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法to参数应该返回400,实际%d", rec.Code)
	}
}

func TestHandleGetKline_RejectsBadFromParam(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/kline?from=abc", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法from参数应该返回400,实际%d", rec.Code)
	}
}

func TestHandleGetKline_QueryError(t *testing.T) {
	server, deps := testServer(t)
	deps.history.klineErr = errors.New("kline查询失败")
	rec := doRequest(t, server, http.MethodGet, "/api/kline", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d, want 503", rec.Code)
	}
}

func TestHandleGetConfig_HappyPath(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/config", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rec.Code)
	}
	var resp configDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp.TickIntervalMinSeconds != 60 || resp.TickIntervalMaxSeconds != 1800 || resp.SizingMode != "adaptive" || resp.PriceMode != "atm_usdt" {
		t.Errorf("config响应不对: %+v", resp)
	}
}

// ---- doRequest helper ----

func doRequest(t *testing.T, server *Server, method, target, token string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	return rec
}
