package engine

import (
	"math"
	"testing"
)

func TestSleeveOf(t *testing.T) {
	if got := SleeveOf("510300", "沪深300ETF"); got != SleeveETF {
		t.Fatalf("510300 = %q", got)
	}
	if got := SleeveOf("159915", "创业板ETF"); got != SleeveETF {
		t.Fatalf("159915 = %q", got)
	}
	if got := SleeveOf("002236", "大华股份"); got != SleeveStock {
		t.Fatalf("002236 = %q", got)
	}
}

func TestSelectEntriesETFSleeveCap(t *testing.T) {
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
	s.ETFMaxPct = 0.08
	s.ETFMaxPositions = 3

	frames := map[string]*Frame{
		"510300": syntheticFrame("510300", 140),
		"510500": syntheticFrame("510500", 140),
		"510880": syntheticFrame("510880", 140),
	}
	signals := []Signal{
		{Symbol: "510300", Name: "沪深300ETF", Sector: "宽基", Strategy: "etf_trend", Score: 90, Price: 10, Stop: 9.5, Target: 12, Sleeve: SleeveETF},
		{Symbol: "510500", Name: "中证500ETF", Sector: "科技", Strategy: "etf_trend", Score: 89, Price: 10, Stop: 9.5, Target: 12, Sleeve: SleeveETF},
		{Symbol: "510880", Name: "红利ETF", Sector: "红利", Strategy: "etf_trend", Score: 88, Price: 10, Stop: 9.5, Target: 12, Sleeve: SleeveETF},
	}
	account := Account{Cash: 100000, LastEquity: 100000}
	market := MarketState{Trend: "uptrend", Scale: 1, AllowNew: true}
	entries, blocked := SelectEntries(signals, frames, nil, account, market, s, nil, nil, nil, "")
	if len(entries) != 1 {
		t.Fatalf("ETF 袖套上限应只放行 1 笔，实际 %d: %+v；blocked=%v", len(entries), entries, blocked)
	}
	if entries[0].Sleeve != SleeveETF {
		t.Fatalf("袖套标记 = %q", entries[0].Sleeve)
	}
}

func TestETFTrendSignalHasSleeve(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	f := NewFrame("510300")
	start := syntheticFrame("x", 2).Dates[0]
	for i := 0; i < 220; i++ {
		close := 10 + 0.05*float64(i) + 0.4*math.Sin(float64(i)/3)
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close-0.05)
		f.High = append(f.High, close+0.15)
		f.Low = append(f.Low, close-0.18)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	sig := ETFTrendSignal(addIndicators(f), "510300", "沪深300ETF", "宽基", s)
	if sig == nil {
		t.Fatal("趋势 ETF 应产生信号")
	}
	if sig.Sleeve != SleeveETF {
		t.Fatalf("ETF 信号袖套 = %q", sig.Sleeve)
	}
	if sig.Strategy != "etf_trend" {
		t.Fatalf("策略 = %q", sig.Strategy)
	}
	if sig.Stop >= sig.Price || sig.Target <= sig.Price {
		t.Fatalf("止损/目标无效: %+v", sig)
	}
}

func TestETFTrendSignalRequiresOnePercentMomentum(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	f := NewFrame("510300")
	start := syntheticFrame("x", 2).Dates[0]
	for i := 0; i < 220; i++ {
		// 先缓涨后横盘微涨：最近 20 日涨幅仅约 0.4% (< 1.0%)，不应把 0.01 当成 1%。
		close := 10.0 + 0.03*float64(minInt(i, 195))
		if i > 195 {
			close += 0.003 * float64(i-195)
		}
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close-0.01)
		f.High = append(f.High, close+0.05)
		f.Low = append(f.Low, close-0.05)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	data := addIndicators(f)
	if pct20 := data.Last("PCT20"); pct20 <= 0.01 || pct20 >= 1.0 {
		t.Fatalf("测试数据构造不符合预期 PCT20=%.3f", pct20)
	}
	if sig := ETFTrendSignal(data, "510300", "沪深300ETF", "宽基", s); sig != nil {
		t.Fatalf("20日涨幅不足 1%% 不应触发 ETF 趋势信号: PCT20=%.3f sig=%+v", data.Last("PCT20"), sig)
	}
}

func TestETFTrendSignalAcceptsMomentumAboveOnePercent(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	f := NewFrame("510300")
	start := syntheticFrame("x", 2).Dates[0]
	for i := 0; i < 220; i++ {
		close := 10.0 + 0.012*float64(i) + 0.15*math.Sin(float64(i)/2.5)
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close-0.01)
		f.High = append(f.High, close+0.08)
		f.Low = append(f.Low, close-0.08)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	data := addIndicators(f)
	if pct20 := data.Last("PCT20"); pct20 <= 1.0 || pct20 >= 4.0 {
		t.Fatalf("测试数据构造不符合预期 PCT20=%.3f", pct20)
	}
	sig := ETFTrendSignal(data, "510300", "沪深300ETF", "宽基", s)
	if sig == nil {
		t.Fatalf("20日涨幅超过 1%% 且趋势向上时应触发 ETF 趋势信号: PCT20=%.3f", data.Last("PCT20"))
	}
	if sig.Strategy != "etf_trend" {
		t.Fatalf("策略 = %q", sig.Strategy)
	}
}
