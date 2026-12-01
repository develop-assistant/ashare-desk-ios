package engine

import "math"

func addIndicators(f *Frame) *Frame {
	if f == nil || f.Len() < 2 {
		return f
	}
	n := f.Len()
	close := f.Close
	high := f.High
	low := f.Low
	volume := f.Volume

	set := func(name string, values []float64) { f.Ind[name] = values }

	for _, window := range []int{5, 10, 20, 30, 60, 120, 250} {
		set(itoaMA(window), rollingMean(close, window))
	}
	ema12 := ewm(close, 2.0/13.0)
	ema26 := ewm(close, 2.0/27.0)
	dif := sub(ema12, ema26)
	dea := ewm(dif, 2.0/10.0)
	bar := mul(sub(dif, dea), 2)
	gold := make([]float64, n)
	for i := range gold {
		gold[i] = 0
		if i > 0 && Valid(dif[i]) && Valid(dea[i]) && Valid(dif[i-1]) && Valid(dea[i-1]) {
			if dif[i] > dea[i] && dif[i-1] <= dea[i-1] {
				gold[i] = 1
			}
		}
	}
	set("DIF", dif)
	set("DEA", dea)
	set("MACD_BAR", bar)
	set("MACD_GOLD", gold)

	gain := make([]float64, n)
	loss := make([]float64, n)
	for i := range close {
		if i == 0 || !Valid(close[i]) || !Valid(close[i-1]) || close[i-1] == 0 {
			gain[i], loss[i] = nan(), nan()
			continue
		}
		d := close[i] - close[i-1]
		if d > 0 {
			gain[i], loss[i] = d, 0
		} else {
			gain[i], loss[i] = 0, -d
		}
	}
	avgGain := rollingMean(gain, 14)
	avgLoss := rollingMean(loss, 14)
	rsi := make([]float64, n)
	for i := range rsi {
		g, l := avgGain[i], avgLoss[i]
		switch {
		case !Valid(l) || l <= 0:
			if Valid(g) && g > 0 {
				rsi[i] = 100
			} else {
				rsi[i] = 50
			}
		default:
			rs := g / l
			if !Valid(rs) {
				rsi[i] = 50
			} else {
				rsi[i] = 100 - 100/(1+rs)
			}
		}
	}
	set("RSI14", rsi)

	low9 := rollingMin(low, 9)
	high9 := rollingMax(high, 9)
	rsv := make([]float64, n)
	for i := range rsv {
		if !Valid(low9[i]) || !Valid(high9[i]) || high9[i] == low9[i] {
			rsv[i] = nan()
			continue
		}
		rsv[i] = (close[i] - low9[i]) / (high9[i] - low9[i]) * 100
	}
	k := ewm(rsv, 1.0/3.0)
	d := ewm(k, 1.0/3.0)
	kdjGold := make([]float64, n)
	for i := range kdjGold {
		kdjGold[i] = 0
		if i > 0 && Valid(k[i]) && Valid(d[i]) && Valid(k[i-1]) && Valid(d[i-1]) {
			if k[i] > d[i] && k[i-1] <= d[i-1] {
				kdjGold[i] = 1
			}
		}
	}
	set("K", k)
	set("D", d)
	set("KDJ_GOLD", kdjGold)

	tr := make([]float64, n)
	for i := range tr {
		if i == 0 {
			tr[i] = high[i] - low[i]
			continue
		}
		pc := close[i-1]
		tr[i] = math.Max(high[i]-low[i], math.Max(math.Abs(high[i]-pc), math.Abs(low[i]-pc)))
	}
	atr := rollingMean(tr, 14)
	atrPct := make([]float64, n)
	for i := range atrPct {
		atrPct[i] = nan()
		if Valid(atr[i]) && close[i] > 0 {
			atrPct[i] = atr[i] / close[i]
		}
	}
	set("ATR14", atr)
	set("ATR_PCT", atrPct)

	volMA5 := rollingMean(volume, 5)
	volMA20 := rollingMean(volume, 20)
	ratio := make([]float64, n)
	ratio5 := make([]float64, n)
	for i := range ratio {
		ratio[i], ratio5[i] = nan(), nan()
		if Valid(volMA20[i]) && volMA20[i] > 0 {
			ratio[i] = volume[i] / volMA20[i]
		}
		if Valid(volMA5[i]) && volMA5[i] > 0 {
			ratio5[i] = volume[i] / volMA5[i]
		}
	}
	set("VOL_MA5", volMA5)
	set("VOL_MA20", volMA20)
	set("VOL_RATIO", ratio)
	set("VOL_RATIO5", ratio5)

	bull := make([]float64, n)
	for i := range bull {
		bull[i] = 0
		if f.At("MA5", i) > f.At("MA10", i) && f.At("MA10", i) > f.At("MA20", i) &&
			Valid(f.At("MA5", i)) && Valid(f.At("MA10", i)) && Valid(f.At("MA20", i)) {
			bull[i] = 1
		}
	}
	set("MA_BULL", bull)
	set("PCT", pctChange(close, 1))
	set("PCT20", pctChange(close, 20))
	return f
}

func itoaMA(window int) string {
	switch window {
	case 5:
		return "MA5"
	case 10:
		return "MA10"
	case 20:
		return "MA20"
	case 30:
		return "MA30"
	case 60:
		return "MA60"
	case 120:
		return "MA120"
	case 250:
		return "MA250"
	}
	return "MA"
}

func rollingMean(values []float64, window int) []float64 {
	n := len(values)
	out := make([]float64, n)
	for i := range out {
		out[i] = nan()
	}
	if window <= 0 {
		return out
	}
	sum := 0.0
	count := 0
	for i := 0; i < n; i++ {
		v := values[i]
		if Valid(v) {
			sum += v
			count++
		}
		if i >= window {
			old := values[i-window]
			if Valid(old) {
				sum -= old
				count--
			}
		}
		if i >= window-1 && count == window {
			out[i] = sum / float64(window)
		}
	}
	return out
}

func rollingMin(values []float64, window int) []float64 {
	n := len(values)
	out := make([]float64, n)
	for i := range out {
		out[i] = nan()
	}
	for i := window - 1; i < n; i++ {
		m := math.Inf(1)
		ok := true
		for j := i - window + 1; j <= i; j++ {
			if !Valid(values[j]) {
				ok = false
				break
			}
			m = math.Min(m, values[j])
		}
		if ok {
			out[i] = m
		}
	}
	return out
}

func rollingMax(values []float64, window int) []float64 {
	n := len(values)
	out := make([]float64, n)
	for i := range out {
		out[i] = nan()
	}
	for i := window - 1; i < n; i++ {
		m := math.Inf(-1)
		ok := true
		for j := i - window + 1; j <= i; j++ {
			if !Valid(values[j]) {
				ok = false
				break
			}
			m = math.Max(m, values[j])
		}
		if ok {
			out[i] = m
		}
	}
	return out
}

// ewm 与 pandas ewm(adjust=False) 一致：首值作为种子，之后递推。
func ewm(values []float64, alpha float64) []float64 {
	n := len(values)
	out := make([]float64, n)
	started := false
	prev := 0.0
	for i := 0; i < n; i++ {
		v := values[i]
		if !Valid(v) {
			out[i] = nan()
			continue
		}
		if !started {
			prev = v
			started = true
		} else {
			prev = (1-alpha)*prev + alpha*v
		}
		out[i] = prev
	}
	return out
}

func pctChange(values []float64, periods int) []float64 {
	n := len(values)
	out := make([]float64, n)
	for i := range out {
		out[i] = nan()
		if i >= periods && Valid(values[i]) && Valid(values[i-periods]) && values[i-periods] != 0 {
			out[i] = (values[i]/values[i-periods] - 1) * 100
		}
	}
	return out
}

func sub(a, b []float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		out[i] = a[i] - b[i]
		if !Valid(a[i]) || !Valid(b[i]) {
			out[i] = nan()
		}
	}
	return out
}

func mul(a []float64, k float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		if Valid(a[i]) {
			out[i] = a[i] * k
		} else {
			out[i] = nan()
		}
	}
	return out
}
