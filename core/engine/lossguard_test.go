package engine

import (
	"strings"
	"testing"
	"time"
)

func pnlPtr(v float64) *float64 { return &v }

// 同一持仓的分批卖出合并为一个平仓回合。
func TestRoundTripOutcomesMergesPartialSells(t *testing.T) {
	trades := []Trade{
		{ID: 1, TS: "2026-12-04", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 500, Strategy: "manual"},
		{ID: 2, TS: "2026-12-04", Symbol: "600938", Name: "中国海油", Side: "BUY", Qty: 200, Strategy: "manual"},
		{ID: 3, TS: "2026-12-04", Symbol: "601318", Name: "中国平安", Side: "BUY", Qty: 100, Strategy: "swing"},
		{ID: 4, TS: "2026-12-07", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 200, Pnl: pnlPtr(-1.9), Strategy: "manual"},
		{ID: 5, TS: "2026-12-10", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 300, Pnl: pnlPtr(-1.85), Strategy: "manual"},
		{ID: 6, TS: "2026-12-14", Symbol: "600938", Name: "中国海油", Side: "SELL", Qty: 200, Pnl: pnlPtr(-562.89), Strategy: "manual"},
	}
	outcomes := RoundTripOutcomes(trades)
	if len(outcomes) != 2 {
		t.Fatalf("平仓回合 = %d，想要 2（未平仓的中国平安不算）: %+v", len(outcomes), outcomes)
	}
	if outcomes[0].Symbol != "002236" || outcomes[0].Pnl != -3.75 || outcomes[0].EndDate != "2026-12-10" {
		t.Fatalf("大华回合不对: %+v", outcomes[0])
	}
	if outcomes[1].Symbol != "600938" || outcomes[1].Pnl != -562.89 {
		t.Fatalf("海油回合不对: %+v", outcomes[1])
	}
	if got := LossStreak(trades); got != 2 {
		t.Fatalf("连续亏损回合 = %d，想要 2（不能按 3 条卖出记录算）", got)
	}
}

func TestLossStreakResetsOnNonLoss(t *testing.T) {
	mk := func(id int, buy, sell string, qty int, pnl float64) []Trade {
		return []Trade{
			{ID: id, TS: buy, Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: qty, Strategy: "manual"},
			{ID: id + 1, TS: sell, Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: qty, Pnl: pnlPtr(pnl), Strategy: "manual"},
		}
	}
	trades := []Trade{}
	trades = append(trades, mk(1, "2026-12-01", "2026-12-02", 100, -10)...)
	trades = append(trades, mk(3, "2026-12-03", "2026-12-04", 100, -20)...)
	if got := LossStreak(trades); got != 2 {
		t.Fatalf("连亏 = %d，想要 2", got)
	}
	trades = append(trades, mk(5, "2026-12-07", "2026-12-08", 100, 5)...)
	if got := LossStreak(trades); got != 0 {
		t.Fatalf("盈利平仓后连亏 = %d，想要 0", got)
	}
	trades = append(trades, mk(7, "2026-12-09", "2026-12-10", 100, -1)...)
	trades = append(trades, mk(9, "2026-12-11", "2026-12-14", 100, 0)...)
	if got := LossStreak(trades); got != 0 {
		t.Fatalf("保本平仓后连亏 = %d，想要 0", got)
	}
}

// 连续亏损回合计入 4 笔后进入冷静期，按交易日到期，到期后风险预算减半，直到不亏损平仓。
func TestEvaluateLossHaltCoolingAndProbation(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	trades := []Trade{}
	id := 1
	dates := [][2]string{
		{"2026-11-24", "2026-11-25"},
		{"2026-11-30", "2026-12-01"},
		{"2026-12-03", "2026-12-04"},
		{"2026-12-11", "2026-12-14"},
	}
	for _, pair := range dates {
		trades = append(trades,
			Trade{ID: id, TS: pair[0], Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
			Trade{ID: id + 1, TS: pair[1], Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "manual"},
		)
		id += 2
	}

	st := EvaluateLossHalt(trades, s, "2026-12-14")
	if st.Streak != 4 || !st.Halted || st.RemainingDays != 3 || st.Probation {
		t.Fatalf("亏损当天应停手 3 天: %+v", st)
	}
	st = EvaluateLossHalt(trades, s, "2026-12-15")
	if !st.Halted || st.RemainingDays != 2 {
		t.Fatalf("12-15 应还剩 2 天: %+v", st)
	}
	st = EvaluateLossHalt(trades, s, "2026-12-16")
	if !st.Halted || st.RemainingDays != 1 {
		t.Fatalf("12-16 应还剩 1 天: %+v", st)
	}
	st = EvaluateLossHalt(trades, s, "2026-12-17")
	if st.Halted || !st.Probation || st.ResumeScale != 0.5 || st.RemainingDays != 0 {
		t.Fatalf("12-17 应解除冷静期并进入半仓观察: %+v", st)
	}
	if !strings.Contains(st.Reason, "风险预算降到 50%") {
		t.Fatalf("观察期提示不对: %q", st.Reason)
	}

	// 观察期内继续亏损：连亏变成 5，并从新的亏损日重新计算冷静期。
	trades = append(trades,
		Trade{ID: id, TS: "2026-12-17", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
		Trade{ID: id + 1, TS: "2026-12-18", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-5), Strategy: "manual"},
	)
	st = EvaluateLossHalt(trades, s, "2026-12-18")
	if st.Streak != 5 || !st.Halted || st.RemainingDays != 3 {
		t.Fatalf("观察期再亏应重新冷静: %+v", st)
	}

	// 出现一笔不亏损平仓后连亏归零，恢复正常风险。
	trades = append(trades,
		Trade{ID: id + 2, TS: "2026-12-21", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
		Trade{ID: id + 3, TS: "2026-12-22", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(8), Strategy: "manual"},
	)
	st = EvaluateLossHalt(trades, s, "2026-12-22")
	if st.Streak != 0 || st.Halted || st.Probation || st.ResumeScale != 1 {
		t.Fatalf("非亏损平仓后应恢复: %+v", st)
	}
}

func flatIndexEnding(end string, n int) *Frame {
	day, _ := time.ParseInLocation("2006-01-02", end, ChinaLocation)
	f := NewFrame("000300")
	start := dateOnly(day).AddDate(0, 0, -(n - 1))
	for i := 0; i < n; i++ {
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, 4000)
		f.High = append(f.High, 4010)
		f.Low = append(f.Low, 3990)
		f.Close = append(f.Close, 4000)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, 4_000_000_000)
	}
	return addIndicators(f)
}

func lossCycleTrades() []Trade {
	trades := []Trade{}
	id := 1
	dates := [][2]string{
		{"2026-11-24", "2026-11-25"},
		{"2026-11-30", "2026-12-01"},
		{"2026-12-03", "2026-12-04"},
		{"2026-12-11", "2026-12-14"},
	}
	for _, pair := range dates {
		trades = append(trades,
			Trade{ID: id, TS: pair[0], Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
			Trade{ID: id + 1, TS: pair[1], Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "manual"},
		)
		id += 2
	}
	return trades
}

// 计划层要真的停手、到期后按半仓风险系数放开。
func TestDecideAppliesLossCooling(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	account := Account{Cash: 100000, PeakEquity: 100000, LastEquity: 100000}

	halted := Decide(DecideArgs{
		Frames: map[string]*Frame{}, Index: flatIndexEnding("2026-12-14", 120),
		Positions: []Position{}, Account: account, Settings: s, Trades: lossCycleTrades(),
		External: NoExternal(),
	})
	if halted.Plan.AllowNew {
		t.Fatalf("冷静期内不应允许新开仓: %+v", halted.Plan)
	}
	if halted.Account.LossStreak != 4 {
		t.Fatalf("连亏回合 = %d，想要 4", halted.Account.LossStreak)
	}
	found := false
	for _, item := range halted.Plan.Blocked {
		if strings.Contains(item, "冷静期") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少冷静期拦截说明: %+v", halted.Plan.Blocked)
	}

	resumed := Decide(DecideArgs{
		Frames: map[string]*Frame{}, Index: flatIndexEnding("2026-12-17", 120),
		Positions: []Position{}, Account: account, Settings: s, Trades: lossCycleTrades(),
		External: NoExternal(),
	})
	if !resumed.Plan.AllowNew {
		t.Fatalf("冷静期结束后应允许新开仓: %+v", resumed.Plan.Blocked)
	}
	if resumed.Plan.RiskScale != 0.4 {
		t.Fatalf("复出风险系数 = %.2f，想要 0.8×0.5=0.40", resumed.Plan.RiskScale)
	}
	noted := false
	for _, item := range resumed.Plan.Notes {
		if strings.Contains(item, "风险预算降到 50%") {
			noted = true
		}
	}
	if !noted {
		t.Fatalf("缺少复出半仓提示: %+v", resumed.Plan.Notes)
	}
}

// 策略级连亏也按平仓回合计：同一持仓分两笔亏损卖出只算 1 个回合。
func TestStrategyStreakUsesRoundTrips(t *testing.T) {
	s := DefaultSettings()
	trades := []Trade{}
	id := 1
	for cycle := 0; cycle < 3; cycle++ {
		day := 1 + cycle*4
		trades = append(trades,
			Trade{ID: id, TS: "2026-12-" + twoDigit(day), Symbol: "600938", Name: "中国海油", Side: "BUY", Qty: 200, Strategy: "swing"},
			Trade{ID: id + 1, TS: "2026-12-" + twoDigit(day+1), Symbol: "600938", Name: "中国海油", Side: "SELL", Qty: 100, Pnl: pnlPtr(-4), Strategy: "swing"},
			Trade{ID: id + 2, TS: "2026-12-" + twoDigit(day+2), Symbol: "600938", Name: "中国海油", Side: "SELL", Qty: 100, Pnl: pnlPtr(-6), Strategy: "swing"},
		)
		id += 3
	}
	rows := StrategyTable(trades, s)
	if len(rows) != 1 {
		t.Fatalf("策略行 = %d，想要 1", len(rows))
	}
	if rows[0].Streak != 3 {
		t.Fatalf("策略连亏回合 = %d，想要 3（不是 6 条卖出记录）", rows[0].Streak)
	}
	if rows[0].Status != "cooloff" {
		t.Fatalf("状态 = %q，想要 cooloff（3 个亏损回合不到停用线 4）", rows[0].Status)
	}
	if rows[0].Count != 6 {
		t.Fatalf("成交样本数 = %d，仍应按卖出记录展示 6", rows[0].Count)
	}
}

// 策略连续 4 个平仓回合亏损后停用 StrategyDisableDays 个交易日，到期自动转为半仓观察，避免永久锁死。
func TestStrategyDisableRecoversAfterCooldown(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.StrategyDisableDays = 5
	trades := []Trade{}
	id := 1
	pairs := [][2]string{
		{"2026-11-16", "2026-11-17"},
		{"2026-11-18", "2026-11-19"},
		{"2026-11-23", "2026-11-24"},
		{"2026-11-25", "2026-11-26"},
	}
	for _, p := range pairs {
		trades = append(trades,
			Trade{ID: id, TS: p[0], Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "range"},
			Trade{ID: id + 1, TS: p[1], Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-50), Strategy: "range"},
		)
		id += 2
	}

	// 刚满 2 个交易日（11-27, 11-30），仍在停用期。
	during := StrategyMapAsOf(trades, s, "2026-11-30")["range"]
	if !during.Disabled() || during.Scale != 0 {
		t.Fatalf("停用期内应禁止开仓: %+v", during)
	}

	// 11-26 之后第 4 个交易日（12-02）仍应停用。
	boundary := StrategyMapAsOf(trades, s, "2026-12-02")["range"]
	if !boundary.Disabled() || boundary.Scale != 0 {
		t.Fatalf("停用期末日前一天仍应禁止开仓: %+v", boundary)
	}

	// 11-26 之后第 5 个交易日（12-03），应自动转为 cooloff 半仓观察。
	after := StrategyMapAsOf(trades, s, "2026-12-03")["range"]
	if after.Disabled() || !after.Cooled() || after.Scale != s.StrategyCooloffScale {
		t.Fatalf("停用期满后应恢复为半仓观察: %+v", after)
	}

	// 观察期内出现一笔不亏损平仓，应解除策略冷却。
	withWin := append(append([]Trade{}, trades...),
		Trade{ID: id, TS: "2026-12-04", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "range"},
		Trade{ID: id + 1, TS: "2026-12-07", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(10), Strategy: "range"},
	)
	normal := StrategyMapAsOf(withWin, s, "2026-12-07")["range"]
	if normal.Status != "normal" || normal.Scale != 1 {
		t.Fatalf("不亏损平仓后应恢复正常仓位: %+v", normal)
	}

	// 观察期内再次亏损，应重新进入停用期。
	withLoss := append(append([]Trade{}, trades...),
		Trade{ID: id, TS: "2026-12-04", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "range"},
		Trade{ID: id + 1, TS: "2026-12-07", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "range"},
	)
	reDisabled := StrategyMapAsOf(withLoss, s, "2026-12-07")["range"]
	if !reDisabled.Disabled() || reDisabled.Streak != 5 {
		t.Fatalf("观察期再次亏损应重新停用: %+v", reDisabled)
	}
	reAfter := StrategyMapAsOf(withLoss, s, "2026-12-14")["range"]
	if reAfter.Disabled() || !reAfter.Cooled() {
		t.Fatalf("重新停用满 5 个交易日后应再次转为观察仓位: %+v", reAfter)
	}
}

// 价差保本或微赚、仅因手续费变成净负收益的平仓，不计入方向性连亏。
func TestFeeOnlyMicroLossExemptFromLossStreak(t *testing.T) {
	trades := []Trade{
		{ID: 1, TS: "2026-12-04", Symbol: "002236", Name: "大华股份", Side: "BUY", Price: 15.01, Qty: 500, Fee: 6, Strategy: "manual"},
		{ID: 2, TS: "2026-12-07", Symbol: "002236", Name: "大华股份", Side: "SELL", Price: 15.03, Qty: 200, Fee: 3.5, Pnl: pnlPtr(-1.9), Strategy: "manual"},
		{ID: 3, TS: "2026-12-10", Symbol: "002236", Name: "大华股份", Side: "SELL", Price: 15.03, Qty: 300, Fee: 4.25, Pnl: pnlPtr(-1.85), Strategy: "manual"},
	}
	if got := LossStreak(trades); got != 0 {
		t.Fatalf("纯手续费微亏不应计入连亏: got=%d", got)
	}
	// 真正方向性亏损仍计入连亏。
	trades = append(trades,
		Trade{ID: 4, TS: "2026-12-11", Symbol: "600938", Name: "中国海油", Side: "BUY", Price: 31.68, Qty: 200, Fee: 6, Strategy: "manual"},
		Trade{ID: 5, TS: "2026-12-14", Symbol: "600938", Name: "中国海油", Side: "SELL", Price: 28.92, Qty: 200, Fee: 4.89, Pnl: pnlPtr(-562.89), Strategy: "manual"},
	)
	if got := LossStreak(trades); got != 1 {
		t.Fatalf("方向性亏损应计入 1 笔连亏: got=%d", got)
	}

	// 纯手续费亏损夹在方向性亏损中间应保持中性：不增加连亏，也不清零已有连亏。
	seq := []Trade{
		{ID: 10, TS: "2026-12-01", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
		{ID: 11, TS: "2026-12-02", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "manual"},
		{ID: 12, TS: "2026-12-03", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
		{ID: 13, TS: "2026-12-04", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "manual"},
		{ID: 14, TS: "2026-12-07", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Fee: 6, Strategy: "manual"},
		{ID: 15, TS: "2026-12-08", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Fee: 3, Pnl: pnlPtr(-1), Strategy: "manual"},
		{ID: 16, TS: "2026-12-09", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "manual"},
		{ID: 17, TS: "2026-12-10", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "manual"},
	}
	if got := LossStreak(seq); got != 3 {
		t.Fatalf("纯手续费亏损应保持中性，连亏应仍为 3: got=%d", got)
	}

	// 账户处于观察期时，出现纯手续费亏损也不应解除观察期。
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	probation := append(lossCycleTrades(),
		Trade{ID: 100, TS: "2026-12-17", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Fee: 6, Strategy: "manual"},
		Trade{ID: 101, TS: "2026-12-18", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Fee: 3, Pnl: pnlPtr(-1), Strategy: "manual"},
	)
	st := EvaluateLossHalt(probation, s, "2026-12-18")
	if st.Streak != 4 || st.Halted || !st.Probation || st.ResumeScale != 0.5 {
		t.Fatalf("纯手续费亏损不应解除账户观察期: %+v", st)
	}
}

func TestFeeOnlyLossIsNeutralForStrategyCooloff(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	trades := []Trade{}
	id := 1
	for cycle := 0; cycle < 3; cycle++ {
		day := 1 + cycle*4
		trades = append(trades,
			Trade{ID: id, TS: "2026-12-" + twoDigit(day), Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "swing"},
			Trade{ID: id + 1, TS: "2026-12-" + twoDigit(day+1), Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(-10), Strategy: "swing"},
		)
		id += 2
	}
	trades = append(trades,
		Trade{ID: id, TS: "2026-12-15", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Fee: 6, Strategy: "swing"},
		Trade{ID: id + 1, TS: "2026-12-16", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Fee: 3, Pnl: pnlPtr(-1), Strategy: "swing"},
	)
	cooled := StrategyMapAsOf(trades, s, "2026-12-16")["swing"]
	if cooled.Streak != 3 || cooled.Status != "cooloff" || !cooled.Cooled() {
		t.Fatalf("纯手续费亏损不应清除策略冷却: %+v", cooled)
	}
	trades = append(trades,
		Trade{ID: id + 2, TS: "2026-12-17", Symbol: "002236", Name: "大华股份", Side: "BUY", Qty: 100, Strategy: "swing"},
		Trade{ID: id + 3, TS: "2026-12-18", Symbol: "002236", Name: "大华股份", Side: "SELL", Qty: 100, Pnl: pnlPtr(5), Strategy: "swing"},
	)
	normal := StrategyMapAsOf(trades, s, "2026-12-18")["swing"]
	if normal.Streak != 0 || normal.Status != "normal" {
		t.Fatalf("真正盈利平仓后应恢复策略正常状态: %+v", normal)
	}
}

func twoDigit(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
