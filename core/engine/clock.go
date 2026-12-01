package engine

import "time"

// ChinaLocation 是 A 股交易时区（UTC+8，无夏令时）。
//
// iOS 上的 Go 运行时会把 time.Local 强制设为 UTC（见 go/src/time/zoneinfo_ios.go）。
// 如果直接依赖 Now()，北京时间的早上 8 点之前会被当成前一天，
// 交易日、集合竞价、交易时段和落盘日期都会错一天。
var ChinaLocation = time.FixedZone("CST", 8*60*60)

func init() {
	// 本 App 只服务 A 股，统一把进程本地时区固定为北京时间。
	// 这样 time.ParseInLocation(..., time.Local) 解析出的 K 线日期也落在 UTC+8。
	time.Local = ChinaLocation
}

// Now 返回北京时间。交易日期、交易时段、记账和计划时间都必须用它。
func Now() time.Time {
	return time.Now().In(ChinaLocation)
}
