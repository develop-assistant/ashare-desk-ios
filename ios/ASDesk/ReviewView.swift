import SwiftUI

struct ReviewView: View {
    @EnvironmentObject private var model: AppModel

    private var review: ReviewSummary? { model.state?.review }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    overview
                    strategySection
                    rawReview
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("复盘")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { model.reload() } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                }
            }
        }
    }

    private var overview: some View {
        VStack(spacing: 12) {
            HStack(spacing: 8) {
                MetricTile(label: "已平仓", value: "\(review?.closed ?? 0)")
                MetricTile(label: "胜率", value: Fmt.pct(review?.winRate))
                MetricTile(label: "已实现盈亏", value: Fmt.money(review?.totalPnl),
                           tint: Fmt.pnlColor(review?.totalPnl))
            }
            Text("统计只使用真实记入账本的成交。样本少时不要急着改策略。")
                .font(.caption)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var strategySection: some View {
        SectionCard(title: "策略表现", subtitle: "贝叶斯收缩后") {
            let rows = review?.rows ?? []
            if rows.isEmpty {
                Text("还没有足够的成交样本。先按纪律执行，再复盘。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                ForEach(rows) { row in
                    VStack(spacing: 7) {
                        HStack {
                            Text(row.name).font(.subheadline.weight(.semibold))
                            Pill(text: row.statusLabel,
                                 color: row.status == "disabled" ? Theme.down :
                                        (row.status == "cooloff" ? Theme.gold : Theme.accent))
                            Spacer()
                            Text("\(row.count) 笔 · 胜率 \(Fmt.pct(row.shrunkWinRate))")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                        HStack {
                            stat("期望", String(format: "%+.3f", row.expectancy))
                            stat("盈亏比", Fmt.number(row.payoff, digits: 2))
                            stat("盈利因子", Fmt.number(row.profitFactor, digits: 2))
                            stat("权重", String(format: "%.2f", row.weight))
                            stat("预算系数", String(format: "%.2f", row.scale))
                        }
                        if !row.reason.isEmpty {
                            Text(row.reason)
                                .font(.caption2)
                                .foregroundStyle(row.status == "normal" ? .secondary : Theme.gold)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                    .padding(.vertical, 6)
                    if row.id != rows.last?.id { Divider() }
                }
            }
        }
    }

    private var rawReview: some View {
        DisclosureGroup {
            Text(review?.text ?? "")
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整复盘原文", systemImage: "text.alignleft")
                .font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }

    private func stat(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.caption.monospacedDigit())
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
