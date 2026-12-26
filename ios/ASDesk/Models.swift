import Foundation

// Go 内核通过 JSON 返回数据。这里只声明 App 实际用到的字段，
// 其余字段会被 JSONDecoder 忽略；可能为 null 的数组保持可选，避免空账本解码失败。

struct Watch: Codable, Identifiable, Hashable {
    let symbol: String
    let name: String
    let exchange: String
    let sector: String
    var sleeve: String?
    var t0: Bool?
    var riskClass: String?
    var id: String { symbol }

    var exchangeLabel: String {
        switch exchange {
        case "sh": return "沪"
        case "sz": return "深"
        case "bj": return "北"
        default: return exchange.uppercased()
        }
    }

    var ruleLabel: String { t0 == true ? "T+0" : "T+1" }
}

struct Settings: Codable, Equatable {
    var capital: Double
    var maxWatchlist: Int
    var riskHigh: Double
    var riskMid: Double
    var riskLow: Double
    var maxSingle: Double
    var maxSector: Double
    var maxPositions: Int
    var maxNewPerDay: Int
    var cashFloor: Double
    var maxGross: Double
    var minStopPct: Double
    var maxStopPct: Double
    var minR: Double
    var minEv: Double
    var portfolioRiskBudget: Double
    var clusterCorrThreshold: Double
    var clusterMaxPct: Double
    var liquidityDays: Int
    var liquidityMaxPct: Double
    var etfMaxPct: Double
    var etfMaxPositions: Int
    var etfRiskScale: Double
    var topN: Int
    var ddHalf: Double
    var ddHalt: Double
    var dailyLossHalt: Double
    var lossStreakHalt: Int
    var lossStreakHaltDays: Int
    var lossStreakResumeScale: Double
    var strategyCooloffLosses: Int
    var strategyDisableLosses: Int
    var strategyDisableDays: Int
    var strategyCooloffScale: Double
    var timeStopDays: Int
    var panicHoldDays: Int
    var minBars: Int
    var warmup: Int
    var maxGap: Double
    var staleDays: Int
    var commission: Double
    var minCommission: Double
    var stamp: Double
    var transfer: Double
    var slippage: Double
    var autoPaper: Bool
    var useNews: Bool
    var autoEvents: Bool
    var reminderEnabled: Bool
    var reminderTime: String
    var notificationSound: Bool
    var deepseekKey: String
    var deepseekBaseUrl: String
    var deepseekModel: String
    var dataDir: String
    var screenWorkers: Int
    var screenIncludeEtfs: Bool
    var allowChinext: Bool
    var allowStar: Bool
}

struct Account: Codable {
    var cash: Double
    var peakEquity: Double
    var lastEquity: Double
    var dayPnlPct: Double
    var lossStreak: Int
}

struct Position: Codable, Identifiable {
    var symbol: String
    var name: String
    var sector: String
    var qty: Int
    var avgCost: Double
    var stop: Double
    var target: Double
    var strategy: String
    var openedOn: String
    var entryPrice: Double
    var halfTaken: Bool
    var costTotal: Double
    var lastPrice: Double
    var quoteTime: String?
    var dividendGross: Double?
    var id: String { symbol }

    var effectivePrice: Double { lastPrice > 0 ? lastPrice : (avgCost > 0 ? avgCost : entryPrice) }
    var pnlPct: Double { avgCost > 0 ? effectivePrice / avgCost - 1 : 0 }
    var marketValue: Double { effectivePrice * Double(qty) }
    var quoteLabel: String {
        guard let quoteTime, !quoteTime.isEmpty else { return "行情未刷新" }
        return "行情 \(quoteTime)"
    }
    var quoteIsToday: Bool {
        guard let quoteTime, !quoteTime.isEmpty else { return false }
        return quoteTime.hasPrefix(Fmt.today)
    }
}

struct UndoStatus: Codable {
    var available: Bool
    var label: String
    var tradeId: Int
    var at: String
}

struct Trade: Codable, Identifiable {
    var id: Int
    var ts: String
    var symbol: String
    var name: String
    var side: String
    var price: Double
    var qty: Int
    var fee: Double
    var tax: Double?
    var pnl: Double?
    var strategy: String
    var note: String
}

struct CorporateAction: Codable, Identifiable {
    var id: Int
    var date: String
    var symbol: String
    var name: String
    var kind: String
    var qtyBefore: Int
    var qtyAfter: Int
    var cashPerShare: Double
    var shareRatio: Double
    var rightsRatio: Double
    var rightsPrice: Double
    var grossCash: Double
    var taxWithheld: Double
    var cashDelta: Double
    var costDelta: Double
    var stopBefore: Double
    var stopAfter: Double
    var targetBefore: Double
    var targetAfter: Double
    var note: String
    var createdAt: String?

    var kindLabel: String {
        switch kind {
        case "cash_dividend": return "现金分红"
        case "bonus_shares": return "送股/转增"
        case "rights_issue": return "配股"
        default: return kind
        }
    }

    var summary: String {
        switch kind {
        case "cash_dividend":
            return "每股 \(String(format: "%.4f", cashPerShare)) 元，到账 \(Fmt.money2(grossCash))"
        case "bonus_shares":
            return "每10股 \(String(format: "%.2f", shareRatio * 10)) 股，\(qtyBefore) → \(qtyAfter) 股"
        case "rights_issue":
            return "每10股 \(String(format: "%.2f", rightsRatio * 10)) 股 @ \(Fmt.price(rightsPrice))，扣款 \(Fmt.money2(-cashDelta))"
        default:
            return "\(qtyBefore) → \(qtyAfter) 股"
        }
    }
}

struct PendingOrder: Codable, Identifiable {
    var id: Int
    var planCreated: String
    var planAsof: String
    var symbol: String
    var name: String
    var side: String
    var qty: Int
    var refPrice: Double
    var stop: Double
    var target: Double
    var strategy: String
    var reason: String
    var sector: String
    var stage: String
    var stopAfter: Double
    var exitKind: String
    var lastAttempt: String

    var isBuy: Bool { side.uppercased() == "BUY" }
}

struct Order: Codable, Identifiable {
    var symbol: String
    var name: String
    var side: String
    var qty: Int
    var refPrice: Double
    var stop: Double
    var target: Double
    var strategy: String
    var reason: String
    var riskCash: Double
    var positionPct: Double
    var ev: Double
    var sector: String
    var stage: String
    var stopAfter: Double
    var exitKind: String
    var riskNote: String
    var sleeve: String?
    var id: String { "\(side)-\(symbol)-\(qty)" }

    var rMultiple: Double {
        let risk = refPrice - stop
        guard risk > 0 else { return 0 }
        return (target - refPrice) / risk
    }
}

struct SectorRow: Codable, Identifiable {
    var sector: String
    var value: Double
    var pct: Double
    var names: [String]?
    var id: String { sector }
}

struct StressRow: Codable, Identifiable {
    var symbol: String
    var name: String
    var kind: String
    var limitLoss: Double
    var id: String { "\(kind)-\(symbol)" }
}

struct PositionRiskRow: Codable, Identifiable {
    var symbol: String
    var name: String
    var sector: String
    var sleeve: String?
    var kind: String
    var value: Double
    var weightPct: Double
    var stop: Double
    var stopDistPct: Double
    var riskCash: Double
    var riskPct: Double
    var riskSharePct: Double
    var beta: Double?
    var limitLoss: Double
    var avgAmount: Double?
    var liquidityPct: Double?
    var id: String { "\(kind)-\(symbol)" }
}

struct ClusterRow: Codable, Identifiable {
    var id: Int
    var symbols: [String]
    var names: [String]
    var value: Double
    var pct: Double
    var limitPct: Double
}

struct SleeveRow: Codable, Identifiable {
    var sleeve: String
    var name: String
    var value: Double
    var pct: Double
    var limitPct: Double
    var count: Int
    var id: String { sleeve }
}

struct PortfolioRisk: Codable {
    var equity: Double?
    var gross: Double?
    var grossPct: Double?
    var cashPct: Double?
    var beta: Double?
    var corrAvg: Double?
    var corrMax: Double?
    var corrPair: String?
    var sectors: [SectorRow]?
    var sleeves: [SleeveRow]?
    var clusters: [ClusterRow]?
    var nominalRisk: Double?
    var nominalPct: Double?
    var actualRisk: Double?
    var actualPct: Double?
    var gapRisk: Double?
    var gapPct: Double?
    var gapScenarioPct: Double?
    var stressRows: [StressRow]?
    var events: [String]?
    var warnings: [String]?
    var riskBudget: Double?
    var riskBudgetPct: Double?
    var riskUsedPct: Double?
    var riskAvailable: Double?
    var positions: [PositionRiskRow]?
    var topWeightPct: Double?
    var topName: String?
    var hhi: Double?
    var effectiveN: Double?
    var maxSinglePct: Double?
    var maxSectorPct: Double?
    var maxGrossPct: Double?
    var cashFloorPct: Double?
    var drawdown: Double?
    var ddHalfPct: Double?
    var ddHaltPct: Double?
    var clusterCorrThreshold: Double?
    var clusterMaxPct: Double?
    var liquidityDays: Int?
    var liquidityMaxPct: Double?
}

struct MarketState: Codable {
    var trend: String?
    var strength: Int?
    var pct20: Double?
    var aboveMa250: Bool?
    var scale: Double?
    var allowNew: Bool?
    var reason: String?
    var panicOnly: Bool?
}

struct StopAdvice: Codable {
    var symbol: String
    var name: String
    var price: Double
    var atr: Double
    var support: Double
    var current: Double
    var technical: Double
    var suggested: Double
    var distancePct: Double
    var riskCash: Double
    var riskPct: Double
    var reason: String
}

struct TargetTranche: Codable, Identifiable {
    var label: String
    var price: Double
    var low: Double
    var high: Double
    var qty: Int
    var pct: Double
    var basis: String
    var profit: Double
    var rMultiple: Double
    var id: String { label }
}

struct TargetAdvice: Codable {
    var symbol: String
    var name: String
    var asof: String
    var price: Double
    var atr: Double
    var entry: Double
    var stop: Double
    var risk: Double
    var currentTarget: Double
    var primary: Double
    var low: Double
    var high: Double
    var upsidePct: Double
    var rMultiple: Double
    var resistance: Double
    var tranches: [TargetTranche]?
    var trancheNote: String
    var reason: String
    var warning: String
}

struct Plan: Codable {
    var asof: String
    var generatedAt: String
    var marketText: String
    var allowNew: Bool
    var riskScale: Double
    var equity: Double
    var cash: Double
    var drawdown: Double
    var exits: [Order]?
    var entries: [Order]?
    var blocked: [String]?
    var notes: [String]?
    var portfolio: PortfolioRisk?
    var holdingsAdvice: [StopAdvice]?
    var aiNote: String
}

struct StrategyStats: Codable, Identifiable {
    var strategy: String
    var name: String
    var count: Int
    var wins: Int
    var losses: Int
    var winRate: Double
    var shrunkWinRate: Double
    var avgWin: Double
    var avgLoss: Double
    var payoff: Double?
    var expectancy: Double
    var profitFactor: Double?
    var streak: Int
    var weight: Double
    var scale: Double
    var status: String
    var reason: String
    var id: String { strategy }

    var statusLabel: String {
        switch status {
        case "cooloff": return "冷却"
        case "disabled": return "停用"
        default: return "正常"
        }
    }
}

struct StrategyHealth: Codable, Identifiable {
    var strategy: String
    var name: String
    var count: Int
    var sampleOk: Bool
    var overallWinRate: Double
    var overallExpectancy: Double
    var recentCount: Int
    var recentWinRate: Double
    var recentExpectancy: Double
    var decay: Double
    var consistency: Double
    var healthScore: Double
    var status: String
    var reason: String
    var ciOk: Bool?
    var expectancyLow: Double?
    var expectancyHigh: Double?
    var winRateLow: Double?
    var winRateHigh: Double?
    var id: String { strategy }

    var statusLabel: String {
        switch status {
        case "disabled": return "停用"
        case "cooloff": return "冷却"
        case "decaying": return "衰减"
        case "watch": return "观察"
        case "insufficient": return "样本少"
        default: return "健康"
        }
    }
}

struct ReviewSummary: Codable {
    var closed: Int
    var winRate: Double
    var totalPnl: Double
    var rows: [StrategyStats]?
    var health: [StrategyHealth]?
    var text: String
}

struct StatusSnapshot: Codable {
    var equity: Double
    var cash: Double
    var gross: Double
    var drawdown: Double
    var initialCapital: Double
    var totalPnl: Double
    var totalPnlPct: Double
    var holdingCost: Double
    var holdingPnl: Double
    var holdingPnlPct: Double
    var positions: [Position]?
    var pending: [PendingOrder]?
    var plan: Plan?
    var warnings: [String]?
    var text: String
}

struct DeskState: Codable {
    var settings: Settings
    var watchlist: [Watch]?
    var positions: [Position]?
    var account: Account
    var trades: [Trade]?
    var pending: [PendingOrder]?
    var plan: Plan?
    var planText: String
    var status: StatusSnapshot
    var review: ReviewSummary
    var corporateActions: [CorporateAction]?
    var recovery: String?
    var undo: UndoStatus?
}

struct QualityFlag: Codable {
    var symbol: String?
    var missing: Bool?
    var suspended: Bool?
    var limitUp: Bool?
    var limitDown: Bool?
    var anomaly: Bool?
    var staleDays: Int?
    var notes: [String]?
}

struct CardFacts: Codable {
    var barDate: String?
    var close: Double?
    var pct20: Double?
    var pct60: Double?
    var volumeRatio: Double?
    var rsi: Double?
    var atr: Double?
    var atrPct: Double?
    var ma20: Double?
    var ma60: Double?
    var quality: QualityFlag?
}

struct Signal: Codable {
    var symbol: String
    var name: String
    var strategy: String
    var stage: String
    var score: Double
    var price: Double
    var stop: Double
    var target: Double
    var reason: String
    var sector: String
}

struct SignalCard: Codable {
    var symbol: String
    var name: String
    var sector: String
    var t0: Bool?
    var riskClass: String?
    var facts: CardFacts
    var market: MarketState?
    var signal: Signal?
    var position: Position?
    var entry: Order?
    var exit: Order?
    var planStatus: String
    var blocked: [String]?
    var portfolio: PortfolioRisk?
    var events: [EventRisk]?
    var eventNote: String
    var conclusion: String
    var text: String
}

struct EventRisk: Codable, Identifiable {
    var symbol: String
    var kind: String
    var title: String
    var date: String
    var severity: String
    var url: String
    var id: String { "\(kind)-\(symbol)-\(date)-\(title)" }
}

struct Quote: Codable, Identifiable {
    var symbol: String
    var name: String?
    var price: Double
    var open: Double
    var prevClose: Double
    var high: Double
    var low: Double
    var volume: Double
    var amount: Double
    var time: String
    var id: String { symbol }
    var pct: Double { prevClose > 0 ? price / prevClose - 1 : 0 }
}

struct EquityPoint: Codable {
    var date: String
    var equity: Double
    var cash: Double
    var peak: Double
    var dd: Double
}

struct UnfilledOrder: Codable, Identifiable {
    var symbol: String
    var name: String
    var side: String
    var qty: Int
    var refPrice: Double
    var reason: String
    var id: String { "\(side)-\(symbol)" }
}

struct BacktestWindow: Codable {
    var label: String
    var start: String
    var end: String
    var startCash: Double
    var finalEquity: Double
    var returnPct: Double
    var annualized: Double?
    var maxDrawdown: Double
    var sharpe: Double?
    var calmar: Double?
    var trades: Int
    var winRate: Double
    var profitFactor: Double?
    var benchmarkReturn: Double

    enum CodingKeys: String, CodingKey {
        case label, start, end, startCash, finalEquity
        case returnPct = "return"
        case annualized, maxDrawdown, sharpe, calmar, trades, winRate, profitFactor, benchmarkReturn
    }
}

struct OOSReport: Codable {
    var splitDate: String
    var inSample: BacktestWindow
    var outOfSample: BacktestWindow
    var efficiency: Double
    var degraded: Bool
    var note: String
}

struct BacktestResult: Codable {
    var startCash: Double
    var finalEquity: Double
    var maxDrawdown: Double
    var trades: [Trade]?
    var equityCurve: [EquityPoint]?
    var benchmarkCurve: [EquityPoint]?
    var benchmarkReturn: Double
    var unfilled: [UnfilledOrder]?
    var oos: OOSReport?
    var upCapture: Double?
    var downCapture: Double?

    var returnPct: Double { startCash > 0 ? finalEquity / startCash - 1 : 0 }
    var closedTrades: [Trade] { (trades ?? []).filter { $0.side == "SELL" && $0.pnl != nil } }
    var winRate: Double {
        let closed = closedTrades
        guard !closed.isEmpty else { return 0 }
        return Double(closed.filter { ($0.pnl ?? 0) > 0 }.count) / Double(closed.count)
    }
}

struct Candidate: Codable, Identifiable {
    var symbol: String
    var name: String
    var exchange: String
    var sector: String
    var price: Double
    var pct20: Double
    var pct60: Double
    var volatility: Double
    var avgAmount: Double
    var corrMax: Double?
    var corrSymbol: String
    var corrName: String
    var events: String
    var score: Double
    var listingDays: Int
    var id: String { symbol }
}

struct Rejected: Codable, Identifiable {
    var symbol: String
    var name: String
    var reason: String
    var id: String { "\(symbol)-\(reason)" }
}

struct ScreenResult: Codable {
    var indexLabel: String
    var days: Int
    var checked: Int
    var passed: [Candidate]?
    var rejected: [Rejected]?
    var notes: [String]?
}

struct IntradayAlert: Codable, Identifiable {
    var kind: String
    var symbol: String
    var name: String
    var message: String
    var t0: Bool?
    var sellableToday: Bool?
    var riskClass: String?
    var id: String { "\(kind)-\(symbol)" }
}

extension IntradayAlert {
    var kindLabel: String {
        switch kind {
        case "stop": return "止损"
        case "limit_down_stop": return "跌停止损"
        case "near_stop": return "接近止损"
        case "target": return "目标"
        case "buy_gap": return "放弃追高"
        case "buy_limit_up": return "涨停不追"
        case "sell_limit_down": return "跌停排队"
        case "sell_stop": return "卖单止损"
        case "t0_profit_trail": return "利润保护"
        case "quote_outage": return "行情断流"
        case "external_weak": return "外盘走弱"
        case "external_crash": return "外盘急跌"
        default: return kind
        }
    }

    // 通知排序：行情断流和止损/跌停/卖单止损优先，其次外盘急跌、T+0 利润保护、外盘走弱、接近止损与目标。
    var noticePriority: Int {
        switch kind {
        case "quote_outage": return 110
        case "limit_down_stop": return 100
        case "stop": return 95
        case "sell_stop": return 90
        case "external_crash": return 88
        case "t0_profit_trail": return 85
        case "external_weak": return 82
        case "near_stop": return 80
        case "sell_limit_down": return 75
        case "target": return 70
        case "buy_gap", "buy_limit_up": return 50
        default: return 40
        }
    }

    var displayName: String {
        symbol.isEmpty ? name : "\(name) \(symbol)"
    }

    // 收盘前巡检只汇总会影响持仓/卖出决策的风险类告警，不重复播报开盘买入偏离。
    var isPositionRisk: Bool {
        switch kind {
        case "stop", "limit_down_stop", "near_stop", "t0_profit_trail", "target", "sell_stop", "sell_limit_down",
             "external_weak", "external_crash":
            return true
        default:
            return false
        }
    }
}

struct QuoteIssue: Codable, Identifiable {
    var symbol: String
    var name: String?
    var reason: String
    var time: String?
    var id: String { symbol }
}

struct ExternalQuote: Codable, Identifiable {
    var id: String
    var name: String
    var price: Double
    var prevClose: Double
    var changePct: Double
    var high: Double?
    var low: Double?
    var time: String?
    var source: String?
}

struct IntradayResult: Codable {
    var generatedAt: String
    var quotes: [String: Quote]?
    var staleQuotes: [QuoteIssue]?
    var quoteWarning: String?
    var quoteOutage: Bool?
    var externalQuotes: [ExternalQuote]?
    var externalWarning: String?
    var alerts: [IntradayAlert]?
    var fresh: [IntradayAlert]?
    var checklist: [String]?
    var text: String
    var skipped: Bool
    var reason: String
    var tradingDay: Bool
    var inSession: Bool
    var needsNotice: Bool
}

// 各个桥接方法的 data 形状
struct ScanPayload: Codable {
    var plan: Plan
    var text: String
}

struct BookPayload: Codable {
    var positions: [Position]?
    var trades: [Trade]?
    var text: String
}

struct StopAdvicePayload: Codable {
    var advice: StopAdvice
    var text: String
}

struct TargetAdvicePayload: Codable {
    var advice: TargetAdvice
    var text: String
}

struct BacktestPayload: Codable {
    var result: BacktestResult
    var text: String
}

struct PortfolioDashboardPayload: Codable {
    var risk: PortfolioRisk
    var text: String
}

struct ScreenPayload: Codable {
    var result: ScreenResult
    var text: String
}

struct ScreenProgress: Codable {
    var running: Bool?
    var phase: String
    var label: String
    var message: String
    var done: Int
    var total: Int
    var percent: Double
}

struct ScreenStartPayload: Codable {
    var started: Bool
    var progress: ScreenProgress?
}

struct ScreenPollPayload: Codable {
    var running: Bool
    var finished: Bool
    var progress: ScreenProgress?
    var result: ScreenResult?
    var text: String?
    var error: String?
}

struct WatchCommandPayload: Codable {
    var handled: Bool
    var message: String
}

struct CalendarPayload: Codable {
    var tradingDay: Bool
    var inSession: Bool
    var auction: Bool
    var now: String
}

struct GenericMessagePayload: Codable {
    var text: String?
}
