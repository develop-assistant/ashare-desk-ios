import SwiftUI
import UIKit

struct BookView: View {
    @EnvironmentObject private var model: AppModel
    @State private var showRecord = false
    @State private var stopPosition: Position?
    @State private var targetPosition: Position?
    @State private var editPosition: Position?
    @State private var pendingToCancel: PendingOrder?
    @State private var showUndo = false
    @State private var showCorporateAction = false

    private var positions: [Position] { model.state?.positions ?? [] }
    private var pending: [PendingOrder] { model.state?.pending ?? [] }
    private var trades: [Trade] { model.state?.trades ?? [] }
    private var actions: [CorporateAction] { model.state?.corporateActions ?? [] }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    summary
                    positionSection
                    corporateActionSection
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
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button {
                            showCorporateAction = true
                        } label: {
                            Label("录入公司行为", systemImage: "building.columns")
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                    .accessibilityLabel("更多操作")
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
            .sheet(isPresented: $showCorporateAction) {
                CorporateActionSheet(positions: positions)
                    .environmentObject(model)
            }
            .sheet(item: $stopPosition) { position in
                StopEditSheet(position: position)
                    .environmentObject(model)
            }
            .sheet(item: $targetPosition) { position in
                TargetAdviceSheet(position: position)
                    .environmentObject(model)
            }
            .sheet(item: $editPosition) { position in
                PositionEditSheet(position: position)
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
                                 targetAdvice: { targetPosition = position },
                                 editStop: { stopPosition = position },
                                 edit: { editPosition = position })
                    if position.id != positions.last?.id { Divider() }
                }
            }
        }
    }

    private var corporateActionSection: some View {
        SectionCard(title: "公司行为", subtitle: actions.isEmpty ? "未录入" : "最近 \(min(actions.count, 5)) 条") {
            if actions.isEmpty {
                Text("现金分红、送股/转增、配股在这里录入。分红按税前金额记账，股息税在卖出时按持有期补扣。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                ForEach(actions.prefix(5)) { action in
                    CorporateActionRow(action: action)
                    if action.id != actions.prefix(5).last?.id { Divider() }
                }
                Text("录入后请刷新一次行情；除权日价格由行情源给出，不在这里重复调整现价。")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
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
            if let undo = model.state?.undo, undo.available {
                Button(role: .destructive) {
                    showUndo = true
                } label: {
                    Label("撤销上一笔：\(undo.label)", systemImage: "arrow.uturn.backward")
                        .font(.footnote)
                }
                .confirmationDialog("撤销最近一次操作？",
                                    isPresented: $showUndo,
                                    titleVisibility: .visible) {
                    Button("确认撤销", role: .destructive) { model.undoLast() }
                    Button("取消", role: .cancel) {}
                } message: {
                    Text("会把账本恢复到那笔成交或持仓修正之前。之后做的其他改动也会一起回退。")
                }
            }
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
    let targetAdvice: () -> Void
    let editStop: () -> Void
    let edit: () -> Void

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
            HStack(spacing: 5) {
                Image(systemName: "clock")
                Text(position.quoteLabel)
                if !position.quoteIsToday && position.lastPrice > 0 {
                    Text("· 非今日")
                }
            }
            .font(.caption2)
            .foregroundStyle(position.quoteIsToday ? Color.secondary : Theme.gold)
            if position.stop > 0 && position.effectivePrice > 0 {
                ProgressView(value: min(max(position.effectivePrice / position.stop - 1, 0), 1))
                    .tint(position.effectivePrice <= position.stop ? Theme.down : Theme.accent)
            }
            HStack {
                Button("止损建议", action: advice)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Button("止盈建议", action: targetAdvice)
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                Button("上移止损", action: editStop)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Spacer()
                if position.halfTaken {
                    Pill(text: "已减半", color: Theme.gold)
                }
                Menu {
                    Button {
                        edit()
                    } label: {
                        Label("修正持仓", systemImage: "square.and.pencil")
                    }
                } label: {
                    Image(systemName: "ellipsis.circle")
                        .font(.body)
                }
                .accessibilityLabel("更多操作")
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

private struct CorporateActionRow: View {
    let action: CorporateAction

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Pill(text: action.kindLabel, color: action.kind == "cash_dividend" ? Theme.gold : Theme.accent)
                Text(action.name).font(.subheadline.weight(.medium))
                Text(action.symbol).font(.caption2.monospaced()).foregroundStyle(.secondary)
                Spacer()
                Text(action.date).font(.caption2).foregroundStyle(.tertiary)
            }
            Text(action.summary)
                .font(.caption)
                .foregroundStyle(.secondary)
            if action.stopBefore > 0 || action.stopAfter > 0 {
                Text("止损 \(Fmt.price(action.stopBefore)) → \(Fmt.price(action.stopAfter))，目标 \(Fmt.price(action.targetBefore)) → \(Fmt.price(action.targetAfter))")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 3)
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
                if let tax = trade.tax, tax > 0 {
                    Text("股息税 \(Fmt.money2(tax))")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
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
                    Text("默认只接受与历史计划一致、且仓位和现金都合规的成交。跟信号卡或旧计划操作时，可在末尾加「策略 趋势突破」；已记成手工的可用「归因 名称 策略」纠正。强制记账会留下记录，但不会绕过止损。")
                }
                Section("示例") {
                    ForEach([
                        "买了 002236 100股 12.34 止损 11.80",
                        "买了 002236 100股 12.34 止损 11.80 策略 回踩均线",
                        "卖了 002236 100股 13.20",
                        "归因 002236 回踩均线"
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

struct PositionEditSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let position: Position

    @State private var qty = ""
    @State private var avgCost = ""
    @State private var entryPrice = ""
    @State private var stop = ""
    @State private var target = ""

    var body: some View {
        NavigationStack {
            Form {
                Section("持仓") {
                    LabeledContent("股票", value: "\(position.name) \(position.symbol)")
                    row("股数", text: $qty, keyboard: .numberPad)
                    row("成本", text: $avgCost)
                    row("入场价", text: $entryPrice)
                    row("止损", text: $stop)
                    row("目标", text: $target)
                }
                Section {
                    Text("只修正账本字段，不会自动改可用资金。改完请到设置里校准现金。股数填 0 会删除这只持仓。")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
            .navigationTitle("修正持仓")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        model.updatePosition(
                            symbol: position.symbol,
                            qty: Int(qty) ?? position.qty,
                            avgCost: Double(avgCost) ?? position.avgCost,
                            entryPrice: Double(entryPrice) ?? position.entryPrice,
                            stop: Double(stop) ?? position.stop,
                            target: Double(target) ?? position.target
                        )
                        dismiss()
                    }
                }
            }
            .onAppear {
                qty = "\(position.qty)"
                avgCost = String(format: "%.2f", position.avgCost)
                entryPrice = String(format: "%.2f", position.entryPrice)
                stop = String(format: "%.2f", position.stop)
                target = String(format: "%.2f", position.target)
            }
        }
    }

    private func row(_ label: String, text: Binding<String>,
                     keyboard: UIKeyboardType = .decimalPad) -> some View {
        HStack {
            Text(label)
            Spacer()
            TextField("", text: text)
                .keyboardType(keyboard)
                .multilineTextAlignment(.trailing)
                .monospacedDigit()
        }
    }
}

struct TargetAdviceSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let position: Position

    @State private var payload: TargetAdvicePayload?
    @State private var errorText: String?
    @State private var loading = true

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 14) {
                    if loading {
                        ProgressView("计算止盈建议…")
                            .padding(.top, 48)
                    } else if let errorText {
                        EmptyHint(icon: "exclamationmark.triangle",
                                  title: "无法生成建议",
                                  message: errorText)
                    } else if let payload {
                        content(payload.advice)
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("止盈建议")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成") { dismiss() }
                }
            }
            .task { load() }
        }
    }

    private func load() {
        loading = true
        errorText = nil
        model.loadTargetAdvice(query: position.symbol) { result in
            loading = false
            switch result {
            case .success(let value):
                payload = value
            case .failure(let error):
                errorText = error.localizedDescription
            }
        }
    }

    @ViewBuilder
    private func content(_ advice: TargetAdvice) -> some View {
        SectionCard(title: "\(advice.name) \(advice.symbol)", subtitle: advice.asof) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(Fmt.price(advice.primary))
                    .font(.system(size: 34, weight: .bold, design: .rounded))
                    .foregroundStyle(Theme.accent)
                Text("区间 \(Fmt.price(advice.low))–\(Fmt.price(advice.high))")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Spacer()
                Text(Fmt.signedPct(advice.upsidePct))
                    .font(.headline.monospacedDigit())
                    .foregroundStyle(Theme.up)
            }
            HStack(spacing: 8) {
                MetricTile(label: "现价", value: Fmt.price(advice.price))
                MetricTile(label: "成本", value: Fmt.price(advice.entry))
                MetricTile(label: "止损", value: Fmt.price(advice.stop))
                MetricTile(label: "盈亏比", value: String(format: "%.2fR", advice.rMultiple))
            }
        }

        SectionCard(title: "止盈阶梯", subtitle: "\(advice.tranches?.count ?? 0) 档") {
            if let tranches = advice.tranches, !tranches.isEmpty {
                ForEach(tranches) { tranche in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 8) {
                            Pill(text: tranche.label, color: trancheColor(tranche.label))
                            Text(Fmt.price(tranche.price))
                                .font(.headline.monospacedDigit())
                            Text("\(Int((tranche.pct * 100).rounded()))% · \(tranche.qty)股")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Spacer()
                            Text(String(format: "%+.2fR", tranche.rMultiple))
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(Fmt.pnlColor(tranche.rMultiple))
                        }
                        Text(tranche.basis)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                        if tranche.low < tranche.high {
                            Text("区间 \(Fmt.price(tranche.low))–\(Fmt.price(tranche.high))")
                                .font(.caption2)
                                .foregroundStyle(.tertiary)
                        }
                    }
                    if tranche.id != tranches.last?.id { Divider() }
                }
            } else {
                Text("暂时没有可执行的分档。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if !advice.trancheNote.isEmpty {
                Text(advice.trancheNote)
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
        }

        if !advice.reason.isEmpty {
            SectionCard(title: "依据") {
                Text(advice.reason)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }

        if !advice.warning.isEmpty {
            SectionCard(title: "风险提示") {
                Text(advice.warning)
                    .font(.footnote)
                    .foregroundStyle(Theme.gold)
            }
        }

        Text("只读建议，不自动改账本，也不构成投资建议。")
            .font(.caption2)
            .foregroundStyle(.tertiary)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func trancheColor(_ label: String) -> Color {
        switch label {
        case "T1": return Theme.gold
        case "T2": return Theme.accent
        case "目标": return Theme.accent
        default: return Theme.down
        }
    }
}
