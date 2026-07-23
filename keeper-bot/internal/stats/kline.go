package stats

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// Candle 是K线聚合后的一根蜡烛,Timestamp 是该周期桶的起始时间。前端目前用的是
// TradingView 的 BaselineSeries(单值折线,不是蜡烛图),但这里仍然保留完整OHLC——
// 折线取 Close 即可,保留 Open/High/Low 不多花成本,给以后想换成蜡烛图留了空间。
type Candle struct {
	Timestamp time.Time
	Open      decimal.Decimal
	High      decimal.Decimal
	Low       decimal.Decimal
	Close     decimal.Decimal
}

// BuildCandles 把按时间升序排列的原始价格快照，按 period 分桶聚合成K线蜡烛。
// 使用 DtsInAtm × AtmInUsdt 得到 DTS/USDT 美元价作为K线价格——这是项目方
// 最关心的"DTS 市值"指标；AtmInUsdt 不可用时降级使用 DtsInAtm（不会因为
// 价格源临时缺 USDT 报价而丢失数据点）。
//
// 这是一个纯函数,不接触数据库,可以直接用手造的 []PriceSnapshot table-driven 测试
// 穷举分桶边界情况,不需要真的起一个 SQLite 实例——聚合逻辑单独拆出来的原因见
// Store.GetKline 的注释:SQLite 里价格是 TEXT 存储,不能直接在 SQL 里 MIN/MAX。
//
// 分桶对齐 Unix epoch(bucket = ts - ts%periodSeconds),不是对齐调用方查询窗口的
// from——这样同一个 period 下,不管查询窗口从哪个时间点开始,同一个时刻总落进
// 同一个桶,不会因为 from 变了就导致桶边界跟着漂移。
//
// snapshots 必须已经按时间升序排列(Store.GetSnapshots 保证这一点),函数内部不
// 做排序。
func BuildCandles(snapshots []PriceSnapshot, period time.Duration) []Candle {
	if len(snapshots) == 0 || period <= 0 {
		return nil
	}
	periodSeconds := int64(period / time.Second)
	if periodSeconds <= 0 {
		return nil
	}

	var candles []Candle
	var current *Candle
	var currentBucket int64

	for _, snap := range snapshots {
		// DTS/USDT 美元价 = DtsInAtm × AtmInUsdt；AtmInUsdt 不可用时降级用 DtsInAtm。
		price := snap.DtsInAtm
		if snap.AtmInUsdt.Sign() > 0 {
			price = snap.DtsInAtm.Mul(snap.AtmInUsdt)
		}
		ts := snap.CapturedAt.Unix()
		bucket := ts - (ts % periodSeconds)
		if current == nil || bucket != currentBucket {
			if current != nil {
				candles = append(candles, *current)
			}
			currentBucket = bucket
			current = &Candle{
				Timestamp: time.Unix(bucket, 0).UTC(),
				Open:      price,
				High:      price,
				Low:       price,
				Close:     price,
			}
			continue
		}
		if price.GreaterThan(current.High) {
			current.High = price
		}
		if price.LessThan(current.Low) {
			current.Low = price
		}
		current.Close = price
	}
	if current != nil {
		candles = append(candles, *current)
	}
	return candles
}

// GetKline 是 GetSnapshots + BuildCandles 的便捷组合,供(计划中的)API 模块直接
// 调用实现 `GET /kline?period=15m` 这类接口。
func (s *Store) GetKline(ctx context.Context, period time.Duration, from, to time.Time) ([]Candle, error) {
	snapshots, err := s.GetSnapshots(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return BuildCandles(snapshots, period), nil
}
