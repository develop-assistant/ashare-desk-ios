package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	userAgent   = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15"
	indexSymbol = "000300"
	indexName   = "沪深300"
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

func exchangeOf(symbol string) string {
	switch {
	case strings.HasPrefix(symbol, "6"), strings.HasPrefix(symbol, "9"):
		return "sh"
	case strings.HasPrefix(symbol, "8"), strings.HasPrefix(symbol, "4"):
		return "bj"
	default:
		return "sz"
	}
}

// ExchangeCode 转腾讯/新浪风格的带市场前缀代码。
func ExchangeCode(symbol string) string { return exchangeOf(symbol) + symbol }

func cacheDir(settings Settings) string {
	dir := filepath.Join(settings.DataDir, "cache")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func cachePath(settings Settings, symbol string) string {
	return filepath.Join(cacheDir(settings), symbol+".json")
}

type cacheFile struct {
	Symbol    string    `json:"symbol"`
	FetchedAt time.Time `json:"fetched_at"`
	Frame     *Frame    `json:"frame"`
}

func saveCache(settings Settings, f *Frame) {
	if f == nil || f.Len() == 0 {
		return
	}
	clean := f.Clone()
	clean.Ind = map[string][]float64{}
	if err := writeJSONAtomicFast(cachePath(settings, f.Symbol), cacheFile{
		Symbol: f.Symbol, FetchedAt: Now(), Frame: clean,
	}); err != nil {
		_ = err
	}
}

func readCache(settings Settings, symbol string, minBars int) *Frame {
	raw, err := os.ReadFile(cachePath(settings, symbol))
	if err != nil {
		return nil
	}
	var item cacheFile
	if err := json.Unmarshal(raw, &item); err != nil || item.Frame == nil {
		return nil
	}
	f := item.Frame
	if f.Symbol == "" {
		f.Symbol = symbol
	}
	if len(f.Dates) < minBars {
		return nil
	}
	f.SortAndDedup()
	return f
}

func expectedLastBar(now time.Time) time.Time {
	day := dateOnly(now)
	if now.Hour() < 16 {
		day = day.AddDate(0, 0, -1)
	}
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, -1)
	}
	return day
}

func cacheFresh(f *Frame, now time.Time) bool {
	if f == nil || f.Len() == 0 {
		return false
	}
	last := dateOnly(f.Dates[f.Len()-1])
	return !last.Before(expectedLastBar(now))
}

// LoadHistory 读取单只股票历史日线，优先本地缓存。
func LoadHistory(settings Settings, symbol string, bars int, refresh bool) (*Frame, error) {
	now := Now()
	if !refresh {
		if cached := readCache(settings, symbol, max(40, bars*4/5)); cached != nil && cacheFresh(cached, now) {
			f := addIndicators(cached.Clone())
			return f.Tail(bars), nil
		}
	}
	f, err := fetchStockHistory(symbol, bars)
	if err != nil {
		// 网络失败时退回旧缓存，交给质量检查标注过期。
		if cached := readCache(settings, symbol, 40); cached != nil {
			return addIndicators(cached.Clone()).Tail(bars), nil
		}
		return nil, err
	}
	f.Symbol = symbol
	f.DropTodayIntraday(now)
	f.SortAndDedup()
	if f.Len() >= 40 {
		saveCache(settings, f)
	}
	return addIndicators(f.Tail(bars)), nil
}

// LoadIndex 读取沪深300。
func LoadIndex(settings Settings, bars int, refresh bool) (*Frame, error) {
	now := Now()
	if !refresh {
		if cached := readCache(settings, indexSymbol, max(60, bars*3/4)); cached != nil && cacheFresh(cached, now) {
			return addIndicators(cached.Clone()).Tail(bars), nil
		}
	}
	f, err := fetchIndexHistory(bars)
	if err != nil {
		if cached := readCache(settings, indexSymbol, 60); cached != nil {
			return addIndicators(cached.Clone()).Tail(bars), nil
		}
		return nil, err
	}
	f.Symbol = indexSymbol
	f.DropTodayIntraday(now)
	f.SortAndDedup()
	if f.Len() >= 60 {
		saveCache(settings, f)
	}
	return addIndicators(f.Tail(bars)), nil
}

// LoadMarket 批量加载自选池与指数。
func LoadMarket(settings Settings, watchlist []Watch, symbols map[string]bool, bars int, refresh bool, workers int) (map[string]*Frame, *Frame, []string) {
	if workers <= 0 {
		workers = 4
	}
	index, indexErr := LoadIndex(settings, bars, refresh)
	errorsOut := []string{}
	if indexErr != nil {
		errorsOut = append(errorsOut, "沪深300行情获取失败："+indexErr.Error())
	}

	type job struct{ w Watch }
	jobs := make(chan job)
	out := map[string]*Frame{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				f, err := LoadHistory(settings, item.w.Symbol, bars, refresh)
				mu.Lock()
				if err != nil || f == nil || f.Len() < 40 {
					errorsOut = append(errorsOut, fmt.Sprintf("%s(%s) 行情获取失败", item.w.Name, item.w.Symbol))
				} else {
					out[item.w.Symbol] = f
				}
				mu.Unlock()
			}
		}()
	}
	for _, w := range watchlist {
		if symbols != nil && !symbols[w.Symbol] {
			continue
		}
		jobs <- job{w: w}
	}
	close(jobs)
	wg.Wait()
	return out, index, errorsOut
}

// ── 多源回退：东财 qfq → 新浪 qfq → 腾讯 qfq ─────────────

type historySource struct {
	name string
	fn   func() (*Frame, error)
}

func fetchStockHistory(symbol string, bars int) (*Frame, error) {
	sources := []historySource{
		{"东方财富", func() (*Frame, error) { return fetchEastmoneyKline(symbol, bars) }},
		{"新浪", func() (*Frame, error) { return fetchSinaKline(symbol, min(max(bars, 120), 1023)) }},
		{"腾讯", func() (*Frame, error) { return fetchTencentKline(symbol, bars) }},
	}
	return firstHistory(sources, 40)
}

func fetchIndexHistory(bars int) (*Frame, error) {
	sources := []historySource{
		{"东方财富", func() (*Frame, error) { return fetchEastmoneyKline(indexSymbol, bars) }},
		{"新浪", func() (*Frame, error) { return fetchSinaKlineCode("sh"+indexSymbol, min(max(bars, 120), 1023)) }},
		{"腾讯", func() (*Frame, error) { return fetchTencentKlineCode("sh"+indexSymbol, bars, false) }},
	}
	return firstHistory(sources, 60)
}

// firstHistory 按顺序尝试数据源，返回第一个根数达标的结果。
func firstHistory(sources []historySource, minBars int) (*Frame, error) {
	var lastErr error
	for _, source := range sources {
		f, err := source.fn()
		if err == nil && f != nil && f.Len() >= minBars {
			return f, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("%s行情不足", source.name)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("所有行情源都失败")
	}
	return nil, lastErr
}

// ── 东方财富前复权日线（主源） ────────────────────────────

func eastmoneySecID(symbol string) string {
	if symbol == indexSymbol {
		return "1." + symbol
	}
	if strings.HasPrefix(symbol, "6") || strings.HasPrefix(symbol, "9") {
		return "1." + symbol
	}
	return "0." + symbol
}

func fetchEastmoneyKline(symbol string, bars int) (*Frame, error) {
	if bars < 60 {
		bars = 60
	}
	fqt := "1"
	if symbol == indexSymbol {
		fqt = "0" // 指数不做复权
	}
	q := url.Values{}
	q.Set("secid", eastmoneySecID(symbol))
	q.Set("ut", "fa5fd1943c7b386f172d6893dbfba10b")
	q.Set("fields1", "f1,f2,f3,f4,f5,f6")
	q.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61")
	q.Set("klt", "101") // 日线
	q.Set("fqt", fqt)   // 1=前复权
	q.Set("beg", "0")
	q.Set("end", "20500101")
	q.Set("lmt", "10000")
	api := "https://push2his.eastmoney.com/api/qt/stock/kline/get?" + q.Encode()
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data *struct {
			Klines []string `json:"klines"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload.Data == nil || len(payload.Data.Klines) == 0 {
		return nil, errors.New("东方财富行情为空")
	}
	f := &Frame{Symbol: symbol, Ind: map[string][]float64{}}
	for _, line := range payload.Data.Klines {
		// f51 日期, f52 开, f53 收, f54 高, f55 低, f56 成交量(股), f57 成交额(元)
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			continue
		}
		d, ok := ParseDate(parts[0])
		if !ok {
			continue
		}
		o, _ := strconv.ParseFloat(parts[1], 64)
		c, _ := strconv.ParseFloat(parts[2], 64)
		h, _ := strconv.ParseFloat(parts[3], 64)
		l, _ := strconv.ParseFloat(parts[4], 64)
		v, _ := strconv.ParseFloat(parts[5], 64)
		amt, _ := strconv.ParseFloat(parts[6], 64)
		if c <= 0 || o <= 0 || h <= 0 || l <= 0 {
			continue
		}
		f.Dates = append(f.Dates, d)
		f.Open = append(f.Open, o)
		f.High = append(f.High, h)
		f.Low = append(f.Low, l)
		f.Close = append(f.Close, c)
		f.Volume = append(f.Volume, v)
		f.Amount = append(f.Amount, amt)
	}
	if f.Len() == 0 {
		return nil, errors.New("东方财富行情为空")
	}
	f.SortAndDedup()
	if f.Len() > bars {
		f = f.Tail(bars)
	}
	return f, nil
}

// ── 腾讯前复权日线 ────────────────────────────────────────

func fetchTencentKline(symbol string, bars int) (*Frame, error) {
	indexLike := symbol == indexSymbol || strings.HasPrefix(symbol, "000")
	return fetchTencentKlineCode(ExchangeCode(symbol), bars, indexLike)
}

func fetchTencentKlineCode(code string, bars int, indexLike bool) (*Frame, error) {
	if bars < 60 {
		bars = 60
	}
	need := bars + 5
	all := map[string]barRec{}
	end := Now()
	// 腾讯单次最多返回 641 根；不足时按日期向前翻页。
	for page := 0; page < 8; page++ {
		rows, err := tencentPage(code, end, 641)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		earliest := rows[0].Date
		for _, row := range rows {
			all[row.Date.Format("2006-01-02")] = row
		}
		if len(all) >= need || earliest.IsZero() {
			break
		}
		end = earliest.AddDate(0, 0, -1)
	}
	if len(all) == 0 {
		return nil, errors.New("腾讯行情为空")
	}
	f := &Frame{Symbol: code, Ind: map[string][]float64{}}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		r := all[k]
		f.Dates = append(f.Dates, r.Date)
		f.Open = append(f.Open, r.Open)
		f.High = append(f.High, r.High)
		f.Low = append(f.Low, r.Low)
		f.Close = append(f.Close, r.Close)
		f.Volume = append(f.Volume, r.Volume)
		f.Amount = append(f.Amount, r.Amount)
	}
	if f.Len() > bars {
		f = f.Tail(bars)
	}
	_ = indexLike
	return f, nil
}

type barRec struct {
	Date            time.Time
	Open, High, Low float64
	Close, Volume   float64
	Amount          float64
}

func tencentPage(code string, end time.Time, count int) ([]barRec, error) {
	query := fmt.Sprintf("%s,day,,%s,%d,qfq", code, end.Format("2006-01-02"), count)
	api := "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=" + url.QueryEscape(query)
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int `json:"code"`
		Data map[string]struct {
			Qfqday [][]json.RawMessage `json:"qfqday"`
			Day    [][]json.RawMessage `json:"day"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	item, ok := payload.Data[code]
	if !ok {
		return nil, fmt.Errorf("腾讯没有返回 %s", code)
	}
	rows := item.Qfqday
	if len(rows) == 0 {
		rows = item.Day
	}
	out := make([]barRec, 0, len(rows))
	for _, row := range rows {
		if len(row) < 6 {
			continue
		}
		d, ok := ParseDate(rawString(row[0]))
		if !ok {
			continue
		}
		o := rawFloat(row[1])
		c := rawFloat(row[2])
		h := rawFloat(row[3])
		l := rawFloat(row[4])
		v := rawFloat(row[5])
		if !Valid(o) || !Valid(c) || !Valid(h) || !Valid(l) {
			continue
		}
		// 腾讯日线成交量单位为“手”，换算成股；成交额用均价估算。
		volShares := v * 100
		out = append(out, barRec{
			Date: d, Open: o, High: h, Low: l, Close: c,
			Volume: volShares, Amount: (h + l + c) / 3 * volShares,
		})
	}
	return out, nil
}

func rawString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return strings.Trim(string(raw), `"`)
}

func rawFloat(raw json.RawMessage) float64 {
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return f
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, err := strconv.ParseFloat(s, 64)
		if err == nil {
			return v
		}
	}
	return math.NaN()
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// ── 新浪前复权日线（原始价 ÷ 复权因子） ──────────────────

func fetchSinaKline(symbol string, bars int) (*Frame, error) {
	return fetchSinaKlineCode(ExchangeCode(symbol), bars)
}

func sinaIsIndex(code string) bool {
	return code == "sh"+indexSymbol || code == "sz"+indexSymbol || code == indexSymbol
}

func fetchSinaKlineCode(code string, bars int) (*Frame, error) {
	api := fmt.Sprintf("https://money.finance.sina.com.cn/quotes_service/api/json_v2.php/CN_MarketData.getKLineData?symbol=%s&scale=240&ma=no&datalen=%d", code, bars)
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://finance.sina.com.cn")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rows []struct {
		Day    string `json:"day"`
		Open   string `json:"open"`
		High   string `json:"high"`
		Low    string `json:"low"`
		Close  string `json:"close"`
		Volume string `json:"volume"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("新浪行情为空")
	}
	// 个股用新浪前复权因子把原始价换算成前复权价；指数不复权。
	var factors []sinaFactor
	if !sinaIsIndex(code) {
		factors, err = fetchSinaFactors(code)
		if err != nil {
			return nil, fmt.Errorf("新浪复权因子获取失败: %w", err)
		}
	}
	f := &Frame{Symbol: code, Ind: map[string][]float64{}}
	for _, row := range rows {
		d, ok := ParseDate(row.Day)
		if !ok {
			continue
		}
		o, _ := strconv.ParseFloat(row.Open, 64)
		h, _ := strconv.ParseFloat(row.High, 64)
		l, _ := strconv.ParseFloat(row.Low, 64)
		c, _ := strconv.ParseFloat(row.Close, 64)
		v, _ := strconv.ParseFloat(row.Volume, 64)
		if c <= 0 {
			continue
		}
		if len(factors) > 0 {
			factor, ok := sinaFactorAt(factors, d)
			if !ok || factor <= 0 {
				continue
			}
			o, h, l, c = o/factor, h/factor, l/factor, c/factor
		}
		f.Dates = append(f.Dates, d)
		f.Open = append(f.Open, o)
		f.High = append(f.High, h)
		f.Low = append(f.Low, l)
		f.Close = append(f.Close, c)
		f.Volume = append(f.Volume, v)
		f.Amount = append(f.Amount, (h+l+c)/3*v)
	}
	if f.Len() == 0 {
		return nil, errors.New("新浪行情为空")
	}
	f.SortAndDedup()
	return f, nil
}

type sinaFactor struct {
	Date   time.Time
	Factor float64
}

// fetchSinaFactors 读取新浪前复权因子，形如：
// var sz000333qfq={"total":17,"data":[{"d":"2026-11-30","f":"1.0"},...]};
func fetchSinaFactors(code string) ([]sinaFactor, error) {
	api := fmt.Sprintf("https://finance.sina.com.cn/realstock/company/%s/qfq.js", code)
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://finance.sina.com.cn")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	text := string(body)
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil, errors.New("新浪复权因子格式异常")
	}
	var payload struct {
		Data []struct {
			D string `json:"d"`
			F string `json:"f"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &payload); err != nil {
		return nil, err
	}
	out := make([]sinaFactor, 0, len(payload.Data))
	for _, item := range payload.Data {
		d, ok := ParseDate(item.D)
		if !ok {
			continue
		}
		fv, err := strconv.ParseFloat(item.F, 64)
		if err != nil || fv <= 0 {
			continue
		}
		out = append(out, sinaFactor{Date: dateOnly(d), Factor: fv})
	}
	if len(out) == 0 {
		return nil, errors.New("新浪复权因子为空")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}

// sinaFactorAt 取不晚于该交易日的最近一次复权因子。
func sinaFactorAt(factors []sinaFactor, day time.Time) (float64, bool) {
	day = dateOnly(day)
	lo, hi := 0, len(factors)-1
	found := -1
	for lo <= hi {
		mid := (lo + hi) / 2
		if !factors[mid].Date.After(day) {
			found = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if found < 0 {
		return 0, false
	}
	return factors[found].Factor, true
}

// ── 实时快照 ──────────────────────────────────────────────

// Quote 盘中快照。
type Quote struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	Open      float64 `json:"open"`
	PrevClose float64 `json:"prev_close"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Volume    float64 `json:"volume"`
	Amount    float64 `json:"amount"`
	Time      string  `json:"time"`
}

// Pct 涨跌幅。
func (q Quote) Pct() float64 {
	if q.PrevClose <= 0 {
		return 0
	}
	return q.Price/q.PrevClose - 1
}

// applyQuotesToPositions 把实时快照写回持仓的 LastPrice。
// 只更新拿到有效价格的股票，网络失败时不会清空原值。
func applyQuotesToPositions(store *Store, quotes map[string]Quote) int {
	if store == nil || len(quotes) == 0 {
		return 0
	}
	return store.ApplyQuotePrices(quotes)
}

// ApplyQuotePrices 批量把实时价写回持仓，只落盘一次，避免每只股票都重写账本。
func (s *Store) ApplyQuotePrices(quotes map[string]Quote) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := 0
	for i := range s.state.Positions {
		pos := &s.state.Positions[i]
		q, ok := quotes[pos.Symbol]
		if !ok || q.Price <= 0 || !Valid(q.Price) {
			continue
		}
		stamp := quoteStamp(q)
		if pos.LastPrice == q.Price && (stamp == "" || pos.QuoteTime == stamp) {
			continue
		}
		pos.LastPrice = q.Price
		if stamp != "" {
			pos.QuoteTime = stamp
		}
		updated++
	}
	if updated > 0 {
		_ = s.saveLocked()
	}
	return updated
}

// quoteStamp 把腾讯/新浪的行情时间统一成 “2006-01-02 15:04”。
// 拿不到可识别时间时保留原值，界面会原样显示。
func quoteStamp(q Quote) string {
	raw := strings.TrimSpace(q.Time)
	if raw == "" {
		return ""
	}
	if len(raw) == 14 {
		if t, err := time.ParseInLocation("20060102150405", raw, time.Local); err == nil {
			return t.Format("2006-01-02 15:04")
		}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t.Format("2006-01-02 15:04")
		}
	}
	return raw
}

// fetchQuotesFn 单独抽出来，便于测试时替换实时行情。
var fetchQuotesFn = FetchQuotes

// FetchQuotes 实时行情：腾讯优先，新浪回退。
func FetchQuotes(symbols []string) map[string]Quote {
	out := fetchTencentQuotes(symbols)
	if len(out) == len(symbols) {
		return out
	}
	for k, v := range fetchSinaQuotes(symbols) {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
}

// quoteTimeValue 把腾讯/新浪的行情时间解析为北京时间；解析失败返回 false。
func quoteTimeValue(q Quote) (time.Time, bool) {
	raw := strings.TrimSpace(q.Time)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"20060102150405", "200601021504", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func fetchTencentQuotes(symbols []string) map[string]Quote {
	out := map[string]Quote{}
	if len(symbols) == 0 {
		return out
	}
	codes := make([]string, 0, len(symbols))
	for _, s := range symbols {
		codes = append(codes, ExchangeCode(s))
	}
	api := "https://qt.gtimg.cn/q=" + strings.Join(codes, ",")
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	for _, line := range strings.Split(string(body), ";") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "v_") || !strings.Contains(line, "=\"") {
			continue
		}
		head, rest, _ := strings.Cut(line, "=\"")
		code := strings.TrimPrefix(head, "v_")
		rest = strings.TrimSuffix(rest, "\"")
		fields := strings.Split(rest, "~")
		if len(fields) < 35 {
			continue
		}
		symbol := code
		if len(code) > 2 {
			symbol = code[2:]
		}
		if symbol == "HSI" {
			symbol = "HSI"
		}
		q := Quote{
			Symbol:    symbol,
			Price:     pickFloat(fields, 3),
			PrevClose: pickFloat(fields, 4),
			Open:      pickFloat(fields, 5),
			High:      pickFloat(fields, 33),
			Low:       pickFloat(fields, 34),
			Volume:    pickFloat(fields, 6),
		}
		if len(fields) > 37 {
			q.Amount = pickFloat(fields, 37) * 10000
		}
		if len(fields) > 30 {
			q.Time = fields[30]
		}
		if q.Price <= 0 {
			continue
		}
		out[symbol] = q
	}
	return out
}

func fetchSinaQuotes(symbols []string) map[string]Quote {
	out := map[string]Quote{}
	if len(symbols) == 0 {
		return out
	}
	codes := make([]string, 0, len(symbols))
	for _, s := range symbols {
		codes = append(codes, ExchangeCode(s))
	}
	api := "https://hq.sinajs.cn/list=" + strings.Join(codes, ",")
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://finance.sina.com.cn")
	resp, err := httpClient.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	for _, line := range strings.Split(string(body), ";") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "=\"") {
			continue
		}
		head, rest, _ := strings.Cut(line, "=\"")
		code := strings.TrimPrefix(strings.TrimSpace(head), "var hq_str_")
		fields := strings.Split(strings.TrimSuffix(rest, "\""), ",")
		if len(fields) < 10 {
			continue
		}
		symbol := code
		if len(code) > 2 {
			symbol = code[2:]
		}
		q := Quote{
			Symbol:    symbol,
			Open:      atof(fields[1]),
			PrevClose: atof(fields[2]),
			Price:     atof(fields[3]),
			High:      atof(fields[4]),
			Low:       atof(fields[5]),
			Volume:    atof(fields[8]),
			Amount:    atof(fields[9]),
		}
		if len(fields) > 31 {
			q.Time = fields[30] + " " + fields[31]
		}
		if q.Price > 0 {
			out[symbol] = q
		}
	}
	return out
}

func pickFloat(fields []string, i int) float64 {
	if i < 0 || i >= len(fields) {
		return 0
	}
	return atof(fields[i])
}

func atof(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
