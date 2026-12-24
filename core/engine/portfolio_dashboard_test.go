package engine

import (
	"math"
	"testing"
	"time"
)

func correlatedTestFrame(symbol string, n int, beta float64) *Frame {
	f := NewFrame(symbol)
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.Local)
	close := 10.0
	for i := 0; i < n; i++ {
		common := 0.01*math.Sin(float64(i)/4) + 0.004*math.Cos(float64(i)/9)
		idiosyncratic := 0.002 * math.Sin(float64(i)/2.3)
		close *= 1 + beta*common + idiosyncratic
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close*0.999)
		f.High = append(f.High, close*1.003)
		f.Low = append(f.Low, close*0.997)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, 10_000_000)
	}
	return addIndicators(f)
}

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

func TestCorrelationClustersAndExposure(t *testing.T) {
	a := correlatedTestFrame("600001", 90, 1.0)
	b := correlatedTestFrame("600002", 90, 0.98)
	c := correlatedTestFrame("600003", 90, -1.0)
	frames := map[string]*Frame{"600001": a, "600002": b, "600003": c}
	ids := correlationClusters(frames, []string{"600001", "600002", "600003"}, 60, 0.8)
	if ids["600001"] != ids["600002"] {
		t.Fatalf("高相关标的没有并簇: %+v", ids)
	}
	if ids["600001"] == ids["600003"] {
		t.Fatalf("负相关标的被错误并簇: %+v", ids)
	}

	s := DefaultSettings()
	s.DataDir = t.TempDir()
	positions := []Position{
		{Symbol: "600001", Name: "甲", Sector: "A", Qty: 1000, LastPrice: a.Last("close"), EntryPrice: 10, Stop: 9},
		{Symbol: "600002", Name: "乙", Sector: "B", Qty: 1000, LastPrice: b.Last("close"), EntryPrice: 10, Stop: 9},
		{Symbol: "600003", Name: "丙", Sector: "C", Qty: 1000, LastPrice: c.Last("close"), EntryPrice: 10, Stop: 9},
	}
	rows := clusterExposure(positions, nil, frames, 100000, s)
	if len(rows) != 1 || len(rows[0].Symbols) != 2 {
		t.Fatalf("高相关簇 = %+v，想要一个两票簇", rows)
	}
}

func TestSelectEntriesBlocksIlliquidOrder(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.MinEV = 0
	s.MinR = 1.0
	s.MinStopPct = 0.02
	s.MaxStopPct = 0.08
	s.TopN = 5
	s.MaxNewPerDay = 5
	s.MaxPositions = 5
	s.MaxGross = 1
	s.MaxSector = 1
	s.CashFloor = 0
	s.LiquidityMaxPct = 0.0001 // 0.01%，强制拦截
	frames := map[string]*Frame{"002236": syntheticFrame("002236", 140)}
	signals := []Signal{{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Strategy: "trend",
		Score: 90, Price: 10, Stop: 9.5, Target: 12, Sleeve: SleeveStock,
	}}
	account := Account{Cash: 100000, LastEquity: 100000}
	market := MarketState{Trend: "uptrend", Scale: 1, AllowNew: true}
	entries, blocked := SelectEntries(signals, frames, nil, account, market, s, nil, nil, nil, "")
	if len(entries) != 0 {
		t.Fatalf("流动性不足仍放行: %+v", entries)
	}
	if len(blocked) == 0 {
		t.Fatal("缺少流动性拦截原因")
	}
}

func TestAverageAmountAndLiquidity(t *testing.T) {
	f := NewFrame("600001")
	for i := 0; i < 25; i++ {
		f.Dates = append(f.Dates, time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local).AddDate(0, 0, i))
		f.Close = append(f.Close, 10)
		f.Amount = append(f.Amount, float64(1_000_000+i*100_000))
	}
	avg := averageAmount(f, 20)
	want := 0.0
	for i := 5; i < 25; i++ {
		want += float64(1_000_000 + i*100_000)
	}
	want /= 20
	if math.Abs(avg-want) > 1 {
		t.Fatalf("averageAmount = %.0f, want %.0f", avg, want)
	}
	if got := liquidityPct(50_000, avg); math.Abs(got-50_000/avg*100) > 0.01 {
		t.Fatalf("liquidityPct = %.2f", got)
	}
}
