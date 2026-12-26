package engine

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func setupIntradayDesk(t *testing.T, positions []Position) (*Desk, Settings) {
	t.Helper()
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range positions {
		if err := store.UpsertPosition(pos); err != nil {
			t.Fatal(err)
		}
	}
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatal(err)
	}
	return desk, s
}

func withIntradayClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	origNow := intradayNow
	origFetch := fetchQuotesFn
	current := start
	intradayNow = func() time.Time { return current }
	t.Cleanup(func() {
		intradayNow = origNow
		fetchQuotesFn = origFetch
	})
	return &current
}

func freshQuoteAt(symbol, name string, now time.Time, price, high float64) Quote {
	return Quote{
		Symbol: symbol, Name: name, Price: price, PrevClose: price, Open: price,
		High: high, Low: price, Time: now.Format("20060102150405"),
	}
}

func TestQuoteTimeAndFreshness(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	if got, ok := quoteTimeValue(Quote{Time: "20261225100000"}); !ok || got.Hour() != 10 {
		t.Fatalf("解析腾讯时间失败: %v %v", got, ok)
	}
	if got, ok := quoteTimeValue(Quote{Time: "2026-12-25 09:59:30"}); !ok || got.Minute() != 59 {
		t.Fatalf("解析新浪时间失败: %v %v", got, ok)
	}
	if _, ok := quoteTimeValue(Quote{Time: "未知"}); ok {
		t.Fatal("无法识别的时间不应解析成功")
	}

	fresh := Quote{Time: "20261225095800"} // 2 分钟前
	if reason := quoteStaleReason(fresh, now, true); reason != "" {
		t.Fatalf("3 分钟内行情应视为新鲜: %s", reason)
	}
	old := Quote{Time: "20261225095500"} // 5 分钟前
	if reason := quoteStaleReason(old, now, true); reason == "" {
		t.Fatal("交易时段内超过 3 分钟的行情应判为过期")
	}
	if reason := quoteStaleReason(old, now, false); reason != "" {
		t.Fatalf("非交易时段手工检查允许当日旧一点的行情: %s", reason)
	}
	yesterday := Quote{Time: "20261224150000"}
	if reason := quoteStaleReason(yesterday, now, false); !strings.Contains(reason, "不是今日") {
		t.Fatalf("昨日行情应判为过期: %q", reason)
	}
	if reason := quoteStaleReason(Quote{Time: ""}, now, true); reason == "" {
		t.Fatal("缺少行情时间应判为不可用")
	}
}

func TestIntradayFiltersStaleQuotesAndOutageAlert(t *testing.T) {
	pos := Position{
		Symbol: "600000", Name: "浦发银行", Qty: 100, AvgCost: 10, EntryPrice: 10,
		Stop: 9.5, Target: 12, OpenedOn: "2026-12-24", LastPrice: 10, CostTotal: 1000,
	}
	desk, _ := setupIntradayDesk(t, []Position{pos})
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	clock := withIntradayClock(t, now)

	// 过期行情：价格已跌破止损，但行情时间超过 3 分钟，不应触发告警，也不应写回账本。
	stale := freshQuoteAt("600000", "浦发银行", now.Add(-5*time.Minute), 9.4, 10.1)
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{"600000": stale} }
	res := desk.Intraday(IntradayOptions{Force: true})
	if len(res.Quotes) != 0 || len(res.StaleQuotes) != 1 {
		t.Fatalf("过期行情应被剔除: quotes=%+v stale=%+v", res.Quotes, res.StaleQuotes)
	}
	if len(res.Fresh) != 0 || res.NeedsNotice {
		t.Fatalf("过期行情不应触发止损提醒: %+v", res.Fresh)
	}
	if p, _ := desk.store.Position("600000"); p.LastPrice != 10 {
		t.Fatalf("过期行情不应覆盖持仓现价: %+v", p)
	}
	if res.QuoteWarning == "" {
		t.Fatal("应返回行情过期提示")
	}

	// 上面那轮过期也算 1 轮无有效行情；再连续 2 轮失败（累计 3 轮）发出一次断流提醒。
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{} }
	for round := 1; round <= 3; round++ {
		*clock = now.Add(time.Duration(round) * 30 * time.Second)
		res = desk.Intraday(IntradayOptions{Force: true})
		if round < 2 {
			if res.QuoteOutage || res.NeedsNotice {
				t.Fatalf("累计不足 3 轮不应触发断流提醒: %+v", res)
			}
			continue
		}
		if round == 2 {
			if !res.QuoteOutage || !res.NeedsNotice || len(res.Fresh) != 1 || res.Fresh[0].Kind != "quote_outage" {
				t.Fatalf("累计第 3 轮应触发一次断流提醒: %+v", res)
			}
			continue
		}
		// 同一轮断流不重复提醒。
		if len(res.Fresh) != 0 || res.NeedsNotice {
			t.Fatalf("同一断流不应连续重复提醒: %+v", res.Fresh)
		}
	}

	// 行情恢复后计数清零；再次连续 3 轮失败可重新提醒。
	recovered := freshQuoteAt("600000", "浦发银行", *clock, 10.1, 10.2)
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{"600000": recovered} }
	res = desk.Intraday(IntradayOptions{Force: true})
	if len(res.Quotes) != 1 || res.QuoteOutage {
		t.Fatalf("恢复行情应正常使用: %+v", res)
	}
	if p, _ := desk.store.Position("600000"); p.LastPrice != 10.1 {
		t.Fatalf("新鲜行情应写回持仓: %+v", p)
	}
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{} }
	for round := 1; round <= 3; round++ {
		*clock = clock.Add(30 * time.Second)
		res = desk.Intraday(IntradayOptions{Force: true})
	}
	if len(res.Fresh) != 1 || res.Fresh[0].Kind != "quote_outage" {
		t.Fatalf("恢复后再次断流应重新提醒: %+v", res.Fresh)
	}
}

func TestHighValueStopRealertAfterRecoveryAndCooldown(t *testing.T) {
	pos := Position{
		Symbol: "600000", Name: "浦发银行", Qty: 100, AvgCost: 10, EntryPrice: 10,
		Stop: 9.5, Target: 12, OpenedOn: "2026-12-24", CostTotal: 1000,
	}
	desk, _ := setupIntradayDesk(t, []Position{pos})
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	clock := withIntradayClock(t, now)

	quote := freshQuoteAt("600000", "浦发银行", now, 9.4, 10.1)
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{"600000": quote} }
	hasFreshKind := func(res IntradayResult, kind string) bool {
		for _, a := range res.Fresh {
			if a.Kind == kind {
				return true
			}
		}
		return false
	}

	res := desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "stop") {
		t.Fatalf("第一次跌破止损应提醒: %+v", res.Fresh)
	}
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "stop") {
		t.Fatalf("同一天同一止损不应立即重复提醒: %+v", res.Fresh)
	}

	// 冷却期内回到止损上方再跌破：不重复提醒。
	*clock = now.Add(2 * time.Minute)
	quote = freshQuoteAt("600000", "浦发银行", *clock, 9.6, 10.1)
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "stop") {
		t.Fatalf("恢复上方不应触发止损: %+v", res.Fresh)
	}
	*clock = now.Add(3 * time.Minute)
	quote = freshQuoteAt("600000", "浦发银行", *clock, 9.4, 10.1)
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "stop") {
		t.Fatalf("冷却期内再次跌破不应重复提醒: %+v", res.Fresh)
	}

	// 冷却期满且价格回到止损上方 0.5% 以上：重新武装；随后再次跌破应提醒。
	*clock = now.Add(11 * time.Minute)
	quote = freshQuoteAt("600000", "浦发银行", *clock, 9.6, 10.1)
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "stop") {
		t.Fatalf("恢复上方不应触发止损: %+v", res.Fresh)
	}
	*clock = now.Add(12 * time.Minute)
	quote = freshQuoteAt("600000", "浦发银行", *clock, 9.4, 10.1)
	res = desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "stop") {
		t.Fatalf("冷却期满并恢复后再次跌破应重新提醒: %+v", res.Fresh)
	}
}

func TestT0ProfitTrailRealertOnNewHigh(t *testing.T) {
	pos := Position{
		Symbol: "518880", Name: "黄金ETF", Qty: 100, AvgCost: 10, EntryPrice: 10,
		Stop: 9.5, Target: 13, OpenedOn: "2026-12-24", CostTotal: 1000,
	}
	desk, _ := setupIntradayDesk(t, []Position{pos})
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	clock := withIntradayClock(t, now)

	quote := freshQuoteAt("518880", "黄金ETF", now, 10.5, 11.2)
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{"518880": quote} }
	hasFreshKind := func(res IntradayResult, kind string) bool {
		for _, a := range res.Fresh {
			if a.Kind == kind {
				return true
			}
		}
		return false
	}

	res := desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "t0_profit_trail") {
		t.Fatalf("第一次利润回吐应提醒: %+v", res.Fresh)
	}
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "t0_profit_trail") {
		t.Fatalf("同一高点不应重复提醒: %+v", res.Fresh)
	}

	// 新高不足 0.5%：不重新提醒。
	*clock = now.Add(2 * time.Minute)
	quote = freshQuoteAt("518880", "黄金ETF", *clock, 10.5, 11.25)
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "t0_profit_trail") {
		t.Fatalf("新高不足 0.5%% 不应重新提醒: %+v", res.Fresh)
	}

	// 新高超过 0.5% 但冷却未满：不提醒；冷却满后再次回吐：提醒。
	*clock = now.Add(3 * time.Minute)
	quote = freshQuoteAt("518880", "黄金ETF", *clock, 10.5, 11.3)
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "t0_profit_trail") {
		t.Fatalf("冷却期内新高不应重新提醒: %+v", res.Fresh)
	}
	*clock = now.Add(11 * time.Minute)
	quote = freshQuoteAt("518880", "黄金ETF", *clock, 10.5, 11.3)
	res = desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "t0_profit_trail") {
		t.Fatalf("新高尚冷却满后应重新提醒: %+v", res.Fresh)
	}
	// 记录的新高应更新为 11.3，同一高点不再提醒。
	if got := desk.store.GetKV(trailHighKey("2026-12-25", "518880")); got != "11.3000" {
		t.Fatalf("利润回吐新高记录=%q want 11.3000", got)
	}
}

func TestAlertLastKeyUsesUnix(t *testing.T) {
	// 防止 key 命名和存储格式回退为不可解析的文本。
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	desk := &Desk{store: store}
	alert := Alert{Kind: "stop", Symbol: "600000", Name: "浦发银行"}
	desk.markAlertSeen("2026-12-25", alert, map[string]Quote{"600000": freshQuoteAt("600000", "浦发银行", now, 9.4, 10.1)}, now)
	if got := store.GetKV(alertLastKey("2026-12-25", alert.Key())); got != strconv.FormatInt(now.Unix(), 10) {
		t.Fatalf("last key=%q", got)
	}
}
