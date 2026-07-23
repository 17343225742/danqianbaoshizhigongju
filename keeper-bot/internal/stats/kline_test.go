package stats

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal {
	v, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return v
}

func snap(unixSec int64, dtsInAtm string) PriceSnapshot {
	// AtmInUsdt=1 让 DtsInAtm×AtmInUsdt=DtsInAtm，保持桶聚合测试的数值简洁。
	// DTS/USDT 乘法逻辑由 TestBuildCandles_DtsUsdtPrice 单独验证。
	return PriceSnapshot{CapturedAt: time.Unix(unixSec, 0).UTC(), DtsInAtm: d(dtsInAtm), AtmInUsdt: d("1")}
}

func TestBuildCandles_EmptyInput(t *testing.T) {
	if got := BuildCandles(nil, time.Minute); got != nil {
		t.Errorf("空输入应该返回nil,实际%v", got)
	}
	if got := BuildCandles([]PriceSnapshot{snap(0, "100")}, 0); got != nil {
		t.Errorf("period<=0应该返回nil,实际%v", got)
	}
	if got := BuildCandles([]PriceSnapshot{snap(0, "100")}, -time.Minute); got != nil {
		t.Errorf("period为负数应该返回nil,实际%v", got)
	}
}

func TestBuildCandles_SingleBucket(t *testing.T) {
	// period=60s,4个点全部落在同一个桶(bucket=0)内:100(open)->105(high)->98(low)->102(close)
	snapshots := []PriceSnapshot{
		snap(0, "100"),
		snap(10, "105"),
		snap(20, "98"),
		snap(30, "102"),
	}
	candles := BuildCandles(snapshots, time.Minute)
	if len(candles) != 1 {
		t.Fatalf("应该只聚合出1根K线,实际%d根", len(candles))
	}
	c := candles[0]
	if !c.Open.Equal(d("100")) || !c.High.Equal(d("105")) || !c.Low.Equal(d("98")) || !c.Close.Equal(d("102")) {
		t.Errorf("蜡烛 = {Open:%s High:%s Low:%s Close:%s}, want {100 105 98 102}", c.Open, c.High, c.Low, c.Close)
	}
	if c.Timestamp.Unix() != 0 {
		t.Errorf("桶起始时间 = %d, want 0", c.Timestamp.Unix())
	}
}

func TestBuildCandles_MultipleBuckets(t *testing.T) {
	// period=60s:ts=0,30落在桶0;ts=65,90落在桶60;ts=125落在桶120
	snapshots := []PriceSnapshot{
		snap(0, "100"),
		snap(30, "110"),
		snap(65, "108"),
		snap(90, "112"),
		snap(125, "90"),
	}
	candles := BuildCandles(snapshots, time.Minute)
	if len(candles) != 3 {
		t.Fatalf("应该聚合出3根K线,实际%d根: %+v", len(candles), candles)
	}

	if candles[0].Timestamp.Unix() != 0 || !candles[0].Open.Equal(d("100")) || !candles[0].Close.Equal(d("110")) {
		t.Errorf("第1根K线不对: %+v", candles[0])
	}
	if candles[1].Timestamp.Unix() != 60 || !candles[1].Open.Equal(d("108")) || !candles[1].High.Equal(d("112")) || !candles[1].Close.Equal(d("112")) {
		t.Errorf("第2根K线不对: %+v", candles[1])
	}
	if candles[2].Timestamp.Unix() != 120 || !candles[2].Open.Equal(d("90")) || !candles[2].Close.Equal(d("90")) {
		t.Errorf("第3根K线不对: %+v", candles[2])
	}
}

func TestBuildCandles_BucketAlignsToEpochNotToFirstTimestamp(t *testing.T) {
	// 分桶对齐 Unix epoch,不对齐第一条快照的时间——即使查询窗口从任意时刻开始,
	// 同一个时刻在不同查询窗口下都应该落进同一个桶。period=300s(5分钟),
	// ts=310属于epoch下的第2个5分钟桶(300~600),不是从310本身起算的桶。
	candles := BuildCandles([]PriceSnapshot{snap(310, "100")}, 5*time.Minute)
	if len(candles) != 1 {
		t.Fatalf("应该聚合出1根K线,实际%d根", len(candles))
	}
	if candles[0].Timestamp.Unix() != 300 {
		t.Errorf("桶起始时间 = %d, want 300(对齐epoch,不是310)", candles[0].Timestamp.Unix())
	}
}

func TestBuildCandles_DtsUsdtPrice(t *testing.T) {
	// 验证 K线价格 = DtsInAtm × AtmInUsdt（DTS/USDT 美元价）
	snapshots := []PriceSnapshot{
		{CapturedAt: time.Unix(0, 0).UTC(), DtsInAtm: d("0.69"), AtmInUsdt: d("0.025")},
		{CapturedAt: time.Unix(30, 0).UTC(), DtsInAtm: d("0.71"), AtmInUsdt: d("0.026")},
	}
	candles := BuildCandles(snapshots, time.Minute)
	if len(candles) != 1 {
		t.Fatalf("应该只聚合出1根K线,实际%d根", len(candles))
	}
	c := candles[0]
	wantOpen := d("0.69").Mul(d("0.025"))   // 0.01725
	wantClose := d("0.71").Mul(d("0.026"))  // 0.018460
	if !c.Open.Equal(wantOpen) {
		t.Errorf("Open = %s, want %s (DtsInAtm×AtmInUsdt)", c.Open, wantOpen)
	}
	if !c.Close.Equal(wantClose) {
		t.Errorf("Close = %s, want %s (DtsInAtm×AtmInUsdt)", c.Close, wantClose)
	}
}

func TestBuildCandles_FallbackToDtsInAtmWhenAtmInUsdtZero(t *testing.T) {
	// AtmInUsdt=0 时（价格源降级）应退回使用 DtsInAtm，不能输出0
	snapshots := []PriceSnapshot{
		{CapturedAt: time.Unix(0, 0).UTC(), DtsInAtm: d("0.69"), AtmInUsdt: d("0")},
	}
	candles := BuildCandles(snapshots, time.Minute)
	if len(candles) != 1 {
		t.Fatalf("应该聚合出1根K线,实际%d根", len(candles))
	}
	if !candles[0].Open.Equal(d("0.69")) {
		t.Errorf("AtmInUsdt=0 时应退回 DtsInAtm=0.69,实际 %s", candles[0].Open)
	}
}

func TestBuildCandles_SubSecondPeriodReturnsNil(t *testing.T) {
	// period本身>0(通过了顶部的period<=0校验),但换算成整数秒后是0
	// (500ms < 1s),这个分桶粒度没有意义,应该返回nil而不是panic或死循环。
	got := BuildCandles([]PriceSnapshot{snap(0, "100")}, 500*time.Millisecond)
	if got != nil {
		t.Errorf("period换算成秒后为0应该返回nil,实际%v", got)
	}
}

func TestBuildCandles_HighLowTrackedAcrossOutOfOrderMagnitudes(t *testing.T) {
	// 故意用"大数值在前、小数值在后"的顺序,确保 High/Low 判断是数值比较
	// (decimal.GreaterThan/LessThan),不是按字符串字典序比较——如果按字符串比,
	// "9.5"和"10.2"这种量级不同、位数不同的十进制字符串会比出错误的大小关系。
	snapshots := []PriceSnapshot{
		snap(0, "10.2"),
		snap(10, "9.5"),
		snap(20, "10.8"),
		snap(30, "9.1"),
	}
	candles := BuildCandles(snapshots, time.Hour)
	if len(candles) != 1 {
		t.Fatalf("应该聚合出1根K线,实际%d根", len(candles))
	}
	c := candles[0]
	if !c.High.Equal(d("10.8")) {
		t.Errorf("High = %s, want 10.8(数值最大值,不是字符串序最大值)", c.High)
	}
	if !c.Low.Equal(d("9.1")) {
		t.Errorf("Low = %s, want 9.1", c.Low)
	}
	if !c.Open.Equal(d("10.2")) || !c.Close.Equal(d("9.1")) {
		t.Errorf("Open/Close = %s/%s, want 10.2/9.1", c.Open, c.Close)
	}
}
