package engine

import (
	"math"
	"strings"
	"time"
)

// Board 交易所板块。涨跌停、整手和 T+0/T+1 规则按板块区分。
type Board string

const (
	BoardMain    Board = "main"
	BoardChiNext Board = "chinext"
	BoardSTAR    Board = "star"
	BoardBSE     Board = "bse"
	BoardFund    Board = "fund"
)

// ETFRiskClass 是场内基金在风险层面的分类，与 T+0/T+1 交易制度分开：
// 防守型 T+0、跨境权益 T+0 可独立于沪深300评估；国内权益基金仍跟随A股大盘。
// 无法确认的基金按国内权益处理，不因 T+0 或名称缺失就误当成独立袖套。
type ETFRiskClass string

const (
	ETFRiskNone              ETFRiskClass = ""
	ETFRiskDefensive         ETFRiskClass = "defensive_t0"
	ETFRiskCrossBorderEquity ETFRiskClass = "cross_border_equity"
	ETFRiskDomesticEquity    ETFRiskClass = "domestic_equity"
)

// Independent 表示该基金是否应独立于沪深300趋势评估。
// 跨境权益仍受外盘 BlockProTrend 封杀，不能因为独立于沪深300就忽略海外风险。
func (c ETFRiskClass) Independent() bool {
	return c == ETFRiskDefensive || c == ETFRiskCrossBorderEquity
}

// Instrument 一只标的的交易规则快照。
//
// 这里只做“由代码和名称推导出来的确定性规则”，不猜测公告、不接入券商。
type Instrument struct {
	Symbol       string
	Board        Board
	IsFund       bool
	IsST         bool
	T0           bool
	RiskClass    ETFRiskClass
	StampFree    bool
	TransferFree bool
	Lot          int
	Step         int
	LimitRate    float64
}

// InstrumentFor 按代码和名称推导交易规则。
//
// 名称只用于 ST 和 ETF 的 T+0 分类；代码决定板块、整手和费率豁免。
func InstrumentFor(symbol, name string) Instrument {
	symbol = strings.TrimSpace(symbol)
	inst := Instrument{
		Symbol: symbol,
		Board:  BoardMain,
		Lot:    100,
		Step:   100,
	}

	if IsFundSymbol(symbol) {
		inst.Board = BoardFund
		inst.IsFund = true
		inst.StampFree = true
		inst.TransferFree = true
		inst.T0 = isT0Fund(symbol, name)
		inst.RiskClass = etfRiskClassFor(symbol, name)
		inst.LimitRate = 0.10
		return inst
	}

	st := IsSTName(name)
	switch {
	case strings.HasPrefix(symbol, "688"), strings.HasPrefix(symbol, "689"):
		inst.Board = BoardSTAR
		inst.Lot = 200
		inst.Step = 200
		inst.LimitRate = 0.20
	case strings.HasPrefix(symbol, "300"), strings.HasPrefix(symbol, "301"):
		inst.Board = BoardChiNext
		inst.LimitRate = 0.20
	case strings.HasPrefix(symbol, "8"), strings.HasPrefix(symbol, "4"),
		strings.HasPrefix(symbol, "920"):
		inst.Board = BoardBSE
		// 北交所最低 100 股，之后可以按 1 股递增。
		inst.Step = 1
		inst.LimitRate = 0.30
	default:
		inst.Board = BoardMain
		inst.LimitRate = 0.10
	}

	inst.IsST = st
	// 主板 ST 是 5%，创业板/科创板 ST 仍按 20%，北交所按 30%。
	if st && inst.Board == BoardMain {
		inst.LimitRate = 0.05
	}
	return inst
}

// IsFundSymbol 判断代码是否场内基金/ETF/LOF。
//
// 沪市 5 开头基本是基金；深市 15/16/18 开头是 ETF/LOF/封闭式基金。
func IsFundSymbol(symbol string) bool {
	s := strings.TrimSpace(symbol)
	if len(s) != 6 {
		return false
	}
	switch {
	case strings.HasPrefix(s, "5"):
		return true
	case strings.HasPrefix(s, "15"), strings.HasPrefix(s, "16"), strings.HasPrefix(s, "18"):
		return true
	}
	return false
}

// SleeveOf 判断标的属于股票袖套还是 ETF/指数基金袖套。
//
// 场内基金统一按 ETF 袖套处理；指数本身不直接交易，只作为基准。
func SleeveOf(symbol, name string) string {
	if IsFundSymbol(symbol) {
		return SleeveETF
	}
	return SleeveStock
}

// 常见创业板 ETF 代码。部分场景（自定义代码筛选、自选只填代码）没有名称，
// 不能只靠名称里的“创业板”判断权限。
var chinextETFSymbols = map[string]bool{
	"159915": true, // 创业板ETF
	"159948": true, // 创业板ETF南方
	"159949": true, // 创业板50ETF
	"159952": true, // 创业板ETF广发
	"159957": true, // 创业板ETF华夏
	"159958": true, // 创业板ETF工银
	"159964": true, // 创业板ETF平安
	"159971": true, // 创业板ETF富国
	"159977": true, // 创业板ETF天弘
}

// 常见非前缀可识别的 T+0 基金，避免自定义代码只有代码没有名称时误按 T+1。
var knownT0Funds = map[string]bool{
	"159920": true, // 恒生ETF
	"159980": true, // 有色期货ETF（商品期货，不是股票型有色ETF）
	"159985": true, // 豆粕ETF
}

var knownETFRiskClasses = map[string]ETFRiskClass{
	"159920": ETFRiskCrossBorderEquity,
	"159980": ETFRiskDefensive,
	"159985": ETFRiskDefensive,
}

// 防守型基金关键词：债券、货币、黄金、商品等。它们与A股权益相关性低。
var defensiveFundKeywords = []string{
	"债", "国债", "政金", "信用", "短融", "货币", "现金",
	"黄金", "白银", "原油", "商品", "有色期货", "豆粕",
}

// isDefensiveFund 判断是否防守型基金（债券/货币/黄金/商品等）。
// 代码前缀优先：518 黄金、511 债券/货币；名称关键词作为补充。
func isDefensiveFund(symbol, name string) bool {
	s := strings.TrimSpace(symbol)
	if strings.HasPrefix(s, "518") || strings.HasPrefix(s, "511") {
		return true
	}
	n := strings.ToUpper(strings.TrimSpace(name))
	for _, kw := range defensiveFundKeywords {
		if strings.Contains(n, strings.ToUpper(kw)) {
			return true
		}
	}
	return false
}

// isCrossBorderEquityFund 判断是否跨境权益类 ETF（纳指/标普/恒生/中概等）。
// 黄金、债券、商品等防守型 T+0 基金不算；它们在外盘暴跌时仍可独立评估。
func isCrossBorderEquityFund(symbol, name string) bool {
	symbol = strings.TrimSpace(symbol)
	if !IsFundSymbol(symbol) || isDefensiveFund(symbol, name) {
		return false
	}
	if strings.HasPrefix(symbol, "513") {
		return true
	}
	n := strings.ToUpper(strings.TrimSpace(name))
	for _, kw := range []string{
		"跨境", "港股", "恒生", "H股", "纳斯达克", "纳指", "标普", "道琼斯",
		"日经", "德国", "法国", "东南亚", "中概", "海外", "QDII",
		"美国", "日本", "欧洲", "亚太",
	} {
		if strings.Contains(n, strings.ToUpper(kw)) {
			return true
		}
	}
	return false
}

// etfRiskClassFor 给出 ETF 的风险分类。交易制度 T+0/T+1 由 isT0Fund 单独决定，
// 两者不互相替代：跨境权益 ETF 可以 T+0，但仍是权益风险；防守型 T+0 才与A股低相关。
func etfRiskClassFor(symbol, name string) ETFRiskClass {
	if !IsFundSymbol(symbol) {
		return ETFRiskNone
	}
	if cls, ok := knownETFRiskClasses[strings.TrimSpace(symbol)]; ok {
		return cls
	}
	if isCrossBorderEquityFund(symbol, name) {
		return ETFRiskCrossBorderEquity
	}
	if isDefensiveFund(symbol, name) {
		return ETFRiskDefensive
	}
	return ETFRiskDomesticEquity
}

// BoardAllowed 检查账户是否开通该标的所属板块的交易权限。
func BoardAllowed(symbol, name string, s Settings) (bool, string) {
	inst := InstrumentFor(symbol, name)
	symbol = strings.TrimSpace(symbol)
	if !s.AllowChiNext {
		if inst.Board == BoardChiNext {
			return false, "账户未开通创业板权限"
		}
		if inst.IsFund && (strings.Contains(name, "创业板") || chinextETFSymbols[symbol]) {
			return false, "账户未开通创业板相关 ETF 权限"
		}
	}
	if !s.AllowSTAR {
		if inst.Board == BoardSTAR {
			return false, "账户未开通科创板权限"
		}
		if inst.IsFund && (strings.HasPrefix(symbol, "588") || strings.Contains(name, "科创")) {
			return false, "账户未开通科创板相关 ETF 权限"
		}
	}
	return true, ""
}

// IsSTName 只按名称判断 ST/*ST。代码本身不携带 ST 状态。
func IsSTName(name string) bool {
	return strings.Contains(strings.ToUpper(strings.TrimSpace(name)), "ST")
}

// isT0Fund 判断 ETF/LOF 是否 T+0。
//
// A 股股票 T+1；跨境 ETF、债券 ETF、黄金/商品 ETF、货币 ETF 通常 T+0。
// 这里用代码前缀和名称关键词判断，宁可不放行，也不把 T+1 误判成 T+0。
func isT0Fund(symbol, name string) bool {
	s := strings.TrimSpace(symbol)
	if knownT0Funds[s] {
		return true
	}
	switch {
	case strings.HasPrefix(s, "513"), // 跨境 ETF
		strings.HasPrefix(s, "511"), // 债券/货币 ETF
		strings.HasPrefix(s, "518"): // 黄金 ETF
		return true
	}
	n := strings.ToUpper(strings.TrimSpace(name))
	keywords := []string{
		"债", "国债", "政金", "信用", "短融", "货币", "现金",
		"黄金", "白银", "原油", "商品", "有色期货", "豆粕",
		"跨境", "港股", "恒生", "H股", "纳斯达克", "纳指", "标普", "道琼斯",
		"日经", "德国", "法国", "东南亚", "中概", "海外", "QDII",
		"美国", "日本", "欧洲", "亚太",
	}
	for _, kw := range keywords {
		if strings.Contains(n, kw) {
			return true
		}
	}
	return false
}

// LotSize A 股一手股数。科创板 200 股，其余 100 股。
func LotSize(symbol string) int { return InstrumentFor(symbol, "").Lot }

// LotStep 买入/卖出的递增单位。北交所 1 股，其余与整手一致。
func LotStep(symbol string) int { return InstrumentFor(symbol, "").Step }

// RoundLot 按标的规则向下取整。北交所允许 100 股以上按 1 股递增。
func RoundLot(symbol string, raw float64) int {
	inst := InstrumentFor(symbol, "")
	if raw <= 0 || inst.Step <= 0 {
		return 0
	}
	if inst.Step == 1 {
		qty := int(math.Floor(raw))
		if qty < inst.Lot {
			return 0
		}
		return qty
	}
	return int(math.Floor(raw/float64(inst.Step))) * inst.Step
}

// ValidBuyQty 买入股数是否符合整手规则。
func ValidBuyQty(symbol string, qty int) bool {
	inst := InstrumentFor(symbol, "")
	if qty <= 0 {
		return false
	}
	if inst.Step == 1 {
		return qty >= inst.Lot
	}
	return qty%inst.Step == 0
}

// ValidSellQty 卖出股数是否符合整手/零股规则。
//
// 零股只能一次性卖出：卖出数量等于全部持仓时允许任意股数；否则必须是整手。
func ValidSellQty(symbol string, posQty, qty int) bool {
	if qty <= 0 || qty > posQty {
		return false
	}
	if qty == posQty {
		return true
	}
	inst := InstrumentFor(symbol, "")
	if inst.Step == 1 {
		return qty >= inst.Lot
	}
	return qty%inst.Step == 0
}

// LimitRate 已上市标的的涨跌停幅度。
func LimitRate(symbol, name string) float64 { return InstrumentFor(symbol, name).LimitRate }

// LimitRateWithListing 带上市天数的涨跌停幅度。0 表示当日无涨跌幅限制。
//
// 主板/创业板/科创板新股上市前 5 个交易日无涨跌幅限制；北交所仅首日无限制。
// listingDays <= 0 表示上市天数未知，按正常涨跌停处理。
func LimitRateWithListing(symbol, name string, listingDays int) float64 {
	inst := InstrumentFor(symbol, name)
	if listingDays > 0 && !inst.IsFund {
		switch inst.Board {
		case BoardMain, BoardChiNext, BoardSTAR:
			if listingDays <= 5 {
				return 0
			}
		case BoardBSE:
			if listingDays <= 1 {
				return 0
			}
		}
	}
	return inst.LimitRate
}

// PriceLimit 计算涨跌停价，按 0.01 元四舍五入。noLimit 为 true 时 upper/lower 无意义。
func PriceLimit(symbol, name string, prevClose float64, listingDays int) (upper, lower, rate float64, noLimit bool) {
	if prevClose <= 0 || !Valid(prevClose) {
		return 0, 0, 0, true
	}
	rate = LimitRateWithListing(symbol, name, listingDays)
	if rate <= 0 {
		return 0, 0, 0, true
	}
	upper = math.Round(prevClose*(1+rate)*100) / 100
	lower = math.Round(prevClose*(1-rate)*100) / 100
	return upper, lower, rate, false
}

// CanSellOn 判断持仓在指定日期能否卖出（T+1 与 ETF T+0）。
func CanSellOn(pos Position, day string) bool {
	if pos.Qty <= 0 {
		return false
	}
	if InstrumentFor(pos.Symbol, pos.Name).T0 {
		return true
	}
	if pos.OpenedOn == "" {
		return true
	}
	opened, ok := ParseDate(pos.OpenedOn)
	sold, ok2 := ParseDate(day)
	if !ok || !ok2 {
		return true
	}
	return dateOnly(opened).Before(dateOnly(sold))
}

// TradingCost 保留旧签名：默认按主板股票计算。
func TradingCost(side string, price float64, qty int, s Settings) float64 {
	return TradingCostFor(side, "", price, qty, s)
}

// TradingCostFor 按标的规则计算佣金、印花税和过户费。
func TradingCostFor(side, symbol string, price float64, qty int, s Settings) float64 {
	return TradingCostAt(side, symbol, price, qty, s, time.Time{})
}

// TradingCostAt 按时点计算交易成本。day 为零值时按当前费率。
//
// 印花税：2008-09-19 至 2023-08-27 为 0.1%，2023-08-28 起为 0.05%。
// 过户费：2022-04-29 起为 0.001%，此前为 0.002%。ETF/场内基金免印花税和过户费。
func TradingCostAt(side, symbol string, price float64, qty int, s Settings, day time.Time) float64 {
	amount := math.Max(price, 0) * float64(maxInt(qty, 0))
	if amount <= 0 {
		return 0
	}
	inst := InstrumentFor(symbol, "")
	commission := math.Max(amount*s.Commission, s.MinCommission)
	stamp := 0.0
	if strings.EqualFold(side, "SELL") && !inst.StampFree {
		stamp = amount * stampRateAt(day, s)
	}
	transfer := 0.0
	if !inst.TransferFree {
		transfer = math.Max(amount*transferRateAt(day, s), 1.0)
	}
	return commission + stamp + transfer
}

func stampRateAt(day time.Time, s Settings) float64 {
	if day.IsZero() {
		return s.Stamp
	}
	cutover := time.Date(2023, 8, 28, 0, 0, 0, 0, time.Local)
	if day.Before(cutover) {
		return math.Max(s.Stamp, 0.001)
	}
	return s.Stamp
}

func transferRateAt(day time.Time, s Settings) float64 {
	if day.IsZero() {
		return s.Transfer
	}
	cutover := time.Date(2022, 4, 29, 0, 0, 0, 0, time.Local)
	if day.Before(cutover) {
		return math.Max(s.Transfer, 0.00002)
	}
	return s.Transfer
}

// DividendTaxRate 股息红利差别化个人所得税率。
//
// 持股 1 个月以内（含）20%，1 个月以上至 1 年（含）10%，超过 1 年免征。
// 场内基金分红暂免个人所得税。ok=false 表示持有期未知，调用方应提示用户校准。
func DividendTaxRate(symbol, openedOn, soldOn string) (rate float64, ok bool) {
	if IsFundSymbol(symbol) {
		return 0, true
	}
	opened, ok1 := ParseDate(openedOn)
	sold, ok2 := ParseDate(soldOn)
	if !ok1 || !ok2 {
		return 0, false
	}
	opened, sold = dateOnly(opened), dateOnly(sold)
	if sold.Before(opened) {
		return 0, false
	}
	if !sold.After(opened.AddDate(0, 1, 0)) {
		return 0.20, true
	}
	if !sold.After(opened.AddDate(1, 0, 0)) {
		return 0.10, true
	}
	return 0, true
}

// Slipped 成交滑点。
func Slipped(side string, price float64, s Settings) float64 {
	if strings.EqualFold(side, "BUY") {
		return price * (1 + s.Slippage)
	}
	return price * (1 - s.Slippage)
}
