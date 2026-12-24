package engine

import (
	"fmt"
	"math"
)

func readyFrame(f *Frame, bars int) *Frame {
	if f == nil || f.Len() < bars {
		return nil
	}
	if len(f.Col("MA60")) != f.Len() {
		return addIndicators(f)
	}
	return f
}

func roundPrice(v float64) float64 { return math.Round(v*100) / 100 }

// FalseBreakdown 昨日跌破此前20日低点，今日放量收回。低点窗口不含昨天。
func FalseBreakdown(f *Frame, index int) bool {
	if f == nil || index < 22 || index >= f.Len() {
		return false
	}
	vol := f.At("VOL_RATIO", index)
	if !Valid(vol) || vol < 1.05 {
		return false
	}
	priorLow := math.Inf(1)
	for i := index - 21; i <= index-2; i++ {
		if !Valid(f.Low[i]) {
			return false
		}
		priorLow = math.Min(priorLow, f.Low[i])
	}
	broke := f.Low[index-1] < priorLow && f.Close[index-1] <= priorLow
	recovered := f.Close[index] > priorLow && f.Close[index] >= f.Open[index]
	return broke && recovered
}

func engulfing(f *Frame, index int) bool {
	if index < 1 {
		return false
	}
	vol := f.At("VOL_RATIO", index)
	if !Valid(vol) || vol < 1.05 {
		return false
	}
	prevBear := f.Close[index-1] < f.Open[index-1]
	curBull := f.Close[index] > f.Open[index]
	covers := f.Close[index] >= f.Open[index-1] && f.Open[index] <= f.Close[index-1]
	return prevBear && curBull && covers
}

func priorShrink(f *Frame, index, days int) bool {
	if index < days+1 {
		return false
	}
	for step := 1; step <= days; step++ {
		vol := f.At("VOL_RATIO", index-step)
		if !Valid(vol) || vol > 0.75 {
			return false
		}
	}
	return true
}

func lowerShadow(o, h, l, c float64) bool {
	span := h - l
	if span <= 0 {
		return false
	}
	body := math.Abs(c - o)
	lower := math.Min(o, c) - l
	if body <= span*0.05 {
		return lower >= span*0.6
	}
	return lower >= body*2 && lower >= span*0.45
}

// TrendSignal 主升浪突破。
func TrendSignal(f *Frame, symbol, name, sector string) *Signal {
	data := readyFrame(f, 80)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	ot := data.Row(i - 1)
	row := data.Row(i)
	needed := []string{"MA5", "MA10", "MA20", "MA60", "DIF", "DEA", "MACD_BAR", "VOL_RATIO5"}
	for _, col := range needed {
		if !Valid(row[col]) {
			return nil
		}
	}
	closePrice := row["close"]
	ma20 := row["MA20"]
	aligned := row["MA5"] > row["MA10"] && row["MA10"] > ma20
	stacked := closePrice > ma20 && ma20 > row["MA60"]
	macdUp := row["DIF"] > row["DEA"] && row["DIF"] > 0
	barOK := row["MACD_BAR"] > 0 && row["MACD_BAR"] >= ot["MACD_BAR"]*0.95
	high20 := math.Inf(-1)
	for j := i - 19; j <= i; j++ {
		high20 = math.Max(high20, data.High[j])
	}
	nearHigh := closePrice >= high20*0.995
	volumeOK := row["VOL_RATIO5"] > 1.1
	notExtended := closePrice < ma20*1.12
	if !(aligned && stacked && macdUp && barOK && nearHigh && volumeOK && notExtended) {
		return nil
	}
	low5 := math.Inf(1)
	for j := i - 4; j <= i; j++ {
		low5 = math.Min(low5, data.Low[j])
	}
	stop := math.Min(ma20, low5) * 0.99
	risk := closePrice - stop
	if risk <= 0 {
		return nil
	}
	atr := Pick(row["ATR14"], closePrice*0.02)
	target := closePrice + math.Max(risk*2, atr*3)
	score := 86.0
	if row["MACD_GOLD"] == 1 {
		score += 4
	}
	if row["VOL_RATIO5"] > 1.8 {
		score += 3
	}
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "trend", Stage: "趋势突破",
		Score: math.Min(score, 95), Price: roundPrice(closePrice),
		Stop: roundPrice(stop), Target: roundPrice(target), Sector: sector,
		Reason: "均线多头且站上60日线，MACD在零轴上，贴近20日高点放量",
	}
}

// SwingSignal 上升趋势回踩 20 日线。
func SwingSignal(f *Frame, symbol, name, sector string) *Signal {
	data := readyFrame(f, 80)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	row := data.Row(i)
	prev := data.Row(i - 1)
	for _, col := range []string{"MA20", "MA60", "RSI14", "K", "D", "VOL_RATIO", "ATR14"} {
		if !Valid(row[col]) {
			return nil
		}
	}
	if !Valid(prev["K"]) || !Valid(prev["D"]) {
		return nil
	}
	closePrice := row["close"]
	ma20 := row["MA20"]
	tagged := row["low"] <= ma20*1.008 && closePrice >= ma20*0.997
	aboveSlow := closePrice > row["MA60"]
	rsi := row["RSI14"]
	rsiOK := rsi >= 35 && rsi <= 55
	cross := row["K"] > row["D"] && prev["K"] <= prev["D"]
	vol := row["VOL_RATIO"]
	volOK := vol >= 0.7 && vol <= 2.2
	low20 := math.Inf(1)
	low5 := math.Inf(1)
	for j := i - 19; j <= i; j++ {
		low20 = math.Min(low20, data.Low[j])
	}
	for j := i - 4; j <= i; j++ {
		low5 = math.Min(low5, data.Low[j])
	}
	holdLow := closePrice > low20*1.02
	if !(tagged && aboveSlow && rsiOK && cross && volOK && holdLow) {
		return nil
	}
	stop := math.Min(low20, low5) * 0.99
	risk := closePrice - stop
	if risk <= 0 {
		return nil
	}
	atr := row["ATR14"]
	target := closePrice + math.Max(risk*2, atr*3)
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "swing", Stage: "回踩均线",
		Score: 76, Price: roundPrice(closePrice), Stop: roundPrice(stop),
		Target: roundPrice(target), Sector: sector,
		Reason: fmt.Sprintf("回踩20日线站住，KDJ金叉，RSI %.0f", rsi),
	}
}

// WashSignal 洗盘确认：缩量坑后放量反包，或假破位收回。
func WashSignal(f *Frame, symbol, name, sector string) *Signal {
	data := readyFrame(f, 80)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	last := data.Row(i)
	if !Valid(last["MA60"]) || !Valid(last["ATR14"]) {
		return nil
	}
	closePrice := last["close"]
	if closePrice < last["MA60"]*0.98 || closePrice < last["open"] {
		return nil
	}
	features := []string{}
	if priorShrink(data, i, 2) {
		features = append(features, "确认前缩量")
	}
	if engulfing(data, i) {
		features = append(features, "放量反包")
	}
	if FalseBreakdown(data, i) {
		features = append(features, "假破位收回")
	}
	if lowerShadow(last["open"], last["high"], last["low"], last["close"]) {
		features = append(features, "长下影")
	}
	confirmed := containsStr(features, "放量反包") || containsStr(features, "假破位收回")
	if !confirmed || len(features) < 2 {
		return nil
	}
	ma20 := Pick(last["MA20"], closePrice)
	if closePrice < ma20*0.92 {
		return nil
	}
	low20, low3 := math.Inf(1), math.Inf(1)
	for j := i - 19; j <= i; j++ {
		low20 = math.Min(low20, data.Low[j])
	}
	for j := i - 2; j <= i; j++ {
		low3 = math.Min(low3, data.Low[j])
	}
	stop := math.Min(low20, low3) * 0.99
	risk := closePrice - stop
	if risk <= 0 {
		return nil
	}
	atr := last["ATR14"]
	target := closePrice + math.Max(risk*2, atr*3)
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "wash", Stage: "洗盘确认",
		Score: 80, Price: roundPrice(closePrice), Stop: roundPrice(stop),
		Target: roundPrice(target), Sector: sector,
		Reason: joinStr(features, "+"),
	}
}

// PanicSignal 情绪修复：连跌后贴着低点的确认阳线。
func PanicSignal(f *Frame, symbol, name, sector string) *Signal {
	data := readyFrame(f, 40)
	if data == nil {
		return nil
	}
	view := WashoutViewOf(data)
	if view == nil {
		return nil
	}
	i := data.Len() - 1
	todayVol := Pick(data.At("VOL_RATIO", i), 0)
	prevVol := Pick(data.At("VOL_RATIO", i-1), 0)
	if todayVol < 1.15 && prevVol < 1.5 {
		return nil
	}
	closePrice := data.Close[i]
	stop := view.Low * 0.99
	risk := closePrice - stop
	if risk <= 0 {
		return nil
	}
	atr := Pick(data.At("ATR14", i), closePrice*0.02)
	target := closePrice + math.Max(risk*2, atr*2)
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "panic", Stage: "情绪修复",
		Score: 84, Price: roundPrice(closePrice), Stop: roundPrice(stop),
		Target: roundPrice(target), Sector: sector,
		Reason: fmt.Sprintf("连跌 %d 日、跌幅 %.0f%% 后出现确认阳线，收盘离低点 %.1f%%",
			view.Streak, view.Drop*100, view.Bounce*100),
	}
}

// AtRangeHigh 箱体上沿，用于高抛。
func AtRangeHigh(f *Frame) bool {
	if f == nil || f.Len() < 20 {
		return false
	}
	data := f
	if len(data.Col("RSI14")) != data.Len() {
		data = addIndicators(f)
	}
	i := data.Len() - 1
	high20, low20 := math.Inf(-1), math.Inf(1)
	for j := i - 19; j <= i; j++ {
		high20 = math.Max(high20, data.High[j])
		low20 = math.Min(low20, data.Low[j])
	}
	span := high20 - low20
	if span <= 0 {
		return false
	}
	closePrice := data.Close[i]
	pos := (closePrice - low20) / span
	rsi := Pick(data.Last("RSI14"), 50)
	return pos >= 0.78 && rsi >= 60
}

// RangeSignal 区间低吸，只在箱体下沿买。
func RangeSignal(f *Frame, symbol, name, sector string) *Signal {
	data := readyFrame(f, 61)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	last := data.Row(i)
	for _, col := range []string{"MA20", "MA60", "RSI14", "PCT20", "ATR14"} {
		if !Valid(last[col]) {
			return nil
		}
	}
	high20, low20, priorLow60 := math.Inf(-1), math.Inf(1), math.Inf(1)
	for j := i - 19; j <= i; j++ {
		high20 = math.Max(high20, data.High[j])
		low20 = math.Min(low20, data.Low[j])
	}
	for j := i - 60; j <= i-1; j++ {
		priorLow60 = math.Min(priorLow60, data.Low[j])
	}
	closePrice := last["close"]
	// 禁止在个股阴跌趋势中接“箱体下沿”飞刀：价格需守住 MA60 附近且未大幅偏离 MA20。
	if closePrice < last["MA60"]*0.98 || closePrice < last["MA20"]*0.94 {
		return nil
	}
	span := high20 - low20
	if span <= 0 || closePrice <= 0 {
		return nil
	}
	width := span / closePrice
	pos := (closePrice - low20) / span
	if width < 0.08 || width > 0.28 || pos > 0.32 {
		return nil
	}
	if last["PCT20"] <= -10 || last["RSI14"] > 48 {
		return nil
	}
	if closePrice < low20*1.003 {
		return nil
	}
	bullish := closePrice >= last["open"] || lowerShadow(last["open"], last["high"], last["low"], last["close"])
	if !bullish || last["low"] < priorLow60*0.99 {
		return nil
	}
	stop := math.Min(low20, last["low"]) * 0.99
	target := low20 + span*0.72
	risk := closePrice - stop
	if risk <= 0 || (target-closePrice)/risk < 1.8 {
		return nil
	}
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "range", Stage: "区间低吸",
		Score: 74, Price: roundPrice(closePrice), Stop: roundPrice(stop),
		Target: roundPrice(target), Sector: sector,
		Reason: fmt.Sprintf("箱体下沿，位置 %.0f%%，RSI %.0f，到上沿去高抛", pos*100, last["RSI14"]),
	}
}

// BestSignal 汇总所有买点，返回分数最高的一个。
func BestSignal(f *Frame, symbol, name, sector string, market MarketState) *Signal {
	data := readyFrame(f, 80)
	if data == nil {
		return nil
	}
	stock := DetectRegimeInfo(data)
	candidates := []*Signal{}
	if s := PanicSignal(data, symbol, name, sector); s != nil {
		candidates = append(candidates, s)
	}
	if !market.PanicOnly {
		if stock.Trend == "uptrend" {
			if s := TrendSignal(data, symbol, name, sector); s != nil {
				candidates = append(candidates, s)
			}
		}
		if stock.Trend != "downtrend" {
			if s := SwingSignal(data, symbol, name, sector); s != nil {
				candidates = append(candidates, s)
			}
		}
		if s := WashSignal(data, symbol, name, sector); s != nil {
			candidates = append(candidates, s)
		}
		if market.Trend != "downtrend" && stock.Trend != "downtrend" {
			if s := RangeSignal(data, symbol, name, sector); s != nil {
				candidates = append(candidates, s)
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if market.Trend == "downtrend" || market.PanicOnly {
		filtered := candidates[:0]
		for _, c := range candidates {
			if c.Strategy != "trend" {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
	}
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	for _, c := range candidates[1:] {
		if c.Score > best.Score {
			best = c
		}
	}
	if best.Score < 70 {
		return nil
	}
	best.Sleeve = SleeveStock
	return best
}

func containsStr(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func joinStr(items []string, sep string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += sep
		}
		out += item
	}
	return out
}
