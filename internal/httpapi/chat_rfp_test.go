package httpapi_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// Tailored RFPs (docs/plans/2026-12-08-work-runs.md, section 7): chat reads
// an RFP under its settings keys and tailors it with reports.rfp_set. Each
// change is drafted with its source, orange until the PM keeps or edits it,
// undone in one step, and never written over the PM's own setting.

type rfpViewBody struct {
	Draft struct {
		Version int64 `json:"version"`
	} `json:"draft"`
	RFP struct {
		Drafted map[string]struct {
			Source string `json:"source"`
			Doubt  string `json:"doubt"`
		} `json:"drafted"`
	} `json:"rfp"`
	Tailor *struct {
		Tailored bool `json:"tailored"`
		Drafted  int  `json:"drafted"`
	} `json:"rfp_tailor"`
}

// architectRFP makes an architect package and its RFP draft.
func architectRFP(t *testing.T, m *member, project string) string {
	t.Helper()
	var pkg struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.architect"}`), http.StatusCreated, &pkg)
	var rep store.Report
	m.call(t, http.MethodPost, "/api/projects/"+project+"/reports", []byte(`{"kind":"rfp","package_id":"`+pkg.ID+`"}`), http.StatusCreated, &rep)
	m.call(t, http.MethodPost, "/api/reports/"+rep.ID+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, nil)
	return rep.ID
}

func rfpView(t *testing.T, m *member, report string) rfpViewBody {
	t.Helper()
	var v rfpViewBody
	m.getJSON(t, "/api/reports/"+report, &v)
	return v
}

var wordingKey = regexp.MustCompile(`wording:([a-z0-9_]+\.[a-z0-9_]+) = `)

func TestChatTailorsAnRFP(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, model := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	report := architectRFP(t, m, project)

	// The list, then the RFP whole under its keys.
	code, list := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp", nil)
	if code != http.StatusOK || !strings.Contains(list, "Architect") || !strings.Contains(list, "not tailored") {
		t.Fatalf("list %d: %s", code, list)
	}
	code, whole := m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp&part="+report, nil)
	found := wordingKey.FindStringSubmatch(whole)
	if code != http.StatusOK || found == nil || !strings.Contains(whole, "allowance:") || !strings.Contains(whole, "Pages: ") {
		t.Fatalf("rfp read %d: %s", code, whole)
	}
	key := "wording:" + found[1]

	// The PM's own setting.
	v := rfpView(t, m, report)
	body, _ := json.Marshal(map[string]any{"value": "2", "version": v.Draft.Version})
	m.call(t, http.MethodPut, "/api/reports/"+report+"/settings/allowance:client_presentations", body, http.StatusOK, nil)

	tailor := func(changes ...map[string]any) llm.Turn {
		return applyCall("reports", true, op("reports.rfp_set", map[string]any{"report": report, "changes": changes}))
	}
	geo := map[string]any{"key": key, "value": "Review the geotechnical report and the rock it found", "source": "Geotechnical report p.4: rock"}

	// A change to the PM's setting refuses the whole set.
	play = byRound(tailor(geo, map[string]any{"key": "allowance:client_presentations", "value": "4", "source": "Brief p.2"}))
	if events := m.chat(t, project, "", "Tailor the architect RFP; the brief asks for 4 presentations"); hasCard(events, "change") || hasCard(events, "prepared") {
		t.Fatalf("a PM setting was changed: %s", eventKinds(events))
	}
	if v := rfpView(t, m, report); v.Tailor == nil || v.Tailor.Tailored {
		t.Fatalf("nothing was written: %+v", v.Tailor)
	}

	// Applied at once with Undo, orange with its source.
	play = byRound(tailor(geo))
	card := cardOf(t, m.chat(t, project, "", "Tailor the architect RFP"), "change")
	if !strings.Contains(strings.Join(card.Card.Lines, " "), "pages") {
		t.Fatalf("the card gives the page count: %+v", card.Card.Lines)
	}
	v = rfpView(t, m, report)
	if v.Tailor.Drafted != 1 || v.RFP.Drafted[key].Source != "Geotechnical report p.4: rock" {
		t.Fatalf("drafted %+v %+v", v.Tailor, v.RFP.Drafted)
	}
	if sent := model.sent[len(model.sent)-1]; !strings.Contains(sent.System, "reports.rfp_set") || !strings.Contains(sent.System, "Area guide: RFPs and RFTs") {
		t.Fatal("the prompt carries the operation and its guide")
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if v := rfpView(t, m, report); v.Tailor.Tailored || len(v.RFP.Drafted) != 0 {
		t.Fatalf("after undo %+v %+v", v.Tailor, v.RFP.Drafted)
	}

	// Again; keep is the PM's click, never applied from chat or the
	// screen's operations call; the screen's keep route keeps it.
	play = byRound(tailor(geo))
	cardOf(t, m.chat(t, project, "", "Tailor the architect RFP"), "change")
	m.ops(t, project, "reports", http.StatusUnprocessableEntity, op("reports.rfp_keep", map[string]any{"report": report, "all": true}))
	m.ops(t, project, "reports", http.StatusUnprocessableEntity, op("reports.rfp_set", map[string]any{"report": report, "changes": []any{geo}}))
	issued := m.issueStatus(t, report)
	if issued.code != http.StatusUnprocessableEntity || !strings.Contains(issued.body, "1 tailored line still to check") {
		t.Fatalf("issue while orange: %d %s", issued.code, issued.body)
	}
	v = rfpView(t, m, report)
	body, _ = json.Marshal(map[string]any{"all": true, "version": v.Draft.Version})
	m.call(t, http.MethodPost, "/api/reports/"+report+"/settings/keep", body, http.StatusOK, nil)
	if v := rfpView(t, m, report); !v.Tailor.Tailored || v.Tailor.Drafted != 0 {
		t.Fatalf("kept %+v", v.Tailor)
	}
	m.call(t, http.MethodPost, "/api/reports/"+report+"/settings/keep", []byte(`{"all":true}`), http.StatusConflict, nil)
	code, whole = m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=rfp&part="+report, nil)
	if code != http.StatusOK || !strings.Contains(whole, "[PM kept SiteWise's change]") || !strings.Contains(whole, "allowance:client_presentations | ") {
		t.Fatalf("read after keep: %s", whole)
	}

	// rfp_clear takes only drafted settings off, with Undo.
	play = byRound(applyCall("reports", true, op("reports.rfp_set", map[string]any{"report": report, "changes": []any{
		map[string]any{"key": "allowance:planning_cap", "value": 20, "source": "Council pre-lodgement letter p.1: 20 hours"}}})))
	cardOf(t, m.chat(t, project, "", "Tailor it: council's letter caps planning at 20 hours"), "change")
	m.ops(t, project, "reports", http.StatusBadRequest, op("reports.rfp_clear", map[string]any{"report": report, "keys": []any{"allowance:client_presentations"}}))
	cleared := m.ops(t, project, "reports", http.StatusOK, op("reports.rfp_clear", map[string]any{"report": report, "all": true}))
	if v := rfpView(t, m, report); v.Tailor.Drafted != 0 {
		t.Fatalf("cleared %+v", v.Tailor)
	}
	m.undo(t, project, cleared.ChangeID, http.StatusOK)
	if v := rfpView(t, m, report); v.Tailor.Drafted != 1 || v.RFP.Drafted["allowance:planning_cap"].Source == "" {
		t.Fatalf("clear undone %+v", v.Tailor)
	}
}

type issueReply struct {
	code int
	body string
}

// issueStatus presses Issue on the report's current draft.
func (m *member) issueStatus(t *testing.T, report string) issueReply {
	t.Helper()
	v := rfpView(t, m, report)
	body, _ := json.Marshal(map[string]any{"version": v.Draft.Version, "reporting_date": "2026-12-08", "accept_stale": true, "stale_reason": "test"})
	code, text := m.text(t, http.MethodPost, "/api/reports/"+report+"/issue", body)
	return issueReply{code, text}
}
