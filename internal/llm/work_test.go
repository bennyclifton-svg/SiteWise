package llm

import (
	"context"
	"encoding/json"
	"testing"
)

// Opus 5.5 and the Fable and Mythos 5 line refuse thinking "disabled" at
// every effort, under either spelling and whether or not OpenRouter's list
// has been read, so the client always sends thinking on for them. Sonnet
// 5.5 takes "between_tools" and Haiku 5.5 "disabled".
func TestModelsThatCannotSwitchThinkingOff(t *testing.T) {
	direct := newWithTalk(Options{}, nil)
	for model, want := range map[string]bool{
		"claude-opus-5-5": true, "anthropic/claude-opus-5.5": true,
		"claude-fable-5": true, "claude-fable-5-1": true, "claude-fable-5-2": true,
		"anthropic/claude-fable-5": true, "anthropic/claude-fable-5.2": true,
		"claude-mythos-5-2": true, "anthropic/claude-mythos-5.2": true,
		"claude-opus-5": false, "anthropic/claude-opus-5": false,
		"claude-sonnet-5-5": false, "anthropic/claude-sonnet-5.5": false,
		"claude-haiku-5-5": false, "anthropic/claude-haiku-5.5": false,
		"claude-opus-4-8": false, "zeta/plain": false,
	} {
		if got := direct.mustThink(model); got != want {
			t.Errorf("%s: mustThink %t, want %t", model, got, want)
		}
	}
	// What each sends when the caller asked for thinking off.
	for model, want := range map[string]string{
		"claude-opus-5-5":             "adaptive",
		"anthropic/claude-fable-5.2":  "adaptive",
		"claude-sonnet-5-5":           "between_tools",
		"anthropic/claude-sonnet-5.5": "between_tools",
		"claude-haiku-5-5":            "disabled",
	} {
		var seen Conversation
		c := newWithTalk(Options{}, func(_ context.Context, conv Conversation, _ func(string)) (Turn, error) {
			seen = conv
			return Turn{StopReason: "end_turn"}, nil
		})
		if _, err := c.Converse(context.Background(), Conversation{Model: model}, nil); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(conversationParams(seen))
		var body struct {
			Thinking map[string]any `json:"thinking"`
		}
		_ = json.Unmarshal(raw, &body)
		if body.Thinking["type"] != want {
			t.Errorf("%s: thinking %v, want %s", model, body.Thinking["type"], want)
		}
	}
}

// Chat's quick turn sends what it sent before: low effort, one breakpoint.
// A work run asks for high effort and two more breakpoints: the project
// file and the conversation's tail.
func TestEffortAndTheFirstBlockBreakpoint(t *testing.T) {
	first := UserTexts("THE PROJECT FILE", "the instruction")
	decode := func(conv Conversation) map[string]any {
		raw, err := json.Marshal(conversationParams(conv))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		return m
	}
	quick := decode(Conversation{Model: "claude-haiku-5-5", History: []json.RawMessage{first}})
	if quick["output_config"].(map[string]any)["effort"] != "low" || quick["cache_control"] != nil {
		t.Fatalf("chat's request changed: %v %v", quick["output_config"], quick["cache_control"])
	}
	block := quick["messages"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
	if block["cache_control"] != nil {
		t.Fatal("chat's first message carries no breakpoint")
	}
	deep := decode(Conversation{Model: "claude-opus-5-5", Effort: EffortHigh, CacheFirst: true, Think: true, History: []json.RawMessage{first, UserText("later")}})
	if deep["output_config"].(map[string]any)["effort"] != "high" || deep["cache_control"] == nil {
		t.Fatalf("a run's request: %v %v", deep["output_config"], deep["cache_control"])
	}
	msgs := deep["messages"].([]any)
	blocks := msgs[0].(map[string]any)["content"].([]any)
	if blocks[0].(map[string]any)["cache_control"] == nil || blocks[1].(map[string]any)["cache_control"] != nil {
		t.Fatalf("the breakpoint belongs on the project file only: %v", blocks)
	}
	if msgs[1].(map[string]any)["content"].([]any)[0].(map[string]any)["cache_control"] != nil {
		t.Fatal("only the first message is marked")
	}
}

func TestCostEstimates(t *testing.T) {
	million := int64(1_000_000)
	for _, c := range []struct {
		model string
		u     Usage
		want  int64
	}{
		{"claude-opus-5-5", Usage{In: million, Out: million}, 24_000_000},
		{"anthropic/claude-opus-5.5", Usage{CacheRead: million, CacheWrite: million}, 5_200_000},
		{"claude-sonnet-5-5", Usage{In: million, Out: million, CacheRead: million, CacheWrite: million}, 14_600_000},
		{"claude-fable-5-2", Usage{In: 1000, Out: 1000}, 48_000},
		// Haiku: the short-prompt rate, then the long one past 100K tokens.
		{"claude-haiku-5-5", Usage{In: 100_000, Out: 1000}, 10_500},
		{"claude-haiku-5-5", Usage{In: 100_001, Out: 1000}, 52_501},
		// An unknown model is counted at Opus's rates, never cheaper.
		{"acme/mystery", Usage{In: million}, 4_000_000},
	} {
		if got := CostMicros(c.model, c.u); got != c.want {
			t.Errorf("%s %+v: %d micro-dollars, want %d", c.model, c.u, got, c.want)
		}
	}
	if _, listed := RatesOf("acme/mystery"); listed {
		t.Fatal("an unknown model is not listed")
	}
}
