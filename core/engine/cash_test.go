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
