package stats

import (
	"context"
	"testing"
	"time"
)

func TestSnapshot_RecordAndGetRoundTrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if err := store.RecordSnapshot(ctx, d("100.5"), d("2.25"), "onchain", fixedTime(1000)); err != nil {
		t.Fatalf("记录快照失败: %v", err)
	}

	snapshots, err := store.GetSnapshots(ctx, fixedTime(0), fixedTime(2000))
	if err != nil {
		t.Fatalf("查询快照失败: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("应该有1条快照,实际%d条", len(snapshots))
	}
	got := snapshots[0]
	if !got.DtsInAtm.Equal(d("100.5")) || !got.AtmInUsdt.Equal(d("2.25")) {
		t.Errorf("快照价格 = (%s, %s), want (100.5, 2.25)", got.DtsInAtm, got.AtmInUsdt)
	}
	if got.Source != "onchain" {
		t.Errorf("Source = %s, want onchain", got.Source)
	}
	if got.CapturedAt.Unix() != 1000 {
		t.Errorf("CapturedAt = %d, want 1000", got.CapturedAt.Unix())
	}
}

func TestSnapshot_GetRespectsTimeRange(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	for _, ts := range []int64{100, 200, 300, 400} {
		if err := store.RecordSnapshot(ctx, d("100"), d("2"), "onchain", fixedTime(ts)); err != nil {
			t.Fatalf("记录快照失败(ts=%d): %v", ts, err)
		}
	}

	// [200, 400) 应该只包含ts=200和ts=300,不包含100(早于from)和400(等于to,右开区间不含)。
	snapshots, err := store.GetSnapshots(ctx, fixedTime(200), fixedTime(400))
	if err != nil {
		t.Fatalf("查询快照失败: %v", err)
	}
	if len(snapshots) != 2 {
		t.Fatalf("应该有2条快照,实际%d条", len(snapshots))
	}
	if snapshots[0].CapturedAt.Unix() != 200 || snapshots[1].CapturedAt.Unix() != 300 {
		t.Errorf("时间范围过滤不对,实际时间戳=[%d, %d]", snapshots[0].CapturedAt.Unix(), snapshots[1].CapturedAt.Unix())
	}
}

func TestSnapshot_GetOrderedAscending(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// 故意乱序插入,确认查询结果按时间升序返回(BuildCandles依赖这个顺序)。
	for _, ts := range []int64{300, 100, 200} {
		if err := store.RecordSnapshot(ctx, d("100"), d("2"), "onchain", fixedTime(ts)); err != nil {
			t.Fatal(err)
		}
	}

	snapshots, err := store.GetSnapshots(ctx, fixedTime(0), fixedTime(1000))
	if err != nil {
		t.Fatalf("查询快照失败: %v", err)
	}
	if len(snapshots) != 3 {
		t.Fatalf("应该有3条快照,实际%d条", len(snapshots))
	}
	for i, want := range []int64{100, 200, 300} {
		if snapshots[i].CapturedAt.Unix() != want {
			t.Errorf("第%d条 CapturedAt = %d, want %d(应该升序)", i, snapshots[i].CapturedAt.Unix(), want)
		}
	}
}

func TestSnapshot_GetEmptyRangeReturnsEmpty(t *testing.T) {
	store := newTestStore(t)
	snapshots, err := store.GetSnapshots(context.Background(), fixedTime(0), fixedTime(100))
	if err != nil {
		t.Fatalf("空库查询不应该报错: %v", err)
	}
	if len(snapshots) != 0 {
		t.Errorf("应该返回空切片,实际%d条", len(snapshots))
	}
}

func TestSnapshot_CorruptedDataReturnsError(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO price_snapshots (dts_in_atm, atm_in_usdt, source, captured_at) VALUES ('not-a-number', '2', 'onchain', 0)`,
	); err != nil {
		t.Fatalf("写入损坏数据失败: %v", err)
	}

	if _, err := store.GetSnapshots(ctx, fixedTime(0), fixedTime(100)); err == nil {
		t.Fatal("dts_in_atm数据损坏时应该报错,实际没有报错")
	}
}

func TestSnapshot_CorruptedAtmInUsdtReturnsError(t *testing.T) {
	// dts_in_atm 损坏的分支上面已经测过,这里补齐 atm_in_usdt 独立损坏的分支——
	// 两个字段的解析是各自独立的 if,不能只测一个就当另一个也测过了。
	store := newTestStore(t)
	ctx := context.Background()

	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO price_snapshots (dts_in_atm, atm_in_usdt, source, captured_at) VALUES ('100', 'not-a-number', 'onchain', 0)`,
	); err != nil {
		t.Fatalf("写入损坏数据失败: %v", err)
	}

	if _, err := store.GetSnapshots(ctx, fixedTime(0), fixedTime(100)); err == nil {
		t.Fatal("atm_in_usdt数据损坏时应该报错,实际没有报错")
	}
}

func TestGetKline_IntegratesSnapshotsAndBuildCandles(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	for _, tc := range []struct {
		ts    int64
		price string
	}{
		{0, "100"}, {30, "110"}, {65, "90"},
	} {
		if err := store.RecordSnapshot(ctx, d(tc.price), d("1"), "onchain", fixedTime(tc.ts)); err != nil {
			t.Fatal(err)
		}
	}

	candles, err := store.GetKline(ctx, 60*time.Second, fixedTime(0), fixedTime(200))
	if err != nil {
		t.Fatalf("GetKline失败: %v", err)
	}
	if len(candles) != 2 {
		t.Fatalf("应该聚合出2根K线,实际%d根: %+v", len(candles), candles)
	}
	if !candles[0].Open.Equal(d("100")) || !candles[0].Close.Equal(d("110")) {
		t.Errorf("第1根K线不对: %+v", candles[0])
	}
	if !candles[1].Open.Equal(d("90")) {
		t.Errorf("第2根K线不对: %+v", candles[1])
	}
}

func TestGetKline_PropagatesSnapshotQueryError(t *testing.T) {
	// GetKline 内部先调 GetSnapshots 再喂给 BuildCandles,验证 GetSnapshots
	// 失败时错误确实透传出来,而不是被吞掉、返回一个看起来正常的空K线列表。
	store := newTestStore(t)
	ctx := context.Background()

	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO price_snapshots (dts_in_atm, atm_in_usdt, source, captured_at) VALUES ('not-a-number', '2', 'onchain', 0)`,
	); err != nil {
		t.Fatalf("写入损坏数据失败: %v", err)
	}

	if _, err := store.GetKline(ctx, time.Minute, fixedTime(0), fixedTime(100)); err == nil {
		t.Fatal("底层快照数据损坏时GetKline应该报错,实际没有报错")
	}
}
