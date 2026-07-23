package pricefeed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

var (
	testDtsToken = common.HexToAddress("0x10c878b8933d5a72c76360be42a14e3888888888")
	testAtmToken = common.HexToAddress("0x39f29de40cc684f717163f2256489eb999999999")
)

// newAveTestServer 起一个假的AVE API server,handler 由每个测试用例自定义响应,
// 同时记录请求的URL/Header供断言。
func newAveTestServer(t *testing.T, handler http.HandlerFunc) (*AveSource, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	source := newAveSource("test-api-key", testDtsToken, testAtmToken, server.URL, server.Client())
	return source, server
}

func mainPairResponse(token0Addr, token1Addr, token0PriceUSD, token1PriceUSD, pairAddr string) string {
	body, _ := json.Marshal(map[string]any{
		"status": 1,
		"msg":    "SUCCESS",
		"data": map[string]any{
			"token": map[string]any{"main_pair": pairAddr},
			"pairs": []map[string]any{
				{
					"pair":             pairAddr,
					"token0_address":   token0Addr,
					"token1_address":   token1Addr,
					"token0_price_usd": token0PriceUSD,
					"token1_price_usd": token1PriceUSD,
				},
			},
		},
	})
	return string(body)
}

func TestAveSource_Name(t *testing.T) {
	source, _ := newAveTestServer(t, nil)
	if source.Name() != "ave" {
		t.Errorf("Name() = %s, want ave", source.Name())
	}
}

func TestAveSource_GetPrice_HappyPath_DtsIsToken0(t *testing.T) {
	source, server := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "test-api-key" {
			t.Errorf("X-API-KEY头不对: %s", r.Header.Get("X-API-KEY"))
		}
		wantPath := "/v2/tokens/" + testDtsToken.Hex() + "-bsc"
		if r.URL.Path != wantPath {
			t.Errorf("请求路径 = %s, want %s", r.URL.Path, wantPath)
		}
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "0.017123", "0.024845", "0xpair")))
	})
	_ = server

	price, err := source.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice失败: %v", err)
	}
	wantDtsInAtm := "0.6891929965787885" // 0.017123/0.024845,decimal库默认16位小数精度四舍五入
	if price.DtsInAtm.String() != wantDtsInAtm {
		t.Errorf("DtsInAtm = %s, want %s", price.DtsInAtm.String(), wantDtsInAtm)
	}
	if price.AtmInUsdt.String() != "0.024845" {
		t.Errorf("AtmInUsdt = %s, want 0.024845", price.AtmInUsdt.String())
	}
}

// TestAveSource_GetPrice_HappyPath_DtsIsToken1 覆盖 token0/token1 顺序颠倒的情况——
// 链上池子的token0/token1按地址大小排序,不受我们控制,不能假设固定顺序。
func TestAveSource_GetPrice_HappyPath_DtsIsToken1(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testAtmToken.Hex(), testDtsToken.Hex(), "0.024845", "0.017123", "0xpair")))
	})

	price, err := source.GetPrice(context.Background())
	if err != nil {
		t.Fatalf("GetPrice失败: %v", err)
	}
	if price.AtmInUsdt.String() != "0.024845" {
		t.Errorf("AtmInUsdt = %s, want 0.024845", price.AtmInUsdt.String())
	}
	// DtsInAtm 应该与顺序无关,两种顺序算出同一个比值。
	wantDtsInAtm := "0.6891929965787885"
	if price.DtsInAtm.String() != wantDtsInAtm {
		t.Errorf("DtsInAtm = %s, want %s", price.DtsInAtm.String(), wantDtsInAtm)
	}
}

// TestAveSource_GetPrice_RejectsTokenNotFound 覆盖 AVE 那个"伪装成功"的陷阱:
// HTTP 200 + status:1 + msg里嵌"not found" + data里main_pair是空字符串。
func TestAveSource_GetPrice_RejectsTokenNotFound(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":1,"msg":"SUCCESS: token not found","data_type":1,"data":{}}`))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("main_pair为空应该报错,不能当成功处理")
	}
}

func TestAveSource_GetPrice_RejectsMissingPairEntry(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]any{
			"status": 1,
			"data": map[string]any{
				"token": map[string]any{"main_pair": "0xpair"},
				"pairs": []map[string]any{}, // main_pair非空但pairs列表里没有匹配条目
			},
		})
		w.Write(body)
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("pairs列表里找不到main_pair对应条目应该报错")
	}
}

// TestAveSource_GetPrice_RejectsPairsPresentButNoneMatchMainPair 覆盖
// pairs数组非空、但里面没有一条的pair地址等于main_pair的情况——与上面
// "pairs整个是空数组"是不同的代码路径(for循环真的执行过、每条都被跳过)。
func TestAveSource_GetPrice_RejectsPairsPresentButNoneMatchMainPair(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]any{
			"status": 1,
			"data": map[string]any{
				"token": map[string]any{"main_pair": "0xmainpair"},
				"pairs": []map[string]any{
					{
						"pair": "0x别的不相关的池子", "token0_address": testDtsToken.Hex(), "token1_address": testAtmToken.Hex(),
						"token0_price_usd": "1", "token1_price_usd": "1",
					},
				},
			},
		})
		w.Write(body)
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("pairs里没有条目匹配main_pair应该报错")
	}
}

func TestAveSource_GetPrice_RejectsMismatchedTokens(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		// token0/token1 都不是预期的DTS/ATM地址,说明代币地址配置有误。
		other := common.HexToAddress("0xdead")
		w.Write([]byte(mainPairResponse(other.Hex(), testAtmToken.Hex(), "1", "1", "0xpair")))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("token0/token1与预期不匹配应该报错")
	}
}

func TestAveSource_GetPrice_RejectsNonOKStatus(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"status":2,"msg":"api key invalid","data_type":1,"data":{}}`))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("403应该报错")
	}
}

func TestAveSource_GetPrice_RejectsMalformedJSON(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("不是json"))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("非法JSON应该报错")
	}
}

func TestAveSource_GetPrice_RejectsInvalidPriceString(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "abc", "0.024845", "0xpair")))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("DTS价格字段不是合法数字应该报错")
	}
}

func TestAveSource_GetPrice_RejectsInvalidAtmPriceString(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "0.017123", "abc", "0xpair")))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("ATM价格字段不是合法数字应该报错")
	}
}

func TestAveSource_GetPrice_RejectsZeroAtmPrice(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "0.017123", "0", "0xpair")))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("ATM美元价为0应该报错(除0保护)")
	}
}

func TestAveSource_GetPrice_RejectsNegativeAtmPrice(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "0.017123", "-1", "0xpair")))
	})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("ATM美元价为负应该报错")
	}
}

func TestAveSource_GetPrice_RequestFailure(t *testing.T) {
	// 用一个不存在的地址制造网络层面的失败(而不是应用层错误响应)。
	source := newAveSource("test-api-key", testDtsToken, testAtmToken, "http://127.0.0.1:1", &http.Client{Timeout: time.Second})
	if _, err := source.GetPrice(context.Background()); err == nil {
		t.Fatal("连接失败应该报错")
	}
}

func TestAveSource_GetPrice_ContextCanceled(t *testing.T) {
	source, _ := newAveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(mainPairResponse(testDtsToken.Hex(), testAtmToken.Hex(), "1", "1", "0xpair")))
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := source.GetPrice(ctx); err == nil {
		t.Fatal("已取消的context应该报错")
	}
}
