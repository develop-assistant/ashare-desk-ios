import SwiftUI
import Charts

struct BacktestView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    @State private var years = "2"
    @State private var start = ""
    @State private var end = ""
    @State private var refresh = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    inputs
                    if let result = model.backtest {
                        metrics(result)
                        curve(result)
                        trades(result)
                        unfilled(result)
                        if !model.backtestText.isEmpty { rawText }
                    } else {
                        EmptyHint(icon: "chart.xyaxis.line",
                                  title: "历史回测",
                                  message: "用当前自选池的真实日线回放策略。结果有幸存者偏差，只用于检查纪律，不是收益承诺。")
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("回测")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
            }
        }
    }

    private var inputs: some View {
        SectionCard(title: "参数") {
            HStack {
                Text("年数")
                Spacer()
                TextField("2", text: $years)
                    .keyboardType(.decimalPad)
                    .multilineTextAlignment(.trailing)
                    .frame(width: 80)
            }
            HStack {
                Text("开始（可选）")
                Spacer()
                TextField("2024-01-01", text: $start)
                    .multilineTextAlignment(.trailing)
                    .frame(width: 120)
            }
            HStack {
                Text("结束（可选）")
                Spacer()
                TextField("2026-12-01", text: $end)
                    .multilineTextAlignment(.trailing)
                    .frame(width: 120)
            }
            Toggle("强制刷新全部行情", isOn: $refresh)
            Button {
                model.backtest = nil
                model.backtestText = ""
                model.runBacktest(years: Double(years) ?? 2, start: start, end: end, refresh: refresh)
            } label: {
                Label("开始回测", systemImage: "play.fill")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            Text("回测用当前自选池，已经退市或后来调入的股票不会出现在历史里，结果会偏乐观。")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private func metrics(_ result: BacktestResult) -> some View {
        VStack(spacing: 10) {
            HStack(spacing: 8) {
                MetricTile(label: "期末权益", value: Fmt.money(result.finalEquity))
                MetricTile(label: "总收益", value: Fmt.signedPct(result.returnPct),
                           tint: Fmt.pnlColor(result.returnPct))
                MetricTile(label: "最大回撤", value: Fmt.pct(result.maxDrawdown), tint: Theme.down)
            }
            HStack(spacing: 8) {
                MetricTile(label: "基准收益", value: Fmt.signedPct(result.benchmarkReturn))
                MetricTile(label: "平仓笔数", value: "\(result.closedTrades.count)")
                MetricTile(label: "胜率", value: Fmt.pct(result.winRate))
            }
        }
    }

    @ViewBuilder
    private func curve(_ result: BacktestResult) -> some View {
        let equity = result.equityCurve ?? []
        let benchmark = result.benchmarkCurve ?? []
        if !equity.isEmpty {
            SectionCard(title: "权益曲线", subtitle: "蓝：策略　灰：沪深300") {
                Chart {
                    ForEach(Array(equity.enumerated()), id: \.offset) { index, point in
                        LineMark(x: .value("交易日", index), y: .value("权益", point.equity))
                            .foregroundStyle(Theme.accent)
                    }
                    ForEach(Array(benchmark.enumerated()), id: \.offset) { index, point in
                        LineMark(x: .value("交易日", index), y: .value("基准", point.equity))
                            .foregroundStyle(.gray.opacity(0.6))
                            .lineStyle(StrokeStyle(lineWidth: 1))
                    }
                }
                .chartXAxis(.hidden)
                .frame(height: 220)
            }
        }
    }

    @ViewBuilder
    private func trades(_ result: BacktestResult) -> some View {
        let closed = Array(result.closedTrades.suffix(20).reversed())
        if !closed.isEmpty {
            SectionCard(title: "最近平仓", subtitle: "\(result.closedTrades.count) 笔") {
                ForEach(closed) { trade in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("\(trade.name) \(trade.symbol)").font(.caption.weight(.medium))
                            Text(trade.ts).font(.caption2).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text("\(trade.qty)股")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                        Text(Fmt.money2(trade.pnl))
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(Fmt.pnlColor(trade.pnl))
                    }
                    .padding(.vertical, 2)
                }
            }
        }
    }

    @ViewBuilder
    private func unfilled(_ result: BacktestResult) -> some View {
        let items = result.unfilled ?? []
        if !items.isEmpty {
            SectionCard(title: "期末未成交", subtitle: "\(items.count) 笔") {
                ForEach(items) { item in
                    Text("\(Fmt.sideLabel(item.side)) \(item.name) \(item.symbol) \(item.qty)股 · \(item.reason)")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    private var rawText: some View {
        DisclosureGroup {
            Text(model.backtestText)
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整回测报告", systemImage: "text.alignleft").font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}
