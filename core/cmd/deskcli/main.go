// deskcli 在 macOS / Linux 上验证 Go 内核，不依赖 iOS 模拟器或 Xcode。
//
// 所有交易决策仍由 engine 包完成；CLI 只做参数解析与文本展示。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cuishiying/ashare-desk-ios/core/engine"
)

func main() {
	dataDir := defaultDataDir()
	if env := strings.TrimSpace(os.Getenv("ASDESK_DATA")); env != "" {
		dataDir = env
	}
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		return
	}
	if args[0] == "-data" || args[0] == "--data" {
		if len(args) < 2 {
			fatal("缺少 -data 目录")
		}
		dataDir = args[1]
		args = args[2:]
	}
	if len(args) == 0 {
		usage()
		return
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage()
		return
	}
	desk, err := engine.NewDesk(dataDir)
	if err != nil {
		fatal(err.Error())
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "scan":
		fs := flag.NewFlagSet("scan", flag.ExitOnError)
		refresh := fs.Bool("refresh", false, "强制刷新行情")
		autoPaper := fs.Bool("auto-paper", true, "自动填写模拟盘并挂下一日计划单")
		events := fs.Bool("events", true, "检查公告/解禁事件")
		explain := fs.Bool("explain", false, "调用可选 DeepSeek 解释计划")
		mock := fs.Bool("mock", false, "使用缓存离线演示")
		symbols := fs.String("symbols", "", "只扫描这些代码，逗号分隔")
		_ = fs.Parse(rest)
		plan, text, err := desk.Scan(engine.ScanOptions{
			Refresh: *refresh, Symbols: splitSymbols(*symbols), AutoPaper: *autoPaper,
			UseEvents: *events, Explain: *explain, Mock: *mock,
		})
		if err != nil {
			fatal(err.Error())
		}
		fmt.Println(text)
		if plan.AINote != "" {
			fmt.Println("\n【模型解释】" + plan.AINote)
		}
	case "status":
		fmt.Println(desk.Status().Text)
	case "book":
		store := desk.Store()
		fmt.Println(engine.FormatBook(store.Positions(), store.Trades(100)))
	case "review":
		fmt.Println(desk.Review().Text)
	case "plan":
		latest, ok := desk.Store().LatestPlan()
		if !ok {
			fmt.Println("还没有计划。运行 deskcli scan。")
			return
		}
		fmt.Println(latest.Text)
	case "pending":
		fmt.Println(engine.FormatPending(desk.Store()))
	case "cancel":
		query := strings.Join(rest, " ")
		msg, err := desk.CancelPending(query)
		out(msg, err)
	case "stop":
		if len(rest) == 0 {
			fatal("用法：deskcli stop 002236 [新止损价]")
		}
		price := 0.0
		if len(rest) > 1 {
			price, err = strconv.ParseFloat(rest[1], 64)
			if err != nil {
				fatal("止损价格式不对")
			}
		}
		msg, err := desk.SetStop(rest[0], price)
		out(msg, err)
	case "advice":
		if len(rest) == 0 {
			fatal("用法：deskcli advice 002236")
		}
		_, text, err := desk.StopAdvice(rest[0])
		out(text, err)
	case "target":
		if len(rest) == 0 {
			fatal("用法：deskcli target 002236")
		}
		_, text, err := desk.TargetAdvice(rest[0])
		out(text, err)
	case "adopt":
		if len(rest) == 0 {
			fatal("用法：deskcli adopt 002236")
		}
		msg, err := desk.AdoptTargetAdvice(rest[0])
		out(msg, err)
	case "intraday":
		fs := flag.NewFlagSet("intraday", flag.ExitOnError)
		auction := fs.Bool("auction", false, "输出 9:25 集合竞价清单")
		mock := fs.Bool("mock", false, "用最后日线模拟报价")
		force := fs.Bool("force", false, "休市也执行检查")
		_ = fs.Parse(rest)
		result := desk.Intraday(engine.IntradayOptions{Auction: *auction, Mock: *mock, Force: *force})
		fmt.Println(result.Text)
	case "backtest":
		fs := flag.NewFlagSet("backtest", flag.ExitOnError)
		years := fs.Float64("years", 2, "回测年数")
		start := fs.String("start", "", "开始日期 2006-01-02")
		end := fs.String("end", "", "结束日期 2006-01-02")
		refresh := fs.Bool("refresh", false, "强制刷新行情")
		_ = fs.Parse(rest)
		_, text, err := desk.RunBacktest(*years, *start, *end, *refresh)
		out(text, err)
	case "screen":
		fs := flag.NewFlagSet("screen", flag.ExitOnError)
		symbols := fs.String("symbols", "", "候选代码，逗号分隔")
		days := fs.Int("days", 0, "回看交易日")
		top := fs.Int("top", 10, "保留候选数")
		limit := fs.Int("limit", 0, "观察池上限")
		refresh := fs.Bool("refresh", false, "强制刷新行情")
		_ = fs.Parse(rest)
		result, err := desk.Screen(engine.ScreenOptions{
			Symbols: splitSymbols(*symbols), Days: *days, Top: *top, Limit: *limit, Refresh: *refresh,
		})
		if err != nil {
			fatal(err.Error())
		}
		fmt.Println(engine.FormatScreen(result))
	case "card":
		if len(rest) == 0 {
			fatal("用法：deskcli card 002236")
		}
		card, err := desk.Card(strings.Join(rest, " "), true)
		if err != nil {
			fatal(err.Error())
		}
		fmt.Println(card.Text)
	case "log":
		if len(rest) == 0 {
			fatal("用法：deskcli log \"买了 002236 100股 12.34 止损 11.80\"")
		}
		msg, err := desk.RecordText(strings.Join(rest, " "), false)
		out(msg, err)
	case "watch":
		if len(rest) == 0 {
			fmt.Println(engine.WatchlistText(desk.Watchlist(), desk.Settings().MaxWatchlist))
			return
		}
		msg, handled, err := engine.WatchCommand(desk.Store(), desk.Settings().MaxWatchlist, strings.Join(rest, " "))
		if err != nil {
			fatal(err.Error())
		}
		if !handled {
			fatal("不是可识别的自选指令")
		}
		fmt.Println(msg)
	case "add":
		if len(rest) < 2 {
			fatal("用法：deskcli add 002236 大华股份 AI视觉 [sh|sz|bj]")
		}
		exchange := ""
		if len(rest) > 3 {
			exchange = rest[3]
		}
		msg, err := engine.AddWatch(desk.Store(), desk.Settings().MaxWatchlist, rest[0], rest[1], rest[2], exchange)
		out(msg, err)
	case "update":
		if len(rest) < 2 {
			fatal("用法：deskcli update 002236 新名称 [板块] [交易所]")
		}
		sector, exchange := "", ""
		if len(rest) > 2 {
			sector = rest[2]
		}
		if len(rest) > 3 {
			exchange = rest[3]
		}
		msg, err := engine.UpdateWatch(desk.Store(), rest[0], rest[1], sector, exchange)
		out(msg, err)
	case "delete":
		if len(rest) == 0 {
			fatal("用法：deskcli delete 002236")
		}
		msg, err := engine.DeleteWatch(desk.Store(), rest[0])
		out(msg, err)
	case "settings":
		raw, _ := json.MarshalIndent(desk.Settings(), "", "  ")
		fmt.Println(string(raw))
	case "settings-set":
		if len(rest) == 0 {
			fatal("用法：deskcli settings-set '{\"capital\":200000}'")
		}
		settings, err := desk.ApplySettingsJSON(strings.Join(rest, " "))
		if err != nil {
			fatal(err.Error())
		}
		raw, _ := json.MarshalIndent(settings, "", "  ")
		fmt.Println(string(raw))
	case "quotes":
		quotes := desk.RefreshQuotes()
		raw, _ := json.MarshalIndent(quotes, "", "  ")
		fmt.Println(string(raw))
	case "calendar":
		s := desk.Settings()
		fmt.Printf("今天交易日：%v，交易时段：%v，集合竞价：%v\n",
			engine.IsTradingDay(s, nowTime()), engine.IsMarketSession(nowTime()), engine.IsAuctionTime(nowTime()))
	case "reset":
		if err := desk.Reset(); err != nil {
			fatal(err.Error())
		}
		fmt.Println("已清空账本并恢复默认自选池。")
	default:
		usage()
	}
}

func defaultDataDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "ASDesk")
	}
	return "./data"
}

func splitSymbols(csv string) []string {
	out := []string{}
	for _, item := range strings.Split(csv, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func out(message string, err error) {
	if err != nil {
		if message != "" {
			fmt.Fprintln(os.Stderr, message)
		}
		fatal(err.Error())
	}
	fmt.Println(message)
}

func fatal(message string) {
	fmt.Fprintln(os.Stderr, "错误："+message)
	os.Exit(1)
}

func usage() {
	fmt.Print(`A股操盘台 Go 内核 CLI（不联网交易，只生成计划与账本）

用法：deskcli [-data 目录] 命令 [参数]

命令：
  scan        扫描并生成下一交易日计划
  status      账户与计划一屏状态
  book        持仓和最近成交
  review      策略复盘
  plan        最新计划原文
  pending     待成交模拟挂单
  cancel      撤本地挂单：cancel 002236 / cancel #12 / cancel 全部
  stop        人工上移止损：stop 002236 12.30（省略价格则用建议价）
  advice      查看止损建议：advice 002236
  target      查看科学止盈建议：target 002236
  adopt       采用止盈建议并上移止损：adopt 002236
  intraday    盘中风控检查（--auction --mock --force）
  backtest    历史回测（--years 2 --start --end --refresh）
  screen      筛选（--symbols --days --top --limit --refresh）
  card        单票信号卡：card 002236
  log         自然语言记账：log "买了 002236 100股 12.34 止损 11.80"
  watch       自选文本指令 / 查看自选
  add         添加自选：add 002236 大华股份 AI视觉
  update      修改自选
  delete      删除自选
  settings    打印设置
  settings-set 用 JSON patch 修改设置
  quotes      实时快照
  calendar    今天交易日/时段
  reset       清空账本
`)
}

func nowTime() (t time.Time) { return time.Now() }
