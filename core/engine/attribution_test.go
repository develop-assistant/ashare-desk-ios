package engine

import (
	"strings"
	"testing"
)

func dayOffset(days int) string {
	return dateOnly(Now()).AddDate(0, 0, days).Format("2006-01-02")
}

func testPlanWithBuy(asof, symbol, name, strategy string, ref, stop, target float64, qty int) Plan {
	return Plan{
		AsOf: asof,
		Entries: []Order{{
			Symbol: symbol, Name: name, Side: "BUY", Qty: qty,
			RefPrice: ref, Stop: stop, Target: target,
			Strategy: strategy, RiskCash: (ref - stop) * float64(qty),
		}},
	}
}

// 手工记账应能从历史计划继承原策略，而不是因为最新计划换了一天就落成 manual。
func TestRecordBuyInheritsStrategyFromPlanHistory(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	watchlist := []Watch{{Symbol: "600938", Name: "中国海油", Exchange: "sh", Sector: "石油石化"}}

	// 前一天的计划有这只票，最新计划已经没有。
	if _, err := st.SavePlan(dayOffset(-2), "old", testPlanWithBuy(dayOffset(-2), "600938", "中国海油", "swing", 30, 28.5, 34, 500)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePlan(dayOffset(-1), "latest", Plan{AsOf: dayOffset(-1)}); err != nil {
		t.Fatal(err)
	}

	ok, msg := RecordText(st, s, watchlist, "买了 中国海油 300股 30.20 止损 28.50", false)
	if !ok {
		t.Fatalf("记账失败: %s", msg)
	}
	pos, ok := st.Position("600938")
	if !ok {
		t.Fatal("没有生成持仓")
	}
	if pos.Strategy != "swing" {
		t.Fatalf("持仓策略 = %q，想要 swing", pos.Strategy)
	}
	if pos.Target != 34 {
		t.Fatalf("目标价 = %.2f，应继承历史计划", pos.Target)
	}
	trades := st.TradesAscending(0)
	if len(trades) == 0 || trades[len(trades)-1].Strategy != "swing" {
		t.Fatalf("成交策略 = %+v，想要 swing", trades)
	}
}

// 信号卡/旧计划无法匹配时，可显式写「策略」，也支持不认识的策略报错。
func TestRecordBuyExplicitStrategy(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	watchlist := []Watch{{Symbol: "600938", Name: "中国海油", Exchange: "sh", Sector: "石油石化"}}

	ok, msg := RecordText(st, s, watchlist, "买了 中国海油 100股 30 止损 28 策略 趋势突破", true)
	if !ok {
		t.Fatalf("强制记账失败: %s", msg)
	}
	pos, ok := st.Position("600938")
	if !ok || pos.Strategy != "trend" {
		t.Fatalf("策略 = %q，想要 trend", pos.Strategy)
	}

	ok, msg = RecordText(st, s, watchlist, "买了 中国海油 100股 30 止损 28 策略 不存在", true)
	if ok {
		t.Fatal("不认识的策略应报错")
	}
	if !strings.Contains(msg, "不认识的策略") {
		t.Fatalf("错误提示不对: %s", msg)
	}
}

// 已记成 manual 的成交按历史计划重新归因；卖出跟随买入，部分卖出也正确。
func TestRelinkManualTrades(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()

	if _, err := st.SavePlan(dayOffset(-4), "plan", testPlanWithBuy(dayOffset(-4), "600938", "中国海油", "swing", 30, 28.5, 34, 500)); err != nil {
		t.Fatal(err)
	}

	buy := st.AddTrade(dayOffset(-3), "600938", "中国海油", "BUY", 30.20, 300, 1, nil, "manual", "手工买入")
	neg := func(v float64) *float64 { return &v }
	sell1 := st.AddTrade(dayOffset(-2), "600938", "中国海油", "SELL", 29.80, 100, 1, neg(-50), "manual", "手工卖出")
	sell2 := st.AddTrade(dayOffset(-1), "600938", "中国海油", "SELL", 29.60, 200, 1, neg(-130), "manual", "手工卖出")

	// 没有对应历史计划的真手工单应保持 manual。
	manualBuy := st.AddTrade(dayOffset(-3), "000001", "平安银行", "BUY", 10.50, 100, 1, nil, "manual", "手工买入")
	if err := st.UpsertPosition(Position{
		Symbol: "000001", Name: "平安银行", Qty: 100, AvgCost: 10.51,
		EntryPrice: 10.50, CostTotal: 1051, Stop: 9.8, Target: 12, Strategy: "manual",
	}); err != nil {
		t.Fatal(err)
	}

	result, err := RelinkManualTrades(st, s)
	if err != nil {
		t.Fatal(err)
	}
	if result.Changed != 3 {
		t.Fatalf("归因成交数 = %d，想要 3；changes=%+v", result.Changed, result.Changes)
	}
	if result.Remaining != 1 {
		t.Fatalf("未匹配剩余 = %d，想要 1", result.Remaining)
	}

	byID := map[int]Trade{}
	for _, item := range st.TradesAscending(0) {
		byID[item.ID] = item
	}
	if byID[buy.ID].Strategy != "swing" || byID[sell1.ID].Strategy != "swing" || byID[sell2.ID].Strategy != "swing" {
		t.Fatalf("归因失败: buy=%q sell1=%q sell2=%q",
			byID[buy.ID].Strategy, byID[sell1.ID].Strategy, byID[sell2.ID].Strategy)
	}
	if byID[manualBuy.ID].Strategy != "manual" {
		t.Fatalf("无计划的手工单被误归因: %q", byID[manualBuy.ID].Strategy)
	}
	if *byID[sell2.ID].Pnl != -130 {
		t.Fatalf("归因不应改盈亏: %v", *byID[sell2.ID].Pnl)
	}
	pos, ok := st.Position("000001")
	if !ok || pos.Strategy != "manual" {
		t.Fatalf("无计划持仓不应被归因: %+v", pos)
	}

	again, err := RelinkManualTrades(st, s)
	if err != nil {
		t.Fatal(err)
	}
	if again.Changed != 0 {
		t.Fatalf("重复归因应幂等，实际又改了 %d 笔", again.Changed)
	}
}

// 未平仓持仓也应跟随最近一笔买入的策略更新。
func TestRelinkUpdatesOpenPositionStrategy(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	if _, err := st.SavePlan(dayOffset(-2), "plan", testPlanWithBuy(dayOffset(-2), "600938", "中国海油", "trend", 30, 28.5, 34, 500)); err != nil {
		t.Fatal(err)
	}
	st.AddTrade(dayOffset(-1), "600938", "中国海油", "BUY", 30.1, 100, 1, nil, "manual", "手工买入")
	if err := st.UpsertPosition(Position{
		Symbol: "600938", Name: "中国海油", Qty: 100, AvgCost: 30.11,
		EntryPrice: 30.1, CostTotal: 3011, Stop: 28.5, Target: 34, Strategy: "manual",
	}); err != nil {
		t.Fatal(err)
	}
	result, err := RelinkManualTrades(st, s)
	if err != nil {
		t.Fatal(err)
	}
	if result.Changed != 1 || result.PositionChange != 1 {
		t.Fatalf("changed=%d positions=%d", result.Changed, result.PositionChange)
	}
	pos, _ := st.Position("600938")
	if pos.Strategy != "trend" {
		t.Fatalf("持仓策略 = %q，想要 trend", pos.Strategy)
	}
}

// 「归因 名称 策略」可把手动指定的策略写到该标的的手工成交和持仓上。
func TestAssignManualStrategyByText(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	watchlist := []Watch{{Symbol: "600938", Name: "中国海油", Exchange: "sh", Sector: "石油石化"}}
	st.AddTrade(dayOffset(-2), "600938", "中国海油", "BUY", 30, 100, 1, nil, "manual", "手工买入")
	pnl := -60.0
	st.AddTrade(dayOffset(-1), "600938", "中国海油", "SELL", 29.3, 100, 1, &pnl, "manual", "手工卖出")

	ok, msg := RecordText(st, s, watchlist, "归因 中国海油 区间低吸", false)
	if !ok {
		t.Fatalf("归因失败: %s", msg)
	}
	if !strings.Contains(msg, "2 笔") {
		t.Fatalf("提示不对: %s", msg)
	}
	for _, item := range st.TradesAscending(0) {
		if item.Strategy != "range" {
			t.Fatalf("成交 %d 策略 = %q，想要 range", item.ID, item.Strategy)
		}
	}
}
