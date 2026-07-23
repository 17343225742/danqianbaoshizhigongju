package api

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"dts-atm-keeper/internal/api/auth"
)

// maxBodyBytes 限制请求体大小,防止超大 body 打爆内存。登录/改参数的 body 都
// 很小,64KB 绰绰有余。
const maxBodyBytes = 64 * 1024

// handleGetNonce 处理 GET /api/auth/nonce:生成一次性nonce,拼成待签名消息返回。
func (s *Server) handleGetNonce(w http.ResponseWriter, r *http.Request) {
	nonce, err := s.nonces.Generate()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成登录挑战失败,请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, nonceResponse{Message: auth.BuildLoginMessage(nonce)})
}

// handleVerify 处理 POST /api/auth/verify:校验签名 -> 核销nonce -> 核对地址在
// 白名单 -> 签发会话token。
//
// 校验顺序有意为之:先做无副作用的签名验证和白名单检查,最后才核销nonce。
// 反过来"先核销再验签"的话,一次因为签名错误而失败的尝试会白白消耗掉一个
// 有效nonce,逼着用户重新拉取nonce,体验差且无谓地增加了请求往返。
func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req verifyRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式不对")
		return
	}

	sig, err := hex.DecodeString(strings.TrimPrefix(req.Signature, "0x"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "签名不是合法的十六进制")
		return
	}

	addr, err := auth.VerifySignature(req.Message, sig)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "签名验证失败")
		return
	}

	if !s.allowlist[addr] {
		writeError(w, http.StatusForbidden, "该地址没有登录权限(仅限owner或资金钱包)")
		return
	}

	nonce, err := auth.ParseLoginMessage(req.Message)
	if err != nil {
		writeError(w, http.StatusBadRequest, "登录消息格式不对")
		return
	}
	if !s.nonces.Consume(nonce) {
		writeError(w, http.StatusUnauthorized, "登录挑战无效或已过期,请重新登录")
		return
	}

	token, err := s.tokens.Issue(addr, s.clock())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发登录凭证失败,请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, verifyResponse{Token: token})
}

// handleUpdateConfig 处理 PUT /api/config(经 requireAuth 保护)。校验并热更新
// 调控参数,立即对下一次 Tick 生效。
func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var dto configDTO
	if err := decodeJSONBody(w, r, &dto); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式不对")
		return
	}
	cfg, err := dto.toConfig()
	if err != nil {
		// 参数校验失败的具体原因(哪个字段不合法)对老大调整参数有用,原样返回。
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.control.UpdateConfig(cfg)
	writeJSON(w, http.StatusOK, newConfigDTO(s.control.GetConfig()))
}

// handleUpdateKeeperRPC 处理 PUT /api/settings/keeper-rpc(经 requireOwner 保护)。
// 热切换 Keeper 后台实际下单用的RPC连接:新连接必须先通过连通性+链ID校验才真正
// 替换,失败则保留旧连接不受影响。切换是纯内存态、不持久化——重启后回退到 .env
// 的默认值,这一点在响应的 Note 字段里说清楚,不让老大误以为点了就永久生效。
func (s *Server) handleUpdateKeeperRPC(w http.ResponseWriter, r *http.Request) {
	var req updateKeeperRPCRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式不对")
		return
	}
	if req.RpcURL == "" {
		writeError(w, http.StatusBadRequest, "rpcUrl 不能为空")
		return
	}

	if err := s.rpcManager.Reconnect(r.Context(), req.RpcURL, s.chainID); err != nil {
		// 具体失败原因(连不上/链ID不对)对老大排查有用,原样返回。
		writeError(w, http.StatusBadGateway, "切换RPC失败: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, updateKeeperRPCResponse{
		RpcURL:    req.RpcURL,
		Connected: true,
		Persisted: false,
		Note:      "已切换当前运行的RPC连接。此设置不持久化,重启Keeper后会回退到环境变量BSC_RPC_URL的值,如需长期生效请同步更新.env文件。",
	})
}

// decodeJSONBody 限制body大小并拒绝未知字段(DisallowUnknownFields)——老大改
// 参数是低频关键操作,请求体里出现拼错的字段名应该明确报错,而不是静默忽略
// 导致"我明明改了某个参数怎么没生效"这类难排查的问题。
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
