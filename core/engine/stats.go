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

func tradeWindowStats(group []Trade) (count, wins int, winRate, expectancy, avgWin, avgLoss float64) {
	totalWin, totalLoss := 0.0, 0.0
	for _, t := range group {
		if t.Pnl == nil {
			continue
		}
		count++
		if *t.Pnl > 0 {
			wins++
			totalWin += *t.Pnl
		} else {
			totalLoss += math.Abs(*t.Pnl)
		}
	}
	if count > 0 {
		winRate = float64(wins) / float64(count)
	}
	if wins > 0 {
		avgWin = totalWin / float64(wins)
	}
	if count-wins > 0 {
		avgLoss = totalLoss / float64(count-wins)
	}
	expectancy = winRate*avgWin - (1-winRate)*avgLoss
	return
}

// BuildStrategyHealth 计算每个策略最近的健康度，不自动改参数。
func BuildStrategyHealth(trades []Trade, s Settings) []StrategyHealth {
	groups := map[string][]Trade{}
	for _, t := range ClosedSells(trades) {
		key := t.Strategy
		if key == "" {
			key = "manual"
		}
		groups[key] = append(groups[key], t)
	}
	stats := StrategyMap(trades, s)
	rows := []StrategyHealth{}
	for key, raw := range groups {
		group := orderedTrades(raw)
		count, _, winRate, expectancy, _, avgLoss := tradeWindowStats(group)
		recentN := maxInt(s.MinSample, 5)
		recent := group
		if len(group) > recentN {
			recent = group[len(group)-recentN:]
		}
		recentCount, _, recentWinRate, recentExpectancy, _, _ := tradeWindowStats(recent)

		// 一致性：把交易按时间切成最多 4 段，看几段是正期望。
		chunks := 4
		if count < chunks*2 {
			chunks = 2
		}
		positive := 0
		used := 0
		if chunks > 0 && count > 0 {
			size := count / chunks
			if size <= 0 {
				size = 1
			}
			for i := 0; i < chunks; i++ {
				start := i * size
				end := (i + 1) * size
				if i == chunks-1 || end > len(group) {
					end = len(group)
				}
				if start >= end {
					continue
				}
				chunkCount, _, _, chunkExp, _, _ := tradeWindowStats(group[start:end])
				if chunkCount == 0 {
					continue
				}
				used++
				if chunkExp > 0 {
					positive++
				}
			}
		}
		consistency := 0.0
		if used > 0 {
			consistency = float64(positive) / float64(used)
		}
		decay := 0.0
		if len(group) > recentN {
			decay = recentExpectancy - expectancy
		}

		score := 50.0
		score += (recentWinRate - 0.5) * 80
		score += (consistency - 0.5) * 30
		if avgLoss > 0 {
			score += math.Max(-25, math.Min(15, decay/avgLoss*20))
		}
		if count < s.MinSample && s.MinSample > 0 {
			// 小样本向中性 50 分收缩，避免两三笔就给出“健康”结论。
			weight := float64(count) / float64(s.MinSample)
			score = score*weight + 50*(1-weight)
		}
		score = math.Max(0, math.Min(100, score))

		ciOK := false
		expLow, expHigh, winLow, winHigh := 0.0, 0.0, 0.0, 0.0
		if count >= 5 {
			values := make([]float64, 0, count)
			winValues := make([]float64, 0, count)
			for _, t := range group {
				if t.Pnl == nil {
					continue
				}
				values = append(values, *t.Pnl)
				if *t.Pnl > 0 {
					winValues = append(winValues, 1)
				} else {
					winValues = append(winValues, 0)
				}
			}
			low, high, ok1 := BootstrapInterval(values)
			wl, wh, ok2 := BootstrapInterval(winValues)
			if ok1 && ok2 {
				ciOK = true
				expLow, expHigh = low, high
				winLow, winHigh = wl, wh
			}
		}

		status := "healthy"
		reason := "最近窗口没有明显衰减。"
		if stat, ok := stats[key]; ok && stat.Disabled() {
			status = "disabled"
			reason = stat.Reason
		} else if stat, ok := stats[key]; ok && stat.Cooled() {
			status = "cooloff"
			reason = stat.Reason
		} else if count < s.MinSample {
			status = "insufficient"
			reason = "只有 " + itoa(count) + " 笔，样本不足 " + itoa(s.MinSample) + " 笔，先按纪律积累。"
		} else if recentExpectancy < 0 && decay < 0 {
			status = "decaying"
			reason = "最近 " + itoa(recentCount) + " 笔期望为负，且比全历史更差；先降权，不要放大。"
		} else if score < 45 {
			status = "watch"
			reason = "健康分 " + itoa(int(math.Round(score))) + "，胜率或一致性偏弱，维持小仓位观察。"
		}
		rows = append(rows, StrategyHealth{
			Strategy: key, Name: StrategyLabel(key), Count: count,
			SampleOK: count >= s.MinSample, OverallWinRate: winRate,
			OverallExpectancy: expectancy, RecentCount: recentCount,
			RecentWinRate: recentWinRate, RecentExpectancy: recentExpectancy,
			Decay: decay, Consistency: consistency, HealthScore: score,
			Status: status, Reason: reason, CIOK: ciOK,
			ExpectancyLow: expLow, ExpectancyHigh: expHigh,
			WinRateLow: winLow, WinRateHigh: winHigh,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].HealthScore != rows[j].HealthScore {
			return rows[i].HealthScore > rows[j].HealthScore
		}
		return rows[i].Count > rows[j].Count
	})
	return rows
}
