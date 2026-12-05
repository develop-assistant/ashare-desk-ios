package engine

import (
	"math"
	"testing"
)

func TestPortfolioRiskBudgetAndContribution(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	stock := syntheticFrame("002236", 140)
	etf := syntheticFrame("510300", 140)
	index := syntheticFrame("000300", 140)
	frames := map[string]*Frame{"002236": stock, "510300": etf}

	positions := []Position{{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 1000,
		AvgCost: 10, EntryPrice: 10, Stop: 9, LastPrice: stock.Last("close"),
	}}
	entries := []Order{{
		Symbol: "510300", Name: "沪深300ETF", Sector: "宽基", Side: "BUY",
		Qty: 1000, RefPrice: etf.Last("close"), Stop: etf.Last("close") * 0.95,
		RiskCash: 500,
	}}
	risk := AssessPortfolio(positions, entries, frames, index, 100000, s, nil, -0.05)

	if risk.RiskBudget <= 0 {
		t.Fatalf("风险预算未计算: %+v", risk)
	}
	if len(risk.Positions) != 2 {
		t.Fatalf("单票风险行 = %d，想要 2", len(risk.Positions))
	}
	if len(risk.Sleeves) < 2 {
		t.Fatalf("袖套暴露 = %+v，想要股票和 ETF", risk.Sleeves)
	}
	if risk.TopWeightPct <= 0 || risk.TopName == "" {
		t.Fatalf("集中度未计算: top=%q %.2f", risk.TopName, risk.TopWeightPct)
	}
	share := 0.0
	for _, row := range risk.Positions {
		share += row.RiskSharePct
	}
	if math.Abs(share-100) > 0.5 {
		t.Fatalf("风险贡献合计 = %.2f，想要 100", share)
	}
}
