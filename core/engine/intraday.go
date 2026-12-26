package engine

import (
	"fmt"
	"sort"
	"strings"
)

// Alert 一条盘中风控提醒。只提醒，不自动下单、不改账本。
type Alert struct {
	Kind          string       `json:"kind"`
	Symbol        string       `json:"symbol"`
	Name          string       `json:"name"`
	Message       string       `json:"message"`
	T0            bool         `json:"t0"`
	SellableToday bool         `json:"sellable_today"`
	RiskClass     ETFRiskClass `json:"risk_class,omitempty"`
}

func newAlert(kind, symbol, name, message string, sellableToday bool) Alert {
	inst := InstrumentFor(symbol, name)
	return Alert{
		Kind: kind, Symbol: symbol, Name: name, Message: message,
		T0: inst.T0, SellableToday: sellableToday, RiskClass: inst.RiskClass,
	}
}

func sellHint(t0, sellableToday bool) string {
	switch {
	case t0 && sellableToday:
		return "T+0 可当日手动卖出或用券商条件单；系统仍按收盘确认。"
	case t0:
		return "T+0 标的，当前不可当日卖出。"
	case !sellableToday:
		return "今日买入 T+1 不可卖，按收盘确认、下一交易日处理。"
	default:
		return "本系统按收盘价确认、次日开盘卖出。"
	}
}

// Key 同一标的同一类提醒的去重键。
func (a Alert) Key() string { return a.Kind + ":" + a.Symbol }

// IntradayOptions 控制一次盘中检查。
type IntradayOptions struct {
	Auction bool `json:"auction"`
	Mock    bool `json:"mock"`
	Force   bool `json:"force"`
	NoDedup bool `json:"no_dedup"`
}

// IntradayResult 盘中检查结果。Fresh 是去重后真正需要提醒的告警。
type IntradayResult struct {
	GeneratedAt string           `json:"generated_at"`
	Quotes      map[string]Quote `json:"quotes"`
	Alerts      []Alert          `json:"alerts"`
	Fresh       []Alert          `json:"fresh"`
	Checklist   []string         `json:"checklist"`
	Text        string           `json:"text"`
	Skipped     bool             `json:"skipped"`
	Reason      string           `json:"reason"`
	TradingDay  bool             `json:"trading_day"`
	InSession   bool             `json:"in_session"`
	NeedsNotice bool             `json:"needs_notice"`
}

func quoteFromFrame(f *Frame, name string) (Quote, bool) {
	if f == nil || f.Len() == 0 {
		return Quote{}, false
	}
	i := f.Len() - 1
	prev := f.Close[i]
	if i > 0 {
		prev = f.Close[i-1]
	}
	q := Quote{
		Symbol: f.Symbol, Name: name, Price: f.Close[i], Open: f.Open[i],
		PrevClose: prev, High: f.High[i], Low: f.Low[i], Volume: f.Volume[i],
		Time: dateOnly(f.Dates[i]).Format("2006-01-02"),
	}
	return q, q.Price > 0
}

// CheckPositionAlerts 持仓止损、目标与跌停卖不出提醒。
// 默认用当前交易日判断 T+1 是否可卖；需要指定日期时用 checkPositionAlerts。
func CheckPositionAlerts(positions []Position, quotes map[string]Quote) []Alert {
	return checkPositionAlerts(positions, quotes, DateText(Now()))
}

func checkPositionAlerts(positions []Position, quotes map[string]Quote, today string) []Alert {
	alerts := []Alert{}
	for _, pos := range positions {
		quote, ok := quotes[pos.Symbol]
		if !ok || quote.Price <= 0 {
			continue
		}
		inst := InstrumentFor(pos.Symbol, pos.Name)
		sellable := CanSellOn(pos, today)
		rate := LimitRate(pos.Symbol, pos.Name)
		limitDown := 0.0
		if quote.PrevClose > 0 {
			limitDown = quote.PrevClose * (1 - rate)
		}
		if pos.Stop > 0 && quote.Price <= pos.Stop {
			if limitDown > 0 && quote.Price <= limitDown*1.001 {
				alerts = append(alerts, newAlert("limit_down_stop", pos.Symbol, pos.Name,
					fmt.Sprintf("%s(%s) 已跌破止损 %.2f，现价 %.2f，且接近跌停，可能卖不出；%s不要撤止损，继续排队。",
						pos.Name, pos.Symbol, pos.Stop, quote.Price, sellHint(inst.T0, sellable)), sellable))
			} else {
				alerts = append(alerts, newAlert("stop", pos.Symbol, pos.Name,
					fmt.Sprintf("%s(%s) 触及止损 %.2f，现价 %.2f。%s不要补仓、不放大止损。",
						pos.Name, pos.Symbol, pos.Stop, quote.Price, sellHint(inst.T0, sellable)), sellable))
			}
			continue
		}
		if pos.Target > 0 && quote.Price >= pos.Target {
			suffix := "当前仓位"
			if pos.HalfTaken {
				suffix = "剩余仓位"
			}
			msg := fmt.Sprintf("%s(%s) 达到目标 %.2f，现价 %.2f。按计划处理%s，不追高。",
				pos.Name, pos.Symbol, pos.Target, quote.Price, suffix)
			if inst.T0 && sellable {
				msg += "T+0 当日可手动减仓/止盈；系统计划仍按收盘确认。"
			} else if !sellable {
				msg += sellHint(inst.T0, sellable)
			}
			alerts = append(alerts, newAlert("target", pos.Symbol, pos.Name, msg, sellable))
			continue
		}
		if pos.Stop > 0 && quote.Price <= pos.Stop*1.01 {
			msg := fmt.Sprintf("%s(%s) 距止损 %.2f 不足 1%%，现价 %.2f。提前准备，可先挂好券商条件单，不要等破位再慌。",
				pos.Name, pos.Symbol, pos.Stop, quote.Price)
			if inst.T0 || !sellable {
				msg += sellHint(inst.T0, sellable)
			}
			alerts = append(alerts, newAlert("near_stop", pos.Symbol, pos.Name, msg, sellable))
			continue
		}
		if alert, ok := t0ProfitTrailAlert(pos, quote, inst, sellable); ok {
			alerts = append(alerts, alert)
		}
	}
	return alerts
}

// t0ProfitTrailAlert 对 T+0 ETF 发出盘中利润保护提醒：
// 盘中最高价相对成本曾浮盈至少 1%，现价从日内高点回吐一半以上，且尚未触及止损。
// 只提醒上移止损/保护利润，不自动卖出，也不替代收盘确认规则。
func t0ProfitTrailAlert(pos Position, quote Quote, inst Instrument, sellable bool) (Alert, bool) {
	if !inst.T0 || inst.RiskClass == ETFRiskNone || !sellable || quote.High <= 0 || pos.EntryPrice <= 0 || pos.Stop <= 0 {
		return Alert{}, false
	}
	profitHigh := quote.High - pos.EntryPrice
	giveback := quote.High - quote.Price
	if profitHigh < pos.EntryPrice*0.01 || giveback < profitHigh*0.5 {
		return Alert{}, false
	}
	label := ""
	if pos.HalfTaken {
		label = "剩余仓位"
	}
	msg := fmt.Sprintf("%s(%s) %sT+0 盘中最高 %.2f，较成本 %.2f 曾浮盈 %.1f%%，现价 %.2f 已回吐超过一半涨幅，仍高于止损 %.2f。可考虑上移止损或保护利润；系统只提醒，不自动卖出。",
		pos.Name, pos.Symbol, label, quote.High, pos.EntryPrice, profitHigh/pos.EntryPrice*100, quote.Price, pos.Stop)
	return newAlert("t0_profit_trail", pos.Symbol, pos.Name, msg, sellable), true
}

// CheckPendingAlerts 待成交挂单的开盘偏离、涨跌停与止损提醒。
func CheckPendingAlerts(pending []PendingOrder, quotes map[string]Quote, s Settings) []Alert {
	alerts := []Alert{}
	for _, order := range pending {
		quote, ok := quotes[order.Symbol]
		if !ok {
			continue
		}
		openPrice := quote.Open
		if openPrice <= 0 {
			openPrice = quote.Price
		}
		if openPrice <= 0 {
			continue
		}
		rate := LimitRate(order.Symbol, order.Name)
		if strings.EqualFold(order.Side, "BUY") {
			ref := order.RefPrice
			if ref > 0 && absFloat(openPrice/ref-1) > s.MaxGap {
				high, low := ref*(1+s.MaxGap), ref*(1-s.MaxGap)
				alerts = append(alerts, newAlert("buy_gap", order.Symbol, order.Name,
					fmt.Sprintf("%s(%s) 开盘 %.2f 偏离参考价 %.2f 超过 %.1f%%（区间 %.2f-%.2f）。按纪律放弃这笔买入。",
						order.Name, order.Symbol, openPrice, ref, s.MaxGap*100, low, high), false))
			} else if quote.PrevClose > 0 && openPrice >= quote.PrevClose*(1+rate)*0.999 {
				alerts = append(alerts, newAlert("buy_limit_up", order.Symbol, order.Name,
					fmt.Sprintf("%s(%s) 开盘接近涨停，按纪律放弃追买。", order.Name, order.Symbol), false))
			}
			continue
		}
		if quote.PrevClose > 0 && openPrice <= quote.PrevClose*(1-rate)*1.001 {
			alerts = append(alerts, newAlert("sell_limit_down", order.Symbol, order.Name,
				fmt.Sprintf("%s(%s) 开盘接近跌停，卖不出；止损不撤，继续排队。", order.Name, order.Symbol), false))
		} else if order.Stop > 0 && quote.Price <= order.Stop {
			alerts = append(alerts, newAlert("sell_stop", order.Symbol, order.Name,
				fmt.Sprintf("%s(%s) 已触及挂单止损 %.2f，现价 %.2f，确认卖单状态。",
					order.Name, order.Symbol, order.Stop, quote.Price), false))
		}
	}
	return alerts
}

// AuctionChecklist 9:25 集合竞价清单：给每笔挂单算出明确的放弃/跌停价格。
func AuctionChecklist(pending []PendingOrder, quotes map[string]Quote, s Settings) []string {
	lines := []string{}
	for _, order := range pending {
		quote := quotes[order.Symbol]
		if strings.EqualFold(order.Side, "BUY") {
			if order.RefPrice <= 0 {
				continue
			}
			high, low := order.RefPrice*(1+s.MaxGap), order.RefPrice*(1-s.MaxGap)
			now := ""
			if quote.Open > 0 {
				now = fmt.Sprintf("，竞价 %.2f", quote.Open)
			}
			lines = append(lines, fmt.Sprintf("%s(%s) 买入参考 %.2f：开盘高于 %.2f 或低于 %.2f 放弃%s",
				order.Name, order.Symbol, order.RefPrice, high, low, now))
			continue
		}
		limit := ""
		if quote.PrevClose > 0 {
			limit = fmt.Sprintf("，跌停参考 %.2f", quote.PrevClose*(1-LimitRate(order.Symbol, order.Name)))
		}
		lines = append(lines, fmt.Sprintf("%s(%s) 卖出挂单，止损 %.2f%s；跌停卖不出就继续排队",
			order.Name, order.Symbol, order.Stop, limit))
	}
	return lines
}

func formatIntraday(alerts []Alert, checklist []string) string {
	lines := []string{"【盘中风控】", "只提醒，不自动下单。"}
	if len(checklist) > 0 {
		lines = append(lines, "", "【9:25 集合竞价清单】")
		for _, item := range checklist {
			lines = append(lines, "- "+item)
		}
	}
	if len(alerts) > 0 {
		lines = append(lines, "", "【告警】")
		for _, item := range alerts {
			lines = append(lines, "- "+item.Message)
		}
	} else if len(checklist) == 0 {
		lines = append(lines, "", "没有新的止损/目标/涨跌停告警。")
	}
	return strings.Join(lines, "\n")
}

// Intraday 执行一次盘中检查。默认在休市时跳过；Force 可手工强制检查。
func (d *Desk) Intraday(opts IntradayOptions) IntradayResult {
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()

	now := Now()
	result := IntradayResult{
		GeneratedAt: now.Format("2006-01-02 15:04:05"),
		Quotes:      map[string]Quote{},
		TradingDay:  IsTradingDay(s, now),
		InSession:   IsMarketSession(now),
	}
	if !opts.Mock && !opts.Force && (!result.TradingDay || !result.InSession) {
		result.Skipped = true
		result.Reason = "当前休市或不在交易时段，跳过盘中检查。"
		result.Text = result.Reason
		return result
	}

	positions := d.store.Positions()
	pending := d.store.PendingOrders()
	if len(positions) == 0 && len(pending) == 0 {
		result.Skipped = true
		result.Reason = "没有持仓和挂单，盘中风控无事可做。"
		result.Text = result.Reason
		return result
	}

	symbols := []string{}
	seen := map[string]bool{}
	for _, item := range positions {
		if !seen[item.Symbol] {
			seen[item.Symbol] = true
			symbols = append(symbols, item.Symbol)
		}
	}
	for _, item := range pending {
		if !seen[item.Symbol] {
			seen[item.Symbol] = true
			symbols = append(symbols, item.Symbol)
		}
	}
	sort.Strings(symbols)
	names := map[string]string{}
	for _, item := range watchlist {
		names[item.Symbol] = item.Name
	}
	for _, item := range positions {
		names[item.Symbol] = item.Name
	}
	for _, item := range pending {
		names[item.Symbol] = item.Name
	}

	if opts.Mock {
		frames, _, _ := LoadMarket(s, watchlistForSymbols(symbols, names), nil, 40, false, s.ScreenWorkers)
		for _, symbol := range symbols {
			if q, ok := quoteFromFrame(frames[symbol], names[symbol]); ok {
				result.Quotes[symbol] = q
			}
		}
	} else {
		result.Quotes = FetchQuotes(symbols)
	}
	if len(result.Quotes) == 0 {
		result.Reason = "实时行情没有取到，本轮不告警。请检查网络或数据源。"
		result.Text = result.Reason
		return result
	}
	// 盘中轮询也把现价写回持仓，避免用户只在手动刷新时才看到新价格。
	if !opts.Mock {
		applyQuotesToPositions(d.store, result.Quotes)
	}
	for symbol, q := range result.Quotes {
		if q.Name == "" {
			q.Name = names[symbol]
		}
		result.Quotes[symbol] = q
	}

	day := now.Format("2006-01-02")
	result.Alerts = append(checkPositionAlerts(positions, result.Quotes, day), CheckPendingAlerts(pending, result.Quotes, s)...)
	if opts.Auction || IsAuctionTime(now) {
		result.Checklist = AuctionChecklist(pending, result.Quotes, s)
	}

	if !opts.NoDedup {
		for _, alert := range result.Alerts {
			if d.store.GetKV("intraday:"+day+":"+alert.Key()) != "1" {
				result.Fresh = append(result.Fresh, alert)
			}
		}
		checklistKey := "intraday:" + day + ":checklist"
		if len(result.Checklist) > 0 && d.store.GetKV(checklistKey) == "1" {
			result.Checklist = nil
		} else if len(result.Checklist) > 0 {
			_ = d.store.SetKV(checklistKey, "1")
		}
		for _, alert := range result.Fresh {
			_ = d.store.SetKV("intraday:"+day+":"+alert.Key(), "1")
		}
	} else {
		result.Fresh = append(result.Fresh, result.Alerts...)
	}

	if len(result.Fresh) == 0 && len(result.Checklist) == 0 {
		result.Text = "没有新的盘中告警。"
		return result
	}
	result.NeedsNotice = true
	result.Text = formatIntraday(result.Fresh, result.Checklist)
	return result
}

func watchlistForSymbols(symbols []string, names map[string]string) []Watch {
	out := make([]Watch, 0, len(symbols))
	for _, symbol := range symbols {
		name := names[symbol]
		if name == "" {
			name = symbol
		}
		out = append(out, Watch{Symbol: symbol, Name: name, Exchange: InferExchange(symbol), Sector: "其他"})
	}
	return out
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
