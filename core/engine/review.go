package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LocalReview 只解释统计，不改订单，也不自动调整参数。
func LocalReview(trades []Trade, minSample int, s Settings) string {
	sells := ClosedSells(trades)
	if len(sells) == 0 {
		return "还没有已平仓交易。先按规则做，不调整参数。"
	}
	rows := StrategyTable(trades, s)
	lines := []string{
		fmt.Sprintf("已平仓 %d 笔。胜率按贝叶斯收缩：先验 %.0f%%，先验权重 %d 笔；样本越少越接近先验。",
			len(sells), s.StrategyPriorWinRate*100, s.StrategyPriorTrades),
	}
	for _, row := range rows {
		sample := "样本少，仅参考，不调整参数。"
		if row.Count >= minSample {
			sample = "样本够。"
		}
		payoff := "—"
		if row.Payoff != nil {
			payoff = fmt.Sprintf("%.2f", *row.Payoff)
		}
		action := "维持参数。"
		if row.Disabled() {
			action = row.Reason + "。先查止损是不是太紧，而不是把参数调松。"
		} else if row.Cooled() {
			action = row.Reason + "，先按降权后的仓位做。"
		}
		lines = append(lines, fmt.Sprintf("%s %d 笔，原始胜率 %.0f%%，收缩后 %.0f%%，单笔期望 ¥%.0f，平均盈利 ¥%.0f / 平均亏损 ¥%.0f，盈亏金额比 %s。%s%s",
			row.Name, row.Count, row.WinRate*100, row.ShrunkWinRate*100, row.Expectancy,
			row.AvgWin, row.AvgLoss, payoff, action, sample))
	}
	lines = append(lines, "复盘不自动改阈值。要改，先改规则再跑回测，确认回撤没有变大。")
	return strings.Join(lines, "\n")
}

func aiPrompt(plan Plan) string {
	lines := []string{
		fmt.Sprintf("行情日 %s。%s", plan.AsOf, plan.MarketText),
		fmt.Sprintf("权益 %.0f 现金 %.0f 回撤 %.1f%%", plan.Equity, plan.Cash, plan.Drawdown*100),
	}
	if len(plan.Entries) == 0 && len(plan.Exits) == 0 {
		lines = append(lines, "今天没有订单。")
	}
	for _, order := range plan.Exits {
		lines = append(lines, fmt.Sprintf("卖出 %s %d股 原因 %s", order.Name, order.Qty, order.Reason))
	}
	for _, order := range plan.Entries {
		lines = append(lines, fmt.Sprintf("买入 %s %d股 参考价 %.2f 止损 %.2f 目标 %.2f 理由 %s",
			order.Name, order.Qty, order.RefPrice, order.Stop, order.Target, order.Reason))
	}
	risk := plan.Portfolio
	if risk.Equity > 0 {
		lines = append(lines, fmt.Sprintf("组合 Beta %s 平均相关性 %s 名义止损风险 %.1f%% 跌停情景 %.1f%%",
			ptrText(risk.Beta, 2), ptrText(risk.CorrAvg, 2), risk.NominalPct, risk.ActualPct))
	}
	lines = append(lines, "用四到六句中文解释这些订单的风险和开盘时什么情况该放弃。不要给新的股票，不要改数量。")
	return strings.Join(lines, "\n")
}

type deepSeekRequest struct {
	Model       string              `json:"model"`
	Temperature float64             `json:"temperature"`
	MaxTokens   int                 `json:"max_tokens"`
	Messages    []map[string]string `json:"messages"`
}

type deepSeekResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// AttachAI 可选：让 DeepSeek 只解释计划，不参与订单生成。没有密钥时仅返回提示。
func AttachAI(plan Plan, s Settings) Plan {
	key := strings.TrimSpace(s.DeepSeekKey)
	if key == "" {
		plan.AINote = "未配置模型密钥。买卖和仓位只来自规则。"
		return plan
	}
	base := strings.TrimRight(strings.TrimSpace(s.DeepSeekBaseURL), "/")
	if base == "" {
		base = "https://api.deepseek.com/v1"
	}
	model := s.DeepSeekModel
	if model == "" {
		model = "deepseek-chat"
	}
	body := deepSeekRequest{
		Model: model, Temperature: 0.2, MaxTokens: 2000,
		Messages: []map[string]string{
			{"role": "system", "content": "你只解释已经生成的交易计划。你不能下单，不能新增股票，不能修改股数、止损和目标。"},
			{"role": "user", "content": aiPrompt(plan)},
		},
	}
	raw, _ := json.Marshal(body)
	ctx, cancel := contextWithTimeout(30 * time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		plan.AINote = "模型解释失败，计划保持原样。"
		return plan
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := httpClient.Do(req)
	if err != nil {
		plan.AINote = "模型解释失败，计划保持原样。"
		return plan
	}
	defer resp.Body.Close()
	payloadRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var payload deepSeekResponse
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		plan.AINote = "模型解释失败，计划保持原样。"
		return plan
	}
	if payload.Error != nil {
		plan.AINote = "模型解释失败：" + payload.Error.Message
		return plan
	}
	text := ""
	if len(payload.Choices) > 0 {
		text = strings.TrimSpace(payload.Choices[0].Message.Content)
	}
	if text == "" {
		plan.AINote = "模型没有返回有效解释，计划保持原样。"
		return plan
	}
	runes := []rune(text)
	if len(runes) > 500 {
		runes = runes[:500]
	}
	plan.AINote = "模型解释（不是指令，订单未改）：" + string(runes)
	return plan
}

// ReviewSummary 给界面用的复盘指标。
type ReviewSummary struct {
	Closed   int              `json:"closed"`
	WinRate  float64          `json:"win_rate"`
	TotalPnL float64          `json:"total_pnl"`
	Rows     []StrategyStats  `json:"rows"`
	Health   []StrategyHealth `json:"health"`
	Text     string           `json:"text"`
}

// BuildReview 汇总交易复盘。
func BuildReview(store *Store, s Settings) ReviewSummary {
	trades := store.TradesAscending(0)
	closed := ClosedSells(trades)
	total := 0.0
	wins := 0
	for _, t := range closed {
		if t.Pnl == nil {
			continue
		}
		total += *t.Pnl
		if *t.Pnl > 0 {
			wins++
		}
	}
	winRate := 0.0
	if len(closed) > 0 {
		winRate = float64(wins) / float64(len(closed))
	}
	return ReviewSummary{
		Closed: len(closed), WinRate: winRate, TotalPnL: round2(total),
		Rows: StrategyTable(trades, s), Health: BuildStrategyHealth(trades, s),
		Text: LocalReview(trades, s.MinSample, s),
	}
}

// ExplainPlan 是给界面“解释计划”按钮使用的入口，不依赖它做交易决策。
func ExplainPlan(plan Plan, s Settings) string {
	updated := AttachAI(plan, s)
	return updated.AINote
}

func contextWithTimeout(d time.Duration) (ctx context.Context, cancel context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}
