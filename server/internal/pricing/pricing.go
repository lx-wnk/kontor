// Package pricing provides per-model cost estimation for Claude API token usage.
// It is intentionally kept free of parser, pipeline, and db dependencies so it
// can be imported from any layer without creating a cycle.
package pricing

import (
	"cmp"
	"regexp"

	"github.com/lx-wnk/kontor/sdk"
)

// modelPricingEntry holds per-million-token USD prices for a single model.
type modelPricingEntry struct {
	Input, Output, CacheRead, CacheCreate float64
}

// modelPricing stores per-million-token USD prices for known Claude models.
// Claude rates: platform.claude.com/docs/en/about-claude/pricing.md, read
// 2026-12-26. CacheCreate is the 5-minute cache write.
var modelPricing = map[string]modelPricingEntry{
	"claude-fable-5-2":  {8, 40, 0.2, 10},
	"claude-fable-5-1":  {10, 50, 0.25, 12.5},
	"claude-fable-5":    {10, 50, 1, 12.5},
	"claude-mythos-5-2": {8, 40, 0.2, 10},
	"claude-mythos-5-1": {10, 50, 0.25, 12.5},
	"claude-mythos-5":   {10, 50, 1, 12.5},
	"claude-opus-5-6":   {4, 20, 0.2, 5},
	"claude-opus-5-5":   {4, 20, 0.2, 5},
	"claude-opus-5":     {5, 25, 0.5, 6.25},
	"claude-opus-4-8":   {5, 25, 0.5, 6.25},
	"claude-opus-4-7":   {5, 25, 0.5, 6.25},
	"claude-opus-4-6":   {5, 25, 0.5, 6.25},
	"claude-opus-4-5":   {5, 25, 0.5, 6.25},
	"claude-opus-4-1":   {15, 75, 1.5, 18.75},
	"claude-opus-4-0":   {15, 75, 1.5, 18.75},
	"claude-opus-4":     {15, 75, 1.5, 18.75}, // claude-opus-4-20250514 without its date
	"claude-sonnet-5-6": {2, 10, 0.1, 2.5},
	"claude-sonnet-5-5": {2, 10, 0.1, 2.5},
	"claude-sonnet-5":   {2, 10, 0.2, 2.5},
	"claude-sonnet-4-6": {3, 15, 0.3, 3.75},
	"claude-sonnet-4-5": {3, 15, 0.3, 3.75},
	"claude-sonnet-4-0": {3, 15, 0.3, 3.75},
	"claude-sonnet-4":   {3, 15, 0.3, 3.75}, // claude-sonnet-4-20250514 without its date
	"claude-haiku-5-5":  {0.1, 0.5, 0.01, 0.125},
	"claude-haiku-4-5":  {1, 5, 0.1, 1.25},

	// OpenAI — source: platform.openai.com/pricing (verify before releasing).
	// Cache read = 50% of input price per OpenAI caching docs; cache write = $0.
	"gpt-5":       {5, 20, 2.5, 0},
	"gpt-5-codex": {5, 20, 2.5, 0}, // fixture model; same rate until a separate entry is published

	// Google Gemini — source: ai.google.dev/pricing (verify before releasing).
	// Context caching prices omitted (tier-dependent); set once confirmed.
	"gemini-2.5-pro":   {1.25, 10, 0, 0},
	"gemini-2.5-flash": {0.075, 0.30, 0, 0},
}

// longPromptPricing replaces a model's prices for a request whose prompt, cache
// reads and writes included, is longer than longPromptTokens.
var longPromptPricing = map[string]modelPricingEntry{
	"claude-haiku-5-5": {0.5, 2.5, 0.05, 0.625},
}

const (
	longPromptTokens = 100_000
	// cacheWrite1hFactor is the 1-hour cache write relative to the input price,
	// the same for every Claude model.
	cacheWrite1hFactor = 2
	perMillion         = 1_000_000.0
)

// datedSuffix matches the snapshot date some IDs carry, e.g. the -20251001 in
// claude-haiku-4-5-20251001, which is priced like its alias.
var datedSuffix = regexp.MustCompile(`-\d{8}$`)

func priceKey(model string) string { return datedSuffix.ReplaceAllString(model, "") }

// HasPricing reports whether the pricing table contains an entry for the given
// model. Without one the cost is unknown: another model's price is never used.
func HasPricing(model string) bool {
	_, ok := modelPricing[priceKey(model)]
	return ok
}

// Cost is an estimated USD cost. Unknown means that some of the usage came from
// a model without a price, so the amounts do not cover it.
type Cost struct {
	Total, CacheCreate, CacheRead float64
	Unknown                       bool
	UnknownModel                  string // one of those models
}

// Add adds o to c.
func (c *Cost) Add(o Cost) {
	c.Total += o.Total
	c.CacheCreate += o.CacheCreate
	c.CacheRead += o.CacheRead
	c.Unknown = c.Unknown || o.Unknown
	c.UnknownModel = cmp.Or(c.UnknownModel, o.UnknownModel)
}

// ResponseCost prices the usage of ONE response, which is what prices that depend
// on the prompt length need. cacheWrite1h is the part of the cache writes that
// went to the 1-hour cache.
func ResponseCost(usage sdk.TokenUsage, cacheWrite1h int, model string) Cost {
	key := priceKey(model)
	p, ok := modelPricing[key]
	if !ok && usage == (sdk.TokenUsage{}) {
		return Cost{} // the CLI's own messages, e.g. a login error
	}
	if !ok {
		return Cost{Unknown: true, UnknownModel: cmp.Or(model, "a model without a name")}
	}
	if long, tiered := longPromptPricing[key]; tiered &&
		usage.InputTokens+usage.CacheReadTokens+usage.CacheCreationTokens > longPromptTokens {
		p = long
	}
	c := cost(usage, p)
	extra := float64(cacheWrite1h) * (cacheWrite1hFactor*p.Input - p.CacheCreate) / perMillion
	c.Total += extra
	c.CacheCreate += extra
	return c
}

func cost(usage sdk.TokenUsage, p modelPricingEntry) Cost {
	c := Cost{
		CacheCreate: float64(usage.CacheCreationTokens) * p.CacheCreate / perMillion,
		CacheRead:   float64(usage.CacheReadTokens) * p.CacheRead / perMillion,
	}
	c.Total = float64(usage.InputTokens)*p.Input/perMillion +
		float64(usage.OutputTokens)*p.Output/perMillion +
		c.CacheRead + c.CacheCreate
	return c
}

// EstimateCost returns the estimated USD cost of a usage total for a model, 0
// when the model has no price (see HasPricing).
// shortcut: a total has no prompt lengths or cache lifetimes, so it is priced at
// the short-prompt and 5-minute rates; use ResponseCost where responses are known.
func EstimateCost(usage sdk.TokenUsage, model string) float64 {
	return cost(usage, modelPricing[priceKey(model)]).Total
}

// EstimateCacheCreationCost returns only the cache-write cost component.
func EstimateCacheCreationCost(usage sdk.TokenUsage, model string) float64 {
	return cost(usage, modelPricing[priceKey(model)]).CacheCreate
}

// EstimateCacheReadCost returns only the cache-read cost component.
func EstimateCacheReadCost(usage sdk.TokenUsage, model string) float64 {
	return cost(usage, modelPricing[priceKey(model)]).CacheRead
}
