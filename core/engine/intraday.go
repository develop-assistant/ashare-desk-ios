package engine

import (
	"fmt"
	"sort"
	"strings"
)

// Alert 一条盘中风控提醒。只提醒，不自动下单、不改账本。
type Alert struct {
	Kind    string `json:"kind"`
	Symbol  string `json:"symbol"`
	Name    string `json:"name"`
	Message string `json:"message"`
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
func CheckPositionAlerts(positions []Position, quotes map[string]Quote) []Alert {
	alerts := []Alert{}
	for _, pos := range positions {
		quote, ok := quotes[pos.Symbol]
		if !ok || quote.Price <= 0 {
			continue
		}
		rate := LimitRate(pos.Symbol, pos.Name)
		limitDown := 0.0
		if quote.PrevClose > 0 {
			limitDown = quote.PrevClose * (1 - rate)
		}
		if pos.Stop > 0 && quote.Price <= pos.Stop {
			if limitDown > 0 && quote.Price <= limitDown*1.001 {
				alerts = append(alerts, Alert{
					Kind: "limit_down_stop", Symbol: pos.Symbol, Name: pos.Name,
					Message: fmt.Sprintf("%s(%s) 已跌破止损 %.2f，现价 %.2f，且接近跌停，可能卖不出；不要撤止损，继续排队。",
						pos.Name, pos.Symbol, pos.Stop, quote.Price),
				})
			} else {
				alerts = append(alerts, Alert{
					Kind: "stop", Symbol: pos.Symbol, Name: pos.Name,
					Message: fmt.Sprintf("%s(%s) 触及止损 %.2f，现价 %.2f。本系统按收盘价确认、次日开盘卖出；要触线即走，请用券商条件单或手动执行，不补仓、不放大止损。",
						pos.Name, pos.Symbol, pos.Stop, quote.Price),
				})
			}
			continue
		}
		if pos.Target > 0 && quote.Price >= pos.Target {
			suffix := "当前仓位"
			if pos.HalfTaken {
				suffix = "剩余仓位"
			}
			alerts = append(alerts, Alert{
				Kind: "target", Symbol: pos.Symbol, Name: pos.Name,
				Message: fmt.Sprintf("%s(%s) 达到目标 %.2f，现价 %.2f。按计划处理%s，不追高。",
					pos.Name, pos.Symbol, pos.Target, quote.Price, suffix),
			})
			continue
		}
		if pos.Stop > 0 && quote.Price <= pos.Stop*1.01 {
			alerts = append(alerts, Alert{
				Kind: "near_stop", Symbol: pos.Symbol, Name: pos.Name,
				Message: fmt.Sprintf("%s(%s) 距止损 %.2f 不足 1%%，现价 %.2f。提前准备，可先挂好券商条件单，不要等破位再慌。",
					pos.Name, pos.Symbol, pos.Stop, quote.Price),
			})
		}
	}
	return alerts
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
				alerts = append(alerts, Alert{
					Kind: "buy_gap", Symbol: order.Symbol, Name: order.Name,
					Message: fmt.Sprintf("%s(%s) 开盘 %.2f 偏离参考价 %.2f 超过 %.1f%%（区间 %.2f-%.2f）。按纪律放弃这笔买入。",
						order.Name, order.Symbol, openPrice, ref, s.MaxGap*100, low, high),
				})
			} else if quote.PrevClose > 0 && openPrice >= quote.PrevClose*(1+rate)*0.999 {
				alerts = append(alerts, Alert{
					Kind: "buy_limit_up", Symbol: order.Symbol, Name: order.Name,
					Message: fmt.Sprintf("%s(%s) 开盘接近涨停，按纪律放弃追买。", order.Name, order.Symbol),
				})
			}
			continue
		}
		if quote.PrevClose > 0 && openPrice <= quote.PrevClose*(1-rate)*1.001 {
			alerts = append(alerts, Alert{
				Kind: "sell_limit_down", Symbol: order.Symbol, Name: order.Name,
				Message: fmt.Sprintf("%s(%s) 开盘接近跌停，卖不出；止损不撤，继续排队。", order.Name, order.Symbol),
			})
		} else if order.Stop > 0 && quote.Price <= order.Stop {
			alerts = append(alerts, Alert{
				Kind: "sell_stop", Symbol: order.Symbol, Name: order.Name,
				Message: fmt.Sprintf("%s(%s) 已触及挂单止损 %.2f，现价 %.2f，确认卖单状态。",
					order.Name, order.Symbol, order.Stop, quote.Price),
			})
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

	result.Alerts = append(CheckPositionAlerts(positions, result.Quotes), CheckPendingAlerts(pending, result.Quotes, s)...)
	if opts.Auction || IsAuctionTime(now) {
		result.Checklist = AuctionChecklist(pending, result.Quotes, s)
	}

	day := now.Format("2006-01-02")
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
