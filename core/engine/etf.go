package engine

import "math"

// ETF/指数基金袖套使用独立的趋势和再平衡规则。
//
// 个股策略依赖题材、洗盘和情绪修复；指数基金没有这些逻辑，硬套会把
// 宽基 ETF 当成个股来追涨杀跌。这里只做两件事：
//   1. 长期趋势向上时顺势持有；
//   2. 长期趋势未破、短期回撤到区间下沿时做再平衡。
// 所有信号仍然经过同一套止损、仓位、费用和 T+1/T+0 规则。

func etfStop(closePrice, atr float64, s Settings, multiplier float64) float64 {
	if closePrice <= 0 {
		return 0
	}
	if atr <= 0 {
		atr = closePrice * 0.015
	}
	pct := atr * multiplier / closePrice
	minPct := s.MinStopPct * 1.05
	maxPct := s.MaxStopPct * 0.9
	if pct < minPct {
		pct = minPct
	}
	if pct > maxPct {
		pct = maxPct
	}
	return roundPrice(closePrice * (1 - pct))
}

// ETFTrendSignal 宽基/行业 ETF 的长期趋势跟随。
func ETFTrendSignal(f *Frame, symbol, name, sector string, s Settings) *Signal {
	data := readyFrame(f, 130)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	row := data.Row(i)
	for _, col := range []string{"MA20", "MA60", "MA120", "ATR14", "PCT20", "RSI14"} {
		if !Valid(row[col]) {
			return nil
		}
	}
	closePrice := row["close"]
	ma20, ma60, ma120 := row["MA20"], row["MA60"], row["MA120"]
	trend := closePrice > ma60 && ma20 > ma60 && ma60 >= ma120*0.995
	momentum := row["PCT20"] > 0.01
	notExtended := closePrice < ma20*1.08
	rsiOK := row["RSI14"] < 78
	if !(trend && momentum && notExtended && rsiOK) {
		return nil
	}
	atr := Pick(row["ATR14"], closePrice*0.015)
	stop := etfStop(closePrice, atr, s, 2.5)
	if stop <= 0 || stop >= closePrice {
		return nil
	}
	risk := closePrice - stop
	target := closePrice + math.Max(risk*2.0, atr*3.5)
	score := 78.0
	if closePrice >= ma20 {
		score += 3
	}
	if row["PCT20"] > 0.04 {
		score += 3
	}
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "etf_trend", Stage: "ETF趋势",
		Score: math.Min(score, 90), Price: roundPrice(closePrice),
		Stop: roundPrice(stop), Target: roundPrice(target), Sector: sector,
		Sleeve: SleeveETF,
		Reason: "ETF 站上60日线且20日线在60日线上方，20日动量为正，未明显偏离均线",
	}
}

// ETFRebalanceSignal 长期趋势未破、短期回撤到区间下沿时的指数再平衡。
func ETFRebalanceSignal(f *Frame, symbol, name, sector string, s Settings) *Signal {
	data := readyFrame(f, 130)
	if data == nil {
		return nil
	}
	i := data.Len() - 1
	row := data.Row(i)
	for _, col := range []string{"MA20", "MA120", "ATR14", "RSI14"} {
		if !Valid(row[col]) {
			return nil
		}
	}
	closePrice := row["close"]
	longOK := closePrice > row["MA120"]*0.98
	high60 := math.Inf(-1)
	for j := maxInt(0, i-59); j <= i; j++ {
		high60 = math.Max(high60, data.High[j])
	}
	if high60 <= 0 {
		return nil
	}
	drawdown := closePrice/high60 - 1
	deepEnough := drawdown <= -0.05 && drawdown >= -0.18
	washed := row["RSI14"] < 42
	stabilized := closePrice >= data.Open[i]
	if !(longOK && deepEnough && washed && stabilized) {
		return nil
	}
	low20 := math.Inf(1)
	for j := maxInt(0, i-19); j <= i; j++ {
		low20 = math.Min(low20, data.Low[j])
	}
	atr := Pick(row["ATR14"], closePrice*0.015)
	stop := etfStop(closePrice, atr, s, 2.0)
	if low20 > 0 {
		candidate := roundPrice(low20 * 0.99)
		if candidate < stop {
			stop = candidate
		}
	}
	minStop := roundPrice(closePrice * (1 - s.MinStopPct*1.05))
	maxStop := roundPrice(closePrice * (1 - s.MaxStopPct*0.9))
	stop = math.Min(math.Max(stop, maxStop), minStop)
	if stop <= 0 || stop >= closePrice {
		return nil
	}
	risk := closePrice - stop
	target := closePrice + math.Max(risk*2.0, row["MA20"]-closePrice)
	if target <= closePrice {
		target = closePrice + risk*2
	}
	return &Signal{
		Symbol: symbol, Name: name, Strategy: "etf_rebalance", Stage: "指数再平衡",
		Score: 76, Price: roundPrice(closePrice),
		Stop: roundPrice(stop), Target: roundPrice(target), Sector: sector,
		Sleeve: SleeveETF,
		Reason: "ETF 长期趋势未破，短期回撤 " + f1(-drawdown*100) + "%，RSI 回到低位并出现止跌阳线",
	}
}

// BestETFSignal 在 ETF 袖套内选择分数最高的信号。
func BestETFSignal(f *Frame, symbol, name, sector string, market MarketState, s Settings) *Signal {
	data := readyFrame(f, 130)
	if data == nil {
		return nil
	}
	candidates := []*Signal{}
	if market.Trend != "downtrend" && !market.PanicOnly {
		if sig := ETFTrendSignal(data, symbol, name, sector, s); sig != nil {
			candidates = append(candidates, sig)
		}
	}
	if sig := ETFRebalanceSignal(data, symbol, name, sector, s); sig != nil {
		candidates = append(candidates, sig)
	}
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	for _, sig := range candidates[1:] {
		if sig.Score > best.Score {
			best = sig
		}
	}
	if best.Score < 70 {
		return nil
	}
	return best
}
