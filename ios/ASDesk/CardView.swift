import SwiftUI

struct CardSearchSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let initialQuery: String

    @State private var query = ""

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    HStack {
                        TextField("代码或名称，例如 002236", text: $query)
                            .textFieldStyle(.roundedBorder)
                            .submitLabel(.search)
                            .onSubmit(search)
                        Button("查询", action: search)
                            .buttonStyle(.borderedProminent)
                    }
                    if let card = model.card {
                        CardDetail(card: card)
                    } else {
                        EmptyHint(icon: "rectangle.and.text.magnifyingglass",
                                  title: "单票体检",
                                  message: "输入自选池或持仓中的代码，查看行情事实、信号、风险、事件和纪律结论。只读。")
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("信号卡")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
            }
            .onAppear {
                query = initialQuery
                model.card = nil
                if !initialQuery.isEmpty { search() }
            }
        }
    }

    private func search() {
        let clean = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        model.card = nil
        model.loadCard(query: clean)
    }
}

private struct CardDetail: View {
    let card: SignalCard

    var body: some View {
        VStack(spacing: 16) {
            header
            facts
            if let signal = card.signal { signalBlock(signal) }
            if let entry = card.entry { orderBlock("计划买点", order: entry) }
            if let exit = card.exit { orderBlock("计划卖点", order: exit) }
            if let position = card.position { positionBlock(position) }
            if let market = card.market { marketBlock(market) }
            if let blocked = card.blocked, !blocked.isEmpty { blockedBlock(blocked) }
            if let events = card.events, !events.isEmpty { eventsBlock(events) }
            rawText
        }
    }

    private var header: some View {
        SectionCard(title: card.name, subtitle: card.symbol) {
            HStack(spacing: 6) {
                Pill(text: card.sector.isEmpty ? "板块未填" : card.sector, color: Theme.gold)
                Pill(text: card.t0 == true ? "T+0" : "T+1", color: card.t0 == true ? Theme.accent : .secondary)
                if !card.planStatus.isEmpty {
                    Pill(text: card.planStatus, color: Theme.accent)
                }
                Spacer(minLength: 4)
                Text(Fmt.price(card.facts.close))
                    .font(.title3.monospacedDigit().weight(.semibold))
            }
            Text(card.conclusion)
                .font(.subheadline)
                .foregroundStyle(.primary)
            if !card.eventNote.isEmpty {
                Text(card.eventNote).font(.caption).foregroundStyle(Theme.gold)
            }
        }
    }

    private var facts: some View {
        SectionCard(title: "行情事实", subtitle: card.facts.barDate) {
            LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
                MetricTile(label: "20日", value: Fmt.signedPct(card.facts.pct20))
                MetricTile(label: "60日", value: Fmt.signedPct(card.facts.pct60))
                MetricTile(label: "量比", value: Fmt.number(card.facts.volumeRatio, digits: 2))
                MetricTile(label: "RSI", value: Fmt.number(card.facts.rsi, digits: 1))
                MetricTile(label: "ATR%", value: Fmt.pct(card.facts.atrPct))
                MetricTile(label: "MA20", value: Fmt.price(card.facts.ma20))
            }
            if let quality = card.facts.quality {
                if quality.missing == true || quality.suspended == true || quality.anomaly == true {
                    Label("行情质量异常，禁止开新仓", systemImage: "exclamationmark.triangle.fill")
                        .font(.caption)
                        .foregroundStyle(Theme.gold)
                }
                if let notes = quality.notes, !notes.isEmpty {
                    Text(notes.joined(separator: "；"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    private func signalBlock(_ signal: Signal) -> some View {
        SectionCard(title: "信号", subtitle: engineStrategyName(signal.strategy)) {
            HStack {
                Pill(text: signal.stage, color: Theme.up)
                Text("评分 \(String(format: "%.0f", signal.score))")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Spacer()
                Text("\(Fmt.price(signal.price)) → \(Fmt.price(signal.target))")
                    .font(.caption.monospacedDigit())
            }
            Text(signal.reason).font(.footnote).foregroundStyle(.secondary)
            HStack {
                metric("参考", Fmt.price(signal.price))
                metric("止损", Fmt.price(signal.stop))
                metric("目标", Fmt.price(signal.target))
                metric("R", String(format: "%.1f", rMultiple(signal)))
            }
        }
    }

    private func orderBlock(_ title: String, order: Order) -> some View {
        SectionCard(title: title) {
            OrderRow(order: order)
        }
    }

    private func positionBlock(_ position: Position) -> some View {
        SectionCard(title: "当前持仓") {
            HStack {
                metric("股数", "\(position.qty)")
                metric("成本", Fmt.price(position.avgCost))
                metric("现价", Fmt.price(position.effectivePrice))
                metric("浮盈", Fmt.signedPct(position.pnlPct))
                metric("止损", Fmt.price(position.stop))
            }
        }
    }

    private func marketBlock(_ market: MarketState) -> some View {
        SectionCard(title: "大盘") {
            HStack {
                Pill(text: market.trend ?? "—", color: (market.allowNew ?? false) ? Theme.up : .secondary)
                Text("风险系数 \(Fmt.number(market.scale, digits: 2))")
                    .font(.caption)
                Spacer()
                Text(market.allowNew == true ? "允许开新仓" : "停止新开仓")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if let reason = market.reason, !reason.isEmpty {
                Text(reason).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private func blockedBlock(_ blocked: [String]) -> some View {
        SectionCard(title: "纪律拦截") {
            ForEach(blocked, id: \.self) { item in
                Text("• \(item)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func eventsBlock(_ events: [EventRisk]) -> some View {
        SectionCard(title: "事件风险") {
            ForEach(events) { event in
                VStack(alignment: .leading, spacing: 3) {
                    HStack {
                        Pill(text: event.kind, color: Theme.gold)
                        Text(event.title).font(.caption).lineLimit(2)
                        Spacer()
                        Text(event.date).font(.caption2).foregroundStyle(.secondary)
                    }
                    Text(event.severity).font(.caption2).foregroundStyle(.secondary)
                }
                .padding(.vertical, 2)
            }
        }
    }

    private var rawText: some View {
        DisclosureGroup {
            Text(card.text)
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整信号卡", systemImage: "text.alignleft").font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }

    private func metric(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.caption.monospacedDigit())
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func rMultiple(_ signal: Signal) -> Double {
        let risk = signal.price - signal.stop
        guard risk > 0 else { return 0 }
        return (signal.target - signal.price) / risk
    }

    private func engineStrategyName(_ key: String) -> String {
        switch key {
        case "trend": return "趋势突破"
        case "swing": return "回踩均线"
        case "wash": return "洗盘确认"
        case "panic": return "情绪修复"
        case "range": return "区间低吸"
        case "manual": return "手工记账"
        default: return key
        }
    }
}
