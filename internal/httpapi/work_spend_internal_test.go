package httpapi

import (
	"context"
	"testing"

	"sitewise/internal/llm"
)

// listedModels is OpenRouter's list as the picker holds it, in memory.
type listedModels struct {
	byID   map[string]llm.Model
	loaded bool
}

func (l listedModels) Models(context.Context) ([]llm.Model, error) {
	var out []llm.Model
	for _, m := range l.byID {
		out = append(out, m)
	}
	return out, nil
}
func (l listedModels) Find(id string) (llm.Model, bool) { m, ok := l.byID[id]; return m, ok }
func (l listedModels) Loaded() bool                     { return l.loaded }

// A work model SiteWise's own table does not price is costed at the prices
// OpenRouter states for it, not at Opus's; a pick whose price neither knows
// never runs, so the month's cap always counts what a run costs.
func TestWorkRunsAreCostedAtThePickedModelsPrice(t *testing.T) {
	dear := llm.Model{ID: "acme/dear", InPerM: 30, OutPerM: 150}
	list := listedModels{byID: map[string]llm.Model{"acme/dear": dear, "anthropic/claude-fable-5.2": {ID: "anthropic/claude-fable-5.2", InPerM: 8, OutPerM: 40}}, loaded: true}

	r, ok := workRates(list, "acme/dear")
	if !ok || llm.CostAt(r, llm.Usage{In: 1_000_000, Out: 1_000_000}) != 180_000_000 {
		t.Fatalf("acme/dear costed at %+v (%v), want OpenRouter's 30/150", r, ok)
	}
	// Anthropic's own models keep SiteWise's list, with its cache rates.
	if r, ok := workRates(list, "anthropic/claude-fable-5.2"); !ok || r.CacheRead != 0.20 {
		t.Fatalf("fable %+v %v", r, ok)
	}
	if _, ok := workRates(list, "acme/unknown"); ok {
		t.Fatal("a model nobody prices has a known price")
	}

	for _, c := range []struct {
		models     modelList
		pick, want string
	}{
		{list, "acme/dear", "acme/dear"},
		{list, "", "claude-opus-5-5"},
		{list, "acme/gone", "claude-opus-5-5"},                                       // dropped from the list
		{listedModels{byID: map[string]llm.Model{}}, "acme/dear", "claude-opus-5-5"}, // list not read yet: price unknown
		{listedModels{byID: map[string]llm.Model{}}, "claude-sonnet-5-5", "claude-sonnet-5-5"},
	} {
		if got := workModelOf(c.models, c.pick, "claude-opus-5-5"); got != c.want {
			t.Errorf("pick %q: runs %q, want %q", c.pick, got, c.want)
		}
	}
}
