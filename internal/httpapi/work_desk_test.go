package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

// The work runs' joins (docs/plans/2026-12-08-work-runs.md, sections 6 to
// 8): the engine with tailored RFPs, and the correspondence desk. Scripted
// models only: no live model and no live Jev.

// rounds counts the tool results a run's request already carries.
func rounds(conv llm.Conversation) int {
	n := 0
	for _, raw := range conv.History {
		if strings.Contains(string(raw), `"tool_result"`) {
			n++
		}
	}
	return n
}

// historyText is everything a request's history says, as one text.
func historyText(conv llm.Conversation) string {
	var b strings.Builder
	for _, raw := range conv.History {
		b.Write(raw)
		b.WriteByte('\n')
	}
	// JSON's escapes of angle brackets and quotes are taken off.
	return strings.NewReplacer(`\u00`+`3c`, "<", `\u00`+`3e`, ">", `\"`, `"`).Replace(b.String())
}

// runChange is the id of the last change card in a run's thread.
func runChange(t *testing.T, m *member, project, conversation string) string {
	t.Helper()
	var thread struct {
		Turns []struct {
			Answer struct {
				Events []struct {
					Type string `json:"type"`
					Card *struct {
						ChangeID string `json:"change_id"`
					} `json:"card"`
				} `json:"events"`
			} `json:"answer"`
		} `json:"turns"`
	}
	m.getJSON(t, "/api/projects/"+project+"/chat?conversation="+conversation, &thread)
	change := ""
	for _, turn := range thread.Turns {
		for _, e := range turn.Answer.Events {
			if e.Type == "change" && e.Card != nil {
				change = e.Card.ChangeID
			}
		}
	}
	if change == "" {
		t.Fatal("no change card in the run's thread")
	}
	return change
}

// An rfp_tailor run: the project file carries the RFP under its settings
// keys; after reading another party's words the run still applies
// reports.rfp_set at once, drafted with its source and the run; the second
// reader's doubt sits on the mark; and Undo of the run's change puts the
// standard RFP back, doubt and all.
func TestWorkRunTailorsAnRFPWithDoubtAndUndo(t *testing.T) {
	var key, report string
	_, m, project, model := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if secondReader(conv) {
			in, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"n": 1, "verdict": "doubt", "reason": "The source does not mention rock."}}})
			return llm.Turn{Calls: []llm.ToolCall{{ID: "v1", Name: "verdicts", Input: in}}, StopReason: "tool_use"}
		}
		switch rounds(conv) {
		case 0:
			return toolTurn("read", map[string]any{"area": "delivery", "item": "RFI-001"})
		case 1:
			return applyCall("reports", false, op("reports.rfp_set", map[string]any{"report": report, "changes": []any{
				map[string]any{"key": key, "value": "Review the geotechnical report and the rock it found", "source": "RFI-001 as received"}}}))
		}
		return llm.Turn{Text: "Tailored one line.", StopReason: "end_turn"}
	}, nil)
	report = architectRFP(t, m, project)
	_, whole := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp&part="+report, nil)
	found := wordingKey.FindStringSubmatch(whole)
	if found == nil {
		t.Fatalf("no wording key in the rfp read: %.400s", whole)
	}
	key = "wording:" + found[1]
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Rock", "question": "Is rock expected at the rear?", "raised_by": "Greyhaven Builders", "raised_on": "2026-11-02", "owner_text": "Axis Engineering"}))

	run := m.queueRun(t, project, "rfp_tailor", map[string]any{"report": report}, http.StatusAccepted)
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Waiting != 0 || !strings.Contains(done.Note, "drafted change") || !strings.Contains(done.Note, "doubted 1") {
		t.Fatalf("ended %+v", done)
	}
	// The run's first request holds the RFP as the rfp read prints it, and
	// its instruction and run block name the report.
	first := historyText(model.sent[0])
	for _, want := range []string{`<read area="rfp">`, key + " = ", "Pages: ", "Report: " + report, "Draft the tailoring of the"} {
		if !strings.Contains(first, want) {
			i := strings.Index(first, "<run>")
			t.Fatalf("the run's first request lacks %q: %.900s", want, first[max(i, 0):])
		}
	}
	// Drafted with its source, the run and the doubt.
	var raw struct {
		RFP struct {
			Drafted map[string]struct {
				Source string `json:"source"`
				Run    string `json:"run"`
				Doubt  string `json:"doubt"`
			} `json:"drafted"`
		} `json:"rfp"`
	}
	m.getJSON(t, "/api/reports/"+report, &raw)
	mark := raw.RFP.Drafted[key]
	if mark.Source != "RFI-001 as received" || mark.Run != run.ID || mark.Doubt != "The source does not mention rock." {
		t.Fatalf("mark %+v", mark)
	}
	_, whole = m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp&part="+report, nil)
	if !strings.Contains(whole, "second reader: The source does not mention rock.") {
		t.Fatalf("the rfp read lacks the doubt: %.600s", whole)
	}
	// Undo of the run's change is not blocked by the doubt laid after it.
	m.undo(t, project, runChange(t, m, project, done.ConversationID), http.StatusOK)
	if v := rfpView(t, m, report); v.Tailor == nil || v.Tailor.Tailored || len(v.RFP.Drafted) != 0 {
		t.Fatalf("after undo %+v %+v", v.Tailor, v.RFP.Drafted)
	}
}

// A run cannot start, stop or switch work: the refusal is Go's, whatever
// the model sends.
func TestWorkRunCannotStartARun(t *testing.T) {
	_, m, project, model := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if rounds(conv) == 0 {
			return applyCall("work", false, op("work.start", map[string]any{"kind": "cost_tailor"}))
		}
		return llm.Turn{Text: "Done.", StopReason: "end_turn"}
	}, nil)
	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Check the program."}, http.StatusAccepted)
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Waiting != 0 || done.Note != "Nothing was changed." {
		t.Fatalf("ended %+v", done)
	}
	if runs := m.runs(t, project); len(runs) != 1 {
		t.Fatalf("a run started a run: %d runs", len(runs))
	}
	last := historyText(model.sent[len(model.sent)-1])
	if !strings.Contains(last, "Background work cannot start, stop or switch work.") {
		t.Fatalf("the run was not told why: %.600s", last[max(0, len(last)-600):])
	}
	var auto struct {
		On bool `json:"auto_work"`
	}
	m.getJSON(t, "/api/projects/"+project+"/runs", &auto)
	if auto.On {
		t.Fatal("a run switched work ahead on")
	}
}

// A stage's own lines longer than the database holds are refused in plain
// words before the write, not as "could not be made".
func TestRFPSetRefusesLinesTheDatabaseCannotHold(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	report := architectRFP(t, m, project)
	_, whole := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp&part="+report, nil)
	found := wordingKey.FindStringSubmatch(whole)
	if found == nil {
		t.Fatal("no wording key")
	}
	stage, _, _ := strings.Cut(found[1], ".")
	var lines []any
	for i := 0; i < 12; i++ {
		lines = append(lines, map[string]any{"id": "u" + string(rune('a'+i)), "text": strings.Repeat("Coordinate the design with the other consultants. ", 4), "value": "I"})
	}
	var told string
	play = func(_ int, conv llm.Conversation) llm.Turn {
		if rounds(conv) == 0 {
			return applyCall("reports", false, op("reports.rfp_set", map[string]any{"report": report, "changes": []any{
				map[string]any{"key": "custom:" + stage, "value": lines, "source": "Brief p.2"}}}))
		}
		told = historyText(conv)
		return llm.Turn{Text: "It was too long.", StopReason: "end_turn"}
	}
	events := m.chat(t, project, "", "Tailor the architect RFP")
	if hasCard(events, "change") || hasCard(events, "prepared") {
		t.Fatalf("an oversize value was written: %s", eventKinds(events))
	}
	if !strings.Contains(told, "can hold about 2000 characters in all") || strings.Contains(told, "could not be made") {
		t.Fatalf("the refusal: %.500s", told[max(0, len(told)-500):])
	}
}
