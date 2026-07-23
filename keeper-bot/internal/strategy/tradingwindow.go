package strategy

import "time"

// beijingOffset 是北京时间相对 UTC 的固定偏移。用固定偏移量而不依赖系统时区数据库,
// 与 DTS.sol 合约自己的做法(常量 BEIJING_OFFSET_SECONDS = 8 hours)保持一致,
// 避免服务器所在地时区配置不同导致基准价/交易时间窗口判断出现偏差。
const beijingOffset = 8 * time.Hour

// TimeSegment 表示一个交易时间段,用"当天从0点开始的分钟数"表示起止(0~1439)。
// 支持跨天段(StartMinute > EndMinute,例如 22:00~次日08:00)。
type TimeSegment struct {
	StartMinute int
	EndMinute   int
}

// IsWithinTradingWindow 判断给定时间(UTC)按北京时间计算,是否落在任一交易时间段内。
// segments 为空时视为"全天不限制"(24小时都在交易时间段内)。
func IsWithinTradingWindow(nowUTC time.Time, segments []TimeSegment) bool {
	if len(segments) == 0 {
		return true
	}
	beijing := nowUTC.Add(beijingOffset)
	minuteOfDay := beijing.Hour()*60 + beijing.Minute()
	for _, seg := range segments {
		if seg.StartMinute <= seg.EndMinute {
			if minuteOfDay >= seg.StartMinute && minuteOfDay < seg.EndMinute {
				return true
			}
		} else {
			// 跨天段,例如 22:00~次日08:00(StartMinute=1320, EndMinute=480)
			if minuteOfDay >= seg.StartMinute || minuteOfDay < seg.EndMinute {
				return true
			}
		}
	}
	return false
}

// BeijingDateKey 返回按北京自然日计算的日期key(北京00:00分界),用于跟 DTS.sol
// 合约自己的日计数器口径对齐。计算方式与 DTS.sol 里 rebalanceDayKey 的算法
// ((ts+8h)/86400)保持一致。
//
// 注意:这**不是**每日基准价该用的分界——基准价按需求要求以北京时间08:00为分界
// (见 BaselineDayKey),两者用途不同,不要混用。
func BeijingDateKey(t time.Time) int64 {
	return t.Add(beijingOffset).Unix() / 86400
}

// BaselineDayKey 返回"以北京时间08:00为一天分界"的自然日key,专门给 Scheduler
// 采集/复用每日基准价使用——不能直接复用 BeijingDateKey(那是北京00:00分界,
// 服务于跟链上合约日计数器对齐的场景,是不同的用途,边界也不一样)。
//
// 08:00 北京时间 = 00:00 UTC,这是关键简化点:UTC 当天日期本身天然就是
// "以北京08:00为分界"的日期编号,不需要再叠加时区偏移量——如果照搬 BeijingDateKey
// 那套 +8h 偏移写法,分界会落在北京00:00而不是08:00,是错的。
func BaselineDayKey(t time.Time) int64 {
	return t.Unix() / 86400
}
