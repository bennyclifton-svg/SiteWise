package llm

import "strings"

// Rates are a model's list prices in US dollars per million tokens:
// uncached input, output, input read from the cache and input written to
// it. Above, when set, are the rates for a call whose prompt is longer than
// LongPrompt tokens.
type Rates struct {
	In, Out, CacheRead, CacheWrite float64
	LongPrompt                     int64
	Above                          *Rates
}

// prices are Anthropic's list prices as of 8 December 2026. They are used
// only to estimate what a work run cost against an org's monthly cap; they
// are not an invoice, and through OpenRouter the real charge can differ.
// Every figure shown from them is labelled an estimate.
var prices = map[string]Rates{
	"claude-opus-5-5":   {In: 4, Out: 20, CacheRead: 0.20, CacheWrite: 5},
	"claude-sonnet-5-5": {In: 2, Out: 10, CacheRead: 0.10, CacheWrite: 2.50},
	"claude-haiku-5-5": {In: 0.10, Out: 0.50, CacheRead: 0.01, CacheWrite: 0.125, LongPrompt: 100_000,
		Above: &Rates{In: 0.50, Out: 2.50, CacheRead: 0.05, CacheWrite: 0.625}},
	"claude-fable-5-2": {In: 8, Out: 40, CacheRead: 0.20, CacheWrite: 10},
}

// unknownModel is the price an unlisted model is counted at: Opus's, so an
// unknown model never looks cheaper than the default.
const unknownModel = "claude-opus-5-5"

// Usage is one call's tokens.
type Usage struct {
	In, Out, CacheRead, CacheWrite int64
}

// canonical is a model id in Anthropic's spelling: OpenRouter's
// "anthropic/claude-opus-5.5" is "claude-opus-5-5".
func canonical(model string) string {
	model = strings.TrimPrefix(model, "anthropic/")
	if i := strings.IndexByte(model, ':'); i >= 0 {
		model = model[:i]
	}
	return strings.ReplaceAll(model, ".", "-")
}

// RatesOf are the rates a model is counted at, and whether it is listed.
func RatesOf(model string) (Rates, bool) {
	r, ok := prices[canonical(model)]
	if !ok {
		return prices[unknownModel], false
	}
	return r, true
}

// CostMicros is one call's estimated cost in millionths of a dollar. A
// call's prompt is its uncached input and both kinds of cached input
// together; that length decides a tiered model's rate.
func CostMicros(model string, u Usage) int64 {
	r, _ := RatesOf(model)
	if r.Above != nil && u.In+u.CacheRead+u.CacheWrite > r.LongPrompt {
		r = *r.Above
	}
	// Dollars per million tokens times tokens is micro-dollars exactly.
	micros := float64(u.In)*r.In + float64(u.Out)*r.Out + float64(u.CacheRead)*r.CacheRead + float64(u.CacheWrite)*r.CacheWrite
	return int64(micros + 0.5)
}
