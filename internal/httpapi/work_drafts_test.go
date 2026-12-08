package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

// runRounds counts the tool results a run's conversation holds so far.
func runRounds(conv llm.Conversation) int {
	n := 0
	for _, raw := range conv.History {
		if strings.Contains(string(raw), `"tool_result"`) {
			n++
		}
	}
	return n
}

// runWhys lists the Why of each card waiting in a run's thread.
func runWhys(t *testing.T, m *member, project, conversation string) []string {
	t.Helper()
	var thread struct {
		Turns []struct {
			Answer struct {
				Events []struct {
					Card *struct {
						Kind string `json:"kind"`
						Why  string `json:"why"`
					} `json:"card"`
				} `json:"events"`
			} `json:"answer"`
		} `json:"turns"`
	}
	m.getJSON(t, "/api/projects/"+project+"/chat?conversation="+conversation, &thread)
	var out []string
	for _, turn := range thread.Turns {
		for _, e := range turn.Answer.Events {
			if e.Card != nil && e.Card.Kind == "prepared" {
				out = append(out, e.Card.Why)
			}
		}
	}
	return out
}

// A run's draft lands at once only over nothing the PM wrote: a field empty
// on the item, or one still drafted and not yet confirmed. A draft over the
// question the PM typed waits for the click, and the PM's words stay
// (review finding 1; the plan's decision 2).
func TestWorkRunNeverDraftsOverWhatThePMTyped(t *testing.T) {
	_, m, project, _ := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if secondReader(conv) {
			in, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"n": 1, "verdict": "ok"}}})
			return llm.Turn{Calls: []llm.ToolCall{{ID: "v1", Name: "verdicts", Input: in}}, StopReason: "tool_use"}
		}
		switch runRounds(conv) {
		case 0: // empty on the item: lands
			return applyCall("delivery", false, op("delivery.edit", map[string]any{"item": "RFI-001",
				"subject": "Footing depth at the rear wall", "drafted": map[string]any{"subject": "RFI-001's title"}}))
		case 1: // drafted and not yet confirmed: lands again
			return applyCall("delivery", false, op("delivery.edit", map[string]any{"item": "RFI-001",
				"subject": "RFI-001: footing depth at the rear wall", "drafted": map[string]any{"subject": "RFI-001's title"}}))
		case 2: // the PM typed it: waits
			return applyCall("delivery", false, op("delivery.edit", map[string]any{"item": "RFI-001",
				"question": "Confirm the footing depth to the rear wall at grid C.", "drafted": map[string]any{"question": "the drawings"}}))
		}
		return llm.Turn{Text: "Drafted the subject; the question waits.", StopReason: "end_turn"}
	}, nil)
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Footing depth", "question": "Confirm the footing depth to the rear wall.", "raised_by": "Greyhaven Builders", "raised_on": "2026-11-02", "owner_text": "Axis Engineering"}))

	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Tidy RFI-001."}, http.StatusAccepted)
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Waiting != 1 {
		t.Fatalf("ended %+v", done)
	}
	d := itemDetails(t, m, project, "Footing depth")
	if d["question"] != "Confirm the footing depth to the rear wall." || draftedOf(d)["question"] != nil {
		t.Fatalf("the PM's question was written over: %+v", d)
	}
	if d["subject"] != "RFI-001: footing depth at the rear wall" || draftedOf(d)["subject"] == nil {
		t.Fatalf("the empty subject was not drafted at once: %+v", d)
	}
	if whys := runWhys(t, m, project, done.ConversationID); len(whys) != 1 || !strings.Contains(whys[0], "waits for your click") {
		t.Fatalf("waiting cards %q", whys)
	}
}

// A run's change waits for the click even when its file and its reads held
// nothing from outside: the PM did not see it made (review finding 5).
func TestWorkRunChangesWaitWithNothingOutside(t *testing.T) {
	_, m, project, _ := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if runRounds(conv) == 0 {
			return applyCall("cost_plan", false, op("cost_plan.add_line", map[string]any{"label": "Deeper footings", "section": "construction", "system": "structure"}))
		}
		return llm.Turn{Text: "Prepared a cost line.", StopReason: "end_turn"}
	}, nil)
	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Add what deeper footings cost."}, http.StatusAccepted)
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Waiting != 1 {
		t.Fatalf("ended %+v", done)
	}
	if strings.Contains(m.plainRead(t, project, "cost_plan"), "Deeper footings") {
		t.Fatal("a run's Cost Plan change was applied without the click")
	}
	whys := runWhys(t, m, project, done.ConversationID)
	if len(whys) != 1 || whys[0] != "SiteWise prepared this in the background, so it waits for your click." {
		t.Fatalf("waiting cards %q", whys)
	}
}
