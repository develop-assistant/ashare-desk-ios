package engine

import (
	"math"
	"strings"
	"testing"
)

func TestTimeStopRequiresNoProgressDuringHolding(t *testing.T) {
	s := DefaultSettings()
	f := flatPriceFrame("601318", 10, 40)
	idx := f.Len() - 1
	f.Close[idx] = 10.05
	pos := Position{
		Symbol: "601318", Name: "中国平安", Qty: 100,
		EntryPrice: 10, AvgCost: 10, Stop: 9, Target: 11.2,
		Strategy: "swing", OpenedOn: DateText(f.Dates[idx-12]),
	}
	exits := PlanExits(map[string]*Frame{"601318": f}, []Position{pos}, s)
	if len(exits) != 1 || exits[0].ExitKind != "time" {
		t.Fatalf("持有 12 日且期间最高浮盈不足 1.5%% 应时间止损: %+v", exits)
	}
	if !strings.Contains(exits[0].Reason, "无明显进展") {
		t.Fatalf("时间止损原因应说明无进展: %s", exits[0].Reason)
	}

	// 持仓期间曾经走出过 3% 浮盈，后来回落到成本附近：不按时间止损处理，
	// 避免把正常震荡当“没进展”卖掉，随后又在同价买回。
	f.High[idx-5] = 10.30
	exits = PlanExits(map[string]*Frame{"601318": f}, []Position{pos}, s)
	if len(exits) != 0 {
		t.Fatalf("持仓期最高浮盈达到 1.5%% 后不应触发时间止损: %+v", exits)
	}
}

func TestExitMetaRecordedOnSimulatedTimeStopSell(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	f := flatPriceFrame("601318", 10, 40)
	idx := f.Len() - 1
	if err := store.UpsertPosition(Position{
		Symbol: "601318", Name: "中国平安", Sector: "金融", Qty: 100,
		EntryPrice: 10, AvgCost: 10, CostTotal: 1005, Stop: 9, Target: 11.2,
		Strategy: "swing", OpenedOn: DateText(f.Dates[idx-12]), LastPrice: 10,
	}); err != nil {
		t.Fatal(err)
	}
	planAsof := DateText(f.Dates[idx-1])
	if err := store.SavePendingOrders("2026-12-23 15:04", planAsof, []Order{{
		Symbol: "601318", Name: "中国平安", Side: "SELL", Qty: 100,
		RefPrice: 10, Strategy: "swing", ExitKind: "time",
		Reason: "持有12个交易日仍无明显进展，时间止损",
	}}); err != nil {
		t.Fatal(err)
	}
	logs := FillPendingOrders(store, map[string]*Frame{"601318": f}, s)
	if len(logs) == 0 {
		t.Fatal("模拟卖出没有产生日志")
	}
	trades := store.Trades(1)
	if len(trades) != 1 || trades[0].Side != "SELL" {
		t.Fatalf("没有生成模拟卖出成交: %+v", trades)
	}
	tr := trades[0]
	if tr.ExitKind != "time" || !strings.Contains(tr.ExitReason, "时间止损") {
		t.Fatalf("模拟卖出未写入结构化时间止损原因: %+v", tr)
	}
	if tr.EntryPrice != 10 || tr.ExitATR <= 0 || tr.HoldHigh <= 0 || tr.HeldDays != 12 {
		t.Fatalf("模拟卖出上下文不完整: %+v", tr)
	}
}

func TestRecordSellRecordsStructuredTimeStopMeta(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	f := flatPriceFrame("601318", 10, 40)
	saveCache(s, f)
	idx := f.Len() - 1
	today := DateText(f.Dates[idx])
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPosition(Position{
		Symbol: "601318", Name: "中国平安", Sector: "金融", Qty: 100,
		EntryPrice: 10, AvgCost: 10, CostTotal: 1005, Stop: 9, Target: 11.2,
		Strategy: "swing", OpenedOn: DateText(f.Dates[idx-12]), LastPrice: 10,
	}); err != nil {
		t.Fatal(err)
	}
	// 计划在卖出前生成；哪怕之后又重复生成过新计划，也应能从历史计划里找到这笔退出原因。
	if _, err := store.SavePlan("2026-12-23 15:04", "plan", Plan{
		AsOf: DateText(f.Dates[idx-1]),
		Exits: []Order{{
			Symbol: "601318", Name: "中国平安", Side: "SELL", Qty: 100,
			ExitKind: "time", Reason: "持有12个交易日仍无明显进展，时间止损",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePlan("2026-12-24 15:04", "newer plan", Plan{AsOf: today}); err != nil {
		t.Fatal(err)
	}
	ok, msg := recordSell(store, s, []Watch{{Symbol: "601318", Name: "中国平安"}},
		[]string{"卖", "中国平安", "全部", "10.05"}, today)
	if !ok {
		t.Fatalf("手工卖出失败: %s", msg)
	}
	tr := store.Trades(1)[0]
	if tr.ExitKind != "time" || !strings.Contains(tr.Note, "时间止损") {
		t.Fatalf("手工卖出未识别历史计划中的时间止损: %+v", tr)
	}
	if tr.EntryPrice != 10 || tr.ExitATR <= 0 || tr.HoldHigh <= 0 || tr.HeldDays != 12 {
		t.Fatalf("手工卖出上下文不完整: %+v", tr)
	}
}

func TestLegacyTimeStopEnrichedFromPlanHistoryAndBlocksReentry(t *testing.T) {
	trades := []Trade{
		{ID: 1, TS: "2026-12-10", Symbol: "601318", Name: "中国平安", Side: "BUY", Price: 54.00, Qty: 100, Strategy: "swing", Note: "模拟盘撮合"},
		{ID: 2, TS: "2026-12-24", Symbol: "601318", Name: "中国平安", Side: "SELL", Price: 54.56, Qty: 100, Strategy: "swing", Note: "手工卖出"},
	}
	plans := []StoredPlan{{
		ID: 1, Plan: Plan{
			AsOf: "2026-12-23",
			Exits: []Order{{
				Symbol: "601318", Name: "中国平安", Side: "SELL", Qty: 100,
				ExitKind: "time", Reason: "持有12个交易日仍无明显进展，时间止损",
			}},
		},
	}}
	out := enrichTradeExitMeta(trades, plans)
	if len(out) != 2 || out[1].ExitKind != "time" || out[1].EntryPrice != 54 {
		t.Fatalf("旧账本卖出应能从历史计划补全时间止损与开仓价: %+v", out)
	}
	cal, days := testWeekdayCalendar("2026-12-24", 8)
	lastSells := lastSellBySymbol(out)
	sig := Signal{Symbol: "601318", Name: "中国平安", Strategy: "swing", Price: 55.00}
	if gate := timeStopReentryGate(lastSells, cal, days[5], "601318", sig, nil, DefaultSettings()); !gate.Blocked {
		t.Fatalf("旧账本补全后，12/31 同区间再入场应被拦截: %+v", gate)
	}
}

func TestSelectEntriesReentryNeedsHigherEVAndHalvesSize(t *testing.T) {
	baseSettings := func() Settings {
		s := DefaultSettings()
		s.DataDir = t.TempDir()
		s.MinEV = 90
		s.MinR = 1.0
		s.MinStopPct = 0.02
		s.MaxStopPct = 0.08
		s.TopN = 5
		s.MaxNewPerDay = 5
		s.MaxPositions = 5
		s.MaxGross = 1
		s.MaxSector = 1
		s.CashFloor = 0
		s.LiquidityMaxPct = 1
		return s
	}
	frames := map[string]*Frame{"601318": syntheticFrame("601318", 140)}
	account := Account{Cash: 100000, LastEquity: 100000}
	market := MarketState{Trend: "uptrend", Scale: 1, AllowNew: true}
	base := Signal{
		Symbol: "601318", Name: "中国平安", Sector: "金融", Strategy: "trend",
		Score: 90, Price: 10, Stop: 9.5, Target: 12, Sleeve: SleeveStock,
	}
	// Score 90 + 盈亏比 4 的 EV 约为 93.6：普通门槛 90 通过。
	s := baseSettings()
	normal, blocked := SelectEntries([]Signal{base}, frames, nil, account, market, s, nil, nil, nil, "")
	if len(normal) != 1 {
		t.Fatalf("普通信号应通过: entries=%+v blocked=%v", normal, blocked)
	}
	// 时间止损后再入场 EV 门槛提高 5：93.6 < 95，拦截。
	strictEV := base
	strictEV.reentryEVBonus = 5
	entries, blocked := SelectEntries([]Signal{strictEV}, frames, nil, account, market, s, nil, nil, nil, "")
	if len(entries) != 0 || len(blocked) == 0 || !strings.Contains(blocked[0], "时间止损后再入场") {
		t.Fatalf("再入场 EV 门槛应提高: entries=%+v blocked=%v", entries, blocked)
	}
	// 半仓：同样条件下股数明显小于普通信号，并写入风险提示。
	half := base
	half.reentryHalf = true
	halfEntries, blocked := SelectEntries([]Signal{half}, frames, nil, account, market, s, nil, nil, nil, "")
	if len(halfEntries) != 1 {
		t.Fatalf("半仓再入场应通过: entries=%+v blocked=%v", halfEntries, blocked)
	}
	if halfEntries[0].Qty >= normal[0].Qty {
		t.Fatalf("再入场应小于普通仓位: half=%d normal=%d", halfEntries[0].Qty, normal[0].Qty)
	}
	if !strings.Contains(halfEntries[0].RiskNote, "50%") {
		t.Fatalf("再入场订单应带半仓提示: %q", halfEntries[0].RiskNote)
	}
	if math.Abs(float64(normal[0].Qty)/math.Max(float64(halfEntries[0].Qty), 1)-2) > 0.2 {
		t.Fatalf("再入场应为普通仓位的一半: half=%d normal=%d", halfEntries[0].Qty, normal[0].Qty)
	}
}

func TestDecideTimeStopReentryBlocksInZoneAndAllowsVolumeBreakoutHalf(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.MinEV = 0
	s.MinR = 1.0
	index := bullFrame("000300", 260)
	gold := bullFrame("518880", 260)
	watchlist := []Watch{{Symbol: "518880", Name: "黄金ETF", Exchange: "sh", Sector: "ETF-黄金", Sleeve: SleeveETF}}
	run := func(frame *Frame, trades []Trade) DecideResult {
		return Decide(DecideArgs{
			Frames:    map[string]*Frame{"518880": frame},
			Index:     index,
			Watchlist: watchlist,
			Trades:    trades,
			Account:   Account{Cash: 100000, PeakEquity: 100000, LastEquity: 100000},
			Settings:  s,
			External:  NoExternal(),
		})
	}

	baseline := run(gold, nil)
	if len(baseline.Plan.Entries) != 1 || baseline.Plan.Entries[0].Symbol != "518880" {
		t.Fatalf("基线应产出 518880 买单: entries=%+v blocked=%v", baseline.Plan.Entries, baseline.Plan.Blocked)
	}
	price := baseline.Plan.Entries[0].RefPrice
	if price <= 0 {
		price = gold.Close[gold.Len()-1]
	}
	sellDay := DateText(index.Dates[index.Len()-6])
	inZone := []Trade{
		{ID: 1, TS: DateText(index.Dates[index.Len()-30]), Symbol: "518880", Name: "黄金ETF", Side: "BUY", Price: price, Qty: 100, Strategy: "etf_trend"},
		{ID: 2, TS: sellDay, Symbol: "518880", Name: "黄金ETF", Side: "SELL", Price: price, Qty: 100, Strategy: "etf_trend", Note: "时间止损", ExitKind: "time", ExitATR: price * 0.05},
	}
	blocked := run(gold, inZone)
	if len(blocked.Plan.Entries) != 0 {
		t.Fatalf("时间止损后仍在失败区间不应再入场: %+v", blocked.Plan.Entries)
	}
	foundBlock := false
	for _, item := range blocked.Plan.Blocked {
		if strings.Contains(item, "失败区间") && strings.Contains(item, "时间止损") {
			foundBlock = true
		}
	}
	if !foundBlock {
		t.Fatalf("缺少时间止损后再入场的失败区间拦截说明: %v", blocked.Plan.Blocked)
	}

	// 放量站上失败区间上沿：允许 trend/etf_trend 再入场，但首笔半仓。
	breakout := bullFrame("518880", 260)
	last := breakout.Len() - 1
	breakout.Volume[last] = 12_000_000
	breakout.Amount[last] = breakout.Close[last] * breakout.Volume[last]
	breakout = addIndicators(breakout)
	anchor := breakout.Close[last] * 0.88
	trades := []Trade{
		{ID: 1, TS: DateText(index.Dates[index.Len()-30]), Symbol: "518880", Name: "黄金ETF", Side: "BUY", Price: anchor, Qty: 100, Strategy: "etf_trend"},
		{ID: 2, TS: sellDay, Symbol: "518880", Name: "黄金ETF", Side: "SELL", Price: anchor, Qty: 100, Strategy: "etf_trend", Note: "时间止损", ExitKind: "time", ExitATR: anchor * 0.04},
	}
	resumed := run(breakout, trades)
	if len(resumed.Plan.Entries) != 1 {
		t.Fatalf("放量突破失败区间上沿应允许再入场: entries=%+v blocked=%v", resumed.Plan.Entries, resumed.Plan.Blocked)
	}
	order := resumed.Plan.Entries[0]
	if order.Qty >= baseline.Plan.Entries[0].Qty {
		t.Fatalf("再入场首笔应小于普通仓位: reentry=%d baseline=%d", order.Qty, baseline.Plan.Entries[0].Qty)
	}
	if !strings.Contains(order.RiskNote, "50%") {
		t.Fatalf("再入场订单应带半仓提示: %q", order.RiskNote)
	}
}
