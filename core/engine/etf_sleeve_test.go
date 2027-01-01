package engine

import (
	"math"
	"strings"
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

func bearIndexFrame(n int) *Frame {
	f := NewFrame("000300")
	start := syntheticFrame("x", 2).Dates[0]
	for i := 0; i < n; i++ {
		close := 5000.0 - 4.0*float64(i)
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close+5)
		f.High = append(f.High, close+10)
		f.Low = append(f.Low, close-10)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 1_000_000)
		f.Amount = append(f.Amount, close*1_000_000)
	}
	return addIndicators(f)
}

func bullFrame(symbol string, n int) *Frame {
	f := NewFrame(symbol)
	start := syntheticFrame("x", 2).Dates[0]
	for i := 0; i < n; i++ {
		close := 5.0 + 0.025*float64(i) + 0.35*math.Sin(float64(i)/3)
		f.Dates = append(f.Dates, start.AddDate(0, 0, i))
		f.Open = append(f.Open, close-0.02)
		f.High = append(f.High, close+0.12)
		f.Low = append(f.Low, close-0.12)
		f.Close = append(f.Close, close)
		f.Volume = append(f.Volume, 5_000_000)
		f.Amount = append(f.Amount, close*5_000_000)
	}
	return addIndicators(f)
}

func TestDecideAllowsIndependentT0ETFDuringBearMarket(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.MinEV = 0
	s.MinR = 1.0
	index := bearIndexFrame(260)
	if m := MarketFromIndex(index); m.AllowNew {
		t.Fatalf("测试指数应处于空头停开仓状态: %+v", m)
	}
	gold := bullFrame("518880", 260)
	hs300etf := bullFrame("510300", 260)
	stock := bullFrame("600036", 260)
	frames := map[string]*Frame{
		"518880": gold,
		"510300": hs300etf,
		"600036": stock,
	}
	watchlist := []Watch{
		{Symbol: "518880", Name: "黄金ETF", Exchange: "sh", Sector: "ETF-黄金", Sleeve: SleeveETF},
		{Symbol: "510300", Name: "沪深300ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
		{Symbol: "600036", Name: "招商银行", Exchange: "sh", Sector: "金融"},
	}
	res := Decide(DecideArgs{
		Frames: frames, Index: index, Watchlist: watchlist,
		Account:  Account{Cash: 100000, PeakEquity: 100000, LastEquity: 100000},
		Settings: s, External: NoExternal(),
	})
	if len(res.Plan.Entries) != 1 || res.Plan.Entries[0].Symbol != "518880" {
		t.Fatalf("大盘熊市下应只放行独立 T+0 黄金 ETF，实际 entries=%+v blocked=%v", res.Plan.Entries, res.Plan.Blocked)
	}
	if !strings.Contains(res.Plan.MarketText, "仅放开独立 T+0 ETF 袖套") {
		t.Fatalf("仅独立 ETF 放行时市场文案应与计划一致: %q", res.Plan.MarketText)
	}

	// 若账户自身触发回撤熔断，独立 ETF 也必须停止开仓。
	halted := Decide(DecideArgs{
		Frames: frames, Index: index, Watchlist: watchlist,
		Account:  Account{Cash: 80000, PeakEquity: 100000, LastEquity: 80000},
		Settings: s, External: NoExternal(),
	})
	if len(halted.Plan.Entries) != 0 || halted.Plan.AllowNew {
		t.Fatalf("账户触发回撤熔断时独立 ETF 也必须停手: entries=%+v", halted.Plan.Entries)
	}
}

func TestDecideBlocksCrossBorderEquityETFOnExternalCrash(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.MinEV = 0
	s.MinR = 1.0
	index := bullFrame("000300", 260)
	if m := MarketFromIndex(index); !m.AllowNew {
		t.Fatalf("测试指数应允许正常开仓: %+v", m)
	}
	frames := map[string]*Frame{
		"513100": bullFrame("513100", 260),
		"518880": bullFrame("518880", 260),
	}
	watchlist := []Watch{
		{Symbol: "513100", Name: "纳指ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
		{Symbol: "518880", Name: "黄金ETF", Exchange: "sh", Sector: "ETF-黄金", Sleeve: SleeveETF},
	}
	ext := AssessOverseas(map[string]float64{"恒生": -0.022, "标普": -0.019})
	if !ext.BlockProTrend {
		t.Fatalf("测试外盘应触发 BlockProTrend: %+v", ext)
	}
	res := Decide(DecideArgs{
		Frames: frames, Index: index, Watchlist: watchlist,
		Account:  Account{Cash: 100000, PeakEquity: 100000, LastEquity: 100000},
		Settings: s, External: ext,
	})
	got := map[string]bool{}
	for _, e := range res.Plan.Entries {
		got[e.Symbol] = true
	}
	if got["513100"] {
		t.Fatalf("外盘剧烈走弱时跨境权益 ETF 不应生成趋势买入: entries=%+v", res.Plan.Entries)
	}
	if !got["518880"] {
		t.Fatalf("外盘剧烈走弱时防守型黄金 ETF 仍应可独立开仓: entries=%+v blocked=%v", res.Plan.Entries, res.Plan.Blocked)
	}
	found := false
	for _, item := range res.Plan.Blocked {
		if strings.Contains(item, "纳指ETF(513100)") && strings.Contains(item, "外盘走弱") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少跨境权益 ETF 的外盘拦截说明: %+v", res.Plan.Blocked)
	}
}

func TestETFTrendUsesRelaxedTimeStop(t *testing.T) {
	s := DefaultSettings()
	f := bullFrame("510880", 40)
	idx := f.Len() - 1
	// 保持在 MA60/MA20 上方且略微浮盈（< 1.5%），仅检查时间止损天数差异。
	f.Close[idx] = 10.05
	f.Ind["MA20"][idx] = 9.9
	f.Ind["MA60"][idx] = 9.5

	// 持有 15 个交易日：普通 swing/etf 会触发时间止损，但 etf_trend 需要 >= 22 个交易日。
	opened15 := DateText(f.Dates[idx-15])
	pos := Position{
		Symbol: "510880", Name: "红利ETF", Qty: 1000,
		EntryPrice: 10.0, Stop: 9.4, Target: 11.2,
		Strategy: "etf_trend", OpenedOn: opened15,
	}
	if exits := PlanExits(map[string]*Frame{"510880": f}, []Position{pos}, s); len(exits) != 0 {
		t.Fatalf("etf_trend 持有 15 个交易日不应被 12 日时间止损提前洗出: %+v", exits)
	}

	// 持有满 22 个交易日仍无明显盈利时才触发时间止损。
	pos.OpenedOn = DateText(f.Dates[idx-22])
	exits := PlanExits(map[string]*Frame{"510880": f}, []Position{pos}, s)
	if len(exits) != 1 || exits[0].ExitKind != "time" {
		t.Fatalf("etf_trend 持有满 22 个交易日仍滞涨时应触发时间止损: %+v", exits)
	}
}
