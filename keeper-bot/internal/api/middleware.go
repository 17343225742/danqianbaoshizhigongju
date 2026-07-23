package api

import (
	"context"
	"net/http"

	"github.com/ethereum/go-ethereum/common"

	"dts-atm-keeper/internal/api/auth"
)

// authAddressKey 是 request context 里存放"已鉴权地址"的 key 类型。用私有类型
// 而不是字符串常量,避免跟其他中间件/包不小心用同名字符串key撞车覆盖数据。
type authAddressKeyType struct{}

var authAddressKey = authAddressKeyType{}

// authenticate 从请求头取 Bearer token、校验、恢复出签名地址。requireAuth 和
// requireOwner 两个中间件共用这一段"证明请求确实带了有效登录凭证"的逻辑,
// 它们的区别只在最后一步"这个地址够不够格"的授权判断上,不重复鉴权样板。
func (s *Server) authenticate(r *http.Request) (common.Address, error) {
	tokenStr, err := auth.ExtractBearerToken(r.Header.Get("Authorization"))
	if err != nil {
		return common.Address{}, err
	}
	return s.tokens.Verify(tokenStr)
}

// requireAuth 保护"修改调控参数"这类操作:token有效且地址在允许改参数的白名单
// (owner + fundWallet + 额外授权地址)里即可。token校验通过但地址不在白名单
// (理论上不该发生——Issue只会发给白名单地址,但配置重载等场景下白名单可能变化)
// 时同样拒绝,双重保险不单纯依赖token签发时刻的白名单判断。
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, err := s.authenticate(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "登录凭证无效或已过期,请重新登录")
			return
		}
		if !s.allowlist[addr] {
			writeError(w, http.StatusForbidden, "该地址没有修改调控参数的权限")
			return
		}
		ctx := context.WithValue(r.Context(), authAddressKey, addr)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireOwner 保护"切换Keeper后台RPC连接"这类高风险操作:要求地址精确等于
// 合约owner,不接受fundWallet或额外授权地址。比 requireAuth 更严格的原因是——
// 这个操作能把真实下单交易路由到攻击者控制的RPC节点上配合三明治攻击,风险
// 显著高于改普通调控参数,所以只信任owner,即便fundWallet私钥被攻陷也动不了它。
func (s *Server) requireOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, err := s.authenticate(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "登录凭证无效或已过期,请重新登录")
			return
		}
		if addr != s.ownerAddr {
			writeError(w, http.StatusForbidden, "该操作仅限合约owner,当前登录地址无权限")
			return
		}
		ctx := context.WithValue(r.Context(), authAddressKey, addr)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// authAddressFromContext 取出中间件放进 context 的已鉴权地址,供 handler 内部
// 审计日志等场景使用。
func authAddressFromContext(ctx context.Context) (common.Address, bool) {
	addr, ok := ctx.Value(authAddressKey).(common.Address)
	return addr, ok
}
