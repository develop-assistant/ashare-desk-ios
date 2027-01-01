package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// State 是 iOS 本地账本的全部持久化内容。JSON 文件放在 App 的 Documents 目录，
// 不依赖 SQLite、服务器或 Telegram。
type State struct {
	Watchlist        []Watch           `json:"watchlist"`
	Positions        []Position        `json:"positions"`
	Trades           []Trade           `json:"trades"`
	Account          Account           `json:"account"`
	Equity           []EquityPoint     `json:"equity"`
	KV               map[string]string `json:"kv"`
	Plans            []StoredPlan      `json:"plans"`
	Pending          []PendingOrder    `json:"pending_orders"`
	CorporateActions []CorporateAction `json:"corporate_actions"`
	NextTradeID      int               `json:"next_trade_id"`
	NextPlanID       int               `json:"next_plan_id"`
	NextPendingID    int               `json:"next_pending_id"`
	NextCorporateID  int               `json:"next_corporate_id"`
	Seeded           bool              `json:"watchlist_seeded"`
}

// Store 单写者账本。所有修改先改内存再原子写盘，避免 App 被杀时留下半截 JSON。
type Store struct {
	mu       sync.Mutex
	dir      string
	path     string
	state    State
	recovery string
}

func statePath(dir string) string { return filepath.Join(dir, "state.json") }

func undoPath(dir string) string { return filepath.Join(dir, "state.undo.json") }

// OpenStore 读取账本；不存在时创建空账本。
// 文件损坏时先尝试 .bak，仍失败则把坏文件改名保留并新建空账本，
// 避免一份坏 JSON 让整个 App 永远打不开。
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	st := &Store{dir: dir, path: statePath(dir)}
	raw, err := os.ReadFile(st.path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		st.state = emptyState()
		capital := DefaultSettings().Capital
		st.state.Account = Account{Cash: capital, PeakEquity: capital, LastEquity: capital}
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		return st, nil
	}
	if err := json.Unmarshal(raw, &st.state); err != nil {
		st.recoverLocked(err)
		return st, nil
	}
	st.state.normalize()
	return st, nil
}

// recoverLocked 处理损坏的 state.json：优先用 .bak，其次新建空账本。
// 坏文件不会被删除，而是改名为 state.json.corrupt-时间戳，方便事后排查。
func (s *Store) recoverLocked(cause error) {
	corrupt := s.path + ".corrupt-" + time.Now().Format("20060102-150405")
	moved := false
	if err := os.Rename(s.path, corrupt); err == nil {
		moved = true
	}
	// 账本都损坏了，之前的撤销快照也不再可信。
	_ = os.Remove(undoPath(s.dir))
	if bak, err := os.ReadFile(s.path + ".bak"); err == nil {
		var restored State
		if err := json.Unmarshal(bak, &restored); err == nil {
			restored.normalize()
			s.state = restored
			_ = s.saveLocked()
			if moved {
				s.recovery = fmt.Sprintf("账本文件损坏，已从备份恢复。损坏文件保留为 %s。", filepath.Base(corrupt))
			} else {
				s.recovery = "账本文件损坏，已从备份恢复。"
			}
			return
		}
	}
	// 没有可用备份：清掉无效 .bak，避免下次启动反复尝试同一份坏备份。
	_ = os.Remove(s.path + ".bak")
	s.state = emptyState()
	capital := DefaultSettings().Capital
	s.state.Account = Account{Cash: capital, PeakEquity: capital, LastEquity: capital}
	_ = s.saveLocked()
	if moved {
		s.recovery = fmt.Sprintf("账本文件损坏且没有可用备份，已新建空账本。损坏文件保留为 %s，可到“文件”App 里找回。", filepath.Base(corrupt))
	} else {
		s.recovery = fmt.Sprintf("账本文件损坏且没有可用备份，已新建空账本（%v）。", cause)
	}
}

// TakeRecovery 返回并清空一次性的恢复提示，供首屏提醒用户。
func (s *Store) TakeRecovery() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	note := s.recovery
	s.recovery = ""
	return note
}

// ReplaceState 用导入的账本整体替换当前状态。
func (s *Store) ReplaceState(next State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next.normalize()
	s.state = next
	if err := s.saveLocked(); err != nil {
		return err
	}
	// 导入后旧账本的撤销快照已无意义，清掉避免误撤销到导入前的状态。
	_ = os.Remove(undoPath(s.dir))
	return nil
}

// UndoStatus 描述最近一次可撤销的账本操作。
type UndoStatus struct {
	Available bool   `json:"available"`
	Label     string `json:"label"`
	TradeID   int    `json:"trade_id"`
	At        string `json:"at"`
}

type undoRecord struct {
	Label   string `json:"label"`
	At      string `json:"at"`
	TradeID int    `json:"trade_id,omitempty"`
	State   State  `json:"state"`
}

// SaveUndo 在修改账本前保存一份完整快照。只保留最近一次操作。
func (s *Store) SaveUndo(label string, tradeID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomicFast(undoPath(s.dir), undoRecord{
		Label: label, At: NowText(), TradeID: tradeID, State: s.state,
	})
}

// SetUndoTradeID 在成交写入后补上成交编号，便于 UI 只对最新一笔显示撤销。
func (s *Store) SetUndoTradeID(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.readUndoLocked()
	if !ok {
		return fmt.Errorf("没有可撤销的操作")
	}
	rec.TradeID = id
	return writeJSONAtomicFast(undoPath(s.dir), rec)
}

// UndoStatus 读取撤销文件；不存在时返回不可用。
func (s *Store) UndoStatus() UndoStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.readUndoLocked()
	if !ok {
		return UndoStatus{}
	}
	return UndoStatus{Available: true, Label: rec.Label, TradeID: rec.TradeID, At: rec.At}
}

// RestoreUndo 恢复最近一次快照并删除撤销文件。
func (s *Store) RestoreUndo() (UndoStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.readUndoLocked()
	if !ok {
		return UndoStatus{}, fmt.Errorf("没有可撤销的操作")
	}
	rec.State.normalize()
	s.state = rec.State
	if err := s.saveLocked(); err != nil {
		return UndoStatus{}, err
	}
	// 撤销后让 .bak 与恢复后的状态一致，避免下次损坏时又回到被撤销的那一版。
	_ = copyFileAtomic(s.path, s.path+".bak")
	_ = os.Remove(undoPath(s.dir))
	return UndoStatus{Available: true, Label: rec.Label, TradeID: rec.TradeID, At: rec.At}, nil
}

func (s *Store) readUndoLocked() (undoRecord, bool) {
	var rec undoRecord
	if err := readJSON(undoPath(s.dir), &rec); err != nil {
		return undoRecord{}, false
	}
	if rec.Label == "" {
		return undoRecord{}, false
	}
	return rec, true
}

func emptyState() State {
	return State{
		Watchlist:        []Watch{},
		Positions:        []Position{},
		Trades:           []Trade{},
		Equity:           []EquityPoint{},
		KV:               map[string]string{},
		Plans:            []StoredPlan{},
		Pending:          []PendingOrder{},
		CorporateActions: []CorporateAction{},
		NextTradeID:      1,
		NextPlanID:       1,
		NextPendingID:    1,
		NextCorporateID:  1,
	}
}

func (s *State) normalize() {
	if s.Watchlist == nil {
		s.Watchlist = []Watch{}
	}
	if s.Positions == nil {
		s.Positions = []Position{}
	}
	if s.Trades == nil {
		s.Trades = []Trade{}
	}
	if s.Equity == nil {
		s.Equity = []EquityPoint{}
	}
	if s.KV == nil {
		s.KV = map[string]string{}
	}
	if s.Plans == nil {
		s.Plans = []StoredPlan{}
	}
	if s.Pending == nil {
		s.Pending = []PendingOrder{}
	}
	if s.CorporateActions == nil {
		s.CorporateActions = []CorporateAction{}
	}
	if s.NextCorporateID <= 0 {
		maxID := 0
		for _, a := range s.CorporateActions {
			if a.ID > maxID {
				maxID = a.ID
			}
		}
		s.NextCorporateID = maxID + 1
	}
	if s.NextTradeID <= 0 {
		maxID := 0
		for _, t := range s.Trades {
			if t.ID > maxID {
				maxID = t.ID
			}
		}
		s.NextTradeID = maxID + 1
	}
	if s.NextPlanID <= 0 {
		maxID := 0
		for _, p := range s.Plans {
			if p.ID > maxID {
				maxID = p.ID
			}
		}
		s.NextPlanID = maxID + 1
	}
	if s.NextPendingID <= 0 {
		maxID := 0
		for _, p := range s.Pending {
			if p.ID > maxID {
				maxID = p.ID
			}
		}
		s.NextPendingID = maxID + 1
	}
	if s.Account.Cash <= 0 && s.Account.PeakEquity <= 0 && s.Account.LastEquity <= 0 {
		capital := DefaultSettings().Capital
		s.Account = Account{Cash: capital, PeakEquity: capital, LastEquity: capital}
	}
}

func (s *Store) saveLocked() error {
	return writeJSONAtomic(s.path, s.state)
}

// Save 强制落盘。
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

// Snapshot 深拷贝当前状态。
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, _ := json.Marshal(s.state)
	var out State
	_ = json.Unmarshal(raw, &out)
	out.normalize()
	return out
}

// EnsureWatchlist 首次使用时灌入默认池；删除就是删除，不会因为空池再次灌入。
func (s *Store) EnsureWatchlist(defaults []Watch) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.state.Seeded {
		if len(s.state.Watchlist) == 0 {
			s.state.Watchlist = append([]Watch(nil), defaults...)
		}
		s.state.Seeded = true
		_ = s.saveLocked()
	}
	return append([]Watch(nil), s.state.Watchlist...)
}

func (s *Store) Watchlist() []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Watch(nil), s.state.Watchlist...)
}

func (s *Store) WatchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.state.Watchlist)
}

func (s *Store) GetWatch(symbol string) (Watch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.state.Watchlist {
		if w.Symbol == symbol {
			return w, true
		}
	}
	return Watch{}, false
}

func (s *Store) UpsertWatch(item Watch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for i := range s.state.Watchlist {
		if s.state.Watchlist[i].Symbol == item.Symbol {
			s.state.Watchlist[i] = item
			found = true
			break
		}
	}
	if !found {
		s.state.Watchlist = append(s.state.Watchlist, item)
	}
	return s.saveLocked()
}

func (s *Store) DeleteWatch(symbol string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := false
	out := s.state.Watchlist[:0]
	for _, w := range s.state.Watchlist {
		if w.Symbol == symbol {
			removed = true
			continue
		}
		out = append(out, w)
	}
	s.state.Watchlist = out
	if !removed {
		return false, nil
	}
	return true, s.saveLocked()
}

func (s *Store) Positions() []Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Position(nil), s.state.Positions...)
}

func (s *Store) Position(symbol string) (Position, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.state.Positions {
		if p.Symbol == symbol {
			return p, true
		}
	}
	return Position{}, false
}

func (s *Store) UpsertPosition(pos Position) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for i := range s.state.Positions {
		if s.state.Positions[i].Symbol == pos.Symbol {
			s.state.Positions[i] = pos
			found = true
			break
		}
	}
	if !found {
		s.state.Positions = append(s.state.Positions, pos)
	}
	sort.SliceStable(s.state.Positions, func(i, j int) bool {
		return s.state.Positions[i].Symbol < s.state.Positions[j].Symbol
	})
	return s.saveLocked()
}

func (s *Store) RemovePosition(symbol string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.state.Positions[:0]
	for _, p := range s.state.Positions {
		if p.Symbol != symbol {
			out = append(out, p)
		}
	}
	s.state.Positions = out
	return s.saveLocked()
}

func (s *Store) SetPositions(items []Position) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Positions = append([]Position(nil), items...)
	return s.saveLocked()
}

// HasCorporateAction 防止同一天同类型的公司行为被重复录入。
func (s *Store) HasCorporateAction(symbol, date, kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.state.CorporateActions {
		if item.Symbol == symbol && item.Date == date && item.Kind == kind {
			return true
		}
	}
	return false
}

// ApplyCorporateAction 原子地写入公司行为、持仓和现金，只落盘一次。
func (s *Store) ApplyCorporateAction(action CorporateAction, account Account, pos *Position) (CorporateAction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.NextCorporateID <= 0 {
		s.state.NextCorporateID = 1
	}
	action.ID = s.state.NextCorporateID
	s.state.NextCorporateID++
	s.state.Account = account
	if pos == nil || pos.Qty <= 0 {
		if pos != nil {
			out := s.state.Positions[:0]
			for _, item := range s.state.Positions {
				if item.Symbol != pos.Symbol {
					out = append(out, item)
				}
			}
			s.state.Positions = out
		}
	} else {
		found := false
		for i := range s.state.Positions {
			if s.state.Positions[i].Symbol == pos.Symbol {
				s.state.Positions[i] = *pos
				found = true
				break
			}
		}
		if !found {
			s.state.Positions = append(s.state.Positions, *pos)
		}
		sort.SliceStable(s.state.Positions, func(i, j int) bool {
			return s.state.Positions[i].Symbol < s.state.Positions[j].Symbol
		})
	}
	s.state.CorporateActions = append(s.state.CorporateActions, action)
	return action, s.saveLocked()
}

// CorporateActions 按最新在前返回公司行为；limit <= 0 返回全部。
func (s *Store) CorporateActions(limit int) []CorporateAction {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CorporateAction, 0, len(s.state.CorporateActions))
	for i := len(s.state.CorporateActions) - 1; i >= 0; i-- {
		out = append(out, s.state.CorporateActions[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func (s *Store) Account(capital float64) Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.state.Account
	if a.Cash == 0 && a.PeakEquity == 0 && a.LastEquity == 0 {
		a = Account{Cash: capital, PeakEquity: capital, LastEquity: capital}
	}
	return a
}

func (s *Store) SaveAccount(a Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Account = a
	return s.saveLocked()
}

func (s *Store) AddTrade(ts, symbol, name, side string, price float64, qty int,
	fee float64, pnl *float64, strategy, note string) Trade {
	return s.AddTradeWithTax(ts, symbol, name, side, price, qty, fee, 0, pnl, strategy, note)
}

// AddTradeWithTax 记录一笔成交，并单独保存卖出时补扣的股息税。
func (s *Store) AddTradeWithTax(ts, symbol, name, side string, price float64, qty int,
	fee, tax float64, pnl *float64, strategy, note string) Trade {
	return s.addTrade(Trade{
		TS: ts, Symbol: symbol, Name: name, Side: side, Price: price, Qty: qty,
		Fee: fee, Tax: tax, Pnl: pnl, Strategy: strategy, Note: note,
	})
}

// AddSellTrade 记录一笔带有结构化退出上下文的卖出，用于时间止损后的再入场约束。
func (s *Store) AddSellTrade(ts, symbol, name string, price float64, qty int,
	fee, tax float64, pnl *float64, strategy, note string, meta TradeExitMeta) Trade {
	return s.addTrade(Trade{
		TS: ts, Symbol: symbol, Name: name, Side: "SELL", Price: price, Qty: qty,
		Fee: fee, Tax: tax, Pnl: pnl, Strategy: strategy, Note: note,
		ExitKind: meta.ExitKind, ExitReason: meta.ExitReason, EntryPrice: meta.EntryPrice,
		ExitATR: meta.ExitATR, HoldHigh: meta.HoldHigh, HeldDays: meta.HeldDays,
	})
}

func (s *Store) addTrade(item Trade) Trade {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.NextTradeID <= 0 {
		s.state.NextTradeID = 1
	}
	item.ID = s.state.NextTradeID
	s.state.NextTradeID++
	s.state.Trades = append(s.state.Trades, item)
	_ = s.saveLocked()
	return item
}

// Trades 按最新在前返回，最多 limit 条；limit <= 0 返回全部。
func (s *Store) Trades(limit int) []Trade {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Trade, 0, len(s.state.Trades))
	for i := len(s.state.Trades) - 1; i >= 0; i-- {
		out = append(out, s.state.Trades[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// TradesAscending 按时间正序返回，供计划和统计使用。
func (s *Store) TradesAscending(limit int) []Trade {
	all := s.Trades(limit)
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

func (s *Store) SaveEquity(day string, equity, cash, peak, drawdown float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for i := range s.state.Equity {
		if s.state.Equity[i].Date == day {
			s.state.Equity[i] = EquityPoint{Date: day, Equity: equity, Cash: cash, Peak: peak, Drawdown: drawdown}
			found = true
			break
		}
	}
	if !found {
		s.state.Equity = append(s.state.Equity, EquityPoint{Date: day, Equity: equity, Cash: cash, Peak: peak, Drawdown: drawdown})
	}
	sort.SliceStable(s.state.Equity, func(i, j int) bool { return s.state.Equity[i].Date < s.state.Equity[j].Date })
	return s.saveLocked()
}

func (s *Store) PreviousEquity(day string) (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best string
	value := 0.0
	for _, p := range s.state.Equity {
		if p.Date < day && p.Date > best {
			best, value = p.Date, p.Equity
		}
	}
	return value, best != ""
}

func (s *Store) GetKV(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.KV[key]
}

func (s *Store) SetKV(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.KV == nil {
		s.state.KV = map[string]string{}
	}
	s.state.KV[key] = value
	return s.saveLocked()
}

func (s *Store) PendingOrders() []PendingOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PendingOrder(nil), s.state.Pending...)
}

// SavePendingOrders 用同一个信号日的计划替换旧挂单，避免重复 scan 产生重复单。
func (s *Store) SavePendingOrders(planCreated, planAsof string, orders []Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.state.Pending[:0]
	for _, p := range s.state.Pending {
		if p.PlanAsof != planAsof {
			out = append(out, p)
		}
	}
	s.state.Pending = out
	for _, order := range orders {
		if s.state.NextPendingID <= 0 {
			s.state.NextPendingID = 1
		}
		s.state.Pending = append(s.state.Pending, PendingOrder{
			ID: s.state.NextPendingID, PlanCreated: planCreated, PlanAsof: planAsof,
			Symbol: order.Symbol, Name: order.Name, Side: order.Side, Qty: order.Qty,
			RefPrice: order.RefPrice, Stop: order.Stop, Target: order.Target,
			Strategy: order.Strategy, Reason: order.Reason, Sector: order.Sector,
			Stage: order.Stage, StopAfter: order.StopAfter, ExitKind: order.ExitKind,
		})
		s.state.NextPendingID++
	}
	return s.saveLocked()
}

func (s *Store) DeletePending(ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	drop := map[int]bool{}
	for _, id := range ids {
		drop[id] = true
	}
	out := s.state.Pending[:0]
	for _, p := range s.state.Pending {
		if !drop[p.ID] {
			out = append(out, p)
		}
	}
	s.state.Pending = out
	return s.saveLocked()
}

func (s *Store) MarkPendingAttempt(id int, attemptDate string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Pending {
		if s.state.Pending[i].ID == id {
			s.state.Pending[i].LastAttempt = attemptDate
			break
		}
	}
	return s.saveLocked()
}

func (s *Store) SavePlan(created, body string, plan Plan) (StoredPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.NextPlanID <= 0 {
		s.state.NextPlanID = 1
	}
	item := StoredPlan{ID: s.state.NextPlanID, Created: created, Text: body, Plan: plan, SavedAt: Now()}
	s.state.NextPlanID++
	s.state.Plans = append(s.state.Plans, item)
	if len(s.state.Plans) > 200 {
		s.state.Plans = s.state.Plans[len(s.state.Plans)-200:]
	}
	return item, s.saveLocked()
}

func (s *Store) LatestPlan() (StoredPlan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.state.Plans) == 0 {
		return StoredPlan{}, false
	}
	return s.state.Plans[len(s.state.Plans)-1], true
}

// AllPlans 返回按保存顺序排列的历史计划副本。
func (s *Store) AllPlans() []StoredPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]StoredPlan(nil), s.state.Plans...)
}

// ApplyStrategyAttribution 只改成交和持仓的 Strategy 字段，不动价格、股数、费用和盈亏。
func (s *Store) ApplyStrategyAttribution(tradeUpdates map[int]string, posUpdates map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range s.state.Trades {
		if v, ok := tradeUpdates[s.state.Trades[i].ID]; ok {
			s.state.Trades[i].Strategy = v
			changed = true
		}
	}
	for i := range s.state.Positions {
		if v, ok := posUpdates[s.state.Positions[i].Symbol]; ok {
			s.state.Positions[i].Strategy = v
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// LatestPlanData 返回最新计划的 JSON 结构，供卡片和状态使用。
func (s *Store) LatestPlanData() map[string]any {
	item, ok := s.LatestPlan()
	if !ok {
		return nil
	}
	raw, _ := json.Marshal(item.Plan)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		return map[string]any{}
	}
	return out
}

// Reset 清空账本；下次 EnsureWatchlist 会重新灌入默认自选池。
func (s *Store) Reset(capital float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = emptyState()
	s.state.Account = Account{Cash: capital, PeakEquity: capital, LastEquity: capital}
	return s.saveLocked()
}

// DataDir 返回账本目录。
func (s *Store) DataDir() string { return s.dir }
