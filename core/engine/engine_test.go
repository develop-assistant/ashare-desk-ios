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
