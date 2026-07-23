package auth

import (
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestNonceStore_GenerateProducesUniqueNonces(t *testing.T) {
	store := NewNonceStore()
	seen := map[string]bool{}
	for range 100 {
		nonce, err := store.Generate()
		if err != nil {
			t.Fatalf("Generate失败: %v", err)
		}
		if seen[nonce] {
			t.Fatalf("nonce重复了: %s", nonce)
		}
		seen[nonce] = true
	}
}

func TestNonceStore_ConsumeSucceedsOnceThenFails(t *testing.T) {
	store := NewNonceStore()
	nonce, err := store.Generate()
	if err != nil {
		t.Fatalf("Generate失败: %v", err)
	}

	if !store.Consume(nonce) {
		t.Fatal("第一次Consume应该成功")
	}
	if store.Consume(nonce) {
		t.Fatal("同一个nonce第二次Consume应该失败(一次性,防重放)")
	}
}

func TestNonceStore_ConsumeUnknownNonceFails(t *testing.T) {
	store := NewNonceStore()
	if store.Consume("从来没生成过的nonce") {
		t.Fatal("未知nonce的Consume应该失败")
	}
}

func TestNonceStore_ConsumeExpiredNonceFails(t *testing.T) {
	store := NewNonceStore()
	nonce, err := store.Generate()
	if err != nil {
		t.Fatalf("Generate失败: %v", err)
	}
	// 手动把这个nonce的过期时间改成过去,模拟超过TTL的情况。
	store.mu.Lock()
	store.nonces[nonce] = time.Now().Add(-time.Second)
	store.mu.Unlock()

	if store.Consume(nonce) {
		t.Fatal("已过期的nonce的Consume应该失败")
	}
}

func TestNonceStore_GenerateEvictsExpiredEntries(t *testing.T) {
	// 每次 Generate 都会顺带清理已过期的旧nonce,验证这个清理确实生效——
	// 不清理的话,长期运行的进程里这个map会无限增长。
	store := NewNonceStore()
	expired, err := store.Generate()
	if err != nil {
		t.Fatalf("Generate失败: %v", err)
	}
	store.mu.Lock()
	store.nonces[expired] = time.Now().Add(-time.Second)
	store.mu.Unlock()

	if _, err := store.Generate(); err != nil {
		t.Fatalf("第二次Generate失败: %v", err)
	}

	store.mu.Lock()
	_, stillThere := store.nonces[expired]
	store.mu.Unlock()
	if stillThere {
		t.Error("已过期的nonce应该在下一次Generate时被清理掉")
	}
}

func TestBuildAndParseLoginMessageRoundTrip(t *testing.T) {
	msg := BuildLoginMessage("abc123")
	nonce, err := ParseLoginMessage(msg)
	if err != nil {
		t.Fatalf("ParseLoginMessage失败: %v", err)
	}
	if nonce != "abc123" {
		t.Errorf("解析出的nonce = %s, want abc123", nonce)
	}
}

func TestParseLoginMessage_RejectsBadPrefix(t *testing.T) {
	if _, err := ParseLoginMessage("随便一条没有正确前缀的消息"); err == nil {
		t.Fatal("前缀不匹配的消息应该报错")
	}
}

func TestParseLoginMessage_RejectsEmptyNonce(t *testing.T) {
	if _, err := ParseLoginMessage(LoginMessagePrefix); err == nil {
		t.Fatal("缺少nonce的消息应该报错")
	}
}

func TestVerifySignature_RecoversSignerAddress(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	wantAddr := crypto.PubkeyToAddress(key.PublicKey)

	message := BuildLoginMessage("nonce123")
	hash := accounts.TextHash([]byte(message))
	sig, err := crypto.Sign(hash, key)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}

	gotAddr, err := VerifySignature(message, sig)
	if err != nil {
		t.Fatalf("VerifySignature失败: %v", err)
	}
	if gotAddr != wantAddr {
		t.Errorf("恢复出的地址 = %s, want %s", gotAddr.Hex(), wantAddr.Hex())
	}
}

func TestVerifySignature_NormalizesLegacyV27(t *testing.T) {
	// MetaMask 等钱包签出来的V是27/28,而 crypto.Sign 出来的是0/1,
	// VerifySignature 必须两种都能正确处理。
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	wantAddr := crypto.PubkeyToAddress(key.PublicKey)

	message := BuildLoginMessage("nonce456")
	hash := accounts.TextHash([]byte(message))
	sig, err := crypto.Sign(hash, key)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	sig[64] += 27 // 模拟钱包的27/28写法

	gotAddr, err := VerifySignature(message, sig)
	if err != nil {
		t.Fatalf("VerifySignature(V=27/28)失败: %v", err)
	}
	if gotAddr != wantAddr {
		t.Errorf("恢复出的地址 = %s, want %s", gotAddr.Hex(), wantAddr.Hex())
	}
}

func TestVerifySignature_TamperedMessageRecoversDifferentAddress(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	signerAddr := crypto.PubkeyToAddress(key.PublicKey)

	hash := accounts.TextHash([]byte(BuildLoginMessage("real-nonce")))
	sig, err := crypto.Sign(hash, key)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}

	// 用同一个签名去验证一条被篡改的消息,恢复出来的地址不应该等于真正的签名者——
	// 这正是签名验证的安全意义:改了消息内容,签名就对不上原地址了。
	gotAddr, err := VerifySignature(BuildLoginMessage("tampered-nonce"), sig)
	if err != nil {
		t.Fatalf("VerifySignature失败: %v", err)
	}
	if gotAddr == signerAddr {
		t.Fatal("篡改消息后恢复出的地址不应该还等于原签名者")
	}
}

func TestVerifySignature_RejectsWrongLength(t *testing.T) {
	if _, err := VerifySignature("任意消息", []byte{0x01, 0x02}); err == nil {
		t.Fatal("签名长度不是65字节时应该报错")
	}
}
