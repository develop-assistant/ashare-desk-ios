package engine

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// 时间止损后的再入场观察窗口。默认时间止损 12 日，这里至少观察 15 个交易日；
	// 期间不是简单禁买，而是只要仍在失败区间就拦截，有效突破则允许小仓试错。
	timeStopReentryMinDays     = 15
	timeStopReentryEVBonus     = 5.0
	timeStopReentryHalfScale   = 0.5
	strongBreakoutVolumeRatio  = 1.2
	legacyExitPlanLookbackDays = 14
)

func timeStopReentryWindow(s Settings) int {
	days := s.TimeStopDays + 3
	if days < timeStopReentryMinDays {
		days = timeStopReentryMinDays
	}
	return days
}

// tradeExitKind 返回结构化退出原因；旧账本没有字段时退回识别历史备注。
func tradeExitKind(t Trade) string {
	if t.ExitKind != "" {
		return t.ExitKind
	}
	if strings.Contains(t.Note, "时间止损") {
		return "time"
	}
	return ""
}

// reentryZone 用卖出价 ± max(ATR, 3%) 定义上次时间止损的失败区间。
// 缺少 ATR 的旧记录退回 ±3%，不依赖文本备注也能约束同位追买。
func reentryZone(t Trade) (float64, float64) {
	anchor := t.Price
	if anchor <= 0 {
		return 0, 0
	}
	atr := t.ExitATR
	if !Valid(atr) || atr <= 0 {
		atr = anchor * 0.02
	}
	half := math.Max(atr, anchor*0.03)
	return anchor - half, anchor + half
}

type reentryGate struct {
	Blocked bool
	Strict  bool
	Reason  string
	Note    string
}

// timeStopReentryGate 判断时间止损后的同标的是否允许再次入场：
//   - 观察期外、或价格已经跌离失败区间：按普通规则重新评估；
//   - 观察期内仍在失败区间：拦截，不再因为信号叫 trend 就无条件放行；
//   - 观察期内有效站上失败区间上沿：仅趋势策略 + 放量确认允许，且只做半仓、提高 EV 门槛。
func timeStopReentryGate(lastSells map[string]Trade, cal TradingCalendar, asof, symbol string, sig Signal, frame *Frame, s Settings) reentryGate {
	last, ok := lastSells[symbol]
	if !ok || tradeExitKind(last) != "time" {
		return reentryGate{}
	}
	sold, ok1 := ParseDate(last.TS)
	cur, ok2 := ParseDate(asof)
	if !ok1 || !ok2 {
		return reentryGate{}
	}
	elapsed := tradingDaysAfterWithCalendar(cal, dateOnly(sold), dateOnly(cur))
	window := timeStopReentryWindow(s)
	if elapsed < 0 || elapsed > window {
		return reentryGate{}
	}
	low, high := reentryZone(last)
	if sig.Price <= 0 || high <= low {
		return reentryGate{}
	}
	label := sig.Name + "(" + sig.Symbol + ")"
	if sig.Price < low {
		// 已跌离原失败区间，不再是“同价重买”，按正常止损/仓位规则评估。
		return reentryGate{}
	}
	if sig.Price <= high {
		return reentryGate{
			Blocked: true,
			Reason: fmt.Sprintf("%s 刚因时间止损离场 %d 个交易日，价格仍在失败区间 %.2f–%.2f（现价 %.2f），不重复同位买入",
				label, elapsed, low, high, sig.Price),
		}
	}
	// 价格站上失败区间上沿，但只有真正的趋势突破 + 放量才视为新证据。
	if sig.Strategy != "trend" && sig.Strategy != "etf_trend" {
		return reentryGate{
			Blocked: true,
			Reason: fmt.Sprintf("%s 时间止损后首次再入场必须放量突破失败区间上沿 %.2f（现价 %.2f），当前只是%s信号",
				label, high, sig.Price, StrategyLabel(sig.Strategy)),
		}
	}
	volumeRatio := 0.0
	if frame != nil && frame.Len() > 0 {
		volumeRatio = frame.Last("VOL_RATIO")
	}
	if !Valid(volumeRatio) || volumeRatio < strongBreakoutVolumeRatio {
		shown := volumeRatio
		if !Valid(shown) || shown < 0 {
			shown = 0
		}
		return reentryGate{
			Blocked: true,
			Reason: fmt.Sprintf("%s 突破失败区间上沿 %.2f 但量比仅 %.2f，需至少 %.1f 倍确认",
				label, high, shown, strongBreakoutVolumeRatio),
		}
	}
	return reentryGate{
		Strict: true,
		Note: fmt.Sprintf("%s 放量突破时间止损失败区间上沿 %.2f（量比 %.2f），首笔只用 %.0f%% 仓位且提高 EV 门槛",
			label, high, volumeRatio, timeStopReentryHalfScale*100),
	}
}

// findExitOrderInPlans 在历史计划里找与某笔卖出最接近的卖出单，用于旧账本补全结构化退出原因。
func findExitOrderInPlans(plans []StoredPlan, symbol, tradeDate string) (Order, bool) {
	tradeDay, ok := ParseDate(tradeDate)
	if !ok {
		return Order{}, false
	}
	bestAsOf := ""
	var best Order
	found := false
	for _, sp := range plans {
		asof := sp.Plan.AsOf
		if asof == "" {
			asof = DateText(sp.SavedAt)
		}
		day, ok := ParseDate(asof)
		if !ok {
			continue
		}
		day = dateOnly(day)
		tradeDayOnly := dateOnly(tradeDay)
		if day.After(tradeDayOnly) {
			continue
		}
		if tradeDayOnly.Sub(day) > time.Duration(legacyExitPlanLookbackDays)*24*time.Hour {
			continue
		}
		if found && asof < bestAsOf {
			continue
		}
		for _, order := range sp.Plan.Exits {
			if order.Symbol != symbol {
				continue
			}
			if order.Side != "" && !strings.EqualFold(order.Side, "SELL") {
				continue
			}
			best = order
			bestAsOf = asof
			found = true
		}
	}
	return best, found
}

// enrichTradeExitMeta 给旧账本的卖出记录补上退出原因与开仓价：
// 优先匹配保存过的历史计划（涵盖原本只写了“手工卖出/模拟盘撮合”的记录），
// 没有计划时再退回历史备注里的“时间止损”文本。
func enrichTradeExitMeta(trades []Trade, plans []StoredPlan) []Trade {
	out := orderedTrades(trades)
	lastBuy := map[string]float64{}
	for i := range out {
		t := &out[i]
		if strings.EqualFold(t.Side, "BUY") {
			if t.Price > 0 {
				lastBuy[t.Symbol] = t.Price
			}
			continue
		}
		if !strings.EqualFold(t.Side, "SELL") {
			continue
		}
		if t.EntryPrice <= 0 {
			if price := lastBuy[t.Symbol]; price > 0 {
				t.EntryPrice = price
			}
		}
		if t.ExitKind != "" {
			continue
		}
		if order, ok := findExitOrderInPlans(plans, t.Symbol, t.TS); ok {
			kind := order.ExitKind
			if kind == "" && strings.Contains(order.Reason, "时间止损") {
				kind = "time"
			}
			if kind != "" {
				t.ExitKind = kind
			}
			if t.ExitReason == "" {
				t.ExitReason = order.Reason
			}
		}
		if t.ExitKind == "" && strings.Contains(t.Note, "时间止损") {
			t.ExitKind = "time"
		}
	}
	return out
}
