package engine

import "testing"

func TestApplyQuotesToPositions(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.UpsertPosition(Position{
		Symbol: "600000", Name: "浦发银行", Qty: 100,
		AvgCost: 10, EntryPrice: 10, LastPrice: 10, CostTotal: 1000,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}
	if err := store.UpsertPosition(Position{
		Symbol: "000001", Name: "平安银行", Qty: 100,
		AvgCost: 8, EntryPrice: 8, LastPrice: 8, CostTotal: 800,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	updated := applyQuotesToPositions(store, map[string]Quote{
		"600000": {Symbol: "600000", Price: 11.2},
		"000001": {Symbol: "000001", Price: 0}, // 无效价格不写回
		"999999": {Symbol: "999999", Price: 5}, // 没有持仓，忽略
	})
	if updated != 1 {
		t.Fatalf("updated=%d want 1", updated)
	}

	pos, ok := store.Position("600000")
	if !ok || pos.LastPrice != 11.2 {
		t.Errorf("600000 last price=%v want 11.2", pos.LastPrice)
	}
	pos, ok = store.Position("000001")
	if !ok || pos.LastPrice != 8 {
		t.Errorf("000001 last price=%v want 8（无效报价不应覆盖）", pos.LastPrice)
	}
}
