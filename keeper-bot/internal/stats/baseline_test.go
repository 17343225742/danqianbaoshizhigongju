package stats

import (
	"context"
	"testing"

	"dts-atm-keeper/internal/scheduler"
)

// testAnchor 构造一个测试用的 DailyAnchor,四个字段都显式传入,避免遗漏某个
// 字段导致测试断言了一个不完整的零值。
func testAnchor(dtsInAtm, atmInUsdt, upPct, downPct string) scheduler.DailyAnchor {
	return scheduler.DailyAnchor{
		DtsInAtm:  d(dtsInAtm),
		AtmInUsdt: d(atmInUsdt),
		UpPct:     d(upPct),
		DownPct:   d(downPct),
	}
}

func TestBaseline_GetNotFound(t *testing.T) {
	store := newTestStore(t)
	_, ok, err := store.GetBaseline(context.Background(), 12345)
	if err != nil {
		t.Fatalf("查询不存在的dayKey不应该报错: %v", err)
	}
	if ok {
		t.Error("不存在的dayKey应该返回ok=false")
	}
}

func TestBaseline_SaveAndGetRoundTrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	want := testAnchor("0.00012345", "0.024845", "0.05", "0.04")
	if err := store.SaveBaseline(ctx, 100, want); err != nil {
		t.Fatalf("保存基准价失败: %v", err)
	}

	got, ok, err := store.GetBaseline(ctx, 100)
	if err != nil {
		t.Fatalf("读取基准价失败: %v", err)
	}
	if !ok {
		t.Fatal("应该能读到刚保存的基准价")
	}
	if !got.DtsInAtm.Equal(want.DtsInAtm) || !got.AtmInUsdt.Equal(want.AtmInUsdt) ||
		!got.UpPct.Equal(want.UpPct) || !got.DownPct.Equal(want.DownPct) {
		t.Errorf("锚点 = %+v, want %+v(验证四个字段的小数精度都没有被TEXT往返丢失)", got, want)
	}
}

func TestBaseline_DifferentDayKeysAreIndependent(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	a1 := testAnchor("100", "2", "0.05", "0.05")
	a2 := testAnchor("200", "3", "0.06", "0.04")
	if err := store.SaveBaseline(ctx, 1, a1); err != nil {
		t.Fatalf("保存dayKey=1失败: %v", err)
	}
	if err := store.SaveBaseline(ctx, 2, a2); err != nil {
		t.Fatalf("保存dayKey=2失败: %v", err)
	}

	p1, _, _ := store.GetBaseline(ctx, 1)
	p2, _, _ := store.GetBaseline(ctx, 2)
	if !p1.DtsInAtm.Equal(a1.DtsInAtm) || !p2.DtsInAtm.Equal(a2.DtsInAtm) {
		t.Errorf("dayKey=1/2 应该各自独立,实际 p1=%s p2=%s", p1.DtsInAtm, p2.DtsInAtm)
	}
}

func TestBaseline_DuplicateDayKeyRejected(t *testing.T) {
	// 同一个dayKey理论上只会被Scheduler(在互斥锁保护下)保存一次;如果真的重复
	// 写入,大概率意味着有第二个Keeper进程在同时写同一个数据库文件——应该让
	// PRIMARY KEY冲突报错暴露出来,而不是静默覆盖掩盖问题(见 baseline.go 的注释)。
	store := newTestStore(t)
	ctx := context.Background()

	a1 := testAnchor("100", "2", "0.05", "0.05")
	if err := store.SaveBaseline(ctx, 1, a1); err != nil {
		t.Fatalf("第一次保存失败: %v", err)
	}
	a2 := testAnchor("200", "3", "0.06", "0.04")
	if err := store.SaveBaseline(ctx, 1, a2); err == nil {
		t.Fatal("重复写入同一个dayKey应该报错(PRIMARY KEY冲突),实际没有报错")
	}

	// 确认第一次写入的值没有被后来的失败尝试污染。
	got, ok, _ := store.GetBaseline(ctx, 1)
	if !ok || !got.DtsInAtm.Equal(a1.DtsInAtm) {
		t.Errorf("重复写入失败后,原值应该保持不变,实际anchor=%+v ok=%v", got, ok)
	}
}

func TestBaseline_CorruptedDataReturnsError(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// 绕过 SaveBaseline 直接写入一条格式损坏的价格字符串,模拟数据被外部工具
	// 意外改坏的场景,确认 GetBaseline 会把解析失败当成错误报出来,而不是
	// 静默返回一个零值当作"正常没找到"。
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO baselines (day_key, price, atm_in_usdt, up_pct, down_pct, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		999, "not-a-number", "2", "0.05", "0.05", 0); err != nil {
		t.Fatalf("写入损坏数据失败: %v", err)
	}

	_, _, err := store.GetBaseline(ctx, 999)
	if err == nil {
		t.Fatal("基准价数据损坏时应该报错,实际没有报错")
	}
}
