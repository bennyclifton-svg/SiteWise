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
