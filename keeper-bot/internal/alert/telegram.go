// Package alert 是 Keeper 的异常告警实现——通过 Telegram Bot API 把 Scheduler
// 检测到的异常(取价失败、执行失败、基准价缺失等)推送给老大。
//
// TelegramAlerter 实现 scheduler.Alerter 接口(结构化类型,本包不需要引入
// scheduler 包)。接口本身没有 error 返回值——告警发送失败不应该拖慢/阻断
// Scheduler 的调控主流程,发送失败在这里只记本地日志,不向上传播。
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// telegramMaxMessageLength 是 Telegram Bot API 单条消息的字符数上限,超过会被
// API 拒绝,这里主动截断而不是让请求失败。
const telegramMaxMessageLength = 4096

const telegramAPIBaseURL = "https://api.telegram.org"

// TelegramAlerter 通过 Telegram Bot API 的 sendMessage 接口发送告警。
type TelegramAlerter struct {
	httpClient *http.Client
	apiBaseURL string // 生产环境固定指向 telegramAPIBaseURL,测试时替换成 httptest server
	botToken   string
	chatID     string
	logf       func(format string, args ...any) // 生产环境是 log.Printf,测试时替换成可断言的假实现
}

// NewTelegramAlerter 创建生产环境用的 TelegramAlerter。botToken 是 Telegram
// @BotFather 创建机器人时给的 token,chatID 是接收告警的会话/群组ID。
func NewTelegramAlerter(botToken, chatID string) (*TelegramAlerter, error) {
	return newTelegramAlerter(botToken, chatID, telegramAPIBaseURL, &http.Client{Timeout: 10 * time.Second}, log.Printf)
}

func newTelegramAlerter(botToken, chatID, apiBaseURL string, httpClient *http.Client, logf func(format string, args ...any)) (*TelegramAlerter, error) {
	if botToken == "" {
		return nil, errors.New("alert: botToken 不能为空")
	}
	if chatID == "" {
		return nil, errors.New("alert: chatID 不能为空")
	}
	return &TelegramAlerter{
		httpClient: httpClient,
		apiBaseURL: apiBaseURL,
		botToken:   botToken,
		chatID:     chatID,
		logf:       logf,
	}, nil
}

// Alert 实现 scheduler.Alerter。
func (a *TelegramAlerter) Alert(ctx context.Context, message string) {
	if err := a.send(ctx, message); err != nil {
		a.logf("alert: 发送Telegram通知失败: %v", err)
	}
}

func (a *TelegramAlerter) send(ctx context.Context, message string) error {
	if len(message) > telegramMaxMessageLength {
		// 保留前面的内容(异常原因通常在错误信息开头就说清楚了),末尾加省略号
		// 提示消息被截断过,而不是让 Telegram API 直接拒绝整条消息。
		message = message[:telegramMaxMessageLength-len("...")] + "..."
	}

	payload, err := json.Marshal(map[string]string{
		"chat_id": a.chatID,
		"text":    message,
	})
	if err != nil {
		return fmt.Errorf("序列化请求体失败: %w", err)
	}

	url := fmt.Sprintf("%s/bot%s/sendMessage", a.apiBaseURL, a.botToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求Telegram API失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("Telegram API返回非200状态码: %d, body=%s", resp.StatusCode, string(body))
	}
	return nil
}
