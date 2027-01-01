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
	OOS             *OOSReport    `json:"oos,omitempty"`
	UpCapture       *float64      `json:"up_capture"`
	DownCapture     *float64      `json:"down_capture"`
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
		if !CanSellOn(*pos, dayText) {
			remainingExits = append(remainingExits, order)
			continue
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
		if qty != pos.Qty {
			qty = RoundLot(order.Symbol, float64(qty))
		}
		if !ValidSellQty(order.Symbol, pos.Qty, qty) {
			remainingExits = append(remainingExits, order)
			continue
		}
		price := Slipped("SELL", rawOpen, s)
		fee := TradingCostAt("SELL", order.Symbol, price, qty, s, day)
		meta := exitMetaForPosition(*pos, frame, dayText, order.ExitKind, order.Reason)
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
			ExitKind: meta.ExitKind, ExitReason: meta.ExitReason, EntryPrice: meta.EntryPrice,
			ExitATR: meta.ExitATR, HoldHigh: meta.HoldHigh, HeldDays: meta.HeldDays,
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
		affordable := RoundLot(order.Symbol, (cash-s.MinCommission)/price)
		qty := order.Qty
		if affordable < qty {
			qty = affordable
		}
		qty = RoundLot(order.Symbol, float64(qty))
		if qty < lot {
			continue
		}
		fee := TradingCostAt("BUY", order.Symbol, price, qty, s, day)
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
	return simulate(frames, index, nil, s, start, end, true)
}

// SimulateWithWatchlist 使用指定自选池的真实板块与名称进行回测，避免全标的挤入同一默认板块。
func SimulateWithWatchlist(frames map[string]*Frame, index *Frame, watchlist []Watch, s Settings, start, end string) BacktestResult {
	return simulate(frames, index, watchlist, s, start, end, true)
}

// simulate 是回测内核。skipWarmup=false 时保留完整历史指标，只从 start 之后
// 开始评估，用于样本外区间验证。
func simulate(frames map[string]*Frame, index *Frame, watchlist []Watch, s Settings, start, end string, skipWarmup bool) BacktestResult {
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

	backtestWatchlist := watchlistFromFrames(prepared, watchlist)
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
		if (skipWarmup && i < s.Warmup) || i >= len(dates)-1 {
			continue
		}
		indexView := sliceFrame(indexReady, ts)
		result := Decide(DecideArgs{
			Frames: view, Index: indexView, Positions: positions, Account: account,
			Settings: s, Watchlist: backtestWatchlist, Trades: trades,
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
	upCapture, downCapture := captureRatios(curve, benchmarkCurve)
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
		UpCapture: upCapture, DownCapture: downCapture,
	}
}

// captureRatios 计算相对基准的上涨/下跌捕获率。分母不足时返回 nil。
func captureRatios(equity, benchmark []EquityPoint) (*float64, *float64) {
	if len(equity) < 2 || len(benchmark) < 2 {
		return nil, nil
	}
	eqByDate := map[string]float64{}
	for _, p := range equity {
		if p.Equity > 0 {
			eqByDate[p.Date] = p.Equity
		}
	}
	bmByDate := map[string]float64{}
	for _, p := range benchmark {
		if p.Equity > 0 {
			bmByDate[p.Date] = p.Equity
		}
	}
	dates := []string{}
	for d := range eqByDate {
		if _, ok := bmByDate[d]; ok {
			dates = append(dates, d)
		}
	}
	if len(dates) < 3 {
		return nil, nil
	}
	sort.Strings(dates)
	upStrategy, upBenchmark := 0.0, 0.0
	downStrategy, downBenchmark := 0.0, 0.0
	for i := 1; i < len(dates); i++ {
		prevD, curD := dates[i-1], dates[i]
		sr := eqByDate[curD]/eqByDate[prevD] - 1
		br := bmByDate[curD]/bmByDate[prevD] - 1
		if br > 0 {
			upStrategy += sr
			upBenchmark += br
		} else if br < 0 {
			downStrategy += sr
			downBenchmark += br
		}
	}
	var up, down *float64
	if upBenchmark > 0 {
		v := upStrategy / upBenchmark
		up = &v
	}
	if downBenchmark < 0 {
		v := math.Abs(downStrategy) / math.Abs(downBenchmark)
		down = &v
	}
	return up, down
}

// BacktestWindow 样本内/样本外区间的摘要。
type BacktestWindow struct {
	Label           string   `json:"label"`
	Start           string   `json:"start"`
	End             string   `json:"end"`
	StartCash       float64  `json:"start_cash"`
	FinalEquity     float64  `json:"final_equity"`
	Return          float64  `json:"return"`
	Annualized      *float64 `json:"annualized"`
	MaxDrawdown     float64  `json:"max_drawdown"`
	Sharpe          *float64 `json:"sharpe"`
	Calmar          *float64 `json:"calmar"`
	Trades          int      `json:"trades"`
	WinRate         float64  `json:"win_rate"`
	ProfitFactor    *float64 `json:"profit_factor"`
	BenchmarkReturn float64  `json:"benchmark_return"`
}

// OOSReport 样本外验证。先用前一段做样本内，再用后一段独立回放同一套规则。
type OOSReport struct {
	SplitDate   string         `json:"split_date"`
	InSample    BacktestWindow `json:"in_sample"`
	OutOfSample BacktestWindow `json:"out_of_sample"`
	Efficiency  float64        `json:"efficiency"`
	Degraded    bool           `json:"degraded"`
	Note        string         `json:"note"`
}

// SimulateOOS 把回测区间按 ratio 切成样本内/样本外，分别独立回放。
//
// 策略参数没有拟合，所以这里的“样本外”主要验证规则在不同行情阶段的稳定性，
// 不是机器学习意义上的训练/测试。OOS 区间保留指标历史，只从切分日之后评估。
func SimulateOOS(frames map[string]*Frame, index *Frame, s Settings, start, end string, ratio float64) *OOSReport {
	return SimulateOOSWithWatchlist(frames, index, nil, s, start, end, ratio)
}

// SimulateOOSWithWatchlist 使用指定自选池的真实板块与名称做样本外验证。
func SimulateOOSWithWatchlist(frames map[string]*Frame, index *Frame, watchlist []Watch, s Settings, start, end string, ratio float64) *OOSReport {
	if ratio <= 0.1 || ratio >= 0.9 {
		ratio = 0.7
	}
	dates := backtestDates(frames, index, start, end)
	if len(dates) < 60 {
		return nil
	}
	split := int(float64(len(dates)) * ratio)
	if split < 20 {
		split = 20
	}
	if split > len(dates)-20 {
		split = len(dates) - 20
	}
	if split <= 0 || split >= len(dates) {
		return nil
	}
	isStart := DateText(dates[0])
	if start != "" {
		isStart = start
	}
	oosEnd := DateText(dates[len(dates)-1])
	if end != "" {
		oosEnd = end
	}
	splitDate := DateText(dates[split])
	isEnd := DateText(dates[split-1])

	is := simulate(frames, index, watchlist, s, isStart, isEnd, true)
	oos := simulate(frames, index, watchlist, s, splitDate, oosEnd, false)
	report := &OOSReport{
		SplitDate:   splitDate,
		InSample:    windowFromResult("样本内", isStart, isEnd, is),
		OutOfSample: windowFromResult("样本外", splitDate, oosEnd, oos),
	}
	if report.InSample.Return > 0.01 {
		report.Efficiency = round2(report.OutOfSample.Return / report.InSample.Return)
	}
	report.Degraded = oos.TotalReturn() < -0.05 ||
		(report.InSample.Return > 0.05 && report.OutOfSample.Return < 0.2*report.InSample.Return) ||
		(report.OutOfSample.Sharpe != nil && *report.OutOfSample.Sharpe < 0)
	switch {
	case report.OutOfSample.Trades < 3:
		report.Note = "样本外平仓不足 3 笔，结论只能参考；继续积累样本。"
	case report.Degraded:
		report.Note = "样本外明显走弱，先按冷却处理，不要因为样本内好看就放大仓位。"
	default:
		report.Note = "样本外没有明显退化；仍然只看纪律，不把历史当成未来收益。"
	}
	return report
}

func windowFromResult(label, start, end string, r BacktestResult) BacktestWindow {
	closed := r.Closed()
	winRate := 0.0
	wins, losses := 0.0, 0.0
	for _, t := range closed {
		if t.Pnl == nil {
			continue
		}
		if *t.Pnl > 0 {
			wins += *t.Pnl
		} else {
			losses += math.Abs(*t.Pnl)
		}
	}
	if len(closed) > 0 {
		winRate = float64(r.Wins()) / float64(len(closed))
	}
	var profitFactor *float64
	if losses > 0 {
		v := wins / losses
		profitFactor = &v
	} else if len(closed) > 0 && wins == 0 {
		zero := 0.0
		profitFactor = &zero
	}
	return BacktestWindow{
		Label: label, Start: start, End: end, StartCash: r.StartCash,
		FinalEquity: r.FinalEquity, Return: r.TotalReturn(), Annualized: r.Annualized(),
		MaxDrawdown: r.MaxDrawdown, Sharpe: r.Sharpe(), Calmar: r.Calmar(),
		Trades: len(closed), WinRate: winRate, ProfitFactor: profitFactor,
		BenchmarkReturn: r.BenchmarkReturn,
	}
}

func backtestDates(frames map[string]*Frame, index *Frame, start, end string) []time.Time {
	dateSet := map[string]time.Time{}
	add := func(f *Frame) {
		if f == nil {
			return
		}
		for _, d := range f.Dates {
			dateSet[DateText(d)] = dateOnly(d)
		}
	}
	for _, frame := range frames {
		add(frame)
	}
	add(index)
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
	return dates
}

func watchlistFromFrames(frames map[string]*Frame, watchlist []Watch) []Watch {
	meta := map[string]Watch{}
	for _, w := range DefaultScreenUniverse {
		meta[w.Symbol] = w
	}
	for _, w := range DefaultWatchlist {
		meta[w.Symbol] = w
	}
	for _, w := range watchlist {
		if w.Symbol == "" {
			continue
		}
		base := meta[w.Symbol]
		base.Symbol = w.Symbol
		if v := strings.TrimSpace(w.Name); v != "" {
			base.Name = v
		}
		if v := strings.TrimSpace(w.Exchange); v != "" {
			base.Exchange = v
		}
		if v := strings.TrimSpace(w.Sector); v != "" {
			base.Sector = v
		}
		meta[w.Symbol] = base
	}
	out := []Watch{}
	for symbol := range frames {
		w, ok := meta[symbol]
		if !ok {
			w = Watch{Symbol: symbol, Name: symbol, Exchange: InferExchange(symbol), Sector: "未分类-" + symbol}
		} else {
			if w.Name == "" {
				w.Name = symbol
			}
			if w.Exchange == "" {
				w.Exchange = InferExchange(symbol)
			}
			if w.Sector == "" {
				w.Sector = "未分类-" + symbol
			}
		}
		out = append(out, w)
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
