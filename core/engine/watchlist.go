package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var nonDigits = regexp.MustCompile(`\D+`)

// NormalizeSymbol 规范化 A 股代码：只保留数字，必须 6 位。
func NormalizeSymbol(text string) (string, bool) {
	clean := nonDigits.ReplaceAllString(strings.TrimSpace(text), "")
	if len(clean) != 6 {
		return "", false
	}
	return clean, true
}

// InferExchange 根据代码推断交易所。
func InferExchange(symbol string) string {
	switch {
	case strings.HasPrefix(symbol, "6"), strings.HasPrefix(symbol, "9"):
		return "sh"
	case strings.HasPrefix(symbol, "8"), strings.HasPrefix(symbol, "4"):
		return "bj"
	default:
		return "sz"
	}
}

// WatchlistText 自选池文本。
func WatchlistText(watchlist []Watch, max int) string {
	lines := []string{fmt.Sprintf("【自选池】%d 只，上限 %d 只", len(watchlist), max)}
	if len(watchlist) == 0 {
		lines = append(lines, "空。先在自选页添加一只股票。")
		return strings.Join(lines, "\n")
	}
	for i, item := range watchlist {
		lines = append(lines, fmt.Sprintf("%d. %s %s  %s  %s", i+1, item.Symbol, item.Name, item.Exchange, item.Sector))
	}
	lines = append(lines, "", "名称和板块用于展示与行业风控；请手动填写，程序不会让大模型编造资料。")
	return strings.Join(lines, "\n")
}

// AddWatch 添加自选。名称必须由用户提供，避免把无法解码的行情名称写坏。
func AddWatch(store *Store, max int, symbol, name, sector, exchange string) (string, error) {
	sym, ok := NormalizeSymbol(symbol)
	if !ok {
		return "", fmt.Errorf("代码格式不对。A股代码应为 6 位数字，例如 002236")
	}
	if _, exists := store.GetWatch(sym); exists {
		return "", fmt.Errorf("%s 已在自选池。要改名称/板块请用修改", sym)
	}
	if store.WatchCount() >= max {
		return "", fmt.Errorf("自选池已到上限 %d 只，先删除不看的票", max)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == sym {
		return "", fmt.Errorf("请填写 %s 的证券简称。程序不会用模型编造名称", sym)
	}
	exchange = strings.ToLower(strings.TrimSpace(exchange))
	if exchange != "sh" && exchange != "sz" && exchange != "bj" {
		exchange = InferExchange(sym)
	}
	sector = strings.TrimSpace(sector)
	if sector == "" {
		sector = "其他"
	}
	item := Watch{Symbol: sym, Name: name, Exchange: exchange, Sector: sector}
	if err := store.UpsertWatch(item); err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ 已添加 %s %s  %s  %s", item.Symbol, item.Name, item.Exchange, item.Sector), nil
}

// UpdateWatch 修改名称/板块/交易所。
func UpdateWatch(store *Store, symbol, name, sector, exchange string) (string, error) {
	sym, ok := NormalizeSymbol(symbol)
	if !ok {
		return "", fmt.Errorf("代码格式不对。A股代码应为 6 位数字，例如 002236")
	}
	current, ok := store.GetWatch(sym)
	if !ok {
		return "", fmt.Errorf("自选池里没有 %s。先添加", sym)
	}
	if strings.TrimSpace(name) != "" {
		current.Name = strings.TrimSpace(name)
	}
	if strings.TrimSpace(sector) != "" {
		current.Sector = strings.TrimSpace(sector)
	}
	exchange = strings.ToLower(strings.TrimSpace(exchange))
	if exchange == "sh" || exchange == "sz" || exchange == "bj" {
		current.Exchange = exchange
	}
	if err := store.UpsertWatch(current); err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ 已更新 %s %s  %s  %s", current.Symbol, current.Name, current.Exchange, current.Sector), nil
}

// DeleteWatch 删除自选；有持仓或待成交挂单时拒绝。
func DeleteWatch(store *Store, symbol string) (string, error) {
	sym, ok := NormalizeSymbol(symbol)
	if !ok {
		return "", fmt.Errorf("代码格式不对。A股代码应为 6 位数字，例如 002236")
	}
	if _, ok := store.GetWatch(sym); !ok {
		return "", fmt.Errorf("自选池里没有 %s", sym)
	}
	if pos, ok := store.Position(sym); ok {
		return "", fmt.Errorf("%s(%s) 还有持仓，不能从自选池删除。先清仓，否则行情和退出规则会失去跟踪", pos.Name, sym)
	}
	for _, item := range store.PendingOrders() {
		if item.Symbol == sym {
			return "", fmt.Errorf("%s 还有待成交挂单，先处理挂单再删除", sym)
		}
	}
	if _, err := store.DeleteWatch(sym); err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ 已从自选池删除 %s。下次 scan 生效。", sym), nil
}

func splitFields(tokens []string) (map[string]string, []string) {
	fields := map[string]string{}
	rest := []string{}
	aliases := map[string]string{
		"名称": "name", "简称": "name", "name": "name",
		"板块": "sector", "行业": "sector", "sector": "sector",
		"市场": "exchange", "交易所": "exchange", "exchange": "exchange",
	}
	for _, token := range tokens {
		if strings.ContainsAny(token, "=：:") {
			parts := regexp.MustCompile(`[=：:]`).Split(token, 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				mapped := aliases[key]
				if mapped == "" {
					mapped = aliases[strings.ToLower(key)]
				}
				if mapped != "" {
					fields[mapped] = strings.TrimSpace(parts[1])
					continue
				}
			}
		}
		rest = append(rest, token)
	}
	return fields, rest
}

// WatchCommand 兼容 Python 版的自选池文本指令，供终端和调试使用。
func WatchCommand(store *Store, max int, text string) (string, bool, error) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return "", false, nil
	}
	if clean == "自选" || clean == "自选列表" || clean == "自选池" || clean == "我的自选" ||
		clean == "查看自选" || clean == "股票池" || clean == "watchlist" {
		return WatchlistText(store.Watchlist(), max), true, nil
	}
	for _, prefix := range []string{"添加自选", "加自选", "新增自选"} {
		if strings.HasPrefix(clean, prefix) {
			args := strings.Fields(strings.TrimSpace(clean[len(prefix):]))
			if len(args) == 0 {
				return "用法：添加自选 002236 大华股份 AI视觉", true, nil
			}
			fields, rest := splitFields(args[1:])
			name := fields["name"]
			sector := fields["sector"]
			exchange := fields["exchange"]
			if name == "" && len(rest) > 0 {
				name = rest[0]
				rest = rest[1:]
			}
			if sector == "" && len(rest) > 0 {
				sector = rest[0]
			}
			if exchange == "" && len(rest) > 1 {
				exchange = rest[1]
			}
			msg, err := AddWatch(store, max, args[0], name, sector, exchange)
			return msg, true, err
		}
	}
	for _, prefix := range []string{"修改自选", "改自选"} {
		if strings.HasPrefix(clean, prefix) {
			args := strings.Fields(strings.TrimSpace(clean[len(prefix):]))
			if len(args) == 0 {
				return "用法：修改自选 002236 板块=AI视觉", true, nil
			}
			fields, rest := splitFields(args[1:])
			name := fields["name"]
			sector := fields["sector"]
			exchange := fields["exchange"]
			if name == "" && len(rest) > 0 {
				name = rest[0]
				rest = rest[1:]
			}
			if sector == "" && len(rest) > 0 {
				sector = rest[0]
			}
			msg, err := UpdateWatch(store, args[0], name, sector, exchange)
			return msg, true, err
		}
	}
	for _, prefix := range []string{"刷新自选", "删除自选", "删自选", "移除自选"} {
		if strings.HasPrefix(clean, prefix) {
			args := strings.Fields(strings.TrimSpace(clean[len(prefix):]))
			if len(args) == 0 {
				return "用法：删除自选 002236", true, nil
			}
			if strings.HasPrefix(prefix, "刷新") {
				current, ok := store.GetWatch(args[0])
				if !ok {
					return "自选池里没有 " + args[0], true, nil
				}
				current.Exchange = InferExchange(current.Symbol)
				_ = store.UpsertWatch(current)
				return fmt.Sprintf("✅ 已刷新 %s，交易所重置为 %s", current.Symbol, current.Exchange), true, nil
			}
			msg, err := DeleteWatch(store, args[0])
			return msg, true, err
		}
	}
	return "", false, nil
}

// ParseWatchIndex 把 "#12" 解析成编号，供界面快捷操作使用。
func ParseWatchIndex(text string) (int, bool) {
	clean := strings.TrimPrefix(strings.TrimSpace(text), "#")
	v, err := strconv.Atoi(clean)
	return v, err == nil
}
