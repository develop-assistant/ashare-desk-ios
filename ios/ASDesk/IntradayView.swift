import SwiftUI

struct IntradayView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    controls
                    if let result = model.intraday {
                        status(result)
                        staleQuotes(result)
                        externalQuotes(result)
                        checklist(result)
                        alerts(result)
                        quotes(result)
                        SectionCard(title: "说明") {
                            Text("盘中风控只提醒，不自动下单。App 在前台时交易时段每 30 秒自动检查，回到前台立即检查；新告警会发系统通知并弹窗提醒。T+0 标的当日可手动处理，T+1 当天买入不可卖；止损仍按收盘价确认、次日开盘执行，要触线即走请在券商挂条件单。同样的告警每天只发一次。App 退到后台后轮询停止。")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    } else {
                        EmptyHint(icon: "shield.lefthalf.filled",
                                  title: "盘中风控",
                                  message: "检查持仓止损、目标、跌停卖不出、T+0 利润回吐提醒，以及待成交买单的开盘偏离和涨停追买风险。")
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("盘中风控")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
            }
            .task {
                if model.intraday == nil {
                    model.checkIntraday(force: true, notify: false)
                }
            }
        }
    }

    private var controls: some View {
        HStack(spacing: 10) {
            Button {
                model.checkIntraday(force: true)
            } label: {
                Label("检查现在", systemImage: "arrow.clockwise")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)

            Button {
                model.checkIntraday(force: true, notify: false, auction: true)
            } label: {
                Label("9:25 清单", systemImage: "list.bullet.clipboard")
            }
            .buttonStyle(.bordered)
        }
    }

    private func status(_ result: IntradayResult) -> some View {
        SectionCard(title: "状态", subtitle: result.generatedAt) {
            HStack {
                Pill(text: result.tradingDay ? "交易日" : "休市", color: result.tradingDay ? Theme.up : .secondary)
                Pill(text: result.inSession ? "交易时段" : "非交易时段", color: result.inSession ? Theme.accent : .secondary)
                Spacer()
                if result.quoteOutage == true {
                    Pill(text: "行情断流", color: Theme.down)
                }
                if result.needsNotice {
                    Pill(text: "有新提醒", color: Theme.gold)
                }
            }
            if let warning = result.quoteWarning, !warning.isEmpty {
                Text(warning)
                    .font(.footnote)
                    .foregroundStyle(result.quoteOutage == true ? Theme.down : Theme.gold)
            }
            if result.skipped {
                Text(result.reason).font(.footnote).foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func staleQuotes(_ result: IntradayResult) -> some View {
        let items = result.staleQuotes ?? []
        if !items.isEmpty {
            SectionCard(title: "行情过期/缺失", subtitle: "\(items.count) 只，已暂停告警") {
                ForEach(items) { item in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(item.symbol.isEmpty ? (item.name ?? "") : "\(item.name ?? "") \(item.symbol)")
                                .font(.caption.weight(.medium))
                            Spacer(minLength: 8)
                            if let time = item.time, !time.isEmpty {
                                Text(time)
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                        }
                        Text(item.reason)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 2)
                }
            }
        }
    }

    @ViewBuilder
    private func externalQuotes(_ result: IntradayResult) -> some View {
        let items = result.externalQuotes ?? []
        let warning = result.externalWarning ?? ""
        if !items.isEmpty || !warning.isEmpty {
            SectionCard(title: "外盘实时", subtitle: items.isEmpty ? "不可用" : "\(items.count) 项") {
                ForEach(items) { item in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.name).font(.caption.weight(.medium))
                            HStack(spacing: 4) {
                                if let time = item.time, !time.isEmpty {
                                    Text(time)
                                }
                                if let source = item.source, !source.isEmpty {
                                    Text("· \(source)")
                                }
                            }
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                        }
                        Spacer(minLength: 8)
                        Text(Fmt.price(item.price)).font(.caption.monospacedDigit())
                        Text(Fmt.signedPct(item.changePct))
                            .font(.caption.monospacedDigit().weight(.semibold))
                            .foregroundStyle(Fmt.pnlColor(item.changePct))
                    }
                    .padding(.vertical, 2)
                }
                if !warning.isEmpty {
                    Text(warning)
                        .font(.caption2)
                        .foregroundStyle(Theme.gold)
                }
            }
        }
    }

    @ViewBuilder
    private func checklist(_ result: IntradayResult) -> some View {
        let items = result.checklist ?? []
        if !items.isEmpty {
            SectionCard(title: "9:25 集合竞价清单") {
                ForEach(items, id: \.self) { item in
                    Text("• \(item)").font(.caption).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
    }

    @ViewBuilder
    private func alerts(_ result: IntradayResult) -> some View {
        let items = result.alerts ?? []
        if !items.isEmpty {
            SectionCard(title: "告警", subtitle: "\(items.count) 条") {
                ForEach(items) { alert in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 6) {
                            Pill(text: alert.kindLabel, color: alertColor(alert.kind))
                            if let riskClass = alert.riskClass, !riskClass.isEmpty {
                                Pill(text: alert.t0 == true ? "T+0" : "T+1", color: alert.t0 == true ? Theme.accent : .secondary)
                            }
                            Text(alert.displayName)
                                .font(.caption.weight(.medium))
                            Spacer(minLength: 0)
                            if alert.sellableToday == true {
                                Pill(text: "当日可卖", color: Theme.up)
                            }
                        }
                        Text(alert.message).font(.caption).foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 3)
                }
            }
        } else {
            SectionCard(title: "告警") {
                Text("没有新的止损、目标或涨跌停告警。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func quotes(_ result: IntradayResult) -> some View {
        let items = (result.quotes ?? [:]).values.sorted { $0.symbol < $1.symbol }
        if !items.isEmpty {
            SectionCard(title: "实时快照", subtitle: "\(items.count) 只") {
                ForEach(items) { quote in
                    HStack {
                        Text("\(quote.name ?? "") \(quote.symbol)").font(.caption)
                        Spacer()
                        Text(Fmt.price(quote.price)).font(.caption.monospacedDigit())
                        Text(Fmt.signedPct(quote.pct))
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(Fmt.pnlColor(quote.pct))
                    }
                }
            }
        }
    }

    private func alertColor(_ kind: String) -> Color {
        switch kind {
        case "stop", "limit_down_stop", "sell_stop", "quote_outage", "external_crash": return Theme.down
        case "target": return Theme.up
        case "near_stop", "buy_gap", "buy_limit_up", "sell_limit_down", "t0_profit_trail", "external_weak": return Theme.gold
        default: return Theme.accent
        }
    }
}
