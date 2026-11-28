package reports

import (
	"fmt"
	"strconv"
)

// KindAddendum is a numbered notice to every tenderer on a package
// (docs/plans/2026-11-26-tender-management.md, slice 3): one report per
// addendum, issued once and frozen, never a package's RFP or RFT.
const KindAddendum = "addendum"

// KindTenderRecord is the tender record (slice 5): one PDF of a package's
// whole tender, printed from the records on request and never issued or
// stored as a report.
const KindTenderRecord = "tender_record"

// AddendumAnswer is one question answered, in the PM's own words. The firm
// that asked is never printed.
type AddendumAnswer struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	// QueryID is the tender query (a register row) this answers, when the
	// PM picked one: the issue marks it answered. It is never printed.
	QueryID string `json:"query_id,omitempty"`
}

// AddendumDocument is one document an addendum issues, as it goes.
type AddendumDocument struct {
	Number, Title, Revision string
}

// AddendumInput is everything the one-page notice prints. The store passes
// what it holds; the times are already worded (Sydney time).
type AddendumInput struct {
	Project, Package string
	// Request is the issued request's kind: "rfp" words the closing as
	// proposals, anything else as tenders.
	Request   string
	Number    int
	Answers   []AddendumAnswer
	Documents []AddendumDocument
	// ClosesBefore is the closing in force before the addendum ("" for
	// none); ClosesAfter the closing it sets, "" when it leaves it.
	ClosesBefore, ClosesAfter string
	IssuedBy, IssuedOn        string
}

// AddendumTitle is "Addendum 2".
func AddendumTitle(n int) string { return "Addendum " + strconv.Itoa(n) }

// AddendumSections are the notice's sections, in order: what it is, the
// closing, the answers, the documents, and who issued it when. A part the
// addendum does not carry is left out.
func AddendumSections(in AddendumInput) []Section {
	block := func(id, label, text string) Block {
		return Block{ID: id, Label: label, Text: text, Origin: "calculation", ReviewStatus: "accepted_for_planning", Meaning: "stated"}
	}
	doc := func(id string, t *Table) Block {
		return Block{ID: id, Table: t, Origin: "calculation", ReviewStatus: "accepted_for_planning", Meaning: "stated"}
	}
	words := WordsFor(in.Request)
	out := []Section{{ID: "notice", Title: "Notice to " + words.Firm + "s", Essential: true, Blocks: []Block{block("notice", "",
		fmt.Sprintf("%s to the %s for %s on %s. It forms part of the %s. Acknowledge it in your %s by its number.", AddendumTitle(in.Number), words.Request, in.Package, in.Project, words.Documents, words.One))}}}
	closing, what := "The closing is unchanged.", words.Many
	switch {
	case in.ClosesAfter != "" && in.ClosesBefore != "":
		closing = "The closing is extended. " + what + " now close " + in.ClosesAfter + " (Sydney time), not " + in.ClosesBefore + "."
	case in.ClosesAfter != "":
		closing = what + " now close " + in.ClosesAfter + " (Sydney time)."
	case in.ClosesBefore != "":
		closing = "The closing is unchanged: " + in.ClosesBefore + " (Sydney time)."
	}
	out = append(out, Section{ID: "closing", Title: "Closing", Essential: true, Blocks: []Block{block("closing", "", closing)}})
	if len(in.Answers) > 0 {
		t := &Table{Columns: []string{"No.", "Question", "Answer"}, Display: "document"}
		for i, a := range in.Answers {
			t.Rows = append(t.Rows, []string{strconv.Itoa(i + 1), a.Question, a.Answer})
		}
		out = append(out, Section{ID: "answers", Title: "Answers to questions", Essential: true, Blocks: []Block{doc("answers", t)}})
	}
	if len(in.Documents) > 0 {
		t := &Table{Columns: []string{"Number", "Title", "Revision"}, Display: "document"}
		for _, d := range in.Documents {
			t.Rows = append(t.Rows, []string{orDash(d.Number), d.Title, orDash(d.Revision)})
		}
		out = append(out, Section{ID: "documents", Title: "Documents issued", Essential: true, Blocks: []Block{
			block("documents-note", "", "These documents are issued with this addendum. Download them from your "+words.One+" link; they are not attached."), doc("documents", t)}})
	}
	by := in.IssuedBy
	if by == "" {
		by = "the project manager"
	}
	out = append(out, Section{ID: "issued", Title: "Issued", Essential: true, Blocks: []Block{block("issued", "", "Issued by "+by+" on "+LongDate(in.IssuedOn)+" to every "+words.Firm+".")}})
	return out
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
