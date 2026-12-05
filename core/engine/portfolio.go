package engine

import (
	"math"
	"sort"
)

func positionValue(pos Position, frames map[string]*Frame) float64 {
	price := pos.LastPrice
	if price <= 0 {
		price = pos.EntryPrice
	}
	if price <= 0 {
		price = pos.AvgCost
	}
	if f := frames[pos.Symbol]; f != nil && f.Len() > 0 {
		price = f.Last("close")
	}
	return price * float64(pos.Qty)
}

func returnsByDate(f *Frame, bars int) map[string]float64 {
	out := map[string]float64{}
	if f == nil || f.Len() < 2 {
		return out
	}
	start := 0
	if bars > 0 && f.Len() > bars+1 {
		start = f.Len() - bars - 1
	}
	for i := start + 1; i < f.Len(); i++ {
		prev, cur := f.Close[i-1], f.Close[i]
		if prev > 0 && cur > 0 {
			out[DateText(f.Dates[i])] = cur/prev - 1
		}
	}
	return out
}

func pearson(x, y []float64) (float64, bool) {
	n := len(x)
	if n < 2 || len(y) != n {
		return 0, false
	}
	mx, my := 0.0, 0.0
	for i := range x {
		mx += x[i]
		my += y[i]
	}
	mx /= float64(n)
	my /= float64(n)
	sxx, syy, sxy := 0.0, 0.0, 0.0
	for i := range x {
		dx, dy := x[i]-mx, y[i]-my
		sxx += dx * dx
		syy += dy * dy
		sxy += dx * dy
	}
	if sxx <= 0 || syy <= 0 {
		return 0, false
	}
	return sxy / math.Sqrt(sxx*syy), true
}

// BetaCorr 计算个股相对指数的 Beta 与相关性。
func BetaCorr(stock, index *Frame, bars int) (*float64, *float64) {
	if stock == nil || index == nil || stock.Len() < 20 || index.Len() < 20 {
		return nil, nil
	}
	idxReturns := returnsByDate(index, bars)
	stockReturns := returnsByDate(stock, bars)
	dates := []string{}
	for d := range stockReturns {
		if _, ok := idxReturns[d]; ok {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)
	if len(dates) < 10 {
		return nil, nil
	}
	if len(dates) > bars {
		dates = dates[len(dates)-bars:]
	}
	xs, ys := make([]float64, len(dates)), make([]float64, len(dates))
	for i, d := range dates {
		xs[i] = stockReturns[d]
		ys[i] = idxReturns[d]
	}
	mx, my := 0.0, 0.0
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= float64(len(xs))
	my /= float64(len(ys))
	varCov, varIndex := 0.0, 0.0
	for i := range xs {
		varCov += (xs[i] - mx) * (ys[i] - my)
		varIndex += (ys[i] - my) * (ys[i] - my)
	}
	if varIndex <= 0 {
		return nil, nil
	}
	beta := varCov / varIndex
	corr, ok := pearson(xs, ys)
	if !ok {
		return &beta, nil
	}
	return &beta, &corr
}

func correlationMatrix(frames map[string]*Frame, symbols []string, bars int) (*float64, *float64, string) {
	if len(symbols) < 2 {
		return nil, nil, ""
	}
	returns := map[string]map[string]float64{}
	for _, sym := range symbols {
		if f := frames[sym]; f != nil && f.Len() >= 20 {
			returns[sym] = returnsByDate(f, bars)
		}
	}
	if len(returns) < 2 {
		return nil, nil, ""
	}
	common := map[string]bool{}
	first := true
	for _, m := range returns {
		for d := range m {
			if first {
				common[d] = true
			} else if _, ok := m[d]; !ok {
				common[d] = false
			}
		}
		first = false
	}
	dates := []string{}
	for d, ok := range common {
		if ok {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)
	if len(dates) < 10 {
		return nil, nil, ""
	}
	if len(dates) > bars {
		dates = dates[len(dates)-bars:]
	}
	pairs := []struct {
		value float64
		pair  string
	}{}
	total, count := 0.0, 0
	maxValue, maxPair := math.Inf(-1), ""
	keys := make([]string, 0, len(returns))
	for k := range returns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			x, y := make([]float64, len(dates)), make([]float64, len(dates))
			for k, d := range dates {
				x[k] = returns[keys[i]][d]
				y[k] = returns[keys[j]][d]
			}
			v, ok := pearson(x, y)
			if !ok {
				continue
			}
			pairs = append(pairs, struct {
				value float64
				pair  string
			}{v, keys[i] + "/" + keys[j]})
			total += v
			count++
			if v > maxValue {
				maxValue, maxPair = v, keys[i]+"/"+keys[j]
			}
		}
	}
	if count == 0 {
		return nil, nil, ""
	}
	avg := total / float64(count)
	return &avg, &maxValue, maxPair
}

func sectorExposure(positions []Position, entries []Order, frames map[string]*Frame, equity float64) ([]SectorRow, float64) {
	buckets := map[string]float64{}
	names := map[string][]string{}
	gross := 0.0
	for _, pos := range positions {
		value := positionValue(pos, frames)
		sector := pos.Sector
		if sector == "" {
			sector = "其他"
		}
		buckets[sector] += value
		names[sector] = append(names[sector], pos.Name)
		gross += value
	}
	for _, order := range entries {
		value := float64(order.Qty) * order.RefPrice
		sector := order.Sector
		if sector == "" {
			sector = "其他"
		}
		buckets[sector] += value
		names[sector] = append(names[sector], order.Name)
		gross += value
	}
	rows := []SectorRow{}
	for sector, value := range buckets {
		pct := 0.0
		if equity > 0 {
			pct = round2(value / equity * 100)
		}
		rows = append(rows, SectorRow{Sector: sector, Value: round2(value), Pct: pct, Names: names[sector]})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Value > rows[j].Value })
	return rows, gross
}

func stressTest(positions []Position, entries []Order, frames map[string]*Frame, equity, gap float64) (float64, float64, float64, float64, []StressRow) {
	nominal, limitLoss, gapLoss := 0.0, 0.0, 0.0
	rows := []StressRow{}
	for _, pos := range positions {
		price := pos.LastPrice
		if price <= 0 {
			price = pos.EntryPrice
		}
		if f := frames[pos.Symbol]; f != nil && f.Len() > 0 {
			price = f.Last("close")
		}
		if pos.Stop > 0 && price > pos.Stop {
			nominal += (price - pos.Stop) * float64(pos.Qty)
		}
		rate := LimitRate(pos.Symbol, pos.Name)
		loss := math.Max(price-price*(1-rate), 0) * float64(pos.Qty)
		limitLoss += loss
		gapLoss += price * gap * float64(pos.Qty)
		rows = append(rows, StressRow{Symbol: pos.Symbol, Name: pos.Name, Kind: "持仓", LimitLoss: round2(loss)})
	}
	for _, order := range entries {
		price := order.RefPrice
		if price <= 0 {
			continue
		}
		nominal += math.Max(order.RiskCash, 0)
		rate := LimitRate(order.Symbol, order.Name)
		loss := price * rate * float64(order.Qty)
		limitLoss += loss
		gapLoss += price * gap * float64(order.Qty)
		rows = append(rows, StressRow{Symbol: order.Symbol, Name: order.Name, Kind: "计划买入", LimitLoss: round2(loss)})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].LimitLoss > rows[j].LimitLoss })
	limitPct := 0.0
	if equity > 0 {
		limitPct = round2(limitLoss / equity * 100)
	}
	return round2(nominal), round2(limitLoss), round2(gapLoss), limitPct, rows
}

// AssessPortfolio 计算买完之后组合 Beta、相关性、行业暴露与压力测试。
func AssessPortfolio(positions []Position, entries []Order, frames map[string]*Frame,
	index *Frame, equity float64, s Settings, events map[string][]EventRisk, drawdown float64) PortfolioRisk {
	risk := PortfolioRisk{Equity: round2(equity)}
	sectors, gross := sectorExposure(positions, entries, frames, equity)
	risk.Sectors = sectors
	risk.Gross = round2(gross)
	if equity > 0 {
		risk.GrossPct = round2(gross / equity * 100)
	}
	risk.CashPct = round2(100 - risk.GrossPct)
	risk.Sleeves = sleeveExposure(positions, entries, frames, equity, s)

	symbols := []string{}
	seen := map[string]bool{}
	for _, pos := range positions {
		if !seen[pos.Symbol] {
			seen[pos.Symbol] = true
			symbols = append(symbols, pos.Symbol)
		}
	}
	for _, order := range entries {
		if !seen[order.Symbol] {
			seen[order.Symbol] = true
			symbols = append(symbols, order.Symbol)
		}
	}
	var betaSum, weightSum float64
	for _, pos := range positions {
		beta, _ := BetaCorr(frames[pos.Symbol], index, s.PortfolioBetaBars)
		if beta != nil {
			weight := positionValue(pos, frames)
			betaSum += *beta * weight
			weightSum += weight
		}
	}
	if weightSum > 0 {
		value := round2(betaSum / weightSum)
		risk.Beta = &value
	}
	avg, maxV, pair := correlationMatrix(frames, symbols, s.PortfolioCorrBars)
	if avg != nil {
		v := round2(*avg)
		risk.CorrAvg = &v
	}
	if maxV != nil {
		v := round2(*maxV)
		risk.CorrMax = &v
	}
	risk.CorrPair = pair

	nominal, limitLoss, gapLoss, limitPct, rows := stressTest(positions, entries, frames, equity, s.PortfolioGap)
	risk.NominalRisk = nominal
	if equity > 0 {
		risk.NominalPct = round2(nominal / equity * 100)
	}
	risk.ActualRisk = limitLoss
	risk.ActualPct = limitPct
	risk.GapRisk = gapLoss
	if equity > 0 {
		risk.GapPct = round2(gapLoss / equity * 100)
	}
	risk.GapScenarioPct = round2(s.PortfolioGap * 100)
	if len(rows) > 5 {
		rows = rows[:5]
	}
	risk.StressRows = rows

	risk.MaxSinglePct = round2(s.MaxSingle * 100)
	risk.MaxSectorPct = round2(s.MaxSector * 100)
	risk.MaxGrossPct = round2(s.MaxGross * 100)
	risk.CashFloorPct = round2(s.CashFloor * 100)
	risk.DDHalfPct = round2(s.DDHalf * 100)
	risk.DDHaltPct = round2(s.DDHalt * 100)
	risk.ClusterCorrThreshold = round2(s.ClusterCorrThreshold)
	risk.ClusterMaxPct = round2(s.ClusterMaxPct * 100)
	risk.LiquidityDays = s.LiquidityDays
	risk.LiquidityMaxPct = round2(s.LiquidityMaxPct * 100)
	risk.Drawdown = round4(drawdown)
	risk.Clusters = clusterExposure(positions, entries, frames, equity, s)
	risk.RiskBudgetPct = round2(s.PortfolioRiskBudget * 100)
	risk.RiskBudget = round2(equity * s.PortfolioRiskBudget)
	if risk.RiskBudget > 0 {
		risk.RiskUsedPct = round2(risk.NominalRisk / risk.RiskBudget * 100)
	}
	risk.RiskAvailable = round2(math.Max(risk.RiskBudget-risk.NominalRisk, 0))
	risk.Positions = positionRiskRows(positions, entries, frames, index, equity, s)
	for _, row := range risk.Positions {
		weight := row.WeightPct / 100
		risk.HHI += weight * weight
		if row.WeightPct > risk.TopWeightPct {
			risk.TopWeightPct = row.WeightPct
			risk.TopName = row.Name + "(" + row.Symbol + ")"
		}
	}
	risk.HHI = round4(risk.HHI)
	if risk.HHI > 0 {
		risk.EffectiveN = round2(1 / risk.HHI)
	}

	for _, pos := range positions {
		hard := BlockEvents(events[pos.Symbol])
		if len(hard) > 0 {
			risk.Events = append(risk.Events, pos.Name+"("+pos.Symbol+") 持仓期硬风险："+hard[0].Title)
		}
	}
	if risk.Beta != nil && *risk.Beta > s.PortfolioBetaWarn {
		risk.Warnings = append(risk.Warnings, "组合 Beta "+f2(*risk.Beta)+"，高于 "+f2(s.PortfolioBetaWarn)+"，大盘跌会被放大")
	}
	if risk.CorrAvg != nil && *risk.CorrAvg > s.PortfolioCorrWarn {
		risk.Warnings = append(risk.Warnings, "持仓平均相关性 "+f2(*risk.CorrAvg)+"，高于 "+f2(s.PortfolioCorrWarn)+"，不是分散，是同一笔风险")
	}
	for _, row := range sectors {
		if row.Pct > s.MaxSector*100 {
			risk.Warnings = append(risk.Warnings, row.Sector+" 暴露 "+f1(row.Pct)+"%，超过 "+percent0(s.MaxSector)+" 上限")
		}
	}
	if risk.ActualPct > s.PortfolioStressWarn*100 {
		risk.Warnings = append(risk.Warnings, "跌停情景亏损 "+f1(risk.ActualPct)+"%，超过 "+percent1(s.PortfolioStressWarn)+" 预警线")
	}
	if risk.RiskBudget > 0 && risk.NominalRisk > risk.RiskBudget {
		risk.Warnings = append(risk.Warnings, "名义止损风险 ¥"+f0(risk.NominalRisk)+" 超过预算 ¥"+f0(risk.RiskBudget)+"（"+f1(risk.RiskUsedPct)+"%），先减风险再加仓")
	}
	if risk.TopWeightPct > s.MaxSingle*100 {
		risk.Warnings = append(risk.Warnings, "单票 "+risk.TopName+" 占权益 "+f1(risk.TopWeightPct)+"%，超过 "+percent0(s.MaxSingle)+" 上限")
	}
	if risk.EffectiveN > 0 && risk.EffectiveN < 2 && len(risk.Positions) >= 2 {
		risk.Warnings = append(risk.Warnings, "有效持仓仅 "+f1(risk.EffectiveN)+" 只，仓位集中在少数标的上")
	}
	if risk.CashPct < s.CashFloor*100-0.1 {
		risk.Warnings = append(risk.Warnings, "现金 "+f1(risk.CashPct)+"%，低于 "+percent0(s.CashFloor)+" 底线")
	}
	for _, row := range risk.Sleeves {
		if row.Sleeve == SleeveETF && row.Pct > row.LimitPct+0.1 {
			risk.Warnings = append(risk.Warnings, "ETF/指数袖套 "+f1(row.Pct)+"%，超过 "+f1(row.LimitPct)+" 上限")
		}
	}
	for _, row := range risk.Clusters {
		if row.Pct > row.LimitPct+0.1 {
			risk.Warnings = append(risk.Warnings, "高相关簇 "+joinStr(row.Names, "/")+" 合计 "+f1(row.Pct)+"%，超过 "+f1(row.LimitPct)+" 上限")
		}
	}
	for _, row := range risk.Positions {
		if row.AvgAmount > 0 && row.LiquidityPct > s.LiquidityMaxPct*100+0.01 {
			risk.Warnings = append(risk.Warnings, row.Name+" 持仓占 "+itoa(s.LiquidityDays)+" 日均额 "+f1(row.LiquidityPct)+"%，超过 "+f1(s.LiquidityMaxPct*100)+" 流动性上限")
		}
	}
	if drawdown <= -s.DDHalt {
		risk.Warnings = append(risk.Warnings, "账户回撤 "+f1(-drawdown*100)+"%，达到熔断线，停止新开仓")
	} else if drawdown <= -s.DDHalf {
		risk.Warnings = append(risk.Warnings, "账户回撤 "+f1(-drawdown*100)+"%，新开仓风险预算减半")
	}
	if len(risk.Events) > 0 {
		risk.Warnings = append(risk.Warnings, "持仓存在硬风险事件，先确认再谈加仓")
	}
	return risk
}

func f0(v float64) string { return trimFloat(v, 0) }

func sleeveExposure(positions []Position, entries []Order, frames map[string]*Frame, equity float64, s Settings) []SleeveRow {
	values := map[string]float64{}
	counts := map[string]int{}
	for _, pos := range positions {
		key := SleeveOf(pos.Symbol, pos.Name)
		values[key] += positionValue(pos, frames)
		counts[key]++
	}
	for _, order := range entries {
		key := SleeveOf(order.Symbol, order.Name)
		values[key] += float64(order.Qty) * order.RefPrice
		counts[key]++
	}
	rows := []SleeveRow{}
	for _, key := range []string{SleeveStock, SleeveETF} {
		value, ok := values[key]
		if !ok {
			continue
		}
		name := "股票"
		limit := s.MaxGross * 100
		if key == SleeveETF {
			name = "ETF/指数"
			limit = s.ETFMaxPct * 100
		}
		pct := 0.0
		if equity > 0 {
			pct = round2(value / equity * 100)
		}
		rows = append(rows, SleeveRow{
			Sleeve: key, Name: name, Value: round2(value), Pct: pct,
			LimitPct: round2(limit), Count: counts[key],
		})
	}
	return rows
}

func positionRiskRows(positions []Position, entries []Order, frames map[string]*Frame,
	index *Frame, equity float64, s Settings) []PositionRiskRow {
	rows := []PositionRiskRow{}
	for _, pos := range positions {
		price := positionPrice(pos, frames)
		value := price * float64(pos.Qty)
		riskCash := 0.0
		if pos.Stop > 0 && price > pos.Stop {
			riskCash = (price - pos.Stop) * float64(pos.Qty)
		}
		beta, _ := BetaCorr(frames[pos.Symbol], index, s.PortfolioBetaBars)
		avg := averageAmount(frames[pos.Symbol], s.LiquidityDays)
		rows = append(rows, PositionRiskRow{
			Symbol: pos.Symbol, Name: pos.Name, Sector: pos.Sector,
			Sleeve: SleeveOf(pos.Symbol, pos.Name), Kind: "持仓",
			Value: round2(value), Stop: round2(pos.Stop),
			StopDistPct: stopDistance(price, pos.Stop),
			RiskCash:    round2(riskCash), Beta: roundPtr(beta),
			LimitLoss: round2(price * LimitRate(pos.Symbol, pos.Name) * float64(pos.Qty)),
			AvgAmount: round2(avg), LiquidityPct: liquidityPct(value, avg),
		})
	}
	for _, order := range entries {
		value := order.RefPrice * float64(order.Qty)
		avg := averageAmount(frames[order.Symbol], s.LiquidityDays)
		rows = append(rows, PositionRiskRow{
			Symbol: order.Symbol, Name: order.Name, Sector: order.Sector,
			Sleeve: SleeveOf(order.Symbol, order.Name), Kind: "计划买入",
			Value: round2(value), Stop: round2(order.Stop),
			StopDistPct: stopDistance(order.RefPrice, order.Stop),
			RiskCash:    round2(math.Max(order.RiskCash, 0)),
			LimitLoss:   round2(order.RefPrice * LimitRate(order.Symbol, order.Name) * float64(order.Qty)),
			AvgAmount:   round2(avg), LiquidityPct: liquidityPct(value, avg),
		})
	}
	totalRisk := 0.0
	for _, row := range rows {
		totalRisk += row.RiskCash
	}
	for i := range rows {
		if equity > 0 {
			rows[i].WeightPct = round2(rows[i].Value / equity * 100)
			rows[i].RiskPct = round2(rows[i].RiskCash / equity * 100)
		}
		if totalRisk > 0 {
			rows[i].RiskSharePct = round2(rows[i].RiskCash / totalRisk * 100)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].RiskCash > rows[j].RiskCash })
	return rows
}

func positionPrice(pos Position, frames map[string]*Frame) float64 {
	if f := frames[pos.Symbol]; f != nil && f.Len() > 0 {
		return f.Last("close")
	}
	if pos.LastPrice > 0 {
		return pos.LastPrice
	}
	if pos.EntryPrice > 0 {
		return pos.EntryPrice
	}
	return pos.AvgCost
}

func stopDistance(price, stop float64) float64 {
	if price <= 0 || stop <= 0 || stop >= price {
		return 0
	}
	return round2((price - stop) / price * 100)
}

func roundPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := round2(*v)
	return &r
}

func f1(v float64) string { return trimFloat(v, 1) }
func f2(v float64) string { return trimFloat(v, 2) }

func trimFloat(v float64, digits int) string {
	format := "%.1f"
	switch digits {
	case 0:
		format = "%.0f"
	case 2:
		format = "%.2f"
	}
	if math.IsNaN(v) {
		return "—"
	}
	return sprintf(format, v)
}
