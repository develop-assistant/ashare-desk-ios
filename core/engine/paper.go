package engine

import (
	"fmt"
	"math"
	"strings"
)

type fillBar struct {
	Date      string
	Open      float64
	PrevClose float64
}

func barAfter(f *Frame, cutoff string) (fillBar, bool) {
	if f == nil || f.Len() == 0 || cutoff == "" {
		return fillBar{}, false
	}
	cut, ok := ParseDate(cutoff)
	if !ok {
		return fillBar{}, false
	}
	cut = dateOnly(cut)
	idx := -1
	for i := 0; i < f.Len(); i++ {
		if dateOnly(f.Dates[i]).After(cut) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fillBar{}, false
	}
	prev := 0.0
	if idx > 0 {
		prev = f.Close[idx-1]
	}
	return fillBar{Date: DateText(f.Dates[idx]), Open: f.Open[idx], PrevClose: prev}, true
}

func cutoffOf(order PendingOrder) string {
	if order.LastAttempt != "" {
		return order.LastAttempt
	}
	return order.PlanAsof
}

// FillPendingOrders 撮合所有已到开盘日的本地模拟挂单。先卖后买。
func FillPendingOrders(store *Store, frames map[string]*Frame, s Settings) []string {
	pending := store.PendingOrders()
	if len(pending) == 0 {
		return nil
	}
	account := store.Account(s.Capital)
	logs := []string{}
	done := []int{}
	filled := false
	for _, order := range pending {
		frame := frames[order.Symbol]
		bar, ok := barAfter(frame, cutoffOf(order))
		if !ok {
			continue
		}
		listingDays := 0
		if frame != nil {
			listingDays = frame.Len()
		}
		status, message := "", ""
		if strings.ToUpper(order.Side) == "BUY" {
			status, message = fillBuy(store, order, bar, s, &account, listingDays)
		} else {
			status, message = fillSell(store, order, bar, frame, s, &account, listingDays)
		}
		switch status {
		case "filled":
			done = append(done, order.ID)
			logs = append(logs, "✅ "+message)
			filled = true
		case "cancel":
			done = append(done, order.ID)
			logs = append(logs, "⏭️ "+message)
		case "keep":
			_ = store.MarkPendingAttempt(order.ID, bar.Date)
			logs = append(logs, "⏳ "+message)
		}
	}
	_ = store.DeletePending(done)
	if filled {
		_ = store.SaveAccount(account)
	}
	return logs
}

func fillBuy(store *Store, order PendingOrder, bar fillBar, s Settings, account *Account, listingDays int) (string, string) {
	if _, ok := store.Position(order.Symbol); ok {
		return "cancel", fmt.Sprintf("%s(%s) 已有持仓，模拟盘取消重复买入", order.Name, order.Symbol)
	}
	if bar.PrevClose <= 0 {
		return "cancel", fmt.Sprintf("%s(%s) 缺少前收盘价，模拟盘取消", order.Name, order.Symbol)
	}
	rate := LimitRateWithListing(order.Symbol, order.Name, listingDays)
	if rate > 0 && bar.Open >= bar.PrevClose*(1+rate)*0.999 {
		return "cancel", fmt.Sprintf("%s(%s) 开盘接近涨停，按纪律放弃", order.Name, order.Symbol)
	}
	if order.RefPrice <= 0 {
		return "cancel", fmt.Sprintf("%s(%s) 参考价无效，模拟盘取消", order.Name, order.Symbol)
	}
	if math.Abs(bar.Open/order.RefPrice-1) > s.MaxGap {
		return "cancel", fmt.Sprintf("%s(%s) 开盘 %.2f 偏离参考价 %.2f 超过 %.1f%%，按纪律放弃",
			order.Name, order.Symbol, bar.Open, order.RefPrice, s.MaxGap*100)
	}
	price := Slipped("BUY", bar.Open, s)
	lot := LotSize(order.Symbol)
	qty := RoundLot(order.Symbol, float64(order.Qty))
	if qty < lot {
		return "cancel", fmt.Sprintf("%s(%s) 计划股数不足一手，模拟盘取消", order.Name, order.Symbol)
	}
	fee := TradingCostFor("BUY", order.Symbol, price, qty, s)
	if price*float64(qty)+fee > account.Cash {
		affordable := RoundLot(order.Symbol, (account.Cash-s.MinCommission)/price)
		if affordable < lot {
			return "cancel", fmt.Sprintf("%s(%s) 现金不足，模拟盘取消", order.Name, order.Symbol)
		}
		qty = affordable
		fee = TradingCostFor("BUY", order.Symbol, price, qty, s)
	}
	if price*float64(qty)+fee > account.Cash {
		return "cancel", fmt.Sprintf("%s(%s) 现金不足，模拟盘取消", order.Name, order.Symbol)
	}
	account.Cash -= price*float64(qty) + fee
	strategy := order.Strategy
	if strategy == "" {
		strategy = "manual"
	}
	pos := Position{
		Symbol: order.Symbol, Name: order.Name, Sector: order.Sector, Qty: qty,
		AvgCost: (price*float64(qty) + fee) / float64(qty), Stop: order.Stop,
		Target: order.Target, Strategy: strategy, OpenedOn: bar.Date,
		EntryPrice: price, CostTotal: price*float64(qty) + fee, LastPrice: price,
	}
	_ = store.UpsertPosition(pos)
	store.AddTrade(bar.Date, order.Symbol, order.Name, "BUY", round4(price), qty, round2(fee), nil, strategy, "模拟盘撮合")
	return "filled", fmt.Sprintf("%s(%s) 买入 %d股 @ %.2f", order.Name, order.Symbol, qty, price)
}

func fillSell(store *Store, order PendingOrder, bar fillBar, frame *Frame, s Settings, account *Account, listingDays int) (string, string) {
	pos, ok := store.Position(order.Symbol)
	if !ok {
		return "cancel", fmt.Sprintf("%s(%s) 账上已无持仓，模拟盘取消", order.Name, order.Symbol)
	}
	meta := exitMetaForPosition(pos, frame, bar.Date, order.ExitKind, order.Reason)
	if !CanSellOn(pos, bar.Date) {
		return "keep", fmt.Sprintf("%s(%s) T+1 未到，模拟盘继续排队", order.Name, order.Symbol)
	}
	if bar.PrevClose <= 0 {
		return "cancel", fmt.Sprintf("%s(%s) 缺少前收盘价，模拟盘取消", order.Name, order.Symbol)
	}
	rate := LimitRateWithListing(order.Symbol, order.Name, listingDays)
	if rate > 0 && bar.Open <= bar.PrevClose*(1-rate)*1.001 {
		return "keep", fmt.Sprintf("%s(%s) 开盘接近跌停，卖不出，模拟盘继续排队", order.Name, order.Symbol)
	}
	qty := order.Qty
	if qty > pos.Qty {
		qty = pos.Qty
	}
	if qty != pos.Qty {
		qty = RoundLot(order.Symbol, float64(qty))
	}
	if !ValidSellQty(order.Symbol, pos.Qty, qty) {
		return "keep", fmt.Sprintf("%s(%s) 可卖股数不足一手，模拟盘继续排队", order.Name, order.Symbol)
	}
	price := Slipped("SELL", bar.Open, s)
	fee := TradingCostFor("SELL", order.Symbol, price, qty, s)
	basis := 0.0
	if pos.Qty > 0 {
		basis = pos.CostTotal * float64(qty) / float64(pos.Qty)
	}
	tax, taxNote := SettleDividendTax(&pos, qty, bar.Date)
	proceeds := price*float64(qty) - fee - tax
	pnl := proceeds - basis
	account.Cash += proceeds
	pos.Qty -= qty
	pos.CostTotal = math.Max(0, pos.CostTotal-basis)
	if pos.Qty <= 0 {
		_ = store.RemovePosition(order.Symbol)
	} else {
		pos.AvgCost = pos.CostTotal / float64(pos.Qty)
		pos.LastPrice = price
		if order.StopAfter > 0 {
			pos.HalfTaken = true
			pos.Stop = round2(math.Max(pos.Stop, order.StopAfter))
		}
		_ = store.UpsertPosition(pos)
	}
	strategy := order.Strategy
	if strategy == "" {
		strategy = pos.Strategy
	}
	note := "模拟盘撮合"
	if order.Reason != "" {
		note += "：" + order.Reason
	}
	if taxNote != "" {
		note += "；" + taxNote
	}
	store.AddSellTrade(bar.Date, order.Symbol, order.Name, round4(price), qty,
		round2(fee), round2(tax), floatPtr(round2(pnl)), strategy, note, meta)
	return "filled", fmt.Sprintf("%s(%s) 卖出 %d股 @ %.2f", order.Name, order.Symbol, qty, price)
}

// QueuePlanOrders 把计划挂成模拟盘待成交单。卖单先挂、买单后挂。
func QueuePlanOrders(store *Store, plan Plan) []string {
	orders := append([]Order{}, plan.Exits...)
	orders = append(orders, plan.Entries...)
	_ = store.SavePendingOrders(plan.GeneratedAt, plan.AsOf, orders)
	logs := []string{}
	for _, order := range orders {
		if order.Side == "SELL" {
			logs = append(logs, fmt.Sprintf("挂单卖出 %s(%s) %d股，等待下一交易日开盘", order.Name, order.Symbol, order.Qty))
		} else {
			logs = append(logs, fmt.Sprintf("挂单买入 %s(%s) %d股，参考 %.2f，止损 %.2f，等待下一交易日开盘",
				order.Name, order.Symbol, order.Qty, order.RefPrice, order.Stop))
		}
	}
	return logs
}
