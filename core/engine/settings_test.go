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
