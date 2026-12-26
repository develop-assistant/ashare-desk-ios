# 架构与数据流

## 1. 总览

```
┌─────────────────────────────────────────────────────────┐
│ SwiftUI App (ios/ASDesk)                                │
│ 计划 / 持仓 / 自选 / 复盘 / 设置                         │
│ 本地通知、表单、展示、JSON 解码                          │
└───────────────────────┬─────────────────────────────────┘
                        │ 字符串 JSON（ok/message/data）
┌───────────────────────▼─────────────────────────────────┐
│ gomobile 桥接层 (core/mobile)                            │
│ 只暴露 string / bool / float64 / int 方法                │
└───────────────────────┬─────────────────────────────────┘
                        │ Go 调用
┌───────────────────────▼─────────────────────────────────┐
│ 确定性交易内核 (core/engine)                             │
│ 行情 → 指标 → 策略 → 市场状态 → 风险 → 计划 → 账本      │
│ 事件、盘中告警、模拟盘、复盘、回测、筛选                 │
└───────────────┬─────────────────────┬───────────────────┘
                │ HTTP(S)             │ 原子 JSON 文件
       腾讯 / 新浪 / 东方财富      Documents/ASDeskData
```

设计原则：

1. **决策不经过大模型。** DeepSeek 只看到已经生成的计划，只返回解释文本。
2. **主流程可离线验证。** 同一套 Go 内核由 `deskcli` 在 macOS/Linux 上运行。
3. **单写者账本。** 所有写入回内存后原子落盘，App 被杀不会留下半截 `state.json`。
4. **接口不可信。** 行情缺失、停牌、过期、涨跌停、异常都会进入数据质量检查，而不是静默补零。
5. **界面上没有“自动交易”开关。** 没有券商 API，不存在误触自动下单的路径。

---

## 2. Go 内核模块

`core/engine` 是单一 package，避免模块间循环依赖，同时保持与 Python 版模块的对应关系。

| 文件 | 职责 |
| --- | --- |
| `model.go` | `Watch/Signal/Order/Position/Trade/Plan/...` 全部 JSON 模型 |
| `settings.go` | 默认参数、字段持久化、首次安装灌入默认自选池 |
| `series.go` | K 线 Frame、排序去重、切尾、丢弃未收盘日线 |
| `indicators.go` | MA、MACD、RSI、KDJ、ATR、量比、20/60 日涨跌 |
| `market.go` | 腾讯/新浪日线与快照、缓存、外盘、批量并发加载 |
| `regime.go` | 沪深300趋势、强度、是否允许开新仓、风险系数 |
| `strategies.go` | 五种股票确定性买点与卖出规则 |
| `etf.go` | ETF/指数袖套：长期趋势跟随、回撤再平衡、独立止损 |
| `stats.go` | 策略胜率、盈亏比、期望、贝叶斯收缩、连亏冷却、健康度与衰减 |
| `lossguard.go` | 平仓回合聚合、连亏回合统计、账户冷静期与复出半仓观察 |
| `rules.go` | 板块/ST/新股涨跌停、整手与零股、T+1/T+0、ETF 费用豁免、历史费率、股息税率 |
| `corporate.go` | 现金分红、送股/转增、配股、股息税结算、公司行为摘要 |
| `risk.go` | 硬过滤、仓位倒推、组合筛选；费用/手数/涨跌停统一委托 `rules.go` |
| `quality.go` | 缺失、停牌、涨跌停、异常、过期 |
| `exits.go` | 止损、目标、时间止损、情绪单持有期、半仓处理 |
| `portfolio.go` | 板块、袖套、Beta、相关性、风险预算、单票贡献、集中度、跳空/跌停压力测试 |
| `events.go` | 东方财富公告与解禁风险 |
| `contextrisk.go` | 外盘风险降档 |
| `store.go` | JSON 账本、原子写、自选/持仓/成交/权益/计划/挂单/公司行为/KV |
| `journal.go` | 自然语言成交解析与计划一致性校验 |
| `attribution.go` | 手工成交按历史计划重新归因到原策略 |
| `stops.go` | ATR/支撑位止损建议、只允许上移 |
| `pending.go` | 待成交挂单文本与撤销 |
| `watchlist.go` | 自选池增删改、名称/板块手工维护 |
| `paper.go` | 本地模拟盘撮合、下一日挂单排队 |
| `desk.go` | 汇总决策、权益标记、连续亏损 |
| `service.go` | `Desk` 门面：Scan / Backtest / LoadState / Reset ... |
| `card.go` | 单票信号卡 |
| `report.go` | 计划、账本、回测、组合风险文本 |
| `review.go` | 复盘统计；可选 DeepSeek 解释 |
| `backtest.go` | 历史回放、成交、基准、滚动窗口、Bootstrap |
| `screener.go` | 候选筛选；默认股票池来自指数成分；`ScreenWithProgress` 回调加载/计算进度 |
| `universe.go` | 沪深300+中证500 成分获取与 7 天本地缓存 |
| `status.go` | 一屏状态 |
| `clock.go` | 固定北京时间；iOS 上 `time.Local` 会被 Go 设成 UTC |
| `calendar.go` | 交易日历、集合竞价/交易时段判断 |
| `intraday.go` | 持仓/挂单盘中告警、T+0/T+1 可卖标记、T+0 利润回吐提醒、9:25 清单 |
| `util.go` | 原子写 JSON、格式化、小工具 |

---

## 3. 一次扫描的数据流

```
用户点“生成计划”
  │
  ├─ LoadMarket
  │   ├─ 沪深300：东方财富日线优先，新浪、腾讯依次回退
  │   ├─ 自选池：并发读取缓存；不新鲜或强制刷新则按 东财 qfq → 新浪 qfq → 腾讯 qfq 拉取
  │   ├─ 收盘前丢弃当天未完成日线
  │   └─ 保存 cache/<symbol>.json
  │
  ├─ QualitySummary：缺失/停牌/涨跌停/异常/过期
  ├─ LoadOverseas：恒生、美国指数，触发外盘降档
  ├─ LoadEventRisks：公告、解禁（可选）
  ├─ Decide
  │   ├─ 市场状态（regime）→ allowNew / riskScale
  │   ├─ 持仓退出规则（exits）
  │   ├─ 五种策略信号（strategies）
  │   ├─ 赢面（Expectancy）→ 排序
  │   ├─ 硬过滤（Qualify）+ 数据质量
  │   ├─ 仓位倒推（SizeOrder）
  │   ├─ 单票/板块/总仓位/现金底线/持仓只数
  │   ├─ 组合 Beta/相关性/跳空/跌停压力
  │   └─ 生成先卖后买计划
  │
  ├─ FormatPlan：给人看的中文计划
  ├─ AutoPaper：填写上一日模拟单，挂下一日条件单
  └─ 写入 state.json + cache
```

**重要：** 扫描日收盘后生成“下一交易日”计划。买入参考价来自扫描日收盘，开盘偏离超过 `max_gap` 就放弃。卖出不受这个偏离限制。

---

## 4. 行情接口

### 日线

主源为东方财富**前复权**日线，失败依次回退新浪前复权、腾讯前复权。三者的最新收盘价一致，历史复权价只有很小的基准差。

东方财富（主源）：

```
https://push2his.eastmoney.com/api/qt/stock/kline/get?secid=1.600938&klt=101&fqt=1&beg=0&end=20500101&lmt=10000
```

`secid` 上海为 `1.`、深圳/北证为 `0.`；`fqt=1` 表示前复权。返回 `data.klines`，每行 `日期,开,收,高,低,成交量(股),成交额(元),...`。

新浪（回退，原始价 ÷ 前复权因子）：

```
https://money.finance.sina.com.cn/quotes_service/api/json_v2.php/CN_MarketData.getKLineData?symbol=sh600938&scale=240&ma=no&datalen=1023
https://finance.sina.com.cn/realstock/company/sh600938/qfq.js
```

`getKLineData` 返回的是**不复权**原始价，必须用 `qfq.js` 里的因子（`data[].f`）按“不晚于交易日”的最近一次因子相除，才得到前复权价。成交量单位是股。指数不做复权。

腾讯（最后回退）：

```
https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=sh600938,day,,2026-12-01,641,qfq
```

行格式：`[date, open, close, high, low, volume(手)]`，成交量 ×100 换算成股。单次最多返回约 641 根，Go 会用最早日期继续向前翻页，最多 8 页。

### 实时快照

腾讯：

```
https://qt.gtimg.cn/q=sh600938,sz002236
```

关键字段：`3` 现价、`4` 昨收、`5` 今开、`6` 成交量、`30` 时间、`33` 最高、`34` 最低、`37` 成交额（万元）。

新浪回退：

```
https://hq.sinajs.cn/list=sh600938,sz002236
```

字段：`1` 今开、`2` 昨收、`3` 现价、`4` 最高、`5` 最低、`8` 成交量、`9` 成交额。

### 事件

- 公告：`np-anotice-stock.eastmoney.com/api/security/ann`
- 解禁：`datacenter-web.eastmoney.com/api/data/v1/get?...RPT_LIFT_STAGE...`

事件是风险减分项，不是买卖信号来源。

### 失败策略

1. 日线请求失败：使用本地旧缓存，质量检查标记过期。
2. 新浪因子请求失败：该源视为失败，继续回退腾讯；不会用未复权价喂指标。
3. 快照全失败：盘中检查直接提示“本轮不告警”，不拿日线假装实时。
4. 沪深300：东财失败用新浪 `sh000300`，再失败用腾讯；都失败才拒绝生成计划（“今天不做计划”）。
5. 指数缓存缺失：交易日历退回工作日减固定假日。

---

## 5. 持久化

数据目录由 iOS 传入 `Documents/ASDeskData`：

```
ASDeskData/
├── settings.json          资金、风险、提醒、可选 DeepSeek
├── settings.json.bak      上一次设置备份
├── state.json             账本与运行状态
├── state.json.bak         上一次账本备份
├── state.undo.json        最近一次成交/持仓修正前的快照
├── cache/
│   ├── 000300.json        指数日线
│   ├── 002236.json        个股日线
│   └── ...
```

`state.json` 包含：

- `watchlist` 自选池
- `positions` 持仓
- `trades` 成交
- `account` 现金/峰值/单日盈亏/连亏
- `equity` 每日权益曲线
- `plans` 最近 200 份计划
- `pending_orders` 本地模拟挂单
- `corporate_actions` 公司行为历史（分红、送转、配股）
- `kv` 告警去重、启动标记等
- `watchlist_seeded` 首次灌入标记

所有写入使用：

1. 写带随机后缀的临时文件（`*.tmp-*`）并调用 `fsync`，避免后台筛选与扫描同时写缓存时争用同一临时文件；
2. 覆盖前把上一份文件复制为 `*.bak`；
3. 用 `os.Rename` 原子替换目标文件；
4. 目录项也尽量 `fsync`。

读取 `state.json` 失败时：先把坏文件改名为 `state.json.corrupt-时间戳`，再尝试 `state.json.bak`；备份也不可用时才新建空账本，并在首屏提示用户。`settings.json` 同理。账本不会因为一份坏 JSON 而无法启动。

设置页的“导出账本备份”把 `state` + `settings` 打成单个 JSON；“导入账本备份”整体替换账本与设置。`state.undo.json` 保存最近一次买入/卖出/持仓修正前的完整快照，用于“撤销上一笔”。

没有 SQLite，没有 Core Data，没有云端同步。

---

## 6. 交易日历与盘中

`clock.go`：

- iOS 上的 Go 运行时会把 `time.Local` 强制设为 UTC（`zoneinfo_ios.go`）。
- `engine.init()` 把 `time.Local` 固定为 UTC+8。
- 所有“现在”都通过 `engine.Now()` 获取北京时间，避免交易日期、集合竞价、交易时段和计划落盘时间错一天。

`calendar.go`：

- 周末永远false。
- 优先从 `cache/000300.json` 的日线日期提取真实交易日；缓存覆盖范围内，缺哪天就说明哪天休市。
- 缓存范围外使用工作日减固定假日兜底。
- 集合竞价：09:15–09:25。
- 交易时段：09:15–11:30、13:00–15:00。

`intraday.go` 只在以下情况提醒：

- 持仓触及止损；接近跌停时提示“可能卖不出”。
- 持仓达到目标。
- 距止损不足 1%。
- T+0 ETF 利润回吐提醒：盘中最高相对成本曾浮盈至少 1%，现价从日内高点回吐一半以上且未触及止损；只提醒上移止损/保护利润。
- 买单开盘偏离参考价超过 `max_gap`，或接近涨停。
- 卖单接近跌停，或触及挂单止损。
- 9:25 集合竞价清单。

每条告警带 `t0`、`sellable_today`、`risk_class`：T+0 当日可卖会明确提示可当日手动处理，T+1 当天买入不可卖会提示按收盘确认、下一交易日处理。系统仍按收盘价确认止损/目标，不因 T+0 自动改成盘中止损；跨境权益 ETF 的实时外盘数据未接入，不伪造实时外盘信号。

同一交易日、同一标的、同一类告警只记一次，存于 `state.json` 的 `kv`。

iOS 无法后台常驻，所以：

- 前台交易时段（北京时间 9:15–11:30、13:00–15:00，周一至周五）每 30 秒检查一次；非交易时段不发起盘中请求。首次加载完成、回到前台立即检查一次（8 秒节流、同一时间只允许一轮检查）。
- 每日本地通知（默认 15:35，可改）提醒打开 App 生成下一交易日计划。
- 有新的 `fresh` 告警或 9:25 清单时：系统本地通知按高价值优先级汇总（止损/跌停/卖单止损 > T+0 利润保护 > 接近止损/目标 > 挂单提示），最多列 3 条并提示剩余数量；同时 App 内弹出提醒，通知权限未开启时也不漏。
- `AppNotificationDelegate` 实现 `willPresent`，App 在前台时系统通知也会显示横幅并按设置响铃；首次启动在权限未决定时自动请求一次通知授权。
- 设置里的 `notification_sound`（默认开启）控制每日提醒和盘中告警的提示音；关闭后仍显示系统横幅和 App 内弹窗，只是不响铃（系统静音/专注模式仍会覆盖）。
- 仍受 iOS 限制：App 切到后台/锁屏后轮询停止，无法产生实时盘中通知；回到前台后立即检查并补发尚未去重的新告警。本地通知只是提醒，不自动下单、不改账本。
- 打开 App 后可手动“检查现在”。

---

## 7. gomobile 桥接

`core/mobile/mobile.go`：

- `ASMobileNewMobile(dataDir, &error)` 打开账本（gomobile 生成名 = 前缀 `AS` + 包名 `mobile` + 类型名 `Mobile`）。
- 方法只使用 gomobile 支持的类型：`string/bool/int/float64`。
- 返回统一 JSON：

```json
{"ok": true, "message": "可选", "data": { ... }}
{"ok": false, "message": "错误原因"}
```

这样 Swift 端不需要处理 Go 结构体的内存和生命周期，也不会受 gomobile 泛型限制。

`gomobile bind` 生成的是静态 XCFramework（`.a`），所以 Xcode 只链接、不嵌入。`core/go.mod` 里的 `tool golang.org/x/mobile/cmd/gobind` 是当前 `gomobile bind` 的硬性依赖。

App 端的 `Bridge.swift` 负责：

- 用 `JSONDecoder.keyDecodingStrategy = .convertFromSnakeCase` 解码。
- 把错误消息转成 `BridgeError`。
- 所有 Go 调用放到后台队列，主线程只更新 SwiftUI 状态。

### 7.1 候选筛选后台任务与进度

- 同步的 `Screen` 继续供 CLI/测试使用；App 使用 `StartScreen(...)` 启动后台任务，立即返回；`ScreenPoll()` 返回当前阶段、`done/total`、百分比，完成后附带 `result/text/error`。
- 进度阶段：`preparing` → `universe`（指数成分/自定义代码）→ `loading`（自选池与候选日线合并加载，统一计数）→ `evaluating` → 可选 `events` → `done`。百分比单调递增。
- 后台筛选不占用 `Mobile.mu` 全局桥接锁，也不设置 SwiftUI 的全局 `busy` 遮罩；筛选期间仍可切换 Tab、查看持仓/自选、刷新行情或保存设置。筛选在开始时快照设置和自选池，期间设置变更不影响本轮结果。
- Swift `AppModel` 每 0.4 秒轮询一次进度；关闭筛选页后任务继续，重新打开可看到进度/结果。重复点击开始不会启动第二个任务。
- 行情缓存文件写入使用唯一临时文件 + 原子重命名，筛选与扫描并发写同一标的缓存不会损坏文件。
- 这是 App 进程内的后台任务，不是 iOS 系统后台任务：App 切到后台会被系统挂起，无法保证后台常驻完成；回到前台后继续轮询和任务。退出 App 会丢失未完成的筛选任务。

---

## 8. 回测

`backtest.go` 使用与实盘计划相同的策略、风险、退出和费用模型：

- 信号在收盘后产生；
- 下一交易日开盘成交；
- 买入/卖出都计算佣金、印花税、过户费和滑点；
- 涨停买不到、跌停卖不出；
- 记录未成交原因；
- 基准为沪深300；
- 输出权益曲线、最大回撤、夏普、卡玛、滚动窗口、Bootstrap、上涨/下跌捕获率；
- 默认按 70/30 切分样本内/样本外，两段独立开仓回放；样本外保留指标历史，只从切分日之后评估；
- 样本外明显走弱时标记 `degraded`，只提示降权，不自动改参数。

限制：

- 使用当前自选池，存在幸存者偏差。
- 没有历史成分股、退市股、停牌重组细节。
- 策略参数没有拟合，样本外验证的是规则稳定性，不是机器学习训练/测试。
- 不应该用回测结果直接推未来收益。

## 8.1 组合风险仪表盘

`PortfolioDashboard` 用真实持仓（不含未成交计划单）计算：

- 名义止损风险与预算 `portfolio_risk_budget`；
- 单票仓位、止损距离、风险金额、风险贡献、Beta；
- 60 日收益率高相关簇与 `cluster_max_pct` 合并敞口上限；
- 单票占 20 日平均成交额比例与 `liquidity_max_pct` 流动性上限；
- 集中度 HHI 与有效持仓数；
- 股票/ETF 袖套暴露；
- 行业暴露、相关性、跌停/跳空压力；
- 回撤分档、现金底线和所有预警。

仪表盘只读，不修改账本，也不生成订单。

## 8.2 ETF/指数袖套

`IsFundSymbol` 识别场内基金，`SleeveOf` 把标的分为 `stock` / `etf`。ETF 不套用个股的趋势突破、洗盘和情绪修复，而是：

- `etf_trend`：长期均线多头、20 日动量为正时顺势；
- `etf_rebalance`：长期趋势未破、短期回撤到区间下沿并止跌时再平衡；
- 独立设置 `etf_max_pct`、`etf_max_positions`、`etf_risk_scale`；
- T+0/T+1、整手、免印花税/过户费仍由 `rules.go` 统一处理。

---

## 9. 安全边界

- App 没有券商 API、没有自动下单、没有云函数。
- 模拟盘和真实账本分离；挂单只是本地条件单。
- 强制记账 `force` 会绕过“计划一致性”检查，但仍受持仓只数、现金和组合约束（部分约束在 force 下放宽），且会留下“强制手工买入”记录。
- DeepSeek Key 可选，只用于解释；请求内容不包含密钥，响应不参与决策。
- 研究工具，不构成投资建议。
