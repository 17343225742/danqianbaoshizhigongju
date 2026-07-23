package stats

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// PriceSnapshot 是一条原始价格采集记录,是K线聚合(见 kline.go)的唯一数据来源。
type PriceSnapshot struct {
	CapturedAt time.Time
	DtsInAtm   decimal.Decimal
	AtmInUsdt  decimal.Decimal
	Source     string // 取价源名称(如"onchain"),便于排查某一段K线是不是降级源产生的
}

// RecordSnapshot 实现 scheduler.PriceRecorder。Scheduler 每次 Tick 取到实时价后都会
// 调用一次,不管这次有没有触达买卖边界——K线图需要连续的价格走势,不能只在真正
// 下单的时刻才有数据点。
func (s *Store) RecordSnapshot(ctx context.Context, dtsInAtm, atmInUsdt decimal.Decimal, source string, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO price_snapshots (dts_in_atm, atm_in_usdt, source, captured_at) VALUES (?, ?, ?, ?)`,
		dtsInAtm.String(), atmInUsdt.String(), source, at.Unix(),
	)
	if err != nil {
		return fmt.Errorf("stats: 记录价格快照失败: %w", err)
	}
	return nil
}

// GetSnapshots 按时间升序返回 [from, to) 区间内的原始价格快照,交给 BuildCandles
// 做K线聚合。
func (s *Store) GetSnapshots(ctx context.Context, from, to time.Time) ([]PriceSnapshot, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT dts_in_atm, atm_in_usdt, source, captured_at FROM price_snapshots
		 WHERE captured_at >= ? AND captured_at < ? ORDER BY captured_at ASC`,
		from.Unix(), to.Unix(),
	)
	if err != nil {
		return nil, fmt.Errorf("stats: 查询价格快照失败: %w", err)
	}
	defer rows.Close()

	var snapshots []PriceSnapshot
	for rows.Next() {
		var dtsStr, atmStr, source string
		var capturedAtUnix int64
		if err := rows.Scan(&dtsStr, &atmStr, &source, &capturedAtUnix); err != nil {
			return nil, fmt.Errorf("stats: 解析价格快照行失败: %w", err)
		}
		dtsInAtm, err := decimal.NewFromString(dtsStr)
		if err != nil {
			return nil, fmt.Errorf("stats: 价格快照数据损坏(dts_in_atm=%q): %w", dtsStr, err)
		}
		atmInUsdt, err := decimal.NewFromString(atmStr)
		if err != nil {
			return nil, fmt.Errorf("stats: 价格快照数据损坏(atm_in_usdt=%q): %w", atmStr, err)
		}
		snapshots = append(snapshots, PriceSnapshot{
			CapturedAt: time.Unix(capturedAtUnix, 0).UTC(),
			DtsInAtm:   dtsInAtm,
			AtmInUsdt:  atmInUsdt,
			Source:     source,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stats: 遍历价格快照失败: %w", err)
	}
	return snapshots, nil
}
