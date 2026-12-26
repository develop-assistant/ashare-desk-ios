import SwiftUI

struct RootView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        TabView {
            PlanView()
                .tabItem { Label("计划", systemImage: "doc.text.magnifyingglass") }

            BookView()
                .tabItem { Label("持仓", systemImage: "briefcase") }

            WatchView()
                .tabItem { Label("自选", systemImage: "star") }

            ReviewView()
                .tabItem { Label("复盘", systemImage: "chart.bar.xaxis") }

            SettingsView()
                .tabItem { Label("设置", systemImage: "gearshape") }
        }
        .tint(Theme.accent)
        .overlay(alignment: .top) {
            if let toast = model.toast {
                Text(toast)
                    .font(.footnote)
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(.black.opacity(0.78), in: Capsule())
                    .padding(.top, 6)
                    .transition(.move(edge: .top).combined(with: .opacity))
                    .zIndex(2)
            }
        }
        .overlay {
            if model.busy {
                BusyOverlay()
                    .zIndex(3)
            }
        }
        .animation(.easeInOut(duration: 0.2), value: model.busy)
        .animation(.easeInOut(duration: 0.2), value: model.toast)
        .alert(item: $model.banner) { item in
            Alert(title: Text(item.title), message: Text(item.message), dismissButton: .default(Text("知道了")))
        }
        .sheet(isPresented: $model.openIntradayRequested) {
            IntradayView()
                .environmentObject(model)
        }
        .onChange(of: scenePhase) { phase in
            switch phase {
            case .active:
                if model.state == nil {
                    model.reload(showProgress: false)
                }
                model.startPolling()
                model.autoRefreshIfNeeded()
            case .background, .inactive:
                model.stopPolling()
            @unknown default:
                break
            }
        }
        .task {
            model.startPolling()
        }
    }
}
