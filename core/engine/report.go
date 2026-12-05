package engine

import (
	"fmt"
	"math"
	"strings"
)

const abandonGap = 0.015

func rMultiple(price, stop, target float64) float64 {
	risk := price - stop
	if risk <= 0 {
		return 0
	}
	return (target - price) / risk
}

func planConclusion(plan Plan) string {
	buys, sells := len(plan.Entries), len(plan.Exits)
	if buys > 0 || sells > 0 {
		riskCash := 0.0
		for _, order := range plan.Entries {
			riskCash += order.RiskCash
		}
		riskPct := 0.0
		if plan.Equity > 0 {
			riskPct = riskCash / plan.Equity * 100
		}
		rules := []string{}
		if buys > 0 {
			rules = append(rules, fmt.Sprintf("买单开盘偏离参考价超过 %.1f%% 就放弃", abandonGap*100))
		}
		if sells > 0 {
			rules = append(rules, "卖单跌停卖不出继续排队")
		}
		tail := ""
		if len(rules) > 0 {
			tail = strings.Join(rules, "；") + "。"
		}
		return fmt.Sprintf("明天 %d 买 %d 卖；总价格风险约 ¥%.0f（权益 %.2f%%）。%s", buys, sells, riskCash, riskPct, tail)
	}
	if !plan.AllowNew {
		reason := plan.MarketText
		if len(plan.Blocked) > 0 {
			reason = plan.Blocked[0]
		}
		return "明天不操作：" + reason
	}
	return "明天不操作。没有符合条件的买点，空仓是允许的结果。"
}

// AuctionLines 9:25 集合竞价清单。
func AuctionLines(plan Plan) []string {
	lines := []string{}
	for _, order := range plan.Entries {
		high := order.RefPrice * (1 + abandonGap)
		low := order.RefPrice * (1 - abandonGap)
		lines = append(lines, fmt.Sprintf("%s(%s) 买：高于 %.2f 或低于 %.2f 放弃；接近涨停也不追",
			order.Name, order.Symbol, high, low))
	}
	for _, order := range plan.Exits {
		stop := "计划止损"
		if order.Stop > 0 {
			stop = fmt.Sprintf("%.2f", order.Stop)
		}
		lines = append(lines, fmt.Sprintf("%s(%s) 卖：止损 %s；跌停卖不出继续排队，止损不撤",
			order.Name, order.Symbol, stop))
	}
	return lines
}

func ptrText(v *float64, digits int) string {
	if v == nil {
		return "—"
	}
	if digits == 1 {
		return fmt.Sprintf("%.1f", *v)
	}
	return fmt.Sprintf("%.2f", *v)
}

// FormatPortfolio 组合风险文本。
func FormatPortfolio(risk PortfolioRisk) []string {
	if risk.Equity <= 0 && len(risk.Sectors) == 0 {
		return nil
	}
	lines := []string{"【组合风险】"}
	lines = append(lines, fmt.Sprintf("总仓位 %.1f%%  现金 %.1f%%  Beta %s",
		risk.GrossPct, risk.CashPct, ptrText(risk.Beta, 2)))
	if risk.CorrAvg != nil {
		line := fmt.Sprintf("持仓平均相关性 %.2f", *risk.CorrAvg)
		if risk.CorrPair != "" {
			line += "，最高 " + risk.CorrPair
		}
		lines = append(lines, line)
	}
	lines = append(lines, fmt.Sprintf("名义止损风险 ¥%.0f（%.1f%%）；跌停情景 ¥%.0f（%.1f%%），差额 ¥%.0f",
		risk.NominalRisk, risk.NominalPct, risk.ActualRisk, risk.ActualPct, math.Max(risk.ActualRisk-risk.NominalRisk, 0)))
	if risk.RiskBudget > 0 {
		lines = append(lines, fmt.Sprintf("风险预算 ¥%.0f（%.1f%%），已用 %.1f%%，剩余 ¥%.0f",
			risk.RiskBudget, risk.RiskBudgetPct, risk.RiskUsedPct, risk.RiskAvailable))
	}
	lines = append(lines, fmt.Sprintf("跳空 %.1f%% 情景亏损 ¥%.0f（%.1f%% 权益）",
		risk.GapScenarioPct, risk.GapRisk, risk.GapPct))
	if risk.TopName != "" {
		lines = append(lines, fmt.Sprintf("最大单票 %s 占 %.1f%%；有效持仓 %.1f 只（集中度 HHI %.3f）",
			risk.TopName, risk.TopWeightPct, risk.EffectiveN, risk.HHI))
	}
	if len(risk.Sleeves) > 0 {
		parts := []string{}
		for _, row := range risk.Sleeves {
			parts = append(parts, fmt.Sprintf("%s %.1f%%（上限 %.0f%%，%d 只）",
				row.Name, row.Pct, row.LimitPct, row.Count))
		}
		lines = append(lines, "袖套："+strings.Join(parts, "；"))
	}
	if len(risk.Clusters) > 0 {
		parts := []string{}
		for _, row := range risk.Clusters {
			parts = append(parts, fmt.Sprintf("%s %.1f%%（上限 %.0f%%）",
				strings.Join(row.Names, "/"), row.Pct, row.LimitPct))
		}
		lines = append(lines, "高相关簇："+strings.Join(parts, "；"))
	}
	if len(risk.Sectors) > 0 {
		parts := []string{}
		for i, row := range risk.Sectors {
			if i >= 4 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %.1f%%", row.Sector, row.Pct))
		}
		lines = append(lines, "板块："+strings.Join(parts, "；"))
	}
	if len(risk.StressRows) > 0 {
		top := risk.StressRows[0]
		lines = append(lines, fmt.Sprintf("最大跌停暴露：%s(%s) ¥%.0f（%s）", top.Name, top.Symbol, top.LimitLoss, top.Kind))
	}
	if len(risk.Positions) > 0 {
		lines = append(lines, "单票风险贡献：")
		for i, row := range risk.Positions {
			if i >= 6 {
				break
			}
			beta := "—"
			if row.Beta != nil {
				beta = fmt.Sprintf("%.2f", *row.Beta)
			}
			line := fmt.Sprintf("- %s(%s) %s 仓位 %.1f%%，止损风险 ¥%.0f（占组合 %.1f%%），Beta %s",
				row.Name, row.Symbol, row.Kind, row.WeightPct, row.RiskCash, row.RiskSharePct, beta)
			if row.AvgAmount > 0 {
				line += fmt.Sprintf("，占均额 %.1f%%", row.LiquidityPct)
			}
			lines = append(lines, line)
		}
	}
	for _, item := range risk.Events {
		lines = append(lines, "事件："+item)
	}
	for _, item := range risk.Warnings {
		lines = append(lines, "⚠️ "+item)
	}
	return lines
}

// FormatPlan 把计划写成可以照着执行的文本。
func FormatPlan(plan Plan) string {
	lines := []string{
		fmt.Sprintf("操盘台  行情日 %s  生成于 %s", plan.AsOf, plan.GeneratedAt),
		"【结论】" + planConclusion(plan),
		"执行时点：下一交易日开盘。这不是已经发出的委托。",
		"大盘：" + plan.MarketText,
		fmt.Sprintf("权益 ¥%.0f  现金 ¥%.0f  回撤 %.1f%%  风险系数 %.2f",
			plan.Equity, plan.Cash, plan.Drawdown*100, plan.RiskScale),
		"",
		"【先卖】",
	}
	if len(plan.Exits) == 0 {
		lines = append(lines, "无")
	}
	for _, order := range plan.Exits {
		lines = append(lines, fmt.Sprintf("卖出 %s(%s) %d 股，参考价 %.2f。%s",
			order.Name, order.Symbol, order.Qty, order.RefPrice, order.Reason))
		lines = append(lines, "   跌停卖不出继续排队，止损不撤。")
	}
	if len(plan.HoldingsAdvice) > 0 {
		lines = append(lines, "", "【持仓跟踪与动态建议】")
		for _, adv := range plan.HoldingsAdvice {
			curr := "未设"
			if adv.Current > 0 {
				curr = fmt.Sprintf("%.2f", adv.Current)
			}
			move := "维持"
			if adv.Current <= 0 {
				move = "建议新设"
			} else if adv.Suggested > adv.Current+0.009 {
				move = fmt.Sprintf("建议上移(+%.2f)", adv.Suggested-adv.Current)
			}
			lines = append(lines, fmt.Sprintf("- %s(%s) 现价 %.2f | 止损: 当前 %s ➜ 建议 %.2f (%s) | 20日支撑 %.2f (ATR %.2f)",
				adv.Name, adv.Symbol, adv.Price, curr, adv.Suggested, move, adv.Support, adv.ATR))
			lines = append(lines, "  策略指引: "+adv.Reason)
		}
	}
	lines = append(lines, "", "【再买】")
	if len(plan.Entries) == 0 {
		lines = append(lines, "无")
	}
	totalRisk := 0.0
	for i, order := range plan.Entries {
		multiple := rMultiple(order.RefPrice, order.Stop, order.Target)
		stopPct := (order.Stop - order.RefPrice) / order.RefPrice
		totalRisk += order.RiskCash
		lines = append(lines, fmt.Sprintf("%d. %s(%s)  %s  %s  赢面 %.0f",
			i+1, order.Name, order.Symbol, StrategyLabel(order.Strategy), order.Sector, order.EV))
		lines = append(lines, fmt.Sprintf("   下一开盘附近买 %d 股，参考价 %.2f，约占权益 %.1f%%",
			order.Qty, order.RefPrice, order.PositionPct))
		lines = append(lines, fmt.Sprintf("   止损 %.2f（%.1f%%）  目标 %.2f  盈亏比 %.1f",
			order.Stop, stopPct*100, order.Target, multiple))
		lines = append(lines, fmt.Sprintf("   价格风险约 ¥%.0f，不含手续费。逻辑：%s", order.RiskCash, order.Reason))
		high := order.RefPrice * (1 + abandonGap)
		low := order.RefPrice * (1 - abandonGap)
		lines = append(lines, fmt.Sprintf("   放弃价：开盘高于 %.2f 或低于 %.2f 不买。", high, low))
		if order.RiskNote != "" {
			lines = append(lines, "   风控："+order.RiskNote)
		}
	}
	if len(plan.Entries) > 0 {
		lines = append(lines, fmt.Sprintf("合计 %d 笔，价格风险约 ¥%.0f。", len(plan.Entries), totalRisk))
	}
	auction := AuctionLines(plan)
	lines = append(lines, "", "【9:25 清单】")
	if len(auction) > 0 {
		for _, item := range auction {
			lines = append(lines, "- "+item)
		}
	} else {
		lines = append(lines, "无挂单，9:25 不需要操作。")
	}
	if portfolio := FormatPortfolio(plan.Portfolio); len(portfolio) > 0 {
		lines = append(lines, "")
		lines = append(lines, portfolio...)
	}
	if len(plan.Blocked) > 0 {
		lines = append(lines, "", "【没通过】")
		for i, item := range plan.Blocked {
			if i >= 12 {
				break
			}
			lines = append(lines, "- "+item)
		}
		if len(plan.Blocked) > 12 {
			lines = append(lines, fmt.Sprintf("- 其余 %d 条略", len(plan.Blocked)-12))
		}
	}
	if len(plan.Notes) > 0 {
		lines = append(lines, "", "【纪律】")
		for _, item := range plan.Notes {
			lines = append(lines, "- "+item)
		}
	}
	if plan.AINote != "" {
		lines = append(lines, "", plan.AINote)
	}
	lines = append(lines, "", "研究工具，不构成投资建议。亏了算使用人的。")
	return strings.Join(lines, "\n")
}

// FormatBook 持仓与最近成交文本。
func FormatBook(positions []Position, trades []Trade) string {
	lines := []string{"【持仓】"}
	if len(positions) == 0 {
		lines = append(lines, "空仓")
	}
	for _, pos := range positions {
		price := pos.LastPrice
		if price <= 0 {
			price = pos.AvgCost
		}
		value := price * float64(pos.Qty)
		lines = append(lines, fmt.Sprintf("%s(%s) %d股 成本 %.2f 止损 %.2f 目标 %.2f 市值约 ¥%.0f",
			pos.Name, pos.Symbol, pos.Qty, pos.AvgCost, pos.Stop, pos.Target, value))
	}
	lines = append(lines, "", "【最近成交】")
	if len(trades) == 0 {
		lines = append(lines, "无")
	}
	for i, item := range trades {
		if i >= 10 {
			break
		}
		pnl := ""
		if item.Pnl != nil {
			pnl = fmt.Sprintf(" 盈亏 %.0f", *item.Pnl)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s %d股 @ %.2f%s", item.TS, item.Side, item.Name, item.Qty, item.Price, pnl))
	}
	return strings.Join(lines, "\n")
}

// FormatBacktest 回测结果文本。
func FormatBacktest(result BacktestResult) string {
	lines := []string{
		"回测结果（信号日收盘产生，下一交易日开盘成交，已扣佣金、印花税、过户费和滑点）",
		fmt.Sprintf("起始 ¥%.0f  结束 ¥%.0f", result.StartCash, result.FinalEquity),
	}
	ret := result.TotalReturn()
	ann := result.Annualized()
	annText := ""
	if ann != nil {
		annText = fmt.Sprintf("  折合年化 %.1f%%", *ann*100)
	}
	lines = append(lines, fmt.Sprintf("区间收益 %.1f%%%s  最大回撤 %.1f%%", ret*100, annText, result.MaxDrawdown*100))
	if sharpe := result.Sharpe(); sharpe != nil {
		line := fmt.Sprintf("夏普 %.2f", *sharpe)
		if calmar := result.Calmar(); calmar != nil {
			line += fmt.Sprintf("  卡玛 %.2f", *calmar)
		}
		lines = append(lines, line)
	}
	if len(result.BenchmarkCurve) > 0 {
		lines = append(lines, fmt.Sprintf("基准沪深300 %.1f%%  超额 %+.1f%%",
			result.BenchmarkReturn*100, (ret-result.BenchmarkReturn)*100))
	}
	if result.UpCapture != nil || result.DownCapture != nil {
		up, down := "—", "—"
		if result.UpCapture != nil {
			up = fmt.Sprintf("%.0f%%", *result.UpCapture*100)
		}
		if result.DownCapture != nil {
			down = fmt.Sprintf("%.0f%%", *result.DownCapture*100)
		}
		lines = append(lines, fmt.Sprintf("上涨捕获 %s  下跌捕获 %s（下跌捕获越低越好）", up, down))
	}
	closed := result.Closed()
	winRate := 0.0
	if len(closed) > 0 {
		winRate = float64(result.Wins()) / float64(len(closed)) * 100
	}
	lines = append(lines, fmt.Sprintf("平仓 %d 笔  盈利 %d  亏损 %d  胜率 %.1f%%",
		len(closed), result.Wins(), result.Losses(), winRate))
	if len(closed) > 0 {
		wins, losses, total := 0.0, 0.0, 0.0
		for _, item := range closed {
			if item.Pnl == nil {
				continue
			}
			total += *item.Pnl
			if *item.Pnl > 0 {
				wins += *item.Pnl
			} else {
				losses += math.Abs(*item.Pnl)
			}
		}
		factor := "∞"
		if losses > 0 {
			factor = fmt.Sprintf("%.2f", wins/losses)
		}
		lines = append(lines, fmt.Sprintf("盈亏金额比 %s  合计盈亏 ¥%.0f", factor, total))
	}
	stats := BacktestStrategyStats(result.Trades)
	if len(stats) > 0 {
		lines = append(lines, "", "【分策略】")
		for _, row := range stats {
			factor := "∞"
			if math.IsInf(row.ProfitFactor, 0) {
				factor = "∞"
			} else {
				factor = fmt.Sprintf("%.2f", row.ProfitFactor)
			}
			lines = append(lines, fmt.Sprintf("- %s: %d 笔，胜率 %.0f%%，合计 ¥%.0f，单笔均值 ¥%.0f，盈亏比 %s",
				row.Name, row.Count, row.WinRate*100, row.PnL, row.Avg, factor))
		}
	}
	if rolling := result.Rolling(); len(rolling) > 0 {
		lines = append(lines, "", "【滚动窗口】")
		for _, row := range rolling {
			lines = append(lines, fmt.Sprintf("- %s ~ %s: 收益 %+.1f%%，回撤 %.1f%%，平仓 %d 笔",
				row.Start, row.End, row.Return*100, row.MaxDrawdown*100, row.Trades))
		}
	}
	if result.OOS != nil {
		lines = append(lines, "", "【样本外验证】切分日 "+result.OOS.SplitDate)
		lines = append(lines, fmt.Sprintf("- 样本内 %s ~ %s：收益 %+.1f%%，回撤 %.1f%%，平仓 %d 笔，胜率 %.0f%%",
			result.OOS.InSample.Start, result.OOS.InSample.End,
			result.OOS.InSample.Return*100, result.OOS.InSample.MaxDrawdown*100,
			result.OOS.InSample.Trades, result.OOS.InSample.WinRate*100))
		lines = append(lines, fmt.Sprintf("- 样本外 %s ~ %s：收益 %+.1f%%，回撤 %.1f%%，平仓 %d 笔，胜率 %.0f%%",
			result.OOS.OutOfSample.Start, result.OOS.OutOfSample.End,
			result.OOS.OutOfSample.Return*100, result.OOS.OutOfSample.MaxDrawdown*100,
			result.OOS.OutOfSample.Trades, result.OOS.OutOfSample.WinRate*100))
		if result.OOS.Efficiency != 0 {
			lines = append(lines, fmt.Sprintf("- 样本外/样本内收益保留率 %.2f", result.OOS.Efficiency))
		}
		if result.OOS.Degraded {
			lines = append(lines, "⚠️ "+result.OOS.Note)
		} else {
			lines = append(lines, result.OOS.Note)
		}
	}
	if len(result.Unfilled) > 0 {
		lines = append(lines, "", fmt.Sprintf("回测结束时仍有 %d 笔挂单未成交（停牌/跌停排队）。", len(result.Unfilled)))
	}
	lines = append(lines, "这是这段行情里这套规则的结果，不是未来收益。")
	lines = append(lines, "股票池若仍用当前自选池，存在幸存者偏差；请用历史成分股/退市股列表验证。")
	return strings.Join(lines, "\n")
}
