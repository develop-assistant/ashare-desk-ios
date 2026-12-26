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
                        checklist(result)
                        alerts(result)
                        quotes(result)
                        SectionCard(title: "说明") {
                            Text("盘中风控只提醒，不自动下单。T+0 标的当日可手动处理，T+1 当天买入不可卖；止损仍按收盘价确认、次日开盘执行，要触线即走请在券商挂条件单。同样的告警每天只发一次。")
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
                if result.needsNotice {
                    Pill(text: "有新提醒", color: Theme.gold)
                }
            }
            if result.skipped {
                Text(result.reason).font(.footnote).foregroundStyle(.secondary)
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
                            Pill(text: alertKind(alert.kind), color: alertColor(alert.kind))
                            if let riskClass = alert.riskClass, !riskClass.isEmpty {
                                Pill(text: alert.t0 == true ? "T+0" : "T+1", color: alert.t0 == true ? Theme.accent : .secondary)
                            }
                            Text("\(alert.name) \(alert.symbol)")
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

    private func alertKind(_ kind: String) -> String {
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
        default: return kind
        }
    }

    private func alertColor(_ kind: String) -> Color {
        switch kind {
        case "stop", "limit_down_stop", "sell_stop": return Theme.down
        case "target": return Theme.up
        case "near_stop", "buy_gap", "buy_limit_up", "sell_limit_down", "t0_profit_trail": return Theme.gold
        default: return Theme.accent
        }
    }
}
