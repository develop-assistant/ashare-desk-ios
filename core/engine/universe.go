package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 东方财富 RPT_INDEX_TS_COMPONENT 的 TYPE 取值，已用新浪成分页交叉核对：
// 1 = 沪深300（000300），3 = 中证500（000905）。
const (
	indexMemberTypeCSI300 = "1"
	indexMemberTypeCSI500 = "3"
)

const (
	screenUniverseTTL  = 7 * 24 * time.Hour
	screenUniverseMin  = 600
	screenUniverseFile = "screen_universe.json"
)

// DefaultETFUniverse 流动性较好的常用场内 ETF 观察池，覆盖黄金/债券/跨境/红利/宽基/行业，
// 用于在候选筛选中补充与沪深300低相关、可独立运行的资产。
var DefaultETFUniverse = []Watch{
	{Symbol: "518880", Name: "黄金ETF", Exchange: "sh", Sector: "ETF-黄金", Sleeve: SleeveETF},
	{Symbol: "511010", Name: "国债ETF", Exchange: "sh", Sector: "ETF-债券", Sleeve: SleeveETF},
	{Symbol: "511260", Name: "十年国债ETF", Exchange: "sh", Sector: "ETF-债券", Sleeve: SleeveETF},
	{Symbol: "513100", Name: "纳指ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "513500", Name: "标普500ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "159920", Name: "恒生ETF", Exchange: "sz", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "513050", Name: "中概互联ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "159985", Name: "豆粕ETF", Exchange: "sz", Sector: "ETF-商品", Sleeve: SleeveETF},
	{Symbol: "510880", Name: "红利ETF", Exchange: "sh", Sector: "ETF-红利", Sleeve: SleeveETF},
	{Symbol: "515180", Name: "100红利ETF", Exchange: "sh", Sector: "ETF-红利", Sleeve: SleeveETF},
	{Symbol: "510300", Name: "沪深300ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "510500", Name: "中证500ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "510050", Name: "上证50ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "512100", Name: "中证1000ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "159915", Name: "创业板ETF", Exchange: "sz", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "588000", Name: "科创50ETF", Exchange: "sh", Sector: "ETF-宽基", Sleeve: SleeveETF},
	{Symbol: "512800", Name: "银行ETF", Exchange: "sh", Sector: "ETF-金融", Sleeve: SleeveETF},
	{Symbol: "512480", Name: "半导体ETF", Exchange: "sh", Sector: "ETF-科技", Sleeve: SleeveETF},
	{Symbol: "512660", Name: "军工ETF", Exchange: "sh", Sector: "ETF-军工", Sleeve: SleeveETF},
	{Symbol: "512010", Name: "医药ETF", Exchange: "sh", Sector: "ETF-医药", Sleeve: SleeveETF},
	{Symbol: "515030", Name: "新能源车ETF", Exchange: "sh", Sector: "ETF-新能源", Sleeve: SleeveETF},
}

// screenUniverseInfo 是一次筛选使用的股票池。
type screenUniverseInfo struct {
	Label    string
	Members  []Watch
	Note     string
	AsOf     time.Time
	Fallback bool
}

type universeCache struct {
	AsOf    time.Time `json:"as_of"`
	Label   string    `json:"label"`
	Source  string    `json:"source"`
	Members []Watch   `json:"members"`
}

type indexMemberRow struct {
	Code     string `json:"SECURITY_CODE"`
	Name     string `json:"SECURITY_NAME_ABBR"`
	Industry string `json:"INDUSTRY"`
}

// fetchIndexMembersFn 单独抽出来，便于测试时替换网络请求。
var fetchIndexMembersFn = fetchEastmoneyIndexMembers

func screenUniversePath(settings Settings) string {
	return filepath.Join(cacheDir(settings), screenUniverseFile)
}

func readScreenUniverseCache(settings Settings) (universeCache, bool) {
	var item universeCache
	raw, err := os.ReadFile(screenUniversePath(settings))
	if err != nil {
		return item, false
	}
	if err := json.Unmarshal(raw, &item); err != nil || len(item.Members) == 0 {
		return universeCache{}, false
	}
	return item, true
}

func writeScreenUniverseCache(settings Settings, item universeCache) error {
	return writeJSONAtomicFast(screenUniversePath(settings), item)
}

// fetchEastmoneyIndexMembers 拉取一个指数分类下的全部成分股。
// 分页上限按接口的 500 条处理；沪深300/中证500 都在一页内。
func fetchEastmoneyIndexMembers(typeCode string) ([]Watch, error) {
	const pageSize = 500
	out := []Watch{}
	seen := map[string]bool{}
	total := 0
	for page := 1; page <= 4; page++ {
		q := url.Values{}
		q.Set("reportName", "RPT_INDEX_TS_COMPONENT")
		q.Set("columns", "SECURITY_CODE,SECURITY_NAME_ABBR,INDUSTRY")
		q.Set("filter", fmt.Sprintf(`(TYPE="%s")`, typeCode))
		q.Set("pageNumber", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		api := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + q.Encode()
		req, _ := http.NewRequest(http.MethodGet, api, nil)
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Referer", "https://data.eastmoney.com/")
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		var payload struct {
			Result *struct {
				Data  []indexMemberRow `json:"data"`
				Count int              `json:"count"`
			} `json:"result"`
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		if !payload.Success || payload.Result == nil {
			msg := payload.Message
			if msg == "" {
				msg = "成分接口返回为空"
			}
			return nil, fmt.Errorf("%s", msg)
		}
		total = payload.Result.Count
		for _, row := range payload.Result.Data {
			code, ok := NormalizeSymbol(row.Code)
			if !ok || seen[code] {
				continue
			}
			name := strings.TrimSpace(row.Name)
			if name == "" {
				name = code
			}
			out = append(out, Watch{
				Symbol: code, Name: name,
				Exchange: InferExchange(code), Sector: cleanIndustry(row.Industry),
			})
			seen[code] = true
		}
		if len(payload.Result.Data) == 0 || len(out) >= total {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("指数成分为空")
	}
	return out, nil
}

// cleanIndustry 把“银行Ⅱ”这类申万二级后缀去掉，方便按行业去重。
func cleanIndustry(text string) string {
	text = strings.TrimSpace(text)
	text = strings.TrimSuffix(text, "Ⅲ")
	text = strings.TrimSuffix(text, "Ⅱ")
	text = strings.TrimSpace(text)
	if text == "" {
		return "其他"
	}
	return text
}

// mergeScreenUniverse 合并沪深300与中证500，并做最低数量校验。
func mergeScreenUniverse(csi300, csi500 []Watch) ([]Watch, error) {
	if len(csi300) < 250 {
		return nil, fmt.Errorf("沪深300成分不足：%d 只", len(csi300))
	}
	if len(csi500) < 400 {
		return nil, fmt.Errorf("中证500成分不足：%d 只", len(csi500))
	}
	seen := map[string]bool{}
	out := make([]Watch, 0, len(csi300)+len(csi500))
	for _, list := range [][]Watch{csi300, csi500} {
		for _, w := range list {
			if w.Symbol == "" || seen[w.Symbol] {
				continue
			}
			seen[w.Symbol] = true
			if w.Exchange == "" {
				w.Exchange = InferExchange(w.Symbol)
			}
			if w.Sector == "" {
				w.Sector = "其他"
			}
			out = append(out, w)
		}
	}
	if len(out) < screenUniverseMin {
		return nil, fmt.Errorf("指数成分合计不足：%d 只", len(out))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out, nil
}

func fetchScreenUniverse() ([]Watch, error) {
	type result struct {
		kind    string
		members []Watch
		err     error
	}
	ch := make(chan result, 2)
	go func() {
		members, err := fetchIndexMembersFn(indexMemberTypeCSI300)
		ch <- result{indexMemberTypeCSI300, members, err}
	}()
	go func() {
		members, err := fetchIndexMembersFn(indexMemberTypeCSI500)
		ch <- result{indexMemberTypeCSI500, members, err}
	}()
	var csi300, csi500 []Watch
	for i := 0; i < 2; i++ {
		item := <-ch
		if item.err != nil {
			return nil, item.err
		}
		switch item.kind {
		case indexMemberTypeCSI300:
			csi300 = item.members
		case indexMemberTypeCSI500:
			csi500 = item.members
		}
	}
	return mergeScreenUniverse(csi300, csi500)
}

// loadScreenUniverse 优先用 7 天内的成分缓存；过期或强制刷新时重新拉取。
// 网络和缓存都不可用时退回内置观察池，保证筛选功能仍能工作。
func loadScreenUniverse(settings Settings, refresh bool) screenUniverseInfo {
	cached, hasCache := readScreenUniverseCache(settings)
	fresh := hasCache && len(cached.Members) >= screenUniverseMin && Now().Sub(cached.AsOf) < screenUniverseTTL
	if !refresh && fresh {
		label := cached.Label
		if label == "" {
			label = "沪深300+中证500"
		}
		return screenUniverseInfo{
			Label: label, Members: cached.Members, AsOf: cached.AsOf,
			Note: fmt.Sprintf("指数成分 %d 只，更新于 %s，本地缓存 7 天。", len(cached.Members), cached.AsOf.Format("2006-01-02")),
		}
	}

	members, err := fetchScreenUniverse()
	if err == nil {
		item := universeCache{
			AsOf: Now(), Label: "沪深300+中证500", Source: "东方财富", Members: members,
		}
		_ = writeScreenUniverseCache(settings, item)
		return screenUniverseInfo{
			Label: item.Label, Members: members, AsOf: item.AsOf,
			Note: fmt.Sprintf("指数成分 %d 只，更新于 %s，来源东方财富。", len(members), item.AsOf.Format("2006-01-02")),
		}
	}

	if hasCache && len(cached.Members) > 0 {
		label := cached.Label
		if label == "" {
			label = "沪深300+中证500"
		}
		return screenUniverseInfo{
			Label: label, Members: cached.Members, AsOf: cached.AsOf,
			Note: fmt.Sprintf("指数成分更新失败（%s），使用 %s 的本地缓存。", err.Error(), cached.AsOf.Format("2006-01-02")),
		}
	}

	return screenUniverseInfo{
		Label: "内置观察池", Members: DefaultScreenUniverse, Fallback: true,
		Note: fmt.Sprintf("指数成分接口不可用（%s），退回内置观察池 %d 只。", err.Error(), len(DefaultScreenUniverse)),
	}
}
