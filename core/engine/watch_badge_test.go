package engine

import "testing"

func TestWatchlistExposesT0AndRiskClass(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatal(err)
	}
	bySymbol := map[string]Watch{}
	for _, w := range desk.LoadState().Watchlist {
		bySymbol[w.Symbol] = w
	}
	cases := []struct {
		symbol string
		t0     bool
		risk   ETFRiskClass
	}{
		{"518880", true, ETFRiskDefensive},
		{"513100", true, ETFRiskCrossBorderEquity},
		{"510880", false, ETFRiskDomesticEquity},
		{"600036", false, ETFRiskNone},
		{"002236", false, ETFRiskNone},
	}
	for _, c := range cases {
		w, ok := bySymbol[c.symbol]
		if !ok {
			t.Fatalf("默认自选缺少 %s", c.symbol)
		}
		if w.T0 != c.t0 || w.RiskClass != c.risk {
			t.Errorf("%s(%s) t0=%v risk=%q want %v/%q", w.Name, w.Symbol, w.T0, w.RiskClass, c.t0, c.risk)
		}
	}
	// Watchlist() 接口同样返回派生字段。
	raw := map[string]Watch{}
	for _, w := range desk.Watchlist() {
		raw[w.Symbol] = w
	}
	if !raw["513100"].T0 || raw["510880"].T0 {
		t.Fatalf("Watchlist() 应带 T+0/T+1: 513100=%+v 510880=%+v", raw["513100"], raw["510880"])
	}
}

func TestSignalCardExposesT0AndRiskClass(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	saveCache(s, recentFrame("000300", 260))
	saveCache(s, recentFrame("510880", 260))
	saveCache(s, recentFrame("513100", 260))
	desk, err := NewDesk(dir)
	if err != nil {
		t.Fatal(err)
	}
	card, err := desk.Card("510880", false)
	if err != nil {
		t.Fatal(err)
	}
	if card.Sector != "ETF-红利" || card.T0 || card.RiskClass != ETFRiskDomesticEquity {
		t.Fatalf("红利ETF 信号卡字段不对: %+v", card)
	}
	card2, err := desk.Card("513100", false)
	if err != nil {
		t.Fatal(err)
	}
	if !card2.T0 || card2.RiskClass != ETFRiskCrossBorderEquity {
		t.Fatalf("纳指ETF 信号卡字段不对: %+v", card2)
	}
}
