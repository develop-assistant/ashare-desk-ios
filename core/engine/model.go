// Package engine 是 A股操盘台的确定性交易内核。
//
// 全部决策（信号、止损、仓位、组合风险、撮合、复盘统计、回测）都在这里，
// 不依赖任何大模型，也不依赖 Python 运行时。iOS 界面只负责展示和录入。
package engine

import "time"

// Sleeve 策略袖套。股票和 ETF/指数基金分开管理，避免把指数趋势单
// 和个股突破单混在同一套仓位与冷却规则里。
const (
	SleeveStock = "stock"
	SleeveETF   = "etf"
)

// Watch 自选池条目。
type Watch struct {
	Symbol    string       `json:"symbol"`
	Name      string       `json:"name"`
	Exchange  string       `json:"exchange"`
	Sector    string       `json:"sector"`
	Sleeve    string       `json:"sleeve,omitempty"`
	T0        bool         `json:"t0"`
	RiskClass ETFRiskClass `json:"risk_class,omitempty"`
}

// Signal 策略产出的买点。条件共振成立才会出现，不做模糊打分。
type Signal struct {
	Symbol   string  `json:"symbol"`
	Name     string  `json:"name"`
	Strategy string  `json:"strategy"`
	Stage    string  `json:"stage"`
	Score    float64 `json:"score"`
	Price    float64 `json:"price"`
	Stop     float64 `json:"stop"`
	Target   float64 `json:"target"`
	Reason   string  `json:"reason"`
	Sector   string  `json:"sector"`
	Sleeve   string  `json:"sleeve,omitempty"`

	// 仅内核使用：时间止损后首次再入场的额外约束，不序列化给界面。
	reentryHalf    bool
	reentryEVBonus float64
}

// Order 一张计划单。只描述“如果开盘条件满足该怎么做”，不是券商委托。
type Order struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	Side        string  `json:"side"`
	Qty         int     `json:"qty"`
	RefPrice    float64 `json:"ref_price"`
	Stop        float64 `json:"stop"`
	Target      float64 `json:"target"`
	Strategy    string  `json:"strategy"`
	Reason      string  `json:"reason"`
	RiskCash    float64 `json:"risk_cash"`
	PositionPct float64 `json:"position_pct"`
	EV          float64 `json:"ev"`
	Sector      string  `json:"sector"`
	Stage       string  `json:"stage"`
	StopAfter   float64 `json:"stop_after"`
	ExitKind    string  `json:"exit_kind"`
	RiskNote    string  `json:"risk_note"`
	Sleeve      string  `json:"sleeve,omitempty"`
}

// Position 账本持仓。
type Position struct {
	Symbol     string  `json:"symbol"`
	Name       string  `json:"name"`
	Sector     string  `json:"sector"`
	Qty        int     `json:"qty"`
	AvgCost    float64 `json:"avg_cost"`
	Stop       float64 `json:"stop"`
	Target     float64 `json:"target"`
	Strategy   string  `json:"strategy"`
	OpenedOn   string  `json:"opened_on"`
	EntryPrice float64 `json:"entry_price"`
	HalfTaken  bool    `json:"half_taken"` // 已按目标或盈利减仓，启用保本与移动止损
	CostTotal  float64 `json:"cost_total"`
	LastPrice  float64 `json:"last_price"`
	QuoteTime  string  `json:"quote_time,omitempty"`
	// DividendGross 当前持仓尚未在卖出时结算股息税的税前现金分红合计。
	DividendGross float64 `json:"dividend_gross,omitempty"`
}

// Account 账户现金与权益。
type Account struct {
	Cash       float64 `json:"cash"`
	PeakEquity float64 `json:"peak_equity"`
	LastEquity float64 `json:"last_equity"`
	DayPnlPct  float64 `json:"day_pnl_pct"`
	LossStreak int     `json:"loss_streak"`
}

// Trade 一条成交记录。
type Trade struct {
	ID       int      `json:"id"`
	TS       string   `json:"ts"`
	Symbol   string   `json:"symbol"`
	Name     string   `json:"name"`
	Side     string   `json:"side"`
	Price    float64  `json:"price"`
	Qty      int      `json:"qty"`
	Fee      float64  `json:"fee"`
	Tax      float64  `json:"tax,omitempty"`
	Pnl      *float64 `json:"pnl"`
	Strategy string   `json:"strategy"`
	Note     string   `json:"note"`

	// 卖出时的结构化退出信息，用于时间止损后的再入场约束，避免依赖中文备注。
	ExitKind   string  `json:"exit_kind,omitempty"`
	ExitReason string  `json:"exit_reason,omitempty"`
	EntryPrice float64 `json:"entry_price,omitempty"`
	ExitATR    float64 `json:"exit_atr,omitempty"`
	HoldHigh   float64 `json:"hold_high,omitempty"`
	HeldDays   int     `json:"held_days,omitempty"`
}

// TradeExitMeta 卖出一笔时写入的结构化退出上下文。
type TradeExitMeta struct {
	ExitKind   string
	ExitReason string
	EntryPrice float64
	ExitATR    float64
	HoldHigh   float64
	HeldDays   int
}

// PendingOrder 本地模拟挂单（不是券商委托）。
type PendingOrder struct {
	ID          int     `json:"id"`
	PlanCreated string  `json:"plan_created"`
	PlanAsof    string  `json:"plan_asof"`
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	Side        string  `json:"side"`
	Qty         int     `json:"qty"`
	RefPrice    float64 `json:"ref_price"`
	Stop        float64 `json:"stop"`
	Target      float64 `json:"target"`
	Strategy    string  `json:"strategy"`
	Reason      string  `json:"reason"`
	Sector      string  `json:"sector"`
	Stage       string  `json:"stage"`
	StopAfter   float64 `json:"stop_after"`
	ExitKind    string  `json:"exit_kind"`
	LastAttempt string  `json:"last_attempt"`
}

// EquityPoint 每日权益曲线。
type EquityPoint struct {
	Date     string  `json:"date"`
	Equity   float64 `json:"equity"`
	Cash     float64 `json:"cash"`
	Peak     float64 `json:"peak"`
	Drawdown float64 `json:"dd"`
}

// StoredPlan 频道里保存的历史计划。
type StoredPlan struct {
	ID      int       `json:"id"`
	Created string    `json:"created"`
	Text    string    `json:"text"`
	Plan    Plan      `json:"plan"`
	SavedAt time.Time `json:"saved_at"`
}

// MarketState 大盘状态：决定能不能开新仓，以及风险预算打几折。
type MarketState struct {
	Trend      string  `json:"trend"`
	Strength   int     `json:"strength"`
	Pct20      float64 `json:"pct20"`
	AboveMA250 *bool   `json:"above_ma250"`
	Scale      float64 `json:"scale"`
	AllowNew   bool    `json:"allow_new"`
	Reason     string  `json:"reason"`
	PanicOnly  bool    `json:"panic_only"`
}

// StopAdvice 持仓止损建议，只读，不自动改账本。
type StopAdvice struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	ATR       float64 `json:"atr"`
	Support   float64 `json:"support"`
	Current   float64 `json:"current"`
	Technical float64 `json:"technical"`
	Suggested float64 `json:"suggested"`
	Distance  float64 `json:"distance_pct"`
	RiskCash  float64 `json:"risk_cash"`
	RiskPct   float64 `json:"risk_pct"`
	Reason    string  `json:"reason"`
}

// EventRisk 公告 / 解禁 / 减持等事件风险。
type EventRisk struct {
	Symbol   string `json:"symbol"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	Severity string `json:"severity"`
	URL      string `json:"url"`
}

// QualityFlag 行情质量标记。
type QualityFlag struct {
	Symbol    string   `json:"symbol"`
	Missing   bool     `json:"missing"`
	Suspended bool     `json:"suspended"`
	LimitUp   bool     `json:"limit_up"`
	LimitDown bool     `json:"limit_down"`
	Anomaly   bool     `json:"anomaly"`
	StaleDays int      `json:"stale_days"`
	Notes     []string `json:"notes"`
}

// CanOpen 数据质量是否允许新开仓。
func (q QualityFlag) CanOpen() bool {
	return !(q.Missing || q.Suspended || q.Anomaly)
}

// SectorRow 组合行业暴露。
type SectorRow struct {
	Sector string   `json:"sector"`
	Value  float64  `json:"value"`
	Pct    float64  `json:"pct"`
	Names  []string `json:"names"`
}

// StressRow 单票压力测试明细。
type StressRow struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	LimitLoss float64 `json:"limit_loss"`
}

// PositionRiskRow 组合风险仪表盘里的单票风险贡献。
type PositionRiskRow struct {
	Symbol       string   `json:"symbol"`
	Name         string   `json:"name"`
	Sector       string   `json:"sector"`
	Sleeve       string   `json:"sleeve"`
	Kind         string   `json:"kind"`
	Value        float64  `json:"value"`
	WeightPct    float64  `json:"weight_pct"`
	Stop         float64  `json:"stop"`
	StopDistPct  float64  `json:"stop_dist_pct"`
	RiskCash     float64  `json:"risk_cash"`
	RiskPct      float64  `json:"risk_pct"`
	RiskSharePct float64  `json:"risk_share_pct"`
	Beta         *float64 `json:"beta"`
	LimitLoss    float64  `json:"limit_loss"`
	AvgAmount    float64  `json:"avg_amount"`
	LiquidityPct float64  `json:"liquidity_pct"`
}

// ClusterRow 60 日高相关簇的合并敞口。
type ClusterRow struct {
	ID       int      `json:"id"`
	Symbols  []string `json:"symbols"`
	Names    []string `json:"names"`
	Value    float64  `json:"value"`
	Pct      float64  `json:"pct"`
	LimitPct float64  `json:"limit_pct"`
}

// SleeveRow 袖套暴露：股票与 ETF/指数基金分开看。
type SleeveRow struct {
	Sleeve   string  `json:"sleeve"`
	Name     string  `json:"name"`
	Value    float64 `json:"value"`
	Pct      float64 `json:"pct"`
	LimitPct float64 `json:"limit_pct"`
	Count    int     `json:"count"`
}

// PortfolioRisk 买完之后组合长什么样。
type PortfolioRisk struct {
	Equity         float64      `json:"equity"`
	Gross          float64      `json:"gross"`
	GrossPct       float64      `json:"gross_pct"`
	CashPct        float64      `json:"cash_pct"`
	Beta           *float64     `json:"beta"`
	CorrAvg        *float64     `json:"corr_avg"`
	CorrMax        *float64     `json:"corr_max"`
	CorrPair       string       `json:"corr_pair"`
	Sectors        []SectorRow  `json:"sectors"`
	Sleeves        []SleeveRow  `json:"sleeves"`
	Clusters       []ClusterRow `json:"clusters"`
	NominalRisk    float64      `json:"nominal_risk"`
	NominalPct     float64      `json:"nominal_pct"`
	ActualRisk     float64      `json:"actual_risk"`
	ActualPct      float64      `json:"actual_pct"`
	GapRisk        float64      `json:"gap_risk"`
	GapPct         float64      `json:"gap_pct"`
	GapScenarioPct float64      `json:"gap_scenario_pct"`
	StressRows     []StressRow  `json:"stress_rows"`
	Events         []string     `json:"events"`
	Warnings       []string     `json:"warnings"`

	// 风险预算与集中度
	RiskBudget           float64           `json:"risk_budget"`
	RiskBudgetPct        float64           `json:"risk_budget_pct"`
	RiskUsedPct          float64           `json:"risk_used_pct"`
	RiskAvailable        float64           `json:"risk_available"`
	Positions            []PositionRiskRow `json:"positions"`
	TopWeightPct         float64           `json:"top_weight_pct"`
	TopName              string            `json:"top_name"`
	HHI                  float64           `json:"hhi"`
	EffectiveN           float64           `json:"effective_n"`
	MaxSinglePct         float64           `json:"max_single_pct"`
	MaxSectorPct         float64           `json:"max_sector_pct"`
	MaxGrossPct          float64           `json:"max_gross_pct"`
	CashFloorPct         float64           `json:"cash_floor_pct"`
	Drawdown             float64           `json:"drawdown"`
	DDHalfPct            float64           `json:"dd_half_pct"`
	DDHaltPct            float64           `json:"dd_halt_pct"`
	ClusterCorrThreshold float64           `json:"cluster_corr_threshold"`
	ClusterMaxPct        float64           `json:"cluster_max_pct"`
	LiquidityDays        int               `json:"liquidity_days"`
	LiquidityMaxPct      float64           `json:"liquidity_max_pct"`
}

// Plan 次日操作计划。
type Plan struct {
	AsOf           string        `json:"asof"`
	GeneratedAt    string        `json:"generated_at"`
	MarketText     string        `json:"market_text"`
	AllowNew       bool          `json:"allow_new"`
	RiskScale      float64       `json:"risk_scale"`
	Equity         float64       `json:"equity"`
	Cash           float64       `json:"cash"`
	Drawdown       float64       `json:"drawdown"`
	Exits          []Order       `json:"exits"`
	Entries        []Order       `json:"entries"`
	Blocked        []string      `json:"blocked"`
	Notes          []string      `json:"notes"`
	Portfolio      PortfolioRisk `json:"portfolio"`
	HoldingsAdvice []StopAdvice  `json:"holdings_advice"`
	AINote         string        `json:"ai_note"`
}

// StrategyStats 单个策略的历史统计（贝叶斯收缩后）。
type StrategyStats struct {
	Strategy      string   `json:"strategy"`
	Name          string   `json:"name"`
	Count         int      `json:"count"`
	Wins          int      `json:"wins"`
	Losses        int      `json:"losses"`
	WinRate       float64  `json:"win_rate"`
	ShrunkWinRate float64  `json:"shrunk_win_rate"`
	AvgWin        float64  `json:"avg_win"`
	AvgLoss       float64  `json:"avg_loss"`
	Payoff        *float64 `json:"payoff"`
	Expectancy    float64  `json:"expectancy"`
	ProfitFactor  *float64 `json:"profit_factor"`
	Streak        int      `json:"streak"`
	Weight        float64  `json:"weight"`
	Scale         float64  `json:"scale"`
	Status        string   `json:"status"`
	Reason        string   `json:"reason"`
}

// StrategyHealth 策略健康度：不只看到全历史，还看最近窗口、衰减和一致性。
type StrategyHealth struct {
	Strategy          string  `json:"strategy"`
	Name              string  `json:"name"`
	Count             int     `json:"count"`
	SampleOK          bool    `json:"sample_ok"`
	OverallWinRate    float64 `json:"overall_win_rate"`
	OverallExpectancy float64 `json:"overall_expectancy"`
	RecentCount       int     `json:"recent_count"`
	RecentWinRate     float64 `json:"recent_win_rate"`
	RecentExpectancy  float64 `json:"recent_expectancy"`
	Decay             float64 `json:"decay"`
	Consistency       float64 `json:"consistency"`
	HealthScore       float64 `json:"health_score"`
	Status            string  `json:"status"`
	Reason            string  `json:"reason"`
	CIOK              bool    `json:"ci_ok"`
	ExpectancyLow     float64 `json:"expectancy_low"`
	ExpectancyHigh    float64 `json:"expectancy_high"`
	WinRateLow        float64 `json:"win_rate_low"`
	WinRateHigh       float64 `json:"win_rate_high"`
}

// Cooled 连续亏损，风险预算临时下调。
func (s StrategyStats) Cooled() bool { return s.Status == "cooloff" }

// Disabled 连续亏损，停用新开仓。
func (s StrategyStats) Disabled() bool { return s.Status == "disabled" }

// StrategyName 策略中文名。
var StrategyName = map[string]string{
	"trend":         "趋势突破",
	"swing":         "回踩均线",
	"wash":          "洗盘确认",
	"panic":         "情绪修复",
	"range":         "区间低吸",
	"etf_trend":     "ETF趋势",
	"etf_rebalance": "指数再平衡",
	"manual":        "手工记账",
}

// StrategyLabel 返回策略中文名，缺省回退到代码。
func StrategyLabel(key string) string {
	if v, ok := StrategyName[key]; ok {
		return v
	}
	return key
}

// Candidate 指数成分股筛选候选。
type Candidate struct {
	Symbol      string   `json:"symbol"`
	Name        string   `json:"name"`
	Exchange    string   `json:"exchange"`
	Sector      string   `json:"sector"`
	Price       float64  `json:"price"`
	Pct20       float64  `json:"pct20"`
	Pct60       float64  `json:"pct60"`
	Volatility  float64  `json:"volatility"`
	AvgAmount   float64  `json:"avg_amount"`
	CorrMax     *float64 `json:"corr_max"`
	CorrSymbol  string   `json:"corr_symbol"`
	CorrName    string   `json:"corr_name"`
	Events      string   `json:"events"`
	Score       float64  `json:"score"`
	ListingDays int      `json:"listing_days"`
}

// Rejected 筛选未通过的条目。
type Rejected struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ScreenResult 筛选结果。
type ScreenResult struct {
	IndexLabel string      `json:"index_label"`
	Days       int         `json:"days"`
	Checked    int         `json:"checked"`
	Passed     []Candidate `json:"passed"`
	Rejected   []Rejected  `json:"rejected"`
	Notes      []string    `json:"notes"`
}
