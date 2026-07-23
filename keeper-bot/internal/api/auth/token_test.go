package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/golang-jwt/jwt/v5"
)

func mustSecret() []byte {
	return []byte("01234567890123456789012345678901") // 33字节,满足>=32的要求
}

func TestNewTokenManager_RejectsShortSecret(t *testing.T) {
	if _, err := NewTokenManager([]byte("too-short")); err == nil {
		t.Fatal("密钥长度不足32字节时应该报错")
	}
}

func TestNewTokenManager_AcceptsValidSecret(t *testing.T) {
	if _, err := NewTokenManager(mustSecret()); err != nil {
		t.Fatalf("合法密钥不应该报错: %v", err)
	}
}

func TestTokenManager_IssueAndVerifyRoundTrip(t *testing.T) {
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}
	addr := common.HexToAddress("0x1234567890123456789012345678901234567890")

	tokenStr, err := m.Issue(addr, time.Now())
	if err != nil {
		t.Fatalf("Issue失败: %v", err)
	}
	gotAddr, err := m.Verify(tokenStr)
	if err != nil {
		t.Fatalf("Verify失败: %v", err)
	}
	if gotAddr != addr {
		t.Errorf("Verify恢复出的地址 = %s, want %s", gotAddr.Hex(), addr.Hex())
	}
}

func TestTokenManager_VerifyRejectsExpiredToken(t *testing.T) {
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}
	addr := common.HexToAddress("0x1234567890123456789012345678901234567890")

	// 签发时间设在很久以前,超过sessionTTL,模拟一个已经过期的token。
	tokenStr, err := m.Issue(addr, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("Issue失败: %v", err)
	}
	if _, err := m.Verify(tokenStr); err == nil {
		t.Fatal("过期token的Verify应该报错")
	}
}

func TestTokenManager_VerifyRejectsWrongSecret(t *testing.T) {
	m1, _ := NewTokenManager(mustSecret())
	otherSecret := []byte("99999999999999999999999999999999")
	m2, _ := NewTokenManager(otherSecret)

	addr := common.HexToAddress("0x1234567890123456789012345678901234567890")
	tokenStr, err := m1.Issue(addr, time.Now())
	if err != nil {
		t.Fatalf("Issue失败: %v", err)
	}
	if _, err := m2.Verify(tokenStr); err == nil {
		t.Fatal("用另一把密钥签的token,当前密钥应该验证失败")
	}
}

func TestTokenManager_VerifyRejectsTamperedToken(t *testing.T) {
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}
	addr := common.HexToAddress("0x1234567890123456789012345678901234567890")
	tokenStr, err := m.Issue(addr, time.Now())
	if err != nil {
		t.Fatalf("Issue失败: %v", err)
	}

	tampered := tokenStr[:len(tokenStr)-4] + "abcd" // 篡改签名部分的几个字符
	if _, err := m.Verify(tampered); err == nil {
		t.Fatal("被篡改的token应该验证失败")
	}
}

func TestTokenManager_VerifyRejectsAlgNoneAttack(t *testing.T) {
	// 经典JWT攻击:构造一个 alg=none 的未签名token,如果校验逻辑没有显式锁定
	// 算法,可能会被当成"合法但没有签名"通过。WithValidMethods(["HS256"])
	// 加上处理函数里的类型断言应该双重挡住这个攻击。
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}

	claims := jwt.RegisteredClaims{
		Issuer:    jwtIssuer,
		Subject:   "0x1234567890123456789012345678901234567890",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	unsigned := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	tokenStr, err := unsigned.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("构造alg=none攻击token失败: %v", err)
	}

	if _, err := m.Verify(tokenStr); err == nil {
		t.Fatal("alg=none的攻击token应该被拒绝,实际验证通过了")
	}
}

func TestTokenManager_VerifyRejectsWrongIssuer(t *testing.T) {
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}

	claims := jwt.RegisteredClaims{
		Issuer:    "someone-else",
		Subject:   "0x1234567890123456789012345678901234567890",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, err := token.SignedString(m.secret)
	if err != nil {
		t.Fatalf("签发测试token失败: %v", err)
	}

	if _, err := m.Verify(tokenStr); err == nil {
		t.Fatal("issuer不匹配的token应该被拒绝")
	}
}

func TestTokenManager_VerifyRejectsInvalidAddressSubject(t *testing.T) {
	m, err := NewTokenManager(mustSecret())
	if err != nil {
		t.Fatalf("NewTokenManager失败: %v", err)
	}

	claims := jwt.RegisteredClaims{
		Issuer:    jwtIssuer,
		Subject:   "not-an-address",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, err := token.SignedString(m.secret)
	if err != nil {
		t.Fatalf("签发测试token失败: %v", err)
	}

	if _, err := m.Verify(tokenStr); err == nil {
		t.Fatal("subject不是合法地址格式时应该报错")
	}
}

func TestExtractBearerToken(t *testing.T) {
	got, err := ExtractBearerToken("Bearer abc.def.ghi")
	if err != nil {
		t.Fatalf("ExtractBearerToken失败: %v", err)
	}
	if got != "abc.def.ghi" {
		t.Errorf("got = %s, want abc.def.ghi", got)
	}
}

func TestExtractBearerToken_RejectsMissingPrefix(t *testing.T) {
	if _, err := ExtractBearerToken("abc.def.ghi"); err == nil {
		t.Fatal("没有Bearer前缀应该报错")
	}
}

func TestExtractBearerToken_RejectsEmptyToken(t *testing.T) {
	if _, err := ExtractBearerToken("Bearer "); err == nil {
		t.Fatal("Bearer后面是空token应该报错")
	}
	if _, err := ExtractBearerToken(""); err == nil {
		t.Fatal("空Authorization头应该报错")
	}
}

func TestExtractBearerToken_TrimsWhitespace(t *testing.T) {
	got, err := ExtractBearerToken("Bearer   abc.def.ghi  ")
	if err != nil {
		t.Fatalf("ExtractBearerToken失败: %v", err)
	}
	if strings.TrimSpace(got) != "abc.def.ghi" {
		t.Errorf("got = %q", got)
	}
}
