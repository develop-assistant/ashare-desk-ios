package engine

import (
	"math"
	"sort"
	"time"
)

// Frame 一段前复权日线。指标列与基础列分开存放，方便按名字取序列。
type Frame struct {
	Symbol string
	Dates  []time.Time
	Open   []float64
	High   []float64
	Low    []float64
	Close  []float64
	Volume []float64
	Amount []float64
	Ind    map[string][]float64
}

// NewFrame 创建空 Frame。
func NewFrame(symbol string) *Frame {
	return &Frame{Symbol: symbol, Ind: map[string][]float64{}}
}

// Len 返回 K 线数量。
func (f *Frame) Len() int {
	if f == nil {
		return 0
	}
	return len(f.Dates)
}

// Col 按名字取序列，支持基础列与指标列。
func (f *Frame) Col(name string) []float64 {
	if f == nil {
		return nil
	}
	switch name {
	case "open":
		return f.Open
	case "high":
		return f.High
	case "low":
		return f.Low
	case "close":
		return f.Close
	case "volume":
		return f.Volume
	case "amount":
		return f.Amount
	}
	return f.Ind[name]
}

// At 取第 i 根 K 线的列值，越界返回 NaN。
func (f *Frame) At(name string, i int) float64 {
	col := f.Col(name)
	if i < 0 || i >= len(col) {
		return math.NaN()
	}
	return col[i]
}

// Last 取最后一根 K 线的列值。
func (f *Frame) Last(name string) float64 { return f.At(name, f.Len()-1) }

// Prev 取倒数第二根。
func (f *Frame) Prev(name string) float64 { return f.At(name, f.Len()-2) }

// Tail 只保留最后 n 根，指标一起切片。
func (f *Frame) Tail(n int) *Frame {
	if f == nil || n <= 0 || n >= f.Len() {
		return f
	}
	start := f.Len() - n
	out := &Frame{Symbol: f.Symbol, Ind: map[string][]float64{}}
	out.Dates = append([]time.Time(nil), f.Dates[start:]...)
	out.Open = append([]float64(nil), f.Open[start:]...)
	out.High = append([]float64(nil), f.High[start:]...)
	out.Low = append([]float64(nil), f.Low[start:]...)
	out.Close = append([]float64(nil), f.Close[start:]...)
	out.Volume = append([]float64(nil), f.Volume[start:]...)
	out.Amount = append([]float64(nil), f.Amount[start:]...)
	for k, v := range f.Ind {
		if len(v) >= f.Len() {
			out.Ind[k] = append([]float64(nil), v[start:]...)
		}
	}
	return out
}

// Clone 深拷贝。
func (f *Frame) Clone() *Frame {
	return f.Tail(f.Len())
}

// DropTodayIntraday 在收盘前丢弃当天未完成的日线，避免用半根 K 线做次日计划。
func (f *Frame) DropTodayIntraday(now time.Time) {
	if f == nil || f.Len() == 0 {
		return
	}
	today := dateOnly(now)
	last := dateOnly(f.Dates[f.Len()-1])
	if !last.Equal(today) {
		return
	}
	// 15:05 之后视为收盘数据可用。
	if now.Hour() < 15 || (now.Hour() == 15 && now.Minute() < 5) {
		f.cutTail(1)
	}
}

func (f *Frame) cutTail(n int) {
	if n <= 0 || f.Len() == 0 {
		return
	}
	if n >= f.Len() {
		n = f.Len()
	}
	end := f.Len() - n
	f.Dates = f.Dates[:end]
	f.Open = f.Open[:end]
	f.High = f.High[:end]
	f.Low = f.Low[:end]
	f.Close = f.Close[:end]
	f.Volume = f.Volume[:end]
	f.Amount = f.Amount[:end]
	for k, v := range f.Ind {
		if len(v) > end {
			f.Ind[k] = v[:end]
		}
	}
}

func nan() float64 { return math.NaN() }

// Valid 非 NaN 且有限。
func Valid(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// Pick 有效值返回自身，否则返回默认值。
func Pick(x, def float64) float64 {
	if Valid(x) {
		return x
	}
	return def
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// ParseDate 支持 YYYY-MM-DD 与 RFC3339。
func ParseDate(text string) (time.Time, bool) {
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02 15:04", time.RFC3339, "2006/01/02"} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t, true
		}
	}
	if len(text) >= 10 {
		if t, err := time.ParseInLocation("2006-01-02", text[:10], time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// DateText 2006-01-02。
func DateText(t time.Time) string { return t.Format("2006-01-02") }

// SortAndDedup 按日期排序并去重，保留最后一根。
func (f *Frame) SortAndDedup() {
	n := f.Len()
	if n == 0 {
		return
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return f.Dates[idx[a]].Before(f.Dates[idx[b]]) })
	out := &Frame{Symbol: f.Symbol, Ind: map[string][]float64{}}
	seen := map[string]bool{}
	for _, i := range idx {
		key := DateText(f.Dates[i])
		if seen[key] {
			continue
		}
		seen[key] = true
		out.Dates = append(out.Dates, f.Dates[i])
		out.Open = append(out.Open, f.Open[i])
		out.High = append(out.High, f.High[i])
		out.Low = append(out.Low, f.Low[i])
		out.Close = append(out.Close, f.Close[i])
		out.Volume = append(out.Volume, f.Volume[i])
		out.Amount = append(out.Amount, f.Amount[i])
	}
	*f = *out
}

// Row 提取第 i 根到 map，供通用逻辑使用。
func (f *Frame) Row(i int) map[string]float64 {
	out := map[string]float64{}
	for _, name := range []string{"open", "high", "low", "close", "volume", "amount"} {
		out[name] = f.At(name, i)
	}
	for k := range f.Ind {
		out[k] = f.At(k, i)
	}
	return out
}

// lastReturn 最新一根相对前收的涨跌幅。
func lastReturn(f *Frame) (float64, bool) {
	if f == nil || f.Len() < 2 {
		return 0, false
	}
	prev := f.Close[f.Len()-2]
	last := f.Close[f.Len()-1]
	if prev <= 0 || !Valid(prev) || !Valid(last) {
		return 0, false
	}
	return last/prev - 1, true
}
