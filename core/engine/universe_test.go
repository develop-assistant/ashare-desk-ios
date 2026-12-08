package engine

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testMembers(n, start int) []Watch {
	out := make([]Watch, 0, n)
	for i := 0; i < n; i++ {
		code := fmt.Sprintf("%06d", start+i)
		out = append(out, Watch{Symbol: code, Name: code, Exchange: InferExchange(code), Sector: "测试"})
	}
	return out
}

func TestMergeScreenUniverse(t *testing.T) {
	members, err := mergeScreenUniverse(testMembers(300, 600000), testMembers(500, 1))
	if err != nil {
		t.Fatalf("合并失败: %v", err)
	}
	if len(members) != 800 {
		t.Fatalf("合并后 %d 只，想要 800", len(members))
	}
	for i := 1; i < len(members); i++ {
		if members[i-1].Symbol >= members[i].Symbol {
			t.Fatalf("成分未按代码排序: %s >= %s", members[i-1].Symbol, members[i].Symbol)
		}
	}
	if _, err := mergeScreenUniverse(testMembers(249, 600000), testMembers(500, 1)); err == nil {
		t.Fatal("沪深300 不足 250 只时应报错")
	}
	if _, err := mergeScreenUniverse(testMembers(300, 600000), testMembers(399, 1)); err == nil {
		t.Fatal("中证500 不足 400 只时应报错")
	}
}

func TestScreenUniverseCacheRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	want := universeCache{
		AsOf: Now(), Label: "沪深300+中证500", Source: "测试",
		Members: testMembers(800, 600000),
	}
	if err := writeScreenUniverseCache(s, want); err != nil {
		t.Fatalf("写入缓存: %v", err)
	}
	got, ok := readScreenUniverseCache(s)
	if !ok || len(got.Members) != 800 || got.Label != want.Label {
		t.Fatalf("缓存读取不一致: ok=%v len=%d label=%q", ok, len(got.Members), got.Label)
	}
}

func TestLoadScreenUniverseUsesFreshCache(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	if err := writeScreenUniverseCache(s, universeCache{
		AsOf: Now(), Label: "沪深300+中证500", Members: testMembers(800, 600000),
	}); err != nil {
		t.Fatal(err)
	}
	old := fetchIndexMembersFn
	defer func() { fetchIndexMembersFn = old }()
	var calls atomic.Int32
	fetchIndexMembersFn = func(string) ([]Watch, error) {
		calls.Add(1)
		return nil, fmt.Errorf("不应联网")
	}

	info := loadScreenUniverse(s, false)
	if calls.Load() != 0 {
		t.Fatalf("缓存有效时不应请求网络，实际调用 %d 次", calls.Load())
	}
	if len(info.Members) != 800 {
		t.Fatalf("缓存成分 = %d，想要 800", len(info.Members))
	}
	if !strings.Contains(info.Note, "更新于") {
		t.Fatalf("缺少缓存说明: %q", info.Note)
	}
}

func TestLoadScreenUniverseFetchesAndCaches(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	old := fetchIndexMembersFn
	defer func() { fetchIndexMembersFn = old }()
	fetchIndexMembersFn = func(typeCode string) ([]Watch, error) {
		switch typeCode {
		case indexMemberTypeCSI300:
			return testMembers(300, 600000), nil
		case indexMemberTypeCSI500:
			return testMembers(500, 1), nil
		}
		return nil, fmt.Errorf("未知类型")
	}

	info := loadScreenUniverse(s, false)
	if info.Fallback || len(info.Members) != 800 {
		t.Fatalf("拉取结果不对: fallback=%v len=%d", info.Fallback, len(info.Members))
	}
	if _, ok := readScreenUniverseCache(s); !ok {
		t.Fatal("拉取成功后没有写入缓存")
	}

	// 第二次应该直接走缓存，不再联网。
	fetchIndexMembersFn = func(string) ([]Watch, error) {
		return nil, fmt.Errorf("不应联网")
	}
	again := loadScreenUniverse(s, false)
	if len(again.Members) != 800 || again.Fallback {
		t.Fatalf("第二次读取缓存失败: fallback=%v len=%d", again.Fallback, len(again.Members))
	}
}

func TestLoadScreenUniverseFallsBack(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	old := fetchIndexMembersFn
	defer func() { fetchIndexMembersFn = old }()
	fetchIndexMembersFn = func(string) ([]Watch, error) {
		return nil, fmt.Errorf("网络不可用")
	}

	info := loadScreenUniverse(s, false)
	if !info.Fallback {
		t.Fatal("接口失败且无缓存时应标记为兜底")
	}
	if len(info.Members) != len(DefaultScreenUniverse) {
		t.Fatalf("兜底池 = %d，想要 %d", len(info.Members), len(DefaultScreenUniverse))
	}
	if !strings.Contains(info.Note, "内置观察池") {
		t.Fatalf("兜底说明缺失: %q", info.Note)
	}
}

func TestLoadScreenUniverseUsesStaleCacheOnError(t *testing.T) {
	s := DefaultSettings()
	s.DataDir = t.TempDir()
	if err := writeScreenUniverseCache(s, universeCache{
		AsOf: Now().Add(-8 * 24 * time.Hour), Label: "沪深300+中证500",
		Members: testMembers(800, 600000),
	}); err != nil {
		t.Fatal(err)
	}
	old := fetchIndexMembersFn
	defer func() { fetchIndexMembersFn = old }()
	fetchIndexMembersFn = func(string) ([]Watch, error) {
		return nil, fmt.Errorf("网络不可用")
	}

	info := loadScreenUniverse(s, false)
	if info.Fallback || len(info.Members) != 800 {
		t.Fatalf("过期缓存应继续可用: fallback=%v len=%d", info.Fallback, len(info.Members))
	}
	if !strings.Contains(info.Note, "本地缓存") {
		t.Fatalf("缺少过期缓存说明: %q", info.Note)
	}
}

func TestCleanIndustry(t *testing.T) {
	cases := map[string]string{
		"银行Ⅱ":   "银行",
		"医药生物Ⅲ": "医药生物",
		" 白酒 ":  "白酒",
		"":      "其他",
	}
	for in, want := range cases {
		if got := cleanIndustry(in); got != want {
			t.Fatalf("cleanIndustry(%q) = %q，想要 %q", in, got, want)
		}
	}
}
