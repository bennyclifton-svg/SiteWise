package httpapi

import (
	"strings"
	"testing"
	"time"

	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// F61: everything a firm reads is in its request's words. An RFP is
// answered with a proposal, an RFT with a tender, and the RFT's words are
// unchanged.
func TestTenderWordsFollowTheRequest(t *testing.T) {
	closes := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC) // 5:00 pm Sydney
	cases := []struct {
		request                             string
		invitation, yours, closed, decided string
		say, never                          []string
	}{
		{request: "rfp", invitation: "Invitation to submit a proposal: Structural", yours: "Your proposal for Structural",
			closed: "Proposals closed at 5:00 pm on 12 December.", decided: "This request for proposal has been decided.",
			say:   []string{"submit a proposal", "Proposals close", "your proposal", "request for proposal"},
			never: []string{"tender"}},
		{request: "rft", invitation: "Invitation to tender: Structural", yours: "Your tender for Structural",
			closed: "Tenders closed at 5:00 pm on 12 December.", decided: "This tender has been decided.",
			say:   []string{"invited to tender", "Tenders close", "your tender", "tender documents"},
			never: []string{"proposal"}},
	}
	for _, c := range cases {
		w := reports.WordsFor(c.request)
		if got := w.InvitationSubject("Structural"); got != c.invitation {
			t.Errorf("%s invitation subject = %q", c.request, got)
		}
		if got := store.CloseOutSubject(c.request, "Structural"); got != c.yours {
			t.Errorf("%s close-out subject = %q", c.request, got)
		}
		if got := store.TendersClosedWords(c.request, closes); got != c.closed {
			t.Errorf("%s closed words = %q", c.request, got)
		}
		if w.Decided != c.decided {
			t.Errorf("%s decided = %q", c.request, w.Decided)
		}
		p := store.TenderParticulars{Request: c.request, QuestionsClose: "2026-12-05", Contact: "PM"}
		ext := closes.Add(24 * time.Hour)
		notice := store.AddendumNotice{Number: 2, Title: "Addendum 2", PackageTitle: "Structural", Request: c.request, ClosesAt: &ext, Extended: true, DocumentIDs: []string{"d"}}
		var sections []string
		for _, s := range reports.AddendumSections(reports.AddendumInput{Project: "Seven Hills", Package: "Structural", Request: c.request, Number: 2,
			Documents: []reports.AddendumDocument{{Title: "Plan"}}, ClosesBefore: "Friday 12 December", ClosesAfter: "Saturday 13 December", IssuedOn: "2026-12-01"}) {
			sections = append(sections, s.Title)
			for _, b := range s.Blocks {
				sections = append(sections, b.Text)
			}
		}
		texts := map[string]string{
			"invitation":   releaseBody("Seven Hills", "Structural", "Acme", p, &closes, false, "https://x.test/g#t=1"),
			"addendum":     addendumMail("Seven Hills", "Acme", true, notice),
			"addendum new": addendumMail("Seven Hills", "Acme", false, notice),
			"notice PDF":   strings.Join(sections, "\n"),
			"award":        store.CloseOutBody(store.LetterAward, c.request, "Seven Hills", "Structural", "Acme"),
			"unsuccessful": store.CloseOutBody(store.LetterUnsuccessful, c.request, "Seven Hills", "Structural", "Acme"),
		}
		all := strings.Join([]string{texts["invitation"], texts["addendum"], texts["notice PDF"], texts["award"]}, "\n")
		for _, s := range c.say {
			if !strings.Contains(all, s) {
				t.Errorf("%s: no %q in\n%s", c.request, s, all)
			}
		}
		for name, text := range texts {
			for _, s := range c.never {
				if strings.Contains(strings.ToLower(text), s) {
					t.Errorf("%s %s says %q:\n%s", c.request, name, s, text)
				}
			}
		}
	}
}
