package engine

import (
	"math"
	"testing"
)

func TestSimulateOOSSplit(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	frames := map[string]*Frame{
		"002236": syntheticFrame("002236", 420),
		"600900": syntheticFrame("600900", 420),
	}
	index := syntheticFrame("000300", 420)
	report := SimulateOOS(frames, index, s, "", "", 0.7)
	if report == nil {
		t.Fatal("样本外报告为空")
	}
	if report.SplitDate == "" {
		t.Fatal("切分日为空")
	}
	if report.InSample.Start == "" || report.OutOfSample.Start == "" {
		t.Fatalf("区间不完整: %+v", report)
	}
	if report.OutOfSample.Start <= report.InSample.Start {
		t.Fatalf("样本外没有在样本内之后: %+v", report)
	}
	if report.Note == "" {
		t.Fatal("缺少结论说明")
	}
}

func TestStrategyHealthDecay(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.StrategyCooloffLosses = 10
	s.StrategyDisableLosses = 10
	trades := []Trade{}
	for i := 0; i < 10; i++ {
		pnl := 10.0
		if i >= 3 {
			pnl = -5
		}
		v := pnl
		trades = append(trades, Trade{
			ID: i + 1, TS: DateText(syntheticFrame("x", 12).Dates[i]),
			Symbol: "002236", Name: "大华股份", Side: "SELL", Strategy: "trend", Pnl: &v,
		})
	}
	rows := BuildStrategyHealth(trades, s)
	if len(rows) != 1 {
		t.Fatalf("健康度行 = %d，想要 1", len(rows))
	}
	if rows[0].Status != "decaying" {
		t.Fatalf("状态 = %q，想要 decaying: %+v", rows[0].Status, rows[0])
	}
	if rows[0].Decay >= 0 {
		t.Fatalf("衰减应为负: %+v", rows[0])
	}
}

func TestStrategyHealthBootstrapCI(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	trades := []Trade{}
	values := []float64{20, -10, 15, -8, 25, -12, 30, -9, 18, -11}
	for i, pnl := range values {
		v := pnl
		trades = append(trades, Trade{
			ID: i + 1, TS: DateText(syntheticFrame("x", 12).Dates[i]),
			Symbol: "002236", Name: "大华股份", Side: "SELL", Strategy: "trend", Pnl: &v,
		})
	}
	rows := BuildStrategyHealth(trades, s)
	if len(rows) != 1 {
		t.Fatalf("健康度行 = %d", len(rows))
	}
	row := rows[0]
	if !row.CIOK {
		t.Fatalf("样本足够时应计算置信区间: %+v", row)
	}
	if row.ExpectancyLow > row.ExpectancyHigh {
		t.Fatalf("期望 CI 上下界反了: %+v", row)
	}
	if row.WinRateLow > row.WinRateHigh {
		t.Fatalf("胜率 CI 上下界反了: %+v", row)
	}
}

func TestCaptureRatios(t *testing.T) {
	benchmark := []EquityPoint{
		{Date: "2025-01-01", Equity: 100},
		{Date: "2025-01-02", Equity: 110},
		{Date: "2025-01-03", Equity: 99},
	}
	equity := []EquityPoint{
		{Date: "2025-01-01", Equity: 100},
		{Date: "2025-01-02", Equity: 115},
		{Date: "2025-01-03", Equity: 109.25},
	}
	up, down := captureRatios(equity, benchmark)
	if up == nil || down == nil {
		t.Fatalf("capture 为空: up=%v down=%v", up, down)
	}
	if math.Abs(*up-1.5) > 1e-9 {
		t.Fatalf("上涨捕获 = %.4f, want 1.5", *up)
	}
	if math.Abs(*down-0.5) > 1e-9 {
		t.Fatalf("下跌捕获 = %.4f, want 0.5", *down)
	}
}
