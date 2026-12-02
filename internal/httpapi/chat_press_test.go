package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/llm"
)

// A press (plan 2026-12-02, Slice 1): a response is always a card showing
// the exact words; the PM's "send it" presses it with no model call and the
// words frozen are the card's; a card the records have moved under is
// refused; another organisation cannot press it; an address the PM did not
// give is refused.
func TestChatRespondIsAPress(t *testing.T) {
	var next []map[string]any
	a, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		if last := string(conv.History[len(conv.History)-1]); strings.Contains(last, "tool_result") {
			return llm.Turn{Text: "Noted."}
		}
		in, _ := json.Marshal(map[string]any{"area": "delivery", "ops": next, "final": true})
		return llm.Turn{Calls: []llm.ToolCall{{ID: "call-1", Name: "apply", Input: in}}, StopReason: "tool_use"}
	})
	base := "/api/projects/" + project + "/delivery"
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Tree protection zone", "question": "How far from the trunk?"}))
	rfi := func() delivery.Item {
		t.Helper()
		var view struct {
			Items []delivery.Item `json:"items"`
		}
		m.getJSON(t, base, &view)
		return view.Items[0]
	}
	words := "The arborist's report sets the tree protection zone from the trunk; see its section 4.\nNo excavation inside it."
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": words, "outcome": "answered"})}
	events := m.chat(t, project, "", "Write the response to RFI-001")
	conversation := events[len(events)-1].ConversationID
	card := cardOf(t, events, "prepared")
	if c := card.Card; c.Act != "Respond" || c.Head != "Ready to respond" || !c.Final || c.Words != words || len(rfi().Messages) != 0 {
		t.Fatalf("card %+v; messages before the press %d", c, len(rfi().Messages))
	}
	path := "/api/projects/" + project + "/chat/prepared/" + card.Card.Prepared
	if got := a.member(t, newUUID(t)).status(t, http.MethodPost, path+"/apply", []byte(`{}`)); got != http.StatusNotFound {
		t.Fatalf("another organisation's press = %d", got)
	}

	calls := model.calls()
	events = m.chat(t, project, conversation, "Yes, send it.")
	done := cardOf(t, events, "change")
	it := rfi()
	if model.calls() != calls || done.Card.Head != "Responded" || len(it.Messages) != 1 || it.Messages[0].Body != words || it.Status != "answered" {
		t.Fatalf("calls %d→%d, done %+v, item %s %+v", calls, model.calls(), done.Card, it.Status, it.Messages)
	}

	// The record moved under a card: the press is refused and nothing goes.
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "A further note."})}
	card = cardOf(t, m.chat(t, project, conversation, "Add a note to RFI-001"), "prepared")
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-001", "title": "Tree protection zone, revised"}))
	if status, body := m.text(t, http.MethodPost, "/api/projects/"+project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`)); status != http.StatusConflict || !strings.Contains(body, "changed since") || len(rfi().Messages) != 1 {
		t.Fatalf("a stale press = %d %s, messages %d", status, body, len(rfi().Messages))
	}

	// An address nobody gave is refused; one the PM typed is kept.
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "Noted.", "to": "someone@elsewhere.example"})}
	for _, e := range m.chat(t, project, conversation, "Reply on RFI-001 that it is noted") {
		if e.Type == "prepared" {
			t.Fatalf("a card for an address nobody gave: %+v", e.Card)
		}
	}
	card = cardOf(t, m.chat(t, project, conversation, "Reply on RFI-001 to someone@elsewhere.example that it is noted"), "prepared")
	if !strings.Contains(strings.Join(card.Card.Lines, "\n"), "To: someone@elsewhere.example") {
		t.Fatalf("named address: %+v", card.Card.Lines)
	}
}

// The confirmation in words: two cards of one turn are a plan, pressed
// whole; a card older than the latest turn is never pressed by words; a message with more
// than the confirmation goes to the model; "cancel" dismisses.
func TestChatSendItAsksAndKeepsToTheLatestTurn(t *testing.T) {
	var next [][]map[string]any
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		if last := string(conv.History[len(conv.History)-1]); strings.Contains(last, "tool_result") || len(next) == 0 {
			return llm.Turn{Text: "Ready."}
		}
		var turn llm.Turn
		for i, ops := range next {
			in, _ := json.Marshal(map[string]any{"area": "delivery", "ops": ops})
			turn.Calls = append(turn.Calls, llm.ToolCall{ID: "call-" + string(rune('a'+i)), Name: "apply", Input: in})
		}
		turn.StopReason = "tool_use"
		return turn
	})
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?"}))
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Slab", "question": "Thickness?"}))
	next = [][]map[string]any{
		{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn."})},
		{op("delivery.respond", map[string]any{"item": "RFI-002", "body": "As specified."})},
	}
	events := m.chat(t, project, "", "Respond to both RFIs")
	conversation := events[len(events)-1].ConversationID
	next = nil
	calls := model.calls()
	// Two cards of one turn are one plan (Slice 2): "send it" presses both.
	events = m.chat(t, project, conversation, "send it")
	if a := events[len(events)-2].Answer; model.calls() != calls || a == nil || a.Text != "Done: all 2 steps." {
		t.Fatalf("two cards: calls %d→%d, %s", calls, model.calls(), eventKinds(events))
	}
	// Nothing waits, and the turn before is no longer the latest: the
	// words go to the model.
	events = m.chat(t, project, conversation, "send it")
	if model.calls() != calls+1 {
		t.Fatalf("an older card was answered by Go: %s", eventKinds(events))
	}
	// More than the confirmation goes to the model.
	next = [][]map[string]any{{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn."})}}
	m.chat(t, project, conversation, "Respond to RFI-001")
	next = nil
	calls = model.calls()
	m.chat(t, project, conversation, "send it and remind me on Friday")
	if model.calls() != calls+1 {
		t.Fatal("a longer message was not sent to the model")
	}
	// Cancel dismisses the one waiting card, with no model call.
	next = [][]map[string]any{{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn."})}}
	m.chat(t, project, conversation, "Respond to RFI-001")
	calls = model.calls()
	events = m.chat(t, project, conversation, "Cancel that")
	if a := events[len(events)-2].Answer; model.calls() != calls || a == nil || !strings.HasPrefix(a.Text, "Dismissed") {
		t.Fatalf("cancel: %s", eventKinds(events))
	}
}

// "send it" is Go's: the card worked out again, the route, the turn stored,
// with no model call. Held to its own budget row.
func TestChatPressWordsBudget(t *testing.T) {
	n := 0
	_, m, project, model := chatApp(t, func(int, llm.Conversation) llm.Turn {
		n++
		return applyCall("delivery", true, op("delivery.respond", map[string]any{"item": "RFI-001", "body": fmt.Sprintf("Reply %d: as drawn.", n)}))
	})
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?"}))
	samples := map[string][]int64{}
	for i := 0; i < 20; i++ {
		events := m.chat(t, project, "", "Respond to RFI-001")
		before := model.calls()
		start := time.Now()
		pressed := m.chat(t, project, events[len(events)-1].ConversationID, "send it")
		samples["chat_press_words"] = append(samples["chat_press_words"], time.Since(start).Microseconds())
		if model.calls() != before {
			t.Fatal("send it called the model")
		}
		cardOf(t, pressed, "change")
	}
	gateTender(t, []string{"chat_press_words"}, samples)
}

// A dictated turn (plan 2026-12-02, Slice 3): the model is told in one line
// of the turn's own message, the cached prefix does not move, an amount said
// in words passes the figure check, and a spoken "send it" presses the
// waiting card exactly as a typed one, with no model call.
func TestChatSpokenTurn(t *testing.T) {
	var next []map[string]any
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		if last := string(conv.History[len(conv.History)-1]); strings.Contains(last, "tool_result") || next == nil {
			return llm.Turn{Text: "Done."}
		}
		in, _ := json.Marshal(map[string]any{"area": "delivery", "ops": next, "final": true})
		return llm.Turn{Calls: []llm.ToolCall{{ID: "call-1", Name: "apply", Input: in}}, StopReason: "tool_use"}
	})
	spoken := func(conversation, text string) []chatEvent {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"conversation_id": conversation, "text": text, "spoken": true})
		return m.stream(t, "/api/projects/"+project+"/chat", body)
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?"}))

	m.chat(t, project, "", "Hello")
	if strings.Contains(lastUser(model.sent[0]), "<spoken>") {
		t.Fatal("a typed turn is marked as spoken")
	}
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn."})}
	events := spoken("", "Respond to RFI one, as drawn")
	sent := model.sent[len(model.sent)-1]
	if !strings.Contains(lastUser(sent), "<spoken>") || strings.Contains(sent.System, "names and numbers may be misheard.</spoken>") || sent.System != model.sent[0].System {
		t.Fatalf("spoken line or prefix wrong:\n%s", lastUser(sent))
	}
	cardOf(t, events, "prepared")
	conversation := events[len(events)-1].ConversationID
	calls := model.calls()
	events = spoken(conversation, "Send it.")
	if done := cardOf(t, events, "change"); model.calls() != calls || done.Card.Head != "Responded" {
		t.Fatalf("spoken send it: calls %d→%d, %s", calls, model.calls(), eventKinds(events))
	}

	// An amount said in words is the PM's figure.
	next = []map[string]any{op("delivery.add", map[string]any{"kind": "variation_claim", "title": "Extra rock", "claimed": "$50,000"})}
	events = spoken(conversation, "Add a variation claim for extra rock, fifty thousand dollars")
	for _, e := range events {
		if e.Type == "error" || (e.Type == "answer" && e.Answer != nil && strings.Contains(e.Answer.Text, "not in the PM's message")) {
			t.Fatalf("fifty thousand refused: %s", eventKinds(events))
		}
	}
	if c := cardOf(t, events, "change"); !strings.Contains(strings.Join(c.Card.Lines, " "), "Extra rock") {
		t.Fatalf("variation claim card: %+v", c.Card)
	}
}
