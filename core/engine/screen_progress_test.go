package engine

import "testing"

func TestScreenWithProgressReportsPhases(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	s.ScreenIncludeETFs = false
	s.ScreenMinHistory = 120
	s.ScreenMinListingDays = 60
	s.ScreenMinAmount = 1_000_000
	s.ScreenMaxVol = 1.0
	s.ScreenMaxCorr = 1.0
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(s.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	// 清空自选池，确保测试只读取本地缓存，不发起网络请求。
	store.EnsureWatchlist(nil)
	saveCache(s, recentFrame("600519", 140))

	desk, err := NewDesk(s.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	events := []ScreenProgress{}
	res, err := desk.ScreenWithProgress(ScreenOptions{
		Symbols: []string{"600519"}, Days: 100, Top: 5, Limit: 10,
	}, func(p ScreenProgress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Passed) != 1 || res.Passed[0].Symbol != "600519" {
		t.Fatalf("应筛出 600519: %+v", res.Passed)
	}
	phases := map[string]bool{}
	loadingDone := false
	lastPercent := 0.0
	for _, p := range events {
		if !p.Running {
			t.Fatalf("筛选过程中的进度应为 running: %+v", p)
		}
		if p.Percent < lastPercent {
			t.Fatalf("进度百分比不应回退: %v -> %v (%+v)", lastPercent, p.Percent, p)
		}
		lastPercent = p.Percent
		phases[p.Phase] = true
		if p.Phase == "loading" && p.Total == 1 && p.Done == 1 {
			loadingDone = true
		}
	}
	for _, want := range []string{"preparing", "universe", "loading", "evaluating", "done"} {
		if !phases[want] {
			t.Errorf("缺少进度阶段 %q: %+v", want, events)
		}
	}
	if !loadingDone {
		t.Errorf("加载阶段应报告 1/1 完成: %+v", events)
	}
	last := events[len(events)-1]
	if last.Phase != "done" || last.Percent < 100 {
		t.Fatalf("最后一条进度应为完成: %+v", last)
	}
}
