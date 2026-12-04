package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// TargetTranche 一档止盈计划。
type TargetTranche struct {
	Label     string  `json:"label"`
	Price     float64 `json:"price"`
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Qty       int     `json:"qty"`
	Pct       float64 `json:"pct"`
	Basis     string  `json:"basis"`
	Profit    float64 `json:"profit"`
	RMultiple float64 `json:"r_multiple"`
}

// TargetAdvice 科学止盈建议。只读，不自动改账本。
//
// 它不是简单的 2R，而是把箱体测量、ATR、斐波那契回撤、
// 成交密集区、均线和前高放在一起找共振位，再按风险收益比分档。
type TargetAdvice struct {
	Symbol        string          `json:"symbol"`
	Name          string          `json:"name"`
	AsOf          string          `json:"asof"`
	Price         float64         `json:"price"`
	ATR           float64         `json:"atr"`
	Entry         float64         `json:"entry"`
	Stop          float64         `json:"stop"`
	Risk          float64         `json:"risk"`
	CurrentTarget float64         `json:"current_target"`
	Primary       float64         `json:"primary"`
	Low           float64         `json:"low"`
	High          float64         `json:"high"`
	UpsidePct     float64         `json:"upside_pct"`
	RMultiple     float64         `json:"r_multiple"`
	Resistance    float64         `json:"resistance"`
	Tranches      []TargetTranche `json:"tranches"`
	TrancheNote   string          `json:"tranche_note"`
	Reason        string          `json:"reason"`
	Warning       string          `json:"warning"`
}

type resistanceLevel struct {
	price  float64
	weight float64
	label  string
}

type levelCluster struct {
	price   float64
	low     float64
	high    float64
	score   float64
	labels  []string
	weights map[string]float64
	prices  map[string]float64
}

// TargetAdviceFor 计算一只持仓的止盈建议。只读，不自动改账本。
func TargetAdviceFor(store *Store, s Settings, query string) (TargetAdvice, error) {
	positions := store.Positions()
	pos := FindPosition(positions, query)
	if pos == nil {
		return TargetAdvice{}, fmt.Errorf("账上没有找到「%s」的持仓", query)
	}
	// 250 根是为了拿到 MA250；目标位需要长期均线判断上方空间。
	f, err := LoadHistory(s, pos.Symbol, 250, false)
	if err != nil || f == nil || f.Len() < 40 {
		return TargetAdvice{}, fmt.Errorf("%s(%s) 止盈建议失败：没有足够的行情", pos.Name, pos.Symbol)
	}
	return SuggestTarget(*pos, f, s)
}

// SuggestTarget 根据日线与持仓成本/止损给出分档止盈建议。
func SuggestTarget(pos Position, f *Frame, s Settings) (TargetAdvice, error) {
	if f == nil || f.Len() < 40 {
		return TargetAdvice{}, fmt.Errorf("行情不足 40 根，无法计算止盈建议")
	}
	i := f.Len() - 1
	price := f.Close[i]
	if !Valid(price) || price <= 0 {
		return TargetAdvice{}, fmt.Errorf("价格无效")
	}
	atr := Pick(f.Last("ATR14"), price*0.02)
	if !Valid(atr) || atr <= 0 {
		atr = price * 0.02
	}

	entry := pos.EntryPrice
	if entry <= 0 {
		entry = pos.AvgCost
	}
	if entry <= 0 {
		entry = price
	}
	stop := pos.Stop
	if stop <= 0 || stop >= price {
		stop = price - 2*atr
	}
	risk := entry - stop
	if risk <= 0 {
		risk = math.Max(price-stop, atr*0.5)
	}
	if risk <= 0 {
		risk = atr
	}

	levels := collectResistanceLevels(f, price, atr)
	clusters := clusterLevels(levels, price, atr)
	t1, t2, t3 := chooseTranches(clusters, price, atr)

	primary := round2(t2.price)
	low := round2(t2.low)
	high := round2(t2.high)
	if high-low < 0.4*atr {
		low = round2(primary - 0.4*atr)
		high = round2(primary + 0.4*atr)
	}
	if low >= primary {
		low = round2(primary - 0.3*atr)
	}

	adv := TargetAdvice{
		Symbol: pos.Symbol, Name: pos.Name, AsOf: DateText(f.Dates[i]),
		Price: round2(price), ATR: round2(atr), Entry: round2(entry),
		Stop: round2(stop), Risk: round2(risk), CurrentTarget: round2(pos.Target),
		Primary: primary, Low: low, High: high,
		UpsidePct:  round4(primary/price - 1),
		RMultiple:  round2((primary - entry) / risk),
		Resistance: round2(t3.price),
	}

	plans := planTrancheQty(pos.Qty)
	type trancheSource struct {
		label string
		c     levelCluster
		price float64
	}
	sources := []trancheSource{}
	switch len(plans) {
	case 1:
		// 只有 1 手，无法分批：用主目标一次性执行，T1/T3 只作观察位。
		sources = append(sources, trancheSource{plans[0].label, t2, primary})
	case 2:
		sources = append(sources,
			trancheSource{plans[0].label, t1, t1.price},
			trancheSource{plans[1].label, t2, primary})
	default:
		sources = append(sources,
			trancheSource{plans[0].label, t1, t1.price},
			trancheSource{plans[1].label, t2, primary},
			trancheSource{plans[2].label, t3, t3.price})
	}
	for idx, item := range sources {
		p := round2(item.price)
		if p <= 0 {
			continue
		}
		basis := clusterBasisAt(item.c, p, atr, 4)
		// 现价低于成本时，离成本最近的阻力其实是减亏离场，不是盈利止盈。
		if p < entry {
			basis = "减亏位 · " + basis
		}
		qty := plans[idx].qty
		adv.Tranches = append(adv.Tranches, TargetTranche{
			Label: item.label, Price: p, Low: round2(item.c.low), High: round2(item.c.high),
			Qty: qty, Pct: plans[idx].pct, Basis: basis,
			Profit:    round2((p - entry) * float64(qty)),
			RMultiple: round2((p - entry) / risk),
		})
	}
	adv.TrancheNote = trancheNote(pos.Qty, len(adv.Tranches))

	adv.Reason = targetReason(adv, t1, t2, t3)
	adv.Warning = targetWarning(adv, pos)
	return adv, nil
}

func collectResistanceLevels(f *Frame, price, atr float64) []resistanceLevel {
	n := f.Len()
	i := n - 1
	minGap := 0.3 * atr
	levels := []resistanceLevel{}

	// 最近 20/60/120 日高点。它们是最直接的结构阻力。
	for _, item := range []struct {
		bars   int
		label  string
		weight float64
	}{
		{20, "20日高点", 1.4},
		{60, "60日高点", 1.6},
		{120, "120日高点", 1.8},
	} {
		start := maxInt(0, i-item.bars+1)
		high := math.Inf(-1)
		for j := start; j <= i; j++ {
			high = math.Max(high, f.High[j])
		}
		if high > price+minGap {
			levels = append(levels, resistanceLevel{price: high, weight: item.weight, label: item.label})
		}
	}

	// 摆动高点（左右各 3 根）。只保留最近 8 个，避免噪声淹没结构。
	k := 3
	pivots := []resistanceLevel{}
	for j := maxInt(k, i-120); j <= i-k; j++ {
		h := f.High[j]
		if !Valid(h) || h <= price+minGap {
			continue
		}
		isPivot := true
		for m := j - k; m <= j+k; m++ {
			if m != j && f.High[m] >= h {
				isPivot = false
				break
			}
		}
		if isPivot {
			pivots = append(pivots, resistanceLevel{
				price: h, weight: 1.2, label: "前高 " + DateText(f.Dates[j]),
			})
		}
	}
	if len(pivots) > 8 {
		pivots = pivots[len(pivots)-8:]
	}
	levels = append(levels, pivots...)

	// 上方均线。MA250 是最重要的牛熊分界。
	for _, item := range []struct {
		name   string
		weight float64
	}{
		{"MA20", 1.0}, {"MA60", 1.2}, {"MA120", 1.3}, {"MA250", 1.4},
	} {
		v := f.Last(item.name)
		if Valid(v) && v > price+minGap {
			levels = append(levels, resistanceLevel{price: v, weight: item.weight, label: item.name})
		}
	}

	// 最近一段主跌浪的斐波那契回撤；如果是上涨浪，则用扩展位。
	fibStart := maxInt(0, i-120)
	hiIdx, loIdx := fibStart, fibStart
	for j := fibStart; j <= i; j++ {
		if f.High[j] > f.High[hiIdx] {
			hiIdx = j
		}
		if f.Low[j] < f.Low[loIdx] {
			loIdx = j
		}
	}
	if Valid(f.High[hiIdx]) && Valid(f.Low[loIdx]) && f.High[hiIdx] > f.Low[loIdx] {
		hi, lo := f.High[hiIdx], f.Low[loIdx]
		if hiIdx < loIdx {
			for _, item := range []struct {
				r      float64
				weight float64
				label  string
			}{
				{0.382, 1.0, "38.2%回撤"},
				{0.5, 1.2, "50%回撤"},
				{0.618, 1.3, "61.8%回撤"},
				{0.786, 1.2, "78.6%回撤"},
			} {
				v := lo + item.r*(hi-lo)
				if v > price+minGap {
					levels = append(levels, resistanceLevel{price: v, weight: item.weight, label: item.label})
				}
			}
		} else {
			for _, item := range []struct {
				r      float64
				weight float64
				label  string
			}{
				{1.272, 1.0, "1.272扩展"},
				{1.618, 1.2, "1.618扩展"},
			} {
				v := lo + item.r*(hi-lo)
				if v > price+minGap {
					levels = append(levels, resistanceLevel{price: v, weight: item.weight, label: item.label})
				}
			}
		}
	}

	// 成交密集区：最近 120 日成交量最大的 3 个价格箱体。
	levels = append(levels, volumeProfileLevels(f, price, atr)...)

	// 最近 20 日箱体的 1:1 测量目标。
	boxStart := maxInt(0, i-19)
	boxHigh, boxLow := math.Inf(-1), math.Inf(1)
	for j := boxStart; j <= i; j++ {
		boxHigh = math.Max(boxHigh, f.High[j])
		boxLow = math.Min(boxLow, f.Low[j])
	}
	if boxHigh > boxLow && price >= boxHigh*0.97 {
		target := boxHigh + (boxHigh - boxLow)
		if target > price+minGap {
			levels = append(levels, resistanceLevel{price: target, weight: 1.5, label: "箱体测量"})
		}
	}

	// ATR 倍数，保证在结构位稀疏时也有可执行的参考。
	for _, item := range []struct {
		k      float64
		weight float64
		label  string
	}{
		{2, 0.6, "2×ATR"}, {3, 0.7, "3×ATR"}, {4, 0.8, "4×ATR"}, {5, 0.6, "5×ATR"},
	} {
		levels = append(levels, resistanceLevel{price: price + item.k*atr, weight: item.weight, label: item.label})
	}

	return levels
}

func volumeProfileLevels(f *Frame, price, atr float64) []resistanceLevel {
	n := f.Len()
	if n < 40 {
		return nil
	}
	start := maxInt(0, n-120)
	lo, hi := math.Inf(1), math.Inf(-1)
	for j := start; j < n; j++ {
		if Valid(f.Low[j]) {
			lo = math.Min(lo, f.Low[j])
		}
		if Valid(f.High[j]) {
			hi = math.Max(hi, f.High[j])
		}
	}
	if !Valid(lo) || !Valid(hi) || hi <= lo {
		return nil
	}
	const bins = 20
	width := (hi - lo) / float64(bins)
	if width <= 0 {
		return nil
	}
	vols := make([]float64, bins)
	for j := start; j < n; j++ {
		if !Valid(f.Close[j]) {
			continue
		}
		b := int((f.Close[j] - lo) / width)
		if b < 0 {
			b = 0
		}
		if b >= bins {
			b = bins - 1
		}
		vols[b] += math.Max(f.Volume[j], 0)
	}

	type node struct {
		idx int
		vol float64
	}
	nodes := make([]node, bins)
	for b := range vols {
		nodes[b] = node{idx: b, vol: vols[b]}
	}
	sort.Slice(nodes, func(a, b int) bool { return nodes[a].vol > nodes[b].vol })

	// 取成交量最大的几个箱体，并把相邻箱体合并成一个套牢区。
	selected := map[int]bool{}
	for _, nd := range nodes {
		if len(selected) >= 3 {
			break
		}
		selected[nd.idx] = true
	}
	type zone struct{ low, high int }
	zones := []zone{}
	for b := 0; b < bins; b++ {
		if !selected[b] {
			continue
		}
		if len(zones) > 0 && b == zones[len(zones)-1].high+1 {
			zones[len(zones)-1].high = b
			continue
		}
		zones = append(zones, zone{low: b, high: b})
	}
	if len(zones) > 2 {
		zones = zones[len(zones)-2:]
	}

	out := []resistanceLevel{}
	for _, z := range zones {
		zLow := lo + float64(z.low)*width
		zHigh := lo + float64(z.high+1)*width
		center := (zLow + zHigh) / 2
		label := fmt.Sprintf("成交密集区 %.2f–%.2f", zLow, zHigh)
		if zHigh > price+0.3*atr {
			out = append(out, resistanceLevel{price: zHigh, weight: 2.0, label: label})
		}
		if center > price+0.3*atr {
			out = append(out, resistanceLevel{price: center, weight: 1.2, label: label})
		}
	}
	return out
}

// clusterLevels 用密度峰值把相邻的结构位归并成“共振簇”。
// 先给每个价位计算窗口内的总权重，再按权重从高到低选出彼此间隔足够远的峰值。
func clusterLevels(levels []resistanceLevel, price, atr float64) []levelCluster {
	if len(levels) == 0 {
		return nil
	}
	window := 0.75 * atr
	minSep := 0.9 * atr
	if window <= 0 {
		window = price * 0.01
	}
	if minSep <= 0 {
		minSep = price * 0.012
	}

	filtered := make([]resistanceLevel, 0, len(levels))
	for _, lv := range levels {
		if Valid(lv.price) && lv.price > price+0.5*atr {
			filtered = append(filtered, lv)
		}
	}
	if len(filtered) == 0 {
		return nil
	}

	type scored struct {
		level resistanceLevel
		score float64
	}
	scoredLevels := make([]scored, 0, len(filtered))
	for _, lv := range filtered {
		score := 0.0
		for _, other := range filtered {
			if math.Abs(other.price-lv.price) <= window {
				score += other.weight
			}
		}
		scoredLevels = append(scoredLevels, scored{level: lv, score: score})
	}
	sort.SliceStable(scoredLevels, func(a, b int) bool {
		if math.Abs(scoredLevels[a].score-scoredLevels[b].score) > 1e-9 {
			return scoredLevels[a].score > scoredLevels[b].score
		}
		return scoredLevels[a].level.price < scoredLevels[b].level.price
	})

	peaks := []scored{}
	for _, item := range scoredLevels {
		ok := true
		for _, picked := range peaks {
			if math.Abs(item.level.price-picked.level.price) < minSep {
				ok = false
				break
			}
		}
		if ok {
			peaks = append(peaks, item)
		}
	}

	clusters := []levelCluster{}
	for _, peak := range peaks {
		c := levelCluster{
			price:   peak.level.price,
			low:     math.Inf(1),
			high:    math.Inf(-1),
			weights: map[string]float64{},
			prices:  map[string]float64{},
		}
		sumWeight := 0.0
		for _, lv := range filtered {
			if math.Abs(lv.price-peak.level.price) > window {
				continue
			}
			c.low = math.Min(c.low, lv.price)
			c.high = math.Max(c.high, lv.price)
			sumWeight += lv.weight
			if _, seen := c.weights[lv.label]; !seen {
				c.labels = append(c.labels, lv.label)
			}
			if lv.weight > c.weights[lv.label] {
				c.weights[lv.label] = lv.weight
				c.prices[lv.label] = lv.price
			}
		}
		if sumWeight <= 0 || !Valid(c.low) || !Valid(c.high) {
			continue
		}
		c.score = sumWeight + 0.5*float64(len(c.labels)-1)
		clusters = append(clusters, c)
	}
	sort.Slice(clusters, func(a, b int) bool { return clusters[a].price < clusters[b].price })

	// 峰值之间仍可能因窗口重叠而挤在一起，保留分数更高的一个。
	out := []levelCluster{}
	for _, c := range clusters {
		if len(out) > 0 && c.price-out[len(out)-1].price < minSep {
			if c.score > out[len(out)-1].score {
				out[len(out)-1] = c
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

func chooseTranches(clusters []levelCluster, price, atr float64) (levelCluster, levelCluster, levelCluster) {
	if len(clusters) == 0 {
		return syntheticCluster(price + 1.5*atr),
			syntheticCluster(price + 3*atr),
			syntheticCluster(price + 4.5*atr)
	}

	// T1：现价上方 0.8 ATR 之后的第一档阻力。
	t1Idx := -1
	for idx, c := range clusters {
		if c.price >= price+0.8*atr {
			t1Idx = idx
			break
		}
	}
	if t1Idx < 0 {
		t1Idx = len(clusters) - 1
	}
	t1 := clusters[t1Idx]
	// T1 取阻力簇的下沿附近，而不是密度峰值，先落袋为安。
	if t1.score > 0 && t1.price-t1.low > 0.1 {
		t1.price = math.Max(t1.low, t1.price-0.3*atr)
	}

	// T2：T1 之后共振分数最高的一档，作为主目标。
	t2Idx := -1
	bestScore := -1.0
	for idx := t1Idx + 1; idx < len(clusters); idx++ {
		c := clusters[idx]
		if c.price < t1.price+0.8*atr {
			continue
		}
		if c.score > bestScore {
			bestScore = c.score
			t2Idx = idx
		}
	}
	if t2Idx < 0 {
		t2Idx = minInt(len(clusters)-1, t1Idx+1)
	}
	t2 := clusters[t2Idx]

	// T3：主目标之后的最高一档，作为趋势单的延伸位；没有就按 2 ATR 外推。
	t3 := syntheticCluster(t2.price + 2*atr)
	for idx := t2Idx + 1; idx < len(clusters); idx++ {
		c := clusters[idx]
		if c.price < t2.price+0.8*atr {
			continue
		}
		if c.price > price+8*atr {
			continue
		}
		if c.score < 1.5 {
			continue
		}
		t3 = c
	}
	if t3.price <= t2.price+0.5*atr {
		t3 = syntheticCluster(t2.price + 2*atr)
	}

	// 极端情况下保证严格递增。
	if t1.price >= t2.price {
		t2 = syntheticCluster(t1.price + 2*atr)
	}
	if t3.price <= t2.price {
		t3 = syntheticCluster(t2.price + 2*atr)
	}
	return t1, t2, t3
}

func syntheticCluster(price float64) levelCluster {
	p := round2(price)
	return levelCluster{
		price: p, low: p, high: p, score: 0,
		labels:  []string{"ATR 测算"},
		weights: map[string]float64{"ATR 测算": 0.5},
		prices:  map[string]float64{"ATR 测算": p},
	}
}

func clusterBasis(c levelCluster, maxLabels int) string {
	if len(c.labels) == 0 {
		return "结构位"
	}
	labels := append([]string(nil), c.labels...)
	sort.SliceStable(labels, func(a, b int) bool {
		return c.weights[labels[a]] > c.weights[labels[b]]
	})
	if maxLabels > 0 && len(labels) > maxLabels {
		labels = labels[:maxLabels]
	}
	return strings.Join(labels, " + ")
}

// clusterBasisAt 只保留离目标价足够近的结构位，避免把簇上沿的阻力写进
// 下沿的止盈依据里。
func clusterBasisAt(c levelCluster, price, atr float64, maxLabels int) string {
	if len(c.labels) == 0 {
		return "结构位"
	}
	limit := 0.7 * atr
	if limit <= 0 {
		limit = price * 0.008
	}
	type item struct {
		label  string
		dist   float64
		weight float64
	}
	items := []item{}
	for _, label := range c.labels {
		p, ok := c.prices[label]
		if !ok {
			continue
		}
		dist := math.Abs(p - price)
		if dist <= limit {
			items = append(items, item{label: label, dist: dist, weight: c.weights[label]})
		}
	}
	if len(items) == 0 {
		return clusterBasis(c, maxLabels)
	}
	sort.SliceStable(items, func(a, b int) bool {
		if math.Abs(items[a].weight-items[b].weight) > 1e-9 {
			return items[a].weight > items[b].weight
		}
		return items[a].dist < items[b].dist
	})
	labels := make([]string, 0, len(items))
	for _, it := range items {
		labels = append(labels, it.label)
	}
	if maxLabels > 0 && len(labels) > maxLabels {
		labels = labels[:maxLabels]
	}
	return strings.Join(labels, " + ")
}

const shareLot = 100

type tranchePlan struct {
	label string
	qty   int
	pct   float64
}

// planTrancheQty 按 A 股 1 手 = 100 股拆分止盈档位。
// 100 股只有 1 手，拆 3 档没有意义；200 股拆 2 档；300 股以上才拆 3 档。
// 每档尽量为 100 股整数倍，零股并入最后一档一次性卖出。
func planTrancheQty(total int) []tranchePlan {
	if total <= 0 {
		return []tranchePlan{{label: "目标"}}
	}
	lots := total / shareLot
	odd := total % shareLot
	n := lots
	if n > 3 {
		n = 3
	}
	if n < 1 {
		n = 1
	}

	labels := []string{"T1", "T2", "T3"}
	weights := []float64{0.4, 0.4, 0.2}
	switch n {
	case 1:
		labels = []string{"目标"}
	case 2:
		labels = []string{"T1", "T2"}
		weights = []float64{0.5, 0.5}
	}

	out := make([]tranchePlan, n)
	if n == 1 {
		out[0] = tranchePlan{label: labels[0], qty: total, pct: 1}
		return out
	}

	// 先给每档 1 手，再把剩余整手按权重补给“缺口最大”的档位。
	base := make([]int, n)
	targets := make([]float64, n)
	for i := 0; i < n; i++ {
		base[i] = 1
		targets[i] = float64(lots) * weights[i]
	}
	remaining := lots - n
	for remaining > 0 {
		idx := 0
		best := targets[0] - float64(base[0])
		for i := 1; i < n; i++ {
			if d := targets[i] - float64(base[i]); d > best {
				best = d
				idx = i
			}
		}
		base[idx]++
		remaining--
	}

	used := 0
	for i := 0; i < n; i++ {
		qty := base[i] * shareLot
		if i == n-1 {
			qty += odd
		}
		out[i] = tranchePlan{label: labels[i], qty: qty}
		used += qty
	}
	if used != total {
		out[n-1].qty += total - used
	}
	for i := range out {
		if total > 0 {
			out[i].pct = float64(out[i].qty) / float64(total)
		}
	}
	return out
}

// trancheNote 解释为什么拆成这么多档，以及零股怎么处理。
func trancheNote(total, n int) string {
	if total <= 0 {
		return ""
	}
	lots := total / shareLot
	odd := total % shareLot
	switch n {
	case 1:
		if total < shareLot {
			return fmt.Sprintf("持仓 %d 股，不足 1 手；只能一次性卖出。", total)
		}
		return fmt.Sprintf("持仓 %d 股（%d 手），不足 2 手，无法有效分批；建议在目标价附近一次卖出。", total, lots)
	case 2:
		if odd > 0 {
			return fmt.Sprintf("持仓 %d 股（%d 手 + %d 股零股），拆 2 档；零股并入最后一档一起卖出。", total, lots, odd)
		}
		return fmt.Sprintf("持仓 %d 股（%d 手），拆 2 档，每档至少 1 手。", total, lots)
	default:
		if odd > 0 {
			return fmt.Sprintf("持仓 %d 股（%d 手 + %d 股零股），按 4:4:2 拆 3 档；零股并入最后一档一起卖出。", total, lots, odd)
		}
		return fmt.Sprintf("持仓 %d 股（%d 手），按 4:4:2 拆 3 档，每档为 100 股整数倍。", total, lots)
	}
}

func targetReason(a TargetAdvice, t1, t2, t3 levelCluster) string {
	parts := []string{
		fmt.Sprintf("主目标 %.2f 由 %s 共振", a.Primary, clusterBasisAt(t2, a.Primary, a.ATR, 4)),
	}
	switch len(a.Tranches) {
	case 0:
		// 没有持仓股数，只保留主目标。
	case 1:
		parts = append(parts, fmt.Sprintf(
			"持仓仅 1 手，无法有效分批；T1 %.2f、T3 %.2f 只作观察位",
			t1.price, t3.price))
	case 2:
		parts = append(parts, fmt.Sprintf("T1 %.2f 由 %s",
			a.Tranches[0].Price, clusterBasisAt(t1, a.Tranches[0].Price, a.ATR, 3)))
	default:
		parts = append(parts, fmt.Sprintf("T1 %.2f 由 %s",
			a.Tranches[0].Price, clusterBasisAt(t1, a.Tranches[0].Price, a.ATR, 3)))
		parts = append(parts, fmt.Sprintf("T3 %.2f 由 %s",
			t3.price, clusterBasisAt(t3, t3.price, a.ATR, 3)))
	}
	return strings.Join(parts, "；") + "。"
}

func targetWarning(a TargetAdvice, pos Position) string {
	warnings := []string{}
	first := TargetTranche{}
	if len(a.Tranches) > 0 {
		first = a.Tranches[0]
	}
	firstLabel := "T1"
	if first.Label != "" {
		firstLabel = first.Label
	}
	single := len(a.Tranches) <= 1
	switch {
	case a.RMultiple < 1.0:
		if single {
			warnings = append(warnings, fmt.Sprintf(
				"主目标只有 %.2fR，低于 1R：当前结构的上行空间小于风险。只有 1 档时不要为 2R 死等，到目标价附近就执行。",
				a.RMultiple))
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"主目标只有 %.2fR，低于 1R：当前结构的上行空间小于风险。优先在 %s 减仓并把止损移到成本，不要为 2R 死等。",
				a.RMultiple, firstLabel))
		}
	case a.RMultiple < 1.5:
		if single {
			warnings = append(warnings, fmt.Sprintf(
				"主目标约 %.2fR，风险收益比一般；到目标价附近执行，不要过度恋战。", a.RMultiple))
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"主目标约 %.2fR，风险收益比一般；建议 %s 成交后把止损上移。", a.RMultiple, firstLabel))
		}
	}
	if pos.Target > 0 && a.Resistance > 0 && pos.Target > a.Resistance*1.02 {
		warnings = append(warnings, fmt.Sprintf(
			"账本原目标 %.2f 高于主要阻力 %.2f，属于机械 2R，不建议继续作为止盈价。",
			pos.Target, a.Resistance))
	}
	if a.ATR > 0 && a.Resistance > 0 {
		distATR := (a.Resistance - a.Price) / a.ATR
		if distATR > 6 {
			warnings = append(warnings, fmt.Sprintf(
				"延伸目标 %.2f 距现价 %.1f 个 ATR，只在放量突破主目标后保留。",
				a.Resistance, distATR))
		}
	}
	if a.Price < a.Entry && first.Price > 0 {
		if first.Price < a.Entry {
			warnings = append(warnings, fmt.Sprintf(
				"现价 %.2f 和 %s %.2f 都低于成本 %.2f，当前是浮亏状态；%s 只是减亏离场，不是盈利止盈。先控制仓位，不要用加仓摊薄成本代替止损纪律。",
				a.Price, firstLabel, first.Price, a.Entry, firstLabel))
			warnings = append(warnings, fmt.Sprintf(
				"%s %.2f 成交后仍为亏损；它用于降低风险敞口，不应被当作“已经止盈”。",
				firstLabel, first.Price))
		} else if single {
			warnings = append(warnings, fmt.Sprintf(
				"现价 %.2f 低于成本 %.2f，当前是浮亏状态；但目标价已在成本之上，反弹到 %.2f 时一次性卖出，未到目标前守好止损。",
				a.Price, a.Entry, first.Price))
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"现价 %.2f 低于成本 %.2f，当前是浮亏状态；但 %s 已在成本之上，反弹到 %s 时优先减仓，并考虑把止损移到成本。",
				a.Price, a.Entry, firstLabel, firstLabel))
		}
	}
	return strings.Join(warnings, "\n")
}

// FormatTargetAdvice 把止盈建议写成可读文本。
func FormatTargetAdvice(a TargetAdvice) string {
	var b strings.Builder
	fmt.Fprintf(&b, "【止盈建议】%s(%s)\n", a.Name, a.Symbol)
	fmt.Fprintf(&b, "现价 %.2f（%s）  成本 %.2f  止损 %.2f\n", a.Price, a.AsOf, a.Entry, a.Stop)
	fmt.Fprintf(&b, "ATR14 %.2f  每股风险 %.2f  主目标 %.2f（区间 %.2f–%.2f）\n",
		a.ATR, a.Risk, a.Primary, a.Low, a.High)
	fmt.Fprintf(&b, "上行空间 %.1f%%  约 %.2fR\n", a.UpsidePct*100, a.RMultiple)
	fmt.Fprintf(&b, "止盈阶梯（%d 档）：\n", len(a.Tranches))
	for _, t := range a.Tranches {
		fmt.Fprintf(&b, "  %s %.2f（%.0f%%，%d股）：%s\n", t.Label, t.Price, t.Pct*100, t.Qty, t.Basis)
	}
	if a.TrancheNote != "" {
		b.WriteString("  " + a.TrancheNote + "\n")
	}
	if a.CurrentTarget > 0 {
		fmt.Fprintf(&b, "账本目标 %.2f\n", a.CurrentTarget)
	}
	if a.Warning != "" {
		b.WriteString("⚠️ " + a.Warning + "\n")
	}
	if len(a.Tranches) > 0 {
		switch len(a.Tranches) {
		case 1:
			fmt.Fprintf(&b, "止损管理：目标 %.2f 成交后清仓；未到目标前按止损 %.2f 执行。\n",
				a.Tranches[0].Price, a.Stop)
		case 2:
			t1 := a.Tranches[0].Price
			if a.Entry > 0 && t1 > a.Entry {
				fmt.Fprintf(&b, "止损管理：T1 成交后上移到成本 %.2f；T2 成交后清仓。\n", a.Entry)
			} else {
				fmt.Fprintf(&b, "止损管理：T1 %.2f 低于成本 %.2f，成交后仍不能保本；止损最多上移到 T1 下方约 1×ATR，T2 成交后清仓。\n", t1, a.Entry)
			}
		default:
			t1 := a.Tranches[0].Price
			if a.Entry > 0 && t1 > a.Entry {
				fmt.Fprintf(&b, "止损管理：T1 成交后上移到成本 %.2f；T2 成交后上移到 T1 %.2f 附近；T3 成交后清仓。\n", a.Entry, t1)
			} else {
				fmt.Fprintf(&b, "止损管理：T1 %.2f 低于成本 %.2f，成交后仍不能保本；止损最多上移到 T1 下方约 1×ATR，等价格重新站上成本后再谈保本。\n", t1, a.Entry)
			}
		}
	}
	b.WriteString("这是只读建议，不自动改账本；不构成投资建议。")
	return b.String()
}
