package engine

import "testing"

func TestSetCashDrivesEquityAndPnl(t *testing.T) {
	dir := t.TempDir()
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatalf("NewDesk: %v", err)
	}

	// 接入 App 前已有 100 股，成本 10，现价 10；可用资金设为 5000。
	if err := desk.Store().UpsertPosition(Position{
		Symbol: "600000", Name: "浦发银行", Sector: "银行", Qty: 100,
		AvgCost: 10, EntryPrice: 10, LastPrice: 10, Stop: 9, Target: 12,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}
	account, err := desk.SetCash(5000)
	if err != nil {
		t.Fatalf("SetCash: %v", err)
	}
	if account.Cash != 5000 {
		t.Fatalf("cash=%v want 5000", account.Cash)
	}

	status := BuildStatus(desk.Store(), desk.Settings())
	if status.Cash != 5000 {
		t.Errorf("status.Cash=%v want 5000", status.Cash)
	}
	if status.Gross != 1000 {
		t.Errorf("status.Gross=%v want 1000", status.Gross)
	}
	if status.Equity != 6000 {
		t.Errorf("status.Equity=%v want 6000", status.Equity)
	}
	// 默认初始资金 100000，累计亏损 94000，即 -94%。
	if status.InitialCapital != 100000 {
		t.Errorf("initial capital=%v want 100000", status.InitialCapital)
	}
	if status.TotalPnl != -94000 {
		t.Errorf("total pnl=%v want -94000", status.TotalPnl)
	}
	if status.TotalPnlPct != -0.94 {
		t.Errorf("total pnl pct=%v want -0.94", status.TotalPnlPct)
	}

	if _, err := desk.SetCash(-1); err == nil {
		t.Error("SetCash(-1) 应该报错")
	}
}

func TestBuildStatusHoldingPnl(t *testing.T) {
	dir := t.TempDir()
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatalf("NewDesk: %v", err)
	}
	if err := desk.Store().UpsertPosition(Position{
		Symbol: "600000", Name: "浦发银行", Sector: "银行", Qty: 100,
		AvgCost: 10, EntryPrice: 10, LastPrice: 11, CostTotal: 1000,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}
	// 老账本没有 cost_total 时，用均价 × 股数兜底。
	if err := desk.Store().UpsertPosition(Position{
		Symbol: "000001", Name: "平安银行", Sector: "银行", Qty: 100,
		AvgCost: 8, EntryPrice: 8, LastPrice: 7.5,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	status := BuildStatus(desk.Store(), desk.Settings())
	// 市值 = 1100 + 750 = 1850；成本 = 1000 + 800 = 1800。
	if status.HoldingCost != 1800 {
		t.Errorf("holding cost=%v want 1800", status.HoldingCost)
	}
	if status.HoldingPnl != 50 {
		t.Errorf("holding pnl=%v want 50", status.HoldingPnl)
	}
	if status.HoldingPnlPct != round4(50.0/1800.0) {
		t.Errorf("holding pnl pct=%v want %v", status.HoldingPnlPct, round4(50.0/1800.0))
	}
}
