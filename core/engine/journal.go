package engine

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// FindWatch 按代码或名称在自选池中查找一只股票。
func FindWatch(watchlist []Watch, text string) (Watch, bool) {
	text = strings.TrimSpace(text)
	exact := []Watch{}
	for _, w := range watchlist {
		if text == w.Symbol || text == w.Name {
			exact = append(exact, w)
		}
	}
	if len(exact) == 1 {
		return exact[0], true
	}
	partial := []Watch{}
	for _, w := range watchlist {
		if text != "" && strings.Contains(w.Name, text) {
			partial = append(partial, w)
		}
	}
	if len(partial) == 1 {
		return partial[0], true
	}
	return Watch{}, false
}

func plannedOrder(plan Plan, side, symbol string) (Order, bool) {
	items := plan.Entries
	if side == "SELL" {
		items = plan.Exits
	}
	for _, item := range items {
		if item.Symbol == symbol {
			return item, true
		}
	}
	return Order{}, false
}

func portfolioValues(positions []Position) (float64, map[string]float64) {
	gross := 0.0
	sectors := map[string]float64{}
	for _, item := range positions {
		price := item.LastPrice
		if price <= 0 {
			price = item.AvgCost
		}
		if price <= 0 {
			price = item.EntryPrice
		}
		value := price * float64(item.Qty)
		gross += value
		sectors[item.Sector] += value
	}
	return gross, sectors
}

func validatePlannedBuy(w Watch, qty int, price, stop float64, plan Plan, s Settings) (bool, string) {
	planned, ok := plannedOrder(plan, "BUY", w.Symbol)
	if !ok {
		return false, fmt.Sprintf("最新计划里没有 %s 的买入单。先运行 scan；确需手工交易请用强制记账，并自行承担偏离计划的风险", w.Name)
	}
	if planned.RefPrice <= 0 {
		return false, "计划参考价无效，拒绝手工买入"
	}
	if math.Abs(price/planned.RefPrice-1) > s.MaxGap {
		return false, fmt.Sprintf("%s 成交价 %.2f 偏离计划参考价 %.2f 超过 %.1f%%，按纪律放弃",
			w.Name, price, planned.RefPrice, s.MaxGap*100)
	}
	if planned.Stop > 0 && math.Abs(stop-planned.Stop) > 0.011 {
		return false, fmt.Sprintf("%s 止损 %.2f 与计划止损 %.2f 不一致。要改止损，先改规则并重新回测",
			w.Name, stop, planned.Stop)
	}
	if planned.Qty > 0 && qty > planned.Qty {
		return false, fmt.Sprintf("%s 计划最多买 %d 股，这笔 %d 股超过计划。仓位由止损距离倒推，不能手工放大",
			w.Name, planned.Qty, qty)
	}
	actualRisk := float64(qty) * math.Max(price-stop, 0)
	if planned.RiskCash > 0 && actualRisk > planned.RiskCash*1.25 {
		return false, fmt.Sprintf("%s 这笔价格风险 ¥%.0f 超过计划 ¥%.0f 的 1.25 倍，拒绝放大风险",
			w.Name, actualRisk, planned.RiskCash)
	}
	return true, ""
}

func validatePortfolio(w Watch, qty int, price float64, s Settings, account Account, positions []Position, force bool) (bool, string) {
	for _, item := range positions {
		if item.Symbol == w.Symbol {
			return false, fmt.Sprintf("%s 已有持仓。这套账本不接受补仓，先处理原仓位", w.Name)
		}
	}
	if len(positions) >= s.MaxPositions {
		return false, fmt.Sprintf("持仓只数已满（%d 只），先处理已有仓位", s.MaxPositions)
	}
	gross, sectors := portfolioValues(positions)
	equity := account.Cash + gross
	if equity <= 0 {
		return false, "账户权益无效"
	}
	notional := price * float64(qty)
	if notional/equity > s.MaxSingle && !force {
		return false, fmt.Sprintf("%s 单票仓位 %.1f%% 超过上限 %.0f%%", w.Name, notional/equity*100, s.MaxSingle*100)
	}
	sectorValue := sectors[w.Sector] + notional
	if sectorValue/equity > s.MaxSector && !force {
		return false, fmt.Sprintf("%s 所在板块仓位 %.1f%% 超过上限 %.0f%%", w.Name, sectorValue/equity*100, s.MaxSector*100)
	}
	if (gross+notional)/equity > s.MaxGross && !force {
		return false, fmt.Sprintf("总仓位 %.1f%% 超过上限 %.0f%%", (gross+notional)/equity*100, s.MaxGross*100)
	}
	return true, ""
}

var (
	buyPattern     = regexp.MustCompile(`买了\s*(\S+)\s+(\d+)\s*股\s+([\d.]+)(.*)`)
	stopInTail     = regexp.MustCompile(`止损\s*([\d.]+)`)
	strategyInTail = regexp.MustCompile(`策略\s*([^\s，,；;]+)`)
	assignPattern  = regexp.MustCompile(`^(?:归因|改策略)\s+(\S+)\s+(\S+)\s*$`)
	sellPattern    = regexp.MustCompile(`卖了\s*(\S+)\s+(全部|\d+)\s*股?\s+([\d.]+)`)
)

// RecordText 解析自然语言成交并写入账本。它只记账，不会向券商发单。
func RecordText(store *Store, s Settings, watchlist []Watch, text string, force bool) (bool, string) {
	today := Now().Format("2006-01-02")
	raw := strings.TrimSpace(text)
	if raw == "" {
		return false, "空文本"
	}
	for _, word := range []string{"无操作", "没动", "空仓观望"} {
		if strings.Contains(raw, word) {
			return true, today + " 已记下：今天没有成交"
		}
	}
	if m := assignPattern.FindStringSubmatch(raw); m != nil {
		message, err := AssignManualStrategy(store, watchlist, m[1], m[2])
		if err != nil {
			return false, err.Error()
		}
		return true, message
	}
	if m := buyPattern.FindStringSubmatch(raw); m != nil {
		return recordBuy(store, s, watchlist, m, today, force)
	}
	if m := sellPattern.FindStringSubmatch(raw); m != nil {
		return recordSell(store, s, watchlist, m, today)
	}
	return false, "无法识别。示例：买了大华股份 100股 10 止损9.6 ；卖了大华股份 全部 11"
}

func recordBuy(store *Store, s Settings, watchlist []Watch, m []string, today string, force bool) (bool, string) {
	w, ok := FindWatch(watchlist, m[1])
	if !ok {
		return false, "自选池里没有「" + m[1] + "」"
	}
	qty, _ := strconv.Atoi(m[2])
	price := atof(m[3])
	stopText := ""
	strategyText := ""
	if len(m) > 4 {
		tail := m[4]
		if sm := stopInTail.FindStringSubmatch(tail); sm != nil {
			stopText = sm[1]
		}
		if sm := strategyInTail.FindStringSubmatch(tail); sm != nil {
			strategyText = sm[1]
		}
	}
	explicitStrategy := ""
	if strategyText != "" {
		key, ok := NormalizeStrategy(strategyText)
		if !ok {
			return false, "不认识的策略「" + strategyText + "」。可选：" + StrategyChoices()
		}
		explicitStrategy = key
	}
	if !ValidBuyQty(w.Symbol, qty) {
		lot := LotSize(w.Symbol)
		return false, fmt.Sprintf("%s 必须按 %d 股的整数倍记", w.Name, lot)
	}
	if price <= 0 {
		return false, "价格无效"
	}
	positions := store.Positions()
	for _, item := range positions {
		if item.Symbol == w.Symbol {
			return false, fmt.Sprintf("%s 已有持仓。这套账本不接受补仓，先处理原仓位", w.Name)
		}
	}
	if stopText == "" && !force {
		return false, fmt.Sprintf("%s 没写止损。先把计划里的止损价写上；确需手工交易请用强制记账", w.Name)
	}
	stop := round2(price * 0.95)
	if stopText != "" {
		stop = atof(stopText)
	}
	if stop >= price {
		return false, "止损必须低于成交价"
	}

	account := store.Account(s.Capital)
	plan, planned, hasPlan := FindPlannedBuy(store, w.Symbol, today, price, stop, s, false)
	strategy := "manual"
	target := round2(price + (price-stop)*2)
	if hasPlan {
		if planned.Strategy != "" {
			strategy = planned.Strategy
		}
		if planned.Target > 0 {
			target = planned.Target
		}
	}
	if explicitStrategy != "" {
		strategy = explicitStrategy
	}
	if !force {
		if ok, reason := validatePlannedBuy(w, qty, price, stop, plan, s); !ok {
			return false, reason
		}
	}
	if ok, reason := validatePortfolio(w, qty, price, s, account, positions, force); !ok {
		return false, reason
	}

	fee := TradingCostFor("BUY", w.Symbol, price, qty, s)
	need := price*float64(qty) + fee
	if need > account.Cash+1e-6 {
		return false, fmt.Sprintf("现金 ¥%.0f 不够这笔 ¥%.0f", account.Cash, need)
	}
	equity := account.Cash
	for _, item := range positions {
		p := item.LastPrice
		if p <= 0 {
			p = item.AvgCost
		}
		if p <= 0 {
			p = item.EntryPrice
		}
		equity += p * float64(item.Qty)
	}
	if account.Cash-need < equity*s.CashFloor && !force {
		return false, fmt.Sprintf("这笔会把现金压到权益的 %.0f%% 以下。降低股数或等卖出回款后再买", s.CashFloor*100)
	}

	account.Cash -= need
	_ = store.SaveUndo("买入前", 0)
	_ = store.SaveAccount(account)
	_ = store.UpsertPosition(Position{
		Symbol: w.Symbol, Name: w.Name, Sector: w.Sector, Qty: qty,
		AvgCost: need / float64(qty), Stop: stop, Target: target, Strategy: strategy,
		OpenedOn: today, EntryPrice: price, CostTotal: need, LastPrice: price,
	})
	note := "手工买入"
	if force {
		note = "强制手工买入"
	}
	trade := store.AddTrade(today, w.Symbol, w.Name, "BUY", price, qty, round2(fee), nil, strategy, note)
	_ = store.SetUndoTradeID(trade.ID)
	hint := ""
	if stopText == "" {
		hint = " 没写止损，已按 -5% 占位，请改成计划里的止损。"
	}
	override := ""
	if force {
		override = " 已强制绕过计划约束。"
	}
	return true, fmt.Sprintf("记下买入 %s %d股 @ %.2f，止损 %.2f。%s%s", w.Name, qty, price, stop, hint, override)
}

func recordSell(store *Store, s Settings, watchlist []Watch, m []string, today string) (bool, string) {
	w, ok := FindWatch(watchlist, m[1])
	if !ok {
		return false, "自选池里没有「" + m[1] + "」"
	}
	price := atof(m[3])
	if price <= 0 {
		return false, "卖出价格无效"
	}
	pos, ok := store.Position(w.Symbol)
	if !ok {
		return false, "账上没有 " + w.Name
	}
	posBefore := pos
	if !CanSellOn(pos, today) {
		return false, fmt.Sprintf("%s 是今天买入的，A股 T+1，今天不能卖；跨境/债券/黄金等 T+0 基金除外", w.Name)
	}
	qtyText := m[2]
	qty := pos.Qty
	if qtyText != "全部" {
		qty, _ = strconv.Atoi(qtyText)
	}
	if !ValidSellQty(w.Symbol, pos.Qty, qty) {
		return false, fmt.Sprintf("卖出数量无效，持仓 %d 股，零股只能一次性卖出", pos.Qty)
	}
	fee := TradingCostFor("SELL", w.Symbol, price, qty, s)
	basis := 0.0
	if pos.Qty > 0 {
		basis = pos.CostTotal * float64(qty) / float64(pos.Qty)
	}
	tax, taxNote := SettleDividendTax(&pos, qty, today)
	proceeds := price*float64(qty) - fee - tax
	pnl := proceeds - basis
	account := store.Account(s.Capital)
	account.Cash += proceeds
	_ = store.SaveUndo("卖出前", 0)
	_ = store.SaveAccount(account)

	pos.Qty -= qty
	pos.CostTotal = math.Max(0, pos.CostTotal-basis)
	extra := ""
	if qtyText != "全部" && pos.Qty > 0 {
		cost := pos.EntryPrice
		if cost <= 0 {
			cost = pos.AvgCost
		}
		pos.AvgCost = pos.CostTotal / float64(pos.Qty)
		pos.LastPrice = price
		// 只有卖价不低于成本时才切到保本/移动止损。
		// 亏损减仓时把止损抬到成本，会高于现价，下一份计划会直接把
		// 剩余仓位清掉，变成“减仓即清仓”。亏损减仓只降敞口，止损不动。
		if cost > 0 && price >= cost {
			pos.HalfTaken = true
			pos.Stop = round2(math.Max(pos.Stop, cost))
			extra = fmt.Sprintf(" 剩余 %d 股，止损上移到 %.2f。", pos.Qty, pos.Stop)
		} else if pos.Stop > 0 {
			extra = fmt.Sprintf(" 剩余 %d 股，卖价低于成本，止损保持 %.2f，不强制保本。", pos.Qty, pos.Stop)
		} else {
			extra = fmt.Sprintf(" 剩余 %d 股，卖价低于成本，不设置保本止损。", pos.Qty)
		}
		_ = store.UpsertPosition(pos)
	} else {
		_ = store.RemovePosition(w.Symbol)
	}
	exitKind, exitReason := "", ""
	if exitOrder, ok := findExitOrderInPlans(store.AllPlans(), w.Symbol, today); ok {
		exitKind = exitOrder.ExitKind
		exitReason = exitOrder.Reason
		if exitKind == "" && strings.Contains(exitReason, "时间止损") {
			exitKind = "time"
		}
	}
	var cachedFrame *Frame
	if f := readCache(s, w.Symbol, 20); f != nil {
		cachedFrame = addIndicators(f)
	}
	meta := exitMetaForPosition(posBefore, cachedFrame, today, exitKind, exitReason)
	note := "手工卖出"
	if exitKind == "time" {
		note += "：时间止损"
	}
	if taxNote != "" {
		note += "；" + taxNote
	}
	trade := store.AddSellTrade(today, w.Symbol, w.Name, price, qty,
		round2(fee), round2(tax), floatPtr(round2(pnl)), pos.Strategy, note, meta)
	_ = store.SetUndoTradeID(trade.ID)
	if taxNote != "" {
		extra += " " + taxNote
	}
	return true, fmt.Sprintf("记下卖出 %s %d股 @ %.2f，盈亏 ¥%.0f。%s", w.Name, qty, price, pnl, extra)
}
