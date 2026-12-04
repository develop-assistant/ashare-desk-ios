package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// HardPhrases 公告标题命中即否决新开仓。
var HardPhrases = []string{
	"立案调查", "被证监会立案", "退市风险", "被实施退市",
	"无法表示意见", "否定意见", "重大违法", "业绩预亏",
}

var blockPhrases = append(append([]string{}, HardPhrases...),
	"终止上市", "退市", "立案", "行政处罚", "重大违法", "业绩预亏", "无法表示意见", "否定意见")

var notePhrases = []string{"减持", "解禁", "限售", "上市流通", "质押", "诉讼", "仲裁", "冻结", "问询"}

func containsAny(text string, phrases []string) bool {
	for _, p := range phrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

// BlockEvents 硬风险事件。
func BlockEvents(events []EventRisk) []EventRisk {
	out := []EventRisk{}
	for _, e := range events {
		if e.Severity == "block" {
			out = append(out, e)
		}
	}
	return out
}

func eventCachePath(s Settings, symbol string) string {
	return s.DataDir + "/cache/events/" + symbol + ".json"
}

type eventCache struct {
	Date   string      `json:"date"`
	Events []EventRisk `json:"events"`
}

func readEventCache(s Settings, symbol string) ([]EventRisk, bool) {
	var item eventCache
	if err := readJSON(eventCachePath(s, symbol), &item); err != nil {
		return nil, false
	}
	if item.Date != Now().Format("2006-01-02") {
		return nil, false
	}
	return item.Events, true
}

func writeEventCache(s Settings, symbol string, events []EventRisk) {
	_ = writeJSONAtomicFast(eventCachePath(s, symbol), eventCache{
		Date: Now().Format("2006-01-02"), Events: events,
	})
}

// AnnouncementRisks 个股公告风险，按公告日期过滤。
func AnnouncementRisks(symbol string, days int) ([]EventRisk, error) {
	end := Now()
	start := end.AddDate(0, 0, -maxInt(days, 1))
	api := fmt.Sprintf(
		"https://np-anotice-stock.eastmoney.com/api/security/ann?sr=-1&page_size=50&page_index=1&ann_type=A&client_source=web&stock_list=%s",
		url.QueryEscape(symbol),
	)
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var payload struct {
		Data struct {
			List []struct {
				Title      string `json:"title"`
				NoticeDate string `json:"notice_date"`
				ArtCode    string `json:"art_code"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	events := []EventRisk{}
	seen := map[string]bool{}
	for _, row := range payload.Data.List {
		title := strings.TrimSpace(row.Title)
		if title == "" || !containsAny(title, append(append([]string{}, blockPhrases...), notePhrases...)) {
			continue
		}
		date := first10(row.NoticeDate)
		if date != "" {
			if d, ok := ParseDate(date); ok {
				if d.Before(start) || d.After(end.AddDate(0, 0, 1)) {
					continue
				}
			}
		}
		key := title + "|" + date
		if seen[key] {
			continue
		}
		seen[key] = true
		severity := "note"
		if containsAny(title, blockPhrases) {
			severity = "block"
		}
		events = append(events, EventRisk{
			Symbol: symbol, Kind: "announcement", Title: title, Date: date,
			Severity: severity, URL: "https://data.eastmoney.com/notices/detail/" + symbol + "/" + row.ArtCode + ".html",
		})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Date > events[j].Date })
	if len(events) > 30 {
		events = events[:30]
	}
	return events, nil
}

// UnlockRisks 未来解禁批次。按占流通市值比例分级。
func UnlockRisks(symbol string, days int, blockRatio float64) ([]EventRisk, error) {
	filter := fmt.Sprintf("(SECURITY_CODE=\"%s\")", symbol)
	api := "https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_LIFT_STAGE&columns=ALL&pageNumber=1&pageSize=100&filter=" + url.QueryEscape(filter)
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var payload struct {
		Result struct {
			Data []map[string]any `json:"data"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	today := dateOnly(Now())
	end := today.AddDate(0, 0, maxInt(days, 1))
	events := []EventRisk{}
	for _, row := range payload.Result.Data {
		day := first10(asString(row["FREE_DATE"]))
		if day == "" {
			continue
		}
		d, ok := ParseDate(day)
		if !ok || d.Before(today) || d.After(end) {
			continue
		}
		ratio := asFloat(row["FREE_RATIO"])
		severity := "note"
		if ratio >= blockRatio {
			severity = "block"
		}
		title := fmt.Sprintf("未来 %d 天解禁", days)
		if ratio > 0 {
			title = fmt.Sprintf("未来 %d 天解禁，占流通市值约 %.1f%%", days, ratio*100)
		}
		events = append(events, EventRisk{
			Symbol: symbol, Kind: "unlock", Title: title, Date: day, Severity: severity,
		})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Date < events[j].Date })
	return events, nil
}

// LoadEventRisks 批量加载事件风险，按天缓存，并发 4 路。
func LoadEventRisks(symbols []string, s Settings) (map[string][]EventRisk, string) {
	out := map[string][]EventRisk{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	failures := 0
	jobs := make(chan string)
	workers := 4
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				if cached, ok := readEventCache(s, symbol); ok {
					mu.Lock()
					out[symbol] = cached
					mu.Unlock()
					continue
				}
				items := []EventRisk{}
				failed := false
				if ann, err := AnnouncementRisks(symbol, s.EventLookbackDays); err == nil {
					items = append(items, ann...)
				} else {
					failed = true
				}
				if unlock, err := UnlockRisks(symbol, s.UnlockWindowDays, s.UnlockBlockRatio); err == nil {
					items = append(items, unlock...)
				} else {
					failed = true
				}
				mu.Lock()
				out[symbol] = items
				if failed {
					failures++
				}
				mu.Unlock()
				if !failed {
					writeEventCache(s, symbol, items)
				}
			}
		}()
	}
	for _, symbol := range symbols {
		jobs <- symbol
	}
	close(jobs)
	wg.Wait()
	note := ""
	if failures > 0 {
		note = fmt.Sprintf("有 %d 只股票的事件数据获取失败，相关否决可能不完整", failures)
	}
	return out, note
}

// HeadlineVeto 新闻标题中的硬利空关键词。
func HeadlineVeto(titles []string) string {
	for _, title := range titles {
		if phrase := containsAny(title, HardPhrases); phrase {
			for _, p := range HardPhrases {
				if strings.Contains(title, p) {
					return p
				}
			}
		}
	}
	return ""
}

func first10(text string) string {
	text = strings.TrimSpace(text)
	if len(text) >= 10 {
		return text[:10]
	}
	return text
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	case int:
		return float64(x)
	}
	return math.NaN()
}
