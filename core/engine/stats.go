package engine

import (
	"math"
	"sort"
)

// ClosedSells 只取已平仓、有盈亏金额的记录。
func ClosedSells(trades []Trade) []Trade {
	out := []Trade{}
	for _, t := range trades {
		if t.Side == "SELL" && t.Pnl != nil {
			out = append(out, t)
		}
	}
	return out
}

func orderedTrades(trades []Trade) []Trade {
	out := append([]Trade(nil), trades...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TS != out[j].TS {
			return out[i].TS < out[j].TS
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func tradeStreak(group []Trade) int {
	streak := 0
	ordered := orderedTrades(group)
	for i := len(ordered) - 1; i >= 0; i-- {
		if ordered[i].Pnl == nil {
			continue
		}
		if *ordered[i].Pnl < 0 {
			streak++
		} else {
			break
		}
	}
	return streak
}

func summarizeStrategy(strategy string, group []Trade, s Settings) StrategyStats {
	count := len(group)
	wins := []float64{}
	losses := []float64{}
	for _, t := range group {
		if t.Pnl == nil {
			continue
		}
		if *t.Pnl > 0 {
			wins = append(wins, *t.Pnl)
		} else {
			losses = append(losses, math.Abs(*t.Pnl))
		}
	}
	rawRate := 0.0
	if count > 0 {
		rawRate = float64(len(wins)) / float64(count)
	}
	prior := math.Min(math.Max(s.StrategyPriorWinRate, 0.01), 0.99)
	strength := math.Max(float64(s.StrategyPriorTrades), 1)
	shrunk := (float64(len(wins)) + prior*strength) / (float64(count) + strength)
	avgWin, avgLoss := 0.0, 0.0
	if len(wins) > 0 {
		for _, v := range wins {
			avgWin += v
		}
		avgWin /= float64(len(wins))
	}
	if len(losses) > 0 {
		for _, v := range losses {
			avgLoss += v
		}
		avgLoss /= float64(len(losses))
	}
	var payoff *float64
	switch {
	case len(wins) > 0 && len(losses) > 0:
		if avgLoss > 0 {
			v := avgWin / avgLoss
			payoff = &v
		}
	case len(wins) > 0:
		payoff = nil
	default:
		zero := 0.0
		payoff = &zero
	}
	expectancy := shrunk * avgWin
	if avgLoss > 0 {
		expectancy = shrunk*avgWin - (1-shrunk)*avgLoss
	}
	var profitFactor *float64
	sumWins, sumLosses := 0.0, 0.0
	for _, v := range wins {
		sumWins += v
	}
	for _, v := range losses {
		sumLosses += v
	}
	if sumLosses > 0 {
		v := sumWins / sumLosses
		profitFactor = &v
	} else if len(wins) == 0 {
		zero := 0.0
		profitFactor = &zero
	}
	streak := tradeStreak(group)
	weight := float64(count) / (float64(count) + strength)
	status := "normal"
	scale := 1.0
	reason := ""
	if streak >= maxInt(s.StrategyDisableLosses, 1) {
		status = "disabled"
		scale = 0
		reason = "连续 " + itoa(streak) + " 笔亏损，自动停用新开仓"
	} else if streak >= maxInt(s.StrategyCooloffLosses, 1) {
		status = "cooloff"
		scale = math.Min(math.Max(s.StrategyCooloffScale, 0), 1)
		reason = "连续 " + itoa(streak) + " 笔亏损，风险预算临时打到 " + percent0(scale)
	}
	return StrategyStats{
		Strategy: strategy, Name: StrategyLabel(strategy), Count: count,
		Wins: len(wins), Losses: len(losses), WinRate: rawRate,
		ShrunkWinRate: shrunk, AvgWin: avgWin, AvgLoss: avgLoss, Payoff: payoff,
		Expectancy: expectancy, ProfitFactor: profitFactor, Streak: streak,
		Weight: weight, Scale: scale, Status: status, Reason: reason,
	}
}

// StrategyTable 按策略分组统计。
func StrategyTable(trades []Trade, s Settings) []StrategyStats {
	groups := map[string][]Trade{}
	for _, t := range ClosedSells(trades) {
		key := t.Strategy
		if key == "" {
			key = "manual"
		}
		groups[key] = append(groups[key], t)
	}
	rows := []StrategyStats{}
	for key, group := range groups {
		rows = append(rows, summarizeStrategy(key, group, s))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Expectancy != rows[j].Expectancy {
			return rows[i].Expectancy > rows[j].Expectancy
		}
		return rows[i].ShrunkWinRate > rows[j].ShrunkWinRate
	})
	return rows
}

// StrategyMap 按策略代码索引。
func StrategyMap(trades []Trade, s Settings) map[string]StrategyStats {
	out := map[string]StrategyStats{}
	for _, row := range StrategyTable(trades, s) {
		out[row.Strategy] = row
	}
	return out
}
