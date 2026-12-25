import SwiftUI

struct ScreenView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    @State private var symbols = ""
    @State private var days = "250"
    @State private var top = "10"
    @State private var limit = ""
    @State private var refresh = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    inputs
                    if let result = model.screenResult {
                        summary(result)
                        candidates(result)
                        rejected(result)
                        if let notes = result.notes, !notes.isEmpty {
                            SectionCard(title: "说明") {
                                ForEach(notes, id: \.self) { note in
                                    Text("• \(note)").font(.caption).foregroundStyle(.secondary)
                                }
                            }
                        }
                        if !model.screenText.isEmpty { rawText }
                    } else {
                        EmptyHint(icon: "line.3.horizontal.decrease.circle",
                                  title: "候选筛选",
                                  message: "从沪深300+中证500 或你给的代码里筛出趋势、流动性和相关性都合格的候选。筛选不是买入信号。")
                    }
                }
                .padding(16)
            }
            .background(Theme.background.ignoresSafeArea())
            .navigationTitle("筛选")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
            }
        }
    }

    private var inputs: some View {
        SectionCard(title: "范围") {
            TextField("代码，逗号分隔；留空使用沪深300+中证500", text: $symbols, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .lineLimit(2...4)
            HStack(spacing: 12) {
                labeledField("回看天数", text: $days)
                labeledField("保留数", text: $top)
                labeledField("上限", text: $limit)
            }
            Toggle("强制刷新行情", isOn: $refresh)
            Button {
                model.screenResult = nil
                model.screenText = ""
                model.runScreen(symbols: symbols, days: Int(days) ?? 250,
                                top: Int(top) ?? 10, limit: Int(limit) ?? 0,
                                refresh: refresh)
            } label: {
                Label("开始筛选", systemImage: "play.fill")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            Text("留空时默认检查沪深300+中证500 成分（约 800 只）及常用 ETF 观察池，并自动过滤账户未开通的板块。首次筛选需下载日线，可能要几分钟，之后走本地缓存。筛选结果不构成推荐。")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private func summary(_ result: ScreenResult) -> some View {
        HStack(spacing: 8) {
            MetricTile(label: "观察池", value: "\(result.checked)")
            MetricTile(label: "通过", value: "\(result.passed?.count ?? 0)")
            MetricTile(label: "回看", value: "\(result.days) 日")
        }
    }

    @ViewBuilder
    private func candidates(_ result: ScreenResult) -> some View {
        let passed = result.passed ?? []
        if passed.isEmpty {
            SectionCard(title: "候选") {
                Text("没有同时通过趋势、流动性和相关性检查的股票。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        } else {
            SectionCard(title: "候选", subtitle: result.indexLabel) {
                ForEach(Array(passed.enumerated()), id: \.offset) { index, item in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text("\(index + 1). \(item.name)")
                                .font(.subheadline.weight(.semibold))
                            Text(item.symbol).font(.caption.monospaced()).foregroundStyle(.secondary)
                            Spacer()
                            Text("\(String(format: "%.1f", item.score)) 分")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(Theme.accent)
                        }
                        Text("\(item.sector) · 20日 \(Fmt.signedPct(item.pct20)) · 60日 \(Fmt.signedPct(item.pct60)) · 日均成交 \(Fmt.amount(item.avgAmount))")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        HStack {
                            Text("波动 \(Fmt.pct(item.volatility)) · 相关性 \(Fmt.number(item.corrMax, digits: 2))")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button("加入自选") {
                                model.addWatch(symbol: item.symbol, name: item.name, sector: item.sector)
                            }
                            .font(.caption)
                            .buttonStyle(.bordered)
                        }
                    }
                    .padding(.vertical, 4)
                    if item.id != passed.last?.id { Divider() }
                }
            }
        }
    }

    @ViewBuilder
    private func rejected(_ result: ScreenResult) -> some View {
        let items = result.rejected ?? []
        if !items.isEmpty {
            SectionCard(title: "被筛掉", subtitle: "\(items.count) 只") {
                DisclosureGroup {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(items) { item in
                            Text("\(item.symbol) \(item.name)：\(item.reason)")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                    .padding(.top, 6)
                } label: {
                    Text(items.first.map { "\($0.symbol) \($0.name)：\($0.reason)" } ?? "")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    private var rawText: some View {
        DisclosureGroup {
            Text(model.screenText)
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 8)
        } label: {
            Label("完整筛选报告", systemImage: "text.alignleft").font(.subheadline)
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }

    private func labeledField(_ label: String, text: Binding<String>) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label).font(.caption2).foregroundStyle(.secondary)
            TextField("", text: text)
                .keyboardType(.numberPad)
                .textFieldStyle(.roundedBorder)
        }
    }
}
