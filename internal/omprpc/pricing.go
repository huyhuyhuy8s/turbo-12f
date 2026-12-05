package omprpc

import "strings"

type tokenRates struct {
	inputPer1M      float64
	outputPer1M     float64
	cacheReadPer1M  float64
	cacheWritePer1M float64
}

var effortSuffixes = []string{"-xhigh", "-high", "-medium", "-low"}

func normalizeModelForPricing(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if _, after, ok := strings.Cut(m, "/"); ok && after != "" {
		m = after
	}
	for _, suf := range effortSuffixes {
		if base, ok := strings.CutSuffix(m, suf); ok {
			m = base
			break
		}
	}
	return m
}

func ratesForModel(model string) (tokenRates, bool) {
	m := normalizeModelForPricing(model)
	switch {
	case m == "":
		return tokenRates{}, false
	case strings.Contains(m, "claude-opus-4-5") || strings.Contains(m, "claude-opus-4.5") ||
		strings.Contains(m, "claude-opus-4-6") || strings.Contains(m, "claude-opus-4.6") ||
		strings.Contains(m, "claude-opus-5"):
		return tokenRates{5.0, 25.0, 0.50, 6.25}, true
	case strings.Contains(m, "claude-opus"):
		return tokenRates{15.0, 75.0, 1.50, 18.75}, true
	case strings.Contains(m, "claude-sonnet"):
		return tokenRates{3.0, 15.0, 0.30, 3.75}, true
	case strings.Contains(m, "claude-haiku"):
		return tokenRates{0.80, 4.0, 0.08, 1.00}, true
	case strings.Contains(m, "gemini-2.5-flash") || strings.Contains(m, "gemini-3-flash") ||
		strings.Contains(m, "gemini-flash") || m == "flash":
		return tokenRates{0.30, 2.50, 0.075, 0}, true
	case strings.Contains(m, "gemini-4-hydrogen"):
		return tokenRates{1.50, 7.50, 0.075, 1.50}, true
	case strings.Contains(m, "gemini-2.5-pro") || strings.Contains(m, "gemini-3-pro") ||
		strings.Contains(m, "gemini-4-neon") || strings.Contains(m, "gemini-pro") ||
		strings.HasPrefix(m, "gemini-"):
		return tokenRates{1.25, 10.0, 0.3125, 0}, true
	case strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "gpt-4o") ||
		strings.Contains(m, "codex") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		return tokenRates{2.50, 10.0, 0.625, 0}, true
	default:
		return tokenRates{}, false
	}
}

func EstimateCostUSD(u ModelUsage) float64 {
	if u.Input+u.Output+u.CacheRead+u.CacheWrite == 0 {
		return 0
	}
	r, ok := ratesForModel(u.Model)
	if !ok {
		return 0
	}
	const perM = 1_000_000.0
	return (float64(u.Input)*r.inputPer1M +
		float64(u.Output)*r.outputPer1M +
		float64(u.CacheRead)*r.cacheReadPer1M +
		float64(u.CacheWrite)*r.cacheWritePer1M) / perM
}

func EffectiveCostUSD(u ModelUsage) float64 {
	if u.CostUSD > 0 {
		return u.CostUSD
	}
	return EstimateCostUSD(u)
}
