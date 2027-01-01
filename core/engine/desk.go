package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const timeStopCooldownDays = 5

func tradingCalendarForDecide(s Settings, index *Frame) TradingCalendar {
	if index != nil && index.Len() > 0 {
		cal := TradingCalendar{Dates: map[string]bool{}}
		for _, day := range index.Dates {
			key := DateText(dateOnly(day))
			cal.Dates[key] = true
			if cal.First == "" || key < cal.First {
				cal.First = key
			}
			if cal.Last == "" || key > cal.Last {
				cal.Last = key
			}
		}
		return cal
	}
	return LoadTradingCalendar(s)
}

func lastSellBySymbol(trades []Trade) map[string]Trade {
	last := map[string]Trade{}
	for _, t := range orderedTrades(trades) {
		if strings.EqualFold(t.Side, "SELL") {
			last[t.Symbol] = t
		}
	}
	return last
}

// timeStopCooldownReason 同一只标的刚因时间止损离场且仍在原卖出价 ±3% 内震荡时，
// 短期（5 个交易日内）拦截非趋势突破买点，避免在横盘期反复同位摩擦。
func timeStopCooldownReason(lastSells map[string]Trade, cal TradingCalendar, symbol, asof string, sig Signal) string {
	if sig.Strategy == "trend" {
		return ""
	}
	last, ok := lastSells[symbol]
	if !ok || !strings.Contains(last.Note, "时间止损") {
		return ""
	}
	sold, ok1 := ParseDate(last.TS)
	cur, ok2 := ParseDate(asof)
	if !ok1 || !ok2 {
		return ""
	}
	elapsed := tradingDaysAfterWithCalendar(cal, dateOnly(sold), dateOnly(cur))
	if elapsed < 0 || elapsed >= timeStopCooldownDays {
		return ""
	}
	if last.Price > 0 && math.Abs(sig.Price/last.Price-1) <= 0.03 {
		return fmt.Sprintf("%s(%s) 刚因时间止损离场 %d 个交易日且仍在原价附近（%.2f vs %.2f），冷却避让同位摩擦",
			sig.Name, sig.Symbol, elapsed, sig.Price, last.Price)
	}
	return ""
}

// MarkEquity 用最新收盘价重估持仓市值。
func MarkEquity(cash float64, positions []Position, frames map[string]*Frame) float64 {
	total := cash
	for i := range positions {
		if f := frames[positions[i].Symbol]; f != nil && f.Len() > 0 {
			positions[i].LastPrice = f.Last("close")
		}
		price := positions[i].LastPrice
		if price <= 0 {
			price = positions[i].EntryPrice
		}
		if price <= 0 {
			price = positions[i].AvgCost
		}
		total += price * float64(positions[i].Qty)
	}
	return total
}

// LossStreak 最近连续亏损的平仓回合数。同一持仓的分批卖出合并为一笔。
func LossStreak(trades []Trade) int {
	outcomes := RoundTripOutcomes(trades)
	streak := 0
	for i := len(outcomes) - 1; i >= 0; i-- {
		if outcomes[i].IsFeeOnlyLoss() {
			continue
		}
		if outcomes[i].IsDirectionalLoss() {
			streak++
		} else {
			break
		}
	}
	return streak
}

func staleFrame(f *Frame, asof string, maxDays int) bool {
	if f == nil || f.Len() == 0 {
		return true
	}
	cut, ok := ParseDate(asof)
	if !ok {
		cut = Now()
	}
	last := dateOnly(f.Dates[f.Len()-1])
	return last.Before(dateOnly(cut).AddDate(0, 0, -maxDays))
}

// DecideArgs 是生成次日计划的全部输入。
type DecideArgs struct {
	Frames            map[string]*Frame
	Index             *Frame
	Positions         []Position
	Account           Account
	Settings          Settings
	Watchlist         []Watch
	Trades            []Trade
	PendingBuy        map[string]bool
	Quality           map[string]QualityFlag
	Events            map[string][]EventRisk
	External          ExternalRisk
	Headlines         map[string][]string
	IncludeEventNotes bool
}

// DecideResult 返回计划、更新后的账户和持仓。
type DecideResult struct {
	Plan      Plan
	Account   Account
	Positions []Position
}

// Decide 把行情、持仓和风险收成一份次日计划。这里不下单。
func Decide(args DecideArgs) DecideResult {
	positions := append([]Position(nil), args.Positions...)
	account := args.Account
	settings := args.Settings
	trades := args.Trades
	pendingBuy := nonNilSet(args.PendingBuy)
	quality := args.Quality
	if quality == nil {
		quality = map[string]QualityFlag{}
	}
	events := args.Events
	if events == nil {
		events = map[string][]EventRisk{}
	}
	headlines := args.Headlines
	if headlines == nil {
		headlines = map[string][]string{}
	}
	external := args.External
	if external.Note == "" {
		external = NoExternal()
	}
	asof := AsOfDate(args.Frames, args.Index)
	market := MarketFromIndex(args.Index)
	equity := MarkEquity(account.Cash, positions, args.Frames)
	peak := math.Max(account.PeakEquity, equity)
	if peak <= 0 {
		peak = equity
	}
	drawdown := 0.0
	if peak > 0 {
		drawdown = equity/peak - 1
	}
	account.LastEquity = equity
	account.PeakEquity = peak

	accountAllow := true
	accountScale := external.Scale
	blocked := []string{}
	notes := []string{external.Note}
	if drawdown <= -settings.DDHalt {
		accountAllow = false
		accountScale = 0
		blocked = append(blocked, fmt.Sprintf("账户回撤 %.1f%%，达到 %.0f%%，停止新开仓", drawdown*100, settings.DDHalt*100))
	} else if drawdown <= -settings.DDHalf {
		accountScale *= 0.5
		notes = append(notes, fmt.Sprintf("账户回撤 %.1f%%，新开仓风险预算再减半", drawdown*100))
	}
	if account.DayPnlPct <= -settings.DailyLossHalt {
		accountAllow = false
		blocked = append(blocked, fmt.Sprintf("上一交易日权益下跌 %.1f%%，今天不开新仓", account.DayPnlPct*100))
	}
	lossHalt := EvaluateLossHalt(trades, settings, asof)
	account.LossStreak = lossHalt.Streak
	if lossHalt.Halted {
		accountAllow = false
		blocked = append(blocked, lossHalt.Reason)
	} else if lossHalt.Probation {
		accountScale *= lossHalt.ResumeScale
		notes = append(notes, lossHalt.Reason)
	}

	allow := market.AllowNew && accountAllow
	scale := math.Min(1.0, market.Scale*accountScale)
	if !allow {
		blocked = append(blocked, market.Reason)
	} else if external.BlockProTrend && !market.PanicOnly {
		notes = append(notes, "外盘剧烈走弱时，突破、回踩和区间低吸都先停，只留情绪确认。")
	}
	if !allow {
		market.Scale = 0
	} else {
		market.Scale = scale
	}
	market.AllowNew = allow

	notes = append(notes, TightenStops(args.Frames, positions)...)
	exits := PlanExits(args.Frames, positions, settings)
	exitQty := map[string]int{}
	for _, item := range exits {
		exitQty[item.Symbol] = item.Qty
	}
	fullExit := map[string]bool{}
	for _, pos := range positions {
		if exitQty[pos.Symbol] >= pos.Qty && pos.Qty > 0 {
			fullExit[pos.Symbol] = true
		}
	}

	signals := []Signal{}
	eventNotes := []string{}
	hasIndependentETFSignal := false
	if accountAllow {
		cal := tradingCalendarForDecide(settings, args.Index)
		lastSells := lastSellBySymbol(trades)
		watchBySymbol := map[string]Watch{}
		for _, item := range args.Watchlist {
			watchBySymbol[item.Symbol] = item
		}
		symbols := make([]string, 0, len(args.Frames))
		for symbol := range args.Frames {
			symbols = append(symbols, symbol)
		}
		sort.Strings(symbols)
		for _, symbol := range symbols {
			frame := args.Frames[symbol]
			meta, ok := watchBySymbol[symbol]
			name := symbol
			sector := "其他"
			if ok {
				name, sector = meta.Name, meta.Sector
			}
			sleeve := SleeveOf(symbol, name)
			inst := InstrumentFor(symbol, name)
			independentETF := sleeve == SleeveETF && inst.RiskClass.Independent()
			offshoreEquity := sleeve == SleeveETF && inst.RiskClass == ETFRiskCrossBorderEquity
			if !allow && !independentETF {
				continue
			}
			if allowed, reason := BoardAllowed(symbol, name, settings); !allowed {
				blocked = append(blocked, fmt.Sprintf("%s(%s) %s，跳过新开仓", name, symbol, reason))
				continue
			}
			if frame == nil || frame.Len() < settings.MinBars {
				continue
			}
			if staleFrame(frame, asof, settings.StaleDays) {
				blocked = append(blocked, fmt.Sprintf("%s(%s) 行情过期，跳过", name, symbol))
				continue
			}
			flags, hasFlags := quality[symbol]
			if hasFlags && !flags.CanOpen() {
				detail := joinStr(flags.Notes, "；")
				if detail == "" {
					detail = "数据质量异常"
				}
				blocked = append(blocked, fmt.Sprintf("%s(%s) %s，跳过新开仓", name, symbol, detail))
				continue
			}
			if hasFlags && flags.LimitUp {
				blocked = append(blocked, fmt.Sprintf("%s(%s) 涨停附近，不追买", name, symbol))
				continue
			}
			if hasFlags && flags.LimitDown {
				blocked = append(blocked, fmt.Sprintf("%s(%s) 跌停附近，不接飞刀", name, symbol))
				continue
			}
			eventItems := events[symbol]
			hard := BlockEvents(eventItems)
			if len(hard) > 0 {
				when := ""
				if hard[0].Date != "" {
					when = "（" + hard[0].Date + "）"
				}
				blocked = append(blocked, fmt.Sprintf("%s(%s) 事件否决：%s%s", name, symbol, hard[0].Title, when))
				continue
			}
			if len(eventItems) > 0 {
				eventNotes = append(eventNotes, fmt.Sprintf("%s(%s) 事件提示：%s，自行确认影响", name, symbol, eventItems[0].Title))
			}
			var sig *Signal
			if sleeve == SleeveETF {
				etfMarket := market
				if independentETF && !(offshoreEquity && external.BlockProTrend) &&
					(!allow || market.Trend == "downtrend" || market.PanicOnly) {
					// 防守型 T+0 与跨境权益 ETF 不直接套用沪深300趋势，按自身趋势独立评估；
					// 跨境权益仍受外盘 BlockProTrend 约束，国内权益 ETF 继续跟随A股大盘。
					etfMarket = MarketState{Trend: "sideways", Scale: 0.7, AllowNew: true}
				}
				sig = BestETFSignal(frame, symbol, name, sector, etfMarket, settings)
			} else {
				sig = BestSignal(frame, symbol, name, sector, market)
			}
			if sig == nil {
				continue
			}
			if !independentETF {
				if market.Trend == "downtrend" && (sig.Strategy == "trend" || sig.Strategy == "etf_trend") {
					blocked = append(blocked, fmt.Sprintf("%s(%s) 指数空头，不做趋势突破", name, symbol))
					continue
				}
				if market.PanicOnly && sig.Strategy != "panic" && sig.Strategy != "etf_rebalance" {
					blocked = append(blocked, fmt.Sprintf("%s(%s) 指数只放开情绪修复和 ETF 再平衡", name, symbol))
					continue
				}
			}
			// 外盘剧烈走弱不只封杀个股，也封杀跨境权益 ETF 的趋势顺势单；
			// 黄金/债券/商品等防守型 T+0 ETF 仍可独立评估。
			if (!independentETF || offshoreEquity) && external.BlockProTrend &&
				(sig.Strategy == "trend" || sig.Strategy == "swing" || sig.Strategy == "range" || sig.Strategy == "etf_trend") {
				blocked = append(blocked, fmt.Sprintf("%s(%s) 外盘走弱，放弃%s", name, symbol, sig.Stage))
				continue
			}
			if veto := HeadlineVeto(headlines[symbol]); veto != "" {
				blocked = append(blocked, fmt.Sprintf("%s(%s) 出现「%s」，这只票放弃", name, symbol, veto))
				continue
			}
			if reason := timeStopCooldownReason(lastSells, cal, symbol, asof, *sig); reason != "" {
				blocked = append(blocked, reason)
				continue
			}
			if independentETF {
				hasIndependentETFSignal = true
			}
			signals = append(signals, *sig)
		}
	}
	entries := []Order{}
	independentOnly := false
	if len(signals) > 0 && (allow || hasIndependentETFSignal) {
		selectMarket := market
		if !allow && hasIndependentETFSignal {
			// 大盘走熊停开个股时，独立 T+0 ETF 仍受账户风险折扣与 ETF 系数双层控制。
			selectMarket = MarketState{
				Trend:    "sideways",
				Scale:    math.Min(1.0, 0.7*accountScale),
				AllowNew: true,
			}
		}
		var more []string
		entries, more = SelectEntries(signals, args.Frames, positions, account, selectMarket, settings,
			trades, fullExit, pendingBuy, asof)
		blocked = append(blocked, more...)
		if !allow && len(entries) > 0 {
			allow = true
			scale = selectMarket.Scale
			independentOnly = true
			notes = append(notes, "沪深300偏弱停开个股，仅放开黄金/债券/跨境等独立 T+0 ETF 袖套。")
		}
	}
	if len(exits) == 0 && len(entries) == 0 {
		notes = append(notes, "今天没有要执行的单子。空仓是允许的结果。")
	}
	notes = append(notes,
		"买入只在下一交易日开盘执行。开盘价相对参考价偏离超过 1.5% 就放弃。",
		"卖出不受 1.5% 限制。跌停卖不出就继续排队，止损不撤。",
		"新开仓只用账上已有现金，不算明天卖出才能回来的钱。",
		"下跌途中没有买点，也绝不补仓。情绪单只出现在连跌之后、还贴着低点的确认阳线。",
		"情绪单的风险预算固定用最小档，持有超过 5 个交易日没到目标就卖。",
	)
	if args.IncludeEventNotes || len(eventNotes) > 0 {
		if len(eventNotes) > 0 {
			if len(eventNotes) > 5 {
				eventNotes = eventNotes[:5]
			}
			notes = append(notes, eventNotes...)
			notes = append(notes, "公告/解禁/减持只做否决和提示，不构成买卖建议。")
		}
	}
	workingScale := 0.0
	if allow {
		workingScale = scale
	}
	riskBook := AssessPortfolio(positions, entries, args.Frames, args.Index, equity, settings, events, drawdown)
	advice := []StopAdvice{}
	for _, pos := range positions {
		if f := args.Frames[pos.Symbol]; f != nil && f.Len() > 0 {
			if adv, err := SuggestStop(pos, f, settings, equity); err == nil {
				advice = append(advice, adv)
			}
		}
	}
	marketText := market.Reason
	if independentOnly {
		marketText = "沪深300偏弱，停开个股；仅放开独立 T+0 ETF 袖套"
	}
	plan := Plan{
		AsOf: asof, GeneratedAt: Now().Format("2006-01-02 15:04"),
		MarketText: marketText + " " + external.Note,
		AllowNew:   allow, RiskScale: round2(workingScale), Equity: round2(equity),
		Cash: round2(account.Cash), Drawdown: round4(drawdown), Exits: exits,
		Entries: entries, Blocked: blocked, Notes: notes, Portfolio: riskBook,
		HoldingsAdvice: advice,
	}
	return DecideResult{Plan: plan, Account: account, Positions: positions}
}
