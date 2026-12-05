package engine

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// 公司行为类型。内部统一用这三个值，界面上的中文不会写进账本。
const (
	ActionCashDividend = "cash_dividend"
	ActionBonusShares  = "bonus_shares"
	ActionRightsIssue  = "rights_issue"
)

// CorporateAction 一条已应用的 A 股公司行为。
//
// 公司行为不是成交，不进入策略胜率统计；它只调整持仓、现金和成本，
// 并保留完整的前后快照，便于复盘和撤销。
type CorporateAction struct {
	ID           int       `json:"id"`
	Date         string    `json:"date"`
	Symbol       string    `json:"symbol"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	QtyBefore    int       `json:"qty_before"`
	QtyAfter     int       `json:"qty_after"`
	CashPerShare float64   `json:"cash_per_share"`
	ShareRatio   float64   `json:"share_ratio"`
	RightsRatio  float64   `json:"rights_ratio"`
	RightsPrice  float64   `json:"rights_price"`
	GrossCash    float64   `json:"gross_cash"`
	TaxWithheld  float64   `json:"tax_withheld"`
	CashDelta    float64   `json:"cash_delta"`
	CostDelta    float64   `json:"cost_delta"`
	StopBefore   float64   `json:"stop_before"`
	StopAfter    float64   `json:"stop_after"`
	TargetBefore float64   `json:"target_before"`
	TargetAfter  float64   `json:"target_after"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

// CorporateActionInput 录入参数。比例按“每股”填写，界面负责把“每10股”换算过来。
type CorporateActionInput struct {
	Date         string  `json:"date"`
	Symbol       string  `json:"symbol"`
	Kind         string  `json:"kind"`
	CashPerShare float64 `json:"cash_per_share"`
	ShareRatio   float64 `json:"share_ratio"`
	RightsRatio  float64 `json:"rights_ratio"`
	RightsPrice  float64 `json:"rights_price"`
	Note         string  `json:"note"`
}

// NormalizeActionKind 兼容几种常见写法，最终统一成内部常量。
func NormalizeActionKind(kind string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case ActionCashDividend, "cash", "dividend", "分红", "现金分红":
		return ActionCashDividend, nil
	case ActionBonusShares, "bonus", "share_bonus", "送股", "转增", "送转":
		return ActionBonusShares, nil
	case ActionRightsIssue, "rights", "配股":
		return ActionRightsIssue, nil
	}
	return "", fmt.Errorf("不支持的公司行为类型：%s", kind)
}

// CorporateActionLabel 返回中文类型名。
func CorporateActionLabel(kind string) string {
	switch kind {
	case ActionCashDividend:
		return "现金分红"
	case ActionBonusShares:
		return "送股/转增"
	case ActionRightsIssue:
		return "配股"
	}
	return kind
}

// BuildCorporateAction 计算公司行为对持仓和现金的影响。纯函数，便于测试。
//
// 记账口径：
//   - 现金分红：现金增加，持仓成本减少（摊薄成本），股息税在卖出时按持有期补扣；
//   - 送股/转增：股数增加，总成本不变，成本价和止损/目标按比例下调；
//   - 配股：扣现金、加股数、成本增加，止损/目标按理论除权比例下调。
//
// 录入日期应为股权登记日或除权除息日；不要在历史行情已经除权后重复调整 LastPrice。
func BuildCorporateAction(pos Position, account Account, input CorporateActionInput, today string) (CorporateAction, Account, Position, error) {
	kind, err := NormalizeActionKind(input.Kind)
	if err != nil {
		return CorporateAction{}, account, pos, err
	}
	if pos.Qty <= 0 {
		return CorporateAction{}, account, pos, fmt.Errorf("%s 没有持仓，不能录入公司行为", pos.Name)
	}
	dateText := strings.TrimSpace(input.Date)
	if dateText == "" {
		dateText = today
	}
	actionDate, ok := ParseDate(dateText)
	if !ok {
		return CorporateAction{}, account, pos, fmt.Errorf("日期无效：%s", input.Date)
	}
	dateText = DateText(actionDate)
	if opened, ok := ParseDate(pos.OpenedOn); ok && dateOnly(opened).After(dateOnly(actionDate)) {
		return CorporateAction{}, account, pos, fmt.Errorf("%s 在建仓日 %s 之前，%s 的行为与这笔持仓无关",
			pos.Name, pos.OpenedOn, dateText)
	}

	action := CorporateAction{
		Date: dateText, Symbol: pos.Symbol, Name: pos.Name, Kind: kind,
		QtyBefore: pos.Qty, StopBefore: pos.Stop, TargetBefore: pos.Target,
		Note: strings.TrimSpace(input.Note), CreatedAt: Now(),
	}

	switch kind {
	case ActionCashDividend:
		if input.CashPerShare <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("每股现金分红必须大于 0")
		}
		gross := round2(input.CashPerShare * float64(pos.Qty))
		if gross <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("按当前股数算出的分红为 0")
		}
		account.Cash = round2(account.Cash + gross)
		pos.CostTotal = math.Max(0, round2(pos.CostTotal-gross))
		pos.DividendGross = round2(pos.DividendGross + gross)
		pos.EntryPrice = reducePrice(pos.EntryPrice, input.CashPerShare)
		pos.Stop = reducePrice(pos.Stop, input.CashPerShare)
		pos.Target = reducePrice(pos.Target, input.CashPerShare)
		action.CashPerShare = input.CashPerShare
		action.GrossCash = gross
		action.CashDelta = gross
		action.CostDelta = -gross

	case ActionBonusShares:
		if input.ShareRatio <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("每股送转比例必须大于 0")
		}
		added := int(math.Floor(float64(pos.Qty)*input.ShareRatio + 1e-9))
		if added <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("按当前股数算不出整股，无法送转")
		}
		oldQty := pos.Qty
		newQty := oldQty + added
		factor := float64(oldQty) / float64(newQty)
		pos.Qty = newQty
		pos.EntryPrice = scalePrice(pos.EntryPrice, factor)
		pos.Stop = scalePrice(pos.Stop, factor)
		pos.Target = scalePrice(pos.Target, factor)
		action.ShareRatio = input.ShareRatio
		action.CostDelta = 0

	case ActionRightsIssue:
		if input.RightsRatio <= 0 || input.RightsPrice <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("配股比例和配股价都必须大于 0")
		}
		added := int(math.Floor(float64(pos.Qty)*input.RightsRatio + 1e-9))
		if added <= 0 {
			return CorporateAction{}, account, pos, fmt.Errorf("按当前股数算不出整股，无法配股")
		}
		cost := round2(input.RightsPrice * float64(added))
		if cost > account.Cash+1e-6 {
			return CorporateAction{}, account, pos, fmt.Errorf("现金 ¥%.0f 不够配股款 ¥%.0f", account.Cash, cost)
		}
		oldQty := pos.Qty
		newQty := oldQty + added
		ref := pos.LastPrice
		if ref <= 0 {
			ref = pos.EntryPrice
		}
		if ref <= 0 {
			ref = pos.AvgCost
		}
		factor := float64(oldQty) / float64(newQty)
		if ref > 0 {
			factor = (ref*float64(oldQty) + input.RightsPrice*float64(added)) / (ref * float64(newQty))
		}
		if factor <= 0 || !Valid(factor) {
			factor = float64(oldQty) / float64(newQty)
		}
		account.Cash = round2(account.Cash - cost)
		pos.Qty = newQty
		pos.CostTotal = round2(pos.CostTotal + cost)
		pos.EntryPrice = scalePrice(pos.EntryPrice, factor)
		pos.Stop = scalePrice(pos.Stop, factor)
		pos.Target = scalePrice(pos.Target, factor)
		action.RightsRatio = input.RightsRatio
		action.RightsPrice = input.RightsPrice
		action.CashDelta = -cost
		action.CostDelta = cost
	}

	if pos.Qty > 0 {
		pos.AvgCost = pos.CostTotal / float64(pos.Qty)
	}
	action.QtyAfter = pos.Qty
	action.StopAfter = pos.Stop
	action.TargetAfter = pos.Target
	return action, account, pos, nil
}

// SettleDividendTax 在卖出时按持有期补扣现金分红的个人所得税。
//
// 分红到账时只记税前金额并摊薄成本；税在卖出时补扣，符合 A 股差别化股息税的实际时点。
// 返回的 note 为空表示没有补扣或无需补扣。
func SettleDividendTax(pos *Position, qty int, soldOn string) (float64, string) {
	if pos == nil || qty <= 0 || pos.Qty <= 0 || pos.DividendGross <= 0 {
		return 0, ""
	}
	base := pos.DividendGross * float64(qty) / float64(pos.Qty)
	if base <= 0 {
		return 0, ""
	}
	pos.DividendGross = math.Max(0, pos.DividendGross-base)
	rate, ok := DividendTaxRate(pos.Symbol, pos.OpenedOn, soldOn)
	if !ok {
		return 0, "持有期未知，股息税没有自动补扣；请按券商对账单校准"
	}
	tax := round2(base * rate)
	if tax <= 0 {
		return 0, ""
	}
	return tax, fmt.Sprintf("股息税 ¥%.2f 已按持有期 %.0f%% 补扣", tax, rate*100)
}

// FormatCorporateAction 生成一条给界面/提示用的中文摘要。
func FormatCorporateAction(a CorporateAction) string {
	switch a.Kind {
	case ActionCashDividend:
		return fmt.Sprintf("%s(%s) %s 现金分红：每股 %.4f 元，到账 ¥%.2f；成本摊薄，股息税卖出时按持有期补扣。",
			a.Name, a.Symbol, a.Date, a.CashPerShare, a.GrossCash)
	case ActionBonusShares:
		perTen := a.ShareRatio * 10
		return fmt.Sprintf("%s(%s) %s 送股/转增：每10股 %.2f 股，%d → %d 股；总成本不变，止损/目标按比例下调。",
			a.Name, a.Symbol, a.Date, perTen, a.QtyBefore, a.QtyAfter)
	case ActionRightsIssue:
		perTen := a.RightsRatio * 10
		return fmt.Sprintf("%s(%s) %s 配股：每10股 %.2f 股 @ %.2f，%d → %d 股，扣款 ¥%.2f。",
			a.Name, a.Symbol, a.Date, perTen, a.RightsPrice, a.QtyBefore, a.QtyAfter, -a.CashDelta)
	}
	return fmt.Sprintf("%s(%s) %s %s，%d → %d 股。",
		a.Name, a.Symbol, a.Date, CorporateActionLabel(a.Kind), a.QtyBefore, a.QtyAfter)
}

func reducePrice(value, amount float64) float64 {
	if value <= 0 {
		return value
	}
	next := round2(value - amount)
	if next < 0.01 {
		return 0.01
	}
	return next
}

func scalePrice(value, factor float64) float64 {
	if value <= 0 {
		return value
	}
	next := round2(value * factor)
	if next < 0.01 {
		return 0.01
	}
	return next
}
