package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/delivery"
	"sitewise/internal/reports"
)

// Tender queries, slice 4 of the tender plan (docs/plans/2026-11-26-tender-
// management.md, 3.3 item 6, 3.4, 4, 5.2, 5.3 and 5.6): a tenderer's
// question is a register row of kind tender_query on its package, numbered
// TQ-n. A firm asks on its own link page or the PM types it in; it is
// answered once, to every tenderer, when an issued addendum carries its
// answer, or privately with a reason. A firm sees only its own questions,
// and no notice, email or page names who asked. Nothing here calls Jev or
// the model; numbers, due dates and statuses are Go's.

// GuestQuestionLifetime is the most questions one firm may ask on one
// package through its link, whatever the hourly limit let through.
const GuestQuestionLifetime = 50

// QueryRefused is a query write refused, in words the screen shows.
type QueryRefused struct{ Words string }

func (e QueryRefused) Error() string { return e.Words }

// prepareQuery fills what a new typed query does not need the PM to give:
// how it came (typed: only the link page's own route writes "link"), the
// day it was asked (today), and its subject from the question's first line.
// The addendum that answers it is never typed.
func prepareQuery(c *delivery.Content) {
	var d delivery.TenderQueryDetails
	_ = json.Unmarshal(c.Details, &d)
	d.AskedVia, d.AskedAt, d.AnsweredIn, d.DueBasis, d.DueTyped = delivery.AskedViaTyped, "", "", "", false
	if d.AskedOn == nil {
		today := sydneyToday()
		d.AskedOn = &today
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = delivery.QueryTitle(d.Question)
	}
	if raw, err := json.Marshal(d); err == nil {
		c.Details = raw
	}
}

// fillQuery is what Go fills and holds on a typed or edited tender query:
// the package its tender runs on, the firm (one on that package) and its
// name, how it came and the addendum that answered it (never the
// caller's), and the due date with how it was reached. A question asked on
// the link page keeps the firm's own words and firm; a query answered in an
// issued addendum is not changed.
func (s *Store) fillQuery(ctx context.Context, tx pgx.Tx, org, project string, c *delivery.Content, before *delivery.Content, dueEdited bool) error {
	d := delivery.TenderQuery(*c)
	var was *delivery.TenderQueryDetails
	if before != nil && before.Kind == c.Kind {
		b := delivery.TenderQuery(*before)
		was = &b
	}
	pkg, err := routeToGroup(ctx, tx, org, project, c.PackageID)
	if err != nil {
		return err
	}
	c.PackageID, c.OwnerText = pkg, ""
	if was == nil || c.PackageID != before.PackageID {
		// A query is typed in while its tender is live: issued, or out to
		// tender. Before issue there is nothing to ask about; after closing a
		// question is a clarification with one firm, not a query to all.
		states, _, err := tenderStates(ctx, tx, org, project, pkg, time.Now())
		if err != nil {
			return err
		}
		if st := states[pkg]; st == nil || st.tender.Status != TenderIssued && st.tender.Status != TenderOut {
			return fmt.Errorf("%w: a tender query is added while the package is issued or out to tender", ErrInvalidDelivery)
		}
	}
	d.AskedVia, d.AskedAt, d.AnsweredIn = delivery.AskedViaTyped, "", ""
	if was != nil {
		d.AskedVia, d.AskedAt, d.AnsweredIn = was.AskedVia, was.AskedAt, was.AnsweredIn
		if was.AnsweredIn != "" {
			// Frozen with its addendum: nothing of it changes.
			if dueEdited || c.Title != before.Title || c.Status != before.Status || c.PackageID != before.PackageID || !sameDate(c.TargetDate, before.TargetDate) || !sameDate(c.ActualDate, before.ActualDate) ||
				d.Question != was.Question || d.FirmID != was.FirmID || d.RaisedBy != was.RaisedBy || !sameDate(d.AskedOn, was.AskedOn) || d.Private || d.PrivateReason != "" {
				return fmt.Errorf("%w: this query was answered in an addendum, and an issued addendum is never changed", ErrInvalidDelivery)
			}
			c.Details = before.Details
			return nil
		}
		if was.AskedVia == delivery.AskedViaLink && (d.Question != was.Question || d.FirmID != was.FirmID || !sameDate(d.AskedOn, was.AskedOn) || c.PackageID != before.PackageID) {
			return fmt.Errorf("%w: a question asked on the firm's link keeps the firm's own words; reword it in the addendum's answer", ErrInvalidDelivery)
		}
	}
	if d.FirmID != "" {
		d.FirmID = strings.ToLower(d.FirmID)
		var name string
		err := tx.QueryRow(ctx, `SELECT f.name FROM firms f WHERE f.org_id=$1::uuid AND f.id=$3::uuid AND (
 EXISTS(SELECT 1 FROM package_invitations i WHERE i.org_id=f.org_id AND i.project_id=$2::uuid AND i.package_id=$4::uuid AND i.firm_id=f.id)
 OR EXISTS(SELECT 1 FROM submissions b WHERE b.org_id=f.org_id AND b.project_id=$2::uuid AND b.package_id=$4::uuid AND b.firm_id=f.id))`, org, project, d.FirmID, pkg).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: that firm is not on this package", ErrInvalidDelivery)
		}
		if err != nil {
			return err
		}
		d.RaisedBy = clipRunes(name, 200)
	}
	if d.AskedOn == nil {
		today := sydneyToday()
		d.AskedOn = &today
	}
	if c.Status == "answered" && c.ActualDate == nil {
		today := sydneyToday()
		c.ActualDate = &today
	}
	if dueEdited {
		d.DueTyped = c.TargetDate != nil
	} else if was != nil && was.DueTyped {
		d.DueTyped = true // the screen sends the details it shows; the mark is Go's
	}
	moved := was == nil || !sameDate(was.AskedOn, d.AskedOn) || c.PackageID != before.PackageID
	switch {
	case d.DueTyped:
		d.DueBasis = ""
	case moved || dueEdited:
		if c.TargetDate, d.DueBasis, err = queryDueTx(ctx, tx, org, project, pkg, d.AskedOn, time.Now()); err != nil {
			return err
		}
	default:
		d.DueBasis = was.DueBasis
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	c.Details = raw
	// Checked again as Go holds it: a typed answered_in counted for nothing.
	if err := delivery.Validate(*c); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDelivery, err)
	}
	return nil
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// queryDueTx works out a query's due date on the caller's snapshot: the
// project's RFI response time on the Program's calendar from the day
// asked, or the package's questions-close date if earlier.
func queryDueTx(ctx context.Context, tx pgx.Tx, org, project, pkg string, askedOn *string, now time.Time) (*string, string, error) {
	terms, err := deliveryTerms(ctx, tx, org, project)
	if err != nil {
		return nil, "", err
	}
	cal, _, err := projectCalendar(ctx, tx, org, project)
	if err != nil {
		return nil, "", err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return nil, "", err
	}
	closes := ""
	if st := states[pkg]; st != nil {
		closes = st.particulars().QuestionsClose
	}
	due, basis := delivery.QueryDue(cal, askedOn, terms.Resolve().RFIDays, closes)
	return due, basis, nil
}

// queryPackages is the title of each package a tender query is on, for the
// register sheet's Package line. Read only when the register has a query.
func queryPackages(ctx context.Context, tx pgx.Tx, org, project string, items []delivery.Item) (map[string]string, error) {
	var ids []string
	for _, it := range items {
		if it.Kind == delivery.KindTenderQuery && it.PackageID != "" {
			ids = append(ids, it.PackageID)
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT id::text, title FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=ANY($3::text[])`, org, project, unique(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		out[id] = title
	}
	return out, rows.Err()
}

// queryAddenda is each issued addendum's number by report id, read only
// when a row is a tender query answered in one.
func queryAddenda(ctx context.Context, tx pgx.Tx, org, project string, items []delivery.Item) (map[string]int, error) {
	need := false
	for _, it := range items {
		if it.Kind == delivery.KindTenderQuery && delivery.TenderQuery(it.Content).AnsweredIn != "" {
			need = true
			break
		}
	}
	out := map[string]int{}
	if !need {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT id::text, addendum_no FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND kind='addendum' AND addendum_no IS NOT NULL`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// queryWords is a tender query's status as the screens show it; "" for any
// other kind.
func queryWords(c delivery.Content, addenda map[string]int) string {
	if c.Kind != delivery.KindTenderQuery {
		return ""
	}
	d := delivery.TenderQuery(c)
	switch {
	case c.Status == "withdrawn":
		return "Withdrawn"
	case c.Status == "answered" && d.AnsweredIn != "":
		if n := addenda[d.AnsweredIn]; n > 0 {
			return "Answered in " + reports.AddendumTitle(n)
		}
		return "Answered in an addendum"
	case c.Status == "answered":
		return "Answered privately"
	case d.Private:
		return "Open · private answer"
	}
	return "Open"
}

// TenderQueryRow is one query on the Tender sheet's Queries band. The firm
// is the project team's to see; it goes to no other firm.
type TenderQueryRow struct {
	ID       string `json:"id"`
	Number   int    `json:"number"`
	Label    string `json:"label"`
	Title    string `json:"title"`
	Question string `json:"question"`
	FirmID   string `json:"firm_id,omitempty"`
	FirmName string `json:"firm_name,omitempty"`
	AskedVia string `json:"asked_via"`
	AskedOn  string `json:"asked_on,omitempty"`
	// AskedAt is the server's time for a question asked on the link page.
	AskedAt  string  `json:"asked_at,omitempty"`
	Due      *string `json:"due,omitempty"`
	DueBasis string  `json:"due_basis,omitempty"`
	LateDays *int    `json:"late_days,omitempty"`
	Status   string  `json:"status"`
	Words    string  `json:"words"`
	// Private and its reason; AnsweredIn the addendum's report id and
	// Addendum its number.
	Private       bool   `json:"private,omitempty"`
	PrivateReason string `json:"private_reason,omitempty"`
	AnsweredIn    string `json:"answered_in,omitempty"`
	Addendum      int    `json:"addendum,omitempty"`
	Version       int64  `json:"version"`
	added         time.Time
}

// readTenderQueries is a package's queries in number order, with Go's due
// date, days late and status words, on the caller's snapshot.
func readTenderQueries(ctx context.Context, tx pgx.Tx, org, project, pkg string, addenda []Addendum, today string) ([]TenderQueryRow, error) {
	out := []TenderQueryRow{}
	rows, err := tx.Query(ctx, `SELECT to_jsonb(i) FROM project_delivery_items i
WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND i.package_id=$3::uuid AND i.kind='tender_query' AND i.retired_at IS NULL ORDER BY i.number`, org, project, pkg)
	if err != nil {
		return nil, err
	}
	var items []delivery.Item
	for rows.Next() {
		var raw []byte
		var it delivery.Item
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(raw, &it); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(items) == 0 {
		return out, err
	}
	cal, _, err := projectCalendar(ctx, tx, org, project)
	if err != nil {
		return nil, err
	}
	terms, err := deliveryTerms(ctx, tx, org, project)
	if err != nil {
		return nil, err
	}
	numbers := map[string]int{}
	for _, a := range addenda {
		numbers[a.ReportID] = a.Number
	}
	for _, it := range items {
		d := delivery.TenderQuery(it.Content)
		row := TenderQueryRow{ID: it.ID, Label: delivery.Label(it.Kind, intOf(it.Number)), Number: intOf(it.Number), Title: it.Title, Question: d.Question,
			FirmID: d.FirmID, FirmName: d.RaisedBy, AskedVia: d.AskedVia, AskedAt: d.AskedAt, Due: it.TargetDate, DueBasis: dueBasis(it.Content, terms.Resolve()),
			LateDays: lateDays(cal, it, today), Status: it.Status, Words: queryWords(it.Content, numbers), Private: d.Private, PrivateReason: d.PrivateReason,
			AnsweredIn: d.AnsweredIn, Addendum: numbers[d.AnsweredIn], Version: it.Version}
		if d.AskedOn != nil {
			row.AskedOn = *d.AskedOn
		}
		var p struct {
			At time.Time `json:"at"`
		}
		_ = json.Unmarshal(it.Provenance, &p)
		row.added = p.At
		out = append(out, row)
	}
	return out, nil
}

func intOf(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// withQueryHistory adds a line per query received to the sheet's history.
func withQueryHistory(h []TenderEvent, queries []TenderQueryRow) []TenderEvent {
	for _, q := range queries {
		if q.added.IsZero() {
			continue
		}
		w := q.Label + " asked"
		if q.FirmName != "" {
			w += " by " + q.FirmName
		}
		h = append(h, TenderEvent{At: q.added, Kind: "query", Words: w, FirmID: q.FirmID})
	}
	sort.SliceStable(h, func(i, j int) bool { return h[i].At.Before(h[j].At) })
	return h
}

// checkAnswerQueries holds an addendum's picked queries to what an issue
// may answer: open queries of this package, none private (a private answer
// never goes in an addendum). Wording that names a firm is the issue's
// warning (tender_names.go), not a refusal here.
func checkAnswerQueries(ctx context.Context, tx pgx.Tx, org, project, pkg string, answers []reports.AddendumAnswer) error {
	var ids []string
	for _, a := range answers {
		if a.QueryID != "" {
			ids = append(ids, a.QueryID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT i.id::text, i.number, i.status, COALESCE(i.package_id::text,''), COALESCE((i.details->>'private')::boolean, false),
 COALESCE((SELECT f.name FROM firms f WHERE f.org_id=i.org_id AND f.id::text=i.details->>'firm_id'), i.details->>'raised_by', '')
FROM project_delivery_items i WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND i.kind='tender_query' AND i.retired_at IS NULL AND i.id::text=ANY($3::text[])`, org, project, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	type query struct {
		label, status, pkg, firm string
		private                  bool
	}
	known := map[string]query{}
	for rows.Next() {
		var id string
		var n int
		var q query
		if err := rows.Scan(&id, &n, &q.status, &q.pkg, &q.private, &q.firm); err != nil {
			return err
		}
		q.label = delivery.Label(delivery.KindTenderQuery, n)
		known[id] = q
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, a := range answers {
		if a.QueryID == "" {
			continue
		}
		q, ok := known[a.QueryID]
		switch {
		case !ok || q.pkg != pkg:
			return QueryRefused{Words: "An answer points at a query that is not on this package. Take it out of the addendum."}
		case q.private:
			return QueryRefused{Words: q.label + " is marked private: its answer goes to that firm alone, never in an addendum."}
		case q.status != "open":
			return QueryRefused{Words: q.label + " is no longer open. Take it out of the addendum."}
		}
	}
	return nil
}

// answerQueriesTx marks each query an issued addendum answers: Answered,
// on the issue's day, with the addendum's report id. It runs inside the
// issue's transaction, so a query is answered exactly when its addendum is
// issued. A query that is no longer open stops the issue.
func answerQueriesTx(ctx context.Context, tx pgx.Tx, s *Store, org, project, report, actor, today string, answers []reports.AddendumAnswer) error {
	n := 0
	for _, a := range answers {
		if a.QueryID == "" {
			continue
		}
		tag, err := tx.Exec(ctx, `UPDATE project_delivery_items SET status='answered', actual_date=$5::date,
 details=details || jsonb_build_object('answered_in',$4::text),
 provenance=provenance || jsonb_build_object('last_edited_by',$6::text,'last_edited_at',now(),'status_history',
  COALESCE(provenance->'status_history','[]'::jsonb) || jsonb_build_array(jsonb_build_object('from_kind','tender_query','from','open','kind','tender_query','status','answered','actor',$6::text,'at',now()))),
 version=version+1
WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND kind='tender_query' AND status='open' AND retired_at IS NULL`, org, project, a.QueryID, report, today, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("%w: a query changed while the dialog was open", ErrConflict)
		}
		n++
	}
	if n == 0 {
		return nil
	}
	return deliveryEventTx(ctx, tx, s, org, project)
}

// deliveryEventTx bumps the register's revision and tells open screens, on
// the caller's transaction.
func deliveryEventTx(ctx context.Context, tx pgx.Tx, s *Store, org, project string) error {
	if err := BumpRevision(ctx, tx, org, project, "delivery"); err != nil {
		return err
	}
	revisions, err := readRevisions(ctx, tx, org, project)
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"project_id": project, "revision": revisions.Delivery})
	_, err = appendEvent(ctx, s.q.WithTx(tx), org, "delivery", "", string(payload))
	return err
}

// GuestQuestions is the Questions section of a firm's link page: whether a
// question is taken now, and the firm's own questions. It never holds
// another firm's question.
type GuestQuestions struct {
	// Open: a question is taken now. Closed says why not, when the firm is
	// to be told ("Questions closed on Monday 1 December.").
	Open   bool   `json:"open"`
	Closed string `json:"closed,omitempty"`
	// ClosesOn is the last day for questions, "" when there is none.
	ClosesOn string       `json:"closes_on,omitempty"`
	Max      int          `json:"max"`
	Asked    []GuestAsked `json:"asked"`
}

// GuestAsked is one of the firm's own questions as its page shows it:
// "sent", "answered" (in Addendum N), "answered_privately" or "withdrawn".
type GuestAsked struct {
	Question string    `json:"question"`
	AskedAt  time.Time `json:"asked_at"`
	State    string    `json:"state"`
	Addendum int       `json:"addendum,omitempty"`
}

// questionState is whether a link's firm may ask now, on the tender its
// link answers to.
type questionState struct {
	pkg      string // the tender's package (the group's, when combined)
	declined bool
	open     bool
	closed   string
	closesOn string
}

// guestQuestionState works out whether a question is taken now: only while
// the package is out to tender (released, before closing, not awarded), to
// a firm that has not declined, up to the end of the questions-close day.
func guestQuestionState(ctx context.Context, tx pgx.Tx, g GuestGrant, now time.Time) (questionState, error) {
	var qs questionState
	pkg, err := routeToGroup(ctx, tx, g.OrgID, g.ProjectID, g.PackageID)
	if err != nil {
		return qs, err
	}
	qs.pkg = pkg
	states, _, err := tenderStates(ctx, tx, g.OrgID, g.ProjectID, pkg, now)
	if err != nil {
		return qs, err
	}
	st := states[pkg]
	if st == nil {
		return qs, nil
	}
	for _, f := range st.firms {
		if f.FirmID == g.FirmID && f.DeclinedAt != nil {
			qs.declined = true
			return qs, nil
		}
	}
	if st.tender.Status != TenderOut {
		return qs, nil
	}
	qs.closesOn = st.particulars().QuestionsClose
	if qs.closesOn != "" && SydneyDate(now) > qs.closesOn {
		if day, err := time.Parse("2006-01-02", qs.closesOn); err == nil {
			qs.closed = "Questions closed on " + day.Format("Monday 2 January") + "."
		}
		return qs, nil
	}
	qs.open = true
	return qs, nil
}

// guestQuestions is the Questions section for a package link, nil when the
// page shows none: a declined firm, or a tender taking no question with
// none asked.
func guestQuestions(ctx context.Context, tx pgx.Tx, g GuestGrant, now time.Time) (*GuestQuestions, error) {
	qs, err := guestQuestionState(ctx, tx, g, now)
	if err != nil || qs.declined {
		return nil, err
	}
	out := &GuestQuestions{Open: qs.open, Closed: qs.closed, ClosesOn: qs.closesOn, Max: delivery.QueryQuestionMax, Asked: []GuestAsked{}}
	// Only this firm's own, and only those it typed here: the firm, the
	// package and the kind all come from the grant, never the request.
	rows, err := tx.Query(ctx, `SELECT i.details->>'question', COALESCE(i.details->>'asked_at',''), i.status, COALESCE(i.details->>'answered_in',''),
 COALESCE((SELECT r.addendum_no FROM reports r WHERE r.org_id=i.org_id AND r.project_id=i.project_id AND r.kind='addendum' AND r.id::text=i.details->>'answered_in'), 0)
FROM project_delivery_items i WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND i.package_id=$3::uuid AND i.kind='tender_query' AND i.retired_at IS NULL
 AND i.details->>'firm_id'=$4 AND i.details->>'asked_via'='link' ORDER BY i.number`, g.OrgID, g.ProjectID, qs.pkg, g.FirmID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a GuestAsked
		var at, status, answered string
		if err := rows.Scan(&a.Question, &at, &status, &answered, &a.Addendum); err != nil {
			return nil, err
		}
		a.AskedAt, _ = time.Parse(time.RFC3339, at)
		switch {
		case status == "withdrawn":
			a.State = "withdrawn"
		case status == "answered" && answered != "":
			a.State = "answered"
		case status == "answered":
			a.State = "answered_privately"
		default:
			a.State = "sent"
		}
		out.Asked = append(out.Asked, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !out.Open && out.Closed == "" && len(out.Asked) == 0 {
		return nil, nil
	}
	return out, nil
}

// CleanQuestion is a question as it is kept: plain text, trimmed, with no
// control character but a line break. ok is false when nothing is left or
// it is longer than delivery.QueryQuestionMax.
func CleanQuestion(s string) (string, bool) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		// Control characters, and the bidirectional overrides and isolates
		// that can make text read other than it is stored.
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 || r == 0xfeff || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	return s, s != "" && len([]rune(s)) <= delivery.QueryQuestionMax
}

// AskGuestQuestion records a firm's question from its link page as a tender
// query on that link's package and firm, with the server's time, in one
// transaction under the project lock. The package and the firm come from
// the grant, never from the request. The grant is checked again under the
// lock (ErrGuestGone); a declined firm, a tender not out to tender, a
// question after questions close and a link past its lifetime of questions
// are refused (QueryRefused). The write carries no change mark, so no
// member's Undo removes a firm's question: the PM withdraws it.
func (s *Store) AskGuestQuestion(ctx context.Context, g GuestGrant, question string, now time.Time) (GuestAsked, error) {
	question, ok := CleanQuestion(question)
	if g.Kind != GuestPackage || !ok {
		return GuestAsked{}, ErrInvalidInput
	}
	tx, err := s.pool.Pool.Begin(ctx)
	if err != nil {
		return GuestAsked{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, g.OrgID, g.ProjectID); err != nil {
		return GuestAsked{}, err
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT g.id::text FROM guest_grants g WHERE g.org_id=$1::uuid AND g.id=$3::uuid AND `+liveGrantSQL+` FOR SHARE OF g`, g.OrgID, now, g.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return GuestAsked{}, ErrGuestGone
	}
	if err != nil {
		return GuestAsked{}, err
	}
	qs, err := guestQuestionState(ctx, tx, g, now)
	if err != nil {
		return GuestAsked{}, err
	}
	switch {
	case qs.closed != "":
		return GuestAsked{}, QueryRefused{Words: qs.closed}
	case !qs.open:
		return GuestAsked{}, QueryRefused{Words: "Questions are not open on this tender."}
	}
	var asked int
	var firm string
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM project_delivery_items i WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND i.package_id=$3::uuid AND i.kind='tender_query'
  AND i.details->>'firm_id'=$4 AND i.details->>'asked_via'='link'),
 COALESCE((SELECT name FROM firms WHERE org_id=$1::uuid AND id::text=$4), '')`, g.OrgID, g.ProjectID, qs.pkg, g.FirmID).Scan(&asked, &firm); err != nil {
		return GuestAsked{}, err
	}
	if firm == "" {
		return GuestAsked{}, ErrGuestGone
	}
	if asked >= GuestQuestionLifetime {
		return GuestAsked{}, QueryRefused{Words: fmt.Sprintf("This link has asked its %d questions. Contact the person who sent it.", GuestQuestionLifetime)}
	}
	today := SydneyDate(now)
	due, basis, err := queryDueTx(ctx, tx, g.OrgID, g.ProjectID, qs.pkg, &today, now)
	if err != nil {
		return GuestAsked{}, err
	}
	number, err := nextNumber(ctx, tx, g.OrgID, g.ProjectID, delivery.KindTenderQuery)
	if err != nil {
		return GuestAsked{}, err
	}
	c := delivery.Content{Kind: delivery.KindTenderQuery, Title: delivery.QueryTitle(question), Status: "open", PackageID: qs.pkg, TargetDate: due}
	c.Details, _ = json.Marshal(delivery.TenderQueryDetails{Question: question, FirmID: g.FirmID, RaisedBy: clipRunes(firm, 200), AskedVia: delivery.AskedViaLink,
		AskedOn: &today, AskedAt: now.UTC().Format(time.RFC3339), DueBasis: basis})
	if err := delivery.Validate(c); err != nil {
		return GuestAsked{}, ErrInvalidInput
	}
	provenance, _ := json.Marshal(map[string]any{"guest": g.ID, "at": now, "initial_status": "open"})
	if _, err := tx.Exec(ctx, `INSERT INTO project_delivery_items(org_id,id,project_id,kind,title,target_date,status,package_id,details,origin,review_status,provenance,number)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::text::date,'open',$7::uuid,$8::jsonb,'user','accepted_for_planning',$9::jsonb,$10)`,
		g.OrgID, newID(), g.ProjectID, c.Kind, c.Title, c.TargetDate, qs.pkg, c.Details, provenance, number); err != nil {
		return GuestAsked{}, err
	}
	if err := deliveryEventTx(ctx, tx, s, g.OrgID, g.ProjectID); err != nil {
		return GuestAsked{}, err
	}
	// The Tender sheet lists it without a reload.
	if err := invitationEvent(ctx, tx, s, g.OrgID, g.ProjectID, qs.pkg, "query"); err != nil {
		return GuestAsked{}, err
	}
	return GuestAsked{Question: question, AskedAt: now, State: "sent"}, tx.Commit(ctx)
}

// redateQueriesTx works out again the due date of each open query on a
// package whose closing has just moved (an addendum's extension moves the
// default questions close with it). A date the PM typed is kept; so is a
// date that does not change. It runs in the issue's transaction.
func redateQueriesTx(ctx context.Context, tx pgx.Tx, s *Store, org, project, pkg string, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id::text, details->>'asked_on', to_char(target_date,'YYYY-MM-DD'), COALESCE(details->>'due_basis','')
FROM project_delivery_items WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND kind='tender_query' AND status='open' AND retired_at IS NULL
 AND NOT COALESCE((details->>'due_typed')::boolean, false) ORDER BY number`, org, project, pkg)
	if err != nil {
		return err
	}
	type open struct {
		id, basis  string
		asked, due *string
	}
	var list []open
	for rows.Next() {
		var q open
		if err := rows.Scan(&q.id, &q.asked, &q.due, &q.basis); err != nil {
			rows.Close()
			return err
		}
		list = append(list, q)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(list) == 0 {
		return err
	}
	changed := false
	for _, q := range list {
		due, basis, err := queryDueTx(ctx, tx, org, project, pkg, q.asked, now)
		if err != nil {
			return err
		}
		if sameDate(due, q.due) && basis == q.basis {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE project_delivery_items SET target_date=$4::text::date, details=details || jsonb_build_object('due_basis',$5::text), version=version+1
WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid`, org, project, q.id, due, basis); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return deliveryEventTx(ctx, tx, s, org, project)
}
