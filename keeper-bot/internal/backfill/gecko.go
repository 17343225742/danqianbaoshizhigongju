// Package backfill 提供 keeper 启动时的历史数据回填能力。
// 当 price_snapshots 为空时，自动从 GeckoTerminal（免费公开 API，无需 key）
// 拉取过去 N 天的历史 OHLCV 数据，写入本地 SQLite，让 K 线图开箱即有数据。
package backfill

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/stats"
)

const geckoBase = "https://api.geckoterminal.com/api/v2"

// dtsLiquidityPairABI 是 DTS.sol liquidityPair() getter 的最小 ABI 片段。
const dtsLiquidityPairABI = `[
	{"inputs":[],"name":"liquidityPair","outputs":[{"name":"addr","type":"address"}],"stateMutability":"view","type":"function"}
]`

// FromGeckoTerminal 在 price_snapshots 没有数据时，从 GeckoTerminal 拉取
// dtsToken 对应的 DTS/ATM 主池过去 limit 根 15 分钟 K 线并写入 store。
//
// 写入格式：dts_in_atm = DTS/USDT close 价，atm_in_usdt = "1"。
// BuildCandles 里 price = dts_in_atm × atm_in_usdt = DTS/USDT，与实时 tick
// 采集的数据（dts_in_atm × atm_in_usdt 同样是 DTS/USDT）格式一致。
//
// 幂等：store 已有数据时直接返回，不重复写入。
// 失败时只打 warn 日志，不影响调控主流程。
func FromGeckoTerminal(ctx context.Context, ethClient *ethclient.Client, dtsToken common.Address, store *stats.Store, limit int) {
	poolAddr, err := queryLiquidityPair(ctx, ethClient, dtsToken)
	if err != nil {
		log.Printf("backfill: 查询 DTS.liquidityPair() 失败: %v，跳过历史K线回填", err)
		return
	}
	if poolAddr == (common.Address{}) {
		log.Printf("backfill: DTS.liquidityPair() 返回零地址，跳过历史K线回填")
		return
	}

	// 幂等检查：已有数据就不再回填
	existing, err := store.GetSnapshots(ctx, time.Unix(0, 0), time.Now())
	if err != nil {
		log.Printf("backfill: 检查现有快照失败: %v，跳过回填", err)
		return
	}
	if len(existing) > 0 {
		log.Printf("backfill: price_snapshots 已有 %d 条数据，跳过GeckoTerminal回填", len(existing))
		return
	}

	n, err := fetchAndWrite(ctx, store, poolAddr.Hex(), limit)
	if err != nil {
		log.Printf("backfill: 从GeckoTerminal回填历史K线失败: %v（不影响调控主流程）", err)
		return
	}
	log.Printf("backfill: 从GeckoTerminal回填了 %d 条历史K线（DTS/USDT，15分钟粒度）", n)
}

// fetchAndWrite 向 GeckoTerminal 发起请求并批量写入 price_snapshots。
func fetchAndWrite(ctx context.Context, store *stats.Store, poolAddr string, limit int) (int, error) {
	url := fmt.Sprintf("%s/networks/bsc/pools/%s/ohlcv/minute?aggregate=15&limit=%d&token=base",
		geckoBase, strings.ToLower(poolAddr), limit)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("请求GeckoTerminal失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GeckoTerminal返回 %d: %s", resp.StatusCode, string(body[:min(200, len(body))]))
	}

	var result struct {
		Data struct {
			Attributes struct {
				OHLCVList [][]float64 `json:"ohlcv_list"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("解析响应失败: %w", err)
	}

	one := decimal.NewFromInt(1)
	count := 0
	for _, row := range result.Data.Attributes.OHLCVList {
		if len(row) < 5 {
			continue
		}
		ts := time.Unix(int64(row[0]), 0).UTC()
		// close 价格（DTS/USDT 美元价）存入 dts_in_atm，atm_in_usdt=1
		// → BuildCandles: price = dts_in_atm × 1 = DTS/USDT ✓
		closePrice := decimal.NewFromFloat(row[4])
		if closePrice.Sign() <= 0 {
			continue
		}
		if err := store.RecordSnapshot(ctx, closePrice, one, "gecko_backfill", ts); err != nil {
			return count, fmt.Errorf("写入第%d条快照失败: %w", count, err)
		}
		count++
	}
	return count, nil
}

// queryLiquidityPair 用 staticcall 查询 DTS 合约的 liquidityPair()。
func queryLiquidityPair(ctx context.Context, client *ethclient.Client, dtsToken common.Address) (common.Address, error) {
	parsed, err := abi.JSON(strings.NewReader(dtsLiquidityPairABI))
	if err != nil {
		return common.Address{}, fmt.Errorf("解析ABI失败: %w", err)
	}
	data, err := parsed.Pack("liquidityPair")
	if err != nil {
		return common.Address{}, fmt.Errorf("编码调用数据失败: %w", err)
	}
	callMsg := ethereum.CallMsg{To: &dtsToken, Data: data}
	result, err := client.CallContract(ctx, callMsg, nil)
	if err != nil {
		return common.Address{}, fmt.Errorf("调用 liquidityPair() 失败: %w", err)
	}
	if len(result) < 32 {
		return common.Address{}, fmt.Errorf("liquidityPair() 返回数据长度不足: %d", len(result))
	}
	vals, err := parsed.Unpack("liquidityPair", result)
	if err != nil {
		return common.Address{}, fmt.Errorf("解包 liquidityPair() 返回值失败: %w", err)
	}
	if len(vals) == 0 {
		return common.Address{}, fmt.Errorf("liquidityPair() 返回为空")
	}
	addr, ok := vals[0].(common.Address)
	if !ok {
		return common.Address{}, fmt.Errorf("liquidityPair() 返回类型不是 address: %T", vals[0])
	}
	return addr, nil
}

