package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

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
		switch rounds(conv) {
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
		if rounds(conv) == 0 {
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

// A run registering an item received at once marks the sender's own due
// date and the row made the PM's own, each with its source, as it marks
// the item's words: nothing it writes at once is unmarked. The PM's own
// edit of either takes its mark off (review finding 4).
func TestRespondRunMarksTheDueDateAndTheOwner(t *testing.T) {
	var message string
	f, _ := workMail(t, func(_ int, conv llm.Conversation) llm.Turn {
		if secondReader(conv) {
			in, _ := json.Marshal(map[string]any{"items": []any{}})
			return llm.Turn{Calls: []llm.ToolCall{{ID: "v1", Name: "verdicts", Input: in}}, StopReason: "tool_use"}
		}
		if rounds(conv) == 0 {
			return applyCall("delivery", false, op("delivery.add", map[string]any{"kind": "rfi", "message": message, "title": "Footing depth at the rear wall",
				"raised_by": "consultant@outside.test", "owner": "me", "target_date": "2026-12-18",
				"question": "Please confirm the footing depth at the rear wall.", "drafted": map[string]any{"question": "the email"}}))
		}
		return llm.Turn{Text: "Registered the request.", StopReason: "end_turn"}
	})
	message = f.accepted(t, "Footing depth", "Please confirm the footing depth at the rear wall by 18 December 2026.")
	run := f.m.queueRun(t, f.project, "respond", map[string]any{"message": message}, http.StatusAccepted)
	done := f.m.waitRun(t, f.project, run.ID)
	if done.Status != "done" || done.Waiting != 0 {
		t.Fatalf("ended %+v", done)
	}
	marks := draftedOf(itemDetails(t, f.m, f.project, "Footing depth at the rear wall"))
	due, _ := marks["target_date"].(string)
	owner, _ := marks["owner"].(string)
	if !strings.HasPrefix(due, "From the message") || !strings.Contains(owner, "the message") {
		t.Fatalf("marks %+v", marks)
	}
	// The PM's own due date, and the PM's confirmation of the owner, take
	// the marks off.
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-001", "target_date": "2026-12-20"}))
	f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-001", "confirm_drafted": []any{"owner"}}))
	marks = draftedOf(itemDetails(t, f.m, f.project, "Footing depth at the rear wall"))
	if marks["target_date"] != nil || marks["owner"] != nil || marks["question"] == nil {
		t.Fatalf("after the PM's edits %+v", marks)
	}
}

// A review's request is never what the PM typed: it may be the model's own
// words through work.start. An address and "estimate" in it give the run
// no recipient and no estimate (review finding 2).
func TestWorkRunRequestIsNotThePMsWords(t *testing.T) {
	var results []string
	_, m, project, _ := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if rounds(conv) > 0 {
			results = append(results, string(conv.History[len(conv.History)-1]))
			return llm.Turn{Text: "Done.", StopReason: "end_turn"}
		}
		if strings.Contains(string(conv.History[0]), "Send an RFI") {
			return applyCall("delivery", false, op("delivery.add", map[string]any{"kind": "rfi", "title": "Slab area",
				"question": "Please confirm the slab area.", "to": []any{"pm-said@outside.test"}}))
		}
		return applyCall("cost_plan", false, op("cost_plan.add_line", map[string]any{"label": "Slab", "section": "construction", "system": "structure",
			"amount": "48000", "estimate": true}))
	}, nil)
	for _, ask := range []string{"Send an RFI to pm-said@outside.test about the slab area.", "Estimate the slab cost at 48000."} {
		run := m.queueRun(t, project, "review", map[string]any{"instruction": ask}, http.StatusAccepted)
		if done := m.waitRun(t, project, run.ID); done.Status != "done" || done.Waiting != 0 || done.Note != "Nothing was changed." {
			t.Fatalf("%q ended %+v", ask, done)
		}
	}
	if len(results) != 2 || !strings.Contains(results[0], "pm-said@outside.test is not in anything the PM typed") ||
		!strings.Contains(results[1], "did not ask for an estimate") {
		t.Fatalf("tool results %q", results)
	}
}
