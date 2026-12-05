package omprpc_test

import (
	"math"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestEstimateCostUSDByModelFamily(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		usage omprpc.ModelUsage
		want  float64
	}{
		{
			name:  "gemini-4-hydrogen with cache read and effort suffix",
			usage: omprpc.ModelUsage{Model: "gemini-4-hydrogen-medium", Input: 1_000_000, Output: 100_000, CacheRead: 1_000_000, CacheWrite: 100_000},
			want:  1.50 + 0.75 + 0.075 + 0.15,
		},
		{
			name:  "gemini-4-neon with effort suffix",
			usage: omprpc.ModelUsage{Model: "gemini-4-neon-medium", Input: 1_000_000, Output: 100_000, CacheRead: 400_000},
			want:  1.25 + 1.0 + 0.125,
		},
		{
			name:  "gemini flash",
			usage: omprpc.ModelUsage{Model: "google/gemini-2.5-flash", Input: 1_000_000, Output: 1_000_000},
			want:  0.30 + 2.50,
		},
		{
			name:  "claude sonnet with cache",
			usage: omprpc.ModelUsage{Model: "claude-sonnet-4-5", Input: 1_000_000, Output: 100_000, CacheRead: 1_000_000, CacheWrite: 100_000},
			want:  3.0 + 1.50 + 0.30 + 0.375,
		},
		{
			name:  "claude opus 4.5",
			usage: omprpc.ModelUsage{Model: "claude-opus-4-5", Input: 1_000_000, Output: 100_000},
			want:  5.0 + 2.50,
		},
		{
			name:  "claude haiku",
			usage: omprpc.ModelUsage{Model: "claude-haiku-4-5", Input: 1_000_000, Output: 1_000_000},
			want:  0.80 + 4.0,
		},
		{
			name:  "gpt-5",
			usage: omprpc.ModelUsage{Model: "gpt-5", Input: 1_000_000, Output: 100_000},
			want:  2.50 + 1.0,
		},
		{
			name:  "unknown model returns zero",
			usage: omprpc.ModelUsage{Model: "unknown-local-model", Input: 1000, Output: 500},
			want:  0,
		},
		{
			name:  "zero tokens returns zero",
			usage: omprpc.ModelUsage{Model: "claude-sonnet-4-5"},
			want:  0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := omprpc.EstimateCostUSD(tc.usage)
			if !almostEqual(got, tc.want) {
				t.Fatalf("EstimateCostUSD(%+v) = %v, want %v", tc.usage, got, tc.want)
			}
		})
	}
}

func TestEffectiveCostUSDPrefersReportedCost(t *testing.T) {
	t.Parallel()
	reported := omprpc.ModelUsage{Model: "claude-sonnet-4-5", Input: 1_000_000, CostUSD: 0.42}
	if got := omprpc.EffectiveCostUSD(reported); !almostEqual(got, 0.42) {
		t.Fatalf("EffectiveCostUSD(reported) = %v, want 0.42", got)
	}
	unreported := omprpc.ModelUsage{Model: "gemini-4-neon", Input: 1_000_000}
	if got := omprpc.EffectiveCostUSD(unreported); !almostEqual(got, 1.25) {
		t.Fatalf("EffectiveCostUSD(unreported) = %v, want 1.25", got)
	}
}
