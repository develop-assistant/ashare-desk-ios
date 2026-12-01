package engine

import (
	"testing"
	"time"
)

func TestChinaClock(t *testing.T) {
	if _, offset := Now().Zone(); offset != 8*60*60 {
		t.Fatalf("Now() 时区偏移 = %d 秒，应为 UTC+8", offset)
	}
	if _, offset := time.Now().In(time.Local).Zone(); offset != 8*60*60 {
		t.Fatalf("time.Local 时区偏移 = %d 秒，应为 UTC+8", offset)
	}

	// iOS 上 Go 把 time.Local 设成 UTC。北京时间 09:30 对应 UTC 01:30，
	// 如果沿用 UTC，交易时段判断会错成凌晨。
	auctionEnd := time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC).In(ChinaLocation)
	if got := auctionEnd.Format("2006-01-02 15:04"); got != "2026-12-01 09:30" {
		t.Fatalf("北京时间 = %s，应为 2026-12-01 09:30", got)
	}
	if !IsMarketSession(auctionEnd) {
		t.Fatalf("北京时间 09:30 应处于交易时段")
	}

	// UTC 仍是 12 月 1 日时，北京时间已经跨到 12 月 2 日。
	crossing := time.Date(2026, 12, 1, 17, 30, 0, 0, time.UTC).In(ChinaLocation)
	if got := crossing.Format("2006-01-02"); got != "2026-12-02" {
		t.Fatalf("跨日后的日期 = %s，应为 2026-12-02", got)
	}

	parsed, ok := ParseDate("2026-12-01")
	if !ok {
		t.Fatalf("ParseDate 解析失败")
	}
	if _, offset := parsed.Zone(); offset != 8*60*60 {
		t.Fatalf("ParseDate 时区偏移 = %d 秒，应为 UTC+8", offset)
	}
}
