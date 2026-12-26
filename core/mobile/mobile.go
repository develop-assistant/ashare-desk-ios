// Package mobile 是 gomobile bind 的桥接层。
//
// 所有 Swift 可见的方法只使用 string / bool / float64 / int 这类 gomobile 支持的类型，
// 返回值统一为 JSON 信封：{"ok":true,"data":...} 或 {"ok":false,"message":"..."}。
// 这样 Swift 端不需要理解 Go 的结构体，也不会因为 gomobile 的类型限制而失去可移植性。
package mobile

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/cuishiying/ashare-desk-ios/core/engine"
)

// Version 与 iOS 关于页一致。
const Version = "1.2.1"

type screenJob struct {
	mu       sync.Mutex
	progress engine.ScreenProgress
	finished bool
	result   *engine.ScreenResult
	text     string
	err      string
}

func (j *screenJob) update(p engine.ScreenProgress) {
	j.mu.Lock()
	j.progress = p
	j.mu.Unlock()
}

func (j *screenJob) snapshotProgress() engine.ScreenProgress {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.progress
}

func (j *screenJob) finish(result engine.ScreenResult, text string, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.finished = true
	j.progress.Running = false
	if err != nil {
		j.err = err.Error()
		j.progress.Phase = "error"
		j.progress.Label = "筛选失败"
		j.progress.Message = j.err
		return
	}
	j.result = &result
	j.text = text
	j.progress.Phase = "done"
	j.progress.Label = "筛选完成"
	j.progress.Message = fmt.Sprintf("通过 %d 只候选。", len(result.Passed))
	j.progress.Done = j.progress.Total
	j.progress.Percent = 100
}

// Mobile App 的 Go 门面。一个 App 实例只创建一个。
type Mobile struct {
	mu   sync.Mutex
	desk *engine.Desk

	screenMu  sync.Mutex
	screenJob *screenJob
}

type envelope struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

func okJSON(data any) string {
	raw, err := json.Marshal(envelope{OK: true, Data: data})
	if err != nil {
		return errJSON(err)
	}
	return string(raw)
}

func messageJSON(message string, data any) string {
	raw, err := json.Marshal(envelope{OK: true, Message: message, Data: data})
	if err != nil {
		return errJSON(err)
	}
	return string(raw)
}

func errJSON(err error) string {
	message := "未知错误"
	if err != nil {
		message = err.Error()
	}
	raw, _ := json.Marshal(envelope{OK: false, Message: message})
	return string(raw)
}

// NewMobile 打开数据目录。iOS 应传入 Documents 目录，Go 会在其中维护 JSON 账本和行情缓存。
func NewMobile(dataDir string) (*Mobile, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil, fmt.Errorf("数据目录不能为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	desk, err := engine.NewDesk(dir)
	if err != nil {
		return nil, err
	}
	return &Mobile{desk: desk}, nil
}

// Version 返回内核版本。
func (m *Mobile) Version() string { return Version }

// LoadState 返回首屏全部数据，不联网。
func (m *Mobile) LoadState() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(m.desk.LoadState())
}

// Scan 生成下一交易日计划并落盘。
// symbolsCSV 为空表示整个自选池。
func (m *Mobile) Scan(symbolsCSV string, refresh, autoPaper, useEvents, explain, mock bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	opts := engine.ScanOptions{
		Refresh: refresh, AutoPaper: autoPaper, UseEvents: useEvents,
		Explain: explain, Mock: mock, Symbols: splitSymbols(symbolsCSV),
	}
	plan, text, err := m.desk.Scan(opts)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"plan": plan, "text": text})
}

// ExplainLatestPlan 让可选的 DeepSeek 解释最新计划，绝不修改订单。
func (m *Mobile) ExplainLatestPlan() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.desk.LoadState()
	if state.Plan == nil {
		return errJSON(fmt.Errorf("还没有计划，先运行扫描"))
	}
	note := engine.ExplainPlan(*state.Plan, state.Settings)
	return okJSON(map[string]any{"note": note})
}

// Backtest 用当前自选池的真实历史行情回测。
func (m *Mobile) Backtest(years float64, start, end string, refresh bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	result, text, err := m.desk.RunBacktest(years, start, end, refresh)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"result": result, "text": text})
}

// PortfolioDashboard 返回当前持仓的组合风险仪表盘。只读，不修改账本。
func (m *Mobile) PortfolioDashboard(refresh bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	risk, text, err := m.desk.PortfolioDashboard(refresh)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"risk": risk, "text": text})
}

// Screen 从沪深300+中证500 成分池或用户代码中筛选候选。
func (m *Mobile) Screen(symbolsCSV string, days, top, limit int, refresh bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	result, err := m.desk.Screen(engine.ScreenOptions{
		Symbols: splitSymbols(symbolsCSV), Days: days, Top: top, Limit: limit, Refresh: refresh,
	})
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"result": result, "text": engine.FormatScreen(result)})
}

// StartScreen 在后台启动候选筛选并立即返回，不占用其他桥接操作的锁。
// 调用方用 ScreenPoll 查询进度，完成后在同一响应里拿到结果。
func (m *Mobile) StartScreen(symbolsCSV string, days, top, limit int, refresh bool) string {
	opts := engine.ScreenOptions{
		Symbols: splitSymbols(symbolsCSV), Days: days, Top: top, Limit: limit, Refresh: refresh,
	}
	m.screenMu.Lock()
	if current := m.screenJob; current != nil {
		current.mu.Lock()
		running := !current.finished
		current.mu.Unlock()
		if running {
			m.screenMu.Unlock()
			return okJSON(map[string]any{"started": false, "progress": current.snapshotProgress()})
		}
	}
	job := &screenJob{progress: engine.ScreenProgress{
		Running: true, Phase: "starting", Label: "准备筛选", Message: "正在准备筛选…", Percent: 1,
	}}
	m.screenJob = job
	m.screenMu.Unlock()

	go func() {
		result, err := m.desk.ScreenWithProgress(opts, job.update)
		text := ""
		if err == nil {
			text = engine.FormatScreen(result)
		}
		job.finish(result, text, err)
	}()
	return okJSON(map[string]any{"started": true, "progress": job.snapshotProgress()})
}

// ScreenPoll 返回后台筛选的当前进度；完成后附带 result/text/error。
func (m *Mobile) ScreenPoll() string {
	m.screenMu.Lock()
	job := m.screenJob
	m.screenMu.Unlock()
	if job == nil {
		return okJSON(map[string]any{
			"running": false, "finished": false,
			"progress": engine.ScreenProgress{Phase: "idle", Label: "未开始", Message: "还没有筛选任务。"},
		})
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	data := map[string]any{
		"running":  !job.finished,
		"finished": job.finished,
		"progress": job.progress,
	}
	if job.result != nil {
		data["result"] = job.result
	}
	if job.text != "" {
		data["text"] = job.text
	}
	if job.err != "" {
		data["error"] = job.err
	}
	return okJSON(data)
}

// RecordText 解析自然语言成交并写入账本。
func (m *Mobile) RecordText(text string, force bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.RecordText(text, force)
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

// RelinkAttribution 按历史计划把手工记账的成交重新归因到原策略。
func (m *Mobile) RelinkAttribution() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	result, err := m.desk.RelinkManualTrades()
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(engine.FormatAttributionResult(result), result)
}

// ApplyCorporateAction 录入现金分红、送股/转增或配股。只改本地账本。
//
// 比例按每股填写；Swift 界面负责把“每10股”换算过来。
func (m *Mobile) ApplyCorporateAction(date, symbol, kind string, cashPerShare, shareRatio, rightsRatio, rightsPrice float64, note string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	action, message, err := m.desk.ApplyCorporateAction(engine.CorporateActionInput{
		Date: date, Symbol: symbol, Kind: kind, CashPerShare: cashPerShare,
		ShareRatio: shareRatio, RightsRatio: rightsRatio, RightsPrice: rightsPrice, Note: note,
	})
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, action)
}

// UndoLast 撤销最近一次成交或持仓修正。
func (m *Mobile) UndoLast() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.UndoLast()
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

// UpdatePosition 直接修正持仓字段，用于录入错误。不会自动改可用资金。
func (m *Mobile) UpdatePosition(symbol string, qty int, avgCost, entryPrice, stop, target float64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.UpdatePosition(symbol, qty, avgCost, entryPrice, stop, target)
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

// SetStop 人工上移止损。price<=0 时按技术建议价自动上移（仍只允许上移）。
func (m *Mobile) SetStop(query string, price float64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.SetStop(query, price)
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

// StopAdvice 计算一只持仓的止损建议。
func (m *Mobile) StopAdvice(query string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	advice, text, err := m.desk.StopAdvice(query)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"advice": advice, "text": text})
}

// TargetAdvice 计算一只持仓的科学止盈建议。只读，不自动改账本。
func (m *Mobile) TargetAdvice(query string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	advice, text, err := m.desk.TargetAdvice(query)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(map[string]any{"advice": advice, "text": text})
}

// Card 生成单票信号卡。
func (m *Mobile) Card(query string, includeEvents bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	card, err := m.desk.Card(query, includeEvents)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(card)
}

// Intraday 盘中风控检查。只返回提醒，不自动下单。
func (m *Mobile) Intraday(auction, mock, force, noDedup bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := m.desk.Intraday(engine.IntradayOptions{
		Auction: auction, Mock: mock, Force: force, NoDedup: noDedup,
	})
	return okJSON(result)
}

// CancelPending 撤本地模拟挂单。
func (m *Mobile) CancelPending(query string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.CancelPending(query)
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

// Pending 返回待成交挂单文本。
func (m *Mobile) Pending() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(map[string]any{"text": engine.FormatPending(m.desk.Store())})
}

// Book 返回持仓与最近成交文本。
func (m *Mobile) Book() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	positions := m.desk.Store().Positions()
	trades := m.desk.Store().Trades(100)
	return okJSON(map[string]any{
		"positions": positions, "trades": trades,
		"text": engine.FormatBook(positions, trades),
	})
}

// Status 返回一屏状态。
func (m *Mobile) Status() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(m.desk.Status())
}

// Review 返回复盘统计。
func (m *Mobile) Review() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(m.desk.Review())
}

// UpdateSettings 用 JSON patch 更新设置，只改出现的字段。
func (m *Mobile) UpdateSettings(patchJSON string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := m.desk.ApplySettingsJSON(patchJSON)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(settings)
}

// UpdateSettingsAndCash 一次保存设置与可用资金，返回更新后的整屏状态。
func (m *Mobile) UpdateSettingsAndCash(patchJSON string, cash float64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.desk.ApplySettingsJSON(patchJSON); err != nil {
		return errJSON(err)
	}
	if _, err := m.desk.SetCash(cash); err != nil {
		return errJSON(err)
	}
	return okJSON(m.desk.LoadState())
}

// SetCash 直接设置可用资金，用于接入 App 前已有持仓/现金的场景。
func (m *Mobile) SetCash(amount float64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, err := m.desk.SetCash(amount)
	if err != nil {
		return errJSON(err)
	}
	return okJSON(account)
}

// Reset 清空账本并重新灌入默认自选池。
func (m *Mobile) Reset() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.desk.Reset(); err != nil {
		return errJSON(err)
	}
	return okJSON(m.desk.LoadState())
}

// RefreshQuotes 拉取持仓、挂单和自选池实时快照。
func (m *Mobile) RefreshQuotes() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(m.desk.RefreshQuotes())
}

// WatchCommand 兼容文本指令，返回 handled=false 表示不是自选指令。
func (m *Mobile) WatchCommand(text string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.desk.Settings()
	message, handled, err := engine.WatchCommand(m.desk.Store(), s.MaxWatchlist, text)
	if err != nil {
		return errJSON(err)
	}
	m.desk.ReloadWatchlist()
	return okJSON(map[string]any{"handled": handled, "message": message})
}

// AddWatch 添加自选，名称必须由用户提供。
func (m *Mobile) AddWatch(symbol, name, sector, exchange string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.desk.Settings()
	message, err := engine.AddWatch(m.desk.Store(), s.MaxWatchlist, symbol, name, sector, exchange)
	if err != nil {
		return errJSON(err)
	}
	m.desk.ReloadWatchlist()
	return messageJSON(message, m.desk.Watchlist())
}

// UpdateWatch 修改自选名称、板块或交易所。
func (m *Mobile) UpdateWatch(symbol, name, sector, exchange string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := engine.UpdateWatch(m.desk.Store(), symbol, name, sector, exchange)
	if err != nil {
		return errJSON(err)
	}
	m.desk.ReloadWatchlist()
	return messageJSON(message, m.desk.Watchlist())
}

// DeleteWatch 删除自选；有持仓或挂单时拒绝。
func (m *Mobile) DeleteWatch(symbol string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := engine.DeleteWatch(m.desk.Store(), symbol)
	if err != nil {
		return errJSON(err)
	}
	m.desk.ReloadWatchlist()
	return messageJSON(message, m.desk.Watchlist())
}

// TradingDay 判断今天是否交易日并返回下一次检查时间提示。
func (m *Mobile) TradingDay() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.desk.Settings()
	now := engine.Now()
	return okJSON(map[string]any{
		"trading_day": engine.IsTradingDay(s, now),
		"in_session":  engine.IsMarketSession(now),
		"auction":     engine.IsAuctionTime(now),
		"now":         now.Format("2006-01-02 15:04:05"),
	})
}

// DataDirectory 返回账本所在目录，便于设置页展示和备份。
func (m *Mobile) DataDirectory() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return okJSON(map[string]any{"path": m.desk.Settings().DataDir})
}

// ExportBackup 返回完整账本备份 JSON，Swift 端写成文件后分享。
func (m *Mobile) ExportBackup() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	text, err := m.desk.ExportBackup()
	if err != nil {
		return errJSON(err)
	}
	return okJSON(text)
}

// ImportBackup 用备份整体替换当前账本和设置。
func (m *Mobile) ImportBackup(text string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	message, err := m.desk.ImportBackup(text)
	if err != nil {
		return errJSON(err)
	}
	return messageJSON(message, nil)
}

func splitSymbols(csv string) []string {
	out := []string{}
	for _, item := range strings.Split(csv, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}
