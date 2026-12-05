import SwiftUI

struct PortfolioDashboardView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    private var risk: PortfolioRisk? { model.portfolioDashboard }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    if model.portfolioDashboardLoading && risk == nil {
                        ProgressView("正在计算组合风险…")
                            .padding(24)
                    } else if let risk {
                        overview(risk)
                        budget(risk)
                        sleeves(risk)
                        clusters(risk)
                        positions(risk)
                        sectors(risk)
                        stress(risk)
                        warnings(risk)
                        rawText
                    } else {
                        EmptyHint(icon: "shield.lefthalf.filled",
                                  title: "组合风险仪表盘",
                                  message: "用当前真实持仓计算风险预算、集中度、Beta、相关性和压力测试。只读，不修改账本。")
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("组合风险")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        model.loadPortfolioDashboard(refresh: true)
                    } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                    .disabled(model.portfolioDashboardLoading)
                }
            }
            .onAppear {
                if risk == nil {
                    model.loadPortfolioDashboard(refresh: false)
                }
            }
        }
    }

    private func overview(_ risk: PortfolioRisk) -> some View {
        VStack(spacing: 10) {
            HStack(spacing: 8) {
                MetricTile(label: "权益", value: Fmt.money(risk.equity))
                MetricTile(label: "总仓位", value: Fmt.pct(risk.grossPct))
                MetricTile(label: "现金", value: Fmt.pct(risk.cashPct))
            }
            HStack(spacing: 8) {
                MetricTile(label: "回撤", value: Fmt.pct(risk.drawdown), tint: (risk.drawdown ?? 0) < -0.08 ? Theme.down : .primary)
                MetricTile(label: "Beta", value: Fmt.number(risk.beta, digits: 2))
                MetricTile(label: "平均相关", value: Fmt.number(risk.corrAvg, digits: 2))
            }
            HStack(spacing: 8) {
                MetricTile(label: "最大单票", value: Fmt.pct(risk.topWeightPct))
                MetricTile(label: "有效持仓", value: Fmt.number(risk.effectiveN, digits: 1) + " 只")
                MetricTile(label: "HHI", value: Fmt.number(risk.hhi, digits: 3))
            }
        }
    }

    private func budget(_ risk: PortfolioRisk) -> some View {
        SectionCard(title: "风险预算", subtitle: "按止损价计算的名义风险") {
            let used = risk.riskUsedPct ?? 0
            HStack {
                Text("已用 \(Fmt.money(risk.nominalRisk)) / 预算 \(Fmt.money(risk.riskBudget))")
                    .font(.subheadline)
                Spacer()
                Text(Fmt.pct(risk.nominalPct))
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(used > 100 ? Theme.gold : .secondary)
            }
            ProgressView(value: min(max(used / 100, 0), 1))
                .tint(used > 100 ? Theme.gold : Theme.accent)
            HStack {
                Text("风险预算占权益 \(Fmt.pct(risk.riskBudgetPct))")
                Spacer()
                Text("剩余 \(Fmt.money(risk.riskAvailable))")
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            Text("预算只统计止损到现价的距离，不含跳空和跌停无法成交的额外损失。")
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
    }

    @ViewBuilder
    private func sleeves(_ risk: PortfolioRisk) -> some View {
        let rows = risk.sleeves ?? []
        if !rows.isEmpty {
            SectionCard(title: "策略袖套", subtitle: "股票与 ETF/指数分开") {
                ForEach(rows) { row in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(row.name).font(.subheadline.weight(.semibold))
                            Text("\(row.count) 只").font(.caption2).foregroundStyle(.secondary)
                            Spacer()
                            Text("\(Fmt.pct(row.pct)) / 上限 \(Fmt.pct(row.limitPct))")
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(row.pct > row.limitPct + 0.1 ? Theme.gold : .secondary)
                        }
                        ProgressView(value: min(max(row.pct / max(row.limitPct, 0.01), 0), 1))
                            .tint(row.pct > row.limitPct + 0.1 ? Theme.gold : Theme.accent)
                    }
                    .padding(.vertical, 3)
                }
            }
        }
    }

    @ViewBuilder
    private func clusters(_ risk: PortfolioRisk) -> some View {
        let rows = risk.clusters ?? []
        if !rows.isEmpty {
            SectionCard(title: "高相关簇", subtitle: "\(Int((risk.clusterCorrThreshold ?? 0.75) * 100))% 相关性阈值") {
                ForEach(rows) { row in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(row.names.joined(separator: " / "))
                                .font(.subheadline.weight(.semibold))
                            Spacer()
                            Text("\(Fmt.pct(row.pct)) / 上限 \(Fmt.pct(row.limitPct))")
                                .font(.caption.monospacedDigit())
                                .foregroundStyle(row.pct > row.limitPct + 0.1 ? Theme.gold : .secondary)
                        }
                        Text(row.symbols.joined(separator: " · "))
                            .font(.caption2.monospaced())
                            .foregroundStyle(.secondary)
                        ProgressView(value: min(max(row.pct / max(row.limitPct, 0.01), 0), 1))
                            .tint(row.pct > row.limitPct + 0.1 ? Theme.gold : Theme.accent)
                    }
                    .padding(.vertical, 3)
                }
                Text("相关性只说明同涨同跌，不代表基本面相同；簇上限按 60 日收益率连通分量近似。")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
        }
    }

    @ViewBuilder
    private func positions(_ risk: PortfolioRisk) -> some View {
        let rows = risk.positions ?? []
        if !rows.isEmpty {
            SectionCard(title: "单票风险贡献", subtitle: "\(rows.count) 个标的") {
                ForEach(rows) { row in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(row.name).font(.subheadline.weight(.semibold))
                            Text(row.symbol).font(.caption2.monospaced()).foregroundStyle(.secondary)
                            Pill(text: row.kind, color: row.kind == "持仓" ? Theme.accent : Theme.gold)
                            Spacer()
                            Text("仓位 \(Fmt.pct(row.weightPct))")
                                .font(.caption.monospacedDigit())
                        }
                        HStack(spacing: 12) {
                            miniStat("风险", Fmt.money(row.riskCash))
                            miniStat("占组合", Fmt.pct(row.riskSharePct))
                            miniStat("止损距", Fmt.pct(row.stopDistPct))
                            miniStat("Beta", Fmt.number(row.beta, digits: 2))
                        }
                        if let avg = row.avgAmount, avg > 0 {
                            Text("日均额 \(Fmt.money(avg)) · 持仓占 \(Fmt.pct(row.liquidityPct))")
                                .font(.caption2)
                                .foregroundStyle((row.liquidityPct ?? 0) > (risk.liquidityMaxPct ?? 4) + 0.01 ? Theme.gold : .secondary)
                        }
                        GeometryReader { geo in
                            ZStack(alignment: .leading) {
                                Capsule().fill(Color.secondary.opacity(0.12))
                                Capsule()
                                    .fill(row.riskSharePct > 40 ? Theme.gold : Theme.accent)
                                    .frame(width: geo.size.width * min(max(row.riskSharePct / 100, 0), 1))
                            }
                        }
                        .frame(height: 5)
                    }
                    .padding(.vertical, 5)
                    if row.id != rows.last?.id { Divider() }
                }
            }
        }
    }

    @ViewBuilder
    private func sectors(_ risk: PortfolioRisk) -> some View {
        let rows = risk.sectors ?? []
        if !rows.isEmpty {
            SectionCard(title: "行业暴露") {
                ForEach(rows.prefix(8)) { row in
                    HStack {
                        Text(row.sector).font(.caption)
                        Spacer()
                        Text("\(Fmt.money(row.value)) · \(Fmt.pct(row.pct))")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(row.pct > (risk.maxSectorPct ?? 30) ? Theme.gold : .secondary)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func stress(_ risk: PortfolioRisk) -> some View {
        let rows = risk.stressRows ?? []
        if !rows.isEmpty {
            SectionCard(title: "压力测试", subtitle: "跌停情景 \(Fmt.pct(risk.actualPct))") {
                ForEach(rows) { row in
                    HStack {
                        Text("\(row.name) \(row.symbol)").font(.caption)
                        Text(row.kind).font(.caption2).foregroundStyle(.secondary)
                        Spacer()
                        Text(Fmt.money(row.limitLoss)).font(.caption.monospacedDigit())
                    }
                }
                Text("跳空 \(Fmt.pct(risk.gapScenarioPct)) 情景亏损 \(Fmt.money(risk.gapRisk))（\(Fmt.pct(risk.gapPct)) 权益）")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func warnings(_ risk: PortfolioRisk) -> some View {
        let items = risk.warnings ?? []
        if !items.isEmpty {
            SectionCard(title: "风险提示", subtitle: "\(items.count) 条") {
                ForEach(items, id: \.self) { item in
                    Label(item, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption)
                        .foregroundStyle(Theme.gold)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
    }

    private var rawText: some View {
        DisclosureGroup {
            Text(model.portfolioDashboardText)
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整风险报告", systemImage: "text.alignleft").font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }

    private func miniStat(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.caption.monospacedDigit())
        }
    }
}
