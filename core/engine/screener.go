package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// DefaultScreenUniverse 是指数成分接口不可用时的内置观察池。
// 它只用于筛选候选，不是买入建议；用户也可以传入自己的代码列表。
var DefaultScreenUniverse = []Watch{
	{Symbol: "600519", Name: "贵州茅台", Exchange: "sh", Sector: "白酒"},
	{Symbol: "000858", Name: "五粮液", Exchange: "sz", Sector: "白酒"},
	{Symbol: "600036", Name: "招商银行", Exchange: "sh", Sector: "银行"},
	{Symbol: "601318", Name: "中国平安", Exchange: "sh", Sector: "保险"},
	{Symbol: "600030", Name: "中信证券", Exchange: "sh", Sector: "券商"},
	{Symbol: "601899", Name: "紫金矿业", Exchange: "sh", Sector: "有色"},
	{Symbol: "600489", Name: "中金黄金", Exchange: "sh", Sector: "黄金"},
	{Symbol: "601088", Name: "中国神华", Exchange: "sh", Sector: "煤炭"},
	{Symbol: "600900", Name: "长江电力", Exchange: "sh", Sector: "公用事业"},
	{Symbol: "600938", Name: "中国海油", Exchange: "sh", Sector: "石油石化"},
	{Symbol: "601857", Name: "中国石油", Exchange: "sh", Sector: "石油石化"},
	{Symbol: "600028", Name: "中国石化", Exchange: "sh", Sector: "石油石化"},
	{Symbol: "000333", Name: "美的集团", Exchange: "sz", Sector: "家电"},
	{Symbol: "000651", Name: "格力电器", Exchange: "sz", Sector: "家电"},
	{Symbol: "600887", Name: "伊利股份", Exchange: "sh", Sector: "食品饮料"},
	{Symbol: "603288", Name: "海天味业", Exchange: "sh", Sector: "食品饮料"},
	{Symbol: "600276", Name: "恒瑞医药", Exchange: "sh", Sector: "创新药"},
	{Symbol: "603259", Name: "药明康德", Exchange: "sh", Sector: "医药外包"},
	{Symbol: "300760", Name: "迈瑞医疗", Exchange: "sz", Sector: "医疗器械"},
	{Symbol: "000661", Name: "长春高新", Exchange: "sz", Sector: "生物医药"},
	{Symbol: "002594", Name: "比亚迪", Exchange: "sz", Sector: "新能源车"},
	{Symbol: "300750", Name: "宁德时代", Exchange: "sz", Sector: "电池"},
	{Symbol: "601012", Name: "隆基绿能", Exchange: "sh", Sector: "光伏"},
	{Symbol: "002129", Name: "TCL中环", Exchange: "sz", Sector: "光伏"},
	{Symbol: "600438", Name: "通威股份", Exchange: "sh", Sector: "光伏"},
	{Symbol: "002475", Name: "立讯精密", Exchange: "sz", Sector: "消费电子"},
	{Symbol: "002415", Name: "海康威视", Exchange: "sz", Sector: "安防"},
	{Symbol: "002236", Name: "大华股份", Exchange: "sz", Sector: "AI视觉"},
	{Symbol: "000977", Name: "浪潮信息", Exchange: "sz", Sector: "AI算力"},
	{Symbol: "002230", Name: "科大讯飞", Exchange: "sz", Sector: "AI应用"},
	{Symbol: "600584", Name: "长电科技", Exchange: "sh", Sector: "半导体"},
	{Symbol: "603501", Name: "韦尔股份", Exchange: "sh", Sector: "半导体"},
	{Symbol: "688981", Name: "中芯国际", Exchange: "sh", Sector: "半导体"},
	{Symbol: "002371", Name: "北方华创", Exchange: "sz", Sector: "半导体设备"},
	{Symbol: "300308", Name: "中际旭创", Exchange: "sz", Sector: "光模块"},
	{Symbol: "300502", Name: "新易盛", Exchange: "sz", Sector: "光模块"},
	{Symbol: "000725", Name: "京东方A", Exchange: "sz", Sector: "面板"},
	{Symbol: "600150", Name: "中国船舶", Exchange: "sh", Sector: "军工"},
	{Symbol: "600893", Name: "航发动力", Exchange: "sh", Sector: "军工"},
	{Symbol: "601728", Name: "中国电信", Exchange: "sh", Sector: "通信"},
	{Symbol: "600941", Name: "中国移动", Exchange: "sh", Sector: "通信"},
	{Symbol: "000001", Name: "平安银行", Exchange: "sz", Sector: "银行"},
	{Symbol: "600000", Name: "浦发银行", Exchange: "sh", Sector: "银行"},
	{Symbol: "601166", Name: "兴业银行", Exchange: "sh", Sector: "银行"},
	{Symbol: "601398", Name: "工商银行", Exchange: "sh", Sector: "银行"},
	{Symbol: "601288", Name: "农业银行", Exchange: "sh", Sector: "银行"},
	{Symbol: "600309", Name: "万华化学", Exchange: "sh", Sector: "化工"},
	{Symbol: "600426", Name: "华鲁恒升", Exchange: "sh", Sector: "化工"},
	{Symbol: "002304", Name: "洋河股份", Exchange: "sz", Sector: "白酒"},
	{Symbol: "000568", Name: "泸州老窖", Exchange: "sz", Sector: "白酒"},
	{Symbol: "600809", Name: "山西汾酒", Exchange: "sh", Sector: "白酒"},
	{Symbol: "601919", Name: "中远海控", Exchange: "sh", Sector: "航运"},
	{Symbol: "600019", Name: "宝钢股份", Exchange: "sh", Sector: "钢铁"},
	{Symbol: "601816", Name: "京沪高铁", Exchange: "sh", Sector: "交运"},
	{Symbol: "600048", Name: "保利发展", Exchange: "sh", Sector: "地产"},
	{Symbol: "000002", Name: "万科A", Exchange: "sz", Sector: "地产"},
	{Symbol: "600690", Name: "海尔智家", Exchange: "sh", Sector: "家电"},
	{Symbol: "603986", Name: "兆易创新", Exchange: "sh", Sector: "半导体"},
	{Symbol: "688041", Name: "海光信息", Exchange: "sh", Sector: "AI算力"},
	{Symbol: "688256", Name: "寒武纪", Exchange: "sh", Sector: "AI算力"},
}

// ScreenOptions 筛选参数。
type ScreenOptions struct {
	Limit         int
	Top           int
	Days          int
	Symbols       []string
	IncludeEvents bool
	IncludeETFs   *bool
	Refresh       bool
}

type screenMember struct {
	Symbol   string
	Name     string
	Exchange string
	Sector   string
}

func metricsFor(frame *Frame, days int) map[string]float64 {
	if frame == nil || frame.Len() < 60 {
		return nil
	}
	windowSize := days
	if windowSize < 61 {
		windowSize = 61
	}
	windowSize++
	if frame.Len() < windowSize {
		windowSize = frame.Len()
	}
	start := frame.Len() - windowSize
	closes := frame.Close[start:]
	if len(closes) < 61 {
		return nil
	}
	last := closes[len(closes)-1]
	pct20, pct60 := 0.0, 0.0
	if len(closes) > 21 {
		pct20 = last/closes[len(closes)-21] - 1
	}
	pct60 = last/closes[len(closes)-61] - 1
	returns := []float64{}
	for i := 1; i < len(closes); i++ {
		if closes[i-1] > 0 {
			returns = append(returns, closes[i]/closes[i-1]-1)
		}
	}
	volatility := 0.0
	if len(returns) > 1 {
		_, std := meanStd(returns)
		volatility = std * math.Sqrt(250)
	}
	ma60, ma120 := 0.0, 0.0
	for i := len(closes) - 60; i < len(closes); i++ {
		ma60 += closes[i]
	}
	ma60 /= 60
	n120 := minInt(120, len(closes))
	for i := len(closes) - n120; i < len(closes); i++ {
		ma120 += closes[i]
	}
	ma120 /= float64(n120)
	amounts := frame.Amount
	if len(amounts) < frame.Len() {
		amounts = make([]float64, frame.Len())
		for i := range amounts {
			amounts[i] = frame.Close[i] * frame.Volume[i]
		}
	}
	avgAmount := 0.0
	nAmount := minInt(20, len(amounts))
	for i := len(amounts) - nAmount; i < len(amounts); i++ {
		avgAmount += amounts[i]
	}
	avgAmount /= float64(maxInt(nAmount, 1))
	listingDays := int(dateOnly(Now()).Sub(dateOnly(frame.Dates[0])).Hours() / 24)
	return map[string]float64{
		"price": last, "pct20": pct20, "pct60": pct60, "volatility": volatility,
		"avg_amount": avgAmount, "last_volume": frame.Volume[frame.Len()-1],
		"ma60": ma60, "ma120": ma120, "listing_days": float64(maxInt(listingDays, 0)),
		"history_bars": float64(frame.Len()),
	}
}

func corrWithPool(frame *Frame, pool map[string]*Frame, poolNames map[string]string, bars int) (*float64, string, string) {
	if frame == nil || frame.Len() < 40 || len(pool) == 0 {
		return nil, "", ""
	}
	left := returnsByDate(frame, bars)
	best := math.Inf(-1)
	bestSymbol, bestName := "", ""
	for symbol, other := range pool {
		if other == nil || other.Len() < 40 {
			continue
		}
		right := returnsByDate(other, bars)
		dates := []string{}
		for d := range left {
			if _, ok := right[d]; ok {
				dates = append(dates, d)
			}
		}
		sort.Strings(dates)
		if len(dates) > bars {
			dates = dates[len(dates)-bars:]
		}
		if len(dates) < 20 {
			continue
		}
		x, y := make([]float64, len(dates)), make([]float64, len(dates))
		for i, d := range dates {
			x[i] = left[d]
			y[i] = right[d]
		}
		v, ok := pearson(x, y)
		if !ok {
			continue
		}
		if v > best {
			best = v
			bestSymbol = symbol
			bestName = poolNames[symbol]
			if bestName == "" {
				bestName = symbol
			}
		}
	}
	if bestSymbol == "" {
		return nil, "", ""
	}
	return &best, bestSymbol, bestName
}

func screenScore(metrics map[string]float64, corr *float64, s Settings) float64 {
	score := 50.0
	if metrics["price"] > metrics["ma60"] {
		score += 12
	} else {
		score -= 12
	}
	if metrics["ma60"] > metrics["ma120"] {
		score += 8
	} else {
		score -= 8
	}
	if metrics["pct60"] > 0 {
		score += 10
	} else {
		score -= 10
	}
	if s.ScreenMinAmount > 0 {
		score += math.Min(10, metrics["avg_amount"]/s.ScreenMinAmount*5)
	}
	if corr == nil {
		score += 4
	} else if *corr <= 0.5 {
		score += 8
	} else if *corr <= s.ScreenMaxCorr {
		score += 3
	} else {
		score -= 10
	}
	if metrics["volatility"] <= 0.30 {
		score += 5
	} else if metrics["volatility"] > s.ScreenMaxVol {
		score -= 5
	}
	return math.Round(math.Max(0, math.Min(score, 100))*10) / 10
}

func amountText(value float64) string {
	if value >= 1e8 {
		return fmt.Sprintf("%.2f亿", value/1e8)
	}
	if value >= 1e4 {
		return fmt.Sprintf("%.0f万", value/1e4)
	}
	return fmt.Sprintf("%.0f", value)
}

// ScreenProgress 是候选筛选的进度快照，供 App 后台任务轮询显示进度条。
type ScreenProgress struct {
	Running bool    `json:"running"`
	Phase   string  `json:"phase"`
	Label   string  `json:"label"`
	Message string  `json:"message"`
	Done    int     `json:"done"`
	Total   int     `json:"total"`
	Percent float64 `json:"percent"`
}

type screenProgressEmitter struct {
	mu sync.Mutex
	fn func(ScreenProgress)
}

func (e *screenProgressEmitter) emit(phase, label, message string, done, total int, percent float64) {
	if e == nil || e.fn == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fn(ScreenProgress{
		Running: true, Phase: phase, Label: label, Message: message,
		Done: done, Total: total, Percent: percent,
	})
}

func screenPercent(base, span float64, done, total int) float64 {
	if total <= 0 || done <= 0 {
		return base
	}
	ratio := float64(done) / float64(total)
	if ratio > 1 {
		ratio = 1
	}
	return math.Round((base+span*ratio)*10) / 10
}

// Screen 从沪深300+中证500 成分池或用户给定代码中筛选候选。
func (d *Desk) Screen(opts ScreenOptions) (ScreenResult, error) {
	return d.ScreenWithProgress(opts, nil)
}

// ScreenWithProgress 与 Screen 相同，但会在加载日线与计算指标阶段回调进度。
func (d *Desk) ScreenWithProgress(opts ScreenOptions, onProgress func(ScreenProgress)) (ScreenResult, error) {
	reporter := &screenProgressEmitter{fn: onProgress}
	reporter.emit("preparing", "准备筛选", "正在读取参数和股票池…", 0, 0, 1)
	d.mu.Lock()
	s := d.settings
	watchlist := append([]Watch(nil), d.watchlist...)
	d.mu.Unlock()
	days := opts.Days
	if days <= 0 {
		days = s.ScreenDays
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 1000
	}
	if limit > 1000 {
		limit = 1000
	}
	top := opts.Top
	if top <= 0 {
		top = 10
	}
	if top > 50 {
		top = 50
	}
	members := []screenMember{}
	meta := map[string]Watch{}
	for _, w := range watchlist {
		meta[w.Symbol] = w
	}
	label := "自定义代码"
	notes := []string{}
	if len(opts.Symbols) > 0 {
		reporter.emit("universe", "准备代码", "正在整理你输入的代码…", 0, 0, 2)
		for _, raw := range opts.Symbols {
			symbol, ok := NormalizeSymbol(raw)
			if !ok {
				continue
			}
			if len(members) >= limit {
				break
			}
			w, has := meta[symbol]
			if !has {
				w = Watch{Symbol: symbol, Name: symbol, Exchange: InferExchange(symbol), Sector: "其他"}
			}
			members = append(members, screenMember{Symbol: w.Symbol, Name: w.Name, Exchange: w.Exchange, Sector: w.Sector})
		}
	} else {
		reporter.emit("universe", "加载股票池", "正在获取沪深300+中证500成分…", 0, 0, 2)
		universe := loadScreenUniverse(s, opts.Refresh)
		label = universe.Label
		if universe.Note != "" {
			notes = append(notes, universe.Note)
		}
		includeETFs := s.ScreenIncludeETFs
		if opts.IncludeETFs != nil {
			includeETFs = *opts.IncludeETFs
		}
		stockLimit := limit
		etfList := []Watch{}
		if includeETFs {
			etfList = DefaultETFUniverse
			if limit < 100 && len(etfList) > 0 {
				reserve := minInt(len(etfList), maxInt(2, limit/4))
				if stockLimit > reserve {
					stockLimit -= reserve
				}
			}
			label += " + ETF观察池"
		}
		seenMember := map[string]bool{}
		for _, w := range universe.Members {
			if len(members) >= stockLimit {
				break
			}
			seenMember[w.Symbol] = true
			members = append(members, screenMember{Symbol: w.Symbol, Name: w.Name, Exchange: w.Exchange, Sector: w.Sector})
		}
		for _, w := range etfList {
			if seenMember[w.Symbol] {
				continue
			}
			if limit < 100 && len(members) >= limit {
				break
			}
			seenMember[w.Symbol] = true
			members = append(members, screenMember{Symbol: w.Symbol, Name: w.Name, Exchange: w.Exchange, Sector: w.Sector})
		}
	}
	result := ScreenResult{IndexLabel: label, Days: days, Checked: len(members), Notes: notes}
	if len(members) == 0 {
		result.Notes = append(result.Notes, "没有可筛选的代码。")
		reporter.emit("done", "筛选完成", "没有可筛选的代码。", 0, 0, 100)
		return result, nil
	}

	// 自选池（用于相关性计算）与候选日线合并成一个后台加载队列，
	// 这样首次筛选大量下载时也能持续报告统一的完成进度。
	watchSymbols := map[string]bool{}
	poolNames := map[string]string{}
	for _, w := range watchlist {
		watchSymbols[w.Symbol] = true
		poolNames[w.Symbol] = w.Name
	}
	type screenLoadJob struct {
		symbol string
		name   string
		bars   int
		pool   bool
	}
	poolBars := maxInt(days+30, 150)
	historyBars := maxInt(750, days+30)
	loadJobs := []screenLoadJob{}
	for _, w := range watchlist {
		loadJobs = append(loadJobs, screenLoadJob{symbol: w.Symbol, name: w.Name, bars: poolBars, pool: true})
	}
	for _, member := range members {
		if watchSymbols[member.Symbol] {
			continue
		}
		if allowed, _ := BoardAllowed(member.Symbol, member.Name, s); !allowed {
			continue
		}
		loadJobs = append(loadJobs, screenLoadJob{symbol: member.Symbol, name: member.Name, bars: historyBars})
	}
	totalLoad := len(loadJobs)
	if totalLoad > 0 {
		reporter.emit("loading", "下载日线", fmt.Sprintf("准备加载 %d 只标的历史行情…", totalLoad), 0, totalLoad, screenPercent(5, 83, 0, totalLoad))
	}
	pool := map[string]*Frame{}
	poolErrors := []string{}
	frames := map[string]*Frame{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan screenLoadJob)
	workers := maxInt(1, s.ScreenWorkers)
	if len(members) > 200 && workers < 6 {
		// 指数成分池较大，首次筛选要拉数百只日线；6 路并发通常仍在数据源容忍范围内。
		workers = 6
	}
	doneLoad := 0
	for i := 0; i < workers && totalLoad > 0; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				f, err := LoadHistory(s, job.symbol, job.bars, opts.Refresh)
				mu.Lock()
				if job.pool {
					if err != nil || f == nil || f.Len() < 40 {
						poolErrors = append(poolErrors, fmt.Sprintf("%s(%s) 行情获取失败", job.name, job.symbol))
					} else {
						pool[job.symbol] = f
					}
				} else if err == nil && f != nil {
					frames[job.symbol] = f
				}
				doneLoad++
				current := doneLoad
				// 在锁内按完成顺序发出进度，避免多个 worker 的完成回调乱序导致进度条回退。
				reporter.emit("loading", "下载日线", fmt.Sprintf("正在加载 %d/%d 只标的历史行情…", current, totalLoad), current, totalLoad, screenPercent(5, 83, current, totalLoad))
				mu.Unlock()
			}
		}()
	}
	for _, job := range loadJobs {
		jobs <- job
	}
	close(jobs)
	wg.Wait()
	if len(poolErrors) > 0 {
		result.Notes = append(result.Notes, "现有自选行情有缺失："+joinStr(poolErrors[:minInt(3, len(poolErrors))], "；"))
	}

	passed := []Candidate{}
	totalEval := len(members)
	reporter.emit("evaluating", "计算指标", fmt.Sprintf("正在计算趋势、相关性与评分 0/%d…", totalEval), 0, totalEval, screenPercent(88, 10, 0, totalEval))
	for idx, member := range members {
		if idx > 0 {
			reporter.emit("evaluating", "计算指标", fmt.Sprintf("正在计算趋势、相关性与评分 %d/%d…", idx, totalEval), idx, totalEval, screenPercent(88, 10, idx, totalEval))
		}
		if watchSymbols[member.Symbol] {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "已在自选池"})
			continue
		}
		if allowed, reason := BoardAllowed(member.Symbol, member.Name, s); !allowed {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: reason})
			continue
		}
		upper := strings.ToUpper(member.Name)
		if strings.Contains(upper, "ST") || strings.Contains(member.Name, "退") {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "ST/退市风险"})
			continue
		}
		frame := frames[member.Symbol]
		metrics := metricsFor(frame, days)
		if metrics == nil {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "行情不足/停牌"})
			continue
		}
		if metrics["last_volume"] <= 0 {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "疑似停牌"})
			continue
		}
		isETF := IsFundSymbol(member.Symbol)
		minHistory := float64(s.ScreenMinHistory)
		minListing := float64(s.ScreenMinListingDays)
		minAmount := s.ScreenMinAmount
		if isETF {
			if minHistory > 250 {
				minHistory = 250
			}
			if minListing > 365 {
				minListing = 365
			}
			if minAmount > 20_000_000 {
				minAmount = 20_000_000
			}
		}
		if metrics["history_bars"] < minHistory {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "历史 K 线不足"})
			continue
		}
		if metrics["listing_days"] < minListing {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name, Reason: "上市时间不足"})
			continue
		}
		if metrics["avg_amount"] < minAmount {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name,
				Reason: fmt.Sprintf("流动性不足：20日均额 %s", amountText(metrics["avg_amount"]))})
			continue
		}
		if metrics["volatility"] > s.ScreenMaxVol {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name,
				Reason: fmt.Sprintf("波动过大：年化 %.0f%%", metrics["volatility"]*100)})
			continue
		}
		corr, corrSymbol, corrName := corrWithPool(frame, pool, poolNames, 120)
		if corr != nil && *corr > s.ScreenMaxCorr {
			result.Rejected = append(result.Rejected, Rejected{Symbol: member.Symbol, Name: member.Name,
				Reason: fmt.Sprintf("与现有池相关性过高：%s %.2f", corrName, *corr)})
			continue
		}
		var corrPtr *float64
		if corr != nil {
			v := round2(*corr)
			corrPtr = &v
		}
		passed = append(passed, Candidate{
			Symbol: member.Symbol, Name: member.Name, Exchange: member.Exchange, Sector: member.Sector,
			Price: round2(metrics["price"]), Pct20: round4(metrics["pct20"]), Pct60: round4(metrics["pct60"]),
			Volatility: round4(metrics["volatility"]), AvgAmount: round2(metrics["avg_amount"]),
			CorrMax: corrPtr, CorrSymbol: corrSymbol, CorrName: corrName,
			Score: screenScore(metrics, corr, s), ListingDays: int(metrics["listing_days"]),
		})
	}
	reporter.emit("evaluating", "计算指标", fmt.Sprintf("正在计算趋势、相关性与评分 %d/%d…", totalEval, totalEval), totalEval, totalEval, screenPercent(88, 10, totalEval, totalEval))
	sort.SliceStable(passed, func(i, j int) bool { return passed[i].Score > passed[j].Score })
	finalists := passed
	if len(finalists) > maxInt(top*3, 20) {
		finalists = finalists[:maxInt(top*3, 20)]
	}
	for _, item := range passed[len(finalists):] {
		result.Rejected = append(result.Rejected, Rejected{Symbol: item.Symbol, Name: item.Name, Reason: "排名靠后，未进入前排"})
	}
	sectorCount := map[string]int{}
	for _, w := range watchlist {
		sectorCount[w.Sector]++
	}
	etfAccepted := 0
	maxETFAccepted := maxInt(2, top/2)
	accepted := []Candidate{}
	for _, candidate := range finalists {
		isETF := IsFundSymbol(candidate.Symbol)
		if isETF && etfAccepted >= maxETFAccepted {
			result.Rejected = append(result.Rejected, Rejected{Symbol: candidate.Symbol, Name: candidate.Name,
				Reason: "本轮 ETF 候选已达名额上限"})
			continue
		}
		if candidate.Sector != "其他" && sectorCount[candidate.Sector] >= 2 {
			result.Rejected = append(result.Rejected, Rejected{Symbol: candidate.Symbol, Name: candidate.Name,
				Reason: "行业已有 2 只：" + candidate.Sector})
			continue
		}
		accepted = append(accepted, candidate)
		if isETF {
			etfAccepted++
		}
		if candidate.Sector != "其他" {
			sectorCount[candidate.Sector]++
		}
	}
	if opts.IncludeEvents && len(accepted) > 0 {
		symbols := []string{}
		for _, item := range accepted {
			symbols = append(symbols, item.Symbol)
		}
		reporter.emit("events", "检查事件", fmt.Sprintf("正在检查 %d 只候选的事件风险…", len(symbols)), 0, len(symbols), 98)
		events, note := LoadEventRisks(symbols, s)
		if note != "" {
			result.Notes = append(result.Notes, note)
		}
		kept := []Candidate{}
		for _, item := range accepted {
			items := events[item.Symbol]
			hard := BlockEvents(items)
			if len(hard) > 0 {
				result.Rejected = append(result.Rejected, Rejected{Symbol: item.Symbol, Name: item.Name,
					Reason: "事件否决：" + hard[0].Title})
				continue
			}
			if len(items) > 0 {
				item.Events = items[0].Title
			}
			kept = append(kept, item)
		}
		accepted = kept
		reporter.emit("events", "检查事件", "事件风险检查完成。", len(symbols), len(symbols), 99)
	}
	sort.SliceStable(accepted, func(i, j int) bool { return accepted[i].Score > accepted[j].Score })
	if len(accepted) > top {
		accepted = accepted[:top]
	}
	result.Passed = accepted
	reporter.emit("done", "筛选完成", fmt.Sprintf("通过 %d 只候选。", len(accepted)), totalEval, totalEval, 100)
	return result, nil
}

// FormatScreen 筛选结果文本。
func FormatScreen(result ScreenResult) string {
	lines := []string{
		fmt.Sprintf("【候选筛选】%s  检查 %d 只  数据窗口 %d 日", result.IndexLabel, result.Checked, result.Days),
		fmt.Sprintf("通过 %d 只，拒绝 %d 只。", len(result.Passed), len(result.Rejected)),
	}
	if len(result.Notes) > 0 {
		for i, item := range result.Notes {
			if i >= 3 {
				break
			}
			lines = append(lines, "- "+item)
		}
	}
	lines = append(lines, "")
	if len(result.Passed) == 0 {
		lines = append(lines, "没有通过全部硬过滤的标的。减少限制或换一个代码列表再看。")
	}
	for i, item := range result.Passed {
		lines = append(lines, fmt.Sprintf("%d. %s %s  %s  %s  筛选分 %.0f",
			i+1, item.Symbol, item.Name, item.Exchange, item.Sector, item.Score))
		lines = append(lines, fmt.Sprintf("   收盘 %.2f  20日 %+.1f%%  60日 %+.1f%%  年化波动 %.0f%%  20日均额 %s",
			item.Price, item.Pct20*100, item.Pct60*100, item.Volatility*100, amountText(item.AvgAmount)))
		corr := "无足够重叠"
		if item.CorrMax != nil {
			corr = fmt.Sprintf("%.2f（%s）", *item.CorrMax, item.CorrName)
		}
		event := "无"
		if item.Events != "" {
			event = item.Events
		}
		lines = append(lines, fmt.Sprintf("   与现有池最大相关 %s；事件：%s", corr, event))
	}
	if len(result.Rejected) > 0 {
		lines = append(lines, "", "【部分未通过】")
		for i, item := range result.Rejected {
			if i >= 10 {
				break
			}
			lines = append(lines, fmt.Sprintf("- %s %s：%s", item.Symbol, item.Name, item.Reason))
		}
	}
	lines = append(lines, "", "这是观察池候选，不是买入建议。先加入自选，再跑 scan / backtest 验证。")
	return strings.Join(lines, "\n")
}
