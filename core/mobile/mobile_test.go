package mobile

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cuishiying/ashare-desk-ios/core/engine"
)

type testEnvelope struct {
	OK      bool            `json:"ok"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func decodeEnvelope(t *testing.T, raw string) testEnvelope {
	t.Helper()
	var env testEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("JSON 信封解析失败: %v\n%s", err, raw)
	}
	return env
}

func seedRecentCache(t *testing.T, dir, symbol string) *engine.Frame {
	t.Helper()
	f := engine.NewFrame(symbol)
	now := engine.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, engine.ChinaLocation).AddDate(0, 0, -139)
	for i := 0; i < 140; i++ {
		closePrice := 10 + 0.02*float64(i) + 0.2*math.Sin(float64(i)/4)
		open := closePrice - 0.02
		high := closePrice + 0.1
		low := closePrice - 0.12
		volume := 1_000_000 + float64(i%7)*80_000
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, open)
		f.High = append(f.High, high)
		f.Low = append(f.Low, low)
		f.Close = append(f.Close, closePrice)
		f.Volume = append(f.Volume, volume)
		f.Amount = append(f.Amount, (high+low+closePrice)/3*volume)
	}
	cacheDir := filepath.Join(dir, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf("创建缓存目录: %v", err)
	}
	payload := map[string]any{"symbol": symbol, "fetched_at": engine.Now(), "frame": f}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("缓存序列化: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, symbol+".json"), raw, 0o644); err != nil {
		t.Fatalf("写缓存: %v", err)
	}
	return f
}

func TestTradingDayEnvelope(t *testing.T) {
	m, err := NewMobile(t.TempDir())
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	env := decodeEnvelope(t, m.TradingDay())
	if !env.OK {
		t.Fatalf("TradingDay 失败: %s", env.Message)
	}
	var data struct {
		Now        string `json:"now"`
		TradingDay bool   `json:"trading_day"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("TradingDay data: %v", err)
	}
	if data.Now == "" {
		t.Fatalf("TradingDay 没有返回 now")
	}
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", data.Now, engine.ChinaLocation)
	if err != nil {
		t.Fatalf("now 格式错误: %v", err)
	}
	if delta := time.Since(parsed); delta < -2*time.Minute || delta > 2*time.Minute {
		t.Fatalf("now 不是北京时间当前时刻: %s", data.Now)
	}
}

func TestSetStopZeroUsesSuggestedStop(t *testing.T) {
	dir := t.TempDir()
	s := engine.DefaultSettings()
	s.DataDir = dir
	if err := engine.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	frame := seedRecentCache(t, dir, "002236")

	store, err := engine.OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.UpsertPosition(engine.Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 100,
		AvgCost: 10, EntryPrice: 10, Stop: 9.5, Target: 12,
		Strategy: "trend", OpenedOn: engine.DateText(frame.Dates[100]),
		CostTotal: 1000, LastPrice: frame.Last("close"),
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	m, err := NewMobile(dir)
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	env := decodeEnvelope(t, m.SetStop("002236", 0))
	if !env.OK {
		t.Fatalf("SetStop(0) 应按建议价上移，却失败: %s", env.Message)
	}

	check, err := engine.OpenStore(dir)
	if err != nil {
		t.Fatalf("重新打开账本: %v", err)
	}
	pos, ok := check.Position("002236")
	if !ok {
		t.Fatalf("持仓丢失")
	}
	if pos.Stop < 9.5 {
		t.Fatalf("止损被放宽: %.2f", pos.Stop)
	}
	if pos.Stop >= frame.Last("close") {
		t.Fatalf("止损 %.2f 不应高于现价 %.2f", pos.Stop, frame.Last("close"))
	}
}

func TestUpdateSettingsAndCashBridge(t *testing.T) {
	dir := t.TempDir()
	m, err := NewMobile(dir)
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	env := decodeEnvelope(t, m.UpdateSettingsAndCash(`{"capital":200000}`, 5000))
	if !env.OK {
		t.Fatalf("UpdateSettingsAndCash 失败: %s", env.Message)
	}
	var state engine.DeskState
	if err := json.Unmarshal(env.Data, &state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if state.Settings.Capital != 200000 {
		t.Errorf("capital=%v want 200000", state.Settings.Capital)
	}
	if state.Account.Cash != 5000 {
		t.Errorf("cash=%v want 5000", state.Account.Cash)
	}
	if state.Status.InitialCapital != 200000 {
		t.Errorf("status initial capital=%v want 200000", state.Status.InitialCapital)
	}

	check, err := engine.OpenStore(dir)
	if err != nil {
		t.Fatalf("重新打开账本: %v", err)
	}
	if acc := check.Account(200000); acc.Cash != 5000 {
		t.Errorf("持久化 cash=%v want 5000", acc.Cash)
	}
}

func TestTargetAdviceBridge(t *testing.T) {
	dir := t.TempDir()
	s := engine.DefaultSettings()
	s.DataDir = dir
	if err := engine.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	frame := seedRecentCache(t, dir, "002236")

	store, err := engine.OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.UpsertPosition(engine.Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 500,
		AvgCost: 10, EntryPrice: 10, Stop: 9.5, Target: 12,
		Strategy: "manual", OpenedOn: engine.DateText(frame.Dates[100]),
		CostTotal: 5000, LastPrice: frame.Last("close"),
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	m, err := NewMobile(dir)
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	env := decodeEnvelope(t, m.TargetAdvice("002236"))
	if !env.OK {
		t.Fatalf("TargetAdvice 失败: %s", env.Message)
	}
	var payload struct {
		Advice engine.TargetAdvice `json:"advice"`
		Text   string              `json:"text"`
	}
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.Advice.Primary <= payload.Advice.Price {
		t.Errorf("主目标 %.2f 应高于现价 %.2f", payload.Advice.Primary, payload.Advice.Price)
	}
	if len(payload.Advice.Tranches) != 3 {
		t.Errorf("期望 3 档止盈，得到 %d", len(payload.Advice.Tranches))
	}
	if !strings.Contains(payload.Text, "【止盈建议】") {
		t.Errorf("建议文本缺少标题: %s", payload.Text)
	}

	bad := decodeEnvelope(t, m.TargetAdvice("999999"))
	if bad.OK {
		t.Fatal("不存在的持仓应返回错误")
	}
}

func TestBackupUndoAndUpdatePositionBridge(t *testing.T) {
	dir := t.TempDir()
	m, err := NewMobile(dir)
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	if env := decodeEnvelope(t, m.RecordText("买了 002236 100股 10 止损 9.5", true)); !env.OK {
		t.Fatalf("RecordText: %s", env.Message)
	}
	if env := decodeEnvelope(t, m.UpdatePosition("002236", 200, 9.5, 10, 9.0, 12.0)); !env.OK {
		t.Fatalf("UpdatePosition: %s", env.Message)
	}

	exported := decodeEnvelope(t, m.ExportBackup())
	if !exported.OK {
		t.Fatalf("ExportBackup: %s", exported.Message)
	}
	var text string
	if err := json.Unmarshal(exported.Data, &text); err != nil {
		t.Fatalf("decode backup text: %v", err)
	}
	if !strings.Contains(text, "ashare-desk-backup") {
		t.Fatalf("导出内容异常: %s", text)
	}

	if env := decodeEnvelope(t, m.UndoLast()); !env.OK {
		t.Fatalf("UndoLast: %s", env.Message)
	}
	state := decodeEnvelope(t, m.LoadState())
	var desk engine.DeskState
	if err := json.Unmarshal(state.Data, &desk); err != nil {
		t.Fatal(err)
	}
	pos, ok := deskPosition(desk.Positions, "002236")
	if !ok || pos.Qty != 100 {
		t.Errorf("撤销持仓修正后 qty=%d want 100", pos.Qty)
	}

	other := t.TempDir()
	m2, err := NewMobile(other)
	if err != nil {
		t.Fatal(err)
	}
	if env := decodeEnvelope(t, m2.ImportBackup(text)); !env.OK {
		t.Fatalf("ImportBackup: %s", env.Message)
	}
	state = decodeEnvelope(t, m2.LoadState())
	if err := json.Unmarshal(state.Data, &desk); err != nil {
		t.Fatal(err)
	}
	pos, ok = deskPosition(desk.Positions, "002236")
	if !ok || pos.Qty != 200 {
		t.Errorf("导入后 qty=%d want 200", pos.Qty)
	}
}

func TestPortfolioDashboardEmptyDoesNotTouchNetwork(t *testing.T) {
	m, err := NewMobile(t.TempDir())
	if err != nil {
		t.Fatalf("NewMobile: %v", err)
	}
	env := decodeEnvelope(t, m.PortfolioDashboard(false))
	if !env.OK {
		t.Fatalf("PortfolioDashboard: %s", env.Message)
	}
	var data struct {
		Risk engine.PortfolioRisk `json:"risk"`
		Text string               `json:"text"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if data.Risk.RiskBudget <= 0 {
		t.Fatalf("空仓也应有风险预算: %+v", data.Risk)
	}
	if strings.TrimSpace(data.Text) == "" {
		t.Fatal("仪表盘文本为空")
	}
}

func deskPosition(items []engine.Position, symbol string) (engine.Position, bool) {
	for _, item := range items {
		if item.Symbol == symbol {
			return item, true
		}
	}
	return engine.Position{}, false
}
