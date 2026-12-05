package engine

import (
	"sort"
)

// averageAmount 最近 days 根 K 线的平均成交额。数据缺失返回 0。
func averageAmount(f *Frame, days int) float64 {
	if f == nil || f.Len() == 0 {
		return 0
	}
	if days <= 0 {
		days = 20
	}
	start := f.Len() - days
	if start < 0 {
		start = 0
	}
	sum, n := 0.0, 0
	for i := start; i < f.Len(); i++ {
		if f.Amount[i] > 0 {
			sum += f.Amount[i]
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

func liquidityPct(value, avgAmount float64) float64 {
	if avgAmount <= 0 {
		return 0
	}
	return round2(value / avgAmount * 100)
}

// correlationClusters 按 60 日收益率相关性做连通分量聚类。
//
// 这不是严格的统计聚类，而是“同一笔风险”的近似：任意两只标的相关系数
// 超过阈值就并到同一簇。相关性不满足传递性，所以会偏保守，正好用于敞口上限。
func correlationClusters(frames map[string]*Frame, symbols []string, bars int, threshold float64) map[string]int {
	if threshold <= 0 || threshold > 1 {
		threshold = 0.75
	}
	unique := map[string]bool{}
	valid := []string{}
	for _, symbol := range symbols {
		if symbol == "" || unique[symbol] {
			continue
		}
		unique[symbol] = true
		f := frames[symbol]
		if f == nil || f.Len() < 20 {
			continue
		}
		valid = append(valid, symbol)
	}
	if len(valid) < 2 {
		return map[string]int{}
	}
	sort.Strings(valid)
	returns := map[string]map[string]float64{}
	for _, symbol := range valid {
		returns[symbol] = returnsByDate(frames[symbol], bars)
	}
	parent := map[string]string{}
	for _, symbol := range valid {
		parent[symbol] = symbol
	}
	var find func(string) string
	find = func(x string) string {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		if ra < rb {
			parent[rb] = ra
		} else {
			parent[ra] = rb
		}
	}
	for i := 0; i < len(valid); i++ {
		for j := i + 1; j < len(valid); j++ {
			a, b := valid[i], valid[j]
			common := []string{}
			for d := range returns[a] {
				if _, ok := returns[b][d]; ok {
					common = append(common, d)
				}
			}
			if len(common) < 10 {
				continue
			}
			sort.Strings(common)
			if len(common) > bars && bars > 0 {
				common = common[len(common)-bars:]
			}
			x, y := make([]float64, len(common)), make([]float64, len(common))
			for k, d := range common {
				x[k] = returns[a][d]
				y[k] = returns[b][d]
			}
			corr, ok := pearson(x, y)
			if ok && corr >= threshold {
				union(a, b)
			}
		}
	}
	rootID := map[string]int{}
	out := map[string]int{}
	for _, symbol := range valid {
		root := find(symbol)
		id, ok := rootID[root]
		if !ok {
			id = len(rootID) + 1
			rootID[root] = id
		}
		out[symbol] = id
	}
	return out
}

// clusterExposure 把股票袖套里高相关的标的合并成簇，计算簇总敞口。
// 单标的簇不展示，避免把普通持仓误读成相关性风险。
func clusterExposure(positions []Position, entries []Order, frames map[string]*Frame, equity float64, s Settings) []ClusterRow {
	symbols := []string{}
	for _, pos := range positions {
		if SleeveOf(pos.Symbol, pos.Name) == SleeveStock {
			symbols = append(symbols, pos.Symbol)
		}
	}
	for _, order := range entries {
		if SleeveOf(order.Symbol, order.Name) == SleeveStock {
			symbols = append(symbols, order.Symbol)
		}
	}
	if len(symbols) < 2 {
		return nil
	}
	ids := correlationClusters(frames, symbols, s.PortfolioCorrBars, s.ClusterCorrThreshold)
	values := map[int]float64{}
	clusterSymbols := map[int][]string{}
	clusterNames := map[int][]string{}
	fallback := 10000
	add := func(symbol, name string, value float64) {
		id, ok := ids[symbol]
		if !ok {
			id = fallback
			fallback++
		}
		values[id] += value
		clusterSymbols[id] = append(clusterSymbols[id], symbol)
		clusterNames[id] = append(clusterNames[id], name)
	}
	for _, pos := range positions {
		if SleeveOf(pos.Symbol, pos.Name) == SleeveStock {
			add(pos.Symbol, pos.Name, positionValue(pos, frames))
		}
	}
	for _, order := range entries {
		if SleeveOf(order.Symbol, order.Name) == SleeveStock {
			add(order.Symbol, order.Name, float64(order.Qty)*order.RefPrice)
		}
	}
	rows := []ClusterRow{}
	for id, value := range values {
		if len(clusterSymbols[id]) < 2 {
			continue
		}
		syms := append([]string(nil), clusterSymbols[id]...)
		names := append([]string(nil), clusterNames[id]...)
		sort.Strings(syms)
		sort.Strings(names)
		pct := 0.0
		if equity > 0 {
			pct = round2(value / equity * 100)
		}
		rows = append(rows, ClusterRow{
			ID: id, Symbols: syms, Names: names, Value: round2(value),
			Pct: pct, LimitPct: round2(s.ClusterMaxPct * 100),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Value > rows[j].Value })
	return rows
}
