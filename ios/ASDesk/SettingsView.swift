import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct SettingsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var draft = SettingsDraft()
    @State private var showReset = false
    @State private var showImporter = false
    @State private var showImportConfirm = false
    @State private var pendingImport: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    numberRow("初始资金", text: $draft.capital, suffix: "元")
                    numberRow("可用资金", text: $draft.cash, suffix: "元")
                    accountSummary
                } header: {
                    Text("账户资金")
                } footer: {
                    Text("接入 App 前已有持仓时：先录入持仓，再把“可用资金”改成券商里的真实可用资金。总权益 = 可用资金 + 持仓市值（按最近一次扫描的收盘价估算）。持仓盈亏 = 持仓市值 − 持仓成本，只看当前持仓的浮盈浮亏；累计盈亏 = 总权益 − 初始资金，包含已实现和未实现。")
                }

                Section {
                    numberRow("最多持仓", text: $draft.maxPositions, suffix: "只")
                    numberRow("每日新开仓", text: $draft.maxNewPerDay, suffix: "笔")
                    numberRow("单票上限", text: $draft.maxSinglePct, suffix: "%")
                    numberRow("板块上限", text: $draft.maxSectorPct, suffix: "%")
                    numberRow("最低现金", text: $draft.cashFloorPct, suffix: "%")
                    numberRow("总仓位上限", text: $draft.maxGrossPct, suffix: "%")
                } header: {
                    Text("资金与仓位")
                } footer: {
                    Text("这些是硬约束。计划生成时先检查现金底线、单票和板块集中度，再决定买多少。")
                }

                Section {
                    numberRow("高赢面风险", text: $draft.riskHighPct, suffix: "%")
                    numberRow("中赢面风险", text: $draft.riskMidPct, suffix: "%")
                    numberRow("低赢面风险", text: $draft.riskLowPct, suffix: "%")
                    numberRow("最小止损", text: $draft.minStopPct, suffix: "%")
                    numberRow("最大止损", text: $draft.maxStopPct, suffix: "%")
                    numberRow("最低盈亏比", text: $draft.minR, suffix: "R")
                    numberRow("最低赢面", text: $draft.minEV, suffix: "分")
                } header: {
                    Text("风险预算")
                } footer: {
                    Text("单笔风险按止损距离倒推股数。不要为了多买而放大止损。")
                }

                Section {
                    numberRow("组合风险预算", text: $draft.portfolioRiskBudgetPct, suffix: "%")
                    numberRow("相关簇相关系数", text: $draft.clusterCorrThreshold, suffix: "")
                    numberRow("相关簇上限", text: $draft.clusterMaxPct, suffix: "%")
                    numberRow("流动性均额天数", text: $draft.liquidityDays, suffix: "天")
                    numberRow("单票占均额上限", text: $draft.liquidityMaxPct, suffix: "%")
                    numberRow("ETF 袖套上限", text: $draft.etfMaxPct, suffix: "%")
                    numberRow("ETF 最多持仓", text: $draft.etfMaxPositions, suffix: "只")
                    numberRow("ETF 风险系数", text: $draft.etfRiskScale, suffix: "")
                } header: {
                    Text("组合与袖套")
                } footer: {
                    Text("组合风险预算按所有持仓止损到现价的名义风险计算。ETF/指数袖套独立于个股，使用趋势跟随和回撤再平衡。")
                }

                Section {
                    numberRow("开盘偏离放弃", text: $draft.maxGapPct, suffix: "%")
                    numberRow("行情过期", text: $draft.staleDays, suffix: "天")
                    numberRow("时间止损", text: $draft.timeStopDays, suffix: "天")
                    numberRow("单日亏损停机", text: $draft.dailyLossHaltPct, suffix: "%")
                    numberRow("回撤减半", text: $draft.ddHalfPct, suffix: "%")
                    numberRow("回撤停机", text: $draft.ddHaltPct, suffix: "%")
                } header: {
                    Text("执行与熔断")
                }

                Section {
                    numberRow("策略降仓连亏", text: $draft.strategyCooloffLosses, suffix: "回合")
                    numberRow("策略停用连亏", text: $draft.strategyDisableLosses, suffix: "回合")
                    numberRow("策略停用天数", text: $draft.strategyDisableDays, suffix: "交易日")
                    numberRow("策略观察系数", text: $draft.strategyCooloffScale, suffix: "")
                    numberRow("账户连亏停手", text: $draft.lossStreakHalt, suffix: "回合")
                    numberRow("账户冷静期", text: $draft.lossStreakHaltDays, suffix: "交易日")
                    numberRow("冷静复出系数", text: $draft.lossStreakResumeScale, suffix: "")
                } header: {
                    Text("策略冷却与连亏")
                } footer: {
                    Text("连续亏损按完整平仓回合计。系数按小数填写（0.5 即 50%，范围 0~1）。策略连亏达到停用线后暂停新开仓，满停用交易日转为观察仓位；账户连亏达到停手线后暂停新开仓，冷静期结束按复出系数降仓，直到出现一笔不亏损平仓。卖出和止损不受影响。")
                }

                Section {
                    numberRow("佣金率（万分之）", text: $draft.commissionWan, suffix: "")
                    numberRow("最低佣金", text: $draft.minCommission, suffix: "元")
                } header: {
                    Text("交易成本")
                } footer: {
                    Text("佣金率按万分之填：万 1 填 1，万 2.5 填 2.5。只用于记账、回测和复盘，不改变买入信号和股数。印花税和过户费仍按规则单独计算。")
                }

                Section {
                    Toggle("允许创业板 (300/301)", isOn: $draft.allowChinext)
                    Toggle("允许科创板 (688/689)", isOn: $draft.allowStar)
                    Toggle("候选筛选包含 ETF", isOn: $draft.screenIncludeEtfs)
                } header: {
                    Text("板块权限与筛选")
                } footer: {
                    Text("未开通创业板或科创板权限时关闭对应开关，筛选与计划都会跳过该板块及其主题 ETF。")
                }

                Section {
                    Toggle("自动填写模拟盘", isOn: $draft.autoPaper)
                    Toggle("检查公告事件", isOn: $draft.useNews)
                    Toggle("自动检查解禁", isOn: $draft.autoEvents)
                    Toggle("每日计划与收盘前提醒", isOn: $draft.reminderEnabled)
                    HStack {
                        Text("提醒时间")
                        Spacer()
                        TextField("15:35", text: $draft.reminderTime)
                            .keyboardType(.numbersAndPunctuation)
                            .multilineTextAlignment(.trailing)
                            .frame(width: 80)
                    }
                } header: {
                    Text("自动化")
                } footer: {
                    Text("App 不常驻后台。每日本地提醒负责叫你打开 App；有持仓或挂单时，工作日 14:50 还会发一条收盘前提醒。App 在前台时交易时段每 30 秒自动检查，新告警会同时发系统通知和 App 内弹窗。")
                }

                Section {
                    SecureField("DeepSeek API Key（可选）", text: $draft.deepseekKey)
                    TextField("模型", text: $draft.deepseekModel)
                } header: {
                    Text("可选模型解释")
                } footer: {
                    Text("模型只解释已经生成的计划，不能新增股票、改股数、改止损。密钥保存在本机 Documents 的 settings.json。")
                }

                Section {
                    Toggle("通知响铃", isOn: $draft.notificationSound)
                    HStack {
                        Text("通知权限")
                        Spacer()
                        Text(model.notificationsEnabled ? "已开启" : "未开启")
                            .foregroundStyle(model.notificationsEnabled ? Theme.down : .secondary)
                    }
                    Button("请求通知权限") { model.requestNotificationPermission() }
                } header: {
                    Text("通知")
                } footer: {
                    Text("关闭响铃后，每日提醒和盘中告警仍会显示通知与 App 内弹窗，但不播放提示音；系统静音或专注模式仍可能静音。修改后点右上角“保存”生效。")
                }

                Section {
                    Text(model.state?.settings.dataDir ?? "—")
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                    Button("复制数据目录") {
                        UIPasteboard.general.string = model.state?.settings.dataDir
                        model.toast("数据目录已复制")
                    }
                    NavigationLink("数据说明") { DataNotesView() }
                } header: {
                    Text("本机数据")
                } footer: {
                    Text("账本、设置和行情缓存都是 App Documents 里的 JSON 文件。没有云端、没有 Telegram、没有远程服务器。")
                }

                Section {
                    Button {
                        model.exportBackup()
                    } label: {
                        Label("导出账本备份", systemImage: "square.and.arrow.up")
                    }
                    Button {
                        showImporter = true
                    } label: {
                        Label("导入账本备份", systemImage: "square.and.arrow.down")
                    }
                    .confirmationDialog("导入会覆盖当前账本", isPresented: $showImportConfirm, titleVisibility: .visible) {
                        Button("确认导入", role: .destructive) {
                            if let text = pendingImport {
                                model.importBackup(text)
                            }
                            pendingImport = nil
                        }
                        Button("取消", role: .cancel) { pendingImport = nil }
                    } message: {
                        Text("当前持仓、成交、计划和挂单会被备份文件替换。建议先导出当前账本。")
                    }
                } header: {
                    Text("备份与恢复")
                } footer: {
                    Text("导出为单个 JSON 文件，包含持仓、成交、计划、挂单、权益和设置（不含 DeepSeek Key）。导入会覆盖当前账本，建议先导出一份。免费签名到期重装前，请务必先导出。")
                }

                Section {
                    Button("清空账本并恢复默认自选", role: .destructive) {
                        showReset = true
                    }
                } footer: {
                    Text("会删除持仓、成交、计划、挂单和权益曲线。设置保留。操作不可撤销。")
                }

                Section {
                    LabeledContent("版本", value: appVersion)
                    LabeledContent("内核", value: "Go / gomobile")
                    Text("研究工具，不构成投资建议。所有交易由使用人自行决策并承担结果。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                } header: {
                    Text("关于")
                }
            }
            .navigationTitle("设置")
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") { save() }
                }
            }
            .onAppear {
                if let settings = model.state?.settings {
                    draft = SettingsDraft(settings: settings, cash: model.state?.account.cash)
                }
            }
            .onChange(of: model.state?.settings) { settings in
                if let settings {
                    draft = SettingsDraft(settings: settings, cash: model.state?.account.cash)
                }
            }
            .confirmationDialog("清空账本？", isPresented: $showReset, titleVisibility: .visible) {
                Button("确认清空", role: .destructive) {
                    model.resetAll()
                }
                Button("取消", role: .cancel) {}
            } message: {
                Text("持仓、成交、计划、挂单和权益曲线都会删除，不能恢复。")
            }
            .fileImporter(isPresented: $showImporter, allowedContentTypes: [.json]) { result in
                switch result {
                case .success(let url):
                    let access = url.startAccessingSecurityScopedResource()
                    defer { if access { url.stopAccessingSecurityScopedResource() } }
                    do {
                        pendingImport = try String(contentsOf: url, encoding: .utf8)
                        showImportConfirm = true
                    } catch {
                        model.presentMessage("读取备份失败：\(error.localizedDescription)")
                    }
                case .failure(let error):
                    model.presentMessage("选择备份失败：\(error.localizedDescription)")
                }
            }
            .sheet(isPresented: Binding(
                get: { model.exportURL != nil },
                set: { if !$0 { model.exportURL = nil } }
            )) {
                if let url = model.exportURL {
                    ShareSheet(items: [url])
                }
            }
        }
    }

    private func save() {
        let patch: [String: Any] = [
            "capital": draft.double(draft.capital, fallback: 100_000),
            "max_positions": draft.int(draft.maxPositions, fallback: 5),
            "max_new_per_day": draft.int(draft.maxNewPerDay, fallback: 2),
            "max_single": draft.double(draft.maxSinglePct, fallback: 18) / 100,
            "max_sector": draft.double(draft.maxSectorPct, fallback: 30) / 100,
            "cash_floor": draft.double(draft.cashFloorPct, fallback: 25) / 100,
            "max_gross": draft.double(draft.maxGrossPct, fallback: 75) / 100,
            "risk_high": draft.double(draft.riskHighPct, fallback: 0.8) / 100,
            "risk_mid": draft.double(draft.riskMidPct, fallback: 0.5) / 100,
            "risk_low": draft.double(draft.riskLowPct, fallback: 0.35) / 100,
            "min_stop_pct": draft.double(draft.minStopPct, fallback: 2) / 100,
            "max_stop_pct": draft.double(draft.maxStopPct, fallback: 8) / 100,
            "min_r": draft.double(draft.minR, fallback: 1.8),
            "min_ev": draft.double(draft.minEV, fallback: 66),
            "portfolio_risk_budget": draft.double(draft.portfolioRiskBudgetPct, fallback: 4) / 100,
            "cluster_corr_threshold": draft.double(draft.clusterCorrThreshold, fallback: 0.75),
            "cluster_max_pct": draft.double(draft.clusterMaxPct, fallback: 40) / 100,
            "liquidity_days": draft.int(draft.liquidityDays, fallback: 20),
            "liquidity_max_pct": draft.double(draft.liquidityMaxPct, fallback: 4) / 100,
            "etf_max_pct": draft.double(draft.etfMaxPct, fallback: 35) / 100,
            "etf_max_positions": draft.int(draft.etfMaxPositions, fallback: 2),
            "etf_risk_scale": draft.double(draft.etfRiskScale, fallback: 0.6),
            "max_gap": draft.double(draft.maxGapPct, fallback: 1.5) / 100,
            "stale_days": draft.int(draft.staleDays, fallback: 7),
            "time_stop_days": draft.int(draft.timeStopDays, fallback: 12),
            "daily_loss_halt": draft.double(draft.dailyLossHaltPct, fallback: 2.5) / 100,
            "dd_half": draft.double(draft.ddHalfPct, fallback: 8) / 100,
            "dd_halt": draft.double(draft.ddHaltPct, fallback: 12) / 100,
            "strategy_cooloff_losses": draft.int(draft.strategyCooloffLosses, fallback: 3),
            "strategy_disable_losses": draft.int(draft.strategyDisableLosses, fallback: 4),
            "strategy_disable_days": draft.int(draft.strategyDisableDays, fallback: 10),
            "strategy_cooloff_scale": draft.double(draft.strategyCooloffScale, fallback: 0.5),
            "loss_streak_halt": draft.int(draft.lossStreakHalt, fallback: 4),
            "loss_streak_halt_days": draft.int(draft.lossStreakHaltDays, fallback: 3),
            "loss_streak_resume_scale": draft.double(draft.lossStreakResumeScale, fallback: 0.5),
            "commission": draft.double(draft.commissionWan, fallback: 1) / 10000,
            "min_commission": draft.double(draft.minCommission, fallback: 1),
            "auto_paper": draft.autoPaper,
            "use_news": draft.useNews,
            "auto_events": draft.autoEvents,
            "screen_include_etfs": draft.screenIncludeEtfs,
            "allow_chinext": draft.allowChinext,
            "allow_star": draft.allowStar,
            "reminder_enabled": draft.reminderEnabled,
            "reminder_time": draft.reminderTime,
            "notification_sound": draft.notificationSound,
            "deepseek_key": draft.deepseekKey,
            "deepseek_model": draft.deepseekModel
        ]
        let currentCash = model.state?.account.cash ?? draftCash
        let cashChanged = abs(draftCash - currentCash) > 0.005
        model.applySettings(patch, cash: cashChanged ? draftCash : nil)
    }

    // 可用资金在账户状态里，保存时单独写回；这里用草稿值做即时预览。
    private var appVersion: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "未知"
    }

    private var draftCash: Double {
        max(0, draft.double(draft.cash, fallback: model.state?.account.cash ?? 0))
    }

    private var draftCapital: Double {
        draft.double(draft.capital, fallback: model.state?.settings.capital ?? 100_000)
    }

    private var grossValue: Double { model.state?.status.gross ?? 0 }

    private var holdingsPnl: Double { model.state?.status.holdingPnl ?? 0 }

    private var holdingsPnlPct: Double { model.state?.status.holdingPnlPct ?? 0 }

    private var equityValue: Double { draftCash + grossValue }

    private var pnlValue: Double { equityValue - draftCapital }

    private var pnlPctValue: Double {
        draftCapital > 0 ? pnlValue / draftCapital : 0
    }

    private var accountSummary: some View {
        VStack(spacing: 8) {
            summaryRow("持仓市值", Fmt.money(grossValue), color: .primary)
            summaryRow("持仓盈亏",
                       "\(Fmt.signedMoney(holdingsPnl))（\(Fmt.signedPct(holdingsPnlPct))）",
                       color: Fmt.pnlColor(holdingsPnlPct))
            summaryRow("总权益", Fmt.money(equityValue), color: .primary)
            summaryRow("累计盈亏",
                       "\(Fmt.signedMoney(pnlValue))（\(Fmt.signedPct(pnlPctValue))）",
                       color: Fmt.pnlColor(pnlPctValue))
        }
        .padding(.top, 4)
    }

    private func summaryRow(_ title: String, _ value: String, color: Color) -> some View {
        HStack {
            Text(title).foregroundStyle(.secondary)
            Spacer()
            Text(value)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(color)
                .monospacedDigit()
        }
        .font(.subheadline)
    }

    private func numberRow(_ title: String, text: Binding<String>, suffix: String) -> some View {
        HStack {
            Text(title)
            Spacer()
            TextField("", text: text)
                .keyboardType(.decimalPad)
                .multilineTextAlignment(.trailing)
                .frame(width: 90)
            Text(suffix).font(.caption).foregroundStyle(.secondary)
        }
    }
}

private struct SettingsDraft {
    var capital = "100000"
    var cash = "100000"
    var maxPositions = "5"
    var maxNewPerDay = "2"
    var maxSinglePct = "18"
    var maxSectorPct = "30"
    var cashFloorPct = "25"
    var maxGrossPct = "75"
    var riskHighPct = "0.8"
    var riskMidPct = "0.5"
    var riskLowPct = "0.35"
    var minStopPct = "2"
    var maxStopPct = "8"
    var minR = "1.8"
    var minEV = "66"
    var portfolioRiskBudgetPct = "4"
    var clusterCorrThreshold = "0.75"
    var clusterMaxPct = "40"
    var liquidityDays = "20"
    var liquidityMaxPct = "4"
    var etfMaxPct = "35"
    var etfMaxPositions = "2"
    var etfRiskScale = "0.6"
    var maxGapPct = "1.5"
    var staleDays = "7"
    var timeStopDays = "12"
    var dailyLossHaltPct = "2.5"
    var ddHalfPct = "8"
    var ddHaltPct = "12"
    var strategyCooloffLosses = "3"
    var strategyDisableLosses = "4"
    var strategyDisableDays = "10"
    var strategyCooloffScale = "0.5"
    var lossStreakHalt = "4"
    var lossStreakHaltDays = "3"
    var lossStreakResumeScale = "0.5"
    var commissionWan = "1"
    var minCommission = "1"
    var autoPaper = true
    var useNews = true
    var autoEvents = true
    var screenIncludeEtfs = true
    var allowChinext = true
    var allowStar = true
    var reminderEnabled = true
    var reminderTime = "15:35"
    var notificationSound = true
    var deepseekKey = ""
    var deepseekModel = "deepseek-chat"

    init() {}

    init(settings: Settings, cash: Double? = nil) {
        capital = SettingsDraft.plain(settings.capital)
        self.cash = SettingsDraft.plain(cash ?? settings.capital)
        maxPositions = "\(settings.maxPositions)"
        maxNewPerDay = "\(settings.maxNewPerDay)"
        maxSinglePct = SettingsDraft.plain(settings.maxSingle * 100)
        maxSectorPct = SettingsDraft.plain(settings.maxSector * 100)
        cashFloorPct = SettingsDraft.plain(settings.cashFloor * 100)
        maxGrossPct = SettingsDraft.plain(settings.maxGross * 100)
        riskHighPct = SettingsDraft.plain(settings.riskHigh * 100)
        riskMidPct = SettingsDraft.plain(settings.riskMid * 100)
        riskLowPct = SettingsDraft.plain(settings.riskLow * 100)
        minStopPct = SettingsDraft.plain(settings.minStopPct * 100)
        maxStopPct = SettingsDraft.plain(settings.maxStopPct * 100)
        minR = SettingsDraft.plain(settings.minR)
        minEV = SettingsDraft.plain(settings.minEv)
        portfolioRiskBudgetPct = SettingsDraft.plain(settings.portfolioRiskBudget * 100)
        clusterCorrThreshold = SettingsDraft.plain(settings.clusterCorrThreshold)
        clusterMaxPct = SettingsDraft.plain(settings.clusterMaxPct * 100)
        liquidityDays = "\(settings.liquidityDays)"
        liquidityMaxPct = SettingsDraft.plain(settings.liquidityMaxPct * 100)
        etfMaxPct = SettingsDraft.plain(settings.etfMaxPct * 100)
        etfMaxPositions = "\(settings.etfMaxPositions)"
        etfRiskScale = SettingsDraft.plain(settings.etfRiskScale)
        maxGapPct = SettingsDraft.plain(settings.maxGap * 100)
        staleDays = "\(settings.staleDays)"
        timeStopDays = "\(settings.timeStopDays)"
        dailyLossHaltPct = SettingsDraft.plain(settings.dailyLossHalt * 100)
        ddHalfPct = SettingsDraft.plain(settings.ddHalf * 100)
        ddHaltPct = SettingsDraft.plain(settings.ddHalt * 100)
        strategyCooloffLosses = "\(settings.strategyCooloffLosses)"
        strategyDisableLosses = "\(settings.strategyDisableLosses)"
        strategyDisableDays = "\(settings.strategyDisableDays)"
        strategyCooloffScale = SettingsDraft.plain(settings.strategyCooloffScale)
        lossStreakHalt = "\(settings.lossStreakHalt)"
        lossStreakHaltDays = "\(settings.lossStreakHaltDays)"
        lossStreakResumeScale = SettingsDraft.plain(settings.lossStreakResumeScale)
        commissionWan = SettingsDraft.plain(settings.commission * 10000)
        minCommission = SettingsDraft.plain(settings.minCommission)
        autoPaper = settings.autoPaper
        useNews = settings.useNews
        autoEvents = settings.autoEvents
        screenIncludeEtfs = settings.screenIncludeEtfs
        allowChinext = settings.allowChinext
        allowStar = settings.allowStar
        reminderEnabled = settings.reminderEnabled
        reminderTime = settings.reminderTime
        notificationSound = settings.notificationSound
        deepseekKey = settings.deepseekKey
        deepseekModel = settings.deepseekModel
    }

    func double(_ text: String, fallback: Double) -> Double {
        Double(text.replacingOccurrences(of: ",", with: "")) ?? fallback
    }

    func int(_ text: String, fallback: Int) -> Int {
        Int(text) ?? fallback
    }

    private static func plain(_ value: Double) -> String {
        var text = String(format: "%.4f", value)
        while text.contains(".") && text.last == "0" { text.removeLast() }
        if text.last == "." { text.removeLast() }
        return text
    }
}

struct DataNotesView: View {
    var body: some View {
        List {
            Section("文件") {
                note("settings.json", "资金、风险参数、提醒和可选模型配置。")
                note("state.json", "自选池、持仓、成交、账户、计划、挂单、权益曲线和告警去重标记。")
                note("cache/*.json", "每只股票的日线缓存，断网时用来标注过期并兜底。")
            }
            Section("设计选择") {
                Text("内核不依赖 Python、数据库或云服务器。日线优先东方财富前复权，失败回退新浪前复权、再回退腾讯；公告和解禁来自东方财富。只有可选的 DeepSeek 解释会调用外部模型。")
                    .font(.footnote)
                Text("行情接口可能变更。若扫描持续失败，先用电脑运行 deskcli scan --refresh 检查网络和接口。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            Section("备份") {
                Text("设置页可以直接“导出账本备份”，得到一个 JSON 文件，可存到“文件”或 iCloud。导入会覆盖当前账本。")
                    .font(.footnote)
                Text("也可以退出 App 后，在系统“文件”App 的“我的 iPhone / ASDesk”里复制整个数据目录。state.json.bak 是上一次写盘前的自动备份。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .navigationTitle("数据说明")
    }

    private func note(_ name: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(name).font(.caption.monospaced())
            Text(text).font(.footnote).foregroundStyle(.secondary)
        }
    }
}

private struct ShareSheet: UIViewControllerRepresentable {
    let items: [Any]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
