package engine

import (
	"fmt"
	"strings"
)

// CardFacts 信号卡行情事实。
type CardFacts struct {
	BarDate     string      `json:"bar_date"`
	Close       float64     `json:"close"`
	Pct20       float64     `json:"pct20"`
	Pct60       float64     `json:"pct60"`
	VolumeRatio *float64    `json:"volume_ratio"`
	RSI         *float64    `json:"rsi"`
	ATR         *float64    `json:"atr"`
	ATRPct      *float64    `json:"atr_pct"`
	MA20        *float64    `json:"ma20"`
	MA60        *float64    `json:"ma60"`
	Quality     QualityFlag `json:"quality"`
}

// SignalCard 安全版信号卡。只展示系统真正拿得到的数据。
type SignalCard struct {
	Symbol     string         `json:"symbol"`
	Name       string         `json:"name"`
	Sector     string         `json:"sector"`
	T0         bool           `json:"t0"`
	RiskClass  ETFRiskClass   `json:"risk_class,omitempty"`
	Facts      CardFacts      `json:"facts"`
	Market     *MarketState   `json:"market,omitempty"`
	Signal     *Signal        `json:"signal,omitempty"`
	Position   *Position      `json:"position,omitempty"`
	Entry      *Order         `json:"entry,omitempty"`
	Exit       *Order         `json:"exit,omitempty"`
	PlanStatus string         `json:"plan_status"`
	Blocked    []string       `json:"blocked"`
	Portfolio  *PortfolioRisk `json:"portfolio,omitempty"`
	Events     []EventRisk    `json:"events"`
	EventNote  string         `json:"event_note"`
	Conclusion string         `json:"conclusion"`
	Text       string         `json:"text"`
}

func findCardTarget(watchlist []Watch, positions []Position, query string) (string, string, string, bool) {
	text := strings.TrimSpace(query)
	if symbol, ok := NormalizeSymbol(text); ok {
		for _, w := range watchlist {
			if w.Symbol == symbol {
				return w.Symbol, w.Name, w.Sector, true
			}
		}
		for _, p := range positions {
			if p.Symbol == symbol {
				return p.Symbol, p.Name, p.Sector, true
			}
		}
		return "", "", "", false
	}
	matches := []Watch{}
	for _, w := range watchlist {
		if text != "" && (strings.Contains(w.Name, text) || w.Symbol == text) {
			matches = append(matches, w)
		}
	}
	if len(matches) == 1 {
		return matches[0].Symbol, matches[0].Name, matches[0].Sector, true
	}
	posMatches := []Position{}
	for _, p := range positions {
		if text != "" && (strings.Contains(p.Name, text) || p.Symbol == text) {
			posMatches = append(posMatches, p)
		}
	}
	if len(posMatches) == 1 {
		return posMatches[0].Symbol, posMatches[0].Name, posMatches[0].Sector, true
	}
	return "", "", "", false
}

func planAgeStatus(asof string) (bool, string) {
	if asof == "" {
		return true, "没有计划"
	}
	d, ok := ParseDate(asof)
	if !ok {
		return true, "计划日期无法解析"
	}
	age := int(dateOnly(Now()).Sub(dateOnly(d)).Hours() / 24)
	if age > 7 {
		return true, fmt.Sprintf("计划已过期 %d 天", age)
	}
	return false, ""
}

func optional(v float64) *float64 {
	if Valid(v) {
		x := round2(v)
		return &x
	}
	return nil
}

// BuildCard 生成信号卡。它不生成订单，也不对新闻做情绪加分。
func BuildCard(store *Store, s Settings, watchlist []Watch, query string, includeEvents bool) (SignalCard, error) {
	positions := store.Positions()
	symbol, name, sector, ok := findCardTarget(watchlist, positions, query)
	if !ok {
		return SignalCard{}, fmt.Errorf("自选池和持仓里都没有找到「%s」。先添加自选", query)
	}
	frame, err := LoadHistory(s, symbol, 260, false)
	if err != nil || frame == nil || frame.Len() < 60 {
		return SignalCard{}, fmt.Errorf("%s(%s) 行情不足，无法生成信号卡", name, symbol)
	}
	idx := frame.Len() - 1
	last := frame.Close[idx]
	pct20, pct60 := 0.0, 0.0
	if idx >= 20 {
		pct20 = last/frame.Close[idx-20] - 1
	}
	if idx >= 60 {
		pct60 = last/frame.Close[idx-60] - 1
	}
	facts := CardFacts{
		BarDate: DateText(frame.Dates[idx]), Close: round2(last), Pct20: round4(pct20), Pct60: round4(pct60),
		VolumeRatio: optional(frame.Last("VOL_RATIO")), RSI: optional(frame.Last("RSI14")),
		ATR: optional(frame.Last("ATR14")), MA20: optional(frame.Last("MA20")), MA60: optional(frame.Last("MA60")),
	}
	if atr := frame.Last("ATR14"); Valid(atr) && last > 0 {
		v := round4(atr / last)
		facts.ATRPct = &v
	}
	facts.Quality = BarFlags(frame, symbol, name, "", s.StaleDays)
	index, _ := LoadIndex(s, 260, false)
	var market *MarketState
	if index != nil {
		m := MarketFromIndex(index)
		market = &m
	}
	var signal *Signal
	if market != nil {
		signal = BestSignal(frame, symbol, name, sector, *market)
	}
	var position *Position
	for i := range positions {
		if positions[i].Symbol == symbol {
			p := positions[i]
			position = &p
			break
		}
	}
	latest, hasPlan := store.LatestPlan()
	var plan Plan
	planStatus := ""
	if hasPlan {
		plan = latest.Plan
		expired, reason := planAgeStatus(plan.AsOf)
		if expired {
			planStatus = reason
		}
	}
	var entry, exitOrder *Order
	blocked := []string{}
	if hasPlan {
		for i := range plan.Entries {
			if plan.Entries[i].Symbol == symbol {
				o := plan.Entries[i]
				entry = &o
			}
		}
		for i := range plan.Exits {
			if plan.Exits[i].Symbol == symbol {
				o := plan.Exits[i]
				exitOrder = &o
			}
		}
		for _, item := range plan.Blocked {
			if strings.Contains(item, symbol) || strings.Contains(item, name) {
				blocked = append(blocked, item)
			}
		}
	}
	var portfolio *PortfolioRisk
	if hasPlan {
		p := plan.Portfolio
		portfolio = &p
	}
	events := []EventRisk{}
	eventNote := ""
	if includeEvents {
		if items, err := AnnouncementRisks(symbol, s.EventLookbackDays); err == nil {
			events = append(events, items...)
		} else {
			eventNote = "公告查询失败：" + err.Error()
		}
		if items, err := UnlockRisks(symbol, s.UnlockWindowDays, s.UnlockBlockRatio); err == nil {
			events = append(events, items...)
		} else if eventNote == "" {
			eventNote = "解禁查询失败：" + err.Error()
		}
	}
	hard := BlockEvents(events)
	inst := InstrumentFor(symbol, name)

	card := SignalCard{
		Symbol: symbol, Name: name, Sector: sector, T0: inst.T0, RiskClass: inst.RiskClass,
		Facts: facts, Market: market,
		Signal: signal, Position: position, Entry: entry, Exit: exitOrder,
		PlanStatus: planStatus, Blocked: blocked, Portfolio: portfolio,
		Events: events, EventNote: eventNote,
	}
	if len(hard) > 0 {
		card.Conclusion = "事件否决：不交易。"
	} else if facts.Quality.Suspended || facts.Quality.Anomaly || facts.Quality.Missing {
		card.Conclusion = "数据异常：先不交易，等行情恢复。"
	} else if entry != nil && planStatus == "" {
		card.Conclusion = "可执行：按计划价和放弃价执行，不追高、不补仓。"
	} else if position != nil {
		card.Conclusion = "持有：只管理止损/退出，不补仓。"
	} else {
		card.Conclusion = "观察：没有计划买入单，不构成买入建议。"
	}
	card.Text = formatCard(card, s)
	return card, nil
}

func formatCard(card SignalCard, s Settings) string {
	f := card.Facts
	lines := []string{
		fmt.Sprintf("【信号卡】%s(%s)  数据日 %s", card.Name, card.Symbol, f.BarDate),
		"数据：前复权日线；这是研究卡片，不是下单指令。",
		"",
		"【事实】",
		fmt.Sprintf("收盘 %.2f  20日 %+.1f%%  60日 %+.1f%%", f.Close, f.Pct20*100, f.Pct60*100),
	}
	facts := []string{}
	if f.VolumeRatio != nil {
		facts = append(facts, fmt.Sprintf("量比 %.2f", *f.VolumeRatio))
	}
	if f.RSI != nil {
		facts = append(facts, fmt.Sprintf("RSI14 %.1f", *f.RSI))
	}
	if f.ATR != nil {
		if f.ATRPct != nil {
			facts = append(facts, fmt.Sprintf("ATR14 %.2f（%.1f%%）", *f.ATR, *f.ATRPct*100))
		} else {
			facts = append(facts, fmt.Sprintf("ATR14 %.2f", *f.ATR))
		}
	}
	if f.MA20 != nil {
		facts = append(facts, fmt.Sprintf("MA20 %.2f", *f.MA20))
	}
	if f.MA60 != nil {
		facts = append(facts, fmt.Sprintf("MA60 %.2f", *f.MA60))
	}
	if len(facts) > 0 {
		lines = append(lines, strings.Join(facts, "  "))
	}
	if len(f.Quality.Notes) > 0 {
		lines = append(lines, "数据质量："+strings.Join(f.Quality.Notes, "；"))
	} else {
		lines = append(lines, "数据质量：正常（未见停牌、涨跌停或异常跳变）")
	}
	if card.Market != nil {
		lines = append(lines, "大盘："+card.Market.Reason)
	} else {
		lines = append(lines, "大盘：指数未取到，无法判断环境")
	}
	lines = append(lines, "", "【信号（推断）】")
	if card.Signal != nil {
		lines = append(lines, fmt.Sprintf("阶段：%s  技术分：%.0f", card.Signal.Stage, card.Signal.Score))
		lines = append(lines, "说明："+card.Signal.Reason)
	} else {
		lines = append(lines, "当前没有符合策略的买点。")
	}
	lines = append(lines, "", "【计划（建议）】")
	if card.Entry != nil && card.PlanStatus == "" {
		o := card.Entry
		lines = append(lines, fmt.Sprintf("状态：可执行（下一交易日开盘）  赢面 %.0f", o.EV))
		lines = append(lines, fmt.Sprintf("买入 %d 股  参考 %.2f  止损 %.2f  目标 %.2f", o.Qty, o.RefPrice, o.Stop, o.Target))
		high := o.RefPrice * (1 + s.MaxGap)
		low := o.RefPrice * (1 - s.MaxGap)
		lines = append(lines, fmt.Sprintf("放弃：开盘高于 %.2f 或低于 %.2f 不买", high, low))
		lines = append(lines, fmt.Sprintf("风险：¥%.0f", o.RiskCash))
		if o.RiskNote != "" {
			lines = append(lines, "风控："+o.RiskNote)
		}
		if o.Reason != "" {
			lines = append(lines, "逻辑："+o.Reason)
		}
	} else if card.Position != nil {
		p := card.Position
		price := p.LastPrice
		if price <= 0 {
			price = p.AvgCost
		}
		pnl := 0.0
		if p.AvgCost > 0 {
			pnl = price/p.AvgCost - 1
		}
		lines = append(lines, "状态：已持仓，不允许补仓；按止损管理。")
		lines = append(lines, fmt.Sprintf("持仓 %d 股  成本 %.2f  现价 %.2f  浮盈 %+.1f%%  止损 %.2f",
			p.Qty, p.AvgCost, price, pnl*100, p.Stop))
		if card.Exit != nil {
			lines = append(lines, "退出计划："+card.Exit.Reason)
		}
	} else {
		lines = append(lines, "状态：未进入最新计划，仅观察，不可直接买入。")
		if card.PlanStatus != "" {
			lines = append(lines, "计划状态："+card.PlanStatus)
		}
		if len(card.Blocked) > 0 {
			lines = append(lines, "未通过原因："+strings.Join(card.Blocked[:minInt(2, len(card.Blocked))], "；"))
		}
		if card.Signal != nil {
			lines = append(lines, fmt.Sprintf("技术参考（不是订单）：止损 %.2f 目标 %.2f", card.Signal.Stop, card.Signal.Target))
		}
	}
	lines = append(lines, "", "【组合】")
	if card.Portfolio != nil && (card.Portfolio.Equity > 0 || len(card.Portfolio.Sectors) > 0) {
		p := card.Portfolio
		found := false
		for _, row := range p.Sectors {
			if row.Sector == card.Sector {
				lines = append(lines, fmt.Sprintf("行业：%s %.1f%%（含计划买入）", card.Sector, row.Pct))
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, fmt.Sprintf("行业：%s（当前计划未统计到该行业）", card.Sector))
		}
		lines = append(lines, fmt.Sprintf("组合 Beta %s  平均相关性 %s  跌停情景 %.1f%%",
			ptrText(p.Beta, 2), ptrText(p.CorrAvg, 2), p.ActualPct))
	} else {
		lines = append(lines, "组合风险：未获取。先运行一次计划，卡片才能读取组合数据。")
	}
	lines = append(lines, "", "【事件】")
	hard := BlockEvents(card.Events)
	if len(hard) > 0 {
		for i, item := range hard {
			if i >= 3 {
				break
			}
			lines = append(lines, fmt.Sprintf("⛔ %s（%s）", item.Title, blank(item.Date)))
		}
	} else if len(card.Events) > 0 {
		for i, item := range card.Events {
			if i >= 3 {
				break
			}
			lines = append(lines, fmt.Sprintf("· %s（%s）", item.Title, blank(item.Date)))
		}
	} else {
		lines = append(lines, "未发现近期硬风险公告/解禁（仍以交易所公告为准）。")
	}
	if card.EventNote != "" {
		lines = append(lines, "注意："+card.EventNote)
	}
	lines = append(lines, "", "【结论】", card.Conclusion, "",
		"未接入：资金流、估值分位、盈利预期、政策评分；不对新闻做情绪加分。",
		"只读卡片，不自动下单。")
	return strings.Join(lines, "\n")
}
