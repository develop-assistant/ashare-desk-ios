import SwiftUI

enum Theme {
    static let up = Color(red: 0.86, green: 0.22, blue: 0.20)
    static let down = Color(red: 0.10, green: 0.58, blue: 0.36)
    static let accent = Color(red: 0.16, green: 0.36, blue: 0.72)
    static let gold = Color(red: 0.78, green: 0.60, blue: 0.24)
    static let background = Color(uiColor: .systemGroupedBackground)
    static let card = Color(uiColor: .secondarySystemGroupedBackground)
}

enum Fmt {
    private static let dayFormatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd"
        // 行情时间统一按北京时间，避免设备时区不同导致“非今日”误判。
        formatter.timeZone = TimeZone(identifier: "Asia/Shanghai")
        return formatter
    }()

    static var today: String { dayFormatter.string(from: Date()) }

    static func money(_ value: Double?) -> String {
        guard let value else { return "—" }
        return String(format: "¥%.0f", value)
    }

    static func money2(_ value: Double?) -> String {
        guard let value else { return "—" }
        return String(format: "¥%.2f", value)
    }

    static func signedMoney(_ value: Double?) -> String {
        guard let value, value.isFinite else { return "—" }
        return String(format: "¥%+.0f", value)
    }

    static func price(_ value: Double?) -> String {
        guard let value, value.isFinite else { return "—" }
        return String(format: "%.2f", value)
    }

    static func pct(_ value: Double?, digits: Int = 1) -> String {
        guard let value, value.isFinite else { return "—" }
        return String(format: "%.\(digits)f%%", value * 100)
    }

    static func signedPct(_ value: Double?, digits: Int = 1) -> String {
        guard let value, value.isFinite else { return "—" }
        return String(format: "%+.\(digits)f%%", value * 100)
    }

    static func number(_ value: Double?, digits: Int = 1) -> String {
        guard let value, value.isFinite else { return "—" }
        return String(format: "%.\(digits)f", value)
    }

    static func amount(_ value: Double?) -> String {
        guard let value else { return "—" }
        if value >= 100_000_000 { return String(format: "%.2f亿", value / 100_000_000) }
        if value >= 10_000 { return String(format: "%.0f万", value / 10_000) }
        return String(format: "%.0f", value)
    }

    static func pnlColor(_ value: Double?) -> Color {
        guard let value else { return .secondary }
        if value > 0 { return Theme.up }
        if value < 0 { return Theme.down }
        return .secondary
    }

    static func sideLabel(_ side: String) -> String {
        side.uppercased() == "BUY" ? "买入" : "卖出"
    }
}

struct SectionCard<Content: View>: View {
    let title: String
    var subtitle: String? = nil
    @ViewBuilder var content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .firstTextBaseline) {
                Text(title)
                    .font(.headline)
                Spacer()
                if let subtitle {
                    Text(subtitle)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            content
        }
        .padding(16)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}

struct MetricTile: View {
    let label: String
    let value: String
    var tint: Color = .primary

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.caption)
                .foregroundStyle(.secondary)
            Text(value)
                .font(.system(.headline, design: .rounded).weight(.semibold))
                .foregroundStyle(tint)
                .minimumScaleFactor(0.7)
                .lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}

struct Pill: View {
    let text: String
    var color: Color = Theme.accent

    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(color.opacity(0.12), in: Capsule())
            .foregroundStyle(color)
    }
}

struct EmptyHint: View {
    let icon: String
    let title: String
    let message: String

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: icon)
                .font(.system(size: 30, weight: .light))
                .foregroundStyle(.secondary)
            Text(title).font(.headline)
            Text(message)
                .font(.footnote)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}

struct BusyOverlay: View {
    var body: some View {
        ZStack {
            Color.black.opacity(0.08).ignoresSafeArea()
            VStack(spacing: 10) {
                ProgressView()
                Text("处理中，行情请求可能需要十几秒")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .padding(20)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .transition(.opacity)
    }
}
