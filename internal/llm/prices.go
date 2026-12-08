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
// Every figure shown from them is labelled an estimate. A model is found by
// its longest listed family (listedAs), the way AlwaysThinks finds it, so a
// dated or minor id ("claude-fable-5-2") is priced as its own line and
// never as a cheaper relative.
var prices = map[string]Rates{
	"claude-opus-5-5":   {In: 4, Out: 20, CacheRead: 0.20, CacheWrite: 5},
	"claude-sonnet-5-5": {In: 2, Out: 10, CacheRead: 0.10, CacheWrite: 2.50},
	"claude-haiku-5-5": {In: 0.10, Out: 0.50, CacheRead: 0.01, CacheWrite: 0.125, LongPrompt: 100_000,
		Above: &Rates{In: 0.50, Out: 2.50, CacheRead: 0.05, CacheWrite: 0.625}},
	// The Fable and Mythos 5 line: 5.2 at its own price, 5 and 5.1 at theirs.
	"claude-fable-5-2":  {In: 8, Out: 40, CacheRead: 0.20, CacheWrite: 10},
	"claude-mythos-5-2": {In: 8, Out: 40, CacheRead: 0.20, CacheWrite: 10},
	"claude-fable-5":    {In: 10, Out: 50, CacheRead: 1, CacheWrite: 12.50},
	"claude-mythos-5":   {In: 10, Out: 50, CacheRead: 1, CacheWrite: 12.50},
}

// unknownModel is the price an unlisted model is counted at when nothing
// better is known: Opus's. A work-model pick is refused unless its price is
// known (listed here, or in OpenRouter's list), so this is only the server's
// own default under a name this table does not hold.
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

// family reports whether model, in either spelling, is base or one of its
// later ids: "claude-fable-5-2" and "anthropic/claude-fable-5.2" are both
// of "claude-fable-5"; "claude-opus-5" is not of "claude-opus-5-5".
func family(model, base string) bool {
	id := canonical(model)
	return id == base || strings.HasPrefix(id, base+"-")
}

// listedAs is the longest listed family model belongs to, or "".
func listedAs(model string) string {
	best := ""
	for k := range prices {
		if len(k) > len(best) && family(model, k) {
			best = k
		}
	}
	return best
}

// RatesOf are the rates a model is counted at, and whether it is listed.
func RatesOf(model string) (Rates, bool) {
	if k := listedAs(model); k != "" {
		return prices[k], true
	}
	return prices[unknownModel], false
}

// Rates are the model's prices as OpenRouter lists them. OpenRouter states
// input and output; a cached read or write it does not state is counted at
// the input price, which is never below what the cache charges.
func (m Model) Rates() Rates {
	r := Rates{In: m.InPerM, Out: m.OutPerM, CacheRead: m.InPerM, CacheWrite: m.InPerM}
	if m.CacheReadPerM != nil {
		r.CacheRead = *m.CacheReadPerM
	}
	if m.CacheWritePerM != nil {
		r.CacheWrite = *m.CacheWritePerM
	}
	return r
}

// CostMicros is one call's estimated cost in millionths of a dollar at
// SiteWise's own list (RatesOf).
func CostMicros(model string, u Usage) int64 {
	r, _ := RatesOf(model)
	return CostAt(r, u)
}

// CostAt is one call's estimated cost at the rates given. A call's prompt
// is its uncached input and both kinds of cached input together; that
// length decides a tiered model's rate.
func CostAt(r Rates, u Usage) int64 {
	if r.Above != nil && u.In+u.CacheRead+u.CacheWrite > r.LongPrompt {
		r = *r.Above
	}
	// Dollars per million tokens times tokens is micro-dollars exactly.
	micros := float64(u.In)*r.In + float64(u.Out)*r.Out + float64(u.CacheRead)*r.CacheRead + float64(u.CacheWrite)*r.CacheWrite
	return int64(micros + 0.5)
}
