package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

// Rule 1 as amended on 29 November 2026 (docs/decisions.md,
// 2026-11-29-chat-estimates): the model supplies an estimate of an area, a
// cost or a duration only when the PM's message asks for one; each is
// recorded as an estimate, fills blanks only, is undone in one step and
// reads as to check until the PM edits or confirms it.

// estimateApp is a chat app whose stand-in model sends next in its first
// round of a turn and says "ok" after the tool result.
func estimateApp(t *testing.T) (*member, string, func(area string, calls ...map[string]any)) {
	t.Helper()
	var turn llm.Turn
	_, m, project, _ := chatApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if strings.Contains(string(conv.History[len(conv.History)-1]), `"tool_result"`) {
			return llm.Turn{Text: "ok"}
		}
		return turn
	})
	return m, project, func(area string, calls ...map[string]any) { turn = applyCall(area, false, calls...) }
}

func hasCard(events []chatEvent, kind string) bool {
	for _, e := range events {
		if e.Type == kind && e.Card != nil {
			return true
		}
	}
	return false
}

func TestChatEstimatesAnAreaOnlyWhenAsked(t *testing.T) {
	m, project, next := estimateApp(t)
	room := op("profile.add_room", map[string]any{"name": "Bedroom", "level": "Level 1", "area": 14, "estimate": true})

	// Not asked: the model's own figure is refused, estimate flag or not.
	next("profile", room)
	if events := m.chat(t, project, "", "please populate the accommodation schedule"); hasCard(events, "change") || hasCard(events, "prepared") {
		t.Fatalf("an estimate nobody asked for was applied: %s", eventKinds(events))
	}
	if strings.Contains(m.plainRead(t, project, "accommodation"), "Bedroom") {
		t.Fatal("the room was added without an ask")
	}

	// Asked in this message: applied at once, with Undo, marked as an estimate.
	card := cardOf(t, m.chat(t, project, "", "make reasonable estimates then I will correct"), "change")
	read := m.plainRead(t, project, "accommodation")
	if !strings.Contains(read, "Bedroom | Level 1 (estimate) | 14 (estimate)") {
		t.Fatalf("the estimate is not marked in the read:\n%s", read)
	}
	line := lineNamed(t, m, project, "Bedroom")
	if line.Area.Band != "estimate" || line.Area.Value != "14" {
		t.Fatalf("area cell %+v, want band estimate", line.Area)
	}

	// Undo of the chat change takes the whole line away in one step.
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if strings.Contains(m.plainRead(t, project, "accommodation"), "Bedroom") {
		t.Fatal("undo left the estimated room")
	}

	// The PM typing over it makes it theirs, and an estimate never
	// replaces a value that is there.
	cardOf(t, m.chat(t, project, "", "estimate it again please"), "change")
	line = lineNamed(t, m, project, "Bedroom")
	set := func(fields map[string]any) map[string]any {
		fields["lines"] = []string{line.ID}
		return op("profile.accommodation", fields)
	}
	m.ops(t, project, "profile", http.StatusOK, set(map[string]any{"op": "set", "field": "area", "value": "16"}))
	if got := lineNamed(t, m, project, "Bedroom").Area; got.Band != "user" || got.Value != "16" {
		t.Fatalf("after the PM's edit: %+v", got)
	}
	if r := m.ops(t, project, "profile", http.StatusUnprocessableEntity, set(map[string]any{"op": "set", "field": "area", "value": "20", "estimate": true})); !strings.Contains(r.Message, "blank") {
		t.Fatalf("an estimate over the PM's value: %+v", r)
	}
}

func TestAnEstimatedAreaIsConfirmedWithoutRetyping(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Confirm")
	m.ops(t, project, "profile", http.StatusOK, op("profile.add_room", map[string]any{"name": "Study", "area": 9, "estimate": true}))
	line := lineNamed(t, m, project, "Study")
	if line.Area.Band != "estimate" {
		t.Fatalf("area cell %+v", line.Area)
	}
	m.ops(t, project, "profile", http.StatusOK, op("profile.accommodation", map[string]any{"op": "confirm", "lines": []string{line.ID}}))
	if got := lineNamed(t, m, project, "Study").Area; got.Band != "user" || got.Value != "9" {
		t.Fatalf("after confirm: %+v", got)
	}
}

// lineNamed is the schedule's line of that name, as the profile read gives it.
func lineNamed(t *testing.T, m *member, project, name string) scheduleLine {
	t.Helper()
	var p struct {
		Accommodation scheduleBody `json:"accommodation"`
	}
	m.getJSON(t, "/api/projects/"+project+"/profile", &p)
	for _, l := range p.Accommodation.Lines {
		if l.Name.Value == name {
			return l
		}
	}
	t.Fatalf("no line %q in the schedule", name)
	return scheduleLine{}
}

func TestChatEstimatesABudgetOnlyWhenAsked(t *testing.T) {
	m, project, next := estimateApp(t)
	add := op("cost_plan.add_line", map[string]any{"label": "Landscaping", "section": "construction", "system": "site", "amount": "60000", "estimate": true})
	next("cost_plan", add)
	if events := m.chat(t, project, "", "add a landscaping line"); hasCard(events, "change") {
		t.Fatalf("a budget nobody asked for was applied: %s", eventKinds(events))
	}
	cardOf(t, m.chat(t, project, "", "estimate the landscaping cost and I'll correct it"), "change")
	p := planOf(t, m, project)
	id := lineID(t, p, "Landscaping")
	budget := func() (string, string) {
		for _, i := range planOf(t, m, project).Items {
			if i.ID == id {
				v := i.Values["budget"]
				if v.Amount == nil {
					return "", v.Origin
				}
				return string(*v.Amount), v.Origin
			}
		}
		return "", ""
	}
	if amount, origin := budget(); origin != "estimate" || !strings.HasPrefix(amount, "60000") {
		t.Fatalf("budget %s, origin %q; want an estimate of 60000", amount, origin)
	}
	if read := m.plainRead(t, project, "cost_plan"); !strings.Contains(read, "(estimate)") {
		t.Fatalf("the estimate is not marked in the read:\n%s", read)
	}

	// A contract amount is the firm's figure: never estimated.
	if r := m.ops(t, project, "cost_plan", http.StatusUnprocessableEntity, op("cost_plan.set_amount", map[string]any{"line": id, "metric": "contract", "amount": "58000", "estimate": true})); r.Field != "estimate" {
		t.Fatalf("an estimated contract amount: %+v", r)
	}
	// Confirming keeps the amount and makes it the PM's.
	m.ops(t, project, "cost_plan", http.StatusOK, op("cost_plan.confirm_estimates", map[string]any{"lines": []string{id}}))
	if amount, origin := budget(); origin != "user" || !strings.HasPrefix(amount, "60000") {
		t.Fatalf("after confirm: budget %s, origin %q", amount, origin)
	}
	// An estimate never replaces the PM's budget.
	if r := m.ops(t, project, "cost_plan", http.StatusUnprocessableEntity, op("cost_plan.set_amount", map[string]any{"line": id, "amount": "75000", "estimate": true})); !strings.Contains(r.Message, "blank") {
		t.Fatalf("an estimate over the PM's budget: %+v", r)
	}
}

func TestChatEstimatesADurationButNeverADate(t *testing.T) {
	m, project, next := estimateApp(t)
	base := "/api/projects/" + project + "/program"
	m.call(t, http.MethodPost, base+"/prepare", []byte(`{"surface":"program"}`), http.StatusOK, nil)
	var view programView
	m.getJSON(t, base, &view)
	stage := ""
	for _, act := range view.Activities {
		if act.Kind == "stage" && stage == "" {
			stage = act.ID
		}
	}
	find := func(label string) (id, origin string, days int) {
		m.getJSON(t, base, &view)
		for _, act := range view.Activities {
			if act.Label == label && act.DurationDays != nil {
				return act.ID, string(act.DurationOrigin), *act.DurationDays
			}
		}
		return "", "", 0
	}

	// A date is never an estimate, asked or not.
	next("program", op("program.edit", map[string]any{"op": "set_start", "start_date": "2027-03-01", "estimate": true}))
	if events := m.chat(t, project, "", "estimate when we should start"); hasCard(events, "change") || hasCard(events, "prepared") {
		t.Fatalf("an estimated date was applied: %s", eventKinds(events))
	}

	add := op("program.edit", map[string]any{"op": "add", "parent_id": stage, "kind": "activity", "label": "Fitout", "duration": "6 weeks", "estimate": true})
	next("program", add)
	if events := m.chat(t, project, "", "add a fitout activity"); hasCard(events, "change") {
		t.Fatalf("a duration nobody asked for was applied: %s", eventKinds(events))
	}
	cardOf(t, m.chat(t, project, "", "add a fitout activity and estimate how long it takes"), "change")
	id, origin, days := find("Fitout")
	if origin != "estimate" || days != 30 {
		t.Fatalf("Fitout: origin %q, %d days; want an estimate of 30", origin, days)
	}
	if read := m.plainRead(t, project, "program"); !strings.Contains(read, "30 d (estimate)") {
		t.Fatalf("the estimate is not marked in the read:\n%s", read)
	}

	// The PM's own duration makes it theirs; an estimate never replaces it.
	m.ops(t, project, "program", http.StatusOK, op("program.edit", map[string]any{"op": "update", "id": id, "duration": "5 weeks"}))
	if _, origin, days := find("Fitout"); origin != "user" || days != 25 {
		t.Fatalf("after the PM's edit: origin %q, %d days", origin, days)
	}
	r := m.ops(t, project, "program", http.StatusUnprocessableEntity, op("program.edit", map[string]any{"op": "update", "id": id, "duration": "8 weeks", "estimate": true}))
	if !strings.Contains(r.Message, "estimate") {
		t.Fatalf("an estimate over the PM's duration: %+v", r)
	}
	if _, _, days := find("Fitout"); days != 25 {
		t.Fatal(fmt.Sprint("the refused estimate changed the duration to ", days))
	}
}

// A whole schedule is filled by one short operation: a long batch of
// single edits was cut off at the reply cap in the live run of 29 Nov 2026.
func TestFillRoomsFillsBlanksInOneChange(t *testing.T) {
	m, project, next := estimateApp(t)
	for key, value := range map[string]string{"hdr.building_class": "commercial", "hdr.subclass": "office", "hdr.work_type": "refurb"} {
		put(t, m, project, key, map[string]any{"value": value}, http.StatusOK, nil)
	}
	reception := lineNamed(t, m, project, "Reception").ID
	boardroom := lineNamed(t, m, project, "Boardroom").ID
	m.ops(t, project, "profile", http.StatusOK, op("profile.accommodation", map[string]any{"op": "set", "lines": []string{reception}, "field": "area", "value": "35"}))
	fill := func(estimate bool) map[string]any {
		f := map[string]any{"rooms": []map[string]any{
			{"line": reception, "level": "Level 1", "area": 40},
			{"line": boardroom, "level": "Level 1", "area": 30},
			{"name": "Server room", "area": 12},
		}}
		if estimate {
			f["estimate"] = true
		}
		return op("profile.fill_rooms", f)
	}

	// The model's own areas: refused without an ask, with or without the flag.
	for _, estimate := range []bool{true, false} {
		next("profile", fill(estimate))
		if events := m.chat(t, project, "", "fill in the accommodation schedule"); hasCard(events, "change") || hasCard(events, "prepared") {
			t.Fatalf("estimate %t: areas nobody gave were applied: %s", estimate, eventKinds(events))
		}
	}
	// Areas the PM typed are theirs: no estimate, and a line id's "#1" is not a figure.
	next("profile", op("profile.fill_rooms", map[string]any{"rooms": []map[string]any{{"line": boardroom, "area": 28}}}))
	card := cardOf(t, m.chat(t, project, "", "the boardroom is 28 square metres"), "change")
	if got := lineNamed(t, m, project, "Boardroom").Area; got.Value != "28" || got.Band != "user" {
		t.Fatalf("the PM's own area: %+v", got)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)

	// Asked: one change. Blanks are filled and marked; the PM's 35 stays.
	next("profile", fill(true))
	card = cardOf(t, m.chat(t, project, "", "fill it in with rough estimates"), "change")
	if len(card.Card.Lines) != 1 || !strings.Contains(card.Card.Lines[0], "estimate") || !strings.Contains(card.Card.Lines[0], "left 1") {
		t.Fatalf("the card: %q", card.Card.Lines)
	}
	if got := lineNamed(t, m, project, "Reception"); got.Area.Value != "35" || got.Area.Band != "user" || got.Level.Value != "Level 1" || got.Level.Band != "estimate" {
		t.Fatalf("Reception: %+v", got)
	}
	if got := lineNamed(t, m, project, "Boardroom").Area; got.Value != "30" || got.Band != "estimate" {
		t.Fatalf("Boardroom: %+v", got)
	}
	if got := lineNamed(t, m, project, "Server room").Area; got.Value != "12" || got.Band != "estimate" {
		t.Fatalf("Server room: %+v", got)
	}
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	read := m.plainRead(t, project, "accommodation")
	if strings.Contains(read, "Server room") || strings.Contains(read, "(estimate)") || !strings.Contains(read, "Reception | — | 35") {
		t.Fatalf("undo did not take the fill back:\n%s", read)
	}
}
