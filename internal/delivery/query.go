package delivery

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Tender queries, slice 4 of the tender plan (docs/plans/2026-11-26-tender-
// management.md, 3.4, 4 and 5.2): a tenderer's question on a package out to
// tender, numbered TQ-n in its own run. It is answered once, to every
// tenderer, in an addendum; or, when the answer is commercially sensitive to
// the asker, privately with a reason (the brief's rule 3). Who asked is the
// project team's to know and is never printed to another firm.

// KindTenderQuery is the register kind.
const KindTenderQuery = "tender_query"

// How a query came.
const (
	AskedViaLink  = "link"  // the firm typed it on its link page
	AskedViaTyped = "typed" // the PM typed it in (a phone call, an email)
)

// How a query's due date was reached (TenderQueryDetails.DueBasis).
const (
	DueByPeriod         = "period"          // the project's RFI response time from the day asked
	DueByQuestionsClose = "questions_close" // the package's questions-close date, the earlier
)

// QueryQuestionMax is the longest question kept, in characters.
const QueryQuestionMax = 2000

// TenderQueryDetails is what is particular to a tender query. The package
// is package_id, the due date target_date and the date answered actual_date.
type TenderQueryDetails struct {
	Question string `json:"question"`
	// FirmID is the firm that asked; RaisedBy its name as Go wrote it, or
	// the PM's own words when no firm is named ("phone call from Acme").
	FirmID   string `json:"firm_id,omitempty"`
	RaisedBy string `json:"raised_by,omitempty"`
	AskedVia string `json:"asked_via"`
	// AskedOn is the Sydney day it was asked, and AskedAt the server's time
	// for one asked on the link page.
	AskedOn *string `json:"asked_on"`
	AskedAt string  `json:"asked_at,omitempty"`
	// Private: the answer goes to the asker alone, never in an addendum.
	Private       bool   `json:"private,omitempty"`
	PrivateReason string `json:"private_reason,omitempty"`
	// AnsweredIn is the addendum (its report id) that carried the answer.
	// Go's: set by the addendum's issue, never typed.
	AnsweredIn string `json:"answered_in,omitempty"`
	// DueBasis and DueTyped are Go's: how the due date was reached.
	DueBasis string `json:"due_basis,omitempty"`
	DueTyped bool   `json:"due_typed,omitempty"`
}

// TenderQuery reads a tender query's details; anything else reads as none.
func TenderQuery(c Content) TenderQueryDetails {
	var d TenderQueryDetails
	if c.Kind == KindTenderQuery {
		_ = json.Unmarshal(c.Details, &d)
	}
	return d
}

// check holds the query's own rules. An answered query was answered in an
// addendum or privately with a reason; a private one is in no addendum.
func (d TenderQueryDetails) check(c Content) error {
	if c.PackageID == "" {
		return fmt.Errorf("a tender query needs its package")
	}
	if strings.TrimSpace(d.Question) == "" || !bounded(d.Question, QueryQuestionMax) {
		return fmt.Errorf("a tender query needs its question, of at most %d characters", QueryQuestionMax)
	}
	if !bounded(d.RaisedBy, 200) || !bounded(d.PrivateReason, 300) || !bounded(d.AskedAt, 40) ||
		(d.FirmID != "" && !uuidLike(d.FirmID)) || (d.AnsweredIn != "" && !uuidLike(d.AnsweredIn)) {
		return fmt.Errorf("invalid tender query details")
	}
	if d.AskedVia != AskedViaLink && d.AskedVia != AskedViaTyped {
		return fmt.Errorf("a tender query came by the link or was typed")
	}
	if d.DueBasis != "" && d.DueBasis != DueByPeriod && d.DueBasis != DueByQuestionsClose {
		return fmt.Errorf("invalid tender query details")
	}
	if err := checkDates(d.AskedOn); err != nil {
		return err
	}
	reason := strings.TrimSpace(d.PrivateReason) != ""
	switch {
	case d.Private && !reason:
		return fmt.Errorf("a private answer needs its reason")
	case !d.Private && reason:
		return fmt.Errorf("a reason is for a private answer")
	case d.Private && d.AnsweredIn != "":
		return fmt.Errorf("a query answered in an addendum is not private")
	case c.Status == "answered" && d.AnsweredIn == "" && !d.Private:
		return fmt.Errorf("a tender query is answered in an addendum, to every tenderer; or mark it private with a reason and answer the firm alone")
	}
	return nil
}

// QueryTitle is a question's first line as the register's Subject, cut to
// fit. The whole question stays in the details.
func QueryTitle(question string) string {
	line := strings.TrimSpace(question)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	line = strings.Join(strings.Fields(line), " ")
	if r := []rune(line); len(r) > 120 {
		line = strings.TrimSpace(string(r[:119])) + "…"
	}
	return line
}
