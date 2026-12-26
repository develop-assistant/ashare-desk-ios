package engine

import (
	"math"
	"testing"
	"time"
)

func TestInstrumentRules(t *testing.T) {
	cases := []struct {
		symbol    string
		name      string
		board     Board
		isFund    bool
		st        bool
		t0        bool
		stampFree bool
		lot       int
		step      int
		limit     float64
	}{
		{"600000", "浦发银行", BoardMain, false, false, false, false, 100, 100, 0.10},
		{"600000", "ST浦发", BoardMain, false, true, false, false, 100, 100, 0.05},
		{"300750", "宁德时代", BoardChiNext, false, false, false, false, 100, 100, 0.20},
		{"300750", "ST宁德", BoardChiNext, false, true, false, false, 100, 100, 0.20},
		{"688981", "中芯国际", BoardSTAR, false, false, false, false, 200, 200, 0.20},
		{"688981", "*ST中芯", BoardSTAR, false, true, false, false, 200, 200, 0.20},
		{"830799", "北交样例", BoardBSE, false, false, false, false, 100, 1, 0.30},
		{"920001", "北交新股", BoardBSE, false, false, false, false, 100, 1, 0.30},
		{"510300", "沪深300ETF", BoardFund, true, false, false, true, 100, 100, 0.10},
		{"513100", "纳指ETF", BoardFund, true, false, true, true, 100, 100, 0.10},
		{"511010", "国债ETF", BoardFund, true, false, true, true, 100, 100, 0.10},
		{"518880", "黄金ETF", BoardFund, true, false, true, true, 100, 100, 0.10},
		{"159915", "创业板ETF", BoardFund, true, false, false, true, 100, 100, 0.10},
		{"159920", "恒生ETF", BoardFund, true, false, true, true, 100, 100, 0.10},
		{"159934", "黄金ETF", BoardFund, true, false, true, true, 100, 100, 0.10},
	}
	for _, item := range cases {
		got := InstrumentFor(item.symbol, item.name)
		if got.Board != item.board || got.IsFund != item.isFund || got.IsST != item.st ||
			got.T0 != item.t0 || got.StampFree != item.stampFree ||
			got.Lot != item.lot || got.Step != item.step ||
			math.Abs(got.LimitRate-item.limit) > 1e-9 {
			t.Errorf("%s(%s) = %+v, want board=%s fund=%v st=%v t0=%v stampFree=%v lot=%d step=%d limit=%v",
				item.symbol, item.name, got, item.board, item.isFund, item.st, item.t0,
				item.stampFree, item.lot, item.step, item.limit)
		}
	}
}

func TestPriceLimitAndNewListing(t *testing.T) {
	upper, lower, rate, noLimit := PriceLimit("600000", "浦发银行", 10.03, 100)
	if noLimit || math.Abs(rate-0.10) > 1e-9 || math.Abs(upper-11.03) > 1e-9 || math.Abs(lower-9.03) > 1e-9 {
		t.Fatalf("主板涨跌停 = %v %v %v %v", upper, lower, rate, noLimit)
	}
	upper, lower, _, _ = PriceLimit("600000", "ST浦发", 10.00, 100)
	if math.Abs(upper-10.50) > 1e-9 || math.Abs(lower-9.50) > 1e-9 {
		t.Fatalf("ST涨跌停 = %v %v", upper, lower)
	}
	upper, lower, _, _ = PriceLimit("300750", "ST宁德", 10.00, 100)
	if math.Abs(upper-12.00) > 1e-9 || math.Abs(lower-8.00) > 1e-9 {
		t.Fatalf("创业板ST涨跌停 = %v %v", upper, lower)
	}
	upper, lower, _, _ = PriceLimit("830799", "北交样例", 10.00, 100)
	if math.Abs(upper-13.00) > 1e-9 || math.Abs(lower-7.00) > 1e-9 {
		t.Fatalf("北交所涨跌停 = %v %v", upper, lower)
	}
	if _, _, rate, noLimit := PriceLimit("600000", "浦发银行", 10, 3); !noLimit || rate != 0 {
		t.Fatalf("主板新股前5日应无涨跌幅限制")
	}
	if _, _, rate, noLimit := PriceLimit("600000", "浦发银行", 10, 6); noLimit || math.Abs(rate-0.10) > 1e-9 {
		t.Fatalf("主板上市第6日应恢复10%%限制")
	}
	if _, _, _, noLimit := PriceLimit("830799", "北交样例", 10, 1); !noLimit {
		t.Fatalf("北交所首日应无涨跌幅限制")
	}
	if _, _, rate, noLimit := PriceLimit("830799", "北交样例", 10, 2); noLimit || math.Abs(rate-0.30) > 1e-9 {
		t.Fatalf("北交所第2日应恢复30%%限制")
	}
	if _, _, rate, noLimit := PriceLimit("510300", "沪深300ETF", 10, 2); noLimit || math.Abs(rate-0.10) > 1e-9 {
		t.Fatalf("ETF 不按新股规则处理")
	}
}

func TestLotAndZeroShareRules(t *testing.T) {
	if !ValidBuyQty("688981", 200) || ValidBuyQty("688981", 100) {
		t.Fatal("科创板必须按 200 股整数倍买入")
	}
	if !ValidBuyQty("830799", 150) || ValidBuyQty("830799", 99) {
		t.Fatal("北交所最低 100 股，之后可按 1 股递增")
	}
	if ValidBuyQty("600000", 150) {
		t.Fatal("主板买入必须是 100 股整数倍")
	}
	if ValidSellQty("600000", 150, 50) {
		t.Fatal("这套账本更保守：零股只能随全部持仓一起卖")
	}
	if !ValidSellQty("600000", 150, 100) || !ValidSellQty("600000", 150, 150) {
		t.Fatal("整手可以拆分卖出，全部持仓可以一次卖完")
	}
	if ValidSellQty("600000", 200, 50) {
		t.Fatal("不是全部持仓时不能卖零股")
	}
	if !ValidSellQty("830799", 150, 120) || ValidSellQty("830799", 150, 50) {
		t.Fatal("北交所卖出最低 100 股，余额不足 100 股才允许一次性卖出")
	}
	if RoundLot("600000", 288) != 200 || RoundLot("688981", 299) != 200 || RoundLot("830799", 288) != 288 {
		t.Fatal("整手取整不符合板块规则")
	}
}

func TestT1AndT0Rules(t *testing.T) {
	today := "2026-12-05"
	yesterday := "2026-12-04"
	stock := Position{Symbol: "600000", Name: "浦发银行", Qty: 100, OpenedOn: today}
	if CanSellOn(stock, today) {
		t.Fatal("股票 T+1，当天买入当天不能卖")
	}
	stock.OpenedOn = yesterday
	if !CanSellOn(stock, today) {
		t.Fatal("昨天买入的股票今天可以卖")
	}
	etfT0 := Position{Symbol: "513100", Name: "纳指ETF", Qty: 100, OpenedOn: today}
	if !CanSellOn(etfT0, today) {
		t.Fatal("跨境 ETF 是 T+0")
	}
	etfT1 := Position{Symbol: "510300", Name: "沪深300ETF", Qty: 100, OpenedOn: today}
	if CanSellOn(etfT1, today) {
		t.Fatal("股票型 ETF 是 T+1")
	}
}

func TestTradingCostEtfAndHistoricalRates(t *testing.T) {
	s := DefaultSettings()
	if got := TradingCostFor("BUY", "600000", 10, 1000, s); math.Abs(got-2) > 1e-9 {
		t.Fatalf("股票买入费 = %v，应为佣金1+过户费1", got)
	}
	if got := TradingCostFor("SELL", "600000", 10, 1000, s); math.Abs(got-7) > 1e-9 {
		t.Fatalf("股票卖出费 = %v，应为佣金1+印花税5+过户费1", got)
	}
	if got := TradingCostFor("BUY", "510300", 10, 1000, s); math.Abs(got-1) > 1e-9 {
		t.Fatalf("ETF 买入只收佣金 = %v", got)
	}
	if got := TradingCostFor("SELL", "510300", 10, 1000, s); math.Abs(got-1) > 1e-9 {
		t.Fatalf("ETF 卖出免印花税和过户费 = %v", got)
	}

	beforeCut := time.Date(2023, 8, 1, 0, 0, 0, 0, time.Local)
	afterCut := time.Date(2023, 8, 28, 0, 0, 0, 0, time.Local)
	if got := TradingCostAt("SELL", "600000", 10, 1000, s, beforeCut); math.Abs(got-12) > 1e-9 {
		t.Fatalf("2023-08-28 前印花税应为0.1%%，卖出费=%v", got)
	}
	if got := TradingCostAt("SELL", "600000", 10, 1000, s, afterCut); math.Abs(got-7) > 1e-9 {
		t.Fatalf("2023-08-28 起印花税应为0.05%%，卖出费=%v", got)
	}
	if got := TradingCostAt("SELL", "510300", 10, 1000, s, beforeCut); math.Abs(got-1) > 1e-9 {
		t.Fatalf("ETF 任何时点都免印花税，卖出费=%v", got)
	}

	beforeTransferCut := time.Date(2022, 4, 1, 0, 0, 0, 0, time.Local)
	afterTransferCut := time.Date(2022, 4, 29, 0, 0, 0, 0, time.Local)
	oldFee := TradingCostAt("BUY", "600000", 10, 100_000, s, beforeTransferCut)
	newFee := TradingCostAt("BUY", "600000", 10, 100_000, s, afterTransferCut)
	if !(oldFee > newFee) {
		t.Fatalf("过户费下调后买入费应更低：old=%v new=%v", oldFee, newFee)
	}
}

func TestDividendTaxRates(t *testing.T) {
	cases := []struct {
		opened string
		sold   string
		rate   float64
		ok     bool
	}{
		{"2026-01-01", "2026-01-20", 0.20, true},
		{"2026-01-01", "2026-02-01", 0.20, true}, // 含1个月
		{"2026-01-01", "2026-02-02", 0.10, true},
		{"2026-01-01", "2026-12-31", 0.10, true},
		{"2026-01-01", "2027-01-01", 0.10, true}, // 含1年
		{"2026-01-01", "2027-01-02", 0.00, true},
	}
	for _, item := range cases {
		rate, ok := DividendTaxRate("600000", item.opened, item.sold)
		if ok != item.ok || math.Abs(rate-item.rate) > 1e-9 {
			t.Errorf("%s→%s rate=%v ok=%v want %v/%v", item.opened, item.sold, rate, ok, item.rate, item.ok)
		}
	}
	if rate, ok := DividendTaxRate("510300", "2026-01-01", "2026-01-02"); !ok || rate != 0 {
		t.Fatal("场内基金分红暂免个人所得税")
	}
	if _, ok := DividendTaxRate("600000", "", "2026-01-02"); ok {
		t.Fatal("持有期未知时应返回 ok=false")
	}
}

func TestSettleDividendTax(t *testing.T) {
	pos := Position{
		Symbol: "600000", Name: "浦发银行", Qty: 1000, OpenedOn: "2026-01-01",
		DividendGross: 500,
	}
	tax, note := SettleDividendTax(&pos, 500, "2026-01-20")
	if math.Abs(tax-50) > 1e-9 || note == "" {
		t.Fatalf("卖出500股应补扣20%%股息税50元，tax=%v note=%s", tax, note)
	}
	if math.Abs(pos.DividendGross-250) > 1e-9 {
		t.Fatalf("剩余股息税基 = %v，应为250", pos.DividendGross)
	}
	tax, _ = SettleDividendTax(&pos, 500, "2027-02-01")
	if tax != 0 {
		t.Fatalf("持有超过1年应免股息税，tax=%v", tax)
	}

	unknown := Position{Symbol: "600000", Name: "浦发银行", Qty: 100, DividendGross: 10}
	tax, note = SettleDividendTax(&unknown, 100, "2026-01-20")
	if tax != 0 || note == "" {
		t.Fatalf("持有期未知时应提示不自动扣税，tax=%v note=%s", tax, note)
	}
}

func TestBoardAllowedChiNextAndSTAR(t *testing.T) {
	s := DefaultSettings()
	if s.AllowChiNext || s.AllowSTAR {
		t.Fatalf("默认应关闭创业板/科创板权限: chinext=%v star=%v", s.AllowChiNext, s.AllowSTAR)
	}
	if ok, _ := BoardAllowed("300750", "宁德时代", s); ok {
		t.Fatal("默认设置下 300 股票应被拦截")
	}
	if ok, _ := BoardAllowed("688981", "中芯国际", s); ok {
		t.Fatal("默认设置下 688 股票应被拦截")
	}

	s.AllowChiNext = false
	s.AllowSTAR = false

	if ok, _ := BoardAllowed("600036", "招商银行", s); !ok {
		t.Fatal("主板股票应允许")
	}
	if ok, _ := BoardAllowed("518880", "黄金ETF", s); !ok {
		t.Fatal("普通黄金 ETF 应允许")
	}
	if ok, _ := BoardAllowed("512480", "半导体ETF", s); !ok {
		t.Fatal("上交所行业 ETF 不应被误判为科创板主题")
	}
	if ok, _ := BoardAllowed("300750", "宁德时代", s); ok {
		t.Fatal("关闭创业板后 300 股票应被拦截")
	}
	if ok, _ := BoardAllowed("159915", "创业板ETF", s); ok {
		t.Fatal("关闭创业板后创业板 ETF 应被拦截")
	}
	if ok, _ := BoardAllowed("159915", "159915", s); ok {
		t.Fatal("关闭创业板后无名称的 159915 也应被拦截")
	}
	if ok, _ := BoardAllowed("688981", "中芯国际", s); ok {
		t.Fatal("关闭科创板后 688 股票应被拦截")
	}
	if ok, _ := BoardAllowed("588000", "科创50ETF", s); ok {
		t.Fatal("关闭科创板后 588 ETF 应被拦截")
	}
}

func TestCrossBorderEquityFundClassification(t *testing.T) {
	cases := []struct {
		symbol string
		name   string
		want   bool
	}{
		{"513100", "纳指ETF", true},
		{"513500", "标普500ETF", true},
		{"159920", "恒生ETF", true},
		{"513050", "中概互联ETF", true},
		{"518880", "黄金ETF", false},
		{"511010", "国债ETF", false},
		{"159985", "豆粕ETF", false},
		{"510880", "红利ETF", false},
		{"512480", "半导体ETF", false},
		{"600036", "招商银行", false},
	}
	for _, c := range cases {
		if got := isCrossBorderEquityFund(c.symbol, c.name); got != c.want {
			t.Errorf("%s(%s) 跨境权益分类=%v want %v", c.name, c.symbol, got, c.want)
		}
	}
}

func TestETFRiskClassSeparateFromT0(t *testing.T) {
	cases := []struct {
		symbol string
		name   string
		t0     bool
		risk   ETFRiskClass
	}{
		{"518880", "黄金ETF", true, ETFRiskDefensive},
		{"511010", "国债ETF", true, ETFRiskDefensive},
		{"159985", "豆粕ETF", true, ETFRiskDefensive},
		{"159985", "159985", true, ETFRiskDefensive},
		{"159980", "有色期货ETF", true, ETFRiskDefensive},
		{"159980", "159980", true, ETFRiskDefensive},
		{"513100", "纳指ETF", true, ETFRiskCrossBorderEquity},
		{"513500", "标普500ETF", true, ETFRiskCrossBorderEquity},
		{"159920", "恒生ETF", true, ETFRiskCrossBorderEquity},
		{"159920", "159920", true, ETFRiskCrossBorderEquity},
		{"513050", "中概互联ETF", true, ETFRiskCrossBorderEquity},
		{"510300", "沪深300ETF", false, ETFRiskDomesticEquity},
		{"510880", "红利ETF", false, ETFRiskDomesticEquity},
		{"512480", "半导体ETF", false, ETFRiskDomesticEquity},
		{"512400", "有色金属ETF", false, ETFRiskDomesticEquity}, // 股票型有色 ETF 是 T+1，不能按“有色”误判成 T+0
		{"512400", "有色金属", false, ETFRiskDomesticEquity},
		{"159881", "有色60ETF", false, ETFRiskDomesticEquity},
		{"159915", "创业板ETF", false, ETFRiskDomesticEquity},
		{"159999", "159999", false, ETFRiskDomesticEquity}, // 无法确认时按国内权益保守处理
		{"600036", "招商银行", false, ETFRiskNone},
	}
	for _, c := range cases {
		inst := InstrumentFor(c.symbol, c.name)
		if inst.T0 != c.t0 || inst.RiskClass != c.risk {
			t.Errorf("%s(%s) t0=%v risk=%q，想要 t0=%v risk=%q",
				c.name, c.symbol, inst.T0, inst.RiskClass, c.t0, c.risk)
		}
		if c.risk == ETFRiskDefensive || c.risk == ETFRiskCrossBorderEquity {
			if !c.risk.Independent() {
				t.Errorf("%s(%s) 应可独立于沪深300评估", c.name, c.symbol)
			}
		} else if c.risk.Independent() {
			t.Errorf("%s(%s) 不应独立于沪深300评估", c.name, c.symbol)
		}
	}
}
