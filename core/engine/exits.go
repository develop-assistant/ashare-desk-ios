package engine

import (
	"fmt"
	"math"
	"strings"
	"time"
)

func barsHeld(f *Frame, openedOn string) int {
	return barsHeldThrough(f, openedOn, "")
}

func barsHeldThrough(f *Frame, openedOn, throughDate string) int {
	if openedOn == "" || f == nil || f.Len() == 0 {
		return 0
	}
	opened, ok := ParseDate(openedOn)
	if !ok {
		return 0
	}
	through, hasThrough := time.Time{}, false
	if throughDate != "" {
		if t, ok := ParseDate(throughDate); ok {
			through, hasThrough = dateOnly(t), true
		}
	}
	count := 0
	for _, d := range f.Dates {
		day := dateOnly(d)
		if day.After(dateOnly(opened)) && (!hasThrough || !day.After(through)) {
			count++
		}
	}
	return count
}

// maxHighSince 返回从开仓日（含）到 throughDate（含）之间的最高价。
// throughDate 为空表示取到行情最后一根；开仓日当天按开盘成交，盘中高点计入持仓期进展。
func maxHighSince(f *Frame, openedOn, throughDate string) float64 {
	if openedOn == "" || f == nil || f.Len() == 0 {
		return 0
	}
	opened, ok := ParseDate(openedOn)
	if !ok {
		return 0
	}
	opened = dateOnly(opened)
	through, hasThrough := time.Time{}, false
	if throughDate != "" {
		if t, ok := ParseDate(throughDate); ok {
			through, hasThrough = dateOnly(t), true
		}
	}
	best := 0.0
	for i, d := range f.Dates {
		day := dateOnly(d)
		if day.Before(opened) || (hasThrough && day.After(through)) {
			continue
		}
		high := f.High[i]
		if !Valid(high) || high <= 0 {
			high = f.Close[i]
		}
		if high > best {
			best = high
		}
	}
	return best
}

// exitMetaForPosition 记录卖出时的退出原因、开仓价、ATR 与持仓期间最高价，
// 供时间止损后的再入场判断使用，避免未来依赖中文备注识别。
func exitMetaForPosition(pos Position, f *Frame, date, exitKind, exitReason string) TradeExitMeta {
	if exitKind == "" && strings.Contains(exitReason, "时间止损") {
		exitKind = "time"
	}
	entry := pos.EntryPrice
	if entry <= 0 {
		entry = pos.AvgCost
	}
	atr := 0.0
	if f != nil && f.Len() > 0 {
		idx := f.Len() - 1
		if date != "" {
			if through, ok := ParseDate(date); ok {
				through = dateOnly(through)
				idx = -1
				for i, d := range f.Dates {
					if !dateOnly(d).After(through) {
						idx = i
					}
				}
			}
		}
		if idx >= 0 {
			atr = f.At("ATR14", idx)
			if !Valid(atr) || atr <= 0 {
				if price := f.Close[idx]; Valid(price) && price > 0 {
					atr = price * 0.02
				}
			}
		}
	}
	return TradeExitMeta{
		ExitKind:   exitKind,
		ExitReason: exitReason,
		EntryPrice: entry,
		ExitATR:    atr,
		HoldHigh:   maxHighSince(f, pos.OpenedOn, date),
		HeldDays:   barsHeldThrough(f, pos.OpenedOn, date),
	}
}

// TightenStops 目标减仓之后止损只上移，用收盘价减 2.5 倍 ATR。
func TightenStops(frames map[string]*Frame, positions []Position) []string {
	notes := []string{}
	for i := range positions {
		pos := &positions[i]
		if !pos.HalfTaken {
			continue
		}
		f := frames[pos.Symbol]
		if f == nil || f.Len() == 0 {
			continue
		}
		closePrice := f.Last("close")
		atr := Pick(f.Last("ATR14"), closePrice*0.02)
		trail := closePrice - 2.5*atr
		capped := math.Min(math.Max(pos.Stop, math.Max(pos.EntryPrice, trail)), closePrice*0.999)
		newStop := round2(capped)
		if newStop > pos.Stop+0.009 && newStop < closePrice {
			pos.Stop = newStop
			notes = append(notes, fmt.Sprintf("%s 剩余仓止损上移到 %.2f", pos.Name, newStop))
		}
	}
	return notes
}

// PlanExits 出场防线：止损 > 趋势破坏 > 区间上沿 > 情绪超时 > 时间止损 > 目标减仓。
func PlanExits(frames map[string]*Frame, positions []Position, s Settings) []Order {
	orders := []Order{}
	for i := range positions {
		pos := &positions[i]
		f := frames[pos.Symbol]
		if f == nil || f.Len() == 0 || pos.Qty <= 0 {
			continue
		}
		idx := f.Len() - 1
		price := f.Close[idx]
		pos.LastPrice = price
		lot := LotSize(pos.Symbol)
		full := Order{
			Symbol: pos.Symbol, Name: pos.Name, Side: "SELL", Qty: pos.Qty,
			RefPrice: round2(price), Stop: pos.Stop, Target: pos.Target,
			Strategy: pos.Strategy, Sector: pos.Sector,
			Stage: StrategyLabel(pos.Strategy), Sleeve: SleeveOf(pos.Symbol, pos.Name),
		}
		if price <= pos.Stop {
			full.Reason = fmt.Sprintf("收盘 %.2f 触及止损 %.2f", price, pos.Stop)
			full.ExitKind = "stop"
			orders = append(orders, full)
			continue
		}
		if pos.Strategy == "trend" && !pos.HalfTaken {
			ma20 := f.At("MA20", idx)
			macdDead := false
			if Valid(f.At("DIF", idx)) && Valid(f.At("DEA", idx)) {
				macdDead = f.At("DIF", idx) < f.At("DEA", idx)
			}
			if Valid(ma20) && price < ma20 && macdDead {
				full.Reason = "跌破20日线且MACD转空，趋势单离场"
				full.ExitKind = "trend"
				orders = append(orders, full)
				continue
			}
		}
		if pos.Strategy == "range" && AtRangeHigh(f) {
			full.Reason = "价格回到区间上沿，波段高抛"
			full.ExitKind = "range"
			orders = append(orders, full)
			continue
		}
		if pos.Strategy == "etf_trend" {
			ma20 := f.At("MA20", idx)
			ma60 := f.At("MA60", idx)
			if Valid(ma20) && Valid(ma60) && price < ma60 && ma20 < ma60 {
				full.Reason = "ETF 跌破60日线且20日线转弱，趋势袖套离场"
				full.ExitKind = "etf_trend"
				orders = append(orders, full)
				continue
			}
		}
		if pos.Strategy == "etf_rebalance" {
			ma20 := f.At("MA20", idx)
			if Valid(ma20) && price >= ma20 {
				full.Reason = "ETF 回到20日线，再平衡袖套完成一轮，落袋"
				full.ExitKind = "etf_rebalance"
				orders = append(orders, full)
				continue
			}
		}
		held := barsHeld(f, pos.OpenedOn)
		if pos.Strategy == "panic" && held >= s.PanicHoldDays && price < pos.Target {
			full.Reason = fmt.Sprintf("情绪修复只持有%d个交易日，这波快速反弹没有走到目标，离场", s.PanicHoldDays)
			full.ExitKind = "panic"
			orders = append(orders, full)
			continue
		}
		timeStopDays := s.TimeStopDays
		switch pos.Strategy {
		case "trend":
			timeStopDays = maxInt(s.TimeStopDays+5, 15)
		case "etf_trend":
			timeStopDays = maxInt(s.TimeStopDays+10, 22)
		}
		entry := pos.EntryPrice
		if entry <= 0 {
			entry = pos.AvgCost
		}
		mfe := 0.0
		if entry > 0 {
			if high := maxHighSince(f, pos.OpenedOn, ""); high > 0 {
				mfe = high/entry - 1
			}
		}
		// 时间止损只处理“持有到期仍毫无进展”的仓位：不仅现价没到目标浮盈，
		// 持仓期间最高价也从未达到阈值。若期间走出过浮盈又回落，交给止损/趋势规则处理，
		// 避免把正常震荡误判成时间止损、随后又在同价反复买回。
		if !pos.HalfTaken && entry > 0 && held >= timeStopDays &&
			price < entry*(1+s.TimeStopMinProfit) && mfe < s.TimeStopMinProfit {
			full.Reason = fmt.Sprintf("持有%d个交易日仍无明显进展（最高浮盈 %.1f%% 未达 %.1f%%），时间止损",
				held, mfe*100, s.TimeStopMinProfit*100)
			full.ExitKind = "time"
			orders = append(orders, full)
			continue
		}
		if !pos.HalfTaken && price >= pos.Target {
			half := RoundLot(pos.Symbol, float64(pos.Qty)/2)
			if half < lot {
				full.Reason = fmt.Sprintf("达到目标 %.2f，股数不够拆成两笔，全部卖出", pos.Target)
				full.ExitKind = "target"
				orders = append(orders, full)
			} else {
				part := full
				part.Qty = half
				part.Reason = fmt.Sprintf("达到目标 %.2f，先卖一半，剩余止损上移到成本", pos.Target)
				part.ExitKind = "target"
				part.StopAfter = pos.EntryPrice
				orders = append(orders, part)
			}
		}
	}
	return orders
}

// SuggestStop 持仓动态止损建议，只读。
func SuggestStop(pos Position, f *Frame, s Settings, equity float64) (StopAdvice, error) {
	if f == nil || f.Len() == 0 {
		return StopAdvice{}, fmt.Errorf("没有行情")
	}
	i := f.Len() - 1
	price := f.Close[i]
	if price <= 0 || !Valid(price) {
		return StopAdvice{}, fmt.Errorf("价格无效")
	}
	atr := Pick(f.Last("ATR14"), 0)
	if atr <= 0 {
		atr = price * 0.02
	}
	support := math.Inf(1)
	for j := maxInt(0, i-19); j <= i; j++ {
		support = math.Min(support, f.Low[j])
	}
	support *= 0.99
	if !Valid(support) || support >= price {
		support = price - 2*atr
	}
	candidates := []float64{price - 2.5*atr, support}
	if pos.EntryPrice > 0 && price >= pos.EntryPrice*1.05 {
		candidates = append(candidates, pos.EntryPrice)
	}
	technical := math.Inf(-1)
	for _, v := range candidates {
		technical = math.Max(technical, v)
	}
	floor := price * (1 - s.MaxStopPct)
	ceiling := price * (1 - s.MinStopPct)
	technical = math.Min(math.Max(technical, floor), ceiling)
	current := pos.Stop
	var suggested float64
	reason := ""
	switch {
	case current <= 0 || current >= price:
		suggested = technical
		reason = "当前没有有效止损，按 ATR/支撑/保本价给出技术止损。"
	case current > technical:
		suggested = current
		reason = "当前止损比技术止损更紧，维持当前值，不主动放宽风险。"
	default:
		suggested = technical
		reason = "技术止损高于当前止损，建议按纪律上移。"
	}
	suggested = round2(math.Min(suggested, price-0.01))
	technical = round2(technical)
	distance := (price - suggested) / price
	riskCash := math.Max(price-suggested, 0) * float64(maxInt(pos.Qty, 0))
	riskPct := 0.0
	if equity > 0 {
		riskPct = riskCash / equity
	}
	return StopAdvice{
		Symbol: pos.Symbol, Name: pos.Name, Price: round2(price), ATR: round2(atr),
		Support: round2(support), Current: round2(current), Technical: technical,
		Suggested: suggested, Distance: distance, RiskCash: round2(riskCash),
		RiskPct: riskPct, Reason: reason,
	}, nil
}

// FindPosition 按代码或名称查找持仓。
func FindPosition(positions []Position, query string) *Position {
	text := query
	if text == "" {
		return nil
	}
	if len(text) == 6 && isDigits(text) {
		for i := range positions {
			if positions[i].Symbol == text {
				return &positions[i]
			}
		}
		return nil
	}
	matches := []*Position{}
	for i := range positions {
		if strings.Contains(positions[i].Name, text) || positions[i].Symbol == text {
			matches = append(matches, &positions[i])
		}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	return nil
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// AsOfDate 从 K 线取行情日。
func AsOfDate(frames map[string]*Frame, index *Frame) string {
	var latest time.Time
	if index != nil && index.Len() > 0 {
		latest = index.Dates[index.Len()-1]
	}
	for _, f := range frames {
		if f != nil && f.Len() > 0 && f.Dates[f.Len()-1].After(latest) {
			latest = f.Dates[f.Len()-1]
		}
	}
	if latest.IsZero() {
		return Now().Format("2006-01-02")
	}
	return DateText(latest)
}
