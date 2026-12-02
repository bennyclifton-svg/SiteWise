package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitewise/internal/invoices"
	"sitewise/internal/llm"
)

// soonDay is a Sydney date n days from today.
func soonDay(n int) string {
	return time.Now().In(invoices.Sydney).AddDate(0, 0, n).Format("2006-01-02")
}

// owedRows puts three register rows on a project: a letter received long
// ago with no responder (overdue with the PM), an RFI long past its date
// with Axis (overdue with others) and the PM's own action due in two days.
func owedRows(t *testing.T, m *member, project string) {
	t.Helper()
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "letter", "title": "Hoarding licence", "received_on": "2026-10-01"}),
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?", "raised_on": "2026-10-01", "owner_text": "Axis Engineering"}),
		op("delivery.add", map[string]any{"kind": "action", "title": "Chase the surveyor", "owner": "me", "target_date": soonDay(2)}))
}

// "Brief me" on a project is Go's: no model call, the lines most urgent
// first, each with its screen move; an empty project says nothing is owed;
// the strip's placeholder count comes from the same function.
func TestChatBriefIsGos(t *testing.T) {
	_, m, project, model := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "From the model."} })
	answer := func(events []chatEvent) string {
		t.Helper()
		for _, e := range events {
			if e.Type == "answer" && e.Answer != nil {
				return e.Answer.Text
			}
		}
		t.Fatalf("no answer: %s", eventKinds(events))
		return ""
	}
	if got := answer(m.chat(t, project, "", "Brief me")); got != "Nothing is owed today." || model.calls() != 0 {
		t.Fatalf("empty brief %q, model calls %d", got, model.calls())
	}
	owedRows(t, m, project)
	events := m.chat(t, project, "", "What needs me today?")
	lines := strings.Split(answer(events), "\n")
	if model.calls() != 0 || len(lines) < 3 || !strings.HasPrefix(lines[0], "LTR-1 Hoarding licence is overdue with you:") ||
		!strings.HasPrefix(lines[1], "Chase the surveyor") || !strings.HasPrefix(lines[2], "RFI-001 Footings is overdue with Axis Engineering:") {
		t.Fatalf("brief (model calls %d):\n%s", model.calls(), strings.Join(lines, "\n"))
	}
	var chat struct {
		Needs int `json:"needs"`
	}
	m.getJSON(t, "/api/projects/"+project+"/chat", &chat)
	if chat.Needs != 2 {
		t.Fatalf("placeholder count %d, want 2 (one overdue with you, one due this week)", chat.Needs)
	}
}

// homeReply is the Projects page strip's answer.
type homeReply struct {
	Answer struct {
		Text  string `json:"text"`
		Lines []struct {
			Text    string `json:"text"`
			Project string `json:"project"`
		} `json:"lines"`
		Say      string `json:"say"`
		Question bool   `json:"question"`
	} `json:"answer"`
	Open    string `json:"open"`
	HandOff string `json:"hand_off"`
}

func (m *member) home(t *testing.T, text string) homeReply {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"text": text})
	var out homeReply
	m.call(t, http.MethodPost, "/api/chat", body, http.StatusOK, &out)
	return out
}

// The Projects page's strip: the brief across the org's projects, worst
// first; open by name; a hand-off; and another organisation's project is
// never named, opened or counted.
func TestHomeChat(t *testing.T) {
	a, m, _, model := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "From the model."} })
	petersham := m.createProject(t, "Petersham")
	quiet := m.createProject(t, "Kellyville")
	hills := m.createProject(t, "Seven Hills")
	childcare := m.createProject(t, "Seven Hills Childcare")
	owedRows(t, m, petersham)
	m.ops(t, hills, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Roof", "question": "Pitch?", "raised_on": "2026-10-01", "owner_text": "Axis"}))
	other := a.member(t, newUUID(t))
	theirs := other.createProject(t, "Petersham Other")
	owedRows(t, other, theirs)

	b := m.home(t, "brief me")
	if len(b.Answer.Lines) != 2 || b.Answer.Lines[0].Project != petersham || !strings.HasPrefix(b.Answer.Lines[0].Text, "Petersham: 1 overdue with you, ") ||
		b.Answer.Lines[1].Project != hills || strings.Contains(b.Answer.Text, "Other") || strings.Contains(b.Answer.Text, "Kellyville") || model.calls() != 0 {
		t.Fatalf("brief across projects (model calls %d): %+v", model.calls(), b.Answer)
	}
	if !strings.HasPrefix(b.Answer.Say, "Two projects have something owed. Petersham: ") {
		t.Fatalf("say: %q", b.Answer.Say)
	}
	if r := m.home(t, "open petersham"); r.Open != petersham || r.HandOff != "" {
		t.Fatalf("open petersham: %+v", r)
	}
	if r := m.home(t, "Go to Kellyville."); r.Open != quiet {
		t.Fatalf("go to kellyville: %+v", r)
	}
	if r := m.home(t, "open seven"); r.Open != "" || !r.Answer.Question || len(r.Answer.Lines) != 2 ||
		r.Answer.Lines[0].Project+r.Answer.Lines[1].Project != childcare+hills && r.Answer.Lines[0].Project+r.Answer.Lines[1].Project != hills+childcare {
		t.Fatalf("two matches: %+v", r)
	}
	if r := m.home(t, "open Petersham Other"); r.Open != "" || r.Answer.Text != "No project is called “Petersham Other”." {
		t.Fatalf("another org's project: %+v", r)
	}
	if r := m.home(t, "in Seven Hills, add a five thousand dollar contingency line"); r.Open != hills || r.HandOff != "add a five thousand dollar contingency line" {
		t.Fatalf("hand-off: %+v", r)
	}
	if r := m.home(t, "Petersham: brief me"); r.Open != petersham || r.HandOff != "brief me" {
		t.Fatalf("hand-off by colon: %+v", r)
	}
	if r := m.home(t, "add a contingency line"); r.Open != "" || !strings.HasPrefix(r.Answer.Text, "Open a project and ask there") {
		t.Fatalf("anything else: %+v", r)
	}
	// The other organisation sees only its own.
	if r := other.home(t, "brief me"); len(r.Answer.Lines) != 1 || r.Answer.Lines[0].Project != theirs {
		t.Fatalf("other org's brief: %+v", r.Answer)
	}
	if model.calls() != 0 {
		t.Fatalf("the Projects page called the model %d times", model.calls())
	}
}

// The brief on a project, held to chat_brief.
func TestChatBriefBudget(t *testing.T) {
	_, m, project, model := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "From the model."} })
	owedRows(t, m, project)
	owedRows(t, m, project)
	samples := map[string][]int64{}
	for i := 0; i < 20; i++ {
		start := time.Now()
		m.chat(t, project, "", "brief me")
		samples["chat_brief"] = append(samples["chat_brief"], time.Since(start).Microseconds())
	}
	if model.calls() != 0 {
		t.Fatal("the brief called the model")
	}
	gateTender(t, []string{"chat_brief"}, samples)
}

// The brief across ten projects, held to chat_brief_all.
func TestChatBriefAllBudget(t *testing.T) {
	_, m, _, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "From the model."} })
	for i := 0; i < 10; i++ {
		owedRows(t, m, m.createProject(t, "Budget project "+string(rune('A'+i))))
	}
	samples := map[string][]int64{}
	for i := 0; i < 20; i++ {
		start := time.Now()
		r := m.home(t, "brief me")
		samples["chat_brief_all"] = append(samples["chat_brief_all"], time.Since(start).Microseconds())
		if len(r.Answer.Lines) != 9 {
			t.Fatalf("lines %d: %s", len(r.Answer.Lines), r.Answer.Text)
		}
	}
	gateTender(t, []string{"chat_brief_all"}, samples)
}
