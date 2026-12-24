# iOS 构建、真机侧载与免费账号

## 0. 先说明

这个 App **不需要越狱、不需要开发者计划、不需要 TestFlight、不需要服务器**。用普通 Apple ID（免费 Personal Team）就能装到自己的 iPhone 上。

免费签名的限制：

- 签名 **7 天** 后失效，App 图标还在但打不开；重新连 Xcode Run 一次即可续期。
- 同一 Apple ID 同时最多 3 个自签名 App。
- 每次续期不会删除 Documents 里的账本（除非你卸载 App）。
- 免费账号不能使用 Push Notifications entitlement；本项目只用 **本地通知**，不受影响。

在本机构建 iOS 必须使用 **完整 Xcode**。只有 Command Line Tools 不够；`gomobile bind` 需要 iOS SDK 和 Xcode 工具链。如果不打算在本机安装 Xcode，可以直接走 [CLOUD_BUILD.md](CLOUD_BUILD.md) 的 GitHub Actions 方案。

> 当前仓库的开发机是 macOS 12.7.6 + Command Line Tools，没有 Xcode，因此 `Mobile.xcframework` 和 `.app` 未在本机编译。Go 内核已经通过 host 构建和测试；请在装有 Xcode 的 Mac 上完成下面步骤。

> **不想在本机安装 Xcode？** 用 GitHub Actions 在云端编译出无签名 IPA，再用 Sideloadly 免费签名安装。见 **[CLOUD_BUILD.md](CLOUD_BUILD.md)**。

---

## 1. 准备环境

### 1.1 Xcode

要求：

- macOS 13+ 推荐；
- Xcode 15+ 推荐；Xcode 14.2 起也能打开本工程（iOS 16 部署目标）；
- 安装完整 Xcode，不是只安装 Command Line Tools。

安装后：

```bash
sudo xcode-select -s /Applications/Xcode.app/Contents/Developer
xcodebuild -version
xcrun --sdk iphoneos --show-sdk-path
```

最后一条应输出类似：

```
/Applications/Xcode.app/Contents/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS17.0.sdk
```

如果报 `xcrun: error: SDK "iphoneos" cannot be located`，说明 Xcode 未安装或路径没选对。

### 1.2 Go

要求 **Go 1.26+**。当前 `gomobile`（2026-11 之后的版本）自身要求 Go 1.26；`core/go.mod` 也已相应升级。

```bash
go version
# go version go1.26.x ...
```

安装：https://go.dev/dl/

国内网络访问 `proxy.golang.org` 经常超时，建议先设置：

```bash
export GOPROXY=https://goproxy.cn,direct
```

Go 1.25 在 `GOTOOLCHAIN=auto` 下也能自动下载 1.26 工具链，但第一次构建会额外等待，而且依赖网络。直接安装 Go 1.26 更稳。

### 1.3 gomobile

```bash
go install golang.org/x/mobile/cmd/gomobile@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
gomobile version
```

把 `export PATH=...` 和 `export GOPROXY=...` 加进 `~/.zshrc`，否则 `make xcframework` 可能找不到 `gomobile` 或无法解析模块。构建脚本已自动尝试 `$(go env GOPATH)/bin`、`/opt/homebrew/bin`、`/usr/local/bin`，但仍建议 shell 里能直接运行。

`core/go.mod` 已经包含：

```text
tool golang.org/x/mobile/cmd/gobind
require golang.org/x/mobile v0.0.0-...
```

这是当前 `gomobile bind` 的硬性要求（缺少时会报 `missing golang.org/x/mobile dependency`）。不要执行会删掉它的 `go mod tidy` 之外的清理操作；如果误删，在 `core` 目录执行：

```bash
go get -tool golang.org/x/mobile/cmd/gobind@latest
```

### 1.4 版本号

App 版本号以仓库根目录的 `VERSION` 为唯一来源：

- `scripts/build-unsigned-ipa.sh` 读取 `VERSION` 写入 `CFBundleShortVersionString`；
- 设置页“版本”直接读取 `Bundle.main` 的 `CFBundleShortVersionString`，不硬编码；
- `core/mobile/mobile.go` 的 `Version` 与 Xcode 工程的 `MARKETING_VERSION` 必须与 `VERSION` 一致；
- `make host` 会运行 `scripts/check-version.sh` 检查一致性，打包脚本也会校验 `Info.plist`。

发布新版本时同时更新 `VERSION`、`core/mobile/mobile.go` 和 `ios/ASDesk.xcodeproj/project.pbxproj` 中的 `MARKETING_VERSION`，再打对应 tag。

---

---

## 2. 生成 Go → iOS 框架

```bash
cd /Users/cuishiying/csy/ashare-desk-ios
make xcframework
```

脚本执行：

```bash
gomobile bind \
  -target=ios,iossimulator \
  -prefix AS \
  -o ios/Frameworks/.build/Mobile.xcframework \
  ./mobile
```

成功后：

```
ios/Frameworks/Mobile.xcframework/
├── ios-arm64/
│   └── Mobile.framework
└── iossimulator-.../
    └── Mobile.framework
```

`gomobile bind` 生成的是**静态** framework（内部是 `.a`，不是动态库）。因此 Xcode 里只需要 **Link**，**不要 Embed**。本仓库的工程已经按这个方式配置：`Frameworks` 构建阶段链接 `Mobile.xcframework`，没有 `Embed Frameworks` 阶段，也没有 `CodeSignOnCopy`。

`-prefix AS` 让 Swift 看到的名字由「前缀 + Go 包名 + Go 类型名」组成：

- `ASMobileMobile` 类型（`AS` + `mobile` + `Mobile`）
- `ASMobileNewMobile(...)` 构造函数

构造函数不是 Swift 的 throwing initializer，而是带 `NSError` 出参的 C 函数：

```swift
var error: NSError?
if let bridge = ASMobileNewMobile(dataDir, &error) {
    // 可用
} else {
    // error?.localizedDescription
}
```

Swift 文件里使用 `import Mobile`。Go 侧改名或换 `-prefix` 后，Swift 类名会一起变化。

> `Mobile.xcframework` 体积较大，已加入 `.gitignore`，不提交。

---

## 3. 用 Xcode 打开

```bash
make open
# 等价于 open ios/ASDesk.xcodeproj
```

工程里已经包含：

- 15 个 Swift 文件；
- `Assets.xcassets` 和 App 图标；
- `Frameworks/Mobile.xcframework` 引用；
- Link Binary With Libraries 阶段（静态框架只链接，不 Embed）。

`Mobile.xcframework` 是**预构建产物**，不在 Xcode target 里自动生成。原因是：脚本阶段如果声明产出 `Mobile.xcframework`，会与 Xcode 的 `ProcessXCFramework` 形成依赖环，导致：

```text
error: Cycle inside ASDesk; building could produce unreliable results.
```

所以工作流是：

```bash
# Go 代码改动后，重新生成框架
make xcframework

# 再打开工程构建
make open
```

`make open` 在框架不存在时会先自动生成；但 Go 代码改动后仍建议手动跑一次 `make xcframework`，避免用到旧框架。

---

## 4. 真机运行（免费 Apple ID）

### 4.1 添加账号

Xcode → Settings → Accounts → `+` → Apple ID → 登录。

### 4.2 设置签名

1. 左侧选择项目 `ASDesk`；
2. TARGETS → `ASDesk` → Signing & Capabilities；
3. 勾选 **Automatically manage signing**；
4. Team 选择你的名字（Personal Team）；
5. **Bundle Identifier 改成全局唯一**，例如：

```
com.yourname.asharedesk
```

不要继续用默认 `com.cuishiying.asharedesk`，可能和已存在的证书/App ID 冲突。

如果出现 “Failed to register bundle identifier”，换一个更独特的后缀。

### 4.3 连接 iPhone

1. iPhone 用数据线连接 Mac；
2. iPhone 上点“信任此电脑”；
3. iOS 16+ 打开 **设置 → 隐私与安全性 → 开发者模式**，重启手机；
4. Xcode 顶部设备选择你的 iPhone；
5. 点击 Run（⌘R）。

第一次安装后如果提示“不受信任的开发者”：

iPhone → 设置 → 通用 → VPN 与设备管理 → 开发者 App → 你的 Apple ID → 信任。

然后回到桌面打开 App。

### 4.4 7 天续签

免费签名到期后：

1. 连上 Mac；
2. 打开 `ios/ASDesk.xcodeproj`；
3. 选择你的 iPhone；
4. 再点一次 Run。

账本在 App 的 Documents 内，续签不会丢。只有卸载 App 才会删除。

---

## 5. 模拟器构建

不需要签名，但同样需要完整 Xcode 和 Go/gomobile：

```bash
cd /Users/cuishiying/csy/ashare-desk-ios
make ios-sim
```

或者：

```bash
cd ios
xcodebuild \
  -project ASDesk.xcodeproj \
  -scheme ASDesk \
  -configuration Debug \
  -sdk iphonesimulator \
  -destination "generic/platform=iOS Simulator" \
  CODE_SIGNING_ALLOWED=NO \
  build
```

模拟器不能代表真机网络（尤其是国内行情接口），最终请在真机验证。

---

## 6. 常见错误

### `No such module 'Mobile'`

原因：`ios/Frameworks/Mobile.xcframework` 不存在，或没有被 target 链接。

处理：

```bash
make xcframework
ls ios/Frameworks/Mobile.xcframework
```

然后在 Xcode：

- TARGETS → ASDesk → General → Frameworks, Libraries, and Embedded Content，确认有 `Mobile.xcframework`，Embed 选项为 **Do Not Embed**；
- Build Phases → Link Binary With Libraries，确认有；
- Product → Clean Build Folder（⇧⌘K），再 Run。

改动 framework 后最好关闭并重新打开 Xcode 工程，避免模块缓存。

### `make xcframework` 报 `gomobile: command not found`

`make xcframework` 需要在终端里找到 `gomobile`。

处理：

```bash
which gomobile
# 应该输出 /Users/you/go/bin/gomobile
```

把 `export PATH="$(go env GOPATH)/bin:$PATH"` 写进 `~/.zshrc`，重启 Xcode。或者直接修改 `scripts/build-xcframework.sh`，在开头写死：

```bash
export PATH="/Users/you/go/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"
```

### `xcode-select: error: tool 'xcodebuild' requires Xcode`

说明当前选中的是 Command Line Tools：

```bash
sudo xcode-select -s /Applications/Xcode.app/Contents/Developer
```

### `xcrun: error: SDK "iphoneos" cannot be located`

Xcode 没装完整，或路径错。打开 Xcode 一次，同意 license：

```bash
sudo xcodebuild -license accept
```

### `Building for iOS Simulator, but linking in object file built for iOS`

`Mobile.xcframework` 只有真机切片或只有模拟器切片。重新生成时确保 target 包含两者：

```bash
gomobile bind -target=ios,iossimulator -prefix AS -o ... ./mobile
```

### `Library not loaded: @rpath/Mobile.framework/Mobile`

先确认 `Mobile.xcframework` 里到底是静态还是动态：

```bash
find ios/Frameworks/Mobile.xcframework -name '*.a' -o -name 'Mobile' | head
```

当前 `gomobile bind` 生成静态 framework，正常情况下不会出现这个错误。如果出现了，通常是工程被改成了 Embed，或者残留了旧的动态 framework：

- TARGETS → General → Frameworks, Libraries, and Embedded Content；
- 把 `Mobile.xcframework` 设为 **Do Not Embed**；
- 保留 Link Binary With Libraries；
- 删除 Build Phases 里多余的 `Embed Frameworks` 阶段；
- Product → Clean Build Folder（⇧⌘K），再 Run。

本仓库工程只 Link，不 Embed。不要按照“动态库”的旧教程加 `Embed & Sign`。

### 真机提示 “Untrusted Developer”

设置 → 通用 → VPN 与设备管理 → 开发者 App → 信任。

### 安装后 7 天打不开

免费签名过期。连 Mac 重新 Run 一次。

### 行情一直失败

先不要怀疑 SwiftUI。用 CLI 在 Mac 上验证同一套内核：

```bash
cd core
go run ./cmd/deskcli -data /tmp/asdesk-debug scan --refresh
```

如果 CLI 也失败，是网络或接口变化；如果 CLI 正常，检查 iPhone 网络、DNS、代理和证书。

### Xcode 版本太旧

本工程使用：

- SwiftUI `NavigationStack`（iOS 16）
- Swift Charts（iOS 16）
- `LabeledContent`（iOS 16）
- `.topBarTrailing`（iOS 16）

部署目标 16.0。Xcode 14.2 起可编译；如果使用更旧 Xcode，请升级。

---

## 7. 构建产物与备份

Xcode 构建产物在 `DerivedData`，账本不在那里。账本在 iPhone 上：

```
<App 沙盒>/Documents/ASDeskData/
├── settings.json
├── state.json
└── cache/
```

App 已开启 `UIFileSharingEnabled` 和 `LSSupportsOpeningDocumentsInPlace`，可以在系统“文件”App 的“我的 iPhone → A股操盘台”里查看和复制。

恢复：

1. 先杀掉 App；
2. 用“文件”覆盖整个 `ASDeskData`；
3. 再打开 App。

不要在 App 运行时直接改 `state.json`，可能被内存状态覆盖。

---

## 8. 仍然建议先跑 host 测试

```bash
cd /Users/cuishiying/csy/ashare-desk-ios
make host
```

它会执行：

- `gofmt -l` 检查；
- `go vet ./...`；
- `go test ./...`；
- `go build ./...`；
- CLI smoke。

Go 内核的错误在 iOS 上会被 gomobile 包一层，定位更慢；先在 CLI 把逻辑跑通。
