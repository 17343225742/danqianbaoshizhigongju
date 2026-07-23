// Package auth 实现"用钱包签名登录"(SIWE, Sign-In with Ethereum 的简化版):
// 前端用 MetaMask 对一条约定格式的消息签名,后端验证签名恢复出地址、核对这个
// 地址是否是合约 owner 或 fundWallet,通过后发一个短期 JWT 会话token。
//
// 选择"简化版SIWE"而不是完整 EIP-4361:这个系统只有老大一个人用,不需要
// nonce注册、多链domain校验这些面向多用户/多dapp场景的完整规范,核心安全
// 需求就是"证明这次请求确实来自私钥持有人,而不是任何知道API地址的人都能
// 改调控参数"——一条包含随机nonce+过期时间的签名消息就足够。
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// nonceTTL 是登录消息里nonce的有效期。这个窗口只需要覆盖"前端拿到消息到用户
// 在钱包里点确认签名"的正常操作时间,定得太长会增大登录消息被截获重放的窗口
// (虽然重放也只能拿到一个新的会话token,不能凭空转走资产,但仍然不是零风险,
// 没必要给攻击者更宽松的时间窗口)。
const nonceTTL = 5 * time.Minute

// LoginMessagePrefix 是签名消息的固定前缀,让用户在钱包弹窗里能看出"我在登录
// 什么东西",不是签一条看不懂的裸随机数(那样容易被钓鱼诱导签署无关内容)。
const LoginMessagePrefix = "DTS-ATM Keeper 登录验证\n\nNonce: "

// NonceStore 管理"发出去的登录nonce"的生命周期:生成、一次性核销、按TTL过期。
// 用互斥锁保护的内存map实现——老大一个人用,登录频率极低,不需要持久化或者
// 分布式存储,进程重启后旧nonce失效也完全可以接受(反正还没登录成功)。
type NonceStore struct {
	mu     sync.Mutex
	nonces map[string]time.Time // nonce -> 过期时间
}

// NewNonceStore 创建一个空的 NonceStore。
func NewNonceStore() *NonceStore {
	return &NonceStore{nonces: map[string]time.Time{}}
}

// Generate 生成一个新的随机nonce并记录其过期时间,返回给前端拼进登录消息里。
func (s *NonceStore) Generate() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: 生成随机nonce失败: %w", err)
	}
	nonce := hex.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.evictExpiredLocked()
	s.nonces[nonce] = time.Now().Add(nonceTTL)
	return nonce, nil
}

// Consume 核销一个nonce:必须存在且未过期,核销后立即从store里删除,防止同一个
// 签名消息被重放用来再登录一次。返回 false 表示这个nonce不存在/已经用过/已过期。
func (s *NonceStore) Consume(nonce string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry, ok := s.nonces[nonce]
	delete(s.nonces, nonce) // 不管有效与否,只要出现过就立即删除,不能被用第二次
	if !ok {
		return false
	}
	return time.Now().Before(expiry)
}

// evictExpiredLocked 清理已过期的nonce,避免长期运行的进程里这个map无限增长。
// 调用方必须已持有 s.mu。
func (s *NonceStore) evictExpiredLocked() {
	now := time.Now()
	for n, expiry := range s.nonces {
		if now.After(expiry) {
			delete(s.nonces, n)
		}
	}
}

// BuildLoginMessage 拼出前端要拿去给钱包签名的完整消息文本。
func BuildLoginMessage(nonce string) string {
	return LoginMessagePrefix + nonce
}

// VerifySignature 验证 message 的 EIP-191(personal_sign)签名确实出自
// sig,返回恢复出的签名地址。sig 必须是标准的65字节 [R||S||V] 格式,V 取
// 0/1 或 27/28 均可(不同钱包/库的历史遗留习惯不完全一致,这里做了归一化)。
func VerifySignature(message string, sig []byte) (common.Address, error) {
	if len(sig) != 65 {
		return common.Address{}, fmt.Errorf("auth: 签名长度异常,want 65 bytes, got %d", len(sig))
	}

	sigCopy := make([]byte, 65)
	copy(sigCopy, sig)
	// go-ethereum 的 SigToPub 要求 V 是 0/1;MetaMask 等钱包签出来的是 27/28
	// (以太坊历史上的 EIP-155 前遗留写法),这里统一归一化成 0/1。
	if sigCopy[64] >= 27 {
		sigCopy[64] -= 27
	}

	hash := accounts.TextHash([]byte(message))
	pubKey, err := crypto.SigToPub(hash, sigCopy)
	if err != nil {
		return common.Address{}, fmt.Errorf("auth: 从签名恢复公钥失败: %w", err)
	}
	return crypto.PubkeyToAddress(*pubKey), nil
}

// ParseLoginMessage 从登录消息文本里提取出nonce,用于服务端核销校验。
func ParseLoginMessage(message string) (string, error) {
	if !strings.HasPrefix(message, LoginMessagePrefix) {
		return "", errors.New("auth: 登录消息格式不对(前缀不匹配)")
	}
	nonce := strings.TrimPrefix(message, LoginMessagePrefix)
	if nonce == "" {
		return "", errors.New("auth: 登录消息缺少nonce")
	}
	return nonce, nil
}
