package engine

import "math"

// ExternalRisk 外盘风险。只减仓或否决，利好不加仓。
type ExternalRisk struct {
	Scale         float64 `json:"scale"`
	BlockProTrend bool    `json:"block_pro_trend"`
	Note          string  `json:"note"`
}

// NoExternal 默认不因外盘加减仓。
func NoExternal() ExternalRisk {
	return ExternalRisk{Scale: 1, Note: "外盘没有纳入，不因外盘加减仓。"}
}

// AssessOverseas 根据隔夜涨跌给出风险预算折扣。
func AssessOverseas(moves map[string]float64) ExternalRisk {
	if len(moves) == 0 {
		return ExternalRisk{Scale: 1, Note: "外盘没取到。不因外盘加减仓，上涨也不加码。开盘前可以再跑一次扫描。"}
	}
	worst := math.Inf(1)
	sum := 0.0
	detail := ""
	first := true
	for name, value := range moves {
		if value < worst {
			worst = value
		}
		sum += value
		if !first {
			detail += "，"
		}
		detail += name + pctSigned(value)
		first = false
	}
	average := sum / float64(len(moves))
	if worst <= -0.025 || (len(moves) >= 2 && average <= -0.018) {
		return ExternalRisk{Scale: 0.5, BlockProTrend: true,
			Note: "外盘剧烈走弱（" + detail + "）。放弃突破、回踩和区间低吸；情绪确认预算打到五折。外盘上涨不加仓。"}
	}
	if worst <= -0.015 || average <= -0.012 {
		return ExternalRisk{Scale: 0.6,
			Note: "外盘走弱（" + detail + "）。风险预算打到六折，不因外盘单日波动直接封杀个股。外盘上涨不加仓。"}
	}
	if worst <= -0.008 {
		return ExternalRisk{Scale: 0.75,
			Note: "外盘偏弱（" + detail + "）。风险预算打到七五折。外盘上涨不加仓。"}
	}
	return ExternalRisk{Scale: 1, Note: "外盘未触发降仓（" + detail + "）。外盘上涨不加仓。"}
}

// LoadOverseas 用腾讯日线取恒生与标普最近一根涨跌。
func LoadOverseas() ExternalRisk {
	moves := map[string]float64{}
	for label, code := range map[string]string{"恒生": "hkHSI", "标普": "usINX"} {
		f, err := fetchTencentKlineCode(code, 10, true)
		if err != nil || f == nil || f.Len() < 2 {
			continue
		}
		if ret, ok := lastReturn(f); ok {
			moves[label] = ret
		}
	}
	return AssessOverseas(moves)
}
