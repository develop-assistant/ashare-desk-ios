package engine

import (
	"fmt"
	"math"
)

// DetectRegime 个股/指数趋势。
type Regime struct {
	Trend      string
	Strength   int
	AboveMA250 *bool
	Pct20      float64
}

// DetectRegimeInfo 判断趋势。数据不足返回 unknown。
func DetectRegimeInfo(f *Frame) Regime {
	out := Regime{Trend: "unknown", Strength: 0}
	if f == nil || f.Len() < 30 {
		return out
	}
	data := f
	if len(data.Col("MA60")) == 0 {
		data = addIndicators(f)
	}
	close := data.Last("close")
	ma20 := data.Last("MA20")
	ma60 := data.Last("MA60")
	out.Trend = "sideways"
	if Valid(ma20) && Valid(ma60) {
		if close > ma20 && ma20 > ma60 {
			out.Trend = "uptrend"
		} else if close < ma20 && ma20 < ma60 {
			out.Trend = "downtrend"
		}
	}
	if m := data.Last("MA250"); Valid(m) {
		above := close > m
		out.AboveMA250 = &above
	}
	out.Pct20 = Pick(data.Last("PCT20"), 0)
	switch out.Trend {
	case "uptrend":
		out.Strength = 70
	case "downtrend":
		out.Strength = 30
	case "sideways":
		out.Strength = 50
	default:
		out.Strength = 40
	}
	return out
}

// WashoutView 连跌之后贴着低点的确认阳线。下跌过程本身不是买点。
type WashoutView struct {
	Streak int
	Drop   float64
	Low    float64
	Bounce float64
}

// WashoutViewOf 识别恐慌出清确认。超过 15 根连阴视为趋势坏掉，不追。
func WashoutViewOf(f *Frame) *WashoutView {
	if f == nil || f.Len() < 20 {
		return nil
	}
	n := f.Len()
	index := n - 1
	streak := 0
	cursor := index - 1
	for cursor > 0 && f.Close[cursor] < f.Close[cursor-1] {
		streak++
		cursor--
		if streak >= 16 {
			break
		}
	}
	if streak < 3 || streak > 15 {
		return nil
	}
	anchor := index - 1 - streak
	if anchor < 0 {
		return nil
	}
	drop := f.Close[index-1]/f.Close[anchor] - 1
	if drop > -0.06 {
		return nil
	}
	last, prev := f.Close[index], f.Close[index-1]
	if last <= f.Open[index] || last <= prev {
		return nil
	}
	panicLow := math.Inf(1)
	for i := index - streak; i <= index; i++ {
		panicLow = math.Min(panicLow, f.Low[i])
	}
	if panicLow <= 0 {
		return nil
	}
	bounce := last/panicLow - 1
	if bounce < 0.003 || bounce > 0.05 {
		return nil
	}
	return &WashoutView{Streak: streak, Drop: drop, Low: panicLow, Bounce: bounce}
}

// MarketFromIndex 大盘状态决定能否开新仓与风险预算折扣。
func MarketFromIndex(f *Frame) MarketState {
	if f == nil || f.Len() < 60 {
		return MarketState{
			Trend: "unknown", Strength: 0, Scale: 0.7, AllowNew: true,
			Reason: "指数样本不足，新开仓风险预算打到七折",
		}
	}
	data := f
	if len(data.Col("MA60")) == 0 || len(data.Col("MA60")) != data.Len() {
		data = addIndicators(f)
	}
	info := DetectRegimeInfo(data)
	pct20 := info.Pct20
	washed := WashoutViewOf(data)
	if pct20 <= -8 || (info.Trend == "downtrend" && info.AboveMA250 != nil && !*info.AboveMA250) {
		if washed != nil {
			return MarketState{
				Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
				AboveMA250: info.AboveMA250, Scale: 0.5, AllowNew: true, PanicOnly: true,
				Reason: fmt.Sprintf("指数连跌 %d 日后出现贴着低点的确认阳线。只做情绪修复，不做突破和区间低吸", washed.Streak),
			}
		}
		if pct20 <= -8 {
			return MarketState{
				Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
				AboveMA250: info.AboveMA250, Scale: 0, AllowNew: false,
				Reason: "沪深300近20日跌幅超过8%，而且还没有确认阳线，停止新开仓",
			}
		}
		return MarketState{
			Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
			AboveMA250: info.AboveMA250, Scale: 0, AllowNew: false,
			Reason: "沪深300空头且在年线下方，停止新开仓",
		}
	}
	if info.Trend == "downtrend" {
		return MarketState{
			Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
			AboveMA250: info.AboveMA250, Scale: 0.45, AllowNew: true,
			Reason: "沪深300空头：放弃趋势突破，其余买点的风险预算打到四成五",
		}
	}
	if info.Trend == "uptrend" {
		return MarketState{
			Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
			AboveMA250: info.AboveMA250, Scale: 1.0, AllowNew: true,
			Reason: "沪深300多头，按标准风险预算",
		}
	}
	return MarketState{
		Trend: info.Trend, Strength: info.Strength, Pct20: pct20,
		AboveMA250: info.AboveMA250, Scale: 0.8, AllowNew: true,
		Reason: "沪深300震荡，风险预算打到八成",
	}
}
