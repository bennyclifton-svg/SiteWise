package httpapi

import (
	"strings"
	"testing"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// Only a whole message that asks for the brief is Go's.
func TestBriefWords(t *testing.T) {
	for text, want := range map[string]bool{
		"brief me": true, "Brief me.": true, "OK, brief me please": true, "morning brief": true, "What needs me today?": true,
		"what needs my attention today": true, "What’s on today?": true, "what needs me": true,
		"brief me on RFI-003": false, "what needs me on the cost plan": false, "send it": false, "": false, "briefly add a line": false,
	} {
		if got := briefAsked(text); got != want {
			t.Errorf("briefAsked(%q) = %t, want %t", text, got, want)
		}
	}
}

// The brief's lines come in the order of urgency, each with Go's figures,
// and "Nothing is owed today." when nothing is.
func TestComposeBrief(t *testing.T) {
	today := "2026-12-03" // a Thursday
	n := func(i int) *int { return &i }
	date := func(s string) *string { return &s }
	item := func(id, kind string, number int, title, with, status string, late int, due string) delivery.Item {
		it := delivery.Item{ID: id, Number: n(number), With: with, LateDays: n(late)}
		it.Kind, it.Title, it.Status = kind, title, status
		if due != "" {
			it.TargetDate = date(due)
		}
		return it
	}
	in := briefInput{Today: today, User: "u1", Tenders: true, WithAttention: true,
		Items: []delivery.Item{
			item("r1", "rfi", 1, "Footings", "Axis Engineering", "open", 3, "2026-11-28"),
			item("l1", delivery.KindLetter, 2, "Hoarding", "You", "open", 2, "2026-11-30"),
			item("l2", delivery.KindLetter, 3, "Crane", "You", "open", 5, "2026-11-26"),
			item("l3", delivery.KindLetter, 4, "Slab", "You", "open", 0, "2026-12-04"),
			item("r2", "rfi", 7, "Walls", "You", "answered", 0, "2026-12-04"),
			item("r3", "rfi", 5, "Roof", "Axis Engineering", "open", 0, "2026-12-05"),
			item("x1", "rfi", 6, "Later", "You", "answered", 0, "2026-12-20"),
		},
		Attention: reports.AttentionInput{Today: today, Ledger: &reports.AttentionLedger{Claims: []reports.AttentionClaim{
			{ID: "c4", Number: "4", Due: "2026-12-04", Alert: "soon", Waiting: true},
			{ID: "c3", Number: "3", Due: "2026-11-20", Waiting: false},
		}}},
		Mail: []store.MailMessage{
			{ID: "m1", Direction: "in", Status: "filed", ReceivedAt: time.Now().Add(-time.Hour)},
			{ID: "m2", Direction: "in", Status: "held", ReceivedAt: time.Now().Add(-2 * time.Hour)},
			{ID: "m3", Direction: "in", Status: "filed", ReceivedAt: time.Now().Add(-48 * time.Hour)},
			{ID: "m4", Direction: "out", Status: "filed", ReceivedAt: time.Now()},
		},
		Since: time.Now().Add(-24 * time.Hour),
	}
	b := composeBrief(in)
	want := []string{
		"2 items are overdue with you; the worst, LTR-3 Crane, is 5 working days late.",
		"LTR-4 Slab is due with you tomorrow.",
		"RFI-001 Footings is overdue with Axis Engineering: 3 working days late.",
		"Claim 4 needs its payment schedule by tomorrow.",
		"2 messages in the last 24 hours; 1 held for the team.",
	}
	if got := strings.Split(b.Text(), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("brief:\n%s\nwant:\n%s", b.Text(), strings.Join(want, "\n"))
	}
	if b.Needs != 4 || b.OverdueMine != 2 {
		t.Fatalf("needs %d, overdue with me %d", b.Needs, b.OverdueMine)
	}
	if v := b.Lines[0].View; v == nil || v.Table != "register" || strings.Join(v.IDs, ",") != "l2,l1" {
		t.Fatalf("first line's move: %+v", v)
	}
	if v := b.Lines[3].View; v == nil || v.Dialog != "claim" || v.Fields["claim"] != "c4" {
		t.Fatalf("claim line's move: %+v", v)
	}
	if say := b.Say(); say != "Four things need you. Two items are overdue with you; LTR-3 is five working days late. LTR-4 is due with you tomorrow." {
		t.Fatalf("say: %q", say)
	}
	// Reminders: the PM's own open actions due today or before are a line
	// right after "overdue with you"; one due within seven days joins "due
	// this week"; another person's, and a done one, never show.
	action := func(id, title, owner, status, due string) delivery.Item {
		it := item(id, "action", 0, title, "", status, 0, due)
		it.Number, it.OwnerUserID = nil, owner
		return it
	}
	in.Items = append(in.Items,
		action("a1", "Chase Axis on RFI-001", "u1", "not_started", "2026-11-30"),
		action("a2", "Call the council", "u1", "in_progress", today),
		action("a3", "Book the crane", "u1", "not_started", "2026-12-06"),
		action("a4", "Their chase", "u2", "not_started", "2026-11-20"),
		action("a5", "Done already", "u1", "complete", "2026-11-25"))
	b = composeBrief(in)
	if got := b.Lines[1].Text; got != `2 reminders: "Chase Axis on RFI-001" (3 days ago), "Call the council" (due today).` {
		t.Fatalf("reminders line: %q\n%s", got, b.Text())
	}
	if v := b.Lines[1].View; v == nil || v.Table != "register" || strings.Join(v.IDs, ",") != "a1,a2" {
		t.Fatalf("reminders' move: %+v", v)
	}
	if got := b.Lines[2].Text; got != "2 items are due with you this week; the first, LTR-4 Slab, tomorrow." || strings.Contains(b.Text(), "Their chase") || strings.Contains(b.Text(), "Done already") {
		t.Fatalf("due this week, or someone else's: %s", b.Text())
	}
	if b.Needs != 7 || b.Reminders != 2 || !strings.Contains(b.Say(), "Seven things need you.") {
		t.Fatalf("needs %d, reminders %d, say %q", b.Needs, b.Reminders, b.Say())
	}
	one := composeBrief(briefInput{Today: today, User: "u1", Items: []delivery.Item{action("a2", "Call the council", "u1", "not_started", today)}})
	if one.Text() != `Reminder: "Call the council" (due today).` || one.Say() != `One thing needs you. Reminder: "Call the council" (due today).` || one.Needs != 1 {
		t.Fatalf("one reminder: %q / %q / %d", one.Text(), one.Say(), one.Needs)
	}
	if got := composeBrief(briefInput{Today: today, Tenders: true, WithAttention: true}); got.Text() != "Nothing is owed today." || got.Say() != "Nothing is owed today." {
		t.Fatalf("empty: %q / %q", got.Text(), got.Say())
	}
}

func TestDayWords(t *testing.T) {
	for date, want := range map[string]string{"2026-12-03": "today", "2026-12-04": "tomorrow", "2026-12-02": "yesterday", "2026-12-08": "Tuesday",
		"2026-11-30": "last Monday", "2026-12-25": "25 December", "2027-01-15": "15 January 2027"} {
		if got := dayWords(date, "2026-12-03"); got != want {
			t.Errorf("dayWords(%s) = %q, want %q", date, got, want)
		}
	}
}

// An instruction that names its project first is split there; the rest is
// the PM's own words.
func TestHandOff(t *testing.T) {
	type split struct{ name, rest string }
	for text, want := range map[string]split{
		"in Petersham, add a five thousand dollar contingency line": {"Petersham", "add a five thousand dollar contingency line"},
		"Petersham: brief me":                    {"Petersham", "brief me"},
		"On Seven Hills, show the overdue RFIs":  {"Seven Hills", "show the overdue RFIs"},
		"for 12 Smith St: what is the contract?": {"12 Smith St", "what is the contract?"},
		"in Petersham add a line":                {"", ""},
		"add a line":                             {"", ""},
		"Petersham:":                             {"", ""},
	} {
		name, rest, ok := handOff(text)
		if ok != (want.name != "") || name != want.name || rest != want.rest {
			t.Errorf("handOff(%q) = %q, %q, %t; want %q, %q", text, name, rest, ok, want.name, want.rest)
		}
	}
	for text, want := range map[string]string{"open Petersham": "Petersham", "Go to the Seven Hills project.": "Seven Hills", "take me to kellyville": "kellyville", "brief me": ""} {
		if got, _ := openWords(text); got != want {
			t.Errorf("openWords(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMatchProjects(t *testing.T) {
	ps := []store.ProjectSummary{{ID: "1", Name: "Petersham House"}, {ID: "2", Name: "Seven Hills Apartments"}, {ID: "3", Name: "Seven Hills Childcare"}, {ID: "4", Name: "Petersham"}}
	names := func(list []store.ProjectSummary) string {
		var out []string
		for _, p := range list {
			out = append(out, p.ID)
		}
		return strings.Join(out, ",")
	}
	for name, want := range map[string]string{"petersham": "4", "Peter": "1,4", "seven hills": "2,3", "childcare": "3", "hills childcare": "3", "Kellyville": "", "": ""} {
		if got := names(matchProjects(ps, name)); got != want {
			t.Errorf("matchProjects(%q) = %q, want %q", name, got, want)
		}
	}
}
