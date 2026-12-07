package engine

import (
	"math"
	"testing"
)

// flatPriceFrame 构造一段价格恒定的日线，用来验证“止损是否触发”。
// 恒定价格不会产生趋势/区间/时间止损，只留下止损与目标两类判定。
func flatPriceFrame(symbol string, price float64, n int) *Frame {
	f := NewFrame(symbol)
	start := dateOnly(Now()).AddDate(0, 0, -(n - 1))
	for i := 0; i < n; i++ {
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, price)
		f.High = append(f.High, price*1.01)
		f.Low = append(f.Low, price*0.99)
		f.Close = append(f.Close, price)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, price*1_000_000)
	}
	return addIndicators(f)
}

func sellStore(t *testing.T, pos Position) (*Store, Settings) {
	t.Helper()
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := st.UpsertPosition(pos); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}
	return st, s
}

func baseHolding() Position {
	return Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 500,
		AvgCost: 19.9, EntryPrice: 20, CostTotal: 9950, Stop: 18, Target: 24,
		Strategy: "manual", LastPrice: 19,
	}
}

// 亏损减仓不应把止损抬到成本：那会让下一份计划直接清掉剩余仓位。
func TestPartialSellBelowCostKeepsStop(t *testing.T) {
	f := flatPriceFrame("002236", 19, 40)
	today := DateText(f.Dates[f.Len()-1])
	pos := baseHolding()
	pos.OpenedOn = DateText(f.Dates[f.Len()-2])

	st, s := sellStore(t, pos)
	ok, msg := recordSell(st, s, []Watch{{Symbol: "002236", Name: "大华股份"}},
		[]string{"卖", "大华股份", "200", "19"}, today)
	if !ok {
		t.Fatalf("部分卖出失败: %s", msg)
	}

	got, ok := st.Position("002236")
	if !ok {
		t.Fatal("剩余仓位丢了")
	}
	if got.Qty != 300 {
		t.Fatalf("剩余股数 = %d，想要 300", got.Qty)
	}
	if math.Abs(got.AvgCost-19.9) > 1e-9 {
		t.Fatalf("每股成本 = %.4f，部分卖出后应保持不变", got.AvgCost)
	}
	if math.Abs(got.Stop-18) > 1e-9 {
		t.Fatalf("止损 = %.2f，亏损减仓不应上移", got.Stop)
	}
	if got.HalfTaken {
		t.Fatal("亏损减仓不应标记为已按目标减仓")
	}
	if got.Target != 24 {
		t.Fatalf("目标价 = %.2f，不应自动改写", got.Target)
	}

	// 关键回归：现价 19 高于止损 18，下一份计划不应清仓。
	orders := PlanExits(map[string]*Frame{"002236": f}, []Position{got}, s)
	if len(orders) != 0 {
		t.Fatalf("亏损减仓后下一份计划仍要卖出: %+v", orders)
	}
}

// 盈利减仓保持原行为：切到保本止损并启用移动止损。
func TestPartialSellAboveCostArmsBreakEven(t *testing.T) {
	f := flatPriceFrame("002236", 20.5, 40)
	today := DateText(f.Dates[f.Len()-1])
	pos := baseHolding()
	pos.OpenedOn = DateText(f.Dates[f.Len()-2])

	st, s := sellStore(t, pos)
	ok, msg := recordSell(st, s, []Watch{{Symbol: "002236", Name: "大华股份"}},
		[]string{"卖", "大华股份", "200", "20.5"}, today)
	if !ok {
		t.Fatalf("部分卖出失败: %s", msg)
	}

	got, ok := st.Position("002236")
	if !ok {
		t.Fatal("剩余仓位丢了")
	}
	if got.Qty != 300 {
		t.Fatalf("剩余股数 = %d，想要 300", got.Qty)
	}
	if math.Abs(got.Stop-20) > 1e-9 {
		t.Fatalf("止损 = %.2f，盈利减仓应抬到成本 20", got.Stop)
	}
	if !got.HalfTaken {
		t.Fatal("盈利减仓应标记为已按目标减仓，启用移动止损")
	}
}
