import SwiftUI

struct WatchView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var showAdd = false
    @State private var editing: Watch?
    @State private var cardQuery = ""
    @State private var showCard = false
    @State private var showScreen = false

    private var watchlist: [Watch] {
        let all = model.state?.watchlist ?? []
        guard !query.isEmpty else { return all }
        return all.filter {
            $0.symbol.contains(query) || $0.name.contains(query) || $0.sector.contains(query)
        }
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    HStack {
                        Label("\(model.state?.watchlist?.count ?? 0) 只", systemImage: "star.fill")
                            .font(.subheadline)
                        Spacer()
                        Text("上限 \(model.state?.settings.maxWatchlist ?? 0)")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Text("名称和板块必须手工填写。程序不让模型编造证券资料，也不依赖无法解码的行情名称。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }

                Section("自选池") {
                    if watchlist.isEmpty {
                        Text(query.isEmpty ? "自选池是空的。" : "没有匹配的股票。")
                            .foregroundStyle(.secondary)
                    }
                    ForEach(watchlist) { item in
                        Button {
                            cardQuery = item.symbol
                            showCard = true
                        } label: {
                            WatchRow(item: item, quote: model.quotes[item.symbol])
                        }
                        .buttonStyle(.plain)
                        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                            Button(role: .destructive) {
                                model.deleteWatch(symbol: item.symbol)
                            } label: {
                                Label("删除", systemImage: "trash")
                            }
                            Button {
                                editing = item
                            } label: {
                                Label("编辑", systemImage: "pencil")
                            }
                            .tint(Theme.accent)
                        }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .navigationTitle("自选")
            .searchable(text: $query, prompt: "代码、名称或板块")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showAdd = true } label: {
                        Image(systemName: "plus")
                    }
                }
                ToolbarItem(placement: .topBarLeading) {
                    Menu {
                        Button { model.refreshQuotes() } label: {
                            Label("刷新报价", systemImage: "arrow.clockwise")
                        }
                        Button { showScreen = true } label: {
                            Label("候选筛选", systemImage: "line.3.horizontal.decrease.circle")
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                }
            }
            .sheet(isPresented: $showAdd) {
                WatchEditor(watch: nil)
                    .environmentObject(model)
            }
            .sheet(item: $editing) { item in
                WatchEditor(watch: item)
                    .environmentObject(model)
            }
            .sheet(isPresented: $showCard) {
                CardSearchSheet(initialQuery: cardQuery)
                    .environmentObject(model)
            }
            .sheet(isPresented: $showScreen) {
                ScreenView()
                    .environmentObject(model)
            }
        }
    }
}

private struct WatchRow: View {
    let item: Watch
    let quote: Quote?

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(item.name).font(.body.weight(.medium)).lineLimit(1).minimumScaleFactor(0.85)
                    Pill(text: item.exchangeLabel, color: .secondary)
                    Pill(text: item.ruleLabel, color: item.t0 == true ? Theme.accent : .secondary)
                }
                Text("\(item.symbol) · \(item.sector)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            if let quote {
                VStack(alignment: .trailing, spacing: 2) {
                    Text(Fmt.price(quote.price)).font(.subheadline.monospacedDigit())
                    Text(Fmt.signedPct(quote.pct))
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(Fmt.pnlColor(quote.pct))
                }
            } else {
                Image(systemName: "chevron.right")
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 4)
        .contentShape(Rectangle())
    }
}

struct WatchEditor: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let watch: Watch?

    @State private var symbol = ""
    @State private var name = ""
    @State private var sector = ""

    var body: some View {
        NavigationStack {
            Form {
                Section("代码") {
                    TextField("6 位数字，例如 002236", text: $symbol)
                        .keyboardType(.numberPad)
                        .disabled(watch != nil)
                }
                Section("名称") {
                    TextField("证券简称，例如 大华股份", text: $name)
                }
                Section("板块") {
                    TextField("例如 AI视觉", text: $sector)
                }
                Section {
                    Text("名称和板块用于展示与行业集中度限制。程序不会自动用模型补全。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .navigationTitle(watch == nil ? "添加自选" : "编辑自选")
            .navigationBarTitleDisplayMode(.inline)
            .onAppear {
                guard let watch else { return }
                symbol = watch.symbol
                name = watch.name
                sector = watch.sector
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        if let watch {
                            model.updateWatch(symbol: watch.symbol, name: name, sector: sector)
                        } else {
                            model.addWatch(symbol: symbol, name: name, sector: sector)
                        }
                        dismiss()
                    }
                    .disabled(symbol.isEmpty || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }
}
