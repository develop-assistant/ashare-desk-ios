import SwiftUI

struct CorporateActionSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let positions: [Position]

    @State private var symbol = ""
    @State private var kind = "cash_dividend"
    @State private var date = Fmt.today
    @State private var perTenCash = ""
    @State private var perTenShares = ""
    @State private var perTenRights = ""
    @State private var rightsPrice = ""
    @State private var note = ""

    var body: some View {
        NavigationStack {
            Form {
                if positions.isEmpty {
                    Section {
                        Text("当前没有持仓，不能录入公司行为。先记录买入，再录入分红、送转或配股。")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                } else {
                    Section("标的与类型") {
                        Picker("股票", selection: $symbol) {
                            ForEach(positions) { position in
                                Text("\(position.name) \(position.symbol)").tag(position.symbol)
                            }
                        }
                        Picker("类型", selection: $kind) {
                            Text("现金分红").tag("cash_dividend")
                            Text("送股/转增").tag("bonus_shares")
                            Text("配股").tag("rights_issue")
                        }
                        LabeledContent("日期") {
                            TextField("yyyy-MM-dd", text: $date)
                                .multilineTextAlignment(.trailing)
                                .monospacedDigit()
                        }
                    }

                    Section("参数") {
                        if kind == "cash_dividend" {
                            numberRow("每10股派（税前，元）", text: $perTenCash)
                        } else if kind == "bonus_shares" {
                            numberRow("每10股送/转（股）", text: $perTenShares)
                        } else {
                            numberRow("每10股配（股）", text: $perTenRights)
                            numberRow("配股价（元）", text: $rightsPrice)
                        }
                    }

                    Section("备注") {
                        TextField("可选，例如公告编号", text: $note)
                    }

                    Section {
                        Text(explain)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                }
            }
            .navigationTitle("录入公司行为")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        save()
                        dismiss()
                    }
                    .disabled(!valid)
                }
            }
            .onAppear {
                if symbol.isEmpty {
                    symbol = positions.first?.symbol ?? ""
                }
                if let first = positions.first, first.openedOn > date {
                    date = Fmt.today
                }
            }
        }
    }

    private var explain: String {
        switch kind {
        case "cash_dividend":
            return "按股权登记日/除权除息日录入税前分红。现金到账、成本摊薄；股息税在卖出时按持有期补扣：1个月内20%，1年内10%，超过1年免征。"
        case "bonus_shares":
            return "每10股送/转多少股。录入后股数增加、总成本不变，成本价和止损/目标按比例下调。不足1股的零头不计。"
        default:
            return "按配股比例和配股价录入。会从可用现金扣配股款，股数和成本增加，止损/目标按理论除权比例下调。"
        }
    }

    private var valid: Bool {
        guard !symbol.isEmpty else { return false }
        switch kind {
        case "cash_dividend":
            return decimal(perTenCash) > 0
        case "bonus_shares":
            return decimal(perTenShares) > 0
        case "rights_issue":
            return decimal(perTenRights) > 0 && decimal(rightsPrice) > 0
        default:
            return false
        }
    }

    private func save() {
        let cashPerShare = decimal(perTenCash) / 10
        let shareRatio = decimal(perTenShares) / 10
        let rightsRatio = decimal(perTenRights) / 10
        model.applyCorporateAction(
            date: date.trimmingCharacters(in: .whitespacesAndNewlines),
            symbol: symbol,
            kind: kind,
            cashPerShare: cashPerShare,
            shareRatio: shareRatio,
            rightsRatio: rightsRatio,
            rightsPrice: decimal(rightsPrice),
            note: note.trimmingCharacters(in: .whitespacesAndNewlines)
        )
    }

    private func decimal(_ text: String) -> Double {
        Double(text.replacingOccurrences(of: ",", with: ".")) ?? 0
    }

    private func numberRow(_ label: String, text: Binding<String>) -> some View {
        HStack {
            Text(label)
            Spacer()
            TextField("", text: text)
                .keyboardType(.decimalPad)
                .multilineTextAlignment(.trailing)
                .monospacedDigit()
        }
    }
}
