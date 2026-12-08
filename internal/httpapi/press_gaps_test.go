package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

// A press card never carries a bracketed gap: a played respond run left
// "[first date]" and "[Name and role]" in a reply one press would have
// sent. The card is refused, naming the gap, and nothing is prepared; the
// same words with the gap filled make the card.
func TestPressCardRefusesABracketedGap(t *testing.T) {
	var next []map[string]any
	var refusal string
	area := "delivery"
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn {
		if last := string(conv.History[len(conv.History)-1]); strings.Contains(last, "tool_result") {
			refusal = last
			return llm.Turn{Text: "Noted."}
		}
		in, _ := json.Marshal(map[string]any{"area": area, "ops": next, "final": true})
		return llm.Turn{Calls: []llm.ToolCall{{ID: "call-1", Name: "apply", Input: in}}, StopReason: "tool_use"}
	})
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Tree protection zone", "question": "How far from the trunk?"}))

	gapped := "The zone is set from the trunk [p2]; we will confirm by [first date].\nRegards, [Name and role]"
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": gapped})}
	events := m.chat(t, project, "", "Write the response to RFI-001")
	if hasCard(events, "prepared") || !strings.Contains(refusal, "a gap to fill: [first date]") {
		t.Fatalf("a gapped response was prepared, or the refusal does not name the gap: %s", refusal)
	}
	for _, send := range []map[string]any{
		{"to": []any{"axis@example.test"}, "subject": "Tree protection", "note": "Dear [Name],\nThe zone is as the report says."},
	} {
		refusal, area = "", "mail"
		next = []map[string]any{op("mail.send", send)}
		if events := m.chat(t, project, "", "Send axis@example.test a note on the tree protection zone"); hasCard(events, "prepared") || !strings.Contains(refusal, "[Name]") {
			t.Fatalf("a gapped message was prepared: %s", refusal)
		}
	}

	area = "delivery"
	next = []map[string]any{op("delivery.respond", map[string]any{"item": "RFI-001", "body": "The zone is set from the trunk [p2], as the report's section [1] says."})}
	if events := m.chat(t, project, "", "Write the response to RFI-001"); !hasCard(events, "prepared") {
		t.Fatalf("Go's own tag and a plain reference were taken for gaps: %s", refusal)
	}
}
