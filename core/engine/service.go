package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// Desk 是 iOS App 的单实例门面：设置、账本、自选池和所有操作都从这里进入。
type Desk struct {
	mu        sync.Mutex
	settings  Settings
	store     *Store
	watchlist []Watch
}

// NewDesk 打开数据目录，读取设置和账本，并确保默认自选池只灌入一次。
func NewDesk(dir string) (*Desk, error) {
	settings, err := LoadSettings(dir)
	if err != nil {
		return nil, err
	}
	store, err := OpenStore(dir)
	if err != nil {
		return nil, err
	}
	watchlist := store.EnsureWatchlist(DefaultWatchlist)
	return &Desk{settings: settings, store: store, watchlist: watchlist}, nil
}

// Settings 返回当前设置副本。
func (d *Desk) Settings() Settings {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.settings
}

// enrichWatch 给自选副本补上由代码/名称推导出的交易制度与 ETF 风险分类。
// 不在账本里持久化这些派生字段，规则变化后重新计算即可。
func enrichWatch(w Watch) Watch {
	inst := InstrumentFor(w.Symbol, w.Name)
	w.T0 = inst.T0
	w.RiskClass = inst.RiskClass
	return w
}

func enrichWatchlist(list []Watch) []Watch {
	out := make([]Watch, len(list))
	for i, w := range list {
		out[i] = enrichWatch(w)
	}
	return out
}

// Watchlist 返回当前自选池副本（带 T+0/T+1 与风险分类）。
func (d *Desk) Watchlist() []Watch {
	d.mu.Lock()
	defer d.mu.Unlock()
	return enrichWatchlist(d.watchlist)
}

// Store 返回账本。调用方应通过 Desk 方法进行写入。
func (d *Desk) Store() *Store { return d.store }

func (d *Desk) refreshWatchlist() {
	d.watchlist = append([]Watch(nil), d.store.Watchlist()...)
}

// ApplySettingsJSON 只更新 JSON 中出现的字段，避免 Swift 表单漏字段时把设置清空。
func (d *Desk) ApplySettingsJSON(patch string) (Settings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current := d.settings
	if stringsTrim(patch) != "" {
		if err := json.Unmarshal([]byte(patch), &current); err != nil {
			return current, err
		}
	}
	current.DataDir = d.settings.DataDir
	current.normalize()
	if err := SaveSettings(current); err != nil {
		return current, err
	}
	d.settings = current
	return current, nil
}

func stringsTrim(v string) string {
	for len(v) > 0 && (v[0] == ' ' || v[0] == '\n' || v[0] == '\t' || v[0] == '\r') {
		v = v[1:]
	}
	for len(v) > 0 {
		c := v[len(v)-1]
		if c != ' ' && c != '\n' && c != '\t' && c != '\r' {
			break
		}
		v = v[:len(v)-1]
	}
	return v
}

// ReloadWatchlist 在自选池增删后同步内存副本。
func (d *Desk) ReloadWatchlist() []Watch {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refreshWatchlist()
	return append([]Watch(nil), d.watchlist...)
}

// ScanOptions 控制一次扫描。
type ScanOptions struct {
	Refresh   bool
	Symbols   []string
	AutoPaper bool
	UseEvents bool
	Explain   bool
	Mock      bool
}

// Scan 生成次日计划并落盘。不会向券商发任何委托。
func (d *Desk) Scan(opts ScanOptions) (Plan, string, error) {
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()

	bars := maxInt(260, s.Warmup+120)
	symbolSet := map[string]bool{}
	for _, symbol := range opts.Symbols {
		symbolSet[symbol] = true
	}
	var symbols map[string]bool
	if len(symbolSet) > 0 {
		symbols = symbolSet
	}
	frames, index, errors := LoadMarket(s, watchlist, symbols, bars, opts.Refresh, s.ScreenWorkers)
	if index == nil {
		return Plan{}, "", fmt.Errorf("沪深300没有取到，今天不做计划")
	}
	if len(frames) == 0 {
		return Plan{}, "", fmt.Errorf("自选池没有可用行情")
	}

	paperLogs := []string{}
	if opts.AutoPaper {
		paperLogs = FillPendingOrders(d.store, frames, s)
	}
	asof := AsOfDate(frames, index)
	pending := []PendingOrder{}
	pendingBuy := map[string]bool{}
	if opts.AutoPaper {
		pending = d.store.PendingOrders()
		for _, item := range pending {
			// 同一行情日的挂单会在本次扫描末尾被 QueuePlanOrders 替换，不能拦截自身重复生成计划。
			if item.Side == "BUY" && item.PlanAsof != asof {
				pendingBuy[item.Symbol] = true
			}
		}
	}
	positions := d.store.Positions()
	account := d.store.Account(s.Capital)
	trades := d.store.TradesAscending(500)
	trades = enrichTradeExitMeta(trades, d.store.AllPlans())
	account.LossStreak = LossStreak(trades)
	asofGuess := Now().Format("2006-01-02")
	if previous, ok := d.store.PreviousEquity(asof); ok && previous > 0 {
		equityNow := MarkEquity(account.Cash, positions, frames)
		account.DayPnlPct = (equityNow - previous) / previous
	}
	external := NoExternal()
	if !opts.Mock {
		external = LoadOverseas()
	}
	events := map[string][]EventRisk{}
	eventNote := ""
	useEvents := opts.UseEvents || s.UseNews || s.AutoEvents
	if useEvents && !opts.Mock {
		events, eventNote = LoadEventRisks(keysOfFrames(frames), s)
	}
	names := map[string]string{}
	for _, item := range watchlist {
		names[item.Symbol] = item.Name
	}
	quality, qualityNotes := QualitySummary(frames, names, asofGuess, s.StaleDays)
	result := Decide(DecideArgs{
		Frames: frames, Index: index, Positions: positions, Account: account,
		Settings: s, Watchlist: watchlist, Trades: trades, PendingBuy: pendingBuy,
		Quality: quality, Events: events, External: external, IncludeEventNotes: true,
	})
	plan := result.Plan
	for _, item := range errors {
		plan.Blocked = append(plan.Blocked, item)
	}
	if len(qualityNotes) > 0 {
		plan.Notes = append(plan.Notes, "数据质量检查："+joinStr(qualityNotes[:minInt(5, len(qualityNotes))], "；"))
	}
	if eventNote != "" {
		plan.Notes = append(plan.Notes, eventNote)
	}
	if opts.Explain {
		plan = AttachAI(plan, s)
	}
	text := FormatPlan(plan)

	if opts.AutoPaper {
		queueLogs := QueuePlanOrders(d.store, plan)
		if len(paperLogs) > 0 || len(queueLogs) > 0 {
			var b []string
			b = append(b, "", "【模拟盘】")
			for _, item := range paperLogs {
				b = append(b, "- "+item)
			}
			for _, item := range queueLogs {
				b = append(b, "- "+item)
			}
			text += joinStr(b, "\n")
		}
	}

	for _, pos := range result.Positions {
		_ = d.store.UpsertPosition(pos)
	}
	_ = d.store.SaveAccount(result.Account)
	_, _ = d.store.SavePlan(plan.GeneratedAt, text, plan)
	_ = d.store.SaveEquity(plan.AsOf, plan.Equity, plan.Cash, result.Account.PeakEquity, plan.Drawdown)

	d.mu.Lock()
	d.settings = s
	d.refreshWatchlist()
	d.mu.Unlock()
	return plan, text, nil
}

func keysOfFrames(frames map[string]*Frame) []string {
	keys := make([]string, 0, len(frames))
	for key := range frames {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// RunBacktest 用真实历史行情回测当前策略。
func (d *Desk) RunBacktest(years float64, start, end string, refresh bool) (BacktestResult, string, error) {
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()
	if years < 0.2 {
		years = 0.2
	}
	bars := maxInt(180, int(years*250)+s.Warmup)
	frames, index, errors := LoadMarket(s, watchlist, nil, bars, refresh, s.ScreenWorkers)
	if index == nil || len(frames) == 0 {
		detail := joinStr(errors, "；")
		if detail == "" {
			detail = "没有行情"
		}
		return BacktestResult{}, "", fmt.Errorf("%s", detail)
	}
	result := SimulateWithWatchlist(frames, index, watchlist, s, start, end)
	result.OOS = SimulateOOSWithWatchlist(frames, index, watchlist, s, start, end, 0.7)
	text := FormatBacktest(result)
	if len(errors) > 0 {
		text += "\n跳过：" + joinStr(errors, "；")
	}
	return result, text, nil
}

// PortfolioDashboard 用当前真实持仓生成组合风险仪表盘，不包含尚未成交的计划单。
// 它只读本地账本和行情缓存；refresh=true 时才会重新拉取持仓行情。
func (d *Desk) PortfolioDashboard(refresh bool) (PortfolioRisk, string, error) {
	d.mu.Lock()
	s := d.settings
	d.mu.Unlock()
	positions := d.store.Positions()
	account := d.store.Account(s.Capital)
	frames := map[string]*Frame{}
	var index *Frame
	errs := []string{}
	if len(positions) > 0 {
		watchlist := make([]Watch, 0, len(positions))
		for _, pos := range positions {
			watchlist = append(watchlist, Watch{
				Symbol: pos.Symbol, Name: pos.Name, Sector: pos.Sector,
				Exchange: InferExchange(pos.Symbol), Sleeve: SleeveOf(pos.Symbol, pos.Name),
			})
		}
		bars := maxInt(200, s.PortfolioBetaBars+120)
		frames, index, errs = LoadMarket(s, watchlist, nil, bars, refresh, s.ScreenWorkers)
	}
	equity := MarkEquity(account.Cash, positions, frames)
	peak := math.Max(account.PeakEquity, equity)
	drawdown := 0.0
	if peak > 0 {
		drawdown = equity/peak - 1
	}
	risk := AssessPortfolio(positions, nil, frames, index, equity, s, nil, drawdown)
	lines := FormatPortfolio(risk)
	if len(positions) == 0 {
		lines = append(lines, "当前空仓。先按计划建仓，再谈组合风险预算。")
	}
	if len(errs) > 0 {
		lines = append(lines, "行情提示："+joinStr(errs, "；"))
	}
	text := strings.Join(lines, "\n")
	if text == "" {
		text = "暂无可计算的组合风险。"
	}
	return risk, text, nil
}

// RecordText 解析自然语言成交并写入账本。
func (d *Desk) RecordText(text string, force bool) (string, error) {
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()
	ok, msg := RecordText(d.store, s, watchlist, text, force)
	if !ok {
		return msg, fmt.Errorf("%s", msg)
	}
	return msg, nil
}

// RelinkManualTrades 按历史计划把手工记账的成交重新归因到原策略，只改 Strategy 字段。
func (d *Desk) RelinkManualTrades() (AttributionResult, error) {
	d.mu.Lock()
	s := d.settings
	d.mu.Unlock()
	return RelinkManualTrades(d.store, s)
}

// ApplyCorporateAction 录入并应用一条公司行为。只改本地账本，不向券商发任何指令。
func (d *Desk) ApplyCorporateAction(input CorporateActionInput) (CorporateAction, string, error) {
	d.mu.Lock()
	s := d.settings
	d.mu.Unlock()

	query := strings.TrimSpace(input.Symbol)
	if query == "" {
		return CorporateAction{}, "", fmt.Errorf("股票代码不能为空")
	}
	positions := d.store.Positions()
	found := FindPosition(positions, query)
	if found == nil {
		return CorporateAction{}, "", fmt.Errorf("账上没有 %s 的持仓", query)
	}
	pos := *found
	account := d.store.Account(s.Capital)
	action, nextAccount, nextPos, err := BuildCorporateAction(pos, account, input, Now().Format("2006-01-02"))
	if err != nil {
		return CorporateAction{}, "", err
	}
	if d.store.HasCorporateAction(action.Symbol, action.Date, action.Kind) {
		return CorporateAction{}, "", fmt.Errorf("%s 在 %s 已录入过%s，不能重复应用",
			action.Name, action.Date, CorporateActionLabel(action.Kind))
	}
	if err := d.store.SaveUndo("公司行为前", 0); err != nil {
		return CorporateAction{}, "", err
	}
	saved, err := d.store.ApplyCorporateAction(action, nextAccount, &nextPos)
	if err != nil {
		return CorporateAction{}, "", err
	}
	return saved, FormatCorporateAction(saved), nil
}

// CorporateActions 返回最近的公司行为，最新在前。
func (d *Desk) CorporateActions(limit int) []CorporateAction {
	return d.store.CorporateActions(limit)
}

// SetStop 人工上移止损；price<=0 时按技术建议价上移。
func (d *Desk) SetStop(query string, price float64) (string, error) {
	s := d.Settings()
	if price <= 0 {
		return ApplySuggestedStop(d.store, s, query)
	}
	return SetStop(d.store, s, query, price)
}

// UndoLast 恢复最近一次成交或持仓修正前的账本快照。
func (d *Desk) UndoLast() (string, error) {
	status, err := d.store.RestoreUndo()
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	d.watchlist = append([]Watch(nil), d.store.Watchlist()...)
	d.mu.Unlock()
	label := status.Label
	if label == "" {
		label = "上一次操作"
	}
	return fmt.Sprintf("已撤销%s，账本恢复到操作前。", label), nil
}

// UpdatePosition 直接修正持仓字段，用于录入错误。不会自动改可用资金。
func (d *Desk) UpdatePosition(symbol string, qty int, avgCost, entryPrice, stop, target float64) (string, error) {
	query := strings.TrimSpace(symbol)
	if query == "" {
		return "", fmt.Errorf("股票代码不能为空")
	}
	pos, ok := d.store.Position(query)
	if !ok {
		return "", fmt.Errorf("账上没有 %s 的持仓", query)
	}
	if qty < 0 {
		return "", fmt.Errorf("股数不能为负")
	}
	if qty > 0 && avgCost <= 0 {
		return "", fmt.Errorf("持仓成本必须大于 0")
	}
	if stop < 0 || target < 0 {
		return "", fmt.Errorf("止损和目标价不能为负")
	}
	if err := d.store.SaveUndo("持仓修正前", 0); err != nil {
		return "", err
	}
	if qty == 0 {
		if err := d.store.RemovePosition(pos.Symbol); err != nil {
			return "", err
		}
		return fmt.Sprintf("已删除 %s(%s) 的持仓。可用资金未变，需要时请到设置里校准。", pos.Name, pos.Symbol), nil
	}
	if entryPrice <= 0 {
		entryPrice = avgCost
	}
	pos.Qty = qty
	pos.AvgCost = round2(avgCost)
	pos.EntryPrice = round2(entryPrice)
	pos.Stop = round2(stop)
	pos.Target = round2(target)
	pos.CostTotal = round2(avgCost * float64(qty))
	if err := d.store.UpsertPosition(pos); err != nil {
		return "", err
	}
	return fmt.Sprintf("已修正 %s(%s)：%d 股，成本 %.2f，止损 %.2f，目标 %.2f。可用资金未变。",
		pos.Name, pos.Symbol, pos.Qty, pos.AvgCost, pos.Stop, pos.Target), nil
}

// StopAdvice 返回一只持仓的止损建议。
func (d *Desk) StopAdvice(query string) (StopAdvice, string, error) {
	s := d.Settings()
	adv, err := StopAdviceFor(d.store, s, query)
	if err != nil {
		return StopAdvice{}, "", err
	}
	return adv, FormatAdvice(adv), nil
}

// TargetAdvice 返回一只持仓的科学止盈建议。只读，不自动改账本。
func (d *Desk) TargetAdvice(query string) (TargetAdvice, string, error) {
	s := d.Settings()
	adv, err := TargetAdviceFor(d.store, s, query)
	if err != nil {
		return TargetAdvice{}, "", err
	}
	return adv, FormatTargetAdvice(adv), nil
}

// Card 生成信号卡。
func (d *Desk) Card(query string, includeEvents bool) (SignalCard, error) {
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()
	return BuildCard(d.store, s, watchlist, query, includeEvents)
}

// CancelPending 撤本地模拟挂单。
func (d *Desk) CancelPending(query string) (string, error) {
	return CancelPending(d.store, query)
}

// Review 返回复盘统计。
func (d *Desk) Review() ReviewSummary {
	return BuildReview(d.store, d.Settings())
}

// Status 返回一屏状态。
func (d *Desk) Status() StatusSnapshot {
	return BuildStatus(d.store, d.Settings())
}

// LatestState 汇总界面首屏需要的全部数据。
type DeskState struct {
	Settings  Settings          `json:"settings"`
	Watchlist []Watch           `json:"watchlist"`
	Positions []Position        `json:"positions"`
	Account   Account           `json:"account"`
	Trades    []Trade           `json:"trades"`
	Pending   []PendingOrder    `json:"pending"`
	Plan      *Plan             `json:"plan,omitempty"`
	PlanText  string            `json:"plan_text"`
	Status    StatusSnapshot    `json:"status"`
	Review    ReviewSummary     `json:"review"`
	Actions   []CorporateAction `json:"corporate_actions"`
	Recovery  string            `json:"recovery,omitempty"`
	Undo      UndoStatus        `json:"undo"`
}

// LoadState 返回首屏数据，不联网。
func (d *Desk) LoadState() DeskState {
	d.mu.Lock()
	s := d.settings
	watchlist := enrichWatchlist(d.watchlist)
	d.mu.Unlock()
	latest, hasPlan := d.store.LatestPlan()
	var plan *Plan
	planText := ""
	if hasPlan {
		p := latest.Plan
		plan = &p
		planText = latest.Text
	}
	status := BuildStatus(d.store, s)
	return DeskState{
		Settings: s, Watchlist: watchlist, Positions: d.store.Positions(),
		Account: d.store.Account(s.Capital), Trades: d.store.Trades(50),
		Pending: d.store.PendingOrders(), Plan: plan, PlanText: planText,
		Status: status, Review: BuildReview(d.store, s),
		Actions:  d.store.CorporateActions(20),
		Recovery: d.store.TakeRecovery(), Undo: d.store.UndoStatus(),
	}
}

// Reset 清空账本并重新灌入默认自选池。
func (d *Desk) Reset() error {
	d.mu.Lock()
	s := d.settings
	d.mu.Unlock()
	if err := d.store.Reset(s.Capital); err != nil {
		return err
	}
	d.mu.Lock()
	d.watchlist = d.store.EnsureWatchlist(DefaultWatchlist)
	d.mu.Unlock()
	return nil
}

// SetCash 直接设置可用资金。用于接入 App 前已有持仓/现金的场景：
// 录入持仓后把现金改成券商里的真实可用资金，权益 = 可用资金 + 持仓市值。
func (d *Desk) SetCash(amount float64) (Account, error) {
	if amount < 0 {
		return Account{}, fmt.Errorf("可用资金不能为负")
	}
	s := d.Settings()
	account := d.store.Account(s.Capital)
	account.Cash = round2(amount)
	if err := d.store.SaveAccount(account); err != nil {
		return account, err
	}
	return account, nil
}

// RefreshQuotes 返回持仓、挂单和自选池的实时快照。
func (d *Desk) RefreshQuotes() map[string]Quote {
	d.mu.Lock()
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()
	symbols := []string{}
	seen := map[string]bool{}
	for _, w := range watchlist {
		if !seen[w.Symbol] {
			seen[w.Symbol] = true
			symbols = append(symbols, w.Symbol)
		}
	}
	for _, p := range d.store.Positions() {
		if !seen[p.Symbol] {
			seen[p.Symbol] = true
			symbols = append(symbols, p.Symbol)
		}
	}
	for _, order := range d.store.PendingOrders() {
		if !seen[order.Symbol] {
			seen[order.Symbol] = true
			symbols = append(symbols, order.Symbol)
		}
	}
	quotes := FetchQuotes(symbols)
	// 持仓页的现价、市值和持仓盈亏都读 LastPrice；刷新后必须写回账本，
	// 否则要等到下一次 scan 才会更新。
	applyQuotesToPositions(d.store, quotes)
	return quotes
}
