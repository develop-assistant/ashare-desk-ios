package engine

import (
	"strings"
	"testing"
)

func TestIntradayAlertsDistinguishT0AndT1(t *testing.T) {
	today := "2026-12-25"
	quote := Quote{Symbol: "518880", Price: 9.4, PrevClose: 10, Open: 10, High: 10.2, Low: 9.4}

	// T+0 ETF 当天买入也可当天卖，止损提醒应标明可当日手动处理。
	t0Pos := Position{Symbol: "518880", Name: "黄金ETF", Qty: 100, EntryPrice: 10, Stop: 9.5, Target: 12, OpenedOn: today}
	alerts := checkPositionAlerts([]Position{t0Pos}, map[string]Quote{"518880": quote}, today)
	if len(alerts) != 1 {
		t.Fatalf("T+0 持仓应收到 1 条止损提醒: %+v", alerts)
	}
	got := alerts[0]
	if got.Kind != "stop" || !got.T0 || !got.SellableToday || got.RiskClass != ETFRiskDefensive {
		t.Fatalf("T+0 止损提醒字段不对: %+v", got)
	}
	if !strings.Contains(got.Message, "T+0 可当日手动卖出") {
		t.Fatalf("T+0 止损提醒应说明可当日手动处理: %s", got.Message)
	}

	// T+1 ETF 当天买入不可卖，不能提示成当日可卖。
	t1Pos := Position{Symbol: "510300", Name: "沪深300ETF", Qty: 100, EntryPrice: 10, Stop: 9.5, Target: 12, OpenedOn: today}
	quote.Symbol = "510300"
	alerts = checkPositionAlerts([]Position{t1Pos}, map[string]Quote{"510300": quote}, today)
	if len(alerts) != 1 {
		t.Fatalf("T+1 持仓应收到 1 条止损提醒: %+v", alerts)
	}
	got = alerts[0]
	if got.Kind != "stop" || got.T0 || got.SellableToday || got.RiskClass != ETFRiskDomesticEquity {
		t.Fatalf("T+1 止损提醒字段不对: %+v", got)
	}
	if !strings.Contains(got.Message, "今日买入 T+1 不可卖") || strings.Contains(got.Message, "T+0 可当日") {
		t.Fatalf("T+1 当天买入提醒口径不对: %s", got.Message)
	}

	// 昨天买入的 T+1 ETF 今天可卖，仍按收盘确认、次日开盘执行。
	t1Pos.OpenedOn = "2026-12-24"
	alerts = checkPositionAlerts([]Position{t1Pos}, map[string]Quote{"510300": quote}, today)
	if len(alerts) != 1 || !alerts[0].SellableToday || alerts[0].T0 {
		t.Fatalf("T+1 昨日持仓字段不对: %+v", alerts)
	}
	if !strings.Contains(alerts[0].Message, "收盘价确认") {
		t.Fatalf("T+1 昨日持仓应保留收盘确认口径: %s", alerts[0].Message)
	}
}

func TestT0ProfitTrailAlert(t *testing.T) {
	today := "2026-12-25"
	pos := Position{
		Symbol: "518880", Name: "黄金ETF", Qty: 100,
		EntryPrice: 10, Stop: 9.5, Target: 13, OpenedOn: "2026-12-24",
	}
	quote := Quote{Symbol: "518880", Price: 10.5, PrevClose: 10.2, Open: 10.2, High: 11.2, Low: 10.1}

	alerts := checkPositionAlerts([]Position{pos}, map[string]Quote{"518880": quote}, today)
	if len(alerts) != 1 {
		t.Fatalf("T+0 ETF 应收到利润保护提醒: %+v", alerts)
	}
	got := alerts[0]
	if got.Kind != "t0_profit_trail" || !got.T0 || !got.SellableToday {
		t.Fatalf("T+0 利润保护提醒字段不对: %+v", got)
	}
	if !strings.Contains(got.Message, "回吐超过一半") || !strings.Contains(got.Message, "不自动卖出") {
		t.Fatalf("T+0 利润保护提醒文案不对: %s", got.Message)
	}

	// 回吐不足一半涨幅时不提醒，避免正常波动造成噪声。
	quote.Price = 11.0
	alerts = checkPositionAlerts([]Position{pos}, map[string]Quote{"518880": quote}, today)
	if len(alerts) != 0 {
		t.Fatalf("回吐不足一半涨幅不应提醒: %+v", alerts)
	}

	// 同样形态的 T+1 ETF 不触发 T+0 利润保护提醒。
	t1Pos := pos
	t1Pos.Symbol = "510300"
	t1Pos.Name = "沪深300ETF"
	quote = Quote{Symbol: "510300", Price: 10.5, PrevClose: 10.2, Open: 10.2, High: 11.2, Low: 10.1}
	alerts = checkPositionAlerts([]Position{t1Pos}, map[string]Quote{"510300": quote}, today)
	if len(alerts) != 0 {
		t.Fatalf("T+1 ETF 不应触发 T+0 利润保护提醒: %+v", alerts)
	}
}

func TestPendingAlertsCarryT0Rule(t *testing.T) {
	pending := []PendingOrder{
		{Symbol: "518880", Name: "黄金ETF", Side: "BUY", RefPrice: 10, Stop: 9.5},
		{Symbol: "510300", Name: "沪深300ETF", Side: "BUY", RefPrice: 10, Stop: 9.5},
	}
	quotes := map[string]Quote{
		"518880": {Symbol: "518880", Price: 10.8, PrevClose: 10.5, Open: 10.8},
		"510300": {Symbol: "510300", Price: 10.8, PrevClose: 10.5, Open: 10.8},
	}
	alerts := CheckPendingAlerts(pending, quotes, DefaultSettings())
	if len(alerts) != 2 {
		t.Fatalf("两只 ETF 都应触发开盘偏离提醒: %+v", alerts)
	}
	bySymbol := map[string]Alert{}
	for _, alert := range alerts {
		bySymbol[alert.Symbol] = alert
	}
	if got := bySymbol["518880"]; !got.T0 || got.RiskClass != ETFRiskDefensive {
		t.Fatalf("T+0 ETF 挂单提醒字段不对: %+v", got)
	}
	if got := bySymbol["510300"]; got.T0 || got.RiskClass != ETFRiskDomesticEquity {
		t.Fatalf("T+1 ETF 挂单提醒字段不对: %+v", got)
	}
}
