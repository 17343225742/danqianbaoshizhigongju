package strategy

import (
	"testing"
	"time"
)

func mustParseBeijing(t *testing.T, s string) time.Time {
	t.Helper()
	// 输入按北京时间理解,转换成对应的 UTC time.Time(减8小时),
	// 方便测试用例直接写"北京时间几点几分"这种直觉表达。
	loc := time.FixedZone("Asia/Shanghai-fixed", 8*3600)
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	if err != nil {
		t.Fatalf("解析时间失败: %v", err)
	}
	return parsed.UTC()
}

func TestIsWithinTradingWindow(t *testing.T) {
	cases := []struct {
		name        string
		beijingTime string
		segments    []TimeSegment
		want        bool
	}{
		{
			"没配置时间段,全天不限制",
			"2026-07-23 03:00:00",
			nil,
			true,
		},
		{
			"单段8:00-22:00,9点在段内",
			"2026-07-23 09:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 22 * 60}},
			true,
		},
		{
			"单段8:00-22:00,凌晨3点不在段内",
			"2026-07-23 03:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 22 * 60}},
			false,
		},
		{
			"单段8:00-22:00,恰好8:00是开始边界(含)",
			"2026-07-23 08:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 22 * 60}},
			true,
		},
		{
			"单段8:00-22:00,恰好22:00是结束边界(不含)",
			"2026-07-23 22:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 22 * 60}},
			false,
		},
		{
			"多段:8:00-12:00 和 14:00-22:00,13点落在两段之间的空隙",
			"2026-07-23 13:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 12 * 60}, {StartMinute: 14 * 60, EndMinute: 22 * 60}},
			false,
		},
		{
			"多段:8:00-12:00 和 14:00-22:00,15点落在第二段内",
			"2026-07-23 15:00:00",
			[]TimeSegment{{StartMinute: 8 * 60, EndMinute: 12 * 60}, {StartMinute: 14 * 60, EndMinute: 22 * 60}},
			true,
		},
		{
			"跨天段 22:00-次日08:00,23点在段内",
			"2026-07-23 23:00:00",
			[]TimeSegment{{StartMinute: 22 * 60, EndMinute: 8 * 60}},
			true,
		},
		{
			"跨天段 22:00-次日08:00,凌晨2点在段内(跨过午夜)",
			"2026-07-23 02:00:00",
			[]TimeSegment{{StartMinute: 22 * 60, EndMinute: 8 * 60}},
			true,
		},
		{
			"跨天段 22:00-次日08:00,中午12点不在段内",
			"2026-07-23 12:00:00",
			[]TimeSegment{{StartMinute: 22 * 60, EndMinute: 8 * 60}},
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsWithinTradingWindow(mustParseBeijing(t, tc.beijingTime), tc.segments)
			if got != tc.want {
				t.Errorf("IsWithinTradingWindow(%s) = %v, want %v", tc.beijingTime, got, tc.want)
			}
		})
	}
}

func TestBeijingDateKey(t *testing.T) {
	// 北京时间当天 00:00 到 23:59 应该属于同一个 dateKey,跨过午夜后 dateKey +1。
	before := mustParseBeijing(t, "2026-07-23 23:59:59")
	after := mustParseBeijing(t, "2026-07-24 00:00:01")
	sameDay1 := mustParseBeijing(t, "2026-07-23 00:00:01")
	sameDay2 := mustParseBeijing(t, "2026-07-23 12:00:00")

	if BeijingDateKey(before) == BeijingDateKey(after) {
		t.Errorf("跨过北京时间午夜前后应该属于不同 dateKey")
	}
	if BeijingDateKey(sameDay1) != BeijingDateKey(sameDay2) {
		t.Errorf("同一个北京自然日内的两个时间点应该属于同一个 dateKey")
	}
	if BeijingDateKey(after)-BeijingDateKey(before) != 1 {
		t.Errorf("跨天后 dateKey 应该恰好 +1,实际差值 = %d", BeijingDateKey(after)-BeijingDateKey(before))
	}
}

func TestBaselineDayKey(t *testing.T) {
	// 北京07:59:59到08:00:00应该跨过分界(不同key),而BeijingDateKey在这个时刻
	// 应该仍属于同一天——两个函数分界点不同,这个测试专门确认没有搞混。
	before := mustParseBeijing(t, "2026-07-23 07:59:59")
	atBoundary := mustParseBeijing(t, "2026-07-23 08:00:00")

	if BaselineDayKey(before) == BaselineDayKey(atBoundary) {
		t.Errorf("跨过北京08:00前后应该属于不同 BaselineDayKey")
	}
	if BaselineDayKey(atBoundary)-BaselineDayKey(before) != 1 {
		t.Errorf("跨过08:00后 BaselineDayKey 应该恰好+1,实际差值=%d", BaselineDayKey(atBoundary)-BaselineDayKey(before))
	}
	// 同一个"08:00到次日08:00"周期内应该是同一个key。
	sameCycle1 := mustParseBeijing(t, "2026-07-23 08:00:01")
	sameCycle2 := mustParseBeijing(t, "2026-07-23 23:59:59")
	sameCycle3 := mustParseBeijing(t, "2026-07-24 07:59:59")
	if BaselineDayKey(sameCycle1) != BaselineDayKey(sameCycle2) || BaselineDayKey(sameCycle1) != BaselineDayKey(sameCycle3) {
		t.Errorf("同一个北京08:00~次日08:00周期内应该属于同一个 BaselineDayKey")
	}

	// BeijingDateKey 在这个跨08:00的瞬间应该保持不变(它的分界是北京00:00,不是08:00)。
	if BeijingDateKey(before) != BeijingDateKey(atBoundary) {
		t.Errorf("BeijingDateKey 分界是北京00:00,不应该在08:00这个时刻发生变化")
	}
}
