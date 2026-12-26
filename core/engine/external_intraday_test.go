package engine

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

const sinaExternalFixture = `var hq_str_rt_hkHSI="HSI,恒生指数,22512.290,22593.490,22697.410,22512.290,22697.410,103.920,0.460,0.000,0.000,93402677,9508381180,0.000,0.000,28056.100,21714.370,2026/12/24,12:09:49,,,,,,";
var hq_str_rt_hkHSTECH="HSTECH,恒生科技指数,3579.240,3592.580,3639.240,3579.240,3621.780,29.200,0.810,0.000,0.000,30353270.176,792254592,0.000,0.000,6001.020,3367.150,2026/12/24,12:09:14,,,,,,";
var hq_str_hf_HSI="22772.400,,22768.000,22778.000,22777.000,22473.000,12:29:55,22621.000,22627.000,68376,1,2,2026-12-24,恒生指数期货,18998";
var hq_str_hf_NQ="28262.230,,28246.250,28247.500,28389.500,28057.750,02:14:59,28142.500,28215.250,0,1,2,2026-12-25,纳斯达克指数期货,0";
var hq_str_hf_ES="7491.105,,7490.250,7490.500,7499.750,7440.000,02:14:59,7441.500,7454.250,0,4,17,2026-12-25,标普500指数期货,0";
var hq_str_hf_NK="60225.450,,60210.000,60230.000,60310.000,60055.000,04:58:41,60140.000,60170.000,33780,1,1,2026-12-26,日经225指数期货,248";`

func tencentHKFixture(id string, price, prev, high, low float64, timeText string) string {
	fields := make([]string, 40)
	fields[0] = "100"
	fields[1] = "指数"
	fields[2] = id
	fields[3] = formatTestFloat(price)
	fields[4] = formatTestFloat(prev)
	fields[5] = formatTestFloat(prev)
	fields[30] = timeText
	fields[31] = formatTestFloat(price - prev)
	fields[32] = formatTestFloat((price/prev - 1) * 100)
	fields[33] = formatTestFloat(high)
	fields[34] = formatTestFloat(low)
	return `v_hk` + id + `="` + strings.Join(fields, "~") + `";`
}

func formatTestFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func TestExternalBenchmarkMapping(t *testing.T) {
	cases := []struct {
		symbol string
		name   string
		want   string
	}{
		{"513100", "纳指ETF", "NQ"},
		{"513100", "513100", "NQ"},
		{"513500", "标普500ETF", "ES"},
		{"159920", "恒生ETF", "HSI,HSIF"},
		{"159920", "159920", "HSI,HSIF"},
		{"513050", "中概互联ETF", "HSTECH,HSI"},
		{"513130", "恒生科技ETF", "HSTECH,HSIF"},
		{"513999", "恒生ETF", "HSI,HSCEI,HSIF"},
		{"513999", "日经ETF", "NK"},
		{"513999", "德国ETF", ""}, // 没有稳定实时映射，不强行接
		{"510300", "沪深300ETF", ""},
	}
	for _, c := range cases {
		got := strings.Join(externalBenchmarksFor(c.symbol, c.name), ",")
		if got != c.want {
			t.Errorf("%s(%s) benchmarks=%q want %q", c.name, c.symbol, got, c.want)
		}
	}
}

func TestExternalExposuresIncludePendingOrders(t *testing.T) {
	exposures := externalExposures(nil, []PendingOrder{
		{Symbol: "513500", Name: "标普500ETF", Side: "BUY", Qty: 100},
		{Symbol: "510300", Name: "沪深300ETF", Side: "BUY", Qty: 100},
	}, "2026-12-25")
	if len(exposures) != 1 || exposures[0].Symbol != "513500" ||
		strings.Join(exposures[0].Benchmarks, ",") != "ES" || exposures[0].SellableToday {
		t.Fatalf("挂单里的跨境 ETF 应进入外盘检查: %+v", exposures)
	}
}

func TestParseSinaExternalQuotes(t *testing.T) {
	got := parseSinaExternalQuotes(sinaExternalFixture, map[string]bool{
		"HSI": true, "HSTECH": true, "HSIF": true, "NQ": true, "ES": true, "NK": true,
	})
	if len(got) != 6 {
		t.Fatalf("应解析 6 个外盘基准，得到 %d: %+v", len(got), got)
	}
	hsi := got["HSI"]
	if hsi.Price != 22697.410 || hsi.PrevClose != 22593.490 || math.Abs(hsi.ChangePct-(22697.41/22593.49-1)) > 1e-9 {
		t.Errorf("HSI 解析错误: %+v", hsi)
	}
	if hsi.Time != "2026-12-24 12:09:49" || hsi.Source != "新浪港股" {
		t.Errorf("HSI 时间/来源错误: %+v", hsi)
	}
	nq := got["NQ"]
	if nq.Name != "纳指100期货" || nq.Price != 28262.23 || nq.PrevClose != 28142.5 || nq.Time != "2026-12-25 02:14:59" || nq.Source != "新浪期货" {
		t.Errorf("NQ 解析错误: %+v", nq)
	}
	hsif := got["HSIF"]
	if hsif.Price != 22772.4 || hsif.PrevClose != 22621 || hsif.Time != "2026-12-24 12:29:55" {
		t.Errorf("HSIF 解析错误: %+v", hsif)
	}
	// 只需要 NQ 时不应返回其他基准。
	only := parseSinaExternalQuotes(sinaExternalFixture, map[string]bool{"NQ": true})
	if len(only) != 1 {
		t.Errorf("按需过滤失败: %+v", only)
	}
}

func TestParseTencentExternalQuotesFallback(t *testing.T) {
	body := tencentHKFixture("HSI", 22697.410, 22593.490, 22700, 22500, "2026/12/24 18:30:49") +
		tencentHKFixture("HSTECH", 3621.780, 3592.580, 3640, 3570, "2026/12/24 18:30:49") +
		`v_hf_ES="7491.10,0.67,7490.25,7490.50,7499.75,7440.00,02:14:59,7441.50,7454.25,0,4,17,2026-12-25,标普500期货";`
	hk := parseTencentHKExternalQuotes(body, map[string]bool{"HSI": true, "HSTECH": true, "HSCEI": true})
	if len(hk) != 2 {
		t.Fatalf("腾讯港股备用解析数量错误: %+v", hk)
	}
	if hk["HSI"].Price != 22697.41 || hk["HSI"].Source != "腾讯港股" || hk["HSI"].Time != "2026-12-24 18:30:49" {
		t.Errorf("腾讯 HSI 解析错误: %+v", hk["HSI"])
	}
	if math.Abs(hk["HSTECH"].ChangePct-(3621.78/3592.58-1)) > 1e-9 {
		t.Errorf("腾讯 HSTECH 涨跌幅错误: %+v", hk["HSTECH"])
	}
	fut := parseTencentFuturesExternalQuotes(body, map[string]bool{"ES": true})
	if len(fut) != 1 || fut["ES"].Price != 7491.10 || fut["ES"].PrevClose != 7441.50 || fut["ES"].Source != "腾讯期货" {
		t.Errorf("腾讯期货备用解析错误: %+v", fut)
	}
}

func TestExternalQuoteFreshness(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	fresh := ExternalQuote{ID: "NQ", Time: "2026-12-25 09:58:00"}
	if reason := externalQuoteStaleReason(fresh, now, true); reason != "" {
		t.Fatalf("3 分钟内期货行情应新鲜: %s", reason)
	}
	old := ExternalQuote{ID: "NQ", Time: "2026-12-25 09:50:00"}
	if reason := externalQuoteStaleReason(old, now, true); reason == "" {
		t.Fatal("交易时段内超过 3 分钟的期货行情应过期")
	}
	if reason := externalQuoteStaleReason(old, now, false); reason != "" {
		t.Fatalf("非交易时段允许当日旧行情: %s", reason)
	}
	if reason := externalQuoteStaleReason(ExternalQuote{ID: "NQ", Time: "2026-12-24 23:00:00"}, now, false); !strings.Contains(reason, "不是今日") {
		t.Fatalf("昨日行情应过期: %q", reason)
	}
}

func TestBuildExternalAlertsThresholds(t *testing.T) {
	exposures := []crossBorderExposure{
		{Symbol: "513100", Name: "纳指ETF", SellableToday: true, Benchmarks: []string{"NQ"}},
		{Symbol: "159920", Name: "恒生ETF", SellableToday: false, Benchmarks: []string{"HSI", "HSIF"}},
	}
	quotes := map[string]ExternalQuote{
		"NQ":   {ID: "NQ", Price: 27000, PrevClose: 28000, ChangePct: -0.035},
		"HSI":  {ID: "HSI", Price: 9900, PrevClose: 10000, ChangePct: -0.01},
		"HSIF": {ID: "HSIF", Price: 9750, PrevClose: 10000, ChangePct: -0.025},
	}
	alerts := buildExternalAlerts(exposures, quotes)
	if len(alerts) != 2 {
		t.Fatalf("应生成 2 条外盘提醒: %+v", alerts)
	}
	bySymbol := map[string]Alert{}
	for _, a := range alerts {
		bySymbol[a.Symbol] = a
	}
	nq := bySymbol["513100"]
	if nq.Kind != "external_crash" || !nq.T0 || !nq.SellableToday || nq.RiskClass != ETFRiskCrossBorderEquity || !strings.Contains(nq.Message, "外盘急跌") {
		t.Errorf("纳指急跌提醒错误: %+v", nq)
	}
	hsi := bySymbol["159920"]
	if hsi.Kind != "external_crash" || hsi.SellableToday {
		t.Errorf("恒生提醒应按最差基准触发急跌: %+v", hsi)
	}
	if !strings.Contains(hsi.Message, "恒指期货 -2.50%") || !strings.Contains(hsi.Message, "恒生指数 -1.00%") {
		t.Errorf("恒生提醒应列出各基准涨跌: %s", hsi.Message)
	}

	// -1.5% ~ -2.5% 之间为走弱；-1.5% 以内不提醒。
	alerts = buildExternalAlerts(exposures, map[string]ExternalQuote{
		"NQ":   {ID: "NQ", Price: 98.2, PrevClose: 100, ChangePct: -0.018},
		"HSIF": {ID: "HSIF", Price: 9950, PrevClose: 10000, ChangePct: -0.005},
	})
	if len(alerts) != 1 || alerts[0].Kind != "external_weak" || !strings.Contains(alerts[0].Message, "外盘走弱") {
		t.Fatalf("外盘走弱提醒错误: %+v", alerts)
	}
	if extra := buildExternalAlerts(exposures, map[string]ExternalQuote{
		"NQ":   {ID: "NQ", Price: 98.6, PrevClose: 100, ChangePct: -0.014},
		"HSIF": {ID: "HSIF", Price: 9950, PrevClose: 10000, ChangePct: -0.005},
	}); len(extra) != 0 {
		t.Fatalf("未达阈值不应提醒: %+v", extra)
	}
}

func TestIntradayExternalAlertForCrossBorderETF(t *testing.T) {
	pos := Position{
		Symbol: "513100", Name: "纳指ETF", Qty: 100, AvgCost: 1.5, EntryPrice: 1.5,
		Stop: 1.2, Target: 2.0, OpenedOn: "2026-12-24", LastPrice: 1.5, CostTotal: 150,
	}
	desk, _ := setupIntradayDesk(t, []Position{pos})
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	clock := withIntradayClock(t, now)
	origExternal := loadExternalQuotesFn
	t.Cleanup(func() { loadExternalQuotesFn = origExternal })

	etfQuote := freshQuoteAt("513100", "纳指ETF", now, 1.5, 1.5)
	fetchQuotesFn = func([]string) map[string]Quote { return map[string]Quote{"513100": etfQuote} }

	extPct := -0.035
	calls := 0
	loadExternalQuotesFn = func(now time.Time, inSession bool, needed map[string]bool) (map[string]ExternalQuote, string) {
		calls++
		if !needed["NQ"] {
			t.Errorf("应请求 NQ 基准，实际 %+v", needed)
		}
		return map[string]ExternalQuote{
			"NQ": {ID: "NQ", Name: "纳指100期货", Price: 100 * (1 + extPct), PrevClose: 100, ChangePct: extPct, Time: now.Format("2006-01-02 15:04:05"), Source: "测试"},
		}, ""
	}
	hasFreshKind := func(res IntradayResult, kind string) bool {
		for _, a := range res.Fresh {
			if a.Kind == kind {
				return true
			}
		}
		return false
	}

	res := desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "external_crash") {
		t.Fatalf("外盘急跌应生成 external_crash 提醒: fresh=%+v alerts=%+v", res.Fresh, res.Alerts)
	}
	if len(res.ExternalQuotes) != 1 || res.ExternalQuotes[0].ID != "NQ" {
		t.Fatalf("应返回外盘行情: %+v", res.ExternalQuotes)
	}
	if calls != 1 {
		t.Fatalf("应调用一次外盘加载，实际 %d", calls)
	}
	// 同一档提醒不重复。
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "external_crash") {
		t.Fatalf("同一外盘急跌不应立即重复提醒: %+v", res.Fresh)
	}
	// 跌幅扩大但仍在同一档，不重复；回落到走弱档属于新类型，可提醒。
	*clock = now.Add(30 * time.Second)
	extPct = -0.018
	res = desk.Intraday(IntradayOptions{Force: true})
	if !hasFreshKind(res, "external_weak") {
		t.Fatalf("新的外盘走弱档应提醒: %+v", res.Fresh)
	}
	res = desk.Intraday(IntradayOptions{Force: true})
	if hasFreshKind(res, "external_weak") {
		t.Fatalf("外盘走弱不应立即重复提醒: %+v", res.Fresh)
	}
}

func TestNonCrossBorderETFDoesNotLoadExternal(t *testing.T) {
	pos := Position{
		Symbol: "510300", Name: "沪深300ETF", Qty: 100, AvgCost: 4.0, EntryPrice: 4.0,
		Stop: 3.5, Target: 5.0, OpenedOn: "2026-12-24", LastPrice: 4.0, CostTotal: 400,
	}
	desk, _ := setupIntradayDesk(t, []Position{pos})
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, ChinaLocation)
	withIntradayClock(t, now)
	origExternal := loadExternalQuotesFn
	t.Cleanup(func() { loadExternalQuotesFn = origExternal })
	loadExternalQuotesFn = func(time.Time, bool, map[string]bool) (map[string]ExternalQuote, string) {
		t.Fatal("非跨境 ETF 不应加载外盘行情")
		return nil, ""
	}
	fetchQuotesFn = func([]string) map[string]Quote {
		return map[string]Quote{"510300": freshQuoteAt("510300", "沪深300ETF", now, 4.0, 4.05)}
	}
	res := desk.Intraday(IntradayOptions{Force: true})
	if len(res.ExternalQuotes) != 0 || len(res.Fresh) != 0 {
		t.Fatalf("非跨境 ETF 不应有外盘提醒: %+v", res)
	}
}
