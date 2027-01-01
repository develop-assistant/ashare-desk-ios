package engine

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func syntheticFrame(symbol string, n int) *Frame {
	f := NewFrame(symbol)
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.Local)
	for i := 0; i < n; i++ {
		close := 10 + 0.05*float64(i) + 0.4*math.Sin(float64(i)/3)
		open := close - 0.05
		high := close + 0.15
		low := close - 0.18
		volume := 1_000_000 + float64(i%7)*80_000
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, open)
		f.High = append(f.High, high)
		f.Low = append(f.Low, low)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, volume)
		f.Amount = append(f.Amount, (high+low+close)/3*volume)
	}
	return addIndicators(f)
}

func recentFrame(symbol string, n int) *Frame {
	f := NewFrame(symbol)
	start := dateOnly(Now()).AddDate(0, 0, -(n - 1))
	for i := 0; i < n; i++ {
		close := 10 + 0.02*float64(i) + 0.2*math.Sin(float64(i)/4)
		open := close - 0.02
		high := close + 0.1
		low := close - 0.12
		volume := 1_000_000 + float64(i%7)*80_000
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, open)
		f.High = append(f.High, high)
		f.Low = append(f.Low, low)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, volume)
		f.Amount = append(f.Amount, (high+low+close)/3*volume)
	}
	return addIndicators(f)
}

func TestApplySuggestedStopOnlyMovesUp(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	frame := recentFrame("002236", 140)
	saveCache(s, frame)

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.UpsertPosition(Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 100,
		AvgCost: 10, EntryPrice: 10, Stop: 9.5, Target: 12,
		Strategy: "trend", OpenedOn: DateText(frame.Dates[100]),
		CostTotal: 1000, LastPrice: frame.Last("close"),
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	if _, err := ApplySuggestedStop(store, s, "002236"); err != nil {
		t.Fatalf("ApplySuggestedStop: %v", err)
	}
	pos, ok := store.Position("002236")
	if !ok {
		t.Fatalf("持仓丢失")
	}
	if pos.Stop < 9.5 {
		t.Fatalf("止损被放宽: %.2f", pos.Stop)
	}
	if pos.Stop >= frame.Last("close") {
		t.Fatalf("止损 %.2f 不应高于现价 %.2f", pos.Stop, frame.Last("close"))
	}
}

func TestIndicatorsMA20AndATR(t *testing.T) {
	f := syntheticFrame("002236", 100)
	if f.Len() != 100 {
		t.Fatalf("len = %d", f.Len())
	}
	ma := f.Last("MA20")
	want := 0.0
	for _, value := range f.Close[80:] {
		want += value
	}
	want /= 20
	if math.Abs(ma-want) > 1e-9 {
		t.Fatalf("MA20 = %.6f, want %.6f", ma, want)
	}
	if !Valid(f.Last("ATR14")) || f.Last("ATR14") <= 0 {
		t.Fatalf("ATR14 无效: %v", f.Last("ATR14"))
	}
	if !Valid(f.Last("RSI14")) || f.Last("RSI14") < 0 || f.Last("RSI14") > 100 {
		t.Fatalf("RSI14 越界: %v", f.Last("RSI14"))
	}
	if f.Last("PCT20") == 0 {
		t.Fatalf("PCT20 未计算")
	}
}

func TestLimitRateAndLot(t *testing.T) {
	cases := []struct {
		symbol string
		name   string
		rate   float64
		lot    int
	}{
		{"002236", "大华股份", 0.10, 100},
		{"300750", "宁德时代", 0.20, 100},
		{"688981", "中芯国际", 0.20, 200},
		{"002236", "ST大华", 0.05, 100},
		{"830799", "北交样例", 0.30, 100},
	}
	for _, item := range cases {
		if got := LimitRate(item.symbol, item.name); got != item.rate {
			t.Errorf("%s LimitRate = %v, want %v", item.symbol, got, item.rate)
		}
		if got := LotSize(item.symbol); got != item.lot {
			t.Errorf("%s LotSize = %d, want %d", item.symbol, got, item.lot)
		}
	}
}

func TestTradingCost(t *testing.T) {
	s := DefaultSettings()
	buy := TradingCost("BUY", 10, 1000, s)
	sell := TradingCost("SELL", 10, 1000, s)
	if buy <= 0 || sell <= buy {
		t.Fatalf("buy=%v sell=%v", buy, sell)
	}
	if math.Abs(buy-2.0) > 0.1 { // 万 1 佣金 1 元 + 过户费最低 1 元
		t.Fatalf("buy cost = %v", buy)
	}
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	items := store.EnsureWatchlist(DefaultWatchlist)
	if len(items) == 0 {
		t.Fatal("默认自选池未灌入")
	}
	if err := store.UpsertPosition(Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 100,
		AvgCost: 12, Stop: 11, Target: 14, Strategy: "manual",
		OpenedOn: "2026-01-05", EntryPrice: 12, CostTotal: 1205, LastPrice: 12.3,
	}); err != nil {
		t.Fatal(err)
	}
	pnl := 250.0
	store.AddTrade("2026-01-06", "002236", "大华股份", "SELL", 14, 100, 7, &pnl, "manual", "测试")
	if err := store.SetKV("hello", "world"); err != nil {
		t.Fatal(err)
	}
	plan := Plan{AsOf: "2026-01-06", GeneratedAt: "2026-01-05 16:00", Equity: 101000, Cash: 90000}
	if _, err := store.SavePlan(plan.GeneratedAt, "计划正文", plan); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePendingOrders(plan.GeneratedAt, plan.AsOf, []Order{{
		Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100,
		RefPrice: 12, Stop: 11, Target: 14,
	}}); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Position("002236"); !ok {
		t.Fatal("持仓未持久化")
	}
	if got := reopened.GetKV("hello"); got != "world" {
		t.Fatalf("kv = %q", got)
	}
	if _, ok := reopened.LatestPlan(); !ok {
		t.Fatal("计划未持久化")
	}
	if len(reopened.PendingOrders()) != 1 {
		t.Fatalf("挂单数量 = %d", len(reopened.PendingOrders()))
	}
	if loaded, err := LoadSettings(dir); err != nil || loaded.Capital != DefaultSettings().Capital {
		t.Fatalf("settings = %+v err=%v", loaded, err)
	}
	if _, err := filepath.Abs(dir); err != nil {
		t.Fatal(err)
	}
}

func TestRecordTextRequiresPlanAndSupportsWording(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	watchlist := []Watch{{Symbol: "002236", Name: "大华股份", Exchange: "sz", Sector: "AI视觉"}}
	if _, ok := FindWatch(watchlist, "大华股份"); !ok {
		t.Fatal("按名称找不到")
	}
	if _, ok := FindWatch(watchlist, "002236"); !ok {
		t.Fatal("按代码找不到")
	}
	s := DefaultSettings()
	ok, msg := RecordText(store, s, watchlist, "买了 大华股份 100股 12.00 止损 11.00", false)
	if ok {
		t.Fatalf("没有计划时不应允许记账: %s", msg)
	}
	ok, msg = RecordText(store, s, watchlist, "买了 大华股份 100股 12.00 止损 11.00", true)
	if !ok {
		t.Fatalf("强制记账失败: %s", msg)
	}
	pos, exists := store.Position("002236")
	if !exists || pos.Qty != 100 {
		t.Fatalf("持仓 = %+v exists=%v", pos, exists)
	}
	// A股 T+1：当天买入不能当天卖。
	if ok, msg := RecordText(store, s, watchlist, "卖了 大华股份 全部 13.00", false); ok {
		t.Fatalf("当天买入不应允许当天卖出: %s", msg)
	}
	// 把建仓日改成昨天，再卖。
	pos.OpenedOn = DateText(Now().AddDate(0, 0, -1))
	if err := store.UpsertPosition(pos); err != nil {
		t.Fatal(err)
	}
	ok, msg = RecordText(store, s, watchlist, "卖了 大华股份 全部 13.00", false)
	if !ok {
		t.Fatalf("卖出失败: %s", msg)
	}
	if _, exists := store.Position("002236"); exists {
		t.Fatal("卖出后仍有持仓")
	}
}

func TestIntradayAlerts(t *testing.T) {
	positions := []Position{{
		Symbol: "002236", Name: "大华股份", Qty: 100, Stop: 11, Target: 13,
	}}
	quotes := map[string]Quote{
		"002236": {Symbol: "002236", Price: 10.9, PrevClose: 11.5, Open: 11.4, High: 11.4, Low: 10.8},
	}
	alerts := CheckPositionAlerts(positions, quotes)
	if len(alerts) == 0 || alerts[0].Kind != "stop" {
		t.Fatalf("alerts = %+v", alerts)
	}

	quotes["002236"] = Quote{Symbol: "002236", Price: 10.2, PrevClose: 11.5, Open: 10.5, High: 10.6, Low: 10.1}
	alerts = CheckPositionAlerts(positions, quotes)
	if len(alerts) == 0 || alerts[0].Kind != "limit_down_stop" {
		t.Fatalf("跌停告警 = %+v", alerts)
	}

	pending := []PendingOrder{{Symbol: "002236", Name: "大华股份", Side: "BUY", RefPrice: 10, Stop: 9.5}}
	quotes["002236"] = Quote{Symbol: "002236", Price: 10.8, PrevClose: 10.5, Open: 10.8}
	alerts = CheckPendingAlerts(pending, quotes, DefaultSettings())
	if len(alerts) == 0 || alerts[0].Kind != "buy_gap" {
		t.Fatalf("开盘偏离告警 = %+v", alerts)
	}
	lines := AuctionChecklist(pending, quotes, DefaultSettings())
	if len(lines) != 1 {
		t.Fatalf("checklist = %+v", lines)
	}
}

func TestCalendarWeekends(t *testing.T) {
	s := DefaultSettings()
	saturday := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	if IsTradingDay(s, saturday) {
		t.Fatal("周六不应是交易日")
	}
	workday := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	if !IsTradingDay(s, workday) {
		t.Fatal("普通工作日应是交易日")
	}
	if !IsAuctionTime(time.Date(2026, 12, 1, 9, 20, 0, 0, time.Local)) {
		t.Fatal("9:20 应为集合竞价")
	}
	if IsMarketSession(time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)) {
		t.Fatal("午休不应是交易时段")
	}
}

func TestBacktestDeterministic(t *testing.T) {
	frames := map[string]*Frame{
		"002236": syntheticFrame("002236", 180),
		"600938": syntheticFrame("600938", 180),
		"003021": syntheticFrame("003021", 180),
	}
	index := syntheticFrame(indexSymbol, 180)
	s := DefaultSettings()
	a := Simulate(frames, index, s, "", "")
	b := Simulate(frames, index, s, "", "")
	if math.Abs(a.FinalEquity-b.FinalEquity) > 1e-9 || len(a.Trades) != len(b.Trades) {
		t.Fatalf("回测不确定: %+v vs %+v", a.FinalEquity, b.FinalEquity)
	}
	if len(a.EquityCurve) == 0 {
		t.Fatal("权益曲线为空")
	}
}

func TestCalendar2027Holidays(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	holidays := []time.Time{
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 5, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 8, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 9, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 10, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 11, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 12, 0, 0, 0, 0, time.Local),
		time.Date(2027, 4, 5, 0, 0, 0, 0, time.Local),
		time.Date(2027, 5, 3, 0, 0, 0, 0, time.Local),
		time.Date(2027, 5, 4, 0, 0, 0, 0, time.Local),
		time.Date(2027, 5, 5, 0, 0, 0, 0, time.Local),
		time.Date(2027, 6, 9, 0, 0, 0, 0, time.Local),
		time.Date(2027, 9, 15, 0, 0, 0, 0, time.Local),
		time.Date(2027, 10, 1, 0, 0, 0, 0, time.Local),
		time.Date(2027, 10, 4, 0, 0, 0, 0, time.Local),
		time.Date(2027, 10, 5, 0, 0, 0, 0, time.Local),
		time.Date(2027, 10, 6, 0, 0, 0, 0, time.Local),
		time.Date(2027, 10, 7, 0, 0, 0, 0, time.Local),
	}
	for _, day := range holidays {
		if IsTradingDay(s, day) {
			t.Errorf("%s 应为休市日", DateText(day))
		}
	}
	if !IsTradingDay(s, time.Date(2027, 2, 15, 0, 0, 0, 0, time.Local)) {
		t.Fatal("2027-02-15 春节后首个工作日应开市")
	}
}

func TestRangeSignalBlocksDowntrendBelowMA60(t *testing.T) {
	f := NewFrame("002236")
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.Local)
	// 先涨后阴跌，跌破 MA60 之后在 20 日区间下沿收小阳线。
	for i := 0; i < 90; i++ {
		close := 20.0
		if i < 40 {
			close = 18.0 + 0.1*float64(i)
		} else {
			close = 22.0 - 0.12*float64(i-40)
		}
		open := close + 0.05
		if i == 89 {
			open = close - 0.1
		}
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, open)
		f.High = append(f.High, close+0.2)
		f.Low = append(f.Low, close-0.2)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	data := addIndicators(f)
	if sig := RangeSignal(data, "002236", "大华股份", "AI视觉"); sig != nil {
		t.Fatalf("跌破 MA60 的阴跌股不应触发区间低吸: %+v", sig)
	}
	market := MarketState{Trend: "sideways", Scale: 0.8, AllowNew: true}
	if sig := BestSignal(data, "002236", "大华股份", "AI视觉", market); sig != nil && sig.Strategy == "range" {
		t.Fatalf("个股空头趋势不应触发 range 信号: %+v", sig)
	}
}

func TestRangeSignalBlocksPrior60DayLowBreakdown(t *testing.T) {
	f := NewFrame("002236")
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.Local)
	// 前 60 根在 10.0~11.0 震荡（高点都在 MA60 上方）；最后一根守住 MA60*0.98 和 MA20*0.94，
	// 但盘中最低价刺破前 60 日低点 1% 以上（9.80 < 10.0*0.99），应被 priorLow60 拦截。
	for i := 0; i < 90; i++ {
		close := 10.4 + 0.1*math.Sin(float64(i)/4)
		open := close - 0.02
		high := 10.8
		low := 10.1
		if i == 89 {
			open = 10.20
			close = 10.30
			high = 10.40
			low = 9.80
		}
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, open)
		f.High = append(f.High, high)
		f.Low = append(f.Low, low)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	data := addIndicators(f)
	if sig := RangeSignal(data, "002236", "大华股份", "AI视觉"); sig != nil {
		t.Fatalf("跌破前 60 日低点 1%% 以上不应触发区间低吸: %+v", sig)
	}
}

func TestSimulateWithWatchlistPreservesSectors(t *testing.T) {
	frames := map[string]*Frame{
		"111111": syntheticFrame("111111", 100),
		"222222": syntheticFrame("222222", 100),
	}
	wl := []Watch{
		{Symbol: "111111", Name: "甲科技", Sector: "科技"},
		{Symbol: "222222", Name: "乙医药", Sector: "医药"},
	}
	resolved := watchlistFromFrames(frames, wl)
	sectors := map[string]string{}
	for _, w := range resolved {
		sectors[w.Symbol] = w.Sector
	}
	if sectors["111111"] != "科技" || sectors["222222"] != "医药" {
		t.Fatalf("回测自选池未保留真实板块: %+v", resolved)
	}
	// 传入项缺字段时不能覆盖已知默认名称和板块。
	partial := watchlistFromFrames(map[string]*Frame{
		"600036": syntheticFrame("600036", 100),
		"002236": syntheticFrame("002236", 100),
	}, []Watch{{Symbol: "600036"}, {Symbol: "002236", Sector: "自定义板块"}})
	bySymbol := map[string]Watch{}
	for _, w := range partial {
		bySymbol[w.Symbol] = w
	}
	if bySymbol["600036"].Name != "招商银行" || bySymbol["600036"].Sector != "金融" {
		t.Fatalf("空字段覆盖了默认元数据: %+v", bySymbol["600036"])
	}
	if bySymbol["002236"].Sector != "自定义板块" {
		t.Fatalf("显式板块未生效: %+v", bySymbol["002236"])
	}
	// 未知代码不应全部挤进同一个默认板块。
	unknownResolved := watchlistFromFrames(map[string]*Frame{
		"999991": syntheticFrame("999991", 100),
		"999992": syntheticFrame("999992", 100),
	}, nil)
	if unknownResolved[0].Sector == unknownResolved[1].Sector {
		t.Fatalf("未知代码不应被合并到同一板块: %+v", unknownResolved)
	}
}

func TestTrendRunnerAfterHalfTakenSkipsMA20Exit(t *testing.T) {
	s := DefaultSettings()
	f := syntheticFrame("002236", 100)
	idx := f.Len() - 1
	// 构造跌破 MA20 且 MACD 死叉的最后一根 K 线，但仍高于保护性止损。
	f.Ind["MA20"][idx] = 20.0
	f.Ind["DIF"][idx] = 0.1
	f.Ind["DEA"][idx] = 0.2
	f.Close[idx] = 19.5

	pos := Position{
		Symbol: "002236", Name: "大华股份", Qty: 100,
		EntryPrice: 18.0, Stop: 18.5, Target: 22.0,
		Strategy: "trend", HalfTaken: true, OpenedOn: DateText(f.Dates[60]),
	}
	exits := PlanExits(map[string]*Frame{"002236": f}, []Position{pos}, s)
	if len(exits) != 0 {
		t.Fatalf("已减半仓且未触及移动止损时，不应被 MA20+MACD 提前全清: %+v", exits)
	}
	// 没减半仓时仍应按趋势破坏规则离场。
	pos.HalfTaken = false
	exits = PlanExits(map[string]*Frame{"002236": f}, []Position{pos}, s)
	if len(exits) != 1 || exits[0].ExitKind != "trend" {
		t.Fatalf("未减半仓时应触发 trend 离场: %+v", exits)
	}
}

func TestAssessOverseasThresholds(t *testing.T) {
	mild := AssessOverseas(map[string]float64{"恒生": -0.013})
	if mild.BlockProTrend || mild.Scale != 0.6 {
		t.Fatalf("恒生单日 -1.3%% 应仅降仓到 0.6 而不直接封杀顺势: %+v", mild)
	}
	crash := AssessOverseas(map[string]float64{"恒生": -0.022, "标普": -0.019})
	if !crash.BlockProTrend || crash.Scale != 0.5 {
		t.Fatalf("双指数均跌超 -1.8%% 应触发 BlockProTrend 与 0.5 降仓: %+v", crash)
	}
}

func TestScreenFiltersBoardsAndIncludesETFs(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.AllowChiNext = false
	s.AllowSTAR = false
	s.ScreenIncludeETFs = true
	s.ScreenMinHistory = 120
	s.ScreenMinListingDays = 60
	s.ScreenMinAmount = 1_000_000
	s.ScreenMaxVol = 1.0
	s.ScreenMaxCorr = 1.0
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}

	// 准备离线缓存：指数、1只主板自选、1只非自选主板候选(600519)、创业板(300750)、科创板(688981)、非自选商品ETF(159985)。
	saveCache(s, recentFrame("000300", 140))
	saveCache(s, recentFrame("600036", 140))
	saveCache(s, recentFrame("600519", 140))
	saveCache(s, recentFrame("300750", 140))
	saveCache(s, recentFrame("688981", 140))
	saveCache(s, recentFrame("159985", 140))

	if err := writeScreenUniverseCache(s, universeCache{
		AsOf: Now(), Label: "沪深300+中证500", Source: "测试",
		Members: append([]Watch{
			{Symbol: "600519", Name: "贵州茅台", Exchange: "sh", Sector: "白酒"},
			{Symbol: "300750", Name: "宁德时代", Exchange: "sz", Sector: "电池"},
			{Symbol: "688981", Name: "中芯国际", Exchange: "sh", Sector: "半导体"},
		}, testMembers(600, 601000)...),
	}); err != nil {
		t.Fatal(err)
	}

	desk, err := NewDesk(s.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := desk.Screen(ScreenOptions{Days: 100, Top: 10, Limit: 40})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range res.Passed {
		got[c.Symbol] = true
	}
	if !got["159985"] || !got["600519"] {
		t.Fatalf("应包含非自选 ETF(159985) 与主板候选: passed=%+v rejected=%+v", res.Passed, res.Rejected)
	}
	if got["300750"] || got["688981"] || got["588000"] || got["159915"] {
		t.Fatalf("关闭创业板/科创板后不应通过 300/688 及相关 ETF 候选: passed=%+v", res.Passed)
	}
}

func TestScanIdempotentWhenRepeatedSameDay(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.MinEV = 0
	s.MinR = 1.0
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	end := dateOnly(Now())
	mkBull := func(sym string) *Frame {
		f := NewFrame(sym)
		start := end.AddDate(0, 0, -259)
		for i := 0; i < 260; i++ {
			c := 5.0 + 0.025*float64(i) + 0.35*math.Sin(float64(i)/3)
			f.Dates = append(f.Dates, start.AddDate(0, 0, i))
			f.Open = append(f.Open, c-0.02)
			f.High = append(f.High, c+0.12)
			f.Low = append(f.Low, c-0.12)
			f.Close = append(f.Close, c)
			f.Volume = append(f.Volume, 5_000_000)
			f.Amount = append(f.Amount, c*5_000_000)
		}
		return addIndicators(f)
	}
	saveCache(s, mkBull("000300"))
	saveCache(s, mkBull("518880"))

	desk, err := NewDesk(s.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	opts := ScanOptions{Symbols: []string{"518880"}, AutoPaper: true, Mock: true}
	p1, _, err := desk.Scan(opts)
	if err != nil {
		t.Fatalf("第 1 次扫描失败: %v", err)
	}
	if len(p1.Entries) != 1 || p1.Entries[0].Symbol != "518880" {
		t.Fatalf("第 1 次扫描应产出 518880 买单: entries=%+v blocked=%v", p1.Entries, p1.Blocked)
	}
	p2, _, err := desk.Scan(opts)
	if err != nil {
		t.Fatalf("第 2 次扫描失败: %v", err)
	}
	p3, _, err := desk.Scan(opts)
	if err != nil {
		t.Fatalf("第 3 次扫描失败: %v", err)
	}
	if len(p2.Entries) != len(p1.Entries) || len(p3.Entries) != len(p1.Entries) {
		t.Fatalf("同一行情日重复点击生成计划结果不稳定: p1=%+v p2=%+v p3=%+v", p1.Entries, p2.Entries, p3.Entries)
	}
	if p2.Entries[0].Symbol != p1.Entries[0].Symbol || p2.Entries[0].Qty != p1.Entries[0].Qty ||
		p3.Entries[0].Symbol != p1.Entries[0].Symbol || p3.Entries[0].Qty != p1.Entries[0].Qty {
		t.Fatalf("重复扫描股数或标的跳变: p1=%+v p2=%+v p3=%+v", p1.Entries[0], p2.Entries[0], p3.Entries[0])
	}
	if pending := desk.Store().PendingOrders(); len(pending) != 1 || pending[0].Symbol != "518880" {
		t.Fatalf("重复扫描后模拟挂单应保持稳定 1 笔: %+v", pending)
	}
}

func testWeekdayCalendar(start string, n int) (TradingCalendar, []string) {
	day, _ := ParseDate(start)
	cal := TradingCalendar{Dates: map[string]bool{}}
	days := make([]string, 0, n)
	for len(days) < n {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			key := DateText(day)
			cal.Dates[key] = true
			if cal.First == "" || key < cal.First {
				cal.First = key
			}
			if key > cal.Last {
				cal.Last = key
			}
			days = append(days, key)
		}
		day = day.AddDate(0, 0, 1)
	}
	return cal, days
}

func volumeRatioFrame(symbol string, ratio float64) *Frame {
	f := NewFrame(symbol)
	f.Dates = append(f.Dates, time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local))
	f.Close = append(f.Close, 57.0)
	f.Ind["VOL_RATIO"] = []float64{ratio}
	return f
}

func TestTimeStopReentryGateUsesFailureZoneAndBreakoutEvidence(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	cal, days := testWeekdayCalendar("2026-12-24", 18)
	lastSells := lastSellBySymbol([]Trade{{
		ID: 1, TS: days[0], Symbol: "601318", Name: "中国平安",
		Side: "SELL", Price: 54.56, Qty: 100, Strategy: "swing",
		ExitKind: "time", ExitATR: 1.0,
		Note: "时间止损",
	}})
	// 失败区间 = 54.56 ± max(ATR 1.0, 3% = 1.64) = [52.92, 56.20]。
	swingSig := Signal{Symbol: "601318", Name: "中国平安", Strategy: "swing", Price: 55.00}
	// 卖出后第 5 个交易日仍在原价附近：拦截（旧补丁在这一天已经过期）。
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", swingSig, nil, s); !gate.Blocked {
		t.Fatalf("时间止损后第 5 个交易日同区间 swing 应被拦截: %+v", gate)
	}
	// 观察窗口最后一天仍拦截。
	if gate := timeStopReentryGate(lastSells, cal, days[15], "601318", swingSig, nil, s); !gate.Blocked {
		t.Fatalf("观察窗口内同区间 swing 应被拦截: %+v", gate)
	}
	// 超过观察窗口后恢复正常评估。
	if gate := timeStopReentryGate(lastSells, cal, days[16], "601318", swingSig, nil, s); gate.Blocked || gate.Strict {
		t.Fatalf("超过观察窗口后不应继续拦截: %+v", gate)
	}
	// trend 在失败区间内也不能无条件豁免。
	trendInZone := Signal{Symbol: "601318", Name: "中国平安", Strategy: "trend", Price: 55.00}
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", trendInZone, volumeRatioFrame("601318", 1.5), s); !gate.Blocked {
		t.Fatalf("失败区间内的 trend 仍应拦截: %+v", gate)
	}
	// 站上失败区间上沿但量能不足：拦截。
	trendBreakout := Signal{Symbol: "601318", Name: "中国平安", Strategy: "trend", Price: 57.00}
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", trendBreakout, volumeRatioFrame("601318", 1.0), s); !gate.Blocked {
		t.Fatalf("突破但量比不足应拦截: %+v", gate)
	}
	// 非趋势策略即便价格站上区间也不放行。
	swingAbove := Signal{Symbol: "601318", Name: "中国平安", Strategy: "swing", Price: 57.00}
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", swingAbove, volumeRatioFrame("601318", 1.5), s); !gate.Blocked {
		t.Fatalf("非趋势突破不应放行: %+v", gate)
	}
	// 放量趋势突破：允许，但标记严格模式（半仓 + 更高 EV）。
	gate := timeStopReentryGate(lastSells, cal, days[5], "601318", trendBreakout, volumeRatioFrame("601318", 1.5), s)
	if gate.Blocked || !gate.Strict {
		t.Fatalf("放量趋势突破应进入严格再入场: %+v", gate)
	}
	// 已跌破失败区间下沿：按普通规则重新评估，不再算同价重买。
	belowZone := Signal{Symbol: "601318", Name: "中国平安", Strategy: "swing", Price: 52.50}
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", belowZone, nil, s); gate.Blocked || gate.Strict {
		t.Fatalf("跌离失败区间后应按普通规则评估: %+v", gate)
	}
}
