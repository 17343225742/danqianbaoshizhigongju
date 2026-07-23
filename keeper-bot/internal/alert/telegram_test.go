package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeLogger 收集通过 logf 记的日志,供断言"发送失败确实被记下来了"。
type fakeLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *fakeLogger) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, format) // 只关心有没有记,不关心具体格式化文本
	_ = args
}

func (l *fakeLogger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines)
}

func TestNewTelegramAlerter_RejectsEmptyBotToken(t *testing.T) {
	if _, err := NewTelegramAlerter("", "chat1"); err == nil {
		t.Fatal("botToken为空时应该报错")
	}
}

func TestNewTelegramAlerter_RejectsEmptyChatID(t *testing.T) {
	if _, err := NewTelegramAlerter("token1", ""); err == nil {
		t.Fatal("chatID为空时应该报错")
	}
}

func TestNewTelegramAlerter_ValidParamsSucceeds(t *testing.T) {
	a, err := NewTelegramAlerter("token1", "chat1")
	if err != nil {
		t.Fatalf("合法参数不应该报错: %v", err)
	}
	if a == nil {
		t.Fatal("返回的TelegramAlerter不应该为nil")
	}
}

func TestAlert_SendsCorrectRequest(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	logger := &fakeLogger{}
	a, err := newTelegramAlerter("mytoken", "mychat", server.URL, server.Client(), logger.logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}

	a.Alert(context.Background(), "测试告警消息")

	if gotMethod != http.MethodPost {
		t.Errorf("请求方法 = %s, want POST", gotMethod)
	}
	if gotPath != "/botmytoken/sendMessage" {
		t.Errorf("请求路径 = %s, want /botmytoken/sendMessage", gotPath)
	}
	if gotBody["chat_id"] != "mychat" {
		t.Errorf("chat_id = %s, want mychat", gotBody["chat_id"])
	}
	if gotBody["text"] != "测试告警消息" {
		t.Errorf("text = %s, want 测试告警消息", gotBody["text"])
	}
	if logger.count() != 0 {
		t.Errorf("发送成功不应该记任何失败日志,实际记了%d条", logger.count())
	}
}

func TestAlert_TruncatesLongMessage(t *testing.T) {
	var gotText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]string
		_ = json.Unmarshal(body, &m)
		gotText = m["text"]
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	logger := &fakeLogger{}
	a, err := newTelegramAlerter("t", "c", server.URL, server.Client(), logger.logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}

	longMessage := strings.Repeat("x", telegramMaxMessageLength+500)
	a.Alert(context.Background(), longMessage)

	if len(gotText) != telegramMaxMessageLength {
		t.Errorf("截断后长度 = %d, want %d", len(gotText), telegramMaxMessageLength)
	}
	if !strings.HasSuffix(gotText, "...") {
		t.Errorf("截断后应该以...结尾,实际结尾: %s", gotText[len(gotText)-10:])
	}
}

func TestAlert_ShortMessageNotTruncated(t *testing.T) {
	var gotText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]string
		_ = json.Unmarshal(body, &m)
		gotText = m["text"]
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	a, err := newTelegramAlerter("t", "c", server.URL, server.Client(), (&fakeLogger{}).logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}
	a.Alert(context.Background(), "短消息")
	if gotText != "短消息" {
		t.Errorf("短消息不应该被截断,实际 = %s", gotText)
	}
}

func TestAlert_NonOKStatusLogsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"ok":false,"description":"boom"}`))
	}))
	defer server.Close()

	logger := &fakeLogger{}
	a, err := newTelegramAlerter("t", "c", server.URL, server.Client(), logger.logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}

	a.Alert(context.Background(), "会失败的告警") // 不应该panic
	if logger.count() != 1 {
		t.Errorf("Telegram API返回非200时应该记1条失败日志,实际%d条", logger.count())
	}
}

func TestAlert_ConnectionRefusedLogsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := server.URL
	server.Close() // 关闭后这个地址必然连接失败

	logger := &fakeLogger{}
	a, err := newTelegramAlerter("t", "c", deadURL, &http.Client{}, logger.logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}

	a.Alert(context.Background(), "网络失败的告警") // 不应该panic
	if logger.count() != 1 {
		t.Errorf("连接失败时应该记1条失败日志,实际%d条", logger.count())
	}
}

func TestAlert_CancelledContextLogsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	logger := &fakeLogger{}
	a, err := newTelegramAlerter("t", "c", server.URL, server.Client(), logger.logf)
	if err != nil {
		t.Fatalf("newTelegramAlerter失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.Alert(ctx, "context已取消的告警") // 不应该panic
	if logger.count() != 1 {
		t.Errorf("context已取消时应该记1条失败日志,实际%d条", logger.count())
	}
}
