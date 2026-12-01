package engine

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func pendingOrderLine(index int, item PendingOrder) string {
	side := "买入"
	if strings.ToUpper(item.Side) == "SELL" {
		side = "卖出"
	}
	attempted := item.LastAttempt
	if attempted == "" {
		attempted = "—"
	}
	plan := item.PlanAsof
	if plan == "" {
		plan = "—"
	}
	return fmt.Sprintf("%d. %s %s(%s) %d股  参考 %.2f  止损 %.2f  目标 %.2f  计划 %s  上次尝试 %s",
		index, side, item.Name, item.Symbol, item.Qty, item.RefPrice, item.Stop, item.Target, plan, attempted)
}

// FormatPending 返回本地模拟挂单文本。
func FormatPending(store *Store) string {
	orders := store.PendingOrders()
	if len(orders) == 0 {
		return "没有待成交挂单。生成计划后会自动挂单，或在计划页选择模拟盘。"
	}
	buys := 0
	for _, item := range orders {
		if strings.ToUpper(item.Side) == "BUY" {
			buys++
		}
	}
	sells := len(orders) - buys
	sort.SliceStable(orders, func(i, j int) bool {
		si, sj := 1, 1
		if strings.ToUpper(orders[i].Side) == "SELL" {
			si = 0
		}
		if strings.ToUpper(orders[j].Side) == "SELL" {
			sj = 0
		}
		if si != sj {
			return si < sj
		}
		if orders[i].PlanAsof != orders[j].PlanAsof {
			return orders[i].PlanAsof < orders[j].PlanAsof
		}
		return orders[i].ID < orders[j].ID
	})
	lines := []string{
		fmt.Sprintf("【待成交挂单】%d 笔（买入 %d / 卖出 %d）", len(orders), buys, sells),
		"执行顺序：先卖后买；开盘偏离参考价超过 1.5% 的买单会放弃。",
	}
	for i, item := range orders {
		lines = append(lines, pendingOrderLine(i+1, item))
	}
	lines = append(lines, "这是本地模拟挂单，不会自动发到券商。")
	return strings.Join(lines, "\n")
}

func matchPending(orders []PendingOrder, query string) ([]PendingOrder, string) {
	text := strings.TrimSpace(query)
	if len(orders) == 0 {
		return nil, "当前没有待成交挂单。"
	}
	if text == "全部" {
		return orders, ""
	}
	if strings.HasPrefix(text, "#") {
		raw := strings.TrimSpace(text[1:])
		id, err := strconv.Atoi(raw)
		if err != nil {
			return nil, "挂单编号格式不对，例如：撤单 #12"
		}
		out := []PendingOrder{}
		for _, item := range orders {
			if item.ID == id {
				out = append(out, item)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Sprintf("没有编号 #%d 的挂单。", id)
		}
		return out, ""
	}
	if isDigits(text) && len(text) == 6 {
		out := []PendingOrder{}
		for _, item := range orders {
			if item.Symbol == text {
				out = append(out, item)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Sprintf("没有 %s 的待成交挂单。", text)
		}
		return out, ""
	}
	out := []PendingOrder{}
	for _, item := range orders {
		if text != "" && strings.Contains(item.Name, text) {
			out = append(out, item)
		}
	}
	if len(out) == 1 {
		return out, ""
	}
	if len(out) > 1 {
		return nil, fmt.Sprintf("「%s」匹配到多只股票，请用代码或 #编号 撤单。", text)
	}
	return nil, fmt.Sprintf("没有找到「%s」的待成交挂单。", text)
}

// CancelPending 撤销本地模拟挂单，不会影响券商真实委托。
func CancelPending(store *Store, query string) (string, error) {
	text := strings.TrimSpace(query)
	if text == "" {
		return "", fmt.Errorf("用法：撤单 002236 / 撤单 #12 / 撤单 全部")
	}
	matched, errText := matchPending(store.PendingOrders(), text)
	if errText != "" {
		return "", fmt.Errorf("%s", errText)
	}
	ids := make([]int, 0, len(matched))
	details := make([]string, 0, len(matched))
	for _, item := range matched {
		ids = append(ids, item.ID)
		side := "买入"
		if strings.ToUpper(item.Side) == "SELL" {
			side = "卖出"
		}
		details = append(details, fmt.Sprintf("%s %s(%s) %d股", side, item.Name, item.Symbol, item.Qty))
	}
	if err := store.DeletePending(ids); err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ 已撤销 %d 笔本地挂单：%s\n不会影响券商里的真实委托；如果已真实下单，请到券商端撤单。",
		len(matched), strings.Join(details, "；")), nil
}
