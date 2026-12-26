package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// DefaultWatchlist 首次安装时的自选池。之后完全以本地账本为准。
var DefaultWatchlist = []Watch{
	{Symbol: "002236", Name: "大华股份", Exchange: "sz", Sector: "AI应用"},
	{Symbol: "600938", Name: "中国海油", Exchange: "sh", Sector: "石油石化"},
	{Symbol: "003021", Name: "兆威机电", Exchange: "sz", Sector: "机器人"},
	{Symbol: "600489", Name: "中金黄金", Exchange: "sh", Sector: "有色"},
	{Symbol: "000977", Name: "浪潮信息", Exchange: "sz", Sector: "AI算力"},
	{Symbol: "601318", Name: "中国平安", Exchange: "sh", Sector: "金融"},
	{Symbol: "600036", Name: "招商银行", Exchange: "sh", Sector: "金融"},
	{Symbol: "000333", Name: "美的集团", Exchange: "sz", Sector: "家电"},
	{Symbol: "601899", Name: "紫金矿业", Exchange: "sh", Sector: "有色"},
	{Symbol: "002230", Name: "科大讯飞", Exchange: "sz", Sector: "AI应用"},
	{Symbol: "002594", Name: "比亚迪", Exchange: "sz", Sector: "新能源车"},
	{Symbol: "600900", Name: "长江电力", Exchange: "sh", Sector: "电力公用"},
	{Symbol: "600276", Name: "恒瑞医药", Exchange: "sh", Sector: "医药"},
	{Symbol: "600584", Name: "长电科技", Exchange: "sh", Sector: "半导体"},
	{Symbol: "000513", Name: "丽珠集团", Exchange: "sz", Sector: "医药"},
	{Symbol: "002027", Name: "分众传媒", Exchange: "sz", Sector: "广告营销"},
	{Symbol: "600406", Name: "国电南瑞", Exchange: "sh", Sector: "电网设备"},
	{Symbol: "601138", Name: "工业富联", Exchange: "sh", Sector: "AI算力"},
	{Symbol: "000988", Name: "华工科技", Exchange: "sz", Sector: "AI算力"},
	{Symbol: "002050", Name: "三花智控", Exchange: "sz", Sector: "机器人"},
	{Symbol: "002223", Name: "鱼跃医疗", Exchange: "sz", Sector: "医药"},
	{Symbol: "600941", Name: "中国移动", Exchange: "sh", Sector: "通信运营"},
	{Symbol: "603501", Name: "韦尔股份", Exchange: "sh", Sector: "半导体"},
	{Symbol: "603690", Name: "至纯科技", Exchange: "sh", Sector: "半导体"},
	{Symbol: "518880", Name: "黄金ETF", Exchange: "sh", Sector: "ETF-黄金", Sleeve: SleeveETF},
	{Symbol: "513100", Name: "纳指ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "513500", Name: "标普500ETF", Exchange: "sh", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "159920", Name: "恒生ETF", Exchange: "sz", Sector: "ETF-跨境", Sleeve: SleeveETF},
	{Symbol: "510880", Name: "红利ETF", Exchange: "sh", Sector: "ETF-红利", Sleeve: SleeveETF},
	{Symbol: "512480", Name: "半导体ETF", Exchange: "sh", Sector: "ETF-科技", Sleeve: SleeveETF},
}

// Settings 资金、纪律与数据参数。与 Python 版字段一一对应，避免无意改坏纪律。
type Settings struct {
	Capital      float64 `json:"capital"`
	MaxWatchlist int     `json:"max_watchlist"`

	RiskHigh float64 `json:"risk_high"`
	RiskMid  float64 `json:"risk_mid"`
	RiskLow  float64 `json:"risk_low"`

	MaxSingle    float64 `json:"max_single"`
	MaxSector    float64 `json:"max_sector"`
	MaxPositions int     `json:"max_positions"`
	MaxNewPerDay int     `json:"max_new_per_day"`
	CashFloor    float64 `json:"cash_floor"`
	MaxGross     float64 `json:"max_gross"`
	MinStopPct   float64 `json:"min_stop_pct"`
	MaxStopPct   float64 `json:"max_stop_pct"`
	MinR         float64 `json:"min_r"`
	MinEV        float64 `json:"min_ev"`

	StrategyPriorTrades   int     `json:"strategy_prior_trades"`
	StrategyPriorWinRate  float64 `json:"strategy_prior_win_rate"`
	StrategyCooloffLosses int     `json:"strategy_cooloff_losses"`
	StrategyDisableLosses int     `json:"strategy_disable_losses"`
	StrategyDisableDays   int     `json:"strategy_disable_days"`
	StrategyCooloffScale  float64 `json:"strategy_cooloff_scale"`

	PortfolioBetaBars    int     `json:"portfolio_beta_bars"`
	PortfolioCorrBars    int     `json:"portfolio_corr_bars"`
	PortfolioBetaWarn    float64 `json:"portfolio_beta_warn"`
	PortfolioCorrWarn    float64 `json:"portfolio_corr_warn"`
	PortfolioGap         float64 `json:"portfolio_gap"`
	PortfolioStressWarn  float64 `json:"portfolio_stress_warn"`
	PortfolioRiskBudget  float64 `json:"portfolio_risk_budget"`
	ClusterCorrThreshold float64 `json:"cluster_corr_threshold"`
	ClusterMaxPct        float64 `json:"cluster_max_pct"`
	LiquidityDays        int     `json:"liquidity_days"`
	LiquidityMaxPct      float64 `json:"liquidity_max_pct"`

	ETFMaxPct       float64 `json:"etf_max_pct"`
	ETFMaxPositions int     `json:"etf_max_positions"`
	ETFRiskScale    float64 `json:"etf_risk_scale"`

	ScreenDays           int     `json:"screen_days"`
	ScreenMinHistory     int     `json:"screen_min_history"`
	ScreenMinListingDays int     `json:"screen_min_listing_days"`
	ScreenMinAmount      float64 `json:"screen_min_amount"`
	ScreenMaxCorr        float64 `json:"screen_max_corr"`
	ScreenMaxVol         float64 `json:"screen_max_vol"`
	ScreenWorkers        int     `json:"screen_workers"`
	ScreenIncludeETFs    bool    `json:"screen_include_etfs"`

	AllowChiNext bool `json:"allow_chinext"`
	AllowSTAR    bool `json:"allow_star"`

	TopN                  int     `json:"top_n"`
	DDHalf                float64 `json:"dd_half"`
	DDHalt                float64 `json:"dd_halt"`
	DailyLossHalt         float64 `json:"daily_loss_halt"`
	LossStreakHalt        int     `json:"loss_streak_halt"`
	LossStreakHaltDays    int     `json:"loss_streak_halt_days"`
	LossStreakResumeScale float64 `json:"loss_streak_resume_scale"`
	TimeStopDays          int     `json:"time_stop_days"`
	PanicHoldDays         int     `json:"panic_hold_days"`
	TimeStopMinProfit     float64 `json:"time_stop_min_profit"`
	MinBars               int     `json:"min_bars"`
	Warmup                int     `json:"warmup"`
	MaxGap                float64 `json:"max_gap"`
	StaleDays             int     `json:"stale_days"`
	NewsMaxAgeDays        int     `json:"news_max_age_days"`
	EventLookbackDays     int     `json:"event_lookback_days"`
	UnlockWindowDays      int     `json:"unlock_window_days"`
	UnlockBlockRatio      float64 `json:"unlock_block_ratio"`

	Commission    float64 `json:"commission"`
	MinCommission float64 `json:"min_commission"`
	Stamp         float64 `json:"stamp"`
	Transfer      float64 `json:"transfer"`
	Slippage      float64 `json:"slippage"`
	MinSample     int     `json:"min_sample"`

	// App 行为
	AutoPaper         bool   `json:"auto_paper"`
	UseNews           bool   `json:"use_news"`
	AutoEvents        bool   `json:"auto_events"`
	ReminderEnabled   bool   `json:"reminder_enabled"`
	ReminderTime      string `json:"reminder_time"`
	NotificationSound bool   `json:"notification_sound"`
	DeepSeekKey       string `json:"deepseek_key"`
	DeepSeekBaseURL   string `json:"deepseek_base_url"`
	DeepSeekModel     string `json:"deepseek_model"`
	DataDir           string `json:"data_dir"`
}

// DefaultSettings 与 Python settings.py 默认值保持一致。
func DefaultSettings() Settings {
	return Settings{
		Capital:      100_000,
		MaxWatchlist: 30,

		RiskHigh: 0.008,
		RiskMid:  0.005,
		RiskLow:  0.0035,

		MaxSingle:    0.18,
		MaxSector:    0.30,
		MaxPositions: 5,
		MaxNewPerDay: 2,
		CashFloor:    0.25,
		MaxGross:     0.75,
		MinStopPct:   0.02,
		MaxStopPct:   0.08,
		MinR:         1.8,
		MinEV:        66.0,

		StrategyPriorTrades:   20,
		StrategyPriorWinRate:  0.45,
		StrategyCooloffLosses: 3,
		StrategyDisableLosses: 4,
		StrategyDisableDays:   10,
		StrategyCooloffScale:  0.5,

		PortfolioBetaBars:    60,
		PortfolioCorrBars:    60,
		PortfolioBetaWarn:    1.3,
		PortfolioCorrWarn:    0.7,
		PortfolioGap:         0.05,
		PortfolioStressWarn:  0.08,
		PortfolioRiskBudget:  0.04,
		ClusterCorrThreshold: 0.75,
		ClusterMaxPct:        0.40,
		LiquidityDays:        20,
		LiquidityMaxPct:      0.04,

		ETFMaxPct:       0.35,
		ETFMaxPositions: 2,
		ETFRiskScale:    0.6,

		ScreenDays:           250,
		ScreenMinHistory:     500,
		ScreenMinListingDays: 730,
		ScreenMinAmount:      50_000_000,
		ScreenMaxCorr:        0.75,
		ScreenMaxVol:         0.45,
		ScreenWorkers:        3,
		ScreenIncludeETFs:    true,

		AllowChiNext: false,
		AllowSTAR:    false,

		TopN:                  3,
		DDHalf:                0.08,
		DDHalt:                0.12,
		DailyLossHalt:         0.025,
		LossStreakHalt:        4,
		LossStreakHaltDays:    3,
		LossStreakResumeScale: 0.5,
		TimeStopDays:          12,
		PanicHoldDays:         5,
		TimeStopMinProfit:     0.015,
		MinBars:               80,
		Warmup:                80,
		MaxGap:                0.015,
		StaleDays:             7,
		NewsMaxAgeDays:        5,
		EventLookbackDays:     7,
		UnlockWindowDays:      30,
		UnlockBlockRatio:      0.05,

		Commission:    0.0001,
		MinCommission: 1.0,
		Stamp:         0.0005,
		Transfer:      0.00001,
		Slippage:      0.0005,
		MinSample:     8,

		AutoPaper:         true,
		UseNews:           true,
		AutoEvents:        true,
		ReminderEnabled:   true,
		ReminderTime:      "15:35",
		NotificationSound: true,
		DeepSeekBaseURL:   "https://api.deepseek.com/v1",
		DeepSeekModel:     "deepseek-chat",
	}
}

func settingsPath(dir string) string { return filepath.Join(dir, "settings.json") }

// LoadSettings 读取设置，不存在时写入默认值。
func LoadSettings(dir string) (Settings, error) {
	s := DefaultSettings()
	s.DataDir = dir
	raw, err := os.ReadFile(settingsPath(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return s, writeJSONAtomic(settingsPath(dir), s)
		}
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		// 设置损坏时先尝试备份，再退回默认值；不要因为一份坏 JSON 让 App 起不来。
		corrupt := settingsPath(dir) + ".corrupt-" + time.Now().Format("20060102-150405")
		if bak, berr := os.ReadFile(settingsPath(dir) + ".bak"); berr == nil {
			restored := DefaultSettings()
			if json.Unmarshal(bak, &restored) == nil {
				// 先把坏文件挪走，避免 SaveSettings 又把坏内容备份覆盖掉好备份。
				_ = os.Rename(settingsPath(dir), corrupt)
				restored.DataDir = dir
				restored.normalize()
				_ = SaveSettings(restored)
				return restored, nil
			}
		}
		_ = os.Rename(settingsPath(dir), corrupt)
		s = DefaultSettings()
		s.DataDir = dir
		s.normalize()
		_ = writeJSONAtomicFast(settingsPath(dir), s)
		return s, nil
	}
	s.DataDir = dir
	s.normalize()
	// 旧版本的默认费率是万 2.5、最低 5 元；两个值都仍是旧默认时自动迁移到
	// 当前默认（万 1、最低 1 元）。用户手动改过的费率不会被覆盖。
	if s.Commission == 0.00025 && s.MinCommission == 5 {
		s.Commission = DefaultSettings().Commission
		s.MinCommission = DefaultSettings().MinCommission
		_ = SaveSettings(s)
	}
	return s, nil
}

// SaveSettings 保存设置。
func SaveSettings(s Settings) error {
	s.normalize()
	return writeJSONAtomic(settingsPath(s.DataDir), s)
}

func (s *Settings) normalize() {
	d := DefaultSettings()
	if s.Capital <= 0 {
		s.Capital = d.Capital
	}
	if s.MaxWatchlist <= 0 {
		s.MaxWatchlist = d.MaxWatchlist
	}
	if s.MaxPositions <= 0 {
		s.MaxPositions = d.MaxPositions
	}
	if s.TopN <= 0 {
		s.TopN = d.TopN
	}
	if s.MinBars <= 0 {
		s.MinBars = d.MinBars
	}
	if s.Warmup <= 0 {
		s.Warmup = d.Warmup
	}
	if s.TimeStopDays <= 0 {
		s.TimeStopDays = d.TimeStopDays
	}
	if s.PanicHoldDays <= 0 {
		s.PanicHoldDays = d.PanicHoldDays
	}
	if s.StaleDays <= 0 {
		s.StaleDays = d.StaleDays
	}
	if s.ScreenWorkers <= 0 {
		s.ScreenWorkers = d.ScreenWorkers
	}
	if s.ReminderTime == "" {
		s.ReminderTime = d.ReminderTime
	}
	if s.DeepSeekBaseURL == "" {
		s.DeepSeekBaseURL = d.DeepSeekBaseURL
	}
	if s.DeepSeekModel == "" {
		s.DeepSeekModel = d.DeepSeekModel
	}
	// 费率允许填 0（免五），但不接受负数。
	if s.Commission < 0 {
		s.Commission = d.Commission
	}
	if s.MinCommission < 0 {
		s.MinCommission = d.MinCommission
	}
	if s.PortfolioRiskBudget <= 0 || s.PortfolioRiskBudget > 0.5 {
		s.PortfolioRiskBudget = d.PortfolioRiskBudget
	}
	if s.ClusterCorrThreshold < 0.3 || s.ClusterCorrThreshold > 0.99 {
		s.ClusterCorrThreshold = d.ClusterCorrThreshold
	}
	if s.ClusterMaxPct <= 0 || s.ClusterMaxPct > 1 {
		s.ClusterMaxPct = d.ClusterMaxPct
	}
	if s.LiquidityDays < 5 || s.LiquidityDays > 120 {
		s.LiquidityDays = d.LiquidityDays
	}
	if s.LiquidityMaxPct <= 0 || s.LiquidityMaxPct > 0.2 {
		s.LiquidityMaxPct = d.LiquidityMaxPct
	}
	if s.ETFMaxPct <= 0 || s.ETFMaxPct > 1 {
		s.ETFMaxPct = d.ETFMaxPct
	}
	if s.ETFMaxPositions <= 0 {
		s.ETFMaxPositions = d.ETFMaxPositions
	}
	if s.ETFRiskScale <= 0 || s.ETFRiskScale > 1 {
		s.ETFRiskScale = d.ETFRiskScale
	}
	if s.LossStreakHalt <= 0 || s.LossStreakHalt > 20 {
		s.LossStreakHalt = d.LossStreakHalt
	}
	if s.LossStreakHaltDays <= 0 || s.LossStreakHaltDays > 60 {
		s.LossStreakHaltDays = d.LossStreakHaltDays
	}
	if s.StrategyCooloffLosses <= 0 || s.StrategyCooloffLosses > 20 {
		s.StrategyCooloffLosses = d.StrategyCooloffLosses
	}
	if s.StrategyDisableLosses <= 0 || s.StrategyDisableLosses > 20 {
		s.StrategyDisableLosses = d.StrategyDisableLosses
	}
	if s.StrategyDisableLosses < s.StrategyCooloffLosses {
		s.StrategyDisableLosses = s.StrategyCooloffLosses
	}
	if s.StrategyDisableDays <= 0 || s.StrategyDisableDays > 120 {
		s.StrategyDisableDays = d.StrategyDisableDays
	}
	if s.StrategyCooloffScale <= 0 || s.StrategyCooloffScale > 1 {
		s.StrategyCooloffScale = d.StrategyCooloffScale
	}
	if s.LossStreakResumeScale <= 0 || s.LossStreakResumeScale > 1 {
		s.LossStreakResumeScale = d.LossStreakResumeScale
	}
}

// SymbolMap 自选池代码表。
func (s Settings) SymbolMap(watchlist []Watch) map[string]Watch {
	out := make(map[string]Watch, len(watchlist))
	for _, w := range watchlist {
		out[w.Symbol] = w
	}
	return out
}

// NowText 本地时间，统一格式。
func NowText() string { return Now().Format("2006-01-02 15:04") }
