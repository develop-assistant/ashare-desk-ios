# 云端打包 + 免费 Apple ID 安装

这条路线解决两个问题：

1. 本机不安装几十 GB 的 Xcode；
2. 没有付费 Apple Developer 账号。

做法是：

```text
GitHub Actions（云端 macOS + Xcode）
        │
        ├─ 编译 Go 内核 → Mobile.xcframework
        ├─ 无签名编译 ASDesk.app
        └─ 打包成 ASDesk-unsigned.ipa（artifact）
                        │
                        ▼
你的 Mac + Sideloadly
        ├─ 免费 Apple ID 签名
        └─ USB 安装到 iPhone
```

> GitHub Actions 只负责编译，**不接触你的 Apple ID**。免费签名必须在本地完成。
> 不要在 CI 里放 Apple ID 密码或双重认证验证码。

---

## 1. 为什么不能全在云端

- GitHub Actions 的 runner 没有你的 iPhone，不能通过 USB 安装。
- 免费 Apple ID 的 provisioning profile 只有 7 天，需要设备 UDID 注册和 Apple ID 登录/2FA。
- 把 Apple ID 密码放进 CI，既不稳定也有安全风险。

所以流程是：**云端出无签名 IPA，本地签名安装**。

---

## 2. 准备工作

### 2.1 仓库

把本项目推到 GitHub。Actions 默认对公开仓库免费；私有仓库会消耗 macOS 分钟数（macOS 的计费倍率通常高于 Linux）。

### 2.2 iPhone

- iOS 16 或更高；
- 能连接 Mac 的数据线；
- 首次安装前打开开发者模式（见后面）。

### 2.3 Mac

只需要：

- macOS；
- 一个能用的 USB 连接；
- [Sideloadly](https://sideloadly.io/)（从官网下载，不要用来路不明的共享证书版本）。

不需要完整 Xcode。Command Line Tools 通常够用；如果 Sideloadly 提示缺少 USB 组件，可以补：

```bash
brew install libimobiledevice ideviceinstaller
```

### 2.4 Apple ID

普通免费 Apple ID 即可。免费账号限制：

- 签名 **7 天** 过期；
- 同一 Apple ID 最多同时保留 3 个自签名 App；
- 不能 TestFlight、不能上架 App Store、不能长期 OTA 分发。

---

## 3. 运行 GitHub Actions

仓库里已经有：

```text
.github/workflows/ios-unsigned.yml
```

### 3.1 手动触发

1. 打开 GitHub 仓库；
2. 进入 **Actions**；
3. 左侧选择 **iOS Unsigned IPA**；
4. 点 **Run workflow**；
5. 填写 `bundle_id`；
6. 选择 `Release` 或 `Debug`；
7. 点运行。

`bundle_id` 必须全局唯一，例如：

```text
com.yourname.asharedesk
```

不要直接用 `com.example.asharedesk`，很容易和别人的 App ID 冲突，免费签名会失败。

也可以直接推一个 `v*` 标签自动触发（使用 workflow 里的默认 Bundle ID）：

```bash
git tag -a v0.1.2 -m "build"
git push origin v0.1.2
```

> Runner 目前固定为 `macos-15-intel`。`macos-15`（arm64）在高峰期经常排队十几分钟后被平台取消，报 “The job was not acquired by Runner”；Intel 队列更稳，产物仍是 arm64 真机包，与 runner 架构无关。

### 3.2 工作流做了什么

```text
checkout
  → setup Go（读取 core/go.mod，当前要求 Go 1.26）
  → 选择 Xcode
  → 安装 gomobile（版本与 core/go.mod 中的 x/mobile 对齐）
  → scripts/build-unsigned-ipa.sh
      → scripts/build-xcframework.sh
      → xcodebuild CODE_SIGNING_ALLOWED=NO
      → scripts/package-unsigned-ipa.sh
  → 校验 IPA
  → 上传 artifact
```

产物：

```text
ASDesk-unsigned-<run_number>/
├── ASDesk-unsigned.ipa
└── ASDesk-unsigned.ipa.sha256
```

Artifact 默认保留 30 天。

### 3.3 下载 artifact

网页方式：

1. 进入这次 workflow run；
2. 页面底部 **Artifacts**；
3. 下载 `ASDesk-unsigned-<run_number>`；
4. 解压得到 `ASDesk-unsigned.ipa`。

命令行方式：

```bash
gh run list --workflow ios-unsigned.yml
gh run download <run-id> -n ASDesk-unsigned-<run_number>
```

公开仓库还可以用 nightly.link 免登录直链（把 run id 和 artifact 名换成实际的）：

```bash
curl -L "https://nightly.link/develop-assistant/ashare-desk-ios/actions/runs/<run-id>/ASDesk-unsigned-<run_number>.zip" -o artifact.zip
```

### 3.4 校验 IPA

```bash
shasum -a 256 ASDesk-unsigned.ipa
unzip -l ASDesk-unsigned.ipa | head
```

正常应看到：

```text
Payload/ASDesk.app/
Payload/ASDesk.app/ASDesk
Payload/ASDesk.app/Info.plist
...
```

---

## 4. 用 Sideloadly 签名安装

### 4.1 连接 iPhone

1. 数据线连接 Mac；
2. iPhone 上点“信任此电脑”；
3. 解锁 iPhone，保持亮屏。

### 4.2 导入 IPA

1. 打开 Sideloadly；
2. 顶部设备选择你的 iPhone；
3. 把 `ASDesk-unsigned.ipa` 拖进 Sideloadly，或点 IPA 图标选择文件；
4. 如果 Sideloadly 有 Bundle ID 输入框，填和 workflow 里一致的唯一值；
5. 输入你的 Apple ID；
6. 如果出现双重认证，输入 6 位验证码；
7. 点 **Start**。

Sideloadly 会自动：

- 注册设备；
- 创建 App ID；
- 申请 7 天开发描述文件；
- 签名；
- 通过 USB 安装。

### 4.3 打开开发者模式

iOS 16+ 第一次安装后可能需要：

1. iPhone → **设置 → 隐私与安全性 → 开发者模式**；
2. 打开；
3. 重启 iPhone；
4. 重启后确认打开。

### 4.4 信任开发者

如果提示“不受信任的开发者”：

1. iPhone → **设置 → 通用 → VPN 与设备管理**；
2. 找到你的 Apple ID；
3. 点 **信任**；
4. 回到桌面打开 App。

---

## 5. 7 天续签

免费签名 7 天后失效，表现是图标还在但一点就闪退或打不开。

续签：

1. 打开 Sideloadly；
2. 连接 iPhone；
3. 重新导入同一个 `ASDesk-unsigned.ipa`；
4. 用同一个 Apple ID 再签一次。

注意：

- 使用**同一个 Bundle ID**，通常可以覆盖安装并保留 Documents 数据；
- 如果 Sideloadly 提示先卸载，卸载会删除 App 数据；
- 续签前建议先在 App 的“设置 → 备份与恢复”里导出一份账本 JSON，再在系统“文件”App 里备份 `ASDeskData` 目录。

App 已开启文件共享：

```text
文件 App → 我的 iPhone → A股操盘台 → ASDeskData
```

把整个 `ASDeskData` 复制到 iCloud Drive 或 Mac。

---

## 6. 本地等价命令

在装有完整 Xcode 的 Mac 上，也可以直接运行同一套脚本：

```bash
cd /Users/cuishiying/csy/ashare-desk-ios

# 默认 Bundle ID: com.example.asharedesk
make ipa-unsigned

# 指定唯一 Bundle ID
BUNDLE_ID=com.yourname.asharedesk make ipa-unsigned
```

产物：

```text
dist/ASDesk-unsigned.ipa
```

只重新打包、不重新生成 Go 框架：

```bash
ASDESK_SKIP_GO=1 BUNDLE_ID=com.yourname.asharedesk make ipa-unsigned
```

前提是 `ios/Frameworks/Mobile.xcframework` 已存在。

---

## 7. 常见问题

### Actions 在安装 gomobile 时失败

检查：

- Go 是否是 1.26+（`setup-go` 读取 `core/go.mod`）；
- `core/go.mod` 里的 `tool golang.org/x/mobile/cmd/gobind` 是否还在；
- 日志里 `golang.org/x/mobile` 的版本和实际安装的版本是否一致。

### `No such module 'Mobile'`

Go XCFramework 没有生成成功。看 workflow 里 `scripts/build-xcframework.sh` / `gomobile bind` 的日志。

本地验证：

```bash
ls ios/Frameworks/Mobile.xcframework
```

### `cannot find 'ASMobile' / 'ASNewMobile' in scope`

gomobile 的 Swift 类名不是手写的，而是：

```text
-prefix + Go 包名 + Go 类型名
```

当前是 `-prefix AS`、包名 `mobile`、类型名 `Mobile`，所以实际符号是：

```text
ASMobileMobile
ASMobileNewMobile
```

构造函数不是 throwing initializer，需要传 `NSError` 出参：

```swift
var error: NSError?
let bridge = ASMobileNewMobile(dataDir, &error)
```

改 Go 包名、类型名或 `-prefix` 后，Swift 里的名字要同步修改。

### `xcodebuild: error: requires Xcode`

runner 上没有选中完整 Xcode。workflow 已经执行：

```bash
sudo xcode-select -s /Applications/Xcode.app/Contents/Developer
```

如果是本地运行，检查：

```bash
xcode-select -p
xcrun --sdk iphoneos --show-sdk-path
```

### Sideloadly 报 `no_app_root: Payload/`

IPA 里的 App 目录必须带 `.app` 后缀：

```text
Payload/ASDesk.app/Info.plist
Payload/ASDesk.app/ASDesk
```

不能是：

```text
Payload/ASDesk/Info.plist
```

检查：

```bash
unzip -Z1 ASDesk-unsigned.ipa | head
```

旧版 `scripts/package-unsigned-ipa.sh` 在打包时去掉了 `.app` 后缀，已修复。处理办法：

1. 重新运行 GitHub Actions，下载新 artifact；或
2. 本地把 `Payload/ASDesk` 重命名为 `Payload/ASDesk.app` 后重新压缩成 IPA。

### Sideloadly 报签名失败

- Bundle ID 换成更独特的；
- 确认 Apple ID 和密码正确；
- 完成双重认证；
- 免费账号是否已经同时有 3 个自签名 App；
- 不要使用共享证书或第三方“企业签名”。

### 安装成功但打不开

- 是否信任了开发者；
- 是否打开了开发者模式；
- 签名是否过期（7 天）；
- 重新用 Sideloadly 签一次。

### 数据会不会丢

正常情况下同 Bundle ID 覆盖签名不会丢 Documents。但卸载 App、换 Bundle ID、Sideloadly 要求先删除时会丢。重要数据请先备份 `ASDeskData`。

### 能否不用数据线

免费账号可以尝试 AltStore / SideStore 的 Wi-Fi 刷新，但首次安装和配对仍然需要电脑。Sideloadly 的 USB 方式最直接。

### 能否上 TestFlight

不能。TestFlight 需要付费 Apple Developer Program（$99/年）。付费后可以让 GitHub Actions 直接签名并上传 TestFlight，届时不需要本地 Sideloadly，也不需要每 7 天续签。

---

## 8. 安全与边界

- 不要把 Apple ID 密码、双重认证密钥、`.p12` 证书提交到仓库或放进 GitHub Secrets 给本 workflow 使用。
- 本 workflow **只产出无签名 IPA**，签名发生在你本地。
- 不要使用共享证书、企业证书或“永久签名”服务；这类证书可能被吊销，也可能违反 Apple 条款。
- 这是研究工具，不接券商、不自动下单。

---

## 9. 什么时候应该换付费账号

如果你准备长期每天使用，建议 $99/年 Apple Developer：

- GitHub Actions / Codemagic 直接签名并上传 TestFlight；
- iPhone 上安装和更新，不需要 Mac、USB 或 7 天重签；
- 这是唯一真正“全云端”的路径。

免费路线适合：

- 先验证 App 是否好用；
- 偶尔打开、能接受 7 天续签；
- 不想为自用工具付年费。
