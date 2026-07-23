package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"dts-atm-keeper/internal/scheduler"
)

// GetBaseline 实现 scheduler.BaselineStore(结构化类型,本包不需要引入 scheduler 包
// 里除 DailyAnchor 之外的其他类型)。
func (s *Store) GetBaseline(ctx context.Context, dayKey int64) (scheduler.DailyAnchor, bool, error) {
	var dtsInAtmStr, atmInUsdtStr, upPctStr, downPctStr string
	err := s.db.QueryRowContext(ctx,
		`SELECT price, atm_in_usdt, up_pct, down_pct FROM baselines WHERE day_key = ?`, dayKey,
	).Scan(&dtsInAtmStr, &atmInUsdtStr, &upPctStr, &downPctStr)
	if errors.Is(err, sql.ErrNoRows) {
		return scheduler.DailyAnchor{}, false, nil
	}
	if err != nil {
		return scheduler.DailyAnchor{}, false, fmt.Errorf("stats: 读取基准价失败(dayKey=%d): %w", dayKey, err)
	}

	anchor, err := parseDailyAnchor(dtsInAtmStr, atmInUsdtStr, upPctStr, downPctStr)
	if err != nil {
		return scheduler.DailyAnchor{}, false, fmt.Errorf("stats: 基准价数据损坏(dayKey=%d): %w", dayKey, err)
	}
	return anchor, true, nil
}

// SaveBaseline 实现 scheduler.BaselineStore。故意不用 INSERT OR REPLACE——同一个
// dayKey 理论上只会被 Scheduler(在它自己的互斥锁保护下)保存一次,如果真的出现
// 重复写入同一 dayKey,大概率意味着有第二个 Keeper 进程在同时写这个数据库文件
// (违反"同一时刻只应有一个活跃实例"这个既定运维假设,见方案文档"温备份代替真
// 双活热备"一节),这种情况应该让 PRIMARY KEY 冲突报错暴露出来,而不是静默覆盖
// 掩盖问题。
func (s *Store) SaveBaseline(ctx context.Context, dayKey int64, anchor scheduler.DailyAnchor) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO baselines (day_key, price, atm_in_usdt, up_pct, down_pct, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		dayKey, anchor.DtsInAtm.String(), anchor.AtmInUsdt.String(), anchor.UpPct.String(), anchor.DownPct.String(), time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("stats: 保存基准价失败(dayKey=%d): %w", dayKey, err)
	}
	return nil
}

// parseDailyAnchor 把落库的四个十进制字符串解析回 DailyAnchor,任意一个解析失败
// 都当成整体损坏处理——四个值本来就是同一次采集原子写入的,不接受"部分能解析"
// 这种半损坏状态蒙混过关。
func parseDailyAnchor(dtsInAtmStr, atmInUsdtStr, upPctStr, downPctStr string) (scheduler.DailyAnchor, error) {
	dtsInAtm, err := decimal.NewFromString(dtsInAtmStr)
	if err != nil {
		return scheduler.DailyAnchor{}, fmt.Errorf("price字段非法(raw=%q): %w", dtsInAtmStr, err)
	}
	atmInUsdt, err := decimal.NewFromString(atmInUsdtStr)
	if err != nil {
		return scheduler.DailyAnchor{}, fmt.Errorf("atm_in_usdt字段非法(raw=%q): %w", atmInUsdtStr, err)
	}
	upPct, err := decimal.NewFromString(upPctStr)
	if err != nil {
		return scheduler.DailyAnchor{}, fmt.Errorf("up_pct字段非法(raw=%q): %w", upPctStr, err)
	}
	downPct, err := decimal.NewFromString(downPctStr)
	if err != nil {
		return scheduler.DailyAnchor{}, fmt.Errorf("down_pct字段非法(raw=%q): %w", downPctStr, err)
	}
	return scheduler.DailyAnchor{
		DtsInAtm:  dtsInAtm,
		AtmInUsdt: atmInUsdt,
		UpPct:     upPct,
		DownPct:   downPct,
	}, nil
}
