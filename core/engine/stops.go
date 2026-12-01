package engine

import (
	"fmt"
	"math"
	"strings"
)

// StopAdviceFor 计算一只持仓的止损建议。只读，不自动改账本。
func StopAdviceFor(store *Store, s Settings, query string) (StopAdvice, error) {
	positions := store.Positions()
	pos := FindPosition(positions, query)
	if pos == nil {
		return StopAdvice{}, fmt.Errorf("账上没有找到「%s」的持仓", query)
	}
	account := store.Account(s.Capital)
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
	f, err := LoadHistory(s, pos.Symbol, 120, false)
	if err != nil || f == nil {
		return StopAdvice{}, fmt.Errorf("%s(%s) 止损建议失败：没有行情", pos.Name, pos.Symbol)
	}
	return SuggestStop(*pos, f, s, equity)
}

// SetStop 人工确认止损。只允许上移，不允许放宽风险。
func SetStop(store *Store, s Settings, query string, newStop float64) (string, error) {
	if newStop <= 0 {
		return "", fmt.Errorf("止损价必须大于 0")
	}
	positions := store.Positions()
	pos := FindPosition(positions, query)
	if pos == nil {
		return "", fmt.Errorf("账上没有找到「%s」的持仓。设止损只对已有持仓生效", query)
	}
	price := pos.LastPrice
	if price <= 0 {
		f, err := LoadHistory(s, pos.Symbol, 120, false)
		if err != nil || f == nil || f.Len() == 0 {
			return "", fmt.Errorf("%s(%s) 止损设置失败：没有行情", pos.Name, pos.Symbol)
		}
		price = f.Last("close")
	}
	newStop = round2(newStop)
	if newStop >= price {
		return "", fmt.Errorf("止损 %.2f 必须低于现价 %.2f。要保护盈利，请设在现价下方", newStop, price)
	}
	current := pos.Stop
	if current > 0 && current < price {
		if math.Abs(newStop-current) < 0.001 {
			return fmt.Sprintf("%s(%s) 当前止损已经是 %.2f。", pos.Name, pos.Symbol, current), nil
		}
		if newStop < current-0.001 {
			return "", fmt.Errorf("当前止损 %.2f，新止损 %.2f 更低。按纪律止损只能上移，不能放宽风险", current, newStop)
		}
	}
	distance := (price - newStop) / price
	account := store.Account(s.Capital)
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
	riskCash := (price - newStop) * float64(pos.Qty)
	riskPct := 0.0
	if equity > 0 {
		riskPct = riskCash / equity
	}
	pos.Stop = newStop
	if err := store.UpsertPosition(*pos); err != nil {
		return "", err
	}
	var b strings.Builder
	if current > 0 {
		fmt.Fprintf(&b, "✅ %s(%s) 止损 %.2f → %.2f\n", pos.Name, pos.Symbol, current, newStop)
	} else {
		fmt.Fprintf(&b, "✅ %s(%s) 止损设为 %.2f\n", pos.Name, pos.Symbol, newStop)
	}
	fmt.Fprintf(&b, "现价 %.2f  距离 %.1f%%  价格风险 ¥%.0f", price, distance*100, riskCash)
	if riskPct > 0 {
		fmt.Fprintf(&b, "（权益 %.2f%%）", riskPct*100)
	}
	b.WriteString("\n")
	if distance < s.MinStopPct {
		fmt.Fprintf(&b, "⚠️ 距现价不足 %.0f%%，容易被日常波动扫掉。\n", s.MinStopPct*100)
	} else if distance > s.MaxStopPct {
		fmt.Fprintf(&b, "⚠️ 距现价超过 %.0f%%，单笔亏损偏大。\n", s.MaxStopPct*100)
	}
	b.WriteString("下次 scan / 盘中检查生效；止损只上移，不主动放宽。")
	return b.String(), nil
}

// ApplySuggestedStop 计算技术止损建议并写回账本。
// 它仍然走 SetStop 的“只能上移、必须低于现价”检查，不会放宽风险。
func ApplySuggestedStop(store *Store, s Settings, query string) (string, error) {
	advice, err := StopAdviceFor(store, s, query)
	if err != nil {
		return "", err
	}
	if advice.Suggested <= 0 {
		return "", fmt.Errorf("%s(%s) 没有可用的止损建议", advice.Name, advice.Symbol)
	}
	return SetStop(store, s, query, advice.Suggested)
}

// FormatAdvice 把止损建议写成可读文本。
func FormatAdvice(a StopAdvice) string {
	current := "未设置"
	if a.Current > 0 {
		current = fmt.Sprintf("%.2f", a.Current)
	}
	move := "维持"
	if a.Current <= 0 {
		move = "新设"
	} else if a.Suggested > a.Current+0.009 {
		move = fmt.Sprintf("上移 %+.2f", a.Suggested-a.Current)
	}
	out := fmt.Sprintf("【止损建议】%s(%s)\n现价 %.2f（最近收盘）  当前止损 %s\nATR14 %.2f  20日支撑 %.2f\n技术止损 %.2f  建议止损 %.2f（%s）\n距现价 %.1f%%  价格风险 ¥%.0f",
		a.Name, a.Symbol, a.Price, current, a.ATR, a.Support, a.Technical, a.Suggested, move, a.Distance*100, a.RiskCash)
	if a.RiskPct > 0 {
		out += fmt.Sprintf("（权益 %.2f%%）", a.RiskPct*100)
	}
	out += "\n" + a.Reason + "\n这是只读建议，不自动改账本；确认后再人工更新止损。"
	return out
}
