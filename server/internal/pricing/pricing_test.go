package pricing_test

import (
	"math"
	"testing"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/claudemodel"
	"github.com/lx-wnk/kontor/server/internal/pricing"
	"github.com/stretchr/testify/require"
)

// TestHasPricing_ThirdPartyModels verifies third-party models are priced.
func TestHasPricing_ThirdPartyModels(t *testing.T) {
	for _, m := range []string{"gpt-5", "gpt-5-codex", "gemini-2.5-pro", "gemini-2.5-flash"} {
		if !pricing.HasPricing(m) {
			t.Errorf("HasPricing(%q) = false, want true", m)
		}
	}
}

func TestEstimateCost_CodexNonZeroAndDistinctFromDefault(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got := pricing.EstimateCost(usage, "gpt-5-codex")
	require.Greater(t, got, 0.0)
	sonnet := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	if math.Abs(got-sonnet) < 0.001 {
		t.Errorf("gpt-5-codex cost (%f) equals sonnet default (%f) — entry missing?", got, sonnet)
	}
}

func TestEstimateCost_GeminiProNonZeroAndDistinctFromDefault(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got := pricing.EstimateCost(usage, "gemini-2.5-pro")
	require.Greater(t, got, 0.0)
	sonnet := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	if math.Abs(got-sonnet) < 0.001 {
		t.Errorf("gemini-2.5-pro cost (%f) equals sonnet default (%f) — entry missing?", got, sonnet)
	}
}

// TestEstimateCost_ZeroUsage verifies that zero tokens produce zero cost.
func TestEstimateCost_ZeroUsage(t *testing.T) {
	got := pricing.EstimateCost(sdk.TokenUsage{}, "claude-sonnet-4-6")
	require.Equal(t, 0.0, got)
}

// TestEstimateCost_Sonnet verifies known pricing for claude-sonnet-4-6.
// Rates: input $3/M, output $15/M.
func TestEstimateCost_Sonnet(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	require.InDelta(t, 18.0, got, 0.001)
}

// TestEstimateCost_Opus verifies known pricing for claude-opus-4-6.
// Rates: input $5/M, output $25/M.
func TestEstimateCost_Opus(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got := pricing.EstimateCost(usage, "claude-opus-4-6")
	require.InDelta(t, 30.0, got, 0.001)
}

// TestEstimateCost_Haiku verifies known pricing for claude-haiku-4-5.
// Rates: input $1/M, output $5/M.
func TestEstimateCost_Haiku(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got := pricing.EstimateCost(usage, "claude-haiku-4-5")
	require.InDelta(t, 6.0, got, 0.001)
}

// An unknown model is never priced as another one: the cost is unknown.
func TestUnknownModelHasNoPrice(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	require.False(t, pricing.HasPricing("claude-fictional-model"))
	require.Zero(t, pricing.EstimateCost(usage, "claude-fictional-model"))
	require.Equal(t, pricing.Cost{Unknown: true, UnknownModel: "claude-fictional-model"}, pricing.ResponseCost(usage, 0, "claude-fictional-model"))
	require.False(t, pricing.ResponseCost(sdk.TokenUsage{}, 0, "<synthetic>").Unknown, "a line without usage hides no cost")
}

// Haiku 5.5 is priced by the prompt length of each request, cache included.
func TestResponseCost_LongPrompt(t *testing.T) {
	short := sdk.TokenUsage{InputTokens: 10_000, CacheReadTokens: 60_000, CacheCreationTokens: 30_000, OutputTokens: 1_000}
	require.InDelta(t, 0.001+0.0006+0.00375+0.0005, pricing.ResponseCost(short, 0, "claude-haiku-5-5").Total, 1e-12)

	long := short
	long.InputTokens++
	require.InDelta(t, 0.0050005+0.003+0.01875+0.0025, pricing.ResponseCost(long, 0, "claude-haiku-5-5").Total, 1e-12)
	require.InDelta(t, 0.1, pricing.EstimateCost(sdk.TokenUsage{InputTokens: 1_000_000}, "claude-haiku-5-5"), 1e-12,
		"a session total says nothing about prompt lengths")
}

// A 1-hour cache write costs twice the input price instead of 1.25 times.
func TestResponseCost_OneHourCacheWrite(t *testing.T) {
	usage := sdk.TokenUsage{CacheCreationTokens: 1_000_000}
	got := pricing.ResponseCost(usage, 400_000, "claude-opus-5-6")
	require.InDelta(t, 0.6*5+0.4*8, got.Total, 1e-9)
	require.InDelta(t, got.Total, got.CacheCreate, 1e-9)
}

// TestEstimateCost_AllComponents verifies all four token types are included.
// Sonnet rates: input $3/M, output $15/M, cacheRead $0.3/M, cacheCreate $3.75/M.
func TestEstimateCost_AllComponents(t *testing.T) {
	usage := sdk.TokenUsage{
		InputTokens:         1_000_000,
		OutputTokens:        1_000_000,
		CacheReadTokens:     1_000_000,
		CacheCreationTokens: 1_000_000,
	}
	got := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	want := 3.0 + 15.0 + 0.3 + 3.75 // = 22.05
	require.InDelta(t, want, got, 0.001)
}

// TestEstimateCacheCreationCost_Sonnet verifies sonnet cache-write pricing ($3.75/M).
func TestEstimateCacheCreationCost_Sonnet(t *testing.T) {
	usage := sdk.TokenUsage{CacheCreationTokens: 1_000_000}
	got := pricing.EstimateCacheCreationCost(usage, "claude-sonnet-4-6")
	require.InDelta(t, 3.75, got, 0.001)
}

// TestEstimateCacheCreationCost_Zero verifies zero tokens produce zero cost.
func TestEstimateCacheCreationCost_Zero(t *testing.T) {
	got := pricing.EstimateCacheCreationCost(sdk.TokenUsage{}, "claude-sonnet-4-6")
	require.Equal(t, 0.0, got)
}

// TestEstimateCacheReadCost_Sonnet verifies sonnet cache-read pricing ($0.3/M).
func TestEstimateCacheReadCost_Sonnet(t *testing.T) {
	usage := sdk.TokenUsage{CacheReadTokens: 1_000_000}
	got := pricing.EstimateCacheReadCost(usage, "claude-sonnet-4-6")
	require.InDelta(t, 0.3, got, 0.001)
}

// TestEstimateCacheReadCost_Opus verifies opus cache-read pricing ($0.5/M).
func TestEstimateCacheReadCost_Opus(t *testing.T) {
	usage := sdk.TokenUsage{CacheReadTokens: 1_000_000}
	got := pricing.EstimateCacheReadCost(usage, "claude-opus-4-6")
	require.InDelta(t, 0.5, got, 0.001)
}

// A model the pipeline can run but the table does not price would only ever show an
// unknown cost.
func TestHasPricing_EveryAllowedPipelineModel(t *testing.T) {
	for _, id := range claudemodel.IDs() {
		if !pricing.HasPricing(id) {
			t.Errorf("HasPricing(%q) = false: add its published rates to modelPricing", id)
		}
	}
}

func TestEstimateCost_CurrentModels(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000, CacheCreationTokens: 1_000_000}
	cases := map[string]float64{
		"claude-fable-5-2":  8 + 40 + 0.2 + 10,
		"claude-opus-5-6":   4 + 20 + 0.2 + 5,
		"claude-opus-5-5":   4 + 20 + 0.2 + 5,
		"claude-sonnet-5-6": 2 + 10 + 0.1 + 2.5,
		"claude-sonnet-5-5": 2 + 10 + 0.1 + 2.5,
		"claude-haiku-5-5":  0.1 + 0.5 + 0.01 + 0.125,
		"claude-fable-5-1":  10 + 50 + 0.25 + 12.5,
		"claude-opus-5":     5 + 25 + 0.5 + 6.25,
		"claude-sonnet-5":   2 + 10 + 0.2 + 2.5,
		"claude-haiku-4-5":  1 + 5 + 0.1 + 1.25,
	}
	for model, want := range cases {
		require.InDelta(t, want, pricing.EstimateCost(usage, model), 0.001, model)
	}
}

func TestEstimateCost_DatedIDPricedLikeItsAlias(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	require.True(t, pricing.HasPricing("claude-haiku-4-5-20251001"))
	require.InDelta(t, pricing.EstimateCost(usage, "claude-haiku-4-5"), pricing.EstimateCost(usage, "claude-haiku-4-5-20251001"), 0.0001)
}

// TestEstimateCost_PartialTokenCounts verifies fractional pricing (500k tokens each).
func TestEstimateCost_PartialTokenCounts(t *testing.T) {
	// 500k input + 500k output for sonnet = $1.50 + $7.50 = $9.00
	usage := sdk.TokenUsage{InputTokens: 500_000, OutputTokens: 500_000}
	got := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	require.InDelta(t, 9.0, got, 0.001)
}

// TestEstimateCost_Sonnet4_5 verifies claude-sonnet-4-5 has the same price as sonnet-4-6.
func TestEstimateCost_Sonnet4_5(t *testing.T) {
	usage := sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	got45 := pricing.EstimateCost(usage, "claude-sonnet-4-5")
	got46 := pricing.EstimateCost(usage, "claude-sonnet-4-6")
	require.InDelta(t, got46, got45, 0.0001)
}
