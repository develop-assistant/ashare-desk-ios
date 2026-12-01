package engine

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BacktestResult 回测结果。EquityCurve 与 BenchmarkCurve 都用 EquityPoint 表示。
type BacktestResult struct {
	StartCash       float64       `json:"start_cash"`
	FinalEquity     float64       `json:"final_equity"`
	MaxDrawdown     float64       `json:"max_drawdown"`
	Trades          []Trade       `json:"trades"`
	EquityCurve     []EquityPoint `json:"equity_curve"`
	BenchmarkCurve  []EquityPoint `json:"benchmark_curve"`
	BenchmarkReturn float64       `json:"benchmark_return"`
	Unfilled        []Unfilled    `json:"unfilled"`
}

// Unfilled 回测结束时仍未成交的挂单。
type Unfilled struct {
	Symbol   string  `json:"symbol"`
	Name     string  `json:"name"`
	Side     string  `json:"side"`
	Qty      int     `json:"qty"`
	RefPrice float64 `json:"ref_price"`
	Reason   string  `json:"reason"`
}

// Closed 已平仓交易。
func (r BacktestResult) Closed() []Trade {
	out := []Trade{}
	for _, t := range r.Trades {
		if t.Side == "SELL" && t.Pnl != nil {
			out = append(out, t)
		}
	}
	return out
}

// Wins 盈利笔数。
func (r BacktestResult) Wins() int {
	n := 0
	for _, t := range r.Closed() {
		if t.Pnl != nil && *t.Pnl > 0 {
			n++
		}
	}
	return n
}

// Losses 亏损笔数。
func (r BacktestResult) Losses() int {
	n := 0
	for _, t := range r.Closed() {
		if t.Pnl != nil && *t.Pnl <= 0 {
			n++
		}
	}
	return n
}

// TotalReturn 区间收益。
func (r BacktestResult) TotalReturn() float64 {
	if r.StartCash <= 0 {
		return 0
	}
	return r.FinalEquity/r.StartCash - 1
}

// Annualized 折合年化；样本不足返回 nil。
func (r BacktestResult) Annualized() *float64 {
	bars := len(r.EquityCurve)
	total := r.TotalReturn()
	if bars < 20 || total <= -1 {
		return nil
	}
	v := math.Pow(1+total, 250.0/float64(bars)) - 1
	return &v
}

// Sharpe 夏普比率。
func (r BacktestResult) Sharpe() *float64 {
	returns := equityReturns(r.EquityCurve)
	if len(returns) < 2 {
		return nil
	}
	mean, std := meanStd(returns)
	if std <= 0 {
		return nil
	}
	v := mean / std * math.Sqrt(250)
	return &v
}

// Calmar 年化收益 / 最大回撤。
func (r BacktestResult) Calmar() *float64 {
	ann := r.Annualized()
	if ann == nil || r.MaxDrawdown >= 0 {
		return nil
	}
	v := *ann / math.Abs(r.MaxDrawdown)
	return &v
}

func equityReturns(curve []EquityPoint) []float64 {
	out := []float64{}
	for i := 1; i < len(curve); i++ {
		prev := curve[i-1].Equity
		if prev > 0 {
			out = append(out, curve[i].Equity/prev-1)
		}
	}
	return out
}

func meanStd(values []float64) (float64, float64) {
	n := float64(len(values))
	if n == 0 {
		return 0, 0
	}
	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= n
	if len(values) < 2 {
		return mean, 0
	}
	sum := 0.0
	for _, v := range values {
		sum += (v - mean) * (v - mean)
	}
	return mean, math.Sqrt(sum / (n - 1))
}

func sliceFrame(f *Frame, end time.Time) *Frame {
	if f == nil {
		return nil
	}
	idx := -1
	for i, d := range f.Dates {
		if dateOnly(d).After(dateOnly(end)) {
			break
		}
		idx = i
	}
	if idx < 0 {
		return nil
	}
	out := &Frame{Symbol: f.Symbol, Ind: map[string][]float64{}}
	n := idx + 1
	out.Dates = append([]time.Time(nil), f.Dates[:n]...)
	out.Open = append([]float64(nil), f.Open[:n]...)
	out.High = append([]float64(nil), f.High[:n]...)
	out.Low = append([]float64(nil), f.Low[:n]...)
	out.Close = append([]float64(nil), f.Close[:n]...)
	out.Volume = append([]float64(nil), f.Volume[:n]...)
	out.Amount = append([]float64(nil), f.Amount[:n]...)
	for k, v := range f.Ind {
		if len(v) >= n {
			out.Ind[k] = append([]float64(nil), v[:n]...)
		}
	}
	return out
}

func barOn(f *Frame, day time.Time) (int, bool) {
	if f == nil {
		return 0, false
	}
	for i := f.Len() - 1; i >= 0; i-- {
		if dateOnly(f.Dates[i]).Equal(dateOnly(day)) {
			return i, true
		}
	}
	return 0, false
}

func prevCloseOn(f *Frame, day time.Time) (float64, bool) {
	if f == nil {
		return 0, false
	}
	for i := f.Len() - 1; i >= 0; i-- {
		if dateOnly(f.Dates[i]).Before(dateOnly(day)) {
			return f.Close[i], true
		}
	}
	return 0, false
}

func findBacktestPosition(positions []Position, symbol string) *Position {
	for i := range positions {
		if positions[i].Symbol == symbol {
			return &positions[i]
		}
	}
	return nil
}

func applySell(pos *Position, qty int, price, fee, stopAfter float64) (bool, float64) {
	basis := 0.0
	if pos.Qty > 0 {
		basis = pos.CostTotal * float64(qty) / float64(pos.Qty)
	}
	proceeds := price*float64(qty) - fee
	pnl := proceeds - basis
	pos.Qty -= qty
	pos.CostTotal -= basis
	if stopAfter > 0 {
		pos.HalfTaken = true
		pos.Stop = round2(math.Max(pos.Stop, stopAfter))
	}
	if pos.Qty <= 0 {
		return true, pnl
	}
	pos.AvgCost = pos.CostTotal / float64(pos.Qty)
	return false, pnl
}

func mergeOrders(existing, newOrders []Order) []Order {
	bySymbol := map[string]Order{}
	for _, o := range existing {
		bySymbol[o.Symbol] = o
	}
	for _, o := range newOrders {
		current, ok := bySymbol[o.Symbol]
		if !ok || o.Qty > current.Qty {
			bySymbol[o.Symbol] = o
		}
	}
	keys := make([]string, 0, len(bySymbol))
	for key := range bySymbol {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Order, 0, len(keys))
	for _, key := range keys {
		out = append(out, bySymbol[key])
	}
	return out
}

func fillOpen(day time.Time, frames map[string]*Frame, cash float64, positions []Position,
	trades []Trade, exits, entries []Order, s Settings) (float64, []Position, []Trade, []Order, []Order) {
	dayText := DateText(day)
	remainingExits := []Order{}
	for _, order := range exits {
		pos := findBacktestPosition(positions, order.Symbol)
		if pos == nil {
			continue
		}
		frame := frames[order.Symbol]
		if frame == nil {
			remainingExits = append(remainingExits, order)
			continue
		}
		idx, ok := barOn(frame, day)
		if !ok {
			remainingExits = append(remainingExits, order)
			continue
		}
		if pos.OpenedOn != "" {
			opened, ok := ParseDate(pos.OpenedOn)
			if ok && !dateOnly(opened).Before(dateOnly(day)) {
				remainingExits = append(remainingExits, order)
				continue
			}
		}
		prev, ok := prevCloseOn(frame, day)
		if !ok || prev <= 0 {
			remainingExits = append(remainingExits, order)
			continue
		}
		rawOpen := frame.Open[idx]
		limitDown := prev * (1 - LimitRate(order.Symbol, order.Name))
		if rawOpen <= 0 || rawOpen <= limitDown*1.001 {
			remainingExits = append(remainingExits, order)
			continue
		}
		qty := order.Qty
		if qty > pos.Qty {
			qty = pos.Qty
		}
		lot := LotSize(order.Symbol)
		if qty != pos.Qty {
			qty = int(qty/lot) * lot
		}
		if qty <= 0 || (qty < lot && qty != pos.Qty) {
			remainingExits = append(remainingExits, order)
			continue
		}
		price := Slipped("SELL", rawOpen, s)
		fee := TradingCost("SELL", price, qty, s)
		removed, pnl := applySell(pos, qty, price, fee, order.StopAfter)
		cash += price*float64(qty) - fee
		if removed {
			out := positions[:0]
			for _, p := range positions {
				if p.Symbol != pos.Symbol {
					out = append(out, p)
				}
			}
			positions = out
		}
		pnlVal := round2(pnl)
		trades = append(trades, Trade{
			ID: len(trades) + 1, TS: dayText, Symbol: order.Symbol, Name: order.Name,
			Side: "SELL", Price: round4(price), Qty: qty, Fee: round2(fee),
			Pnl: &pnlVal, Strategy: order.Strategy, Note: order.Reason,
		})
	}

	remainingEntries := []Order{}
	for _, order := range entries {
		if findBacktestPosition(positions, order.Symbol) != nil {
			continue
		}
		frame := frames[order.Symbol]
		if frame == nil {
			remainingEntries = append(remainingEntries, order)
			continue
		}
		idx, ok := barOn(frame, day)
		if !ok {
			remainingEntries = append(remainingEntries, order)
			continue
		}
		prev, ok := prevCloseOn(frame, day)
		if !ok || prev <= 0 || order.RefPrice <= 0 {
			remainingEntries = append(remainingEntries, order)
			continue
		}
		rawOpen := frame.Open[idx]
		if rawOpen <= 0 {
			continue
		}
		if math.Abs(rawOpen/order.RefPrice-1) > s.MaxGap {
			continue
		}
		limitUp := prev * (1 + LimitRate(order.Symbol, order.Name))
		if rawOpen >= limitUp*0.999 {
			continue
		}
		price := Slipped("BUY", rawOpen, s)
		lot := LotSize(order.Symbol)
		affordable := int(((cash-s.MinCommission)/price)/float64(lot)) * lot
		qty := order.Qty
		if affordable < qty {
			qty = affordable
		}
		qty = int(qty/lot) * lot
		if qty < lot {
			continue
		}
		fee := TradingCost("BUY", price, qty, s)
		if price*float64(qty)+fee > cash {
			continue
		}
		cash -= price*float64(qty) + fee
		positions = append(positions, Position{
			Symbol: order.Symbol, Name: order.Name, Sector: order.Sector, Qty: qty,
			AvgCost: (price*float64(qty) + fee) / float64(qty), Stop: order.Stop,
			Target: order.Target, Strategy: order.Strategy, OpenedOn: dayText,
			EntryPrice: round4(price), CostTotal: price*float64(qty) + fee, LastPrice: price,
		})
		trades = append(trades, Trade{
			ID: len(trades) + 1, TS: dayText, Symbol: order.Symbol, Name: order.Name,
			Side: "BUY", Price: round4(price), Qty: qty, Fee: round2(fee),
			Pnl: nil, Strategy: order.Strategy, Note: order.Reason,
		})
	}
	return cash, positions, trades, remainingExits, remainingEntries
}

// Simulate 回测：信号用当天收盘，成交在下一交易日开盘，先卖后买。
func Simulate(frames map[string]*Frame, index *Frame, s Settings, start, end string) BacktestResult {
	prepared := map[string]*Frame{}
	dateSet := map[string]time.Time{}
	for symbol, frame := range frames {
		if frame == nil || frame.Len() == 0 {
			continue
		}
		ready := frame
		if len(frame.Col("MA60")) != frame.Len() {
			ready = addIndicators(frame)
		}
		prepared[symbol] = ready
		for _, d := range ready.Dates {
			dateSet[DateText(d)] = dateOnly(d)
		}
	}
	var indexReady *Frame
	if index != nil && index.Len() > 0 {
		indexReady = index
		if len(index.Col("MA60")) != index.Len() {
			indexReady = addIndicators(index)
		}
		for _, d := range indexReady.Dates {
			dateSet[DateText(d)] = dateOnly(d)
		}
	}
	dates := make([]time.Time, 0, len(dateSet))
	for _, d := range dateSet {
		dates = append(dates, d)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	if start != "" {
		if cut, ok := ParseDate(start); ok {
			filtered := dates[:0]
			for _, d := range dates {
				if !d.Before(dateOnly(cut)) {
					filtered = append(filtered, d)
				}
			}
			dates = filtered
		}
	}
	if end != "" {
		if cut, ok := ParseDate(end); ok {
			filtered := dates[:0]
			for _, d := range dates {
				if !d.After(dateOnly(cut)) {
					filtered = append(filtered, d)
				}
			}
			dates = filtered
		}
	}
	cash := s.Capital
	positions := []Position{}
	trades := []Trade{}
	curve := []EquityPoint{}
	pendingExits := []Order{}
	pendingEntries := []Order{}
	account := Account{Cash: cash, PeakEquity: cash, LastEquity: cash}
	maxDD := 0.0

	for i, ts := range dates {
		if i >= 1 && (len(pendingExits) > 0 || len(pendingEntries) > 0) {
			cash, positions, trades, pendingExits, pendingEntries = fillOpen(ts, prepared, cash, positions, trades, pendingExits, pendingEntries, s)
		}
		view := map[string]*Frame{}
		for symbol, frame := range prepared {
			if cut := sliceFrame(frame, ts); cut != nil && cut.Len() > 0 {
				view[symbol] = cut
			}
		}
		account.Cash = cash
		equity := cash
		for j := range positions {
			if f := prepared[positions[j].Symbol]; f != nil {
				if idx, ok := barOn(f, ts); ok {
					positions[j].LastPrice = f.Close[idx]
				}
			}
			price := positions[j].LastPrice
			if price <= 0 {
				price = positions[j].EntryPrice
			}
			equity += price * float64(positions[j].Qty)
		}
		previous := account.LastEquity
		if previous <= 0 {
			previous = equity
		}
		account.DayPnlPct = 0
		if previous > 0 {
			account.DayPnlPct = (equity - previous) / previous
		}
		account.LossStreak = LossStreak(trades)
		account.PeakEquity = math.Max(account.PeakEquity, equity)
		drawdown := 0.0
		if account.PeakEquity > 0 {
			drawdown = equity/account.PeakEquity - 1
		}
		if drawdown < maxDD {
			maxDD = drawdown
		}
		curve = append(curve, EquityPoint{
			Date: DateText(ts), Equity: round2(equity), Cash: round2(cash),
			Peak: round2(account.PeakEquity), Drawdown: round4(drawdown),
		})
		account.LastEquity = equity
		if i < s.Warmup || i >= len(dates)-1 {
			continue
		}
		indexView := sliceFrame(indexReady, ts)
		result := Decide(DecideArgs{
			Frames: view, Index: indexView, Positions: positions, Account: account,
			Settings: s, Watchlist: watchlistFromFrames(prepared), Trades: trades,
			PendingBuy: symbolSetFromOrders(pendingEntries), External: NoExternal(),
		})
		positions = result.Positions
		account = result.Account
		pendingExits = mergeOrders(pendingExits, result.Plan.Exits)
		pendingEntries = mergeOrders(pendingEntries, result.Plan.Entries)
		cash = account.Cash
	}
	finalEquity := cash
	if len(curve) > 0 {
		finalEquity = curve[len(curve)-1].Equity
	}
	benchmarkReturn, benchmarkCurve := benchmarkCurve(indexReady, dates, s.Capital)
	unfilled := []Unfilled{}
	for _, order := range append(append([]Order{}, pendingExits...), pendingEntries...) {
		unfilled = append(unfilled, Unfilled{
			Symbol: order.Symbol, Name: order.Name, Side: order.Side, Qty: order.Qty,
			RefPrice: order.RefPrice, Reason: order.Reason,
		})
	}
	return BacktestResult{
		StartCash: s.Capital, FinalEquity: finalEquity, MaxDrawdown: maxDD,
		Trades: trades, EquityCurve: curve, BenchmarkCurve: benchmarkCurve,
		BenchmarkReturn: benchmarkReturn, Unfilled: unfilled,
	}
}

func watchlistFromFrames(frames map[string]*Frame) []Watch {
	out := []Watch{}
	for symbol := range frames {
		out = append(out, Watch{Symbol: symbol, Name: symbol, Exchange: InferExchange(symbol), Sector: "其他"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

func symbolSetFromOrders(orders []Order) map[string]bool {
	out := map[string]bool{}
	for _, order := range orders {
		out[order.Symbol] = true
	}
	return out
}

func benchmarkCurve(index *Frame, dates []time.Time, startCash float64) (float64, []EquityPoint) {
	curve := []EquityPoint{}
	last := 0.0
	first := 0.0
	for _, ts := range dates {
		if index != nil {
			if idx, ok := barOn(index, ts); ok {
				last = index.Close[idx]
			}
		}
		if last <= 0 {
			continue
		}
		if first <= 0 {
			first = last
		}
		value := startCash
		if first > 0 {
			value = startCash * last / first
		}
		curve = append(curve, EquityPoint{Date: DateText(ts), Equity: round2(value)})
	}
	ret := 0.0
	if first > 0 && last > 0 {
		ret = last/first - 1
	}
	return ret, curve
}

// BacktestStrategyRow 回测分策略统计。
type BacktestStrategyRow struct {
	Strategy     string  `json:"strategy"`
	Name         string  `json:"name"`
	Count        int     `json:"count"`
	WinRate      float64 `json:"win_rate"`
	PnL          float64 `json:"pnl"`
	Avg          float64 `json:"avg"`
	ProfitFactor float64 `json:"profit_factor"`
}

// BacktestStrategyStats 按策略汇总已平仓交易。
func BacktestStrategyStats(trades []Trade) []BacktestStrategyRow {
	groups := map[string][]float64{}
	for _, item := range trades {
		if item.Side != "SELL" || item.Pnl == nil {
			continue
		}
		key := item.Strategy
		if key == "" {
			key = "unknown"
		}
		groups[key] = append(groups[key], *item.Pnl)
	}
	rows := []BacktestStrategyRow{}
	for key, pnls := range groups {
		wins, losses, total := 0.0, 0.0, 0.0
		winsCount := 0
		for _, v := range pnls {
			total += v
			if v > 0 {
				wins += v
				winsCount++
			} else {
				losses += math.Abs(v)
			}
		}
		winRate := 0.0
		if len(pnls) > 0 {
			winRate = float64(winsCount) / float64(len(pnls))
		}
		factor := math.Inf(1)
		if losses > 0 {
			factor = wins / losses
		} else if wins == 0 {
			factor = 0
		}
		avg := 0.0
		if len(pnls) > 0 {
			avg = total / float64(len(pnls))
		}
		rows = append(rows, BacktestStrategyRow{
			Strategy: key, Name: StrategyLabel(key), Count: len(pnls), WinRate: winRate,
			PnL: round2(total), Avg: round2(avg), ProfitFactor: factor,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].PnL > rows[j].PnL })
	return rows
}

// RollingRow 滚动窗口统计。
type RollingRow struct {
	Start       string  `json:"start"`
	End         string  `json:"end"`
	Return      float64 `json:"return"`
	MaxDrawdown float64 `json:"max_drawdown"`
	Trades      int     `json:"trades"`
}

// Rolling 把权益曲线分成四段，观察不同行情阶段。
func (r BacktestResult) Rolling() []RollingRow {
	windows := 4
	if len(r.EquityCurve) < windows*2 {
		return nil
	}
	size := len(r.EquityCurve) / windows
	rows := []RollingRow{}
	for i := 0; i < windows; i++ {
		start := i * size
		end := len(r.EquityCurve)
		if i < windows-1 {
			end = (i + 1) * size
		}
		chunk := r.EquityCurve[start:end]
		if len(chunk) < 2 {
			continue
		}
		first, last := chunk[0].Equity, chunk[len(chunk)-1].Equity
		peak, maxDD := first, 0.0
		for _, item := range chunk {
			peak = math.Max(peak, item.Equity)
			if peak > 0 {
				maxDD = math.Min(maxDD, item.Equity/peak-1)
			}
		}
		startDate, endDate := chunk[0].Date, chunk[len(chunk)-1].Date
		closed := 0
		for _, item := range r.Trades {
			if item.Side == "SELL" && item.Pnl != nil && startDate <= item.TS && item.TS <= endDate {
				closed++
			}
		}
		ret := 0.0
		if first > 0 {
			ret = last/first - 1
		}
		rows = append(rows, RollingRow{Start: startDate, End: endDate, Return: ret, MaxDrawdown: maxDD, Trades: closed})
	}
	return rows
}

// BootstrapInterval 对均值做 bootstrap，返回 5%/95% 区间。固定随机种子。
func BootstrapInterval(values []float64) (float64, float64, bool) {
	if len(values) == 0 {
		return 0, 0, false
	}
	const nBoot = 2000
	rng := rand.New(rand.NewSource(17))
	means := make([]float64, nBoot)
	for i := 0; i < nBoot; i++ {
		sum := 0.0
		for j := 0; j < len(values); j++ {
			sum += values[rng.Intn(len(values))]
		}
		means[i] = sum / float64(len(values))
	}
	sort.Float64s(means)
	low := means[int(float64(nBoot)*0.05)]
	high := means[int(float64(nBoot)*0.95)]
	return low, high, true
}

// BacktestBootstrap 返回平均盈亏与胜率的置信区间，供界面展示。
func (r BacktestResult) BacktestBootstrap() (meanLow, meanHigh, winLow, winHigh float64, ok bool) {
	closed := r.Closed()
	if len(closed) < 2 {
		return 0, 0, 0, 0, false
	}
	values := make([]float64, 0, len(closed))
	wins := make([]float64, 0, len(closed))
	for _, t := range closed {
		if t.Pnl == nil {
			continue
		}
		values = append(values, *t.Pnl)
		if *t.Pnl > 0 {
			wins = append(wins, 1)
		} else {
			wins = append(wins, 0)
		}
	}
	meanLow, meanHigh, _ = BootstrapInterval(values)
	winLow, winHigh, ok = BootstrapInterval(wins)
	return
}

// LoadUniverseCSV 读取 symbol,name,exchange,sector 股票池。iOS 版主要用于回测历史池。
func LoadUniverseCSV(path string) ([]Watch, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := splitLines(string(raw))
	if len(lines) < 2 {
		return nil, fmt.Errorf("股票池文件没有可用代码：%s", path)
	}
	header := splitCSVLine(lines[0])
	index := map[string]int{}
	for i, h := range header {
		index[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
	}
	get := func(cols []string, names ...string) string {
		for _, name := range names {
			if i, ok := index[name]; ok && i < len(cols) {
				return strings.TrimSpace(cols[i])
			}
		}
		return ""
	}
	out := []Watch{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := splitCSVLine(line)
		symbol := get(cols, "symbol", "代码")
		if symbol == "" {
			continue
		}
		if digits, ok := NormalizeSymbol(symbol); ok {
			symbol = digits
		}
		if len(symbol) < 6 && isDigits(symbol) {
			if v, err := strconv.Atoi(symbol); err == nil {
				symbol = fmt.Sprintf("%06d", v)
			}
		}
		name := get(cols, "name", "名称")
		if name == "" {
			name = symbol
		}
		exchange := strings.ToLower(get(cols, "exchange"))
		if exchange == "" {
			exchange = InferExchange(symbol)
		}
		sector := get(cols, "sector", "板块")
		if sector == "" {
			sector = "其他"
		}
		out = append(out, Watch{Symbol: symbol, Name: name, Exchange: exchange, Sector: sector})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("股票池文件没有可用代码：%s", path)
	}
	return out, nil
}

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Split(text, "\n")
}

func splitCSVLine(line string) []string {
	// 股票池字段不含逗号；足够覆盖本项目 CSV。
	return strings.Split(line, ",")
}
