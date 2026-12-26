import Foundation
import SwiftUI
import UserNotifications
import Mobile

struct AppAlert: Identifiable {
    let id = UUID()
    let title: String
    let message: String
}

// App 在前台时也允许本地通知显示横幅并响铃；否则系统会静默前台通知。
final class AppNotificationDelegate: NSObject, UNUserNotificationCenterDelegate {
    var onOpenIntraday: (() -> Void)?

    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .list, .sound])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        let identifier = response.notification.request.identifier
        if identifier.hasPrefix("asdesk.intraday.") || identifier.hasPrefix("asdesk.preclose.") {
            DispatchQueue.main.async { [weak self] in self?.onOpenIntraday?() }
        }
        completionHandler()
    }
}

@MainActor
final class AppModel: ObservableObject {
    // gomobile 生成的名字由「-prefix + Go 包名 + Go 类型名」组成：
    // prefix=AS、包名=mobile、类型名=Mobile，所以是 ASMobileMobile。
    @Published private(set) var bridge: ASMobileMobile?
    @Published var state: DeskState?
    @Published var quotes: [String: Quote] = [:]
    @Published var busy = false
    @Published var banner: AppAlert?
    @Published var toast: String?
    @Published var card: SignalCard?
    @Published var intraday: IntradayResult?
    @Published var backtest: BacktestResult?
    @Published var backtestText = ""
    @Published var portfolioDashboard: PortfolioRisk?
    @Published var portfolioDashboardText = ""
    @Published var portfolioDashboardLoading = false
    @Published var screenResult: ScreenResult?
    @Published var screenText = ""
    @Published var screenProgress: ScreenProgress?
    @Published var screenRunning = false
    @Published var openIntradayRequested = false
    @Published var notificationsEnabled = false
    @Published var startupError: String?
    @Published var exportURL: URL?

    private let notificationDelegate = AppNotificationDelegate()
    private var pollTimer: Timer?
    private var intradayCheckInFlight = false
    private var lastIntradayCheck = Date.distantPast
    private var screenPollTimer: Timer?
    private var screenPollInFlight = false
    private var toastWorkItem: DispatchWorkItem?
    private var reminderScheduleSignature = ""
    private var didInitialLoad = false
    private var shownRecovery = false
    private var lastAutoRefresh = Date.distantPast

    private var notificationPermissionAsked: Bool {
        get { UserDefaults.standard.bool(forKey: "asdesk.notification_permission_asked") }
        set { UserDefaults.standard.set(newValue, forKey: "asdesk.notification_permission_asked") }
    }

    private var notificationSoundEnabled: Bool {
        state?.settings.notificationSound ?? true
    }

    private var preCloseSummaryDay: String {
        get { UserDefaults.standard.string(forKey: "asdesk.preclose_summary_day") ?? "" }
        set { UserDefaults.standard.set(newValue, forKey: "asdesk.preclose_summary_day") }
    }

    init() {
        UNUserNotificationCenter.current().delegate = notificationDelegate
        notificationDelegate.onOpenIntraday = { [weak self] in
            Task { @MainActor in self?.openIntradayRequested = true }
        }
        var error: NSError?
        if let bridge = ASMobileNewMobile(Bridge.appDataDirectory(), &error) {
            self.bridge = bridge
            reload(showProgress: false)
        } else {
            let message = error?.localizedDescription ?? "无法打开数据目录"
            startupError = message
            banner = AppAlert(title: "内核启动失败", message: message)
        }
    }

    // MARK: - 读取

    func reload(showProgress: Bool = true) {
        guard let bridge else { return }
        if showProgress { busy = true }
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.loadState()
            DispatchQueue.main.async {
                defer { if showProgress { self.busy = false } }
                do {
                    let next: DeskState = try Bridge.decode(raw, as: DeskState.self)
                    self.state = next
                    if let note = next.recovery, !note.isEmpty, !self.shownRecovery {
                        self.shownRecovery = true
                        self.banner = AppAlert(title: "账本已恢复", message: note)
                    }
                    self.configureNotifications()
                    if !self.didInitialLoad {
                        self.didInitialLoad = true
                        self.autoRefreshIfNeeded()
                        self.intradayTick()
                    }
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func refreshQuotes(showProgress: Bool = true) {
        guard let bridge else { return }
        if showProgress { busy = true }
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.refreshQuotes()
            DispatchQueue.main.async {
                if showProgress { self.busy = false }
                do {
                    let next = try Bridge.decode(raw, as: [String: Quote].self)
                    self.quotes = next
                    if next.isEmpty {
                        self.toast("没有拉到实时行情，请检查网络后重试")
                    } else {
                        // 内核已把现价写回持仓；重新读取账本，持仓页和权益才会更新。
                        self.reload(showProgress: false)
                    }
                } catch {
                    self.present(error)
                }
            }
        }
    }

    // 回到前台或首次加载后自动刷新一次，避免一整天都在看昨天的收盘价。
    func autoRefreshIfNeeded() {
        guard bridge != nil, didInitialLoad else { return }
        let now = Date()
        guard now.timeIntervalSince(lastAutoRefresh) > 45 else { return }
        lastAutoRefresh = now
        refreshQuotes(showProgress: false)
    }

    // MARK: - 计划与交易

    func scan(symbols: String = "", refresh: Bool = true, explain: Bool = false) {
        guard let bridge, let settings = state?.settings else {
            presentMessage("还没有加载设置，请稍后重试")
            return
        }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.scan(symbols, refresh: refresh, autoPaper: settings.autoPaper,
                                  useEvents: settings.useNews || settings.autoEvents,
                                  explain: explain, mock: false)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    let payload: ScanPayload = try Bridge.decode(raw, as: ScanPayload.self)
                    self.toast("计划已生成：" + self.planHeadline(payload.plan))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func recordTrade(_ text: String, force: Bool) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.recordText(text, force: force)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    let message = try Bridge.message(raw)
                    self.toast(message)
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func relinkAttribution() {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.relinkAttribution()
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func undoLast() {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.undoLast()
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func updatePosition(symbol: String, qty: Int, avgCost: Double, entryPrice: Double,
                        stop: Double, target: Double) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.updatePosition(symbol, qty: qty, avgCost: avgCost,
                                            entryPrice: entryPrice, stop: stop, target: target)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func applyCorporateAction(date: String, symbol: String, kind: String,
                              cashPerShare: Double, shareRatio: Double,
                              rightsRatio: Double, rightsPrice: Double, note: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.applyCorporateAction(date, symbol: symbol, kind: kind,
                                                 cashPerShare: cashPerShare,
                                                 shareRatio: shareRatio,
                                                 rightsRatio: rightsRatio,
                                                 rightsPrice: rightsPrice,
                                                 note: note)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func exportBackup() {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.exportBackup()
            DispatchQueue.main.async {
                self.busy = false
                do {
                    let text = try Bridge.decode(raw, as: String.self)
                    let formatter = DateFormatter()
                    formatter.locale = Locale(identifier: "en_US_POSIX")
                    formatter.dateFormat = "yyyyMMdd-HHmm"
                    let name = "ASDesk-backup-\(formatter.string(from: Date())).json"
                    let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
                    try text.write(to: url, atomically: true, encoding: .utf8)
                    self.exportURL = url
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func importBackup(_ text: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.importBackup(text)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func setStop(query: String, price: Double, auto: Bool) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.setStop(query, price: auto ? 0 : price)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func advice(query: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.stopAdvice(query)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    let payload: StopAdvicePayload = try Bridge.decode(raw, as: StopAdvicePayload.self)
                    self.banner = AppAlert(title: "\(payload.advice.name) 止损建议", message: payload.text)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    // 止盈建议走独立 sheet，避免长文本塞进系统弹窗。
    func loadTargetAdvice(query: String,
                          completion: @escaping (Result<TargetAdvicePayload, Error>) -> Void) {
        guard let bridge else {
            completion(.failure(BridgeError.message("内核还没有准备好")))
            return
        }
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.targetAdvice(query)
            DispatchQueue.main.async {
                completion(Result { try Bridge.decode(raw, as: TargetAdvicePayload.self) })
            }
        }
    }

    func cancelPending(query: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.cancelPending(query)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func loadCard(query: String) {
        guard let bridge, !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.card(query, includeEvents: true)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.card = try Bridge.decode(raw, as: SignalCard.self)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    // MARK: - 自选

    func addWatch(symbol: String, name: String, sector: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.addWatch(symbol, name: name, sector: sector, exchange: "")
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func updateWatch(symbol: String, name: String, sector: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.updateWatch(symbol, name: name, sector: sector, exchange: "")
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func deleteWatch(symbol: String) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.deleteWatch(symbol)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.toast(try Bridge.message(raw))
                    self.reload(showProgress: false)
                } catch {
                    self.present(error)
                }
            }
        }
    }

    // MARK: - 研究

    func runBacktest(years: Double, start: String, end: String, refresh: Bool) {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.backtest(years, start: start, end: end, refresh: refresh)
            DispatchQueue.main.async {
                self.busy = false
                do {
                    let payload: BacktestPayload = try Bridge.decode(raw, as: BacktestPayload.self)
                    self.backtest = payload.result
                    self.backtestText = payload.text
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func loadPortfolioDashboard(refresh: Bool) {
        guard let bridge else { return }
        portfolioDashboardLoading = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.portfolioDashboard(refresh)
            DispatchQueue.main.async {
                self.portfolioDashboardLoading = false
                do {
                    let payload: PortfolioDashboardPayload = try Bridge.decode(raw, as: PortfolioDashboardPayload.self)
                    self.portfolioDashboard = payload.risk
                    self.portfolioDashboardText = payload.text
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func runScreen(symbols: String, days: Int, top: Int, limit: Int, refresh: Bool) {
        guard let bridge, !screenRunning else { return }
        screenRunning = true
        screenResult = nil
        screenText = ""
        screenProgress = ScreenProgress(running: true, phase: "starting", label: "准备筛选",
                                        message: "正在准备筛选…", done: 0, total: 0, percent: 1)
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.startScreen(symbols, days: days, top: top, limit: limit, refresh: refresh)
            DispatchQueue.main.async {
                do {
                    let payload: ScreenStartPayload = try Bridge.decode(raw, as: ScreenStartPayload.self)
                    if let progress = payload.progress {
                        self.screenProgress = progress
                    }
                    self.startScreenPolling()
                } catch {
                    self.screenRunning = false
                    self.screenProgress = nil
                    self.present(error)
                }
            }
        }
    }

    // 筛选在 Go 后台任务里执行，这里只定时拉取进度，不占用全局 busy 遮罩。
    private func startScreenPolling() {
        if screenPollTimer == nil {
            screenPollTimer = Timer.scheduledTimer(withTimeInterval: 0.4, repeats: true) { [weak self] _ in
                Task { @MainActor in
                    guard let self, self.screenRunning else { return }
                    self.pollScreenOnce()
                }
            }
        }
        pollScreenOnce()
    }

    private func stopScreenPolling() {
        screenPollTimer?.invalidate()
        screenPollTimer = nil
        screenPollInFlight = false
    }

    private func pollScreenOnce() {
        guard let bridge, screenRunning, !screenPollInFlight else { return }
        screenPollInFlight = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.screenPoll()
            DispatchQueue.main.async {
                self.screenPollInFlight = false
                guard self.screenRunning else { return }
                do {
                    let state: ScreenPollPayload = try Bridge.decode(raw, as: ScreenPollPayload.self)
                    if let progress = state.progress {
                        self.screenProgress = progress
                    }
                    guard state.finished || !state.running else { return }
                    self.screenRunning = false
                    self.stopScreenPolling()
                    if let message = state.error, !message.isEmpty {
                        self.screenProgress = nil
                        self.presentMessage(message)
                    } else if let result = state.result {
                        self.screenResult = result
                        self.screenText = state.text ?? ""
                        self.screenProgress = nil
                    }
                } catch {
                    self.screenRunning = false
                    self.stopScreenPolling()
                    self.screenProgress = nil
                    self.present(error)
                }
            }
        }
    }

    // MARK: - 盘中

    func checkIntraday(force: Bool, notify: Bool = true, showProgress: Bool = true, auction: Bool = false) {
        guard let bridge, !intradayCheckInFlight else { return }
        intradayCheckInFlight = true
        lastIntradayCheck = Date()
        if showProgress { busy = true }
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.intraday(auction, mock: false, force: force, noDedup: false)
            DispatchQueue.main.async {
                self.intradayCheckInFlight = false
                if showProgress { self.busy = false }
                do {
                    let result: IntradayResult = try Bridge.decode(raw, as: IntradayResult.self)
                    self.intraday = result
                    let riskAlerts = (result.alerts ?? []).filter { $0.isPositionRisk }
                    let today = Self.beijingDayString()
                    let preCloseDue = notify && !result.skipped && result.tradingDay && result.inSession &&
                        Self.isPreCloseWindowNow() && self.preCloseSummaryDay != today && !riskAlerts.isEmpty
                    if preCloseDue {
                        // 收盘前巡检把当前仍有效的风险类告警重新汇总一次（包括今天早些时候已提醒过的）。
                        let warnings = [result.quoteWarning, result.externalWarning]
                            .compactMap { $0 }
                            .filter { !$0.isEmpty }
                            .joined(separator: "；")
                        self.deliverPreCloseNotice(riskAlerts, quoteWarning: warnings.isEmpty ? nil : warnings)
                        self.preCloseSummaryDay = today
                    } else if notify && result.needsNotice {
                        self.deliverIntradayNotice(result)
                    }
                    if showProgress && result.skipped {
                        self.toast(result.reason)
                    }
                    // 盘中轮询会顺手把现价写回持仓；有行情时刷新账本，持仓页才会跟着动。
                    if let quotes = result.quotes, !quotes.isEmpty {
                        self.reload(showProgress: false)
                    }
                } catch {
                    if showProgress { self.present(error) }
                }
            }
        }
    }

    // 仅在北京时间交易时段内做前台轮询；其它时段不联网，也不覆盖上一次盘中结果。
    func intradayTick() {
        guard !busy, state != nil, !intradayCheckInFlight else { return }
        guard Self.isMarketSessionNow() else { return }
        // 首次进入、回到前台时立即检查；定时器触发和前后台切换重叠时做 8 秒节流。
        guard Date().timeIntervalSince(lastIntradayCheck) >= 8 else { return }
        checkIntraday(force: false, notify: true, showProgress: false)
    }

    private static func isMarketSessionNow() -> Bool {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Asia/Shanghai") ?? .current
        let now = Date()
        let weekday = calendar.component(.weekday, from: now)
        guard weekday != 1, weekday != 7 else { return false }
        let parts = calendar.dateComponents([.hour, .minute], from: now)
        let minutes = (parts.hour ?? 0) * 60 + (parts.minute ?? 0)
        return (minutes >= 9 * 60 + 15 && minutes <= 11 * 60 + 30) ||
            (minutes >= 13 * 60 && minutes <= 15 * 60)
    }

    private static func isPreCloseWindowNow() -> Bool {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Asia/Shanghai") ?? .current
        let parts = calendar.dateComponents([.hour, .minute], from: Date())
        let minutes = (parts.hour ?? 0) * 60 + (parts.minute ?? 0)
        return minutes >= 14 * 60 + 50 && minutes <= 15 * 60
    }

    private static func beijingDayString() -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Asia/Shanghai") ?? .current
        let parts = calendar.dateComponents([.year, .month, .day], from: Date())
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    func startPolling() {
        if pollTimer == nil {
            // 交易时段每 30 秒检查一次；非交易时段 intradayTick 直接跳过，不联网。
            pollTimer = Timer.scheduledTimer(withTimeInterval: 30, repeats: true) { [weak self] _ in
                Task { @MainActor in
                    guard let self, !self.busy, self.state != nil else { return }
                    self.intradayTick()
                }
            }
        }
        intradayTick()
    }

    func stopPolling() {
        pollTimer?.invalidate()
        pollTimer = nil
    }

    // MARK: - 设置

    func applySettings(_ patch: [String: Any], cash: Double? = nil) {
        guard let bridge else { return }
        guard JSONSerialization.isValidJSONObject(patch),
              let rawData = try? JSONSerialization.data(withJSONObject: patch),
              let text = String(data: rawData, encoding: .utf8) else {
            presentMessage("设置格式不正确")
            return
        }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw: String
            if let cash {
                raw = bridge.updateSettingsAndCash(text, cash: cash)
            } else {
                raw = bridge.updateSettings(text)
            }
            DispatchQueue.main.async {
                self.busy = false
                do {
                    if cash == nil {
                        _ = try Bridge.decode(raw, as: Settings.self)
                        self.toast("设置已保存")
                        self.reload(showProgress: false)
                    } else {
                        self.state = try Bridge.decode(raw, as: DeskState.self)
                        self.configureNotifications()
                        self.toast("设置已保存")
                    }
                } catch {
                    self.present(error)
                }
            }
        }
    }

    func resetAll() {
        guard let bridge else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let raw = bridge.reset()
            DispatchQueue.main.async {
                self.busy = false
                do {
                    self.state = try Bridge.decode(raw, as: DeskState.self)
                    self.toast("账本已清空")
                } catch {
                    self.present(error)
                }
            }
        }
    }

    // MARK: - 通知

    func configureNotifications() {
        let center = UNUserNotificationCenter.current()
        center.delegate = notificationDelegate
        center.getNotificationSettings { settings in
            DispatchQueue.main.async {
                let status = settings.authorizationStatus
                self.notificationsEnabled = status == .authorized || status == .provisional
                if status == .notDetermined && !self.notificationPermissionAsked {
                    self.notificationPermissionAsked = true
                    self.requestNotificationAuthorization(userInitiated: false)
                }
            }
        }
        scheduleReminder()
    }

    func requestNotificationPermission() {
        notificationPermissionAsked = true
        requestNotificationAuthorization(userInitiated: true)
    }

    private func requestNotificationAuthorization(userInitiated: Bool) {
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .badge, .sound]) { granted, error in
            DispatchQueue.main.async {
                self.notificationsEnabled = granted
                if let error {
                    if userInitiated { self.present(error) }
                } else if granted {
                    self.reminderScheduleSignature = ""
                    self.scheduleReminder()
                    if userInitiated { self.toast("通知已开启") }
                } else if userInitiated {
                    self.presentMessage("通知权限被拒绝，可在系统设置中重新开启")
                }
            }
        }
    }

    private func scheduleReminder() {
        guard let settings = state?.settings else { return }
        let hasRisk = !(state?.positions ?? []).isEmpty || !(state?.pending ?? []).isEmpty
        let signature = "\(settings.reminderEnabled)|\(settings.reminderTime)|\(settings.notificationSound)|\(hasRisk)"
        // 盘中每 30 秒会刷新账本并触发 configureNotifications，签名不变时不重复删建待发通知。
        guard signature != reminderScheduleSignature else { return }
        reminderScheduleSignature = signature
        let center = UNUserNotificationCenter.current()
        let identifier = "asdesk.daily.plan"
        center.removePendingNotificationRequests(withIdentifiers: [identifier])
        if settings.reminderEnabled {
            let parts = settings.reminderTime.split(separator: ":").compactMap { Int($0) }
            if parts.count >= 2 {
                var components = DateComponents()
                components.hour = parts[0]
                components.minute = parts[1]
                let content = UNMutableNotificationContent()
                content.title = "A股操盘台"
                content.body = "该生成下一交易日计划了。先看风险，再看买点。"
                content.sound = notificationSoundEnabled ? UNNotificationSound.default : nil
                let trigger = UNCalendarNotificationTrigger(dateMatching: components, repeats: true)
                center.add(UNNotificationRequest(identifier: identifier, content: content, trigger: trigger))
            }
        }
        schedulePreCloseReminder(settings: settings, center: center)
    }

    // 有持仓或挂单时，工作日 14:50 由系统发一条本地提醒，提示打开 App 做收盘前检查。
    // 它只负责提醒打开 App，不携带任何伪造的实时行情或信号。
    private func schedulePreCloseReminder(settings: Settings, center: UNUserNotificationCenter) {
        let identifiers = (2...6).map { "asdesk.preclose.\($0)" }
        center.removePendingNotificationRequests(withIdentifiers: identifiers)
        guard settings.reminderEnabled else { return }
        guard !(state?.positions ?? []).isEmpty || !(state?.pending ?? []).isEmpty else { return }
        let content = UNMutableNotificationContent()
        content.title = "收盘前提醒"
        content.body = "距收盘约 10 分钟。打开 App 查看持仓止损、止盈与 T+0 利润保护；系统按收盘确认。"
        content.sound = settings.notificationSound ? UNNotificationSound.default : nil
        for weekday in 2...6 {
            var components = DateComponents()
            components.weekday = weekday
            components.hour = 14
            components.minute = 50
            let trigger = UNCalendarNotificationTrigger(dateMatching: components, repeats: true)
            center.add(UNNotificationRequest(identifier: "asdesk.preclose.\(weekday)", content: content, trigger: trigger))
        }
    }

    private func postLocalNotification(identifier: String, title: String, body: String) {
        guard notificationsEnabled else { return }
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = notificationSoundEnabled ? UNNotificationSound.default : nil
        let trigger = UNTimeIntervalNotificationTrigger(timeInterval: 1, repeats: false)
        UNUserNotificationCenter.current().add(
            UNNotificationRequest(identifier: identifier, content: content, trigger: trigger)
        )
    }

    // 汇总本次新告警：高价值优先、最多展示 3 条；系统通知和 App 内弹窗都会发。
    private func deliverIntradayNotice(_ result: IntradayResult) {
        let fresh = (result.fresh ?? []).sorted { $0.noticePriority > $1.noticePriority }
        let checklist = result.checklist ?? []
        let title: String
        var body: String
        if !fresh.isEmpty {
            title = fresh.count > 1 ? "盘中风控 · \(fresh.count) 条" : "盘中风控"
            let lines = fresh.prefix(3).map { "【\($0.kindLabel)】\($0.displayName)：\($0.message)" }
            body = lines.joined(separator: "\n") + (fresh.count > 3 ? "\n…还有 \(fresh.count - 3) 条，请打开 App 查看" : "")
        } else if !checklist.isEmpty {
            title = "9:25 集合竞价清单"
            let lines = Array(checklist.prefix(3))
            body = lines.joined(separator: "\n") + (checklist.count > 3 ? "\n…还有 \(checklist.count - 3) 条" : "")
        } else {
            title = "盘中风控"
            body = result.text
        }
        for warning in [result.quoteWarning, result.externalWarning] {
            if let warning, !warning.isEmpty {
                body += "\n⚠︎ \(warning)"
            }
        }
        postLocalNotification(identifier: "asdesk.intraday.\(UUID().uuidString)", title: title, body: body)
        // 即使通知权限没开，App 前台也会弹窗，避免高价值告警被静默吞掉。
        banner = AppAlert(title: title, message: body)
    }

    // 14:50–15:00 收盘前巡检：把当前仍有效的风险类告警重新汇总提醒一次。
    private func deliverPreCloseNotice(_ alerts: [IntradayAlert], quoteWarning: String? = nil) {
        let sorted = alerts.sorted { $0.noticePriority > $1.noticePriority }
        let title = sorted.count > 1 ? "收盘前巡检 · \(sorted.count) 条" : "收盘前巡检"
        let lines = sorted.prefix(3).map { "【\($0.kindLabel)】\($0.displayName)：\($0.message)" }
        var body = "临近收盘，请确认：\n" + lines.joined(separator: "\n") +
            (sorted.count > 3 ? "\n…还有 \(sorted.count - 3) 条，请打开 App 查看" : "")
        if let warning = quoteWarning, !warning.isEmpty {
            body += "\n⚠︎ \(warning)"
        }
        postLocalNotification(identifier: "asdesk.intraday.\(UUID().uuidString)", title: title, body: body)
        banner = AppAlert(title: title, message: body)
    }

    // MARK: - 提示

    func present(_ error: Error) {
        banner = AppAlert(title: "操作未完成", message: error.localizedDescription)
    }

    func presentMessage(_ message: String) {
        banner = AppAlert(title: "提示", message: message)
    }

    func toast(_ message: String) {
        toastWorkItem?.cancel()
        toast = message
        let item = DispatchWorkItem { [weak self] in
            Task { @MainActor in self?.toast = nil }
        }
        toastWorkItem = item
        DispatchQueue.main.asyncAfter(deadline: .now() + 3.5, execute: item)
    }

    private func planHeadline(_ plan: Plan) -> String {
        let buys = plan.entries?.count ?? 0
        let sells = plan.exits?.count ?? 0
        return "\(buys) 买 / \(sells) 卖，风险系数 \(String(format: "%.2f", plan.riskScale))"
    }
}
