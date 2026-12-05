package engine

import (
	"fmt"
	"math"
)

// BarFlags 行情质量检查。只做判断，不修改行情。
func BarFlags(f *Frame, symbol, name, asof string, maxStaleDays int) QualityFlag {
	flag := QualityFlag{Symbol: symbol, Notes: []string{}}
	label := name
	if label == "" {
		label = symbol
	}
	if f == nil || f.Len() == 0 {
		flag.Missing = true
		flag.Notes = append(flag.Notes, label+" 没有行情")
		return flag
	}
	i := f.Len() - 1
	closePrice, openPrice := f.Close[i], f.Open[i]
	high, low := f.High[i], f.Low[i]
	if !Valid(closePrice) || !Valid(openPrice) || !Valid(high) || !Valid(low) || closePrice <= 0 {
		flag.Anomaly = true
		flag.Notes = append(flag.Notes, label+" 价格无效")
		return flag
	}
	asofTime := Now()
	if asof != "" {
		if t, ok := ParseDate(asof); ok {
			asofTime = t
		}
	}
	age := int(dateOnly(asofTime).Sub(dateOnly(f.Dates[i])).Hours() / 24)
	if age < 0 {
		age = 0
	}
	flag.StaleDays = age
	if age > maxStaleDays {
		flag.Notes = append(flag.Notes, fmt.Sprintf("%s 行情已过期 %d 天", label, age))
	}
	if f.Volume[i] <= 0 {
		flag.Suspended = true
		flag.Notes = append(flag.Notes, label+" 成交量为 0，疑似停牌")
	}
	if high < math.Max(openPrice, closePrice)-1e-6 || low > math.Min(openPrice, closePrice)+1e-6 {
		flag.Anomaly = true
		flag.Notes = append(flag.Notes, label+" OHLC 关系异常")
	}
	if f.Len() >= 2 {
		prev := f.Close[i-1]
		if prev > 0 {
			pct := closePrice/prev - 1
			rate := LimitRateWithListing(symbol, name, f.Len())
			if rate > 0 {
				if pct >= rate-0.003 {
					flag.LimitUp = true
				}
				if pct <= -rate+0.003 {
					flag.LimitDown = true
				}
				if math.Abs(pct) > 0.35 {
					flag.Anomaly = true
					flag.Notes = append(flag.Notes, fmt.Sprintf("%s 单日变动 %+.1f%%，疑似除权/拆分或坏数据", label, pct*100))
				}
			} else if f.Len() <= 5 {
				flag.Notes = append(flag.Notes, label+" 处于新股上市初期，无涨跌幅限制")
			}
		}
	}
	return flag
}

// QualitySummary 批量检查，返回 flags 与汇总提示。
func QualitySummary(frames map[string]*Frame, names map[string]string, asof string, maxStaleDays int) (map[string]QualityFlag, []string) {
	flags := map[string]QualityFlag{}
	notes := []string{}
	for symbol, f := range frames {
		item := BarFlags(f, symbol, names[symbol], asof, maxStaleDays)
		flags[symbol] = item
		notes = append(notes, item.Notes...)
	}
	return flags, notes
}
