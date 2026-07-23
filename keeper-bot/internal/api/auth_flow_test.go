package api

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"

	"dts-atm-keeper/internal/api/auth"
)

// signMessage 用私钥对登录消息做 EIP-191(personal_sign)签名,返回前端会发过来
// 的 "0x" 开头十六进制字符串。crypto.Sign 签出的 V 是 0/1,VerifySignature 两种
// 写法都接受,这里保持原样不做归一化。
func signMessage(t *testing.T, key *ecdsa.PrivateKey, message string) string {
	t.Helper()
	hash := accounts.TextHash([]byte(message))
	sig, err := crypto.Sign(hash, key)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	return "0x" + hex.EncodeToString(sig)
}

// login 走完整的 SIWE 登录流程(拉nonce -> 签名 -> verify),返回会话token,给
// 需要"已登录状态"的测试复用。
func login(t *testing.T, server *Server, deps *testDeps) string {
	t.Helper()
	rec := doRequest(t, server, http.MethodGet, "/api/auth/nonce", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("拉取nonce失败: 状态码=%d, body=%s", rec.Code, rec.Body.String())
	}
	var nr nonceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nr); err != nil {
		t.Fatalf("解析nonce响应失败: %v", err)
	}

	return loginWithKey(t, server, deps.authorizedKey)
}

// loginAsOwner 用 owner 私钥走登录流程,返回 owner 的会话token,供 requireOwner
// 保护的接口测试用。
func loginAsOwner(t *testing.T, server *Server, deps *testDeps) string {
	t.Helper()
	return loginWithKey(t, server, deps.ownerKey)
}

// loginWithKey 用指定私钥走完整 SIWE 登录流程,返回会话token。
func loginWithKey(t *testing.T, server *Server, key *ecdsa.PrivateKey) string {
	t.Helper()
	rec := doRequest(t, server, http.MethodGet, "/api/auth/nonce", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("拉取nonce失败: 状态码=%d, body=%s", rec.Code, rec.Body.String())
	}
	var nr nonceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nr); err != nil {
		t.Fatalf("解析nonce响应失败: %v", err)
	}

	sig := signMessage(t, key, nr.Message)
	body := mustMarshal(t, verifyRequest{Message: nr.Message, Signature: sig})
	rec = doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify失败: 状态码=%d, body=%s", rec.Code, rec.Body.String())
	}
	var vr verifyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &vr); err != nil {
		t.Fatalf("解析verify响应失败: %v", err)
	}
	if vr.Token == "" {
		t.Fatal("verify成功但没返回token")
	}
	return vr.Token
}

// ---- PUT /api/settings/keeper-rpc(requireOwner保护)----

func TestHandleUpdateKeeperRPC_OwnerSucceeds(t *testing.T) {
	server, deps := testServer(t)
	token := loginAsOwner(t, server, deps)

	body := mustMarshal(t, updateKeeperRPCRequest{RpcURL: "https://new-rpc.example.com"})
	rec := doRequest(t, server, http.MethodPut, "/api/settings/keeper-rpc", token, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner切换RPC应该成功,状态码=%d, body=%s", rec.Code, rec.Body.String())
	}
	if deps.rpcManager.lastURL != "https://new-rpc.example.com" {
		t.Errorf("Reconnect收到的URL = %q, want new-rpc", deps.rpcManager.lastURL)
	}
	var resp updateKeeperRPCResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	// 切换是纯内存态,响应必须诚实标注不持久化,不能让老大以为点了就永久生效。
	if resp.Persisted {
		t.Error("RPC切换不应该标注为已持久化")
	}
	if !resp.Connected {
		t.Error("成功切换后 Connected 应为 true")
	}
}

func TestHandleUpdateKeeperRPC_FundWalletForbidden(t *testing.T) {
	// authorizedKey 是 fundWallet 角色:在允许改普通参数的白名单里,但不是owner。
	// 它能过 requireAuth(改参数),但必须被 requireOwner(改RPC)挡住——这正是
	// 这个更严格权限层的意义所在。
	server, deps := testServer(t)
	token := login(t, server, deps) // 用 authorizedKey 登录

	body := mustMarshal(t, updateKeeperRPCRequest{RpcURL: "https://evil-rpc.example.com"})
	rec := doRequest(t, server, http.MethodPut, "/api/settings/keeper-rpc", token, body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非owner切换RPC应该返回403,实际%d", rec.Code)
	}
	if deps.rpcManager.lastURL != "" {
		t.Errorf("被拒绝的请求不应该真的调用Reconnect,实际收到URL=%q", deps.rpcManager.lastURL)
	}
}

func TestHandleUpdateKeeperRPC_NoTokenUnauthorized(t *testing.T) {
	server, _ := testServer(t)
	body := mustMarshal(t, updateKeeperRPCRequest{RpcURL: "https://x.example.com"})
	rec := doRequest(t, server, http.MethodPut, "/api/settings/keeper-rpc", "", body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无token切换RPC应该返回401,实际%d", rec.Code)
	}
}

func TestHandleUpdateKeeperRPC_EmptyURLRejected(t *testing.T) {
	server, deps := testServer(t)
	token := loginAsOwner(t, server, deps)
	body := mustMarshal(t, updateKeeperRPCRequest{RpcURL: ""})
	rec := doRequest(t, server, http.MethodPut, "/api/settings/keeper-rpc", token, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空rpcUrl应该返回400,实际%d", rec.Code)
	}
}

func TestHandleUpdateKeeperRPC_ReconnectFailsReturns502(t *testing.T) {
	server, deps := testServer(t)
	deps.rpcManager.err = errNewRPCUnreachable
	token := loginAsOwner(t, server, deps)
	body := mustMarshal(t, updateKeeperRPCRequest{RpcURL: "https://unreachable.example.com"})
	rec := doRequest(t, server, http.MethodPut, "/api/settings/keeper-rpc", token, body)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("Reconnect失败应该返回502,实际%d", rec.Code)
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	return b
}

// validConfigBody 生成一份合法的改参数请求体,把 tickInterval 改成一个可观测的
// 值,方便断言更新是否真的落到了 control 上。
func validConfigBody(t *testing.T) []byte {
	t.Helper()
	dto := newConfigDTO(defaultConfig())
	dto.TickIntervalMinSeconds = 120
	dto.TickIntervalMaxSeconds = 120
	return mustMarshal(t, dto)
}

// ---- 完整登录 + 改参数 打通 ----

func TestAuthFlow_FullLoginAndUpdateConfig(t *testing.T) {
	server, deps := testServer(t)
	token := login(t, server, deps)

	rec := doRequest(t, server, http.MethodPut, "/api/config", token, validConfigBody(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("带合法token改参数失败: 状态码=%d, body=%s", rec.Code, rec.Body.String())
	}
	if deps.control.updated == nil {
		t.Fatal("改参数返回200但 control 没收到更新")
	}
	if deps.control.updated.TickIntervalMin != 120*time.Second {
		t.Errorf("TickIntervalMin = %v, want 120s", deps.control.updated.TickIntervalMin)
	}
	// 响应体应回显更新后的配置。
	var resp configDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp.TickIntervalMinSeconds != 120 {
		t.Errorf("响应里 TickIntervalMinSeconds = %d, want 120", resp.TickIntervalMinSeconds)
	}
}

// ---- GET /api/auth/nonce ----

func TestHandleGetNonce_ReturnsPrefixedMessage(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodGet, "/api/auth/nonce", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rec.Code)
	}
	var nr nonceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nr); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if _, err := auth.ParseLoginMessage(nr.Message); err != nil {
		t.Errorf("nonce消息格式不对,ParseLoginMessage失败: %v", err)
	}
}

// ---- POST /api/auth/verify 各失败分支 ----

func TestHandleVerify_RejectsBadJSON(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodPost, "/api/auth/verify", "", []byte("{不是json"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400", rec.Code)
	}
}

func TestHandleVerify_RejectsBadHexSignature(t *testing.T) {
	server, _ := testServer(t)
	body := mustMarshal(t, verifyRequest{Message: "任意消息", Signature: "0xZZ非法十六进制"})
	rec := doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400", rec.Code)
	}
}

func TestHandleVerify_RejectsBadSignature(t *testing.T) {
	server, _ := testServer(t)
	// 合法十六进制但长度不对(不是65字节),VerifySignature 应报错 -> 401。
	body := mustMarshal(t, verifyRequest{Message: "任意消息", Signature: "0xabcd"})
	rec := doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, want 401", rec.Code)
	}
}

func TestHandleVerify_RejectsUnauthorizedAddress(t *testing.T) {
	server, _ := testServer(t)
	// 用一把不在白名单里的私钥签一条格式正确的登录消息:签名本身有效、能恢复出
	// 地址,但地址不在白名单 -> 403。
	outsiderKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成私钥失败: %v", err)
	}
	// 先拉一个真实nonce,保证走到白名单检查前的步骤都能过。
	rec := doRequest(t, server, http.MethodGet, "/api/auth/nonce", "", nil)
	var nr nonceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nr); err != nil {
		t.Fatalf("解析nonce失败: %v", err)
	}
	sig := signMessage(t, outsiderKey, nr.Message)
	body := mustMarshal(t, verifyRequest{Message: nr.Message, Signature: sig})
	rec = doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d, want 403", rec.Code)
	}
}

func TestHandleVerify_RejectsMalformedLoginMessage(t *testing.T) {
	server, deps := testServer(t)
	// 用授权私钥签一条"前缀不对"的消息:签名有效、地址在白名单,但消息不是
	// 合法的登录消息格式 -> ParseLoginMessage 失败 -> 400。
	badMessage := "这不是登录消息前缀"
	sig := signMessage(t, deps.authorizedKey, badMessage)
	body := mustMarshal(t, verifyRequest{Message: badMessage, Signature: sig})
	rec := doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleVerify_RejectsUnknownNonce(t *testing.T) {
	server, deps := testServer(t)
	// 自己构造一条格式合法但 nonce 从没在 store 里生成过的登录消息:签名有效、
	// 地址在白名单、消息格式正确,但 Consume 找不到这个nonce -> 401。
	msg := auth.BuildLoginMessage("deadbeefdeadbeefdeadbeefdeadbeef")
	sig := signMessage(t, deps.authorizedKey, msg)
	body := mustMarshal(t, verifyRequest{Message: msg, Signature: sig})
	rec := doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, want 401, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleVerify_RejectsReplayedNonce(t *testing.T) {
	server, deps := testServer(t)
	// 第一次登录成功会核销 nonce;拿同一条消息+签名再登录一次,nonce 已被消费 -> 401。
	rec := doRequest(t, server, http.MethodGet, "/api/auth/nonce", "", nil)
	var nr nonceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nr); err != nil {
		t.Fatalf("解析nonce失败: %v", err)
	}
	sig := signMessage(t, deps.authorizedKey, nr.Message)
	body := mustMarshal(t, verifyRequest{Message: nr.Message, Signature: sig})

	rec = doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("首次登录应成功,状态码=%d", rec.Code)
	}
	rec = doRequest(t, server, http.MethodPost, "/api/auth/verify", "", body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("重放登录应返回401,实际=%d", rec.Code)
	}
}

// ---- requireAuth 中间件各分支 ----

func TestRequireAuth_RejectsMissingToken(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodPut, "/api/config", "", validConfigBody(t))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无token改参数应返回401,实际=%d", rec.Code)
	}
}

func TestRequireAuth_RejectsInvalidToken(t *testing.T) {
	server, _ := testServer(t)
	rec := doRequest(t, server, http.MethodPut, "/api/config", "这不是一个合法的jwt", validConfigBody(t))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("非法token改参数应返回401,实际=%d", rec.Code)
	}
}

func TestRequireAuth_RejectsTokenNotInAllowlist(t *testing.T) {
	server, deps := testServer(t)
	// 用 TokenManager 给一个不在白名单的地址签发一个"签名合法"的token:Verify
	// 能通过,但 allowlist 检查拦下 -> 403。覆盖"token签发后白名单发生变化"的
	// 双重保险分支。
	outsiderKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成私钥失败: %v", err)
	}
	outsiderAddr := crypto.PubkeyToAddress(outsiderKey.PublicKey)
	token, err := deps.tokens.Issue(outsiderAddr, time.Now())
	if err != nil {
		t.Fatalf("签发token失败: %v", err)
	}
	rec := doRequest(t, server, http.MethodPut, "/api/config", token, validConfigBody(t))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("白名单外地址的token应返回403,实际=%d", rec.Code)
	}
}

// ---- handleUpdateConfig 各分支(已带合法token) ----

func TestHandleUpdateConfig_RejectsBadJSON(t *testing.T) {
	server, deps := testServer(t)
	token := login(t, server, deps)
	rec := doRequest(t, server, http.MethodPut, "/api/config", token, []byte("{坏json"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法JSON应返回400,实际=%d", rec.Code)
	}
	if deps.control.updated != nil {
		t.Error("校验失败时不应更新 control")
	}
}

func TestHandleUpdateConfig_RejectsInvalidConfig(t *testing.T) {
	server, deps := testServer(t)
	token := login(t, server, deps)
	// 合法JSON但 sizingMode 非法,toConfig 校验应拒绝 -> 400。
	dto := newConfigDTO(defaultConfig())
	dto.SizingMode = "乱填的模式"
	rec := doRequest(t, server, http.MethodPut, "/api/config", token, mustMarshal(t, dto))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法参数应返回400,实际=%d, body=%s", rec.Code, rec.Body.String())
	}
	if deps.control.updated != nil {
		t.Error("校验失败时不应更新 control")
	}
}
