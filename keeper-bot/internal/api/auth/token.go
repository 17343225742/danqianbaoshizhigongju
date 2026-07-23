package auth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/golang-jwt/jwt/v5"
)

// sessionTTL 是登录成功后签发的会话token有效期。定得比 nonceTTL 长很多——nonce
// 只覆盖"签名操作"的瞬时窗口,而会话token要覆盖老大"登录后连续查看统计、调整
// 几轮参数"的一整段操作时间。
const sessionTTL = 12 * time.Hour

// jwtIssuer 标识token签发方,jwt.Validation时校验,防止别的服务用同一把密钥
// 签的token被误认成本系统的合法会话。
const jwtIssuer = "dts-atm-keeper"

// TokenManager 用一把对称密钥(HMAC-SHA256)签发和校验会话JWT。选HMAC而不是
// RS256:token只在本 Keeper 进程内签发和校验,不需要把公钥分发给第三方验证,
// 对称密钥的运维最简单。密钥经环境变量注入(见 config),不硬编码。
type TokenManager struct {
	secret []byte
}

// NewTokenManager 用给定的HMAC密钥创建 TokenManager。secret 太短会显著降低
// 暴力破解成本,这里强制至少32字节,不合规直接报错而不是静默接受一个弱密钥。
func NewTokenManager(secret []byte) (*TokenManager, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("auth: JWT密钥至少需要32字节,当前只有%d字节", len(secret))
	}
	return &TokenManager{secret: secret}, nil
}

// Issue 为已经通过SIWE验证的地址签发一个会话token。
func (m *TokenManager) Issue(address common.Address, now time.Time) (string, error) {
	claims := jwt.RegisteredClaims{
		Issuer:    jwtIssuer,
		Subject:   address.Hex(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(sessionTTL)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("auth: 签发token失败: %w", err)
	}
	return signed, nil
}

// Verify 校验会话token的签名/签发方/有效期,通过则返回token里的地址(即当初
// 登录成功的那个 owner/fundWallet 地址)。
func (m *TokenManager) Verify(tokenString string) (common.Address, error) {
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		// 显式锁定签名算法必须是HMAC,拒绝掉"alg: none"和把公钥当HMAC密钥用的
		// RS256->HS256 经典降级攻击——不能只信任token头部自称的alg。
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("auth: 非预期的签名算法: %v", t.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithIssuer(jwtIssuer), jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return common.Address{}, fmt.Errorf("auth: 校验token失败: %w", err)
	}
	if !token.Valid {
		return common.Address{}, errors.New("auth: token无效")
	}
	if claims.Subject == "" || !common.IsHexAddress(claims.Subject) {
		return common.Address{}, errors.New("auth: token里的地址格式非法")
	}
	return common.HexToAddress(claims.Subject), nil
}

// ExtractBearerToken 从 HTTP Authorization 头("Bearer <token>")里取出token字符串。
func ExtractBearerToken(authHeader string) (string, error) {
	const prefix = "Bearer "
	if !strings.HasPrefix(authHeader, prefix) {
		return "", errors.New("auth: Authorization头缺少Bearer前缀")
	}
	tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, prefix))
	if tokenStr == "" {
		return "", errors.New("auth: Authorization头里没有token")
	}
	return tokenStr, nil
}
