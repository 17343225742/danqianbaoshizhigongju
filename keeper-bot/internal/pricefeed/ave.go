package pricefeed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"
)

// aveAPIBaseURL 是 AVE.ai 官方开放数据API(cloud.ave.ai 注册获取Key,免费档100万
// CU额度),不是 ave.ai 网站本身用的私有前端接口——后者带设备指纹反爬鉴权,
// 逆向成本高、脆弱、还有踩服务条款红线的风险,不走那条路。
const aveAPIBaseURL = "https://prod.ave-api.com"

// aveChain 固定写死"bsc"——本项目只服务BSC链上的ATM/DTS这一个代币对,不需要
// 为其他链留可配置空间(与 chain.NewExecutor 对 BSC 的假设一致)。
const aveChain = "bsc"

// AveSource 是方案里设计的价格主源,GetPrice 只需一次HTTP调用:查DTS代币详情
// 接口,从其 main_pair(实测确认就是DTS/ATM流动性池)对应的条目里同时读出DTS、
// ATM两边的美元计价,相除即得DtsInAtm,ATM侧美元价直接就是AtmInUsdt——不需要
// 再额外调K线接口或ATM代币详情接口去拼凑这两个字段。
type AveSource struct {
	httpClient *http.Client
	apiBaseURL string // 生产环境固定指向 aveAPIBaseURL,测试时替换成 httptest server
	apiKey     string
	dtsToken   common.Address
	atmToken   common.Address
}

// NewAveSource 创建生产环境用的 AveSource。apiKey 从 cloud.ave.ai 注册后台获取,
// 经环境变量注入,不硬编码。
func NewAveSource(apiKey string, dtsToken, atmToken common.Address) *AveSource {
	return newAveSource(apiKey, dtsToken, atmToken, aveAPIBaseURL, &http.Client{Timeout: 10 * time.Second})
}

func newAveSource(apiKey string, dtsToken, atmToken common.Address, apiBaseURL string, httpClient *http.Client) *AveSource {
	return &AveSource{
		httpClient: httpClient,
		apiBaseURL: apiBaseURL,
		apiKey:     apiKey,
		dtsToken:   dtsToken,
		atmToken:   atmToken,
	}
}

// Name 实现 Source 接口。
func (s *AveSource) Name() string { return "ave" }

// aveTokenResponse 只声明我们实际用到的字段,忽略响应里其余大量与定价无关的
// 字段(持币人数/风险评分/社交链接等)。
type aveTokenResponse struct {
	Status int    `json:"status"`
	Msg    string `json:"msg"`
	Data   struct {
		Token struct {
			MainPair string `json:"main_pair"`
		} `json:"token"`
		Pairs []struct {
			Pair           string `json:"pair"`
			Token0Address  string `json:"token0_address"`
			Token1Address  string `json:"token1_address"`
			Token0PriceUSD string `json:"token0_price_usd"`
			Token1PriceUSD string `json:"token1_price_usd"`
		} `json:"pairs"`
	} `json:"data"`
}

// GetPrice 实现 Source 接口。
func (s *AveSource) GetPrice(ctx context.Context) (Price, error) {
	url := fmt.Sprintf("%s/v2/tokens/%s-%s", s.apiBaseURL, s.dtsToken.Hex(), aveChain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Price{}, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("X-API-KEY", s.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return Price{}, fmt.Errorf("请求AVE API失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Price{}, fmt.Errorf("读取AVE API响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Price{}, fmt.Errorf("AVE API返回非200状态码: %d, body=%s", resp.StatusCode, string(body))
	}

	var parsed aveTokenResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return Price{}, fmt.Errorf("解析AVE API响应失败: %w", err)
	}

	// 重要(实测发现,不是猜测):AVE 对"查无此token"用 HTTP 200 + status:1
	// (字面看着像"SUCCESS")+ msg里嵌"not found"字样 + data 是空对象来表示,
	// 不能只看 HTTP 状态码和 status 字段判断成功,必须显式校验 main_pair
	// 是否真的有值。
	if parsed.Data.Token.MainPair == "" {
		return Price{}, fmt.Errorf("AVE API未返回DTS代币的main_pair(msg=%q),代币地址可能配置有误或该代币暂无有效交易对", parsed.Msg)
	}

	for _, p := range parsed.Data.Pairs {
		if !strings.EqualFold(p.Pair, parsed.Data.Token.MainPair) {
			continue
		}
		return s.priceFromPair(p.Token0Address, p.Token1Address, p.Token0PriceUSD, p.Token1PriceUSD, p.Pair)
	}

	return Price{}, fmt.Errorf("AVE API的pairs列表里没有找到main_pair(%s)对应的条目", parsed.Data.Token.MainPair)
}

// priceFromPair 从 main_pair 条目的 token0/token1 两侧美元价里算出 DtsInAtm/
// AtmInUsdt。必须先确认 token0/token1 分别对应 DTS/ATM(不管顺序),防止代币
// 地址配置错误时静默算出一个方向错误的价格——与 OnChainSource.quotePrice
// 的校验原则保持一致。
func (s *AveSource) priceFromPair(token0Addr, token1Addr, token0PriceUSD, token1PriceUSD, pairAddr string) (Price, error) {
	t0, t1 := common.HexToAddress(token0Addr), common.HexToAddress(token1Addr)

	var dtsPriceStr, atmPriceStr string
	switch {
	case t0 == s.dtsToken && t1 == s.atmToken:
		dtsPriceStr, atmPriceStr = token0PriceUSD, token1PriceUSD
	case t0 == s.atmToken && t1 == s.dtsToken:
		dtsPriceStr, atmPriceStr = token1PriceUSD, token0PriceUSD
	default:
		return Price{}, fmt.Errorf("main_pair(%s)的token0/token1与预期的DTS/ATM不匹配", pairAddr)
	}

	dtsPriceUSD, err := decimal.NewFromString(dtsPriceStr)
	if err != nil {
		return Price{}, fmt.Errorf("解析DTS美元价失败: %w", err)
	}
	atmPriceUSD, err := decimal.NewFromString(atmPriceStr)
	if err != nil {
		return Price{}, fmt.Errorf("解析ATM美元价失败: %w", err)
	}
	if atmPriceUSD.Sign() <= 0 {
		return Price{}, fmt.Errorf("AVE返回的ATM美元价非正(%s),无法据此计算DTS/ATM相对价", atmPriceUSD)
	}

	return Price{
		DtsInAtm:  dtsPriceUSD.Div(atmPriceUSD),
		AtmInUsdt: atmPriceUSD,
	}, nil
}
