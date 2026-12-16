package engine

import (
	"fmt"
	"math"
	"strings"
)

// AttributionChange 一条成交/持仓从手工记账改归到某个策略的记录。
type AttributionChange struct {
	TradeID int    `json:"trade_id,omitempty"`
	Date    string `json:"date,omitempty"`
	Symbol  string `json:"symbol"`
	Name    string `json:"name"`
	Side    string `json:"side,omitempty"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Kind    string `json:"kind"` // trade / position
}

// AttributionResult 重新归因的结果。
type AttributionResult struct {
	Changed        int                 `json:"changed"`
	PositionChange int                 `json:"position_changed"`
	Remaining      int                 `json:"remaining"`
	Changes        []AttributionChange `json:"changes"`
}

func isManualStrategy(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || v == "manual"
}

// StrategyChoices 返回可用的策略中文名列表，用于手工指定归因。
func StrategyChoices() string {
	keys := []string{"trend", "swing", "wash", "panic", "range", "etf_trend", "etf_rebalance"}
	labels := make([]string, 0, len(keys))
	for _, key := range keys {
		if label := StrategyName[key]; label != "" {
			labels = append(labels, label)
		}
	}
	return strings.Join(labels, " / ")
}

// NormalizeStrategy 把策略代码或中文名统一成内部 key。
func NormalizeStrategy(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	if _, ok := StrategyName[text]; ok && text != "manual" {
		return text, true
	}
	for key, label := range StrategyName {
		if key == "manual" {
			continue
		}
		if strings.EqualFold(text, key) || strings.TrimSpace(text) == label {
			return key, true
		}
	}
	return "", false
}

// findPlannedBuyIn 在历史计划里找与这笔买入最匹配的买单。
// 要求计划行情日严格早于成交日（计划是前一交易日生成的），默认最多回看 14 天。
// 优先止损一致、其次价格在 max_gap 内、再其次更近的计划。
func findPlannedBuyIn(plans []StoredPlan, symbol, tradeDate string, price, stop float64, s Settings, requirePriceMatch bool) (Plan, Order, bool) {
	tradeDay, ok := ParseDate(tradeDate)
	if !ok {
		return Plan{}, Order{}, false
	}
	tradeDay = dateOnly(tradeDay)
	const maxAgeDays = 14
	compatGap := math.Max(s.MaxGap, 0.03)

	bestScore := -1
	bestAge := 1 << 30
	var bestPlan Plan
	var bestOrder Order
	for i := len(plans) - 1; i >= 0; i-- {
		item := plans[i]
		p := item.Plan
		planText := p.AsOf
		if strings.TrimSpace(planText) == "" {
			planText = item.Created
		}
		if len(planText) > 10 {
			planText = planText[:10]
		}
		planDay, ok := ParseDate(planText)
		if !ok {
			continue
		}
		planDay = dateOnly(planDay)
		if !planDay.Before(tradeDay) {
			continue
		}
		age := int(tradeDay.Sub(planDay).Hours() / 24)
		if age < 1 || age > maxAgeDays {
			continue
		}
		for _, o := range p.Entries {
			if o.Side != "" && !strings.EqualFold(o.Side, "BUY") {
				continue
			}
			if o.Symbol != symbol || strings.TrimSpace(o.Strategy) == "" {
				continue
			}
			priceGap := 99.0
			if o.RefPrice > 0 && price > 0 {
				priceGap = math.Abs(price/o.RefPrice - 1)
			}
			if requirePriceMatch && priceGap > compatGap {
				continue
			}
			score := 0
			if o.Stop > 0 && stop > 0 && math.Abs(o.Stop-stop) <= 0.011 {
				score += 3
			}
			if priceGap <= s.MaxGap+1e-9 {
				score += 2
			} else if priceGap <= compatGap {
				score += 1
			}
			if score > bestScore || (score == bestScore && age < bestAge) {
				bestScore, bestAge = score, age
				bestPlan, bestOrder = p, o
			}
		}
	}
	if bestScore < 0 {
		return Plan{}, Order{}, false
	}
	return bestPlan, bestOrder, true
}

// FindPlannedBuy 用当前账本里的历史计划匹配一笔买入对应的买单。
func FindPlannedBuy(store *Store, symbol, tradeDate string, price, stop float64, s Settings, requirePriceMatch bool) (Plan, Order, bool) {
	return findPlannedBuyIn(store.AllPlans(), symbol, tradeDate, price, stop, s, requirePriceMatch)
}

type manualLot struct {
	qty      int
	strategy string
}

// RelinkManualTrades 把被记为 manual 的成交按历史计划重新归因。
//
// 只改 Strategy 字段，不改价格、股数、费用和盈亏。规则：
// 1. 买入：历史计划里有同代码买单，且计划日早于成交日 14 天内、成交价与参考价偏差不超过 3%；
// 2. 卖出：跟随对应买入的策略（按先进先出扣减股数，支持部分卖出）；
// 3. 持仓：未平仓且仍为 manual 的，跟随最近一笔买入的策略。
// 幂等；匹配不到的保持 manual，可用「归因 <名称> <策略>」手动指定。
func RelinkManualTrades(store *Store, s Settings) (AttributionResult, error) {
	plans := store.AllPlans()
	trades := orderedTrades(store.TradesAscending(0))
	result := AttributionResult{Changes: []AttributionChange{}}
	tradeUpdates := map[int]string{}
	lots := map[string][]*manualLot{}
	latestBuyStrategy := map[string]string{}

	for _, t := range trades {
		switch strings.ToUpper(t.Side) {
		case "BUY":
			strategy := t.Strategy
			if isManualStrategy(strategy) {
				if _, order, ok := findPlannedBuyIn(plans, t.Symbol, t.TS, t.Price, 0, s, true); ok && !isManualStrategy(order.Strategy) {
					strategy = order.Strategy
					tradeUpdates[t.ID] = strategy
					result.Changes = append(result.Changes, AttributionChange{
						TradeID: t.ID, Date: t.TS, Symbol: t.Symbol, Name: t.Name,
						Side: "BUY", Old: t.Strategy, New: strategy, Kind: "trade",
					})
				}
			}
			latestBuyStrategy[t.Symbol] = strategy
			lots[t.Symbol] = append(lots[t.Symbol], &manualLot{qty: t.Qty, strategy: strategy})
		case "SELL":
			remaining := t.Qty
			lotStrategy := ""
			for _, lot := range lots[t.Symbol] {
				if remaining <= 0 {
					break
				}
				if lot.qty <= 0 {
					continue
				}
				if lotStrategy == "" && !isManualStrategy(lot.strategy) {
					lotStrategy = lot.strategy
				}
				take := lot.qty
				if take > remaining {
					take = remaining
				}
				lot.qty -= take
				remaining -= take
			}
			if isManualStrategy(t.Strategy) && lotStrategy != "" {
				tradeUpdates[t.ID] = lotStrategy
				result.Changes = append(result.Changes, AttributionChange{
					TradeID: t.ID, Date: t.TS, Symbol: t.Symbol, Name: t.Name,
					Side: "SELL", Old: t.Strategy, New: lotStrategy, Kind: "trade",
				})
			}
		}
	}

	positions := store.Positions()
	posUpdates := map[string]string{}
	for _, p := range positions {
		if !isManualStrategy(p.Strategy) {
			continue
		}
		if strategy := latestBuyStrategy[p.Symbol]; !isManualStrategy(strategy) {
			posUpdates[p.Symbol] = strategy
			result.Changes = append(result.Changes, AttributionChange{
				Symbol: p.Symbol, Name: p.Name, Old: p.Strategy, New: strategy, Kind: "position",
			})
		}
	}

	if len(tradeUpdates) > 0 || len(posUpdates) > 0 {
		if err := store.ApplyStrategyAttribution(tradeUpdates, posUpdates); err != nil {
			return AttributionResult{}, err
		}
	}
	for _, c := range result.Changes {
		if c.Kind == "trade" {
			result.Changed++
		} else {
			result.PositionChange++
		}
	}
	for _, t := range trades {
		strategy := t.Strategy
		if v, ok := tradeUpdates[t.ID]; ok {
			strategy = v
		}
		if isManualStrategy(strategy) {
			result.Remaining++
		}
	}
	return result, nil
}

// FormatAttributionResult 把重新归因结果转成给用户看的一句话。
func FormatAttributionResult(r AttributionResult) string {
	if r.Changed == 0 && r.PositionChange == 0 {
		if r.Remaining > 0 {
			return fmt.Sprintf("没有匹配到历史计划，仍有 %d 笔手工成交未归因。可用「归因 <名称> <策略>」手工指定。", r.Remaining)
		}
		return "没有需要重新归因的手工成交。"
	}
	parts := []string{}
	if r.Changed > 0 {
		parts = append(parts, fmt.Sprintf("已把 %d 笔手工成交重新归因到原策略", r.Changed))
	}
	if r.PositionChange > 0 {
		parts = append(parts, fmt.Sprintf("同步更新 %d 个持仓", r.PositionChange))
	}
	text := strings.Join(parts, "，")
	if r.Remaining > 0 {
		text += fmt.Sprintf("；仍有 %d 笔未能匹配历史计划，可用「归因 <名称> <策略>」手工指定", r.Remaining)
	}
	return text + "。"
}

// AssignManualStrategy 把某个标的手工记账的成交和持仓归到指定策略。
func AssignManualStrategy(store *Store, watchlist []Watch, query, strategyText string) (string, error) {
	key, ok := NormalizeStrategy(strategyText)
	if !ok {
		return "", fmt.Errorf("不认识的策略「%s」。可选：%s", strategyText, StrategyChoices())
	}
	query = strings.TrimSpace(query)
	symbol := ""
	if code, ok := NormalizeSymbol(query); ok {
		symbol = code
	} else {
		matches := map[string]string{}
		for _, t := range store.Trades(0) {
			if t.Name == query || (query != "" && strings.Contains(t.Name, query)) {
				matches[t.Symbol] = t.Name
			}
		}
		for _, p := range store.Positions() {
			if p.Name == query || (query != "" && strings.Contains(p.Name, query)) {
				matches[p.Symbol] = p.Name
			}
		}
		if len(matches) > 1 {
			return "", fmt.Errorf("「%s」匹配到多只股票，请用六位代码", query)
		}
		for code := range matches {
			symbol = code
		}
	}
	if symbol == "" {
		return "", fmt.Errorf("账本里没有找到「%s」的成交或持仓", query)
	}

	name := symbol
	tradeUpdates := map[int]string{}
	for _, t := range store.Trades(0) {
		if t.Symbol != symbol {
			continue
		}
		if name == symbol && t.Name != "" {
			name = t.Name
		}
		if isManualStrategy(t.Strategy) {
			tradeUpdates[t.ID] = key
		}
	}
	posUpdates := map[string]string{}
	for _, p := range store.Positions() {
		if p.Symbol == symbol {
			name = p.Name
			if isManualStrategy(p.Strategy) {
				posUpdates[symbol] = key
			}
		}
	}
	if len(tradeUpdates) == 0 && len(posUpdates) == 0 {
		return fmt.Sprintf("%s(%s) 没有手工记账的成交或持仓需要归因。", name, symbol), nil
	}
	if err := store.ApplyStrategyAttribution(tradeUpdates, posUpdates); err != nil {
		return "", err
	}
	return fmt.Sprintf("已把 %s(%s) 的 %d 笔手工成交归因到 %s。", name, symbol, len(tradeUpdates), StrategyLabel(key)), nil
}
