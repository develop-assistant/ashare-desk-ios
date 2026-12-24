package engine

import (
	"time"
)

// A股交易日历。
//
// App 完全离线运行，不依赖 akshare。实际交易日优先从沪深300日线缓存中提取：
// 只要指数有那一天的一根 K 线，它就是交易日。缓存未覆盖的日期退回“工作日减固定假日”。
// 农历节日（春节、清明、端午、中秋）会因年份变化，正式使用前应在设置里的交易日历
// 缓存覆盖到的范围内运行；覆盖范围外只做保守兜底，不会把周末当交易日。

var fixedHolidays = map[string]bool{
	// 2025
	"2025-01-01": true,
	"2025-01-28": true, "2025-01-29": true, "2025-01-30": true, "2025-01-31": true,
	"2025-02-03": true, "2025-02-04": true,
	"2025-04-04": true,
	"2025-05-01": true, "2025-05-02": true, "2025-05-05": true,
	"2025-06-02": true,
	"2025-10-01": true, "2025-10-02": true, "2025-10-03": true, "2025-10-06": true,
	"2025-10-07": true, "2025-10-08": true,
	// 2026
	"2026-01-01": true, "2026-01-02": true,
	"2026-02-16": true, "2026-02-17": true, "2026-02-18": true, "2026-02-19": true,
	"2026-02-20": true, "2026-02-23": true,
	"2026-04-06": true,
	"2026-05-01": true, "2026-05-04": true, "2026-05-05": true,
	"2026-06-19": true,
	"2026-09-25": true,
	"2026-10-01": true, "2026-10-02": true, "2026-10-05": true, "2026-10-06": true,
	"2026-10-07": true, "2026-10-08": true,
	// 2027（国务院办公厅关于2027年部分节假日安排的通知）
	"2027-01-01": true,
	"2027-02-05": true, "2027-02-08": true, "2027-02-09": true, "2027-02-10": true,
	"2027-02-11": true, "2027-02-12": true,
	"2027-04-05": true,
	"2027-05-03": true, "2027-05-04": true, "2027-05-05": true,
	"2027-06-09": true,
	"2027-09-15": true,
	"2027-10-01": true, "2027-10-04": true, "2027-10-05": true, "2027-10-06": true,
	"2027-10-07": true,
}

// TradingCalendar 从指数缓存提取的交易日范围。
type TradingCalendar struct {
	Dates map[string]bool
	First string
	Last  string
}

// LoadTradingCalendar 读取本地沪深300缓存中的真实交易日。
func LoadTradingCalendar(settings Settings) TradingCalendar {
	cal := TradingCalendar{Dates: map[string]bool{}}
	frame := readCache(settings, indexSymbol, 1)
	if frame == nil {
		return cal
	}
	for _, day := range frame.Dates {
		key := dateOnly(day).Format("2006-01-02")
		cal.Dates[key] = true
		if cal.First == "" || key < cal.First {
			cal.First = key
		}
		if cal.Last == "" || key > cal.Last {
			cal.Last = key
		}
	}
	return cal
}

func fixedHoliday(day time.Time) bool {
	key := dateOnly(day).Format("2006-01-02")
	if fixedHolidays[key] {
		return true
	}
	// 元旦、劳动节、国庆的固定日期，覆盖日历表未列出的年份。
	month, date := day.Month(), day.Day()
	if month == time.January && date == 1 {
		return true
	}
	if month == time.May && date <= 3 {
		return true
	}
	if month == time.October && date <= 7 {
		return true
	}
	return false
}

func isTradingDayWithCalendar(cal TradingCalendar, day time.Time) bool {
	day = dateOnly(day)
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return false
	}
	key := day.Format("2006-01-02")
	if len(cal.Dates) > 0 && key >= cal.First && key <= cal.Last {
		return cal.Dates[key]
	}
	return !fixedHoliday(day)
}

// IsTradingDay 判断是否为 A 股交易日。
func IsTradingDay(settings Settings, day time.Time) bool {
	return isTradingDayWithCalendar(LoadTradingCalendar(settings), day)
}

// TradingDaysAfter 统计 (from, to] 之间（不含 from，含 to）的交易日数量。
func TradingDaysAfter(settings Settings, from, to time.Time) int {
	return tradingDaysAfterWithCalendar(LoadTradingCalendar(settings), from, to)
}

func tradingDaysAfterWithCalendar(cal TradingCalendar, from, to time.Time) int {
	from, to = dateOnly(from), dateOnly(to)
	if !to.After(from) {
		return 0
	}
	count := 0
	for cursor := from.AddDate(0, 0, 1); !cursor.After(to); cursor = cursor.AddDate(0, 0, 1) {
		if isTradingDayWithCalendar(cal, cursor) {
			count++
		}
	}
	return count
}

// IsAuctionTime 9:15-9:25 集合竞价。
func IsAuctionTime(now time.Time) bool {
	clock := now.Hour()*60 + now.Minute()
	return clock >= 9*60+15 && clock <= 9*60+25
}

// IsMarketSession 9:15-11:30 或 13:00-15:00。
func IsMarketSession(now time.Time) bool {
	clock := now.Hour()*60 + now.Minute()
	return (clock >= 9*60+15 && clock <= 11*60+30) ||
		(clock >= 13*60 && clock <= 15*60)
}

// NextTradingDay 返回严格晚于 day 的下一个交易日，最多向后找 31 天。
func NextTradingDay(settings Settings, day time.Time) (time.Time, bool) {
	cursor := dateOnly(day)
	for i := 0; i < 32; i++ {
		cursor = cursor.AddDate(0, 0, 1)
		if IsTradingDay(settings, cursor) {
			return cursor, true
		}
	}
	return time.Time{}, false
}

// PreviousTradingDay 返回严格早于 day 的上一个交易日，最多向前找 31 天。
func PreviousTradingDay(settings Settings, day time.Time) (time.Time, bool) {
	cursor := dateOnly(day)
	for i := 0; i < 32; i++ {
		cursor = cursor.AddDate(0, 0, -1)
		if IsTradingDay(settings, cursor) {
			return cursor, true
		}
	}
	return time.Time{}, false
}
