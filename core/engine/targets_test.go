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

func TestAllocateQty(t *testing.T) {
	for _, tc := range []struct {
		total int
		want  []int
	}{
		{500, []int{200, 200, 100}},
		{100, []int{40, 40, 20}},
		{0, []int{0, 0, 0}},
	} {
		got := allocateQty(tc.total, []float64{0.4, 0.4, 0.2})
		sum := 0
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("allocateQty(%d)=%v want %v", tc.total, got, tc.want)
				break
			}
			sum += got[i]
		}
		if sum != tc.total {
			t.Errorf("allocateQty(%d) 合计 %d", tc.total, sum)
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

func TestAdoptTargetAdviceWritesTargetAndRaisesStop(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	frame := recentFrame("002236", 260)
	saveCache(s, frame)

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	price := frame.Last("close")
	pos := Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 500,
		AvgCost: price * 0.95, EntryPrice: price * 0.95,
		Stop: price * 0.9, Target: price * 1.5,
		Strategy: "manual", OpenedOn: DateText(frame.Dates[100]),
		CostTotal: price * 0.95 * 500, LastPrice: price,
	}
	if err := store.UpsertPosition(pos); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	adv, err := TargetAdviceFor(store, s, "002236")
	if err != nil {
		t.Fatalf("TargetAdviceFor: %v", err)
	}
	if adv.StopSuggested <= 0 || adv.StopSuggested >= adv.Price {
		t.Fatalf("止损建议无效: %+v", adv)
	}
	msg, err := AdoptTargetAdvice(store, s, "002236")
	if err != nil {
		t.Fatalf("AdoptTargetAdvice: %v", err)
	}
	if !strings.Contains(msg, "目标") {
		t.Errorf("确认信息缺少目标价变化: %s", msg)
	}

	updated := FindPosition(store.Positions(), "002236")
	if updated == nil {
		t.Fatal("采用后找不到持仓")
	}
	if updated.Target != round2(adv.Primary) {
		t.Errorf("目标=%v want %v", updated.Target, round2(adv.Primary))
	}
	if updated.Stop < round2(pos.Stop) {
		t.Errorf("止损被下调: %v < %v", updated.Stop, pos.Stop)
	}
	if updated.Stop >= price {
		t.Errorf("止损 %v 应低于现价 %v", updated.Stop, price)
	}
}

func TestAdoptTargetAdviceNeverLowersStop(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings()
	s.DataDir = dir
	frame := recentFrame("002236", 260)
	saveCache(s, frame)

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	price := frame.Last("close")
	tightStop := round2(price * 0.995)
	if err := store.UpsertPosition(Position{
		Symbol: "002236", Name: "大华股份", Sector: "AI视觉", Qty: 500,
		AvgCost: price * 0.95, EntryPrice: price * 0.95,
		Stop: tightStop, Target: price * 1.5,
		Strategy: "manual", OpenedOn: DateText(frame.Dates[100]),
		CostTotal: price * 0.95 * 500, LastPrice: price,
	}); err != nil {
		t.Fatalf("UpsertPosition: %v", err)
	}

	if _, err := AdoptTargetAdvice(store, s, "002236"); err != nil {
		t.Fatalf("AdoptTargetAdvice: %v", err)
	}
	updated := FindPosition(store.Positions(), "002236")
	if updated.Stop != tightStop {
		t.Errorf("更紧的止损不应被放宽: got %v want %v", updated.Stop, tightStop)
	}
}
