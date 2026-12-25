package engine

import (
	"fmt"
	"strings"
	"time"
)

// RoundTrip 一次完整平仓回合：从买入到仓位完全卖出。
// 同一持仓的分批卖出会合并成一个回合，避免部分卖出把一笔亏损算成多笔连亏。
type RoundTrip struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Strategy  string  `json:"strategy"`
	Pnl       float64 `json:"pnl"`
	Fees      float64 `json:"fees,omitempty"`
	StartDate string  `json:"start_date"`
	EndDate   string  `json:"end_date"`
	TradeIDs  []int   `json:"trade_ids"`
}

// IsFeeOnlyLoss 判断是否是纯手续费/税费造成的净亏（扣费前保本或微盈）。
// 这类回合视为中性：不增加连亏，也不清除已有连亏或观察期。
func (rt RoundTrip) IsFeeOnlyLoss() bool {
	return rt.Pnl < 0 && rt.Fees > 0 && rt.Pnl+rt.Fees >= 0
}

// IsDirectionalLoss 判断该回合是否为方向性亏损。
// 仅因买卖手续费/印花税导致净亏（扣费前保本或微赚）的平仓，不计入连亏熔断。
func (rt RoundTrip) IsDirectionalLoss() bool {
	if rt.Pnl >= 0 {
		return false
	}
	return !rt.IsFeeOnlyLoss()
}

func roundTripStrategy(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "manual"
	}
	return v
}

// RoundTripOutcomes 按时间顺序把成交聚合成已完成的平仓回合。
// 没有对应买入记录的卖出（历史数据/外部导入）各自算一个独立回合，保持兼容。
func RoundTripOutcomes(trades []Trade) []RoundTrip {
	ordered := orderedTrades(trades)
	type cycle struct {
		remaining int
		pnl       float64
		fees      float64
		strategy  string
		name      string
		start     string
		ids       []int
	}
	open := map[string]*cycle{}
	outcomes := []RoundTrip{}
	for _, t := range ordered {
		symbol := t.Symbol
		switch strings.ToUpper(t.Side) {
		case "BUY":
			c := open[symbol]
			if c == nil {
				c = &cycle{strategy: strings.TrimSpace(t.Strategy), name: t.Name, start: t.TS}
				open[symbol] = c
			}
			c.remaining += t.Qty
			c.fees += t.Fee + t.Tax
			if c.name == "" {
				c.name = t.Name
			}
			c.ids = append(c.ids, t.ID)
		case "SELL":
			if t.Pnl == nil {
				continue
			}
			c := open[symbol]
			if c == nil {
				outcomes = append(outcomes, RoundTrip{
					Symbol: symbol, Name: t.Name, Strategy: roundTripStrategy(t.Strategy),
					Pnl: round2(*t.Pnl), Fees: round2(t.Fee + t.Tax),
					StartDate: t.TS, EndDate: t.TS, TradeIDs: []int{t.ID},
				})
				continue
			}
			c.pnl += *t.Pnl
			c.fees += t.Fee + t.Tax
			c.remaining -= t.Qty
			if c.name == "" {
				c.name = t.Name
			}
			if c.strategy == "" && strings.TrimSpace(t.Strategy) != "" {
				c.strategy = strings.TrimSpace(t.Strategy)
			}
			c.ids = append(c.ids, t.ID)
			if c.remaining <= 0 {
				outcomes = append(outcomes, RoundTrip{
					Symbol: symbol, Name: c.name, Strategy: roundTripStrategy(c.strategy),
					Pnl: round2(c.pnl), Fees: round2(c.fees),
					StartDate: c.start, EndDate: t.TS, TradeIDs: append([]int(nil), c.ids...),
				})
				delete(open, symbol)
			}
		}
	}
	return outcomes
}

type strategyStreakInfo struct {
	streak       int
	lastLossDate string
}

// roundTripStrategyStreaks 每个策略按平仓回合计算的当前连续亏损数与最近一次亏损平仓日。
func roundTripStrategyStreaks(outcomes []RoundTrip) map[string]strategyStreakInfo {
	streaks := map[string]strategyStreakInfo{}
	for _, rt := range outcomes {
		key := rt.Strategy
		if key == "" {
			key = "manual"
		}
		if rt.IsFeeOnlyLoss() {
			continue
		}
		if rt.IsDirectionalLoss() {
			info := streaks[key]
			info.streak++
			info.lastLossDate = rt.EndDate
			streaks[key] = info
		} else {
			streaks[key] = strategyStreakInfo{}
		}
	}
	return streaks
}

// LossHaltState 账户级连亏冷静期状态。
type LossHaltState struct {
	Streak        int     `json:"streak"`
	HaltAt        int     `json:"halt_at"`
	Halted        bool    `json:"halted"`
	Probation     bool    `json:"probation"`
	RemainingDays int     `json:"remaining_days"`
	ResumeScale   float64 `json:"resume_scale"`
	LastLossDate  string  `json:"last_loss_date,omitempty"`
	ResumeDate    string  `json:"resume_date,omitempty"`
	Reason        string  `json:"reason,omitempty"`
}

// EvaluateLossHalt 计算账户是否因连续亏损回合处于冷静期，或冷静期结束后处于半仓观察期。
//
// 规则（以计划行情日 asof 为当前观察日）：
// - 连续亏损平仓回合达到 loss_streak_halt 后，暂停新开仓；
// - 从最后一笔亏损回合的平仓日起，经过 loss_streak_halt_days 个交易日后自动解除；
// - 解除后风险预算乘以 loss_streak_resume_scale，直到出现一笔不亏损的平仓回合才恢复；
// - 观察期内再次亏损会让连亏回合数继续增加，并重新开始冷静期。
func EvaluateLossHalt(trades []Trade, s Settings, asof string) LossHaltState {
	streak := LossStreak(trades)
	haltAt := maxInt(s.LossStreakHalt, 1)
	state := LossHaltState{Streak: streak, HaltAt: haltAt, ResumeScale: 1}
	if streak < haltAt {
		return state
	}
	outcomes := RoundTripOutcomes(trades)
	lastEnd := ""
	for i := len(outcomes) - 1; i >= 0; i-- {
		if outcomes[i].IsDirectionalLoss() {
			lastEnd = outcomes[i].EndDate
			break
		}
	}
	if lastEnd != "" {
		if d, ok := ParseDate(lastEnd); ok {
			state.LastLossDate = DateText(dateOnly(d))
		}
	}
	haltDays := maxInt(s.LossStreakHaltDays, 1)
	resumeScale := s.LossStreakResumeScale
	if resumeScale <= 0 || resumeScale > 1 {
		resumeScale = 0.5
	}
	// 当前观察日：计划行情日；解析失败时用今天。
	current, ok := ParseDate(asof)
	if !ok {
		current = dateOnly(Now())
	}
	current = dateOnly(current)
	from, ok := ParseDate(lastEnd)
	if !ok {
		state.Halted = true
		state.RemainingDays = haltDays
		state.Reason = fmt.Sprintf("连续 %d 个平仓回合亏损，暂停新开仓 %d 个交易日", streak, haltDays)
		return state
	}
	from = dateOnly(from)
	elapsed := TradingDaysAfter(s, from, current)
	if elapsed < haltDays {
		state.Halted = true
		state.RemainingDays = haltDays - elapsed
		state.Reason = fmt.Sprintf("连续 %d 个平仓回合亏损，冷静期还剩 %d 个交易日，暂停新开仓", streak, state.RemainingDays)
		return state
	}
	state.Probation = true
	state.ResumeScale = resumeScale
	if rd, ok := addTradingDays(s, from, haltDays); ok {
		state.ResumeDate = DateText(rd)
	}
	state.Reason = fmt.Sprintf("连续 %d 个平仓回合亏损，冷静期已结束；复出后风险预算降到 %.0f%%，直到出现一笔不亏损的平仓",
		streak, resumeScale*100)
	return state
}

// addTradingDays 返回 from 之后第 n 个交易日（n=1 表示下一个交易日）。
func addTradingDays(s Settings, from time.Time, n int) (time.Time, bool) {
	if n <= 0 {
		return dateOnly(from), true
	}
	cursor := dateOnly(from)
	for i := 0; i < 366; i++ {
		cursor = cursor.AddDate(0, 0, 1)
		if IsTradingDay(s, cursor) {
			n--
			if n == 0 {
				return cursor, true
			}
		}
	}
	return time.Time{}, false
}
