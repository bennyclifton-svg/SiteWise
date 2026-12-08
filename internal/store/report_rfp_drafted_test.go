package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sitewise/internal/files"
	"sitewise/internal/store"
)

// firstLineWording is the wording key of the first standard scope line of
// the RFP's first stage that has one.
func firstLineWording(t *testing.T, s *store.Store, r store.Report) (string, string) {
	t.Helper()
	read, err := s.ReadRFP(context.Background(), orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range read.Resolved.Stages {
		for _, l := range st.Lines {
			if !l.Custom {
				return "wording:" + st.Key + "." + l.Key, st.Key
			}
		}
	}
	t.Fatal("no scope line")
	return "", ""
}

func draftChange(key, value, source string) []store.SettingChange {
	return []store.SettingChange{{Key: key, Value: json.RawMessage(value), Source: source}}
}

func TestDraftedRFPSettings(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, d := rfpProject(t, s, b, part)
	d = setSetting(t, s, r, d, "allowance:client_presentations", `"2"`)

	// The PM's setting is never overwritten by the model.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange("allowance:client_presentations", `"4"`, "Brief p.2")); !errors.As(err, new(store.RFPSettingTakenError)) {
		t.Fatalf("a PM setting is refused to the model: %v", err)
	}
	// A source is needed, and the RFP's own rules still hold.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange("allowance:ca_inspections", `"6"`, " ")); !errors.Is(err, store.ErrInvalidSetting) {
		t.Fatalf("a drafted change needs its source: %v", err)
	}
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange("stage:nonsense", `"include"`, "Brief")); !errors.Is(err, store.ErrInvalidSetting) {
		t.Fatalf("an unknown key is refused: %v", err)
	}
	// A screen batch can never mark a change drafted.
	if _, _, err := s.SetReportSettingsInGroup(ctx, orgA, r.ID, userA, draftChange("allowance:ca_inspections", `"6"`, "x"), d.Version); err == nil {
		t.Fatal("the screen's write carries no source")
	}

	key, _ := firstLineWording(t, s, r)
	w, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, append(draftChange("allowance:ca_inspections", `"6"`, "Brief p.4: six visits"),
		store.SettingChange{Key: key, Value: json.RawMessage(`"Review the geotechnical report and the rock found at 2.1 m"`), Source: "Geotechnical report p.4: rock at 2.1 m"}))
	if err != nil {
		t.Fatal(err)
	}
	if w.Fit == nil || w.Fit.Pages < 1 || w.Fit.Limit != 4 {
		t.Fatalf("the write answers with the page count: %+v", w.Fit)
	}
	view, err := s.ReadReport(ctx, orgA, r.ID, "test-build")
	if err != nil {
		t.Fatal(err)
	}
	if view.RFPTailor == nil || !view.RFPTailor.Tailored || view.RFPTailor.Drafted != 2 {
		t.Fatalf("two changes to check: %+v", view.RFPTailor)
	}
	if m := view.RFP.Drafted[key]; m.Source != "Geotechnical report p.4: rock at 2.1 m" {
		t.Fatalf("the drafted line carries its source: %+v", view.RFP.Drafted)
	}
	if !strings.Contains(fmt.Sprint(view.Draft.Sections), "rock found at 2.1 m") {
		t.Fatal("the drafted wording prints in the draft")
	}

	// The second reader's doubt sits beside the mark and changes no value.
	if n, err := s.MarkRFPDoubts(ctx, orgA, r.ID, "", map[string]string{key: "The report says 2.4 m on p.5", "allowance:client_presentations": "not drafted"}); err != nil || n != 1 {
		t.Fatalf("one doubt laid: %d %v", n, err)
	}
	view, _ = s.ReadReport(ctx, orgA, r.ID, "test-build")
	if view.RFP.Drafted[key].Doubt != "The report says 2.4 m on p.5" {
		t.Fatalf("doubt: %+v", view.RFP.Drafted[key])
	}

	// The PM's edit of a drafted setting confirms it; it stays tailored.
	d = setSetting(t, s, r, *view.Draft, "allowance:ca_inspections", `"5"`)
	view, _ = s.ReadReport(ctx, orgA, r.ID, "test-build")
	if _, still := view.RFP.Drafted["allowance:ca_inspections"]; still || view.RFPTailor.Drafted != 1 || !view.RFPTailor.Tailored {
		t.Fatalf("an edit is a confirmation: %+v %+v", view.RFP.Drafted, view.RFPTailor)
	}
	// Keeping or clearing touches only drafted settings.
	if _, err := s.ClearDraftedRFPSettings(ctx, orgA, r.ID, userA, []string{"allowance:client_presentations"}, 0); !errors.As(err, new(store.RFPNotDraftedError)) {
		t.Fatalf("a PM setting is never cleared: %v", err)
	}
	if _, err := s.KeepDraftedRFPSettings(ctx, orgA, r.ID, userA, nil, d.Version-1); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("a stale keep is refused: %v", err)
	}
	if _, err := s.KeepDraftedRFPSettings(ctx, orgA, r.ID, userA, []string{key}, 0); err != nil {
		t.Fatal(err)
	}
	view, _ = s.ReadReport(ctx, orgA, r.ID, "test-build")
	if len(view.RFP.Drafted) != 0 || view.RFPTailor.Drafted != 0 || !view.RFPTailor.Tailored {
		t.Fatalf("kept: %+v %+v", view.RFP.Drafted, view.RFPTailor)
	}
	if !strings.Contains(fmt.Sprint(view.Draft.Sections), "rock found at 2.1 m") {
		t.Fatal("a kept line keeps its value")
	}
	// A kept setting is the PM's: the model cannot change it again.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange(key, `"Something else"`, "Brief")); !errors.As(err, new(store.RFPSettingTakenError)) {
		t.Fatalf("a kept setting is the PM's: %v", err)
	}
	if _, err := s.KeepDraftedRFPSettings(ctx, orgA, r.ID, userA, nil, 0); !errors.Is(err, store.ErrNothingDrafted) {
		t.Fatalf("nothing left to keep: %v", err)
	}

	// Clear all puts drafted keys back to standard and leaves the PM's.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange("allowance:planning_cap", `"12"`, "Council letter")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClearDraftedRFPSettings(ctx, orgA, r.ID, userA, nil, 0); err != nil {
		t.Fatal(err)
	}
	read, err := s.ReadRFP(ctx, orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := read.Settings["allowance:planning_cap"]; ok {
		t.Fatal("the drafted setting was cleared")
	}
	if _, ok := read.Settings["allowance:client_presentations"]; !ok {
		t.Fatal("the PM's setting stays")
	}
}

// TestDraftedRFPUndo: the model's change has one Undo, which rebuilds the
// draft from the settings put back.
func TestDraftedRFPUndo(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, _ := rfpProject(t, s, b, part)
	key, _ := firstLineWording(t, s, r)
	change := store.Change{ID: store.NewChangeID(), OrgID: orgA, ProjectID: projectA, Actor: userA, Via: "chat", Area: "reports"}
	marked := store.WithDraftRun(store.WithChange(ctx, change), "00000000-0000-0000-0000-0000000000aa")
	if _, err := s.DraftRFPSettings(marked, orgA, r.ID, userA, draftChange(key, `"Inspect the rock cut weekly"`, "Geotechnical report p.4")); err != nil {
		t.Fatal(err)
	}
	read, _ := s.ReadRFP(ctx, orgA, r.ID)
	if m, ok := read.Settings[key].Drafted(); !ok || m.Run != "00000000-0000-0000-0000-0000000000aa" {
		t.Fatalf("the run is recorded: %+v", m)
	}
	if _, err := s.UndoChange(ctx, orgA, projectA, userA, change.ID); err != nil {
		t.Fatal(err)
	}
	view, err := s.ReadReport(ctx, orgA, r.ID, "test-build")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(view.Draft.Sections), "Inspect the rock cut weekly") || view.RFPTailor.Tailored {
		t.Fatal("undo put the standard line back and rebuilt the draft")
	}
}

// TestDraftedRFPPageLimit: a drafted change set that takes the RFP past its
// page limit is refused whole; nothing is shrunk to fit.
func TestDraftedRFPPageLimit(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, _ := rfpProject(t, s, b, part)
	read, err := s.ReadRFP(ctx, orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var changes []store.SettingChange
	long := strings.Repeat("Coordinate and record every consultant's response in the register ", 5)[:289] + "."
	for _, st := range read.Resolved.Stages {
		lines := []map[string]string{}
		// The table holds a stage's own lines to 2,000 bytes.
		for i := 0; i < 6; i++ {
			lines = append(lines, map[string]string{"id": fmt.Sprintf("u%d", i+1), "text": long, "value": "I"})
		}
		raw, _ := json.Marshal(lines)
		changes = append(changes, store.SettingChange{Key: "custom:" + st.Key, Value: raw, Source: "Brief"})
	}
	terms := []map[string]string{}
	for i := 0; i < 20; i++ {
		terms = append(terms, map[string]string{"id": fmt.Sprintf("u%d", i+1), "text": long + " " + long, "value": "I"})
	}
	raw, _ := json.Marshal(terms)
	changes = append(changes, store.SettingChange{Key: "custom:terms", Value: raw, Source: "Brief"})
	_, err = s.DraftRFPSettings(ctx, orgA, r.ID, userA, changes)
	var over store.RFPPageLimitError
	if !errors.As(err, &over) || over.Limit != 4 || over.Pages <= 4 {
		t.Fatalf("past the page limit is refused: %v", err)
	}
	after, _ := s.ReadRFP(ctx, orgA, r.ID)
	if after.Tailored || after.DraftVersion != read.DraftVersion {
		t.Fatal("nothing was written")
	}
}

// TestTailoredRFPIssueGates holds owner decision 3 (8 December 2026): a
// draft discipline file blocks issue of an untailored RFP; a tailored one
// with anything still orange is refused; once every change is checked it
// issues; and an RFP whose changes were all undone is untailored again.
func TestTailoredRFPIssueGates(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, d := rfpProject(t, s, b, part)
	blobs, err := files.Open(t.TempDir(), 20<<20)
	if err != nil {
		t.Fatal(err)
	}
	issue := func() error {
		view, err := s.ReadReport(ctx, orgA, r.ID, "test-build")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.IssueReport(ctx, orgA, r.ID, userA, "test-build", store.IssueOptions{Version: view.Draft.Version, ReportingDate: "2026-12-08", AcceptStale: true, StaleReason: "fixture"}, blobs)
		return err
	}
	finishRFP(t, s, r, d)
	key, _ := firstLineWording(t, s, r)

	// 1. Untailored on a draft file: refused as before.
	if err := issue(); !errors.Is(err, store.ErrReportUnreviewed) {
		t.Fatalf("untailored draft-file RFP: %v", err)
	}
	// 2. Tailored, one change still orange: refused, counted.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange(key, `"Review the geotechnical report"`, "Geotechnical report p.1")); err != nil {
		t.Fatal(err)
	}
	var orange store.RFPDraftedError
	if err := issue(); !errors.As(err, &orange) || orange.Count != 1 || err.Error() != "1 tailored line still to check" {
		t.Fatalf("orange blocks issue: %v", err)
	}
	// 3. Every change undone: untailored again, the draft file blocks.
	if _, err := s.ClearDraftedRFPSettings(ctx, orgA, r.ID, userA, nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := issue(); !errors.Is(err, store.ErrReportUnreviewed) {
		t.Fatalf("an RFP with its changes undone is untailored: %v", err)
	}
	// 4. Tailored and checked: the draft file no longer blocks.
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange(key, `"Review the geotechnical report"`, "Geotechnical report p.1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KeepDraftedRFPSettings(ctx, orgA, r.ID, userA, nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := issue(); err != nil {
		t.Fatalf("a tailored, checked RFP issues on a draft file: %v", err)
	}
}

// The model's write (two page counts around it), the PM's keep and chat's
// RFP read stay inside report_setting and report_read (100/250 ms).
func TestDraftedRFPSpeed(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, _ := rfpProject(t, s, b, part)
	percentiles := func(name string, n int, run func(i int)) {
		t.Helper()
		times := make([]time.Duration, n)
		for i := range times {
			start := time.Now()
			run(i)
			times[i] = time.Since(start)
		}
		slices.Sort(times)
		p50, p90 := times[n/2], times[n*9/10]
		t.Logf("%s: p50 %v, p90 %v over %d", name, p50.Round(time.Millisecond), p90.Round(time.Millisecond), n)
		if p50 > 100*time.Millisecond || p90 > 250*time.Millisecond {
			t.Fatalf("%s over budget: p50 %v, p90 %v", name, p50, p90)
		}
	}
	percentiles("drafted write", 20, func(i int) {
		if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange("allowance:ca_inspections", fmt.Sprintf(`"%d"`, 3+i%5), "Brief p.4")); err != nil {
			t.Fatal(err)
		}
	})
	// Each round drafts the words of a line not yet touched, then keeps it.
	read, err := s.ReadRFP(ctx, orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, st := range read.Resolved.Stages {
		for _, l := range st.Lines {
			if !l.Custom {
				lines = append(lines, "wording:"+st.Key+"."+l.Key)
			}
		}
	}
	if len(lines) < 10 {
		t.Fatalf("only %d lines", len(lines))
	}
	// The model words ten lines; the PM then keeps them one tick at a time.
	lines = lines[:10]
	percentiles("drafted wording write", len(lines), func(i int) {
		if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, draftChange(lines[i], `"Checked against the brief, round `+fmt.Sprint(i)+`"`, "Brief p.4")); err != nil {
			t.Fatal(err)
		}
	})
	percentiles("keep one", len(lines), func(i int) {
		if _, err := s.KeepDraftedRFPSettings(ctx, orgA, r.ID, userA, []string{lines[i]}, 0); err != nil {
			t.Fatal(err)
		}
	})
	percentiles("RFP read", 20, func(int) {
		if _, err := s.ReadRFP(ctx, orgA, r.ID); err != nil {
			t.Fatal(err)
		}
	})
}
