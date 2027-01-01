package engine

import (
	"fmt"
	"math"
	"strings"
)

func historyScore(stat StrategyStats) float64 {
	winScore := stat.ShrunkWinRate * 100
	var edgeScore float64
	if stat.AvgLoss <= 0 {
		edgeScore = 50 + 50*math.Tanh(stat.Expectancy/math.Max(stat.AvgWin, 1.0))
	} else {
		edge := stat.Expectancy / stat.AvgLoss
		edgeScore = 50 + 25*math.Tanh(edge)
	}
	return 0.6*winScore + 0.4*math.Max(0, math.Min(edgeScore, 100))
}

// Expectancy 赢面：技术分 + 盈亏比，小样本向真实历史收缩。
func Expectancy(sig Signal, trades []Trade, s Settings, stats map[string]StrategyStats) float64 {
	risk := sig.Price - sig.Stop
	reward := sig.Target - sig.Price
	rMultiple := 0.0
	if risk > 0 {
		rMultiple = reward / risk
	}
	rScore := math.Min(math.Max(rMultiple, 0), 3) / 3 * 100
	base := 0.64*sig.Score + 0.36*rScore
	if stats == nil {
		stats = StrategyMap(trades, s)
	}
	stat, ok := stats[sig.Strategy]
	if !ok || stat.Count <= 0 {
		return base
	}
	history := historyScore(stat)
	weight := math.Min(0.5, stat.Weight*0.5)
	return (1-weight)*base + weight*history
}

// Qualify 买点硬过滤。返回 (是否通过, 原因)。
func Qualify(sig Signal, f *Frame, s Settings) (bool, string) {
	if f == nil || f.Len() < 2 {
		return false, "行情不足"
	}
	last := f.Close[f.Len()-1]
	prev := f.Close[f.Len()-2]
	volume := f.Volume[f.Len()-1]
	if volume <= 0 || last <= 0 || prev <= 0 {
		return false, "停牌或价格无效"
	}
	pct := (last/prev - 1) * 100
	limitPct := LimitRate(sig.Symbol, sig.Name) * 100
	if pct >= limitPct-0.8 {
		return false, "涨停附近不追"
	}
	if sig.Stop >= sig.Price || sig.Target <= sig.Price {
		return false, "止损或目标无效"
	}
	stopPct := (sig.Price - sig.Stop) / sig.Price
	rewardR := (sig.Target - sig.Price) / (sig.Price - sig.Stop)
	if stopPct < s.MinStopPct {
		return false, fmt.Sprintf("止损只有%.1f%%，会被噪音扫掉", stopPct*100)
	}
	if stopPct > s.MaxStopPct {
		return false, fmt.Sprintf("止损达%.1f%%，单笔亏太多", stopPct*100)
	}
	if atrPct := f.Last("ATR_PCT"); Valid(atrPct) && stopPct < atrPct*1.1 {
		return false, "止损落在波动噪音里面"
	}
	if rewardR < s.MinR {
		return false, fmt.Sprintf("盈亏比只有%.1f，不到%.1f", rewardR, s.MinR)
	}
	return true, ""
}

func riskFraction(ev float64, s Settings, strategy, marketTrend string) float64 {
	var base float64
	switch {
	case ev >= 82:
		base = s.RiskHigh
	case ev >= 72:
		base = s.RiskMid
	default:
		base = s.RiskLow
	}
	if strategy == "panic" {
		return s.RiskLow
	}
	if strings.HasPrefix(strategy, "etf_") {
		return math.Min(base, s.RiskMid) * s.ETFRiskScale
	}
	if strategy == "range" || strategy == "wash" {
		return math.Min(base, s.RiskMid)
	}
	// 多头市场下只对高赢面趋势突破单适度倾斜，扩大主升浪有效仓位与分批止盈空间。
	if strategy == "trend" && marketTrend == "uptrend" && ev >= 82 {
		return math.Min(base*1.25, 0.012)
	}
	return base
}

// SizeOrder 按止损距离倒推股数。
func SizeOrder(sig Signal, equity, cash float64, s Settings, riskScale float64, riskFrac *float64) (*Order, string) {
	if equity <= 0 || sig.Price <= sig.Stop {
		return nil, "权益或止损无效"
	}
	frac := s.RiskHigh
	if riskFrac != nil {
		frac = *riskFrac
	}
	budget := equity * frac * math.Max(riskScale, 0)
	perShare := sig.Price - sig.Stop
	lot := LotSize(sig.Symbol)
	raw := 0.0
	if perShare > 0 {
		raw = budget / perShare
	}
	capShares := s.MaxSingle * equity / sig.Price
	spendable := math.Max(0, cash-equity*s.CashFloor)
	cashShares := 0.0
	if sig.Price > 0 {
		cashShares = spendable / sig.Price
	}
	limit := math.Min(raw, math.Min(capShares, cashShares))
	qty := RoundLot(sig.Symbol, limit)
	if qty < lot {
		return nil, "按止损算出的股数不够一手，或现金底线不够"
	}
	notional := float64(qty) * sig.Price
	fee := TradingCostFor("BUY", sig.Symbol, sig.Price, qty, s)
	if notional+fee > cash {
		qty = RoundLot(sig.Symbol, (cash-s.MinCommission)/sig.Price)
		if qty < lot {
			return nil, "现金不够一手"
		}
		notional = float64(qty) * sig.Price
	}
	return &Order{
		Symbol: sig.Symbol, Name: sig.Name, Side: "BUY", Qty: qty,
		RefPrice: sig.Price, Stop: sig.Stop, Target: sig.Target,
		Strategy: sig.Strategy, Reason: sig.Reason,
		RiskCash:    round2(float64(qty) * perShare),
		PositionPct: round2(notional / equity * 100),
		EV:          0, Sector: sig.Sector, Stage: sig.Stage,
		Sleeve: SleeveOf(sig.Symbol, sig.Name),
	}, ""
}

// SelectEntries 赢面排序后再做仓位、板块、现金和策略冷却检查。
func SelectEntries(signals []Signal, frames map[string]*Frame, positions []Position,
	account Account, market MarketState, s Settings, trades []Trade,
	fullExitSymbols map[string]bool, pendingBuySymbols map[string]bool, asof string) ([]Order, []string) {
	fullExitSymbols = nonNilSet(fullExitSymbols)
	pendingBuySymbols = nonNilSet(pendingBuySymbols)
	equity := account.Cash
	if account.LastEquity > 0 {
		equity = account.LastEquity
	}
	held := map[string]bool{}
	for _, p := range positions {
		held[p.Symbol] = true
	}
	active := []Position{}
	for _, p := range positions {
		if !fullExitSymbols[p.Symbol] {
			active = append(active, p)
		}
	}
	sectorValue := map[string]float64{}
	gross := 0.0
	etfValue := 0.0
	etfCount := 0
	for _, p := range active {
		price := p.LastPrice
		if price <= 0 {
			price = p.EntryPrice
		}
		value := price * float64(p.Qty)
		gross += value
		sectorValue[p.Sector] += value
		if SleeveOf(p.Symbol, p.Name) == SleeveETF {
			etfValue += value
			etfCount++
		}
	}
	clusterSymbols := []string{}
	for _, p := range active {
		if SleeveOf(p.Symbol, p.Name) == SleeveStock {
			clusterSymbols = append(clusterSymbols, p.Symbol)
		}
	}
	for _, sig := range signals {
		if SleeveOf(sig.Symbol, sig.Name) == SleeveStock {
			clusterSymbols = append(clusterSymbols, sig.Symbol)
		}
	}
	clusterIDs := correlationClusters(frames, clusterSymbols, s.PortfolioCorrBars, s.ClusterCorrThreshold)
	clusterValue := map[int]float64{}
	for _, p := range active {
		if SleeveOf(p.Symbol, p.Name) != SleeveStock {
			continue
		}
		if id, ok := clusterIDs[p.Symbol]; ok {
			price := p.LastPrice
			if price <= 0 {
				price = p.EntryPrice
			}
			clusterValue[id] += price * float64(p.Qty)
		}
	}
	asof = strings.TrimSpace(asof)
	if asof == "" {
		if len(frames) > 0 {
			asof = AsOfDate(frames, nil)
		}
		if asof == "" {
			asof = DateText(Now())
		}
	}
	stats := StrategyMapAsOf(trades, s, asof)
	type rankedItem struct {
		ev  float64
		sig Signal
	}
	ranked := make([]rankedItem, 0, len(signals))
	for _, sig := range signals {
		ranked = append(ranked, rankedItem{ev: Expectancy(sig, trades, s, stats), sig: sig})
	}
	for i := 1; i < len(ranked); i++ {
		for j := i; j > 0 && ranked[j].ev > ranked[j-1].ev; j-- {
			ranked[j], ranked[j-1] = ranked[j-1], ranked[j]
		}
	}
	entries := []Order{}
	blocked := []string{}
	seenSectors := map[string]bool{}
	reserved := 0.0
	for _, item := range ranked {
		ev, sig := item.ev, item.sig
		label := sig.Name + "(" + sig.Symbol + ")"
		stat, hasStat := stats[sig.Strategy]
		if hasStat && stat.Disabled() {
			blocked = append(blocked, label+" "+stat.Name+stat.Reason)
			continue
		}
		if pendingBuySymbols[sig.Symbol] {
			blocked = append(blocked, label+" 已有待成交买单，不重复开仓")
			continue
		}
		if held[sig.Symbol] {
			blocked = append(blocked, label+" 已有持仓。下跌中不补仓，只保留止损，子弹不拿去摊成本")
			continue
		}
		ok, reason := Qualify(sig, frames[sig.Symbol], s)
		if !ok {
			blocked = append(blocked, label+" "+reason)
			continue
		}
		minEV := s.MinEV
		if sig.reentryEVBonus > 0 {
			minEV += sig.reentryEVBonus
		}
		if ev < minEV {
			reason := label + " 赢面 " + itoa(int(math.Round(ev))) + " 低于 " + itoa(int(math.Round(minEV)))
			if sig.reentryEVBonus > 0 {
				reason = label + " 时间止损后再入场要求更高赢面：当前 " +
					itoa(int(math.Round(ev))) + " 低于 " + itoa(int(math.Round(minEV)))
			}
			blocked = append(blocked, reason)
			continue
		}
		sectorKey := sig.Sector
		isETF := SleeveOf(sig.Symbol, sig.Name) == SleeveETF
		if isETF {
			sectorKey = "ETF/" + sig.Sector
		}
		if seenSectors[sectorKey] {
			blocked = append(blocked, label+" 同板块已有更高赢面的票")
			continue
		}
		if len(entries) >= s.TopN || len(entries) >= s.MaxNewPerDay {
			blocked = append(blocked, label+" 超过当日新开仓名额")
			continue
		}
		if len(active)+len(entries) >= s.MaxPositions {
			blocked = append(blocked, label+" 持仓只数已满")
			continue
		}
		scale := market.Scale
		if hasStat {
			scale *= stat.Scale
		}
		if sig.reentryHalf {
			scale *= timeStopReentryHalfScale
		}
		frac := riskFraction(ev, s, sig.Strategy, market.Trend)
		order, sizeReason := SizeOrder(sig, equity, account.Cash-reserved, s, scale, &frac)
		if order == nil {
			blocked = append(blocked, label+" "+sizeReason)
			continue
		}
		if hasStat && stat.Cooled() {
			order.RiskNote = stat.Reason
		}
		if sig.reentryHalf {
			reentryNote := fmt.Sprintf("时间止损后首次再入场只用 %.0f%% 仓位，且要求更高赢面", timeStopReentryHalfScale*100)
			if order.RiskNote != "" {
				order.RiskNote += "；" + reentryNote
			} else {
				order.RiskNote = reentryNote
			}
		}
		notional := float64(order.Qty) * order.RefPrice
		if equity > 0 && (gross+notional)/equity > s.MaxGross {
			blocked = append(blocked, label+" 加上之后总仓位超过 "+percent0(s.MaxGross))
			continue
		}
		if isETF && equity > 0 && (etfValue+notional)/equity > s.ETFMaxPct {
			blocked = append(blocked, label+" ETF/指数袖套超过 "+percent0(s.ETFMaxPct)+" 上限")
			continue
		}
		if isETF && etfCount+1 > s.ETFMaxPositions {
			blocked = append(blocked, label+" ETF/指数袖套最多 "+itoa(s.ETFMaxPositions)+" 只")
			continue
		}
		if avg := averageAmount(frames[sig.Symbol], s.LiquidityDays); avg > 0 && notional > avg*s.LiquidityMaxPct {
			blocked = append(blocked, label+" 计划仓位超过 "+itoa(s.LiquidityDays)+" 日均额的 "+percent0(s.LiquidityMaxPct)+"，流动性不够")
			continue
		}
		if !isETF {
			if id, ok := clusterIDs[sig.Symbol]; ok && equity > 0 {
				if (clusterValue[id]+notional)/equity > s.ClusterMaxPct {
					blocked = append(blocked, label+" 高相关簇合计超过 "+percent0(s.ClusterMaxPct)+" 上限")
					continue
				}
			}
		}
		sectorAfter := sectorValue[sig.Sector] + notional
		if equity > 0 && sectorAfter/equity > s.MaxSector {
			blocked = append(blocked, label+" 板块仓位超过 "+percent0(s.MaxSector))
			continue
		}
		order.EV = math.Round(ev*10) / 10 // 保留一位小数
		entries = append(entries, *order)
		seenSectors[sectorKey] = true
		sectorValue[sig.Sector] = sectorAfter
		gross += notional
		if isETF {
			etfValue += notional
			etfCount++
		} else if id, ok := clusterIDs[sig.Symbol]; ok {
			clusterValue[id] += notional
		}
		reserved += notional + TradingCostFor("BUY", order.Symbol, order.RefPrice, order.Qty, s)
	}
	return entries, blocked
}

func nonNilSet(m map[string]bool) map[string]bool {
	if m == nil {
		return map[string]bool{}
	}
	return m
}
