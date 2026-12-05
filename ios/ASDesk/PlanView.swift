import SwiftUI

struct PlanView: View {
    @EnvironmentObject private var model: AppModel
    @State private var showCardSheet = false
    @State private var cardQuery = ""
    @State private var showBacktest = false
    @State private var showIntraday = false
    @State private var showPortfolio = false

    private var plan: Plan? { model.state?.plan }
    private var status: StatusSnapshot? { model.state?.status }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    statusHeader
                    scanBar
                    if let plan {
                        planHeader(plan)
                        orderSection(title: "先卖", orders: plan.exits ?? [], empty: "没有卖出计划。")
                        orderSection(title: "再买", orders: plan.entries ?? [], empty: "没有符合条件的买点，空仓是允许的结果。")
                        if let advice = plan.holdingsAdvice, !advice.isEmpty {
                            adviceSection(advice)
                        }
                        if let portfolio = plan.portfolio {
                            portfolioSection(portfolio)
                        }
                        if let notes = plan.notes, !notes.isEmpty {
                            bulletSection(title: "备注", items: notes, color: .secondary)
                        }
                        if let blocked = plan.blocked, !blocked.isEmpty {
                            blockedSection(blocked)
                        }
                        if !plan.aiNote.isEmpty {
                            SectionCard(title: "可选模型解释", subtitle: "不参与交易决策") {
                                Text(plan.aiNote)
                                    .font(.footnote)
                                    .foregroundStyle(.secondary)
                                    .textSelection(.enabled)
                            }
                        }
                        rawPlan
                    } else {
                        EmptyHint(icon: "doc.text.magnifyingglass",
                                  title: "还没有计划",
                                  message: "点上面的“生成计划”。扫描会拉取自选池日线，先算风险，再给下一交易日条件单。")
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("计划")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button { cardQuery = ""; showCardSheet = true } label: {
                            Label("信号卡", systemImage: "rectangle.and.text.magnifyingglass")
                        }
                        Button { showPortfolio = true } label: {
                            Label("组合风险仪表盘", systemImage: "shield.lefthalf.filled")
                        }
                        Button { showIntraday = true } label: {
                            Label("盘中风控", systemImage: "bell.badge")
                        }
                        Button { showBacktest = true } label: {
                            Label("历史回测", systemImage: "chart.xyaxis.line")
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                }
            }
            .sheet(isPresented: $showCardSheet) {
                CardSearchSheet(initialQuery: cardQuery)
                    .environmentObject(model)
            }
            .sheet(isPresented: $showBacktest) {
                BacktestView()
                    .environmentObject(model)
            }
            .sheet(isPresented: $showIntraday) {
                IntradayView()
                    .environmentObject(model)
            }
            .sheet(isPresented: $showPortfolio) {
                PortfolioDashboardView()
                    .environmentObject(model)
            }
        }
    }

    private var statusHeader: some View {
        VStack(spacing: 12) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("总权益").font(.caption).foregroundStyle(.secondary)
                    Text(Fmt.money(status?.equity ?? model.state?.account.cash))
                        .font(.system(size: 30, weight: .bold, design: .rounded))
                }
                Spacer()
                if let drawdown = status?.drawdown {
                    VStack(alignment: .trailing, spacing: 2) {
                        Text("回撤").font(.caption).foregroundStyle(.secondary)
                        Text(Fmt.pct(drawdown))
                            .font(.headline)
                            .foregroundStyle(drawdown < -0.08 ? Theme.down : .secondary)
                    }
                }
            }
            LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
                MetricTile(label: "现金", value: Fmt.money(status?.cash ?? model.state?.account.cash))
                MetricTile(label: "持仓市值", value: Fmt.money(status?.gross))
                MetricTile(label: "累计盈亏", value: Fmt.signedMoney(status?.totalPnl),
                           tint: Fmt.pnlColor(status?.totalPnl))
                MetricTile(label: "累计收益率", value: Fmt.signedPct(status?.totalPnlPct),
                           tint: Fmt.pnlColor(status?.totalPnlPct))
                MetricTile(label: "持仓只数", value: "\(status?.positions?.count ?? model.state?.positions?.count ?? 0) / \(model.state?.settings.maxPositions ?? 0)")
                MetricTile(label: "待成交", value: "\(status?.pending?.count ?? model.state?.pending?.count ?? 0) 笔")
            }
            if let warnings = status?.warnings, !warnings.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(warnings, id: \.self) { warning in
                        Label(warning, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption)
                            .foregroundStyle(Theme.gold)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private var scanBar: some View {
        HStack(spacing: 10) {
            Button {
                model.scan()
            } label: {
                Label("生成计划", systemImage: "bolt.fill")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)

            Button {
                model.refreshQuotes()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .frame(width: 22, height: 22)
            }
            .buttonStyle(.bordered)
            .controlSize(.large)
            .accessibilityLabel("刷新实时行情")
        }
    }

    private func planHeader(_ plan: Plan) -> some View {
        SectionCard(title: "下一交易日", subtitle: plan.asof.isEmpty ? "—" : plan.asof) {
            Text(plan.marketText.isEmpty ? "大盘状态未记录" : plan.marketText)
                .font(.subheadline)
            HStack(spacing: 8) {
                Pill(text: plan.allowNew ? "允许新开仓" : "停止新开仓",
                     color: plan.allowNew ? Theme.up : .secondary)
                Pill(text: "风险系数 \(String(format: "%.2f", plan.riskScale))", color: Theme.accent)
                Pill(text: "\(plan.entries?.count ?? 0) 买 / \(plan.exits?.count ?? 0) 卖", color: Theme.gold)
            }
            HStack {
                Text("权益 \(Fmt.money(plan.equity))")
                Spacer()
                Text("现金 \(Fmt.money(plan.cash))")
                Spacer()
                Text("回撤 \(Fmt.pct(plan.drawdown))")
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            Text("生成于 \(plan.generatedAt)")
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
    }

    private func orderSection(title: String, orders: [Order], empty: String) -> some View {
        SectionCard(title: title, subtitle: "\(orders.count) 笔") {
            if orders.isEmpty {
                Text(empty).font(.footnote).foregroundStyle(.secondary)
            } else {
                ForEach(Array(orders.enumerated()), id: \.offset) { _, order in
                    OrderRow(order: order)
                    if order.id != orders.last?.id {
                        Divider()
                    }
                }
            }
        }
    }

    private func adviceSection(_ advice: [StopAdvice]) -> some View {
        SectionCard(title: "持仓止损建议") {
            ForEach(Array(advice.enumerated()), id: \.offset) { _, item in
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text("\(item.name) \(item.symbol)").font(.subheadline.weight(.semibold))
                        Spacer()
                        Text("建议 \(Fmt.price(item.suggested))")
                            .font(.subheadline)
                            .foregroundStyle(Theme.accent)
                    }
                    Text("现价 \(Fmt.price(item.price)) · 技术位 \(Fmt.price(item.technical)) · 距离 \(Fmt.pct(item.distancePct))")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Text(item.reason).font(.caption).foregroundStyle(.secondary)
                }
                .padding(.vertical, 3)
            }
        }
    }

    private func portfolioSection(_ risk: PortfolioRisk) -> some View {
        SectionCard(title: "组合风险") {
            HStack {
                MetricTile(label: "总仓位", value: Fmt.pct(risk.grossPct))
                MetricTile(label: "Beta", value: Fmt.number(risk.beta, digits: 2))
                MetricTile(label: "相关性", value: Fmt.number(risk.corrAvg, digits: 2))
            }
            HStack {
                MetricTile(label: "名义止损", value: Fmt.pct(risk.nominalPct))
                MetricTile(label: "跌停情景", value: Fmt.pct(risk.actualPct))
                MetricTile(label: "跳空情景", value: Fmt.pct(risk.gapPct))
            }
            if let used = risk.riskUsedPct {
                HStack {
                    Text("风险预算已用 \(Fmt.pct(used)) · \(Fmt.money(risk.nominalRisk)) / \(Fmt.money(risk.riskBudget))")
                        .font(.caption)
                        .foregroundStyle(used > 100 ? Theme.gold : .secondary)
                    Spacer()
                    Text("最大单票 \(Fmt.pct(risk.topWeightPct))")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
            if let sleeves = risk.sleeves, !sleeves.isEmpty {
                HStack(spacing: 10) {
                    ForEach(sleeves) { row in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(row.name).font(.caption2).foregroundStyle(.secondary)
                            Text("\(Fmt.pct(row.pct)) / \(Fmt.pct(row.limitPct))")
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(row.pct > row.limitPct + 0.1 ? Theme.gold : .primary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            if let clusters = risk.clusters, !clusters.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("高相关簇").font(.caption).foregroundStyle(.secondary)
                    ForEach(clusters.prefix(3)) { row in
                        HStack {
                            Text(row.names.joined(separator: "/")).font(.caption2)
                            Spacer()
                            Text("\(Fmt.pct(row.pct)) / \(Fmt.pct(row.limitPct))")
                                .font(.caption2.monospacedDigit())
                                .foregroundStyle(row.pct > row.limitPct + 0.1 ? Theme.gold : .secondary)
                        }
                    }
                }
            }
            if let positions = risk.positions, !positions.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("单票风险贡献").font(.caption).foregroundStyle(.secondary)
                    ForEach(positions.prefix(4)) { row in
                        HStack {
                            Text("\(row.name) \(row.symbol)").font(.caption2)
                            Text(row.kind).font(.caption2).foregroundStyle(.tertiary)
                            Spacer()
                            Text("\(Fmt.pct(row.weightPct)) · \(Fmt.pct(row.riskSharePct))")
                                .font(.caption2.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }
            if let sectors = risk.sectors, !sectors.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(sectors.prefix(5)) { row in
                        HStack {
                            Text(row.sector).font(.caption)
                            Spacer()
                            Text(Fmt.pct(row.pct)).font(.caption.monospacedDigit())
                                .foregroundStyle(row.pct > 0.3 ? Theme.gold : .secondary)
                        }
                    }
                }
            }
            if let warnings = risk.warnings, !warnings.isEmpty {
                ForEach(warnings, id: \.self) { item in
                    Label(item, systemImage: "exclamationmark.triangle")
                        .font(.caption)
                        .foregroundStyle(Theme.gold)
                }
            }
        }
    }

    private func bulletSection(title: String, items: [String], color: Color) -> some View {
        SectionCard(title: title) {
            ForEach(items, id: \.self) { item in
                Text("• \(item)")
                    .font(.caption)
                    .foregroundStyle(color)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func blockedSection(_ blocked: [String]) -> some View {
        SectionCard(title: "被纪律拦下的候选", subtitle: "\(blocked.count) 条") {
            DisclosureGroup {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(blocked, id: \.self) { item in
                        Text("• \(item)")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(.top, 8)
            } label: {
                Text(blocked.first ?? "")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
        }
    }

    private var rawPlan: some View {
        DisclosureGroup {
            Text(model.state?.planText ?? "")
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整计划原文", systemImage: "text.alignleft")
                .font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}

struct OrderRow: View {
    let order: Order

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 8) {
                Pill(text: Fmt.sideLabel(order.side),
                     color: order.side.uppercased() == "BUY" ? Theme.up : Theme.down)
                Text(order.name).font(.subheadline.weight(.semibold))
                Text(order.symbol).font(.caption.monospaced()).foregroundStyle(.secondary)
                Spacer()
                if order.ev > 0 {
                    Text("赢面 \(String(format: "%.1f", order.ev))").font(.caption).foregroundStyle(Theme.accent)
                }
            }
            HStack(spacing: 12) {
                metric("股数", "\(order.qty)")
                metric("参考", Fmt.price(order.refPrice))
                metric("止损", Fmt.price(order.stop))
                metric("目标", Fmt.price(order.target))
                metric("R", String(format: "%.1f", order.rMultiple))
            }
            Text(order.reason)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(3)
            if !order.riskNote.isEmpty {
                Label(order.riskNote, systemImage: "snowflake")
                    .font(.caption2)
                    .foregroundStyle(Theme.gold)
            }
        }
        .padding(.vertical, 4)
    }

    private func metric(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.caption.monospacedDigit())
        }
    }
}
