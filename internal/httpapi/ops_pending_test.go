package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// A package stage and a firm's address are not in the change log, so chat's
// edit waits for the PM's click; the click runs the screen's own route.
func TestPendingForwardsStageAndFirmEmail(t *testing.T) {
	var next []map[string]any
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return applyCall("procurement", true, next...) })
	click := func(call map[string]any) {
		t.Helper()
		next = []map[string]any{call}
		card := cardOf(t, m.chat(t, project, "", "do it"), "prepared")
		if !strings.Contains(card.Card.Why, "cannot be undone") {
			t.Fatalf("why %q", card.Card.Why)
		}
		if code, body := m.text(t, http.MethodPost, "/api/projects/"+project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`)); code != http.StatusOK {
			t.Fatalf("click = %d %s", code, body)
		}
	}
	var row struct {
		ID string `json:"id"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/procurement/rows", []byte(`{"discipline_id":"consultant.town_planner"}`), http.StatusCreated, &row)
	stages := func() []struct {
		ID, Label string
		RetiredAt *string `json:"retired_at"`
	} {
		var pkgs struct {
			Items []struct {
				ID     string
				Stages []struct {
					ID, Label string
					RetiredAt *string `json:"retired_at"`
				}
			} `json:"items"`
		}
		m.getJSON(t, "/api/projects/"+project+"/packages", &pkgs)
		for _, p := range pkgs.Items {
			if p.ID == row.ID {
				out := make([]struct {
					ID, Label string
					RetiredAt *string `json:"retired_at"`
				}, len(p.Stages))
				for i, s := range p.Stages {
					out[i] = struct {
						ID, Label string
						RetiredAt *string `json:"retired_at"`
					}{s.ID, s.Label, s.RetiredAt}
				}
				return out
			}
		}
		t.Fatal("no package")
		return nil
	}
	before := stages()
	if len(before) == 0 {
		t.Skip("the planner package has no stages to edit")
	}
	first := before[0]

	rename := op("procurement.edit_stage", map[string]any{"package": row.ID, "stage": strings.ToUpper(first.Label), "label": "Lodgement and approval"})
	if r := m.ops(t, project, "procurement", http.StatusUnprocessableEntity, rename); !r.NeedsClick {
		t.Fatalf("edit_stage applied without a click: %+v", r)
	}
	if stages()[0].Label != first.Label {
		t.Fatal("the stage changed before the click")
	}
	click(rename)
	if got := stages()[0]; got.ID != first.ID || got.Label != "Lodgement and approval" {
		t.Fatalf("after the click %+v", got)
	}
	// A stage the package does not have: no card is prepared.
	next = []map[string]any{op("procurement.edit_stage", map[string]any{"package": row.ID, "stage": "Fly to the moon", "retired": true})}
	for _, e := range m.chat(t, project, "", "do it") {
		if e.Type == "prepared" && e.Card != nil {
			t.Fatalf("a card for a stage the package does not have: %+v", e.Card)
		}
	}
	click(op("procurement.edit_stage", map[string]any{"package": row.ID, "stage": first.ID, "retired": true}))
	// A retired stage leaves the package's list, or stays marked retired.
	for _, s := range stages() {
		if s.ID == first.ID && s.RetiredAt == nil {
			t.Fatalf("the stage was not taken off: %+v", stages())
		}
	}

	// A firm's address: invited first (Undo), then its address by click.
	m.ops(t, project, "procurement", http.StatusOK, op("procurement.invite_firm", map[string]any{"package": row.ID, "name": "Planwise Consulting"}))
	setEmail := op("procurement.firm_email", map[string]any{"package": row.ID, "firm": "Planwise Consulting", "email": "bids@planwise.example"})
	if r := m.ops(t, project, "procurement", http.StatusUnprocessableEntity, setEmail); !r.NeedsClick {
		t.Fatalf("firm_email applied without a click: %+v", r)
	}
	click(setEmail)
	var s store.TenderSheet
	m.getJSON(t, "/api/projects/"+project+"/packages/"+row.ID+"/tender", &s)
	found := false
	for _, f := range s.Tenderers {
		found = found || f.FirmName == "Planwise Consulting" && f.Email == "bids@planwise.example"
	}
	if !found {
		t.Fatalf("tenderers %+v", s.Tenderers)
	}
}

// A draft addendum is a row of reports, which the change log captures: its
// edit and its discard apply at once, and Undo puts each back.
func TestPendingForwardsAddendumEditAndDiscard(t *testing.T) {
	f := releasedTender(t, 2)
	f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.draft_addendum", map[string]any{"package": f.pkg,
		"answers": []any{map[string]any{"question": "Roof pitch?", "answer": "5 degrees, as drawn."}}}))
	edited := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.edit_addendum", map[string]any{"package": f.pkg,
		"answers":   []any{map[string]any{"question": "Roof pitch?", "answer": "7.5 degrees, as revised."}, map[string]any{"question": "Site hours?", "answer": "7 am to 5 pm."}},
		"documents": []any{f.docs[0]}}))
	if edited.ChangeID == "" {
		t.Fatalf("edit %+v", edited)
	}
	d := f.sheet(t).AddendumDraft
	if d == nil || len(d.Answers) != 2 || d.Answers[0].Answer != "7.5 degrees, as revised." || len(d.Documents) != 1 {
		t.Fatalf("edited draft %+v", d)
	}
	f.m.undo(t, f.project, edited.ChangeID, http.StatusOK)
	if d := f.sheet(t).AddendumDraft; d == nil || len(d.Answers) != 1 || d.Answers[0].Answer != "5 degrees, as drawn." || len(d.Documents) != 0 {
		t.Fatalf("after undo %+v", d)
	}
	// Nothing named: refused, nothing changed.
	if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.edit_addendum", map[string]any{"package": f.pkg})); r.Message == "" || r.NeedsClick {
		t.Fatalf("empty edit %+v", r)
	}

	discarded := f.m.ops(t, f.project, "procurement", http.StatusOK, op("procurement.discard_addendum", map[string]any{"package": f.pkg}))
	if f.sheet(t).AddendumDraft != nil {
		t.Fatal("the draft is still there")
	}
	if r := f.m.ops(t, f.project, "procurement", http.StatusUnprocessableEntity, op("procurement.discard_addendum", map[string]any{"package": f.pkg})); !strings.Contains(r.Message, "no draft addendum") {
		t.Fatalf("second discard %+v", r)
	}
	f.m.undo(t, f.project, discarded.ChangeID, http.StatusOK)
	if d := f.sheet(t).AddendumDraft; d == nil || len(d.Answers) != 1 {
		t.Fatalf("undo of the discard %+v", d)
	}
}
