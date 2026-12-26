# A股操盘台 iOS（Go 内核 + SwiftUI）

把原来的 Python A 股交易助手重做成一个**完全在 iPhone 上运行**的 App：

- 交易决策内核用 **Go** 写，通过 `gomobile bind` 编译成 `Mobile.xcframework`。
- 界面用 **SwiftUI**，不需要 Python 运行时、Oracle Cloud、Telegram、数据库或自建服务器。
- 账本、设置、行情缓存都是 App Documents 里的本地 JSON 文件。
- 买卖、仓位、止损、组合风险、撮合、复盘统计和回测全部由确定性规则完成。
- DeepSeek 只是可选的“解释计划”功能，**不能生成订单、改股数、改止损**。

> 这是研究工具，不是投资建议，也不连接券商自动下单。亏了算使用人的。

---

## 功能

| 模块 | 内容 |
| --- | --- |
| 计划 | 扫描自选池日线，先判断沪深300状态，再生成下一交易日“先卖后买”条件单 |
| 策略 | 趋势突破、回踩均线、洗盘确认、情绪修复、区间低吸；手工记账单列 |
| 风控 | 单笔风险预算、单票/板块/总仓位上限、现金底线、回撤熔断、连亏冷却、跳空与相关性检查 |
| 风险仪表盘 | 组合风险预算、单票风险贡献、集中度 HHI/有效持仓、Beta/相关性、60 日高相关簇、20 日成交额流动性上限、行业与袖套暴露、跌停/跳空压力测试、回撤与现金底线提示 |
| 策略健康度 | 每个策略的全历史与最近窗口胜率、期望衰减、分段一致性、健康分和状态；自助法 95% 置信区间；样本不足时明确降级为“仅参考” |
| 持仓 | 止损/目标、浮盈、持有天数、止损建议、科学止盈建议、人工上移止损、刷新实时现价并写回账本、显示行情时间与“非今日”提示、跌停卖不出提醒 |
| 公司行为 | 现金分红、送股/转增、配股手工录入；自动调整现金、成本、止损和目标；股息税卖出时按持有期补扣；支持撤销 |
| 记账 | 自然语言成交：`买了 大华股份 100股 12.00 止损 11.00` / `卖了 大华股份 全部 13.00`；支持撤销上一笔、直接修正持仓字段 |
| 交易规则 | 主板/创业板/科创板/北交所/ETF 的涨跌停、整手、T+1/T+0、新股上市初期无涨跌幅限制；T+0/T+1 交易制度与 ETF 风险分类（防守型/跨境权益/国内权益）分开；ETF 免印花税和过户费 |
| 数据安全 | 每次写盘自动保留 `state.json.bak`；账本损坏时优先从备份恢复，坏文件改名保留；设置页可导出/导入单个 JSON 备份 |
| 资金 | 设置里可直接改“可用资金”：总权益 = 可用资金 + 持仓市值；同时显示“持仓盈亏”（市值 − 成本，只看当前持仓浮盈浮亏）和“累计盈亏”（相对初始资金，含已实现与未实现）；适合接入 App 前已有持仓的情况 |
| 挂单 | 9:25 集合竞价清单、开盘偏离 1.5% 放弃、按板块涨停不追、跌停继续排队、T+1 未到自动排队 |
| 自选 | 自选池增删改与搜索、实时报价、T+0/T+1 交易制度徽标（由 Go 内核 `InstrumentFor` 统一推导） |
| 信号卡 | 单票行情事实、T+0/T+1 徽标、信号、计划买卖点、组合风险、事件风险、纪律结论；无计划状态时不显示空白标签 |
| 事件 | 东方财富公告、解禁；事件只做减分/拦截，不编造事实 |
| 盘中 | 止损、目标、接近止损、涨跌停、挂单开盘偏离、T+0 当日可卖标记与利润回吐提醒；只提醒，不自动下单。前台交易时段每 30 秒检查，新告警同时发系统本地通知和 App 内弹窗，多条告警按高价值优先汇总；过期/缺失行情不参与告警并提示，连续 3 轮无有效行情发“行情断流”提醒；止损/T+0 利润回吐等支持恢复+冷却后再次提醒；跨境权益 ETF 持仓/挂单接入新浪全球期货与港股指数实时外盘，外盘走弱/急跌触发提醒；点击通知直达盘中页；14:50–15:00 收盘前巡检汇总，后台有持仓/挂单时工作日 14:50 发本地提醒 |
| 回测 | 真实前复权日线，下一交易日开盘成交，按成交日扣历史印花税/过户费、佣金和滑点；基准沪深300；按 70/30 切分样本内/样本外独立回放；上涨/下跌捕获率 |
| 筛选 | 默认沪深300+中证500 成分（本地缓存 7 天，接口失败退回内置观察池）或自定义代码，趋势/流动性/波动/相关性硬过滤；筛选在后台任务执行并显示进度条，不遮挡其他页面交互 |
| 复盘 | 按策略统计胜率、盈亏比、期望、连续亏损状态；最近窗口健康度与衰减 |
| ETF/指数袖套 | 场内基金独立于个股策略：长期趋势跟随 + 回撤再平衡，单独的袖套上限、持仓只数和风险系数；防守型 T+0、跨境权益 T+0、国内权益基金按风险分类区分，免印花税规则沿用 |
| 离线 | JSON 账本 + 行情缓存；断网时标注行情过期，不用假数据硬算 |

App 采用 5 个 Tab：**计划 / 持仓 / 自选 / 复盘 / 设置**。盘中风控、信号卡、回测、筛选从计划页右上角进入。

---

## 目录

```
ashare-desk-ios/
├── core/
│   ├── engine/          Go 交易内核（单包，纯标准库）
│   ├── mobile/          gomobile 桥接层，JSON 信封
│   └── cmd/deskcli/     macOS/Linux 验证 CLI
├── ios/
│   ├── ASDesk/          SwiftUI App
│   ├── Frameworks/      Mobile.xcframework 生成到这里（不提交）
│   └── ASDesk.xcodeproj 手写 Xcode 工程（先 make xcframework 生成 Mobile.xcframework）
├── scripts/
│   ├── build-core.sh
│   ├── build-xcframework.sh
│   ├── build-unsigned-ipa.sh
│   └── package-unsigned-ipa.sh
├── .github/workflows/
│   └── ios-unsigned.yml  GitHub Actions 云端打包无签名 IPA
├── docs/
│   ├── ARCHITECTURE.md
│   ├── TRADING_RULES.md
│   ├── CORPORATE_ACTIONS.md
│   ├── ADD_POSITION_POLICY.md
│   ├── IOS_BUILD.md
│   └── CLOUD_BUILD.md
└── Makefile
```

---

## 快速验证（不需要 Xcode）

需要 Go 1.26+（当前 `gomobile` 的要求；Go 1.25 会自动下载工具链，但建议直接安装 1.26）。国内网络建议先设置：

```bash
export GOPROXY=https://goproxy.cn,direct
```


```bash
cd /Users/cuishiying/csy/ashare-desk-ios
make host       # gofmt 检查 + vet + test + build + CLI smoke
make cli
./bin/deskcli -data ./data status
./bin/deskcli -data ./data scan --refresh
./bin/deskcli -data ./data backtest --years 1 --refresh
```

常用 CLI：

```bash
./bin/deskcli -data ./data watch
./bin/deskcli -data ./data add 002236 大华股份 AI视觉
./bin/deskcli -data ./data card 002236
./bin/deskcli -data ./data advice 002236
./bin/deskcli -data ./data target 002236
./bin/deskcli -data ./data pending
./bin/deskcli -data ./data intraday --force --auction
./bin/deskcli -data ./data log "买了 002236 100股 12.00 止损 11.00"
./bin/deskcli -data ./data review
```

`make host` 已验证通过；Go 内核不依赖 iOS SDK，所以可以先用 CLI 检查行情、策略和账本，再上手机。

---

## 构建 iOS App

完整步骤、免费 Apple ID 侧载、7 天重签、常见报错见 **[docs/IOS_BUILD.md](docs/IOS_BUILD.md)**。

### 没有 Xcode：GitHub Actions + Sideloadly

不安装 Xcode 也能打包：GitHub Actions 的 macOS runner 负责编译，产出**无签名 IPA**；下载到 Mac 后用 Sideloadly 和免费 Apple ID 签名安装。

完整步骤、Bundle ID 设置、7 天续签和排错见 **[docs/CLOUD_BUILD.md](docs/CLOUD_BUILD.md)**。

```text
GitHub Actions → ASDesk-unsigned.ipa → Sideloadly → iPhone
```

这条路线不需要付费开发者账号，但免费签名仍然 **7 天过期**。

### 本机 Xcode 构建

最短路径：

```bash
# 1. 安装 Go 1.26+ 和 gomobile（需要完整 Xcode，不是只有 Command Line Tools）
export GOPROXY=https://goproxy.cn,direct   # 国内网络建议
go install golang.org/x/mobile/cmd/gomobile@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init

# core/go.mod 已经包含 tool golang.org/x/mobile/cmd/gobind，
# 这是当前 gomobile bind 的硬性要求，不要删除。

# 2. 生成 iOS + Simulator 通用框架
cd /Users/cuishiying/csy/ashare-desk-ios
make xcframework

# 3. 打开工程
make open
```

在 Xcode：

1. 选择 `ASDesk` target → Signing & Capabilities。
2. Team 选你的 Apple ID（免费账号也可以）。
3. 把 Bundle Identifier 改成全局唯一，例如 `com.yourname.asharedesk`。
4. 连接 iPhone，选择真机，Run。

免费 Apple ID 的签名有效期是 **7 天**，到期后重连 Xcode 重新 Run。App 不需要越狱。

---

## 数据与隐私

- 日线：东方财富前复权 `push2his.eastmoney.com`，失败回退新浪前复权（原始价 ÷ `qfq.js` 因子），再回退腾讯 `web.ifzq.gtimg.cn`。
- 实时快照：腾讯 `qt.gtimg.cn`，失败回退新浪 `hq.sinajs.cn`。
- 公告/解禁：东方财富公开接口。
- 外盘：腾讯恒生、美国三大指数，仅用于风险降档。
- 所有数据请求都由 Go 内核直接发起，没有中转服务器。
- 账本和密钥只保存在本机。DeepSeek Key 可选；不配置时策略完全离线。
- App 打开 `UIFileSharingEnabled`，可在系统“文件”里备份 `ASDeskData` 目录。
- 设置页提供“导出账本备份 / 导入账本备份”，导出为单个 JSON；导入会整体覆盖当前账本。
- 每次写盘前自动把上一份 `state.json` 留为 `state.json.bak`；文件损坏时优先从备份恢复，无法恢复则保留坏文件并新建空账本，不会让 App 打不开。

---

## 重要限制

1. **没有后台常驻。** iOS 不允许普通 App 全天轮询行情。App 提供每日本地提醒（默认 15:35），并在前台交易时段每 30 秒检查一次、回到前台立即检查；盘中检查需要 App 保持在前台或点“检查现在”。App 在前台时新告警会同时显示系统通知横幅和 App 内弹窗，即使通知权限未开启也不会漏掉弹窗提醒。设置里可关闭“通知响铃”，关闭后仍显示通知和弹窗，只是不播放提示音。有持仓或挂单时，工作日 14:50 会由系统发一条“收盘前提醒”本地通知（只提醒打开 App，不携带实时信号），点击盘中/收盘前通知会直接打开盘中风控页。
2. **不接券商。** 计划、挂单、模拟盘和成交记录都是本地的，真实下单要你自己在券商 App 完成。
3. **回测有幸存者偏差。** 当前自选池不是历史成分股，退市股也不在池里。样本外验证只是把同一套规则放到后一段行情独立回放，不是参数拟合，也不预测收益。
4. **公开接口会变。** 腾讯/新浪/东方财富没有 SLA。接口失败时内核会回退缓存并标注过期，不会假装数据是新的。
5. **没有 Level-2 / 逐笔 / 分钟级信号。** 日线策略不需要，也不假装有。
6. **本机没有完整 Xcode，iOS 编译在云端验证。** 当前开发环境是 macOS + 仅 Command Line Tools。Go 内核用 `make host` 验证；iOS 工程通过 GitHub Actions 的 `macos-15-intel` runner 完整编译、校验 `Payload/ASDesk.app` 并产出无签名 IPA，可下载后用 Sideloadly 侧载。

---

## 文档

- [架构与数据流](docs/ARCHITECTURE.md)
- [交易规则与参数](docs/TRADING_RULES.md)
- [公司行为：分红、送转、配股](docs/CORPORATE_ACTIONS.md)
- [加仓与补仓设计评估](docs/ADD_POSITION_POLICY.md)
- [iOS 构建与免费账号侧载](docs/IOS_BUILD.md)
- [云端无签名 IPA + Sideloadly 安装](docs/CLOUD_BUILD.md)
