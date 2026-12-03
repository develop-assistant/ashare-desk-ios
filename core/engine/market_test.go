package engine

import "testing"

func TestEastmoneySecID(t *testing.T) {
	cases := map[string]string{
		"600938": "1.600938", // 上海
		"601318": "1.601318",
		"000333": "0.000333", // 深圳
		"002236": "0.002236",
		"300750": "0.300750",
		"830799": "0.830799", // 北证
		"000300": "1.000300", // 沪深300指数
	}
	for symbol, want := range cases {
		if got := eastmoneySecID(symbol); got != want {
			t.Errorf("eastmoneySecID(%q)=%q want %q", symbol, got, want)
		}
	}
}

func TestSinaIsIndex(t *testing.T) {
	if !sinaIsIndex("sh000300") {
		t.Error("sh000300 应识别为指数")
	}
	if sinaIsIndex("sz000333") {
		t.Error("sz000333 不应识别为指数")
	}
}

func TestSinaFactorAt(t *testing.T) {
	// 因子按日期升序；取不晚于交易日的最近一次。
	items := [][2]interface{}{
		{"2025-06-12", 1.0618821},
		{"2025-11-18", 1.0552441},
		{"2026-06-29", 1.0052400},
		{"2026-11-30", 1.0},
	}
	factors := make([]sinaFactor, 0, len(items))
	for _, it := range items {
		day, ok := ParseDate(it[0].(string))
		if !ok {
			t.Fatalf("bad date %v", it[0])
		}
		factors = append(factors, sinaFactor{Date: dateOnly(day), Factor: it[1].(float64)})
	}

	cases := []struct {
		day  string
		want float64
		ok   bool
	}{
		{"2025-06-11", 0, false}, // 早于首个因子
		{"2025-07-24", 1.0618821, true},
		{"2025-11-17", 1.0618821, true}, // 除权日前一天仍用旧因子
		{"2025-11-18", 1.0552441, true}, // 除权日当天切换
		{"2026-12-02", 1.0, true},
	}
	for _, c := range cases {
		day, _ := ParseDate(c.day)
		got, ok := sinaFactorAt(factors, day)
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("sinaFactorAt(%s)=(%v,%v) want (%v,%v)", c.day, got, ok, c.want, c.ok)
		}
	}
}
