package reports

import (
	"strings"
	"testing"
)

// The tender period's rules (tender plan 5.6, rules 1, 2 and 6), and the
// invited-no-quote rule kept quiet while a package is out to tender.
func TestTenderAttention(t *testing.T) {
	today := "2026-12-09" // a Wednesday; two business days on is Friday the 11th
	pkgs := []AttentionPackage{
		{ID: "closing", Title: "Roofing", Firms: []AttentionFirm{{Quoted: true}, {SentOn: "2026-12-01", Opened: true}, {}},
			Tender: &AttentionTender{Status: "out_to_tender", ClosesOn: "2026-12-11", Firms: 3, Tenders: 1}},
		{ID: "later", Title: "Glazing", Firms: []AttentionFirm{{SentOn: "2026-12-04"}, {SentOn: "2026-12-07"}, {SentOn: "2026-12-04", Declined: true}},
			Tender: &AttentionTender{Status: "out_to_tender", ClosesOn: "2026-12-20", Firms: 2}},
		{ID: "valid", Title: "Lifts", Firms: []AttentionFirm{{Quoted: true}},
			Tender: &AttentionTender{Status: "closed", ClosesOn: "2026-09-10", ValidUntil: "2026-12-10", Firms: 1, Tenders: 1}},
		{ID: "lapsed", Title: "Joinery", Tender: &AttentionTender{Status: "closed", ValidUntil: "2026-12-08", Firms: 1, Tenders: 1}},
		{ID: "awarded", Title: "Piling", Tender: &AttentionTender{Status: "awarded", ValidUntil: "2026-12-10"}},
		{ID: "plain", Title: "Paint", Firms: []AttentionFirm{{}}},
	}
	got := map[string]AttentionItem{}
	for _, it := range Attention(AttentionInput{Today: today, Packages: pkgs}) {
		got[it.Rule] = it
	}
	if it := got[RuleTenderClosesSoon]; strings.Join(it.IDs, ",") != "closing" || !strings.Contains(it.Words, "1 of 3 tenders received") {
		t.Fatalf("closes soon %+v", it)
	}
	// Sent on the 4th, three business days on is the 9th: due today. Sent on
	// the 7th is not yet due; the declined firm never counts.
	if it := got[RuleTenderLinkUnopened]; strings.Join(it.IDs, ",") != "later" || !strings.HasPrefix(it.Words, "1 firm sent") {
		t.Fatalf("link unopened %+v", it)
	}
	if it := got[RuleTenderValidityEnds]; strings.Join(it.IDs, ",") != "valid" {
		t.Fatalf("validity %+v", it)
	}
	// Out to tender is quiet about missing quotes; a plain package is not.
	if it := got[RulePackageInvitedNoQuote]; strings.Join(it.IDs, ",") != "plain" {
		t.Fatalf("invited no quote %+v", it)
	}
}

// Slice 2's rules (5.6, rules 4 and 7): a late tender is a line, not a
// block, until award; a closed tender with fewer than two tenders is a line.
func TestTenderAttentionLateAndThin(t *testing.T) {
	pkgs := []AttentionPackage{
		{ID: "late", Title: "Roofing", Tender: &AttentionTender{Status: "closed", Firms: 3, Tenders: 3, Late: 1}},
		{ID: "out", Title: "Glazing", Tender: &AttentionTender{Status: "out_to_tender", Firms: 2, Tenders: 0}},
		{ID: "thin", Title: "Lifts", Tender: &AttentionTender{Status: "closed", Firms: 3, Tenders: 1}},
		{ID: "none", Title: "Joinery", Tender: &AttentionTender{Status: "closed", Firms: 2}},
		{ID: "done", Title: "Piling", Tender: &AttentionTender{Status: "awarded", Firms: 2, Tenders: 1, Late: 1}},
	}
	got := map[string]AttentionItem{}
	for _, it := range Attention(AttentionInput{Today: "2026-12-09", Packages: pkgs}) {
		got[it.Rule] = it
	}
	if it := got[RuleTenderLate]; strings.Join(it.IDs, ",") != "late" || !strings.Contains(it.Words, "Roofing: 1 late tender") {
		t.Fatalf("late %+v", it)
	}
	if it := got[RuleTenderFewerThanTwo]; strings.Join(it.IDs, ",") != "thin,none" || !strings.Contains(it.Words, "Lifts: 1 tender") || !strings.Contains(it.Words, "Joinery: 0 tenders") {
		t.Fatalf("fewer than two %+v", it)
	}
}

// Slice 3's rule (5.6, rule 5): a tender missing an addendum issued before
// it came is a line to check until award, never a block.
func TestTenderAttentionAddenda(t *testing.T) {
	pkgs := []AttentionPackage{
		{ID: "out", Title: "Roofing", Tender: &AttentionTender{Status: "out_to_tender", Firms: 3, Tenders: 2, AddendaToCheck: 1}},
		{ID: "closed", Title: "Glazing", Tender: &AttentionTender{Status: "closed", Firms: 3, Tenders: 3, AddendaToCheck: 2}},
		{ID: "done", Title: "Piling", Tender: &AttentionTender{Status: "awarded", Firms: 2, Tenders: 2, AddendaToCheck: 1}},
		{ID: "clean", Title: "Lifts", Tender: &AttentionTender{Status: "closed", Firms: 2, Tenders: 2}},
	}
	var got *AttentionItem
	for _, it := range Attention(AttentionInput{Today: "2026-12-09", Packages: pkgs}) {
		if it.Rule == RuleTenderAddendaToCheck {
			got = &it
		}
	}
	if got == nil || strings.Join(got.IDs, ",") != "out,closed" || !strings.Contains(got.Words, "Glazing: 2 tenders") {
		t.Fatalf("addenda %+v", got)
	}
}

// Slice 5: close-out letters not sent five business days after the award
// warn; before then, or once every letter is sent, nothing.
func TestTenderLettersUnsentAttention(t *testing.T) {
	today := "2026-12-09" // a Wednesday; five business days back is Wednesday the 2nd
	pkgs := []AttentionPackage{
		{ID: "due", Title: "Roofing", Tender: &AttentionTender{Status: "awarded", AwardedOn: "2026-12-02", LettersUnsent: 2}},
		{ID: "recent", Title: "Glazing", Tender: &AttentionTender{Status: "awarded", AwardedOn: "2026-12-03", LettersUnsent: 1}},
		{ID: "sent", Title: "Lifts", Tender: &AttentionTender{Status: "awarded", AwardedOn: "2026-11-02"}},
		{ID: "undone", Title: "Piling", Tender: &AttentionTender{Status: "closed", AwardedOn: "", LettersUnsent: 0}},
	}
	var found *AttentionItem
	for _, it := range Attention(AttentionInput{Today: today, Packages: pkgs}) {
		if it.Rule == RuleTenderLettersUnsent {
			it := it
			found = &it
		}
	}
	if found == nil || strings.Join(found.IDs, ",") != "due" || !strings.Contains(found.Words, "Roofing: 2 letters") {
		t.Fatalf("letters unsent %+v", found)
	}
}
