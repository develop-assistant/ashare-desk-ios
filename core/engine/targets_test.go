package engine

import (
	"strings"
	"testing"
)

func TestClusterLevelsKeepsDistinctPeaks(t *testing.T) {
	levels := []resistanceLevel{
		{15.43, 1.2, "50%回撤"},
		{15.54, 1.3, "MA120"},
		{15.66, 0.6, "2×ATR"},
		{15.75, 1.2, "成交密集区 15.62–15.87"},
		{15.92, 1.3, "61.8%回撤"},
		{16.08, 0.7, "3×ATR"},
		{16.21, 1.6, "60日高点"},
		{16.34, 1.2, "前高 2026-09-02"},
		{16.49, 1.5, "箱体测量"},
		{16.49, 0.8, "4×ATR"},
		{16.62, 1.2, "78.6%回撤"},
		{16.69, 1.4, "MA250"},
		{16.88, 1.2, "前高 2026-06-25"},
		{17.03, 1.2, "前高 2026-08-05"},
		{17.50, 1.8, "120日高点"},
	}
	clusters := clusterLevels(levels, 14.83, 0.416)
	if len(clusters) < 3 {
		t.Fatalf("期望至少 3 个共振簇，得到 %d: %+v", len(clusters), clusters)
	}
	has := func(low, high float64) bool {
		for _, c := range clusters {
			if c.price >= low && c.price <= high {
				return true
			}
		}
		return false
	}
	if !has(15.3, 15.8) {
		t.Errorf("缺少 15.3–15.8 的第一阻力簇: %+v", clusters)
	}
	if !has(16.0, 16.7) {
		t.Errorf("缺少 16.0–16.7 的主目标簇: %+v", clusters)
	}
	if !has(17.2, 17.8) {
		t.Errorf("缺少 17.2–17.8 的延伸簇: %+v", clusters)
	}
	// 簇必须按价格升序，方便后续分档。
	for i := 1; i < len(clusters); i++ {
		if clusters[i].price <= clusters[i-1].price {
			t.Errorf("簇没有严格升序: %+v", clusters)
		}
	}
}

func TestChooseTranchesAscending(t *testing.T) {
	clusters := []levelCluster{
		{price: 15.50, low: 15.40, high: 15.70, score: 5.0, labels: []string{"50%回撤"}},
		{price: 16.20, low: 16.00, high: 16.45, score: 9.0, labels: []string{"60日高点"}},
		{price: 17.50, low: 17.50, high: 17.50, score: 3.0, labels: []string{"120日高点"}},
	}
	t1, t2, t3 := chooseTranches(clusters, 14.83, 0.416)
	if t1.price >= t2.price || t2.price >= t3.price {
		t.Fatalf("分档没有严格递增: T1=%.2f T2=%.2f T3=%.2f", t1.price, t2.price, t3.price)
	}
	if t2.price != 16.20 {
		t.Errorf("主目标应取共振分数最高的 16.20，得到 %.2f", t2.price)
	}
	if t3.price != 17.50 {
		t.Errorf("延伸位应取 17.50，得到 %.2f", t3.price)
	}
	if t1.price > 15.60 {
		t.Errorf("T1 应靠近第一阻力簇下沿，得到 %.2f", t1.price)
	}
}

func TestPlanTrancheQty(t *testing.T) {
	for _, tc := range []struct {
		total  int
		labels []string
		qtys   []int
	}{
		{100, []string{"目标"}, []int{100}},
		{200, []string{"T1", "T2"}, []int{100, 100}},
		{250, []string{"T1", "T2"}, []int{100, 150}},
		{300, []string{"T1", "T2", "T3"}, []int{100, 100, 100}},
		{500, []string{"T1", "T2", "T3"}, []int{200, 200, 100}},
		{350, []string{"T1", "T2", "T3"}, []int{100, 100, 150}},
		{0, []string{"目标"}, []int{0}},
	} {
		got := planTrancheQty(tc.total)
		if len(got) != len(tc.qtys) {
			t.Errorf("planTrancheQty(%d) 档数=%d want %d", tc.total, len(got), len(tc.qtys))
			continue
		}
		sum := 0
		for i := range got {
			if got[i].label != tc.labels[i] {
				t.Errorf("planTrancheQty(%d)[%d] label=%q want %q", tc.total, i, got[i].label, tc.labels[i])
			}
			if got[i].qty != tc.qtys[i] {
				t.Errorf("planTrancheQty(%d)[%d] qty=%d want %d", tc.total, i, got[i].qty, tc.qtys[i])
			}
			sum += got[i].qty
		}
		if sum != tc.total {
			t.Errorf("planTrancheQty(%d) 合计 %d", tc.total, sum)
		}
	}
}

func TestSuggestTargetProducesOrderedTranches(t *testing.T) {
	f := syntheticFrame("TEST", 160)
	pos := Position{
		Symbol: "TEST", Name: "测试股", Qty: 500,
		AvgCost: 10.0, EntryPrice: 10.0, Stop: 9.5, Target: 12.0,
	}
	adv, err := SuggestTarget(pos, f, DefaultSettings())
	if err != nil {
		t.Fatalf("SuggestTarget: %v", err)
	}
	if adv.Primary <= adv.Price {
		t.Errorf("主目标 %.2f 应高于现价 %.2f", adv.Primary, adv.Price)
	}
	if adv.Risk <= 0 {
		t.Errorf("每股风险应为正: %v", adv.Risk)
	}
	if len(adv.Tranches) != 3 {
		t.Fatalf("期望 3 档止盈，得到 %d", len(adv.Tranches))
	}
	for i := 1; i < len(adv.Tranches); i++ {
		if adv.Tranches[i].Price <= adv.Tranches[i-1].Price {
			t.Errorf("止盈档位没有递增: %+v", adv.Tranches)
		}
	}
	if adv.AsOf == "" || adv.Reason == "" {
		t.Errorf("建议缺少日期或依据: %+v", adv)
	}
	text := FormatTargetAdvice(adv)
	for _, want := range []string{"【止盈建议】", "T1", "T2", "T3", "只读建议"} {
		if !strings.Contains(text, want) {
			t.Errorf("建议文本缺少 %q:\n%s", want, text)
		}
	}
}

func TestSuggestTargetRequiresPosition(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := TargetAdviceFor(store, DefaultSettings(), "002236"); err == nil {
		t.Fatal("没有持仓时应返回错误")
	}
}

func TestSuggestTargetWarnsWhenUnderwater(t *testing.T) {
	f := syntheticFrame("TEST", 160)
	price := f.Close[f.Len()-1]
	pos := Position{
		Symbol: "TEST", Name: "测试股", Qty: 1000,
		AvgCost: price * 1.15, EntryPrice: price * 1.15,
		Stop: price * 0.9, Target: price * 1.3,
	}
	adv, err := SuggestTarget(pos, f, DefaultSettings())
	if err != nil {
		t.Fatalf("SuggestTarget: %v", err)
	}
	if !strings.Contains(adv.Warning, "浮亏") {
		t.Errorf("浮亏持仓应给出风险提示: %q", adv.Warning)
	}
	if len(adv.Tranches) > 0 && adv.Tranches[0].Price < adv.Entry {
		if !strings.Contains(adv.Tranches[0].Basis, "减亏") {
			t.Errorf("低于成本的档位应标注减亏位: %q", adv.Tranches[0].Basis)
		}
	}
	text := FormatTargetAdvice(adv)
	if !strings.Contains(text, "不能保本") {
		t.Errorf("T1 低于成本时不应建议把止损移到成本:\n%s", text)
	}
}

func TestSuggestTargetAdaptsToLotSize(t *testing.T) {
	f := syntheticFrame("TEST", 160)
	base := Position{
		Symbol: "TEST", Name: "测试股",
		AvgCost: 10.0, EntryPrice: 10.0, Stop: 9.5, Target: 12.0,
	}

	one := base
	one.Qty = 100
	adv, err := SuggestTarget(one, f, DefaultSettings())
	if err != nil {
		t.Fatalf("SuggestTarget(100): %v", err)
	}
	if len(adv.Tranches) != 1 {
		t.Fatalf("100 股应只有 1 档，得到 %d: %+v", len(adv.Tranches), adv.Tranches)
	}
	if adv.Tranches[0].Label != "目标" || adv.Tranches[0].Qty != 100 {
		t.Errorf("100 股档位=%+v want 目标/100", adv.Tranches[0])
	}
	if !strings.Contains(adv.TrancheNote, "无法有效分批") {
		t.Errorf("100 股应说明无法分批: %q", adv.TrancheNote)
	}

	two := base
	two.Qty = 200
	adv, err = SuggestTarget(two, f, DefaultSettings())
	if err != nil {
		t.Fatalf("SuggestTarget(200): %v", err)
	}
	if len(adv.Tranches) != 2 {
		t.Fatalf("200 股应拆 2 档，得到 %d", len(adv.Tranches))
	}
	if adv.Tranches[0].Qty != 100 || adv.Tranches[1].Qty != 100 {
		t.Errorf("200 股分档=%d/%d want 100/100", adv.Tranches[0].Qty, adv.Tranches[1].Qty)
	}
	if adv.Tranches[0].Label != "T1" || adv.Tranches[1].Label != "T2" {
		t.Errorf("200 股标签=%q/%q want T1/T2", adv.Tranches[0].Label, adv.Tranches[1].Label)
	}

	// 350 股 = 3 手 + 50 股零股，零股并入最后一档。
	odd := base
	odd.Qty = 350
	adv, err = SuggestTarget(odd, f, DefaultSettings())
	if err != nil {
		t.Fatalf("SuggestTarget(350): %v", err)
	}
	if len(adv.Tranches) != 3 {
		t.Fatalf("350 股应拆 3 档，得到 %d", len(adv.Tranches))
	}
	sum := 0
	for _, tr := range adv.Tranches {
		sum += tr.Qty
	}
	if sum != 350 {
		t.Errorf("350 股分档合计=%d", sum)
	}
	if adv.Tranches[2].Qty != 150 {
		t.Errorf("零股应并入最后一档，得到 %d", adv.Tranches[2].Qty)
	}
	if !strings.Contains(adv.TrancheNote, "零股") {
		t.Errorf("含零股时应说明处理方式: %q", adv.TrancheNote)
	}
}
