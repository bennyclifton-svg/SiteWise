package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sitewise/internal/llm"
)

// The zero Limits are chat's quick turn exactly: eight rounds, a minute,
// 3,000 tokens a reply and low effort, with no project file and no second
// breakpoint.
func TestZeroLimitsAreChatsQuickTurn(t *testing.T) {
	m := &scripted{turns: []llm.Turn{{Text: "Done."}}}
	run(m, &box{}, "hello")
	got := m.sent[0]
	if got.MaxTokens != 3000 || got.Timeout != time.Minute || got.Effort != llm.EffortLow || got.CacheFirst || got.Name != "chat" {
		t.Fatalf("chat's request changed: tokens %d timeout %s effort %q cache-first %t name %q", got.MaxTokens, got.Timeout, got.Effort, got.CacheFirst, got.Name)
	}
	if strings.Count(string(got.History[0]), `"type":"text"`) != 1 {
		t.Fatalf("chat's first message is one block: %s", got.History[0])
	}
}

// A run's limits reach every call, its project file is the first block of
// the first message, and the stop words read its own limit.
func TestDeepLimitsAndTheProjectFile(t *testing.T) {
	var turns []llm.Turn
	for i := 0; i < 12; i++ {
		turns = append(turns, llm.Turn{Calls: []llm.ToolCall{call("r", "read", `{}`)}})
	}
	m := &scripted{turns: turns}
	lim := Deep
	lim.MaxRounds = 12
	file := Output{Text: "Tree 4 is retained.", Outside: "the Arborist report", Passages: []Passage{{ID: "p9", Document: "Arborist report", Page: 2, Text: "Tree 4 is retained."}}}
	res := Run(context.Background(), m, &box{}, Request{Model: "m", System: "sys", Typed: []string{"Draft the RFP."}, Today: time.Now(),
		Limits: lim, File: "<project_file>Tree 4 is retained.</project_file>", FileReads: []Output{file}}, nil)
	if res.Rounds != 12 || !strings.Contains(res.Answer.Text, "I stopped after twelve steps.") {
		t.Fatalf("rounds %d answer %q", res.Rounds, res.Answer.Text)
	}
	for _, c := range m.sent {
		if c.MaxTokens != 16000 || c.Timeout != 15*time.Minute || c.Effort != llm.EffortHigh || !c.CacheFirst || c.Name != "work" {
			t.Fatalf("a run's call: %+v", c)
		}
	}
	var first struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(m.sent[0].History[0], &first); err != nil || len(first.Content) != 2 || !strings.HasPrefix(first.Content[0].Text, "<project_file>") ||
		!strings.Contains(first.Content[1].Text, "Draft the RFP.") {
		t.Fatalf("the project file is the first block: %s", m.sent[0].History[0])
	}
	// What the file holds is in the turn's state as a tool result's would be.
	if !res.Outside || res.State.Passages["p9"].Page != 2 {
		t.Fatalf("outside %t passages %v", res.Outside, res.State.Passages)
	}
	if got := stoppedAfter(40); got != "I stopped after 40 steps." {
		t.Fatal(got)
	}
}

// A work run is not ended by two refused applies, as a chat turn is: it
// goes on to its own limit of refusals.
func TestADeepRunTakesMoreThanTwoRefusals(t *testing.T) {
	refuse := llm.Turn{Calls: []llm.ToolCall{call("a", "apply", `{"refuse":true}`)}}
	m := &scripted{turns: []llm.Turn{refuse, refuse, refuse, {Calls: []llm.ToolCall{call("b", "apply", `{}`)}}, {Text: "Two changes made."}}}
	res := Run(context.Background(), m, &box{}, Request{Model: "m", Typed: []string{"Draft the RFP."}, Today: time.Now(), Limits: Deep}, nil)
	if res.Rounds != 5 || res.Answer.Text != "Two changes made." || len(res.Cards) != 1 {
		t.Fatalf("rounds %d answer %q cards %d", res.Rounds, res.Answer.Text, len(res.Cards))
	}
	var turns []llm.Turn
	for i := 0; i < Deep.Refusals+1; i++ {
		turns = append(turns, refuse)
	}
	m = &scripted{turns: turns}
	res = Run(context.Background(), m, &box{}, Request{Model: "m", Typed: []string{"Draft the RFP."}, Today: time.Now(), Limits: Deep}, nil)
	if res.Rounds != Deep.Refusals || !strings.HasPrefix(res.Answer.Text, "I couldn't make that change.") {
		t.Fatalf("rounds %d answer %q", res.Rounds, res.Answer.Text)
	}
}
