package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenStoreRecoversFromBackup(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := st.UpsertPosition(Position{Symbol: "600000", Name: "浦发银行", Qty: 100, AvgCost: 10, LastPrice: 10}); err != nil {
		t.Fatal(err)
	}
	// 再写一次，让 .bak 保存“上一份”含 600000 的账本。
	if err := st.UpsertPosition(Position{Symbol: "000001", Name: "平安银行", Qty: 100, AvgCost: 8, LastPrice: 8}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath(dir), []byte("{ 这不是 JSON"), 0o644); err != nil {
		t.Fatal(err)
	}

	recovered, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("损坏后 OpenStore 不应失败: %v", err)
	}
	if _, ok := recovered.Position("600000"); !ok {
		t.Errorf("应从 .bak 恢复出 600000")
	}
	if _, ok := recovered.Position("000001"); ok {
		t.Errorf("000001 只在损坏文件里，不应出现")
	}
	if note := recovered.TakeRecovery(); !strings.Contains(note, "备份") {
		t.Errorf("应提示从备份恢复，得到 %q", note)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "state.json.corrupt-*"))
	if len(matches) != 1 {
		t.Errorf("坏文件应被保留，得到 %v", matches)
	}
}

func TestOpenStoreCorruptWithoutBackupStartsFresh(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(statePath(dir) + ".bak")
	if err := os.WriteFile(statePath(dir), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("损坏且无备份时也不应卡死启动: %v", err)
	}
	if note := st.TakeRecovery(); !strings.Contains(note, "新建空账本") {
		t.Errorf("应提示已新建空账本，得到 %q", note)
	}
	if got := st.Account(DefaultSettings().Capital).Cash; got != DefaultSettings().Capital {
		t.Errorf("新账本现金=%v want %v", got, DefaultSettings().Capital)
	}
}

func TestExportImportBackupRoundTrip(t *testing.T) {
	src := t.TempDir()
	desk, err := NewDesk(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desk.RecordText("买了 002236 100股 10 止损 9.5", true); err != nil {
		t.Fatalf("RecordText: %v", err)
	}
	if _, err := desk.ApplySettingsJSON(`{"deepseek_key":"sk-secret"}`); err != nil {
		t.Fatalf("ApplySettingsJSON: %v", err)
	}
	text, err := desk.ExportBackup()
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	if !strings.Contains(text, backupFormat) {
		t.Errorf("导出内容缺少格式标记")
	}
	if strings.Contains(text, "sk-secret") {
		t.Errorf("备份不应包含 DeepSeek Key")
	}

	dst := t.TempDir()
	restored, err := NewDesk(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restored.ApplySettingsJSON(`{"deepseek_key":"sk-local"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.ImportBackup(text); err != nil {
		t.Fatalf("ImportBackup: %v", err)
	}
	if restored.Settings().DeepSeekKey != "sk-local" {
		t.Errorf("导入不应覆盖本机 Key，得到 %q", restored.Settings().DeepSeekKey)
	}
	pos, ok := restored.Store().Position("002236")
	if !ok || pos.Qty != 100 || pos.AvgCost == 0 {
		t.Errorf("导入后持仓不正确: %+v ok=%v", pos, ok)
	}
	if restored.Settings().DataDir != dst {
		t.Errorf("导入后 DataDir=%q want %q", restored.Settings().DataDir, dst)
	}
}

func TestImportLegacyBackupKeepsNewSettingDefaults(t *testing.T) {
	desk, err := NewDesk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"format":"ashare-desk-backup","version":1,"state":{"watchlist_seeded":true},"settings":{"capital":50000}}`
	if _, err := desk.ImportBackup(legacy); err != nil {
		t.Fatalf("导入旧备份失败: %v", err)
	}
	got := desk.Settings()
	def := DefaultSettings()
	if !got.ScreenIncludeETFs {
		t.Fatal("旧备份缺少 screen_include_etfs 时应保留默认开启")
	}
	if got.AllowChiNext || got.AllowSTAR {
		t.Fatalf("旧备份缺少板块权限字段时应保留默认关闭: chinext=%v star=%v", got.AllowChiNext, got.AllowSTAR)
	}
	if got.Capital != 50000 {
		t.Fatalf("旧备份已有字段应被导入: capital=%v", got.Capital)
	}
	if got.MaxWatchlist != def.MaxWatchlist || got.Commission != def.Commission {
		t.Fatalf("旧备份缺失字段应保留默认值: %+v", got)
	}
}

func TestImportRejectsForeignFile(t *testing.T) {
	desk, err := NewDesk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desk.ImportBackup(`{"format":"other"}`); err == nil {
		t.Fatal("非本 App 的备份应被拒绝")
	}
	if _, err := desk.ImportBackup(`not json`); err == nil {
		t.Fatal("非法 JSON 应被拒绝")
	}
}

func TestUndoLastRestoresLedger(t *testing.T) {
	desk, err := NewDesk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	before := desk.LoadState().Account.Cash
	if _, err := desk.RecordText("买了 002236 100股 10 止损 9.5", true); err != nil {
		t.Fatalf("RecordText: %v", err)
	}
	state := desk.LoadState()
	if len(state.Positions) != 1 {
		t.Fatalf("买入后持仓数=%d", len(state.Positions))
	}
	if !state.Undo.Available {
		t.Fatal("买入后应可撤销")
	}
	if _, err := desk.UndoLast(); err != nil {
		t.Fatalf("UndoLast: %v", err)
	}
	state = desk.LoadState()
	if len(state.Positions) != 0 {
		t.Errorf("撤销后持仓数=%d want 0", len(state.Positions))
	}
	if state.Account.Cash != before {
		t.Errorf("撤销后现金=%v want %v", state.Account.Cash, before)
	}
	if state.Undo.Available {
		t.Errorf("撤销后不应再显示可撤销")
	}
}

func TestUpdatePosition(t *testing.T) {
	desk, err := NewDesk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desk.RecordText("买了 002236 100股 10 止损 9.5", true); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.UpdatePosition("002236", 200, 9.5, 10, 9.0, 12.0); err != nil {
		t.Fatalf("UpdatePosition: %v", err)
	}
	pos, ok := desk.Store().Position("002236")
	if !ok {
		t.Fatal("修正后持仓丢失")
	}
	if pos.Qty != 200 || pos.AvgCost != 9.5 || pos.Stop != 9 || pos.Target != 12 {
		t.Errorf("修正后持仓=%+v", pos)
	}
	if pos.CostTotal != 1900 {
		t.Errorf("CostTotal=%v want 1900", pos.CostTotal)
	}
	if _, err := desk.UpdatePosition("002236", 0, 0, 0, 0, 0); err != nil {
		t.Fatalf("股数 0 应删除持仓: %v", err)
	}
	if _, ok := desk.Store().Position("002236"); ok {
		t.Error("股数 0 后持仓应被删除")
	}
}

func TestLoadSettingsRecoversFromBackup(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	s.Capital = 123456
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	s.Capital = 111111
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(dir), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadSettings(dir)
	if err != nil {
		t.Fatalf("设置损坏后不应失败: %v", err)
	}
	if restored.Capital != 123456 {
		t.Errorf("capital=%v want 123456（来自 .bak）", restored.Capital)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "settings.json.corrupt-*"))
	if len(matches) != 1 {
		t.Errorf("坏设置应被保留，得到 %v", matches)
	}
}
