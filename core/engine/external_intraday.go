package engine

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	externalWeakThreshold  = -0.015
	externalCrashThreshold = -0.025
)

// ExternalQuote 盘中实时外盘基准行情。
type ExternalQuote struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	PrevClose float64 `json:"prev_close"`
	ChangePct float64 `json:"change_pct"`
	High      float64 `json:"high,omitempty"`
	Low       float64 `json:"low,omitempty"`
	Time      string  `json:"time,omitempty"`
	Source    string  `json:"source,omitempty"`
}

var externalBenchmarkNames = map[string]string{
	"HSI":    "恒生指数",
	"HSTECH": "恒生科技指数",
	"HSCEI":  "国企指数",
	"HSIF":   "恒指期货",
	"NQ":     "纳指100期货",
	"ES":     "标普500期货",
	"YM":     "道指期货",
	"NK":     "日经225期货",
}

// 新浪代码 -> 统一基准 ID。新浪 rt_hk* 是港股指数现货，hf_* 是全球期货。
var externalSinaKeyToID = map[string]string{
	"rt_hkHSI":    "HSI",
	"rt_hkHSTECH": "HSTECH",
	"rt_hkHSCEI":  "HSCEI",
	"hf_HSI":      "HSIF",
	"hf_NQ":       "NQ",
	"hf_ES":       "ES",
	"hf_YM":       "YM",
	"hf_NK":       "NK",
}

var externalIDToSinaCode = map[string]string{
	"HSI":    "rt_hkHSI",
	"HSTECH": "rt_hkHSTECH",
	"HSCEI":  "rt_hkHSCEI",
	"HSIF":   "hf_HSI",
	"NQ":     "hf_NQ",
	"ES":     "hf_ES",
	"YM":     "hf_YM",
	"NK":     "hf_NK",
}

// 常见跨境 ETF 的确定映射；名称关键词作为后备。
var knownExternalBenchmarks = map[string][]string{
	"513100": {"NQ"},            // 纳指ETF
	"513500": {"ES"},            // 标普500ETF
	"159920": {"HSI", "HSIF"},   // 恒生ETF
	"513050": {"HSTECH", "HSI"}, // 中概互联ETF
}

func externalBenchmarkName(id string) string {
	if name := externalBenchmarkNames[id]; name != "" {
		return name
	}
	return id
}

func isExternalHKSpotID(id string) bool {
	switch id {
	case "HSI", "HSTECH", "HSCEI":
		return true
	}
	return false
}

// externalBenchmarksFor 把跨境权益 ETF 映射到盘中需要盯的外盘基准。
// 无法确定映射的跨境基金返回 nil，不伪造外盘信号。
func externalBenchmarksFor(symbol, name string) []string {
	symbol = strings.TrimSpace(symbol)
	if !IsFundSymbol(symbol) || etfRiskClassFor(symbol, name) != ETFRiskCrossBorderEquity {
		return nil
	}
	if known, ok := knownExternalBenchmarks[symbol]; ok {
		return append([]string(nil), known...)
	}
	n := strings.ToUpper(strings.TrimSpace(name))
	switch {
	case strings.Contains(n, "恒生科技") || strings.Contains(n, "HSTECH"):
		return []string{"HSTECH", "HSIF"}
	case strings.Contains(n, "中概") || strings.Contains(n, "互联"):
		return []string{"HSTECH", "HSI"}
	case strings.Contains(n, "恒生") || strings.Contains(n, "港股") ||
		strings.Contains(n, "H股") || strings.Contains(n, "国企"):
		return []string{"HSI", "HSCEI", "HSIF"}
	case strings.Contains(n, "纳指") || strings.Contains(n, "纳斯达克"):
		return []string{"NQ"}
	case strings.Contains(n, "标普"):
		return []string{"ES"}
	case strings.Contains(n, "道琼斯") || strings.Contains(n, "道指"):
		return []string{"YM"}
	case strings.Contains(n, "日经"):
		return []string{"NK"}
	}
	return nil
}

// 单独抽出来便于测试解析。
func parseSinaExternalQuotes(body string, needed map[string]bool) map[string]ExternalQuote {
	out := map[string]ExternalQuote{}
	for _, line := range strings.Split(body, ";") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "var hq_str_") {
			continue
		}
		head, rest, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimPrefix(head, "var hq_str_")
		id, ok := externalSinaKeyToID[key]
		if !ok || (needed != nil && !needed[id]) {
			continue
		}
		rest = strings.Trim(strings.TrimSpace(rest), "\"")
		if rest == "" {
			continue
		}
		fields := strings.Split(rest, ",")
		switch {
		case strings.HasPrefix(key, "rt_hk"):
			if len(fields) < 19 {
				continue
			}
			price, prev := atof(fields[6]), atof(fields[3])
			if price <= 0 || prev <= 0 {
				continue
			}
			out[id] = ExternalQuote{
				ID: id, Name: externalBenchmarkName(id), Price: price, PrevClose: prev,
				ChangePct: price/prev - 1, High: atof(fields[4]), Low: atof(fields[5]),
				Time: normalizeExternalTime(fields[17], fields[18]), Source: "新浪港股",
			}
		case strings.HasPrefix(key, "hf_"):
			if len(fields) < 13 {
				continue
			}
			price, prev := atof(fields[0]), atof(fields[7])
			if price <= 0 || prev <= 0 {
				continue
			}
			out[id] = ExternalQuote{
				ID: id, Name: externalBenchmarkName(id), Price: price, PrevClose: prev,
				ChangePct: price/prev - 1, High: atof(fields[4]), Low: atof(fields[5]),
				Time: normalizeExternalTime(fields[12], fields[6]), Source: "新浪期货",
			}
		}
	}
	return out
}

func parseTencentHKExternalQuotes(body string, needed map[string]bool) map[string]ExternalQuote {
	out := map[string]ExternalQuote{}
	for _, line := range strings.Split(body, ";") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "v_hk") || !strings.Contains(line, "=\"") {
			continue
		}
		head, rest, _ := strings.Cut(line, "=\"")
		id := strings.ToUpper(strings.TrimPrefix(head, "v_hk"))
		if id != "HSI" && id != "HSTECH" && id != "HSCEI" {
			continue
		}
		if needed != nil && !needed[id] {
			continue
		}
		rest = strings.TrimSuffix(rest, "\"")
		fields := strings.Split(rest, "~")
		if len(fields) < 35 {
			continue
		}
		price, prev := atof(fields[3]), atof(fields[4])
		if price <= 0 || prev <= 0 {
			continue
		}
		timeText := strings.ReplaceAll(strings.TrimSpace(fields[30]), "/", "-")
		out[id] = ExternalQuote{
			ID: id, Name: externalBenchmarkName(id), Price: price, PrevClose: prev,
			ChangePct: price/prev - 1, High: atof(fields[33]), Low: atof(fields[34]),
			Time: normalizeExternalTime(timeText, ""), Source: "腾讯港股",
		}
	}
	return out
}

// 腾讯也提供部分全球期货（hf_ES、hf_HSI），字段布局与新浪 hf 相同。
func parseTencentFuturesExternalQuotes(body string, needed map[string]bool) map[string]ExternalQuote {
	out := map[string]ExternalQuote{}
	for _, line := range strings.Split(body, ";") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "v_hf_") || !strings.Contains(line, "=\"") {
			continue
		}
		head, rest, _ := strings.Cut(line, "=\"")
		rawKey := strings.TrimPrefix(head, "v_")
		id, ok := externalSinaKeyToID[rawKey]
		if !ok || (needed != nil && !needed[id]) {
			continue
		}
		rest = strings.TrimSuffix(rest, "\"")
		fields := strings.Split(rest, ",")
		if len(fields) < 13 {
			continue
		}
		price, prev := atof(fields[0]), atof(fields[7])
		if price <= 0 || prev <= 0 {
			continue
		}
		out[id] = ExternalQuote{
			ID: id, Name: externalBenchmarkName(id), Price: price, PrevClose: prev,
			ChangePct: price/prev - 1, High: atof(fields[4]), Low: atof(fields[5]),
			Time: normalizeExternalTime(fields[12], fields[6]), Source: "腾讯期货",
		}
	}
	return out
}

func normalizeExternalTime(date, clock string) string {
	date = strings.ReplaceAll(strings.TrimSpace(date), "/", "-")
	clock = strings.TrimSpace(clock)
	switch {
	case date == "":
		return clock
	case clock == "":
		return date
	default:
		return date + " " + clock
	}
}

func parseExternalTimeString(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	raw = strings.ReplaceAll(raw, "/", "-")
	for _, layout := range []string{
		"2006-01-02 15:04:05", "2006-01-02 15:04", "20060102150405",
	} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// externalQuoteStaleReason 与外盘行情同样的时效规则：
// 必须是今日数据；A 股交易时段内超过 3 分钟未更新视为过期。
func externalQuoteStaleReason(q ExternalQuote, now time.Time, inSession bool) string {
	qt, ok := parseExternalTimeString(q.Time)
	if !ok {
		return "缺少可识别时间"
	}
	if !dateOnly(qt).Equal(dateOnly(now)) {
		return "不是今日数据（" + q.Time + "）"
	}
	if inSession {
		age := now.Sub(qt)
		if age > quoteMaxAge {
			return fmt.Sprintf("已过期 %d 秒（%s）", int(age.Seconds()), q.Time)
		}
		if age < -2*time.Minute {
			return "行情时间晚于当前时间"
		}
	}
	return ""
}

func fetchExternalText(rawURL, referer string) string {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(body)
}

func fetchSinaExternal(ids []string) map[string]ExternalQuote {
	codes := []string{}
	for _, id := range ids {
		if code := externalIDToSinaCode[id]; code != "" {
			codes = append(codes, code)
		}
	}
	if len(codes) == 0 {
		return map[string]ExternalQuote{}
	}
	body := fetchExternalText("https://hq.sinajs.cn/list="+strings.Join(codes, ","), "https://finance.sina.com.cn")
	needed := map[string]bool{}
	for _, id := range ids {
		needed[id] = true
	}
	return parseSinaExternalQuotes(body, needed)
}

func fetchTencentExternalHK(ids []string) map[string]ExternalQuote {
	codes := []string{}
	needed := map[string]bool{}
	for _, id := range ids {
		if isExternalHKSpotID(id) {
			codes = append(codes, "hk"+id)
			needed[id] = true
		}
	}
	if len(codes) == 0 {
		return map[string]ExternalQuote{}
	}
	body := fetchExternalText("https://qt.gtimg.cn/q="+strings.Join(codes, ","), "")
	return parseTencentHKExternalQuotes(body, needed)
}

func fetchTencentExternalFutures(ids []string) map[string]ExternalQuote {
	codes := []string{}
	needed := map[string]bool{}
	for _, id := range ids {
		if isExternalHKSpotID(id) {
			continue
		}
		if code := externalIDToSinaCode[id]; code != "" {
			codes = append(codes, code)
			needed[id] = true
		}
	}
	if len(codes) == 0 {
		return map[string]ExternalQuote{}
	}
	body := fetchExternalText("https://qt.gtimg.cn/q="+strings.Join(codes, ","), "")
	return parseTencentFuturesExternalQuotes(body, needed)
}

// loadExternalQuotesFn 单独抽出来，测试时可替换外盘行情加载。
var loadExternalQuotesFn = loadExternalQuotes

func loadExternalQuotes(now time.Time, inSession bool, needed map[string]bool) (map[string]ExternalQuote, string) {
	if len(needed) == 0 {
		return map[string]ExternalQuote{}, ""
	}
	ids := []string{}
	raw := map[string]ExternalQuote{}
	for id := range needed {
		if _, ok := externalIDToSinaCode[id]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return map[string]ExternalQuote{}, "没有可用的外盘基准映射。"
	}
	sort.Strings(ids)
	// 先用新浪一次请求拿港股指数现货 + 全球期货。
	for id, q := range fetchSinaExternal(ids) {
		raw[id] = q
	}
	missingHK, missingFutures := []string{}, []string{}
	for _, id := range ids {
		if _, ok := raw[id]; ok {
			continue
		}
		if isExternalHKSpotID(id) {
			missingHK = append(missingHK, id)
		} else {
			missingFutures = append(missingFutures, id)
		}
	}
	if len(missingHK) > 0 {
		for id, q := range fetchTencentExternalHK(missingHK) {
			if _, exists := raw[id]; !exists {
				raw[id] = q
			}
		}
	}
	if len(missingFutures) > 0 {
		for id, q := range fetchTencentExternalFutures(missingFutures) {
			if _, exists := raw[id]; !exists {
				raw[id] = q
			}
		}
	}

	fresh := map[string]ExternalQuote{}
	issues := []string{}
	for _, id := range ids {
		q, ok := raw[id]
		if !ok {
			issues = append(issues, externalBenchmarkName(id)+" 未取到")
			continue
		}
		if reason := externalQuoteStaleReason(q, now, inSession); reason != "" {
			issues = append(issues, externalBenchmarkName(id)+" "+reason)
			continue
		}
		fresh[id] = q
	}
	if len(fresh) == 0 {
		msg := "外盘实时数据暂不可用，跨境 ETF 外盘风险未检查。"
		if len(issues) > 0 {
			msg += "（" + joinStr(issues[:minInt(3, len(issues))], "；") + "）"
		}
		return fresh, msg
	}
	warning := ""
	if len(issues) > 0 {
		warning = "部分外盘行情过期或缺失：" + joinStr(issues[:minInt(3, len(issues))], "；")
	}
	return fresh, warning
}

// crossBorderExposure 一笔需要盯外盘的跨境 ETF 暴露（持仓或挂单）。
type crossBorderExposure struct {
	Symbol        string
	Name          string
	SellableToday bool
	Benchmarks    []string
}

func externalExposures(positions []Position, pending []PendingOrder, day string) []crossBorderExposure {
	out := []crossBorderExposure{}
	seen := map[string]bool{}
	for _, pos := range positions {
		benchmarks := externalBenchmarksFor(pos.Symbol, pos.Name)
		if len(benchmarks) == 0 {
			continue
		}
		seen[pos.Symbol] = true
		out = append(out, crossBorderExposure{
			Symbol: pos.Symbol, Name: pos.Name, SellableToday: CanSellOn(pos, day), Benchmarks: benchmarks,
		})
	}
	for _, order := range pending {
		if seen[order.Symbol] {
			continue
		}
		benchmarks := externalBenchmarksFor(order.Symbol, order.Name)
		if len(benchmarks) == 0 {
			continue
		}
		seen[order.Symbol] = true
		out = append(out, crossBorderExposure{
			Symbol: order.Symbol, Name: order.Name, Benchmarks: benchmarks,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

// buildExternalAlerts 根据外盘基准最差涨跌生成跨境 ETF 提醒：
// 外盘走弱阈值 -1.5%，外盘急跌阈值 -2.5%。只提醒，不自动下单。
func buildExternalAlerts(exposures []crossBorderExposure, quotes map[string]ExternalQuote) []Alert {
	alerts := []Alert{}
	for _, exp := range exposures {
		type move struct {
			name string
			pct  float64
		}
		moves := []move{}
		for _, id := range exp.Benchmarks {
			q, ok := quotes[id]
			if !ok || q.Price <= 0 {
				continue
			}
			moves = append(moves, move{name: externalBenchmarkName(id), pct: q.ChangePct})
		}
		if len(moves) == 0 {
			continue
		}
		sort.SliceStable(moves, func(i, j int) bool { return moves[i].pct < moves[j].pct })
		worst := moves[0].pct
		kind, label := "", ""
		switch {
		case worst <= externalCrashThreshold:
			kind, label = "external_crash", "外盘急跌"
		case worst <= externalWeakThreshold:
			kind, label = "external_weak", "外盘走弱"
		default:
			continue
		}
		parts := []string{}
		for _, m := range moves {
			parts = append(parts, fmt.Sprintf("%s %+.2f%%", m.name, m.pct*100))
		}
		msg := fmt.Sprintf("%s(%s) %s：%s。跨境 ETF 受外盘拖累，请检查仓位和止损；系统只提醒，不自动下单。",
			exp.Name, exp.Symbol, label, strings.Join(parts, "、"))
		if exp.SellableToday {
			msg += "当日可手动处理。"
		}
		alerts = append(alerts, newAlert(kind, exp.Symbol, exp.Name, msg, exp.SellableToday))
	}
	return alerts
}
