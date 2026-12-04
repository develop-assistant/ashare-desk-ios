package engine

import (
	"fmt"
	"math"
	"strings"
)

// StatusSnapshot 一屏状态，只读，不联网。
type StatusSnapshot struct {
	Equity         float64        `json:"equity"`
	Cash           float64        `json:"cash"`
	Gross          float64        `json:"gross"`
	Drawdown       float64        `json:"drawdown"`
	InitialCapital float64        `json:"initial_capital"`
	TotalPnl       float64        `json:"total_pnl"`
	TotalPnlPct    float64        `json:"total_pnl_pct"`
	HoldingCost    float64        `json:"holding_cost"`
	HoldingPnl     float64        `json:"holding_pnl"`
	HoldingPnlPct  float64        `json:"holding_pnl_pct"`
	Positions      []Position     `json:"positions"`
	Pending        []PendingOrder `json:"pending"`
	Plan           *Plan          `json:"plan,omitempty"`
	Warnings       []string       `json:"warnings"`
	Text           string         `json:"text"`
}

func positionsValue(positions []Position) float64 {
	total := 0.0
	for _, pos := range positions {
		price := pos.LastPrice
		if price <= 0 {
			price = pos.AvgCost
		}
		if price <= 0 {
			price = pos.EntryPrice
		}
		total += price * float64(pos.Qty)
	}
	return total
}

// positionsCost 返回当前持仓的成本合计。优先用 cost_total（含买入费用），
// 老账本缺失时退回 均价 × 股数，再退回 入场价 × 股数。
func positionsCost(positions []Position) float64 {
	total := 0.0
	for _, pos := range positions {
		switch {
		case pos.CostTotal > 0:
			total += pos.CostTotal
		case pos.AvgCost > 0:
			total += pos.AvgCost * float64(pos.Qty)
		case pos.EntryPrice > 0:
			total += pos.EntryPrice * float64(pos.Qty)
		}
	}
	return total
}

// BuildStatus 生成账户、持仓、挂单与最新计划摘要。
func BuildStatus(store *Store, s Settings) StatusSnapshot {
	account := store.Account(s.Capital)
	positions := store.Positions()
	pending := store.PendingOrders()
	latest, hasPlan := store.LatestPlan()
	var plan *Plan
	if hasPlan {
		copyPlan := latest.Plan
		plan = &copyPlan
	}
	gross := positionsValue(positions)
	equity := account.Cash + gross
	peak := math.Max(account.PeakEquity, equity)
	if peak <= 0 {
		peak = equity
	}
	drawdown := 0.0
	if peak > 0 {
		drawdown = equity/peak - 1
	}
	initial := s.Capital
	totalPnl := 0.0
	totalPnlPct := 0.0
	if initial > 0 {
		totalPnl = equity - initial
		totalPnlPct = totalPnl / initial
	}
	holdingCost := positionsCost(positions)
	holdingPnl := gross - holdingCost
	holdingPnlPct := 0.0
	if holdingCost > 0 {
		holdingPnlPct = holdingPnl / holdingCost
	}
	lines := []string{"【今日状态】"}
	lines = append(lines, fmt.Sprintf("权益 ¥%.0f  现金 ¥%.0f  持仓市值 ¥%.0f  回撤 %.1f%%",
		equity, account.Cash, gross, drawdown*100))
	lines = append(lines, fmt.Sprintf("累计盈亏 ¥%+.0f（%+.1f%%），初始资金 ¥%.0f",
		totalPnl, totalPnlPct*100, initial))
	if len(positions) > 0 {
		lines = append(lines, fmt.Sprintf("持仓盈亏 ¥%+.0f（%+.1f%%），持仓成本 ¥%.0f",
			holdingPnl, holdingPnlPct*100, holdingCost))
	}
	if plan != nil {
		lines = append(lines, fmt.Sprintf("计划 %s（生成 %s）：%d 买 / %d 卖，风险系数 %.2f",
			blank(plan.AsOf), blank(plan.GeneratedAt), len(plan.Entries), len(plan.Exits), plan.RiskScale))
		if plan.MarketText != "" {
			lines = append(lines, "大盘："+plan.MarketText)
		}
		if risk := plan.Portfolio; risk.Equity > 0 || len(risk.Sectors) > 0 {
			lines = append(lines, fmt.Sprintf("组合：Beta %s  相关性 %s  跌停情景 %.1f%%",
				ptrText(risk.Beta, 2), ptrText(risk.CorrAvg, 2), risk.ActualPct))
		}
		if len(plan.Blocked) > 0 {
			lines = append(lines, "计划限制："+plan.Blocked[0])
		}
	} else {
		lines = append(lines, "计划：还没有。在计划页运行扫描，生成下一交易日计划。")
	}
	lines = append(lines, fmt.Sprintf("持仓 %d 只 / 待成交挂单 %d 笔", len(positions), len(pending)))
	if len(positions) == 0 {
		lines = append(lines, "当前空仓。")
	}
	for _, pos := range positions {
		price := pos.LastPrice
		if price <= 0 {
			price = pos.AvgCost
		}
		if price <= 0 {
			price = pos.EntryPrice
		}
		pnl := 0.0
		if pos.AvgCost > 0 {
			pnl = price/pos.AvgCost - 1
		}
		stopText := "未设置"
		if pos.Stop > 0 {
			stopText = fmt.Sprintf("%.2f", pos.Stop)
		}
		quoteNote := ""
		if pos.QuoteTime != "" {
			quoteNote = "（" + pos.QuoteTime + "）"
		}
		line := fmt.Sprintf("- %s(%s) %d股 现价 %.2f%s 成本 %.2f 浮盈 %+.1f%% 止损 %s",
			pos.Name, pos.Symbol, pos.Qty, price, quoteNote, pos.AvgCost, pnl*100, stopText)
		if pos.Stop > 0 && price > 0 {
			line += fmt.Sprintf("（距现价 %.1f%%）", (price-pos.Stop)/price*100)
		}
		lines = append(lines, line)
	}
	if len(pending) > 0 {
		preview := []string{}
		for i, item := range pending {
			if i >= 3 {
				break
			}
			preview = append(preview, fmt.Sprintf("%s %s(%s) %d股", item.Side, item.Name, item.Symbol, item.Qty))
		}
		more := ""
		if len(pending) > 3 {
			more = fmt.Sprintf(" 等 %d 笔", len(pending))
		}
		lines = append(lines, "挂单："+strings.Join(preview, "；")+more)
	}
	warnings := []string{}
	if drawdown <= -s.DDHalt {
		warnings = append(warnings, fmt.Sprintf("回撤达到 %.0f%%，按纪律停止新开仓。", s.DDHalt*100))
	} else if drawdown <= -s.DDHalf {
		warnings = append(warnings, fmt.Sprintf("回撤达到 %.0f%%，风险预算应减半。", s.DDHalf*100))
	}
	if plan != nil {
		for i, warning := range plan.Portfolio.Warnings {
			if i >= 2 {
				break
			}
			warnings = append(warnings, warning)
		}
	}
	for _, warning := range warnings {
		lines = append(lines, "⚠️ "+warning)
	}
	lines = append(lines, "只读汇总，不自动下单。")
	return StatusSnapshot{
		Equity: round2(equity), Cash: round2(account.Cash), Gross: round2(gross),
		Drawdown: round4(drawdown), InitialCapital: round2(initial),
		TotalPnl: round2(totalPnl), TotalPnlPct: round4(totalPnlPct),
		HoldingCost: round2(holdingCost), HoldingPnl: round2(holdingPnl),
		HoldingPnlPct: round4(holdingPnlPct),
		Positions:     positions, Pending: pending,
		Plan: plan, Warnings: warnings, Text: strings.Join(lines, "\n"),
	}
}

func blank(text string) string {
	if text == "" {
		return "—"
	}
	return text
}
