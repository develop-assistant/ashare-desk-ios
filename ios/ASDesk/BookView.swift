import SwiftUI

struct BookView: View {
    @EnvironmentObject private var model: AppModel
    @State private var showRecord = false
    @State private var stopPosition: Position?
    @State private var pendingToCancel: PendingOrder?

    private var positions: [Position] { model.state?.positions ?? [] }
    private var pending: [PendingOrder] { model.state?.pending ?? [] }
    private var trades: [Trade] { model.state?.trades ?? [] }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    summary
                    positionSection
                    pendingSection
                    tradeSection
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("持仓")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showRecord = true } label: {
                        Image(systemName: "square.and.pencil")
                    }
                    .accessibilityLabel("记录成交")
                }
                ToolbarItem(placement: .topBarLeading) {
                    Button { model.refreshQuotes() } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                }
            }
            .sheet(isPresented: $showRecord) {
                RecordTradeView()
                    .environmentObject(model)
            }
            .sheet(item: $stopPosition) { position in
                StopEditSheet(position: position)
                    .environmentObject(model)
            }
            .confirmationDialog("撤销本地挂单？",
                                isPresented: Binding(get: { pendingToCancel != nil },
                                                     set: { if !$0 { pendingToCancel = nil } }),
                                titleVisibility: .visible) {
                if let order = pendingToCancel {
                    Button("撤销 #\(order.id) \(order.name) \(order.qty)股", role: .destructive) {
                        model.cancelPending(query: "#\(order.id)")
                        pendingToCancel = nil
                    }
                }
                Button("取消", role: .cancel) { pendingToCancel = nil }
            } message: {
                Text("只撤销 App 里的模拟挂单，不会影响券商真实委托。")
            }
        }
    }

    private var summary: some View {
        HStack(spacing: 8) {
            MetricTile(label: "现金", value: Fmt.money(model.state?.account.cash))
            MetricTile(label: "市值", value: Fmt.money(model.state?.status.gross))
            MetricTile(label: "浮盈", value: Fmt.signedPct(portfolioPnL),
                       tint: Fmt.pnlColor(portfolioPnL))
        }
    }

    private var portfolioPnL: Double {
        let cost = positions.reduce(0) { $0 + $1.avgCost * Double($1.qty) }
        let value = positions.reduce(0) { $0 + $1.marketValue }
        return cost > 0 ? value / cost - 1 : 0
    }

    private var positionSection: some View {
        SectionCard(title: "当前持仓", subtitle: "\(positions.count) 只") {
            if positions.isEmpty {
                Text("空仓。空仓也是策略的一部分，不为了交易而交易。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                ForEach(positions) { position in
                    PositionCard(position: position,
                                 advice: { model.advice(query: position.symbol) },
                                 editStop: { stopPosition = position })
                    if position.id != positions.last?.id { Divider() }
                }
            }
        }
    }

    private var pendingSection: some View {
        SectionCard(title: "待成交模拟挂单", subtitle: "\(pending.count) 笔") {
            if pending.isEmpty {
                Text("没有挂单。计划生成后会自动写入下一交易日的条件单。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                Text("这是 App 内的模拟挂单，不自动发到券商。先卖后买。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                ForEach(pending) { order in
                    PendingRow(order: order) { pendingToCancel = order }
                    if order.id != pending.last?.id { Divider() }
                }
            }
        }
    }

    private var tradeSection: some View {
        SectionCard(title: "最近成交", subtitle: "\(trades.count) 条") {
            if trades.isEmpty {
                Text("还没有成交记录。用右上角按钮把真实成交记进来，复盘才有意义。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                ForEach(trades.prefix(20)) { trade in
                    TradeRow(trade: trade)
                    if trade.id != trades.prefix(20).last?.id { Divider() }
                }
            }
        }
    }
}

private struct PositionCard: View {
    let position: Position
    let advice: () -> Void
    let editStop: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            HStack {
                Text(position.name).font(.subheadline.weight(.semibold))
                Text(position.symbol).font(.caption.monospaced()).foregroundStyle(.secondary)
                Spacer()
                Text(Fmt.signedPct(position.pnlPct))
                    .font(.headline.monospacedDigit())
                    .foregroundStyle(Fmt.pnlColor(position.pnlPct))
            }
            HStack(spacing: 12) {
                value("股数", "\(position.qty)")
                value("成本", Fmt.price(position.avgCost))
                value("现价", Fmt.price(position.effectivePrice))
                value("市值", Fmt.money(position.marketValue))
            }
            HStack(spacing: 12) {
                value("止损", Fmt.price(position.stop))
                value("目标", Fmt.price(position.target))
                value("策略", engineStrategy(position.strategy))
                value("持有", "\(daysHeld) 天")
            }
            if position.stop > 0 && position.effectivePrice > 0 {
                ProgressView(value: min(max(position.effectivePrice / position.stop - 1, 0), 1))
                    .tint(position.effectivePrice <= position.stop ? Theme.down : Theme.accent)
            }
            HStack {
                Button("止损建议", action: advice)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Button("上移止损", action: editStop)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Spacer()
                if position.halfTaken {
                    Pill(text: "已减半", color: Theme.gold)
                }
            }
        }
        .padding(.vertical, 5)
    }

    private func value(_ label: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(text).font(.caption.monospacedDigit())
        }
    }

    private var daysHeld: Int {
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"
        guard let date = formatter.date(from: position.openedOn) else { return 0 }
        return max(0, Calendar.current.dateComponents([.day], from: date, to: Date()).day ?? 0)
    }
}

private func engineStrategy(_ key: String) -> String {
    switch key {
    case "trend": return "趋势"
    case "swing": return "回踩"
    case "wash": return "洗盘"
    case "panic": return "修复"
    case "range": return "低吸"
    case "manual": return "手工"
    default: return key.isEmpty ? "—" : key
    }
}

private struct PendingRow: View {
    let order: PendingOrder
    let cancel: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Pill(text: order.isBuy ? "买" : "卖", color: order.isBuy ? Theme.up : Theme.down)
                Text(order.name).font(.subheadline.weight(.semibold))
                Text(order.symbol).font(.caption.monospaced()).foregroundStyle(.secondary)
                Spacer()
                Button("撤单", role: .destructive, action: cancel)
                    .font(.caption)
            }
            HStack(spacing: 12) {
                small("股数", "\(order.qty)")
                small("参考", Fmt.price(order.refPrice))
                small("止损", Fmt.price(order.stop))
                small("目标", Fmt.price(order.target))
                small("计划日", order.planAsof.isEmpty ? "—" : order.planAsof)
            }
        }
        .padding(.vertical, 4)
    }

    private func small(_ label: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(text).font(.caption.monospacedDigit())
        }
    }
}

private struct TradeRow: View {
    let trade: Trade

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(trade.side.uppercased() == "BUY" ? "买" : "卖")
                        .font(.caption2.weight(.bold))
                        .foregroundStyle(trade.side.uppercased() == "BUY" ? Theme.up : Theme.down)
                    Text(trade.name).font(.subheadline.weight(.medium))
                    Text(trade.symbol).font(.caption2.monospaced()).foregroundStyle(.secondary)
                }
                Text("\(trade.qty)股 @ \(Fmt.price(trade.price)) · 费用 \(Fmt.money2(trade.fee))")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if !trade.note.isEmpty {
                    Text(trade.note).font(.caption2).foregroundStyle(.tertiary).lineLimit(2)
                }
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 3) {
                if let pnl = trade.pnl {
                    Text(Fmt.money2(pnl)).font(.caption.monospacedDigit()).foregroundStyle(Fmt.pnlColor(pnl))
                }
                Text(trade.ts).font(.caption2).foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 3)
    }
}

struct RecordTradeView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var force = false

    var body: some View {
        NavigationStack {
            Form {
                Section("自然语言成交") {
                    TextEditor(text: $text)
                        .frame(minHeight: 120)
                        .font(.body.monospaced())
                }
                Section {
                    Toggle("跳过计划校验", isOn: $force)
                } footer: {
                    Text("默认只接受与最新计划一致、且仓位和现金都合规的成交。强制记账会留下记录，但不会绕过止损。")
                }
                Section("示例") {
                    ForEach([
                        "买了 002236 100股 12.34 止损 11.80",
                        "卖了 002236 100股 13.20",
                        "买了 大华股份 100股 12.34 止损 11.80"
                    ], id: \.self) { item in
                        Button {
                            text = item
                        } label: {
                            Text(item).font(.caption.monospaced())
                        }
                    }
                }
            }
            .navigationTitle("记录成交")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("记账") {
                        model.recordTrade(text, force: force)
                        dismiss()
                    }
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }
}

struct StopEditSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let position: Position
    @State private var price = ""

    var body: some View {
        NavigationStack {
            Form {
                Section("持仓") {
                    LabeledContent("股票", value: "\(position.name) \(position.symbol)")
                    LabeledContent("现价", value: Fmt.price(position.effectivePrice))
                    LabeledContent("当前止损", value: Fmt.price(position.stop))
                }
                Section("新止损价") {
                    TextField("例如 12.30", text: $price)
                        .keyboardType(.decimalPad)
                }
                Section {
                    Button("按技术建议价上移") {
                        model.setStop(query: position.symbol, price: 0, auto: true)
                        dismiss()
                    }
                } footer: {
                    Text("止损只允许上移。系统会按 ATR、支撑位和风险预算给出建议，但不会自动修改账本。")
                }
            }
            .navigationTitle("上移止损")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        if let value = Double(price) {
                            model.setStop(query: position.symbol, price: value, auto: false)
                        } else {
                            model.setStop(query: position.symbol, price: 0, auto: true)
                        }
                        dismiss()
                    }
                }
            }
        }
    }
}
