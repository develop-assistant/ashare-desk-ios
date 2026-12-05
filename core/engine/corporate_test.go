package engine

import (
	"math"
	"testing"
)

func testPosition() Position {
	return Position{
		Symbol: "600000", Name: "浦发银行", Sector: "银行", Qty: 1000,
		AvgCost: 10, EntryPrice: 10, Stop: 9.5, Target: 12,
		Strategy: "manual", OpenedOn: "2026-01-01", CostTotal: 10000,
		LastPrice: 10,
	}
}

func TestBuildCashDividend(t *testing.T) {
	pos := testPosition()
	account := Account{Cash: 50000}
	action, nextAccount, next, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "cash", CashPerShare: 0.5,
	}, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(action.GrossCash-500) > 1e-9 || math.Abs(nextAccount.Cash-50500) > 1e-9 {
		t.Fatalf("现金分红 gross=%v cash=%v", action.GrossCash, nextAccount.Cash)
	}
	if math.Abs(next.CostTotal-9500) > 1e-9 || math.Abs(next.AvgCost-9.5) > 1e-9 {
		t.Fatalf("分红后成本 = %v / %v", next.CostTotal, next.AvgCost)
	}
	if math.Abs(next.DividendGross-500) > 1e-9 {
		t.Fatalf("股息税基 = %v", next.DividendGross)
	}
	if math.Abs(next.Stop-9.0) > 1e-9 || math.Abs(next.Target-11.5) > 1e-9 {
		t.Fatalf("分红后止损/目标 = %v/%v", next.Stop, next.Target)
	}
	if action.Kind != ActionCashDividend || action.QtyBefore != 1000 || action.QtyAfter != 1000 {
		t.Fatalf("公司行为记录 = %+v", action)
	}
}

func TestBuildBonusShares(t *testing.T) {
	pos := testPosition()
	account := Account{Cash: 50000}
	action, nextAccount, next, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "送转", ShareRatio: 1.0,
	}, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if next.Qty != 2000 || action.QtyBefore != 1000 || action.QtyAfter != 2000 {
		t.Fatalf("送股后股数 = %d，记录 = %+v", next.Qty, action)
	}
	if math.Abs(next.CostTotal-10000) > 1e-9 || math.Abs(next.AvgCost-5) > 1e-9 {
		t.Fatalf("送股后成本 = %v / %v", next.CostTotal, next.AvgCost)
	}
	if math.Abs(next.Stop-4.75) > 1e-9 || math.Abs(next.Target-6) > 1e-9 || math.Abs(next.EntryPrice-5) > 1e-9 {
		t.Fatalf("送股后价格 = entry %v stop %v target %v", next.EntryPrice, next.Stop, next.Target)
	}
	if math.Abs(nextAccount.Cash-50000) > 1e-9 {
		t.Fatalf("送股不应改现金 = %v", nextAccount.Cash)
	}
}

func TestBuildRightsIssue(t *testing.T) {
	pos := testPosition()
	account := Account{Cash: 50000}
	action, nextAccount, next, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "rights", RightsRatio: 0.3, RightsPrice: 5,
	}, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if next.Qty != 1300 || math.Abs(nextAccount.Cash-48500) > 1e-9 {
		t.Fatalf("配股后股数/现金 = %d/%v", next.Qty, nextAccount.Cash)
	}
	if math.Abs(next.CostTotal-11500) > 1e-9 {
		t.Fatalf("配股后成本合计 = %v", next.CostTotal)
	}
	if math.Abs(action.CashDelta+1500) > 1e-9 || math.Abs(action.CostDelta-1500) > 1e-9 {
		t.Fatalf("配股现金流 = %+v", action)
	}
	if next.Stop <= 0 || next.Stop >= pos.Stop+1e-9 {
		t.Fatalf("配股后止损应按除权比例下调，got %v", next.Stop)
	}
}

func TestBuildCorporateActionRejectsInvalid(t *testing.T) {
	pos := testPosition()
	account := Account{Cash: 100}
	if _, _, _, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "rights", RightsRatio: 0.3, RightsPrice: 5,
	}, "2026-06-01"); err == nil {
		t.Fatal("现金不足时应拒绝配股")
	}
	if _, _, _, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2025-12-31", Symbol: "600000", Kind: "cash", CashPerShare: 0.5,
	}, "2026-06-01"); err == nil {
		t.Fatal("行为日期早于建仓日时应拒绝")
	}
	if _, _, _, err := BuildCorporateAction(pos, account, CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "unknown", CashPerShare: 0.5,
	}, "2026-06-01"); err == nil {
		t.Fatal("未知类型应拒绝")
	}
}

func TestDeskCorporateActionPersistsAndUndo(t *testing.T) {
	dir := t.TempDir()
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatal(err)
	}
	pos := testPosition()
	if err := desk.store.UpsertPosition(pos); err != nil {
		t.Fatal(err)
	}
	before := desk.store.Account(desk.settings.Capital)
	if err := desk.store.SaveAccount(before); err != nil {
		t.Fatal(err)
	}
	action, message, err := desk.ApplyCorporateAction(CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "cash", CashPerShare: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if action.ID <= 0 || message == "" {
		t.Fatalf("公司行为 = %+v message=%s", action, message)
	}
	if got := desk.store.CorporateActions(10); len(got) != 1 {
		t.Fatalf("公司行为条数 = %d", len(got))
	}
	state := desk.LoadState()
	if len(state.Actions) != 1 || state.Actions[0].Kind != ActionCashDividend {
		t.Fatalf("首屏公司行为 = %+v", state.Actions)
	}
	if got := desk.store.Account(desk.settings.Capital).Cash; math.Abs(got-(before.Cash+500)) > 1e-9 {
		t.Fatalf("分红后现金 = %v，应为 %v", got, before.Cash+500)
	}
	reopened, err := NewDesk(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.CorporateActions(10); len(got) != 1 || got[0].ID != action.ID {
		t.Fatalf("重新打开后公司行为 = %+v", got)
	}
	if got := reopened.store.Account(reopened.settings.Capital).Cash; math.Abs(got-(before.Cash+500)) > 1e-9 {
		t.Fatalf("重新打开后现金 = %v，应为 %v", got, before.Cash+500)
	}
	if _, _, err := desk.ApplyCorporateAction(CorporateActionInput{
		Date: "2026-06-01", Symbol: "600000", Kind: "cash", CashPerShare: 0.5,
	}); err == nil {
		t.Fatal("同一天同类型公司行为不能重复录入")
	}
	if _, err := desk.UndoLast(); err != nil {
		t.Fatal(err)
	}
	if got := desk.store.Account(desk.settings.Capital).Cash; math.Abs(got-before.Cash) > 1e-9 {
		t.Fatalf("撤销后现金 = %v，应为 %v", got, before.Cash)
	}
	if restored, exists := desk.store.Position("600000"); !exists {
		t.Fatalf("撤销后持仓应恢复: %+v", restored)
	}
}
