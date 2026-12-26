package engine

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

func TestDefaultTradingCosts(t *testing.T) {
	s := DefaultSettings()
	if s.Commission != 0.0001 {
		t.Errorf("默认佣金率=%v want 0.0001（万 1）", s.Commission)
	}
	if s.MinCommission != 1 {
		t.Errorf("默认最低佣金=%v want 1", s.MinCommission)
	}

	// 成交额 10000：佣金 1 元，过户费最低 1 元。
	if got, want := TradingCost("BUY", 10, 1000, s), 2.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("买入成本=%v want %v", got, want)
	}
	// 卖出再加 0.05% 印花税 5 元。
	if got, want := TradingCost("SELL", 10, 1000, s), 7.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("卖出成本=%v want %v", got, want)
	}
}

func TestLegacyCommissionMigrates(t *testing.T) {
	dir := t.TempDir()
	legacy := DefaultSettings()
	legacy.DataDir = dir
	legacy.Commission = 0.00025
	legacy.MinCommission = 5
	if err := SaveSettings(legacy); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	loaded, err := LoadSettings(dir)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if loaded.Commission != 0.0001 || loaded.MinCommission != 1 {
		t.Errorf("旧默认费率应迁移到万 1/最低 1 元，得到 %v/%v",
			loaded.Commission, loaded.MinCommission)
	}

	raw, err := os.ReadFile(settingsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var persisted Settings
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Commission != 0.0001 || persisted.MinCommission != 1 {
		t.Errorf("迁移后应落盘，得到 %v/%v", persisted.Commission, persisted.MinCommission)
	}
}

func TestNotificationSoundDefaultAndRoundTrip(t *testing.T) {
	s := DefaultSettings()
	if !s.NotificationSound {
		t.Fatal("默认应开启通知响铃")
	}
	dir := t.TempDir()
	s.DataDir = dir
	if err := SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatalf("NewDesk: %v", err)
	}
	updated, err := desk.ApplySettingsJSON(`{"notification_sound":false}`)
	if err != nil {
		t.Fatalf("关闭响铃失败: %v", err)
	}
	if updated.NotificationSound {
		t.Fatal("保存后应关闭响铃")
	}
	loaded, err := LoadSettings(dir)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if loaded.NotificationSound {
		t.Fatal("重启后应保持关闭响铃")
	}

	// 旧版 settings.json 没有 notification_sound 字段时，应保持默认开启。
	legacy := map[string]any{"capital": 123456}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(dir), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(dir)
	if err != nil {
		t.Fatalf("读取旧设置失败: %v", err)
	}
	if !got.NotificationSound {
		t.Fatal("旧设置缺少字段时应默认开启响铃")
	}
}

func TestNegativeCostsFallBackToDefaults(t *testing.T) {
	s := DefaultSettings()
	s.Commission = -0.001
	s.MinCommission = -1
	s.normalize()
	if s.Commission != DefaultSettings().Commission || s.MinCommission != DefaultSettings().MinCommission {
		t.Errorf("负费率应回退默认，得到 %v/%v", s.Commission, s.MinCommission)
	}
}

func TestStrategyDisableLossesNotBelowCooloff(t *testing.T) {
	s := DefaultSettings()
	s.StrategyCooloffLosses = 4
	s.StrategyDisableLosses = 2
	s.normalize()
	if s.StrategyDisableLosses < s.StrategyCooloffLosses {
		t.Fatalf("停用连亏 %d 不应小于降仓连亏 %d", s.StrategyDisableLosses, s.StrategyCooloffLosses)
	}
}
