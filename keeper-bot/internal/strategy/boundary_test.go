package strategy

import (
	"testing"
)

func TestCheckBreach(t *testing.T) {
	// band: [95, 105],宽度10,tickUnitPct=0.005(0.5%),hops=2 => buffer = 10*0.005*2 = 0.1
	band := Band{Baseline: d("100"), Upper: d("105"), Lower: d("95")}
	tickUnitPct := d("0.005")

	cases := []struct {
		name       string
		livePrice  string
		hops       int
		wantSide   Side
		wantRatio  string // 仅在 wantSide != None 时校验
		checkRatio bool
	}{
		{"价格在区间正中,无操作", "100", 2, None, "", false},
		{"价格正好等于上限,未超出缓冲,不触发", "105", 2, None, "", false},
		{"价格超出上限但小于缓冲阈值,不触发(防插针)", "105.05", 2, None, "", false},
		{"价格正好等于缓冲阈值,触发卖出", "105.1", 2, Sell, "0.01", true},
		{"价格明显超出上限缓冲,触发卖出", "106", 2, Sell, "0.1", true},
		{"价格正好等于下限,未超出缓冲,不触发", "95", 2, None, "", false},
		{"价格低于下限但小于缓冲阈值,不触发", "94.95", 2, None, "", false},
		{"价格正好等于下限缓冲阈值,触发买入", "94.9", 2, Buy, "0.01", true},
		{"价格明显低于下限缓冲,触发买入", "94", 2, Buy, "0.1", true},
		{"极端行情:偏离量超过band宽度本身,比例截断到1", "200", 2, Sell, "1", true},
		{"hops=0时(相当于禁用缓冲直接按边界判断),超出上限即触发", "105.01", 0, None, "", false},
		{"hops为负数,视为禁用,不触发", "200", -1, None, "", false},
		{"1跳缓冲(自定义跳数),阈值减半", "105.06", 1, Sell, "", false}, // buffer=10*0.005*1=0.05, 105.06超出0.06>=0.05
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := CheckBreach(d(tc.livePrice), band, tickUnitPct, tc.hops)
			if result.Side != tc.wantSide {
				t.Fatalf("Side = %v, want %v", result.Side, tc.wantSide)
			}
			if tc.checkRatio && !result.DeviationRatio.Equal(d(tc.wantRatio)) {
				t.Errorf("DeviationRatio = %s, want %s", result.DeviationRatio, tc.wantRatio)
			}
		})
	}
}

func TestCheckBreach_BandWidthZeroOrNegative(t *testing.T) {
	// 区间宽度为0(涨跌幅都设为0)时,任何价格都不应该触发(避免除以0)
	zeroBand := Band{Baseline: d("100"), Upper: d("100"), Lower: d("100")}
	result := CheckBreach(d("150"), zeroBand, d("0.005"), 2)
	if result.Side != None {
		t.Fatalf("零宽度区间应返回 None,实际 = %v", result.Side)
	}

	// 上下限颠倒(配置错误的防御性场景)也不应该 panic 或算出负宽度导致的异常结果
	invertedBand := Band{Baseline: d("100"), Upper: d("95"), Lower: d("105")}
	result2 := CheckBreach(d("150"), invertedBand, d("0.005"), 2)
	if result2.Side != None {
		t.Fatalf("上下限颠倒的异常配置应返回 None,实际 = %v", result2.Side)
	}
}

func TestClampRatio(t *testing.T) {
	cases := []struct {
		name           string
		deviation      string
		bandWidth      string
		want           string
	}{
		{"正常范围内", "5", "10", "0.5"},
		{"恰好等于band宽度", "10", "10", "1"},
		{"超过band宽度,截断为1", "20", "10", "1"},
		{"band宽度为0,返回0避免除0", "5", "0", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := clampRatio(d(tc.deviation), d(tc.bandWidth))
			if !got.Equal(d(tc.want)) {
				t.Errorf("clampRatio = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSide_String(t *testing.T) {
	cases := map[Side]string{Buy: "buy", Sell: "sell", None: "none"}
	for side, want := range cases {
		if got := side.String(); got != want {
			t.Errorf("Side(%d).String() = %s, want %s", side, got, want)
		}
	}
}
