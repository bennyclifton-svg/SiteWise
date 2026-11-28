package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/files"
	"sitewise/internal/program"
	"sitewise/internal/proposals"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
)

// Addenda, slice 3 of the tender plan (docs/plans/2026-11-26-tender-
// management.md, 3.3 items 6 and 9, 4, 5.2 to 5.6): a numbered notice to
// every tenderer not declined, drafted with up to three parts (answers the
// PM types, filed documents, a new closing), numbered per package and
// frozen on issue, and sent to every live firm in one transaction. There is
// no per-firm addendum. Nothing here calls Jev or the model: which addenda
// a tender acknowledges is Go's cited-number rule and the PM's tick.

// AddendumTemplate names the notice's fixed layout; it is Go's, not a
// knowledge template.
const AddendumTemplate = "tpl.addendum"

// Draft limits.
const (
	AddendumMaxAnswers   = 50
	AddendumQuestionMax  = 2000
	AddendumAnswerMax    = 4000
	AddendumMaxDocuments = 100
	// AddendumWarnDays: an addendum inside this many working days of
	// closing is warned, and an extension by as many offered.
	AddendumWarnDays = 5
)

var (
	// ErrAddendumNotOut: an addendum is drafted and issued only while the
	// tender is out to tender (released, before closing, not awarded). An
	// extension after closing is refused, so no figure already opened is
	// held again (tender plan, section 11).
	ErrAddendumNotOut = errors.New("the tender is not out to tender")
	// ErrAddendumIssued: an issued addendum is frozen.
	ErrAddendumIssued = errors.New("this addendum is issued")
	// ErrAddendumEmpty: an addendum carries an answer, a document or a new closing.
	ErrAddendumEmpty = errors.New("an addendum needs an answer, a document or a new closing")
	// ErrAddendumEarlier: an addendum extends the closing; it never brings it forward.
	ErrAddendumEarlier = errors.New("an addendum extends the closing, it does not bring it forward")
	// ErrAddendumClosingAfterTender: a package released with no closing
	// gets none by addendum once a tender is in, since its figures are
	// already open and are never held again.
	ErrAddendumClosingAfterTender = errors.New("a closing cannot be set once a tender is in")
)

// addendumParts is reports.addendum_parts: the draft's answers and
// documents, and once issued the firms it went to and the closing it
// replaced.
type addendumParts struct {
	Answers      []reports.AddendumAnswer `json:"answers"`
	DocumentIDs  []string                 `json:"document_ids"`
	SentTo       []string                 `json:"sent_to,omitempty"`
	ClosesBefore *time.Time               `json:"closes_before,omitempty"`
	// NamesChecked is the PM's override of the name warning, set by the issue.
	NamesChecked *NamesChecked `json:"names_checked,omitempty"`
}

// AddendumDocument is one document an addendum carries, as the sheet shows it.
type AddendumDocument struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Revision string `json:"revision"`
	// Superseded: a later revision has been filed since.
	Superseded bool `json:"superseded,omitempty"`
}

// Addendum is one addendum on the sheet: a draft (Number 0) or issued.
type Addendum struct {
	ReportID  string                   `json:"report_id"`
	Number    int                      `json:"number,omitempty"`
	Status    string                   `json:"status"`
	Title     string                   `json:"title"`
	IssuedAt  *time.Time               `json:"issued_at,omitempty"`
	VersionID string                   `json:"version_id,omitempty"`
	Answers   []reports.AddendumAnswer `json:"answers"`
	Documents []AddendumDocument       `json:"documents"`
	// ClosesAt is the closing it sets, nil when it leaves the closing;
	// ClosesBefore the closing it replaced (issued only).
	ClosesAt     *time.Time `json:"closes_at,omitempty"`
	ClosesBefore *time.Time `json:"closes_before,omitempty"`
	// Contents is "1 answer · 2 documents · new closing".
	Contents string `json:"contents"`
	// Recipients is how many firms it went to; OpenedBy how many of them
	// opened their link after it was issued.
	Recipients int   `json:"recipients"`
	OpenedBy   int   `json:"opened_by"`
	Version    int64 `json:"version"`
	// NameWarnings (a draft): the firms on the package its answers name.
	// The PM checks the wording before Issue. NamesChecked (issued): who
	// checked it and when.
	NameWarnings []string      `json:"name_warnings,omitempty"`
	NamesChecked *NamesChecked `json:"names_checked,omitempty"`
	parts        addendumParts
}

// TendererAddendum is one firm's standing against one issued addendum:
// "acknowledged" (its tender cites it, or the PM ticked it), "to_check"
// (its tender came after the addendum, or the package has closed, and it
// does not acknowledge it), "after_tender" (issued after its tender came,
// before closing), "opened" or "not_opened"
// (no tender yet: whether it opened its link since), "not_sent" (declined,
// or invited after it went).
type TendererAddendum struct {
	ReportID string `json:"report_id"`
	Number   int    `json:"number"`
	State    string `json:"state"`
	Source   string `json:"source,omitempty"`
}

// AddendumWindow is the warning inside AddendumWarnDays working days of
// closing: how many are left, and the closing an extension would set.
type AddendumWindow struct {
	WorkingDaysLeft int       `json:"working_days_left"`
	ExtendTo        time.Time `json:"extend_to"`
}

// AddendumWindowAt is the warning for an addendum issued at now on a
// tender closing at closes: inside is true when fewer than
// AddendumWarnDays working days (Monday to Friday, Sydney) run from today
// to the closing day. The extension is AddendumWarnDays working days past
// the closing day, at the same time of day.
func AddendumWindowAt(closes, now time.Time) (AddendumWindow, bool) {
	loc := SydneyLocation()
	today, day := now.In(loc).Format("2006-01-02"), closes.In(loc).Format("2006-01-02")
	left := 0
	for k := 1; k <= AddendumWarnDays; k++ {
		d, ok := program.BusinessDayAfter(program.Calendar{}, today, k)
		if !ok || d > day {
			break
		}
		left = k
	}
	if left >= AddendumWarnDays {
		return AddendumWindow{}, false
	}
	to, ok := program.BusinessDayAfter(program.Calendar{}, day, AddendumWarnDays)
	if !ok {
		return AddendumWindow{}, false
	}
	at, err := SydneyClosing(to, closes.In(loc).Format("15:04"))
	if err != nil {
		return AddendumWindow{}, false
	}
	return AddendumWindow{WorkingDaysLeft: left, ExtendTo: at}, true
}

type acknowledgement struct {
	acknowledged bool
	source       string
}

// readAddenda loads every addendum of the states' packages, and every
// acknowledgement of their tenders, on the caller's snapshot.
func readAddenda(ctx context.Context, tx pgx.Tx, org, project, pkg string, states map[string]*tenderState) error {
	rows, err := tx.Query(ctx, `SELECT r.package_id::text, r.id::text, COALESCE(r.addendum_no, 0), r.title, r.closes_at_after, r.addendum_parts, r.version,
 COALESCE(v.id::text, ''), v.issued_at
FROM reports r LEFT JOIN report_versions v ON v.org_id=r.org_id AND v.report_id=r.id AND v.status='issued'
WHERE r.org_id=$1::uuid AND r.project_id=$2::uuid AND r.kind='addendum' AND ($3='' OR r.package_id::text=$3)
ORDER BY r.package_id, r.addendum_no NULLS LAST, r.id`, org, project, pkg)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p string
		var a Addendum
		var raw []byte
		if err := rows.Scan(&p, &a.ReportID, &a.Number, &a.Title, &a.ClosesAt, &raw, &a.Version, &a.VersionID, &a.IssuedAt); err != nil {
			rows.Close()
			return err
		}
		st := states[p]
		if st == nil {
			continue
		}
		_ = json.Unmarshal(raw, &a.parts)
		a.Answers = a.parts.Answers
		if a.Answers == nil {
			a.Answers = []reports.AddendumAnswer{}
		}
		if a.parts.DocumentIDs == nil {
			a.parts.DocumentIDs = []string{}
		}
		a.Documents = []AddendumDocument{}
		for _, id := range a.parts.DocumentIDs {
			a.Documents = append(a.Documents, AddendumDocument{ID: id})
		}
		a.ClosesBefore, a.NamesChecked = a.parts.ClosesBefore, a.parts.NamesChecked
		a.Contents = addendumContents(a)
		if a.Number > 0 && a.IssuedAt != nil {
			a.Status = "issued"
			a.Recipients = len(a.parts.SentTo)
			st.addenda = append(st.addenda, a)
		} else {
			a.Status, a.Number = "draft", 0
			draft := a
			st.draft = &draft
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT s.package_id::text, a.submission_id::text, a.report_id::text, a.acknowledged, a.source
FROM tender_acknowledgements a JOIN submissions s ON s.org_id=a.org_id AND s.id=a.submission_id
WHERE a.org_id=$1::uuid AND a.project_id=$2::uuid AND ($3='' OR s.package_id::text=$3)`, org, project, pkg)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p, sub, rep string
		var ack acknowledgement
		if err := rows.Scan(&p, &sub, &rep, &ack.acknowledged, &ack.source); err != nil {
			return err
		}
		if st := states[p]; st != nil {
			if st.acks[sub] == nil {
				st.acks[sub] = map[string]acknowledgement{}
			}
			st.acks[sub][rep] = ack
		}
	}
	return rows.Err()
}

// addendumContents is "1 answer · 2 documents · new closing".
func addendumContents(a Addendum) string {
	var parts []string
	if n := len(a.Answers); n > 0 {
		parts = append(parts, countWords(n, "answer"))
	}
	if n := len(a.parts.DocumentIDs); n > 0 {
		parts = append(parts, countWords(n, "document"))
	}
	if a.ClosesAt != nil {
		parts = append(parts, "new closing")
	}
	if len(parts) == 0 {
		return "Nothing yet"
	}
	return strings.Join(parts, " · ")
}

// settleAddenda works out who opened each addendum, each firm's standing
// against each, and which addenda each lodged tender misses.
func (st *tenderState) settleAddenda() {
	st.missing = map[string][]int{}
	st.tender.AddendaToCheck = 0
	opened := map[string]*time.Time{}
	for _, f := range st.firms {
		opened[f.FirmID] = f.OpenedAt
	}
	for i := range st.addenda {
		a := &st.addenda[i]
		a.OpenedBy = 0
		for _, firm := range a.parts.SentTo {
			if o := opened[firm]; o != nil && o.After(*a.IssuedAt) {
				a.OpenedBy++
			}
		}
	}
	// Once the package has closed, an addendum issued after a firm's
	// tender came is to check too: the firm may not have lodged again for
	// it (D12, the orchestrator's provisional ruling, to confirm with the
	// owner). Before closing it is only "after_tender": the firm may yet.
	closed := st.tender.ReleasedAt != nil && st.tender.ClosesAt != nil && (st.tender.Status == TenderClosed || st.tender.Status == TenderAwarded)
	due := func(a Addendum, lodged time.Time) bool { return closed || a.IssuedAt.Before(lodged) }
	// Every lodged tender, on time or late: an addendum due and not
	// acknowledged is to check on its own cell.
	for sub, l := range st.lodged {
		for _, a := range st.addenda {
			if due(a, l.at) && !st.acks[sub][a.ReportID].acknowledged {
				st.missing[sub] = append(st.missing[sub], a.Number)
			}
		}
	}
	for i := range st.firms {
		f := &st.firms[i]
		f.Addenda = []TendererAddendum{}
		tendered := f.SubmissionID != "" && f.subStatus != SubmissionWithdrawn
		toCheck := false
		for _, a := range st.addenda {
			ta := TendererAddendum{ReportID: a.ReportID, Number: a.Number}
			switch {
			case tendered && st.acks[f.SubmissionID][a.ReportID].acknowledged:
				ta.State, ta.Source = "acknowledged", st.acks[f.SubmissionID][a.ReportID].source
			case tendered && due(a, *f.TenderedAt):
				ta.State, toCheck = "to_check", true
				if ack, ok := st.acks[f.SubmissionID][a.ReportID]; ok {
					ta.Source = ack.source
				}
			case tendered:
				ta.State = "after_tender"
			case !containsString(a.parts.SentTo, f.FirmID):
				ta.State = "not_sent"
			case f.OpenedAt != nil && f.OpenedAt.After(*a.IssuedAt):
				ta.State = "opened"
			default:
				ta.State = "not_opened"
			}
			f.Addenda = append(f.Addenda, ta)
		}
		if toCheck {
			st.tender.AddendaToCheck++
		}
	}
}

// addendumDocuments fills each addendum's documents with their identity
// as the repository shows it (corrections win), and whether a later
// revision has been filed since. A document deleted since keeps its id only.
func addendumDocuments(ctx context.Context, tx pgx.Tx, org, project string, list []*Addendum) error {
	var ids []string
	for _, a := range list {
		ids = append(ids, a.parts.DocumentIDs...)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT d.id::text,
 COALESCE(NULLIF((SELECT value FROM decisions k WHERE k.org_id=d.org_id AND k.document_id=d.id AND k.field='number'),''),d.document_number,''),
 COALESCE(NULLIF((SELECT value FROM decisions k WHERE k.org_id=d.org_id AND k.document_id=d.id AND k.field='title'),''),d.filename),
 COALESCE(NULLIF((SELECT value FROM decisions k WHERE k.org_id=d.org_id AND k.document_id=d.id AND k.field='revision'),''),d.revision,''),
 EXISTS(SELECT 1 FROM supersessions s WHERE s.org_id=d.org_id AND s.prior_document_id=d.id)
FROM documents d WHERE d.org_id=$1::uuid AND d.project_id=$2::uuid AND d.id::text=ANY($3::text[])`, org, project, lower(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	known := map[string]AddendumDocument{}
	for rows.Next() {
		var d AddendumDocument
		if err := rows.Scan(&d.ID, &d.Number, &d.Title, &d.Revision, &d.Superseded); err != nil {
			return err
		}
		known[d.ID] = d
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, a := range list {
		for i, d := range a.Documents {
			if k, ok := known[strings.ToLower(d.ID)]; ok {
				a.Documents[i] = k
			}
		}
	}
	return nil
}

// AddendumDraft is a draft's write. A nil part is left as it is; Merge (a
// POST, chat's draft) adds answers and documents to an open draft instead
// of replacing them.
type AddendumDraft struct {
	Answers     *[]reports.AddendumAnswer
	DocumentIDs *[]string
	// SetCloses: ClosesAt is the closing to carry (nil: none).
	SetCloses bool
	ClosesAt  *time.Time
	Merge     bool
	// Version, when above zero, is the draft's version the PM saw.
	Version int64
}

// tenderOut reads a package's tender for an addendum write under the
// caller's lock: the package (its group's, when combined) must be out to
// tender now.
func tenderOut(ctx context.Context, tx pgx.Tx, org, project, pkg string, now time.Time) (*tenderState, error) {
	pkg, err := routeToGroup(ctx, tx, org, project, pkg)
	if err != nil {
		return nil, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return nil, err
	}
	st := states[pkg]
	if st == nil {
		return nil, ErrNotFound
	}
	if st.tender.Status != TenderOut {
		return st, ErrAddendumNotOut
	}
	return st, nil
}

// SaveAddendumDraft writes a package's draft addendum: rep "" makes the
// one draft or, with Merge, adds to it; a report id edits that draft. An
// issued addendum is refused (ErrAddendumIssued), and so is any write once
// the tender is not out to tender.
func (s *Store) SaveAddendumDraft(ctx context.Context, org, project, pkg, rep string, in AddendumDraft, now time.Time) (Addendum, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || rep != "" && !validUUID(rep) {
		return Addendum{}, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Addendum{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return Addendum{}, err
	}
	if rep != "" {
		if err := refuseIssuedAddendum(ctx, tx, org, project, rep); err != nil {
			return Addendum{}, err
		}
	}
	st, err := tenderOut(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Addendum{}, err
	}
	draft := st.draft
	if rep != "" && (draft == nil || draft.ReportID != strings.ToLower(rep)) {
		return Addendum{}, ErrNotFound
	}
	if draft != nil && in.Version > 0 && in.Version != draft.Version {
		return Addendum{}, ErrVersionConflict
	}
	parts := addendumParts{Answers: []reports.AddendumAnswer{}, DocumentIDs: []string{}}
	var closes *time.Time
	if draft != nil {
		parts, closes = draft.parts, draft.ClosesAt
	}
	if in.Answers != nil {
		if in.Merge {
			parts.Answers = append(append([]reports.AddendumAnswer{}, parts.Answers...), *in.Answers...)
		} else {
			parts.Answers = append([]reports.AddendumAnswer{}, *in.Answers...)
		}
	}
	if in.DocumentIDs != nil {
		if in.Merge {
			parts.DocumentIDs = unique(append(append([]string{}, parts.DocumentIDs...), lower(*in.DocumentIDs)...))
		} else {
			parts.DocumentIDs = lower(*in.DocumentIDs)
		}
	}
	if in.SetCloses {
		closes = in.ClosesAt
	}
	if parts.Answers, err = cleanAnswers(parts.Answers); err != nil {
		return Addendum{}, err
	}
	if err := checkAddendumParts(ctx, tx, org, project, st, parts, closes, now); err != nil {
		return Addendum{}, err
	}
	if in.Merge && len(parts.Answers) == 0 && len(parts.DocumentIDs) == 0 && closes == nil {
		return Addendum{}, ErrAddendumEmpty
	}
	raw, _ := json.Marshal(parts)
	if draft == nil {
		if _, err := tx.Exec(ctx, `INSERT INTO reports (org_id,id,project_id,kind,package_id,title,addendum_parts,closes_at_after) VALUES ($1::uuid,$2::uuid,$3::uuid,'addendum',$4::uuid,'Addendum (draft)',$5::jsonb,$6)`,
			org, newID(), project, st.pkg, string(raw), closes); err != nil {
			return Addendum{}, err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE reports SET addendum_parts=$3::jsonb, closes_at_after=$4, version=version+1, updated_at=$5 WHERE org_id=$1::uuid AND id=$2::uuid AND addendum_no IS NULL`,
		org, draft.ReportID, string(raw), closes, now); err != nil {
		return Addendum{}, err
	}
	if err := invitationEvent(ctx, tx, s, org, project, st.pkg, "addendum"); err != nil {
		return Addendum{}, err
	}
	out, err := readDraftTx(ctx, tx, org, project, st.pkg, now)
	if err != nil {
		return Addendum{}, err
	}
	return out, tx.Commit(ctx)
}

// readDraftTx is the package's draft addendum as just written.
func readDraftTx(ctx context.Context, tx pgx.Tx, org, project, pkg string, now time.Time) (Addendum, error) {
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Addendum{}, err
	}
	st := states[pkg]
	if st == nil || st.draft == nil {
		return Addendum{}, ErrNotFound
	}
	if err := addendumDocuments(ctx, tx, org, project, []*Addendum{st.draft}); err != nil {
		return Addendum{}, err
	}
	return *st.draft, nil
}

// refuseIssuedAddendum is ErrAddendumIssued for an issued addendum of the
// project, ErrNotFound for a report that is no addendum of it.
func refuseIssuedAddendum(ctx context.Context, tx pgx.Tx, org, project, rep string) error {
	var issued bool
	err := tx.QueryRow(ctx, `SELECT addendum_no IS NOT NULL FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND kind='addendum'`, org, project, rep).Scan(&issued)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if issued {
		return ErrAddendumIssued
	}
	return nil
}

// cleanAnswers trims each answer and refuses one without both a question
// and an answer, or past the limits.
func cleanAnswers(list []reports.AddendumAnswer) ([]reports.AddendumAnswer, error) {
	if len(list) > AddendumMaxAnswers {
		return nil, fmt.Errorf("%w: an addendum answers at most %d questions", ErrInvalidInput, AddendumMaxAnswers)
	}
	out := make([]reports.AddendumAnswer, 0, len(list))
	picked := map[string]bool{}
	for _, a := range list {
		q, ans := strings.TrimSpace(a.Question), strings.TrimSpace(a.Answer)
		switch {
		case q == "" || ans == "":
			return nil, fmt.Errorf("%w: give each answer its question and its answer", ErrInvalidInput)
		case len([]rune(q)) > AddendumQuestionMax || len([]rune(ans)) > AddendumAnswerMax:
			return nil, fmt.Errorf("%w: keep a question to %d characters and an answer to %d", ErrInvalidInput, AddendumQuestionMax, AddendumAnswerMax)
		}
		id := strings.ToLower(strings.TrimSpace(a.QueryID))
		if id != "" && (!validUUID(id) || picked[id]) {
			return nil, fmt.Errorf("%w: a query is answered once in an addendum", ErrInvalidInput)
		}
		picked[id] = id != ""
		out = append(out, reports.AddendumAnswer{Question: q, Answer: ans, QueryID: id})
	}
	return out, nil
}

// checkAddendumParts holds a draft to what an issue would send: filed
// documents of this project, none sealed, at most AddendumMaxDocuments; a
// closing in the future and later than the one in force.
func checkAddendumParts(ctx context.Context, tx pgx.Tx, org, project string, st *tenderState, parts addendumParts, closes *time.Time, now time.Time) error {
	if len(parts.DocumentIDs) > AddendumMaxDocuments {
		return fmt.Errorf("%w: an addendum issues at most %d documents", ErrInvalidInput, AddendumMaxDocuments)
	}
	if _, err := sentDocuments(ctx, tx, org, project, parts.DocumentIDs, false); err != nil {
		return err
	}
	if err := refuseSealed(ctx, tx, org, project, parts.DocumentIDs, now); err != nil {
		return err
	}
	if err := refuseCommercial(ctx, tx, org, project, parts.DocumentIDs); err != nil {
		return err
	}
	if err := checkAnswerQueries(ctx, tx, org, project, st.pkg, parts.Answers); err != nil {
		return err
	}
	if closes != nil {
		if !closes.After(now) {
			return ErrTenderClosingPast
		}
		if c := st.tender.ClosesAt; c != nil && !closes.After(*c) {
			return ErrAddendumEarlier
		}
		// Released with no closing, nothing was held: a tender already in
		// is open to the PM. A closing set now would hold it again.
		if st.tender.ClosesAt == nil && len(st.lodged) > 0 {
			return ErrAddendumClosingAfterTender
		}
	}
	return nil
}

// DiscardAddendumDraft deletes a package's draft addendum. An issued one
// is refused.
func (s *Store) DiscardAddendumDraft(ctx context.Context, org, project, pkg, rep string) error {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(rep) {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return err
	}
	if err := refuseIssuedAddendum(ctx, tx, org, project, rep); err != nil {
		return err
	}
	group, err := routeToGroup(ctx, tx, org, project, pkg)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND package_id=$4::uuid AND kind='addendum' AND addendum_no IS NULL`, org, project, rep, group)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := invitationEvent(ctx, tx, s, org, project, group, "addendum"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AddendumNotice is what the caller writes each firm's message from,
// inside the issue's transaction once the number is known.
type AddendumNotice struct {
	Number       int
	Title        string
	PackageID    string
	PackageTitle string
	// Request is the issued request's kind, "rfp" or "rft" (its wording).
	Request string
	// ClosesAt is the closing in force after the addendum (nil: none);
	// Extended says the addendum moved it.
	ClosesAt    *time.Time
	Extended    bool
	DocumentIDs []string
	// PDF is the frozen notice, attached to every message.
	PDF     OutboundFile
	Targets []ReleaseTarget
}

// AddendumMessages writes one message per target firm.
type AddendumMessages func(AddendumNotice) ([]Outbound, error)

// IssueAddendum issues a package's draft addendum in one transaction under
// the project lock: the next number on the package, the frozen notice and
// its PDF, the extension when it carries one (the closing in force moves,
// and held figures stay held until the new closing), and one message per
// firm not declined, To that firm alone (checkFirmMessages), or nothing.
// It is refused once the tender is not out to tender, for an empty draft,
// and for a firm with no email. Wording that names a firm on the package is
// refused (AddendumNamesFirms) unless namesChecked, the PM's own tick in
// the Issue dialog, which is then recorded on the addendum.
func (s *Store) IssueAddendum(ctx context.Context, org, project, pkg, rep, actor string, namesChecked bool, now time.Time, blobs *files.Store, build AddendumMessages) (Addendum, []MailMessage, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(rep) || !validUUID(actor) {
		return Addendum{}, nil, ErrNotFound
	}
	if blobs == nil || build == nil {
		return Addendum{}, nil, errors.New("no file store")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Addendum{}, nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return Addendum{}, nil, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return Addendum{}, nil, err
	}
	if err := refuseIssuedAddendum(ctx, tx, org, project, rep); err != nil {
		return Addendum{}, nil, err
	}
	var archived bool
	var projectName string
	if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, name FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&archived, &projectName); err != nil {
		return Addendum{}, nil, err
	}
	if archived {
		return Addendum{}, nil, ErrProjectArchived
	}
	st, err := tenderOut(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Addendum{}, nil, err
	}
	d := st.draft
	if d == nil || d.ReportID != strings.ToLower(rep) {
		return Addendum{}, nil, ErrNotFound
	}
	parts := d.parts
	if len(parts.Answers) == 0 && len(parts.DocumentIDs) == 0 && d.ClosesAt == nil {
		return Addendum{}, nil, ErrAddendumEmpty
	}
	if err := checkAddendumParts(ctx, tx, org, project, st, parts, d.ClosesAt, now); err != nil {
		return Addendum{}, nil, err
	}
	if named := st.namesInDraft(parts.Answers); len(named) > 0 {
		if !namesChecked {
			return Addendum{}, nil, AddendumNamesFirms{Firms: named}
		}
		parts.NamesChecked = &NamesChecked{By: actor, At: now, Firms: named}
	}
	// Every firm not declined, as Release: no addendum goes to a subset.
	emails := map[string]string{}
	var targets []ReleaseTarget
	var missing []string
	for _, f := range st.firms {
		if !f.Invited || f.DeclinedAt != nil {
			continue
		}
		a, err := mail.ParseAddress(f.Email)
		if f.Email == "" || err != nil {
			missing = append(missing, f.FirmName)
			continue
		}
		emails[f.FirmID] = strings.ToLower(a.Address)
		targets = append(targets, ReleaseTarget{FirmID: f.FirmID, FirmName: f.FirmName, Email: f.Email, Linked: f.Linked})
	}
	if len(missing) > 0 {
		return Addendum{}, nil, TenderNoEmail{Firms: missing}
	}
	if len(targets) == 0 {
		return Addendum{}, nil, ErrTenderNoFirms
	}
	var number int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(addendum_no),0)+1 FROM reports WHERE org_id=$1::uuid AND package_id=$2::uuid AND kind='addendum'`, org, st.pkg).Scan(&number); err != nil {
		return Addendum{}, nil, err
	}
	docs, err := sentDocuments(ctx, tx, org, project, parts.DocumentIDs, false)
	if err != nil {
		return Addendum{}, nil, err
	}
	var issuedBy string
	if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE org_id=$1::uuid AND id=$2::uuid`, org, actor).Scan(&issuedBy); err != nil {
		return Addendum{}, nil, err
	}
	today := SydneyDate(now)
	in := reports.AddendumInput{Project: projectName, Package: st.title, Request: st.report.Request, Number: number, Answers: parts.Answers, IssuedBy: issuedBy, IssuedOn: today}
	for _, doc := range docs {
		title := doc.Title
		if title == "" {
			title = doc.Filename
		}
		in.Documents = append(in.Documents, reports.AddendumDocument{Number: doc.Number, Title: title, Revision: doc.Revision})
	}
	before := st.tender.ClosesAt
	if before != nil {
		in.ClosesBefore = ClosingWords(*before)
	}
	if d.ClosesAt != nil {
		in.ClosesAfter = ClosingWords(*d.ClosesAt)
	}
	title := reports.AddendumTitle(number)
	versionID := newID()
	sections := reports.AddendumSections(in)
	snap := reports.IssueSnapshot{SchemaVersion: 1, ReportID: d.ReportID, VersionID: versionID, Kind: reports.KindAddendum, Title: title, ReportingDate: today,
		SourceRevisions: reports.SourceState{TemplateID: AddendumTemplate, Domains: map[string]int64{}}, Sections: sections, References: []reports.Reference{}, RendererVersion: render.Version}
	raw, hash, err := reports.CanonicalSnapshot(snap)
	if err != nil {
		return Addendum{}, nil, err
	}
	pdf, err := render.PDFUnlimited(snap)
	if err != nil {
		return Addendum{}, nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	blob, err := blobs.Put(ctx, bytes.NewReader(pdf.PDF))
	if err != nil {
		return Addendum{}, nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO files(org_id,id,project_id,sha256,byte_size,media_type) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,'application/pdf') ON CONFLICT(org_id,project_id,sha256) DO NOTHING`, org, newID(), project, blob.SHA256, blob.Size); err != nil {
		return Addendum{}, nil, err
	}
	sectionRaw, _ := json.Marshal(sections)
	sourceRaw, _ := json.Marshal(snap.SourceRevisions)
	if _, err := tx.Exec(ctx, `INSERT INTO report_versions (org_id, id, report_id, project_id, number, status, reporting_date, source_revisions, template_id, template_version,
 sections, snapshot, snapshot_sha256, export_file_sha256, issued_at, issued_by)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,1,'issued',$5::date,$6::jsonb,$7,1,$8::jsonb,$9::jsonb,$10,$11,$12,$13::uuid)`,
		org, versionID, d.ReportID, project, today, string(sourceRaw), AddendumTemplate, string(sectionRaw), raw, hash, blob.SHA256, now, actor); err != nil {
		return Addendum{}, nil, err
	}
	for _, t := range targets {
		parts.SentTo = append(parts.SentTo, t.FirmID)
	}
	parts.ClosesBefore = before
	partsRaw, _ := json.Marshal(parts)
	if _, err := tx.Exec(ctx, `UPDATE reports SET addendum_no=$3, title=$4, addendum_parts=$5::jsonb, version=version+1, updated_at=$6 WHERE org_id=$1::uuid AND id=$2::uuid AND addendum_no IS NULL`,
		org, d.ReportID, number, title, string(partsRaw), now); err != nil {
		return Addendum{}, nil, err
	}
	// Each query the PM picked is answered by this issue, never by the draft.
	if err := answerQueriesTx(ctx, tx, s, org, project, d.ReportID, actor, today, parts.Answers); err != nil {
		return Addendum{}, nil, err
	}
	closes := before
	if d.ClosesAt != nil {
		closes = d.ClosesAt
		// The extension: the closing in force moves, so held figures stay
		// held until the new closing. A tender already lodged keeps the
		// closing it met (closes_at_receipt), so late is unchanged.
		if _, err := tx.Exec(ctx, `UPDATE package_tenders SET closes_at=$3, version=version+1, updated_at=$4 WHERE org_id=$1::uuid AND package_id=$2::uuid`, org, st.pkg, d.ClosesAt, now); err != nil {
			return Addendum{}, nil, err
		}
		// Every live link on the tender (its members' too) lasts at least to
		// the new closing plus the grace an award gives, so no firm loses
		// its link before it can lodge.
		if _, err := tx.Exec(ctx, `UPDATE guest_grants g SET expires_at = $4::timestamptz + interval '`+strconv.Itoa(GuestAwardGraceDays)+` days'
WHERE g.org_id=$1::uuid AND g.project_id=$2::uuid AND g.kind='package' AND g.revoked_at IS NULL AND g.expires_at > $5
  AND g.expires_at < $4::timestamptz + interval '`+strconv.Itoa(GuestAwardGraceDays)+` days'
  AND g.package_id IN (SELECT k.id FROM packages k WHERE k.org_id=$1::uuid AND (k.id=$3::uuid OR k.group_id=$3::uuid))`,
			org, project, st.pkg, d.ClosesAt, now); err != nil {
			return Addendum{}, nil, err
		}
		// Questions close moves with the closing: an open query's due date
		// follows it, unless the PM typed the date.
		if err := redateQueriesTx(ctx, tx, s, org, project, st.pkg, now); err != nil {
			return Addendum{}, nil, err
		}
	}
	msgs, err := build(AddendumNotice{Number: number, Title: title, PackageID: st.pkg, PackageTitle: st.title, Request: st.report.Request, ClosesAt: closes, Extended: d.ClosesAt != nil,
		DocumentIDs: parts.DocumentIDs, PDF: OutboundFile{Name: title + ".pdf", ContentType: "application/pdf", SHA256: blob.SHA256, Size: blob.Size}, Targets: targets})
	if err != nil {
		return Addendum{}, nil, err
	}
	if err := checkFirmMessages(project, st.pkg, emails, msgs); err != nil {
		return Addendum{}, nil, err
	}
	ids, err := queueOutboundSetTx(ctx, tx, org, msgs, now)
	if err != nil {
		return Addendum{}, nil, err
	}
	if err := invitationEvent(ctx, tx, s, org, project, st.pkg, "addendum_issued"); err != nil {
		return Addendum{}, nil, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, st.pkg, now)
	if err != nil {
		return Addendum{}, nil, err
	}
	var out Addendum
	for _, a := range states[st.pkg].addenda {
		if a.ReportID == d.ReportID {
			out = a
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Addendum{}, nil, err
	}
	ms, err := s.mailMessagesByID(ctx, org, project, ids)
	return out, ms, err
}

// SetAcknowledgement is the PM's tick (or untick) of one issued addendum
// on one tender: source 'pm', kept over the rule's. The row is captured,
// so a tick made through chat's operation has Undo; on the screen the PM
// presses the chip again to take it back. The
// addendum must be an issued one of the tender's package.
func (s *Store) SetAcknowledgement(ctx context.Context, org, project, sub, rep, actor string, acknowledged bool, now time.Time) (Tenderer, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(sub) || !validUUID(rep) || !validUUID(actor) {
		return Tenderer{}, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tenderer{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return Tenderer{}, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return Tenderer{}, err
	}
	var pkg, firm string
	err = tx.QueryRow(ctx, `SELECT COALESCE(package_id::text,''), COALESCE(firm_id::text,'') FROM submissions WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid`, org, project, sub).Scan(&pkg, &firm)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && pkg == "" {
		return Tenderer{}, ErrNotFound
	}
	if err != nil {
		return Tenderer{}, err
	}
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return Tenderer{}, err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND kind='addendum' AND addendum_no IS NOT NULL AND package_id=$4::uuid)`,
		org, project, rep, pkg).Scan(&ok); err != nil {
		return Tenderer{}, err
	}
	if !ok {
		return Tenderer{}, ErrNotFound
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tender_acknowledgements (org_id,project_id,submission_id,report_id,acknowledged,source,at,decided_by) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,'pm',$6,$7::uuid)
ON CONFLICT (org_id,submission_id,report_id) DO UPDATE SET acknowledged=EXCLUDED.acknowledged, source='pm', at=EXCLUDED.at, decided_by=EXCLUDED.decided_by`,
		org, project, sub, rep, acknowledged, now, actor); err != nil {
		return Tenderer{}, err
	}
	if err := invitationEvent(ctx, tx, s, org, project, pkg, "acknowledgement"); err != nil {
		return Tenderer{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Tenderer{}, err
	}
	var out Tenderer
	if st := states[pkg]; st != nil {
		for _, f := range st.firms {
			if f.FirmID == firm {
				out = f
			}
		}
	}
	return out, tx.Commit(ctx)
}

// acknowledgeByRuleTx runs Go's cited-number rule over a tender's text as
// its reading is committed: each issued addendum of its package the text
// names is acknowledged, source 'rule'. A row already there (the PM's
// tick or untick, or an earlier rule) is kept. No Jev call.
func acknowledgeByRuleTx(ctx context.Context, tx pgx.Tx, org, project, sub string) error {
	var pkg string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(package_id::text,'') FROM submissions WHERE org_id=$1::uuid AND id=$2::uuid`, org, sub).Scan(&pkg); err != nil || pkg == "" {
		return err
	}
	pkg, err := routeToGroup(ctx, tx, org, project, pkg)
	if err != nil {
		return err
	}
	issued := map[int]string{}
	rows, err := tx.Query(ctx, `SELECT addendum_no, id::text FROM reports WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND kind='addendum' AND addendum_no IS NOT NULL`, org, project, pkg)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n int
		var id string
		if err := rows.Scan(&n, &id); err != nil {
			rows.Close()
			return err
		}
		issued[n] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(issued) == 0 {
		return err
	}
	var text string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(heading || E'\n' || body, E'\n' ORDER BY ordinal), '') FROM submission_passages WHERE org_id=$1::uuid AND submission_id=$2::uuid`, org, sub).Scan(&text); err != nil {
		return err
	}
	for _, n := range proposals.CitedAddenda(text) {
		rep, ok := issued[n]
		if !ok {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tender_acknowledgements (org_id,project_id,submission_id,report_id,acknowledged,source) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,true,'rule') ON CONFLICT DO NOTHING`,
			org, project, sub, rep); err != nil {
			return err
		}
	}
	return nil
}

// checkFirmMessages holds a send to every live firm to its one promise
// about addresses: one message per firm, each To that firm's own address
// and nothing else, its project and package this one, and no other firm's
// address in its To, Cc, subject or body. The handler built the messages;
// the store trusts none of it.
func checkFirmMessages(project, pkg string, emails map[string]string, msgs []Outbound) error {
	if len(msgs) != len(emails) {
		return fmt.Errorf("%w: the firms changed while the dialog was open", ErrConflict)
	}
	sent := map[string]bool{}
	for _, m := range msgs {
		own, ok := emails[m.FirmID]
		if !ok || sent[m.FirmID] || len(m.To) != 1 || m.ProjectID != project || m.PackageID != pkg {
			return fmt.Errorf("%w: the firms changed while the dialog was open", ErrConflict)
		}
		sent[m.FirmID] = true
		to, err := mail.ParseAddress(m.To[0])
		if err != nil || strings.ToLower(to.Address) != own {
			return fmt.Errorf("%w: the firms changed while the dialog was open", ErrConflict)
		}
		text := strings.ToLower(strings.Join(m.Cc, ",") + "\n" + m.Subject + "\n" + m.Body)
		for firm, addr := range emails {
			if firm != m.FirmID && addr != own && strings.Contains(text, addr) {
				return fmt.Errorf("%w: a message names another firm's address", ErrConflict)
			}
		}
	}
	return nil
}

// GuestAddendum is one issued addendum on a firm's link page.
type GuestAddendum struct {
	ID        string          `json:"id"`
	Number    int             `json:"number"`
	IssuedOn  string          `json:"issued_on"`
	IssuedAt  time.Time       `json:"issued_at"`
	New       bool            `json:"new"`
	Documents []GuestDocument `json:"documents"`
}

// guestAddenda are the issued addenda of a package link's tender, newest
// first, each "New" until the link is opened after its issue (last opened
// before this read, which the route records after it). A declined firm's
// page lists none: it gets nothing further. A sealed tender never shows.
func guestAddenda(ctx context.Context, tx pgx.Tx, g GuestGrant, now time.Time) ([]GuestAddendum, error) {
	out := []GuestAddendum{}
	var declined bool
	var lastOpened *time.Time
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM package_invitations i WHERE i.org_id=$1::uuid AND i.package_id IN ($2::uuid, `+linkTenderSQL+`) AND i.firm_id=$4::uuid AND i.declined_at IS NOT NULL),
 (SELECT last_opened_at FROM guest_grants WHERE org_id=$1::uuid AND id=$3::uuid)`, g.OrgID, g.PackageID, g.ID, g.FirmID).Scan(&declined, &lastOpened); err != nil {
		return nil, err
	}
	if declined {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT v.id::text, r.addendum_no, v.reporting_date::text, v.issued_at, r.addendum_parts
FROM reports r JOIN report_versions v ON v.org_id=r.org_id AND v.report_id=r.id AND v.status='issued'
WHERE r.org_id=$1::uuid AND r.project_id=$3::uuid AND r.kind='addendum' AND r.addendum_no IS NOT NULL AND r.package_id=`+linkTenderSQL+`
ORDER BY r.addendum_no DESC`, g.OrgID, g.PackageID, g.ProjectID)
	if err != nil {
		return nil, err
	}
	var docIDs [][]string
	for rows.Next() {
		var a GuestAddendum
		var raw []byte
		if err := rows.Scan(&a.ID, &a.Number, &a.IssuedOn, &a.IssuedAt, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var p addendumParts
		_ = json.Unmarshal(raw, &p)
		a.New = lastOpened == nil || lastOpened.Before(a.IssuedAt)
		a.Documents = []GuestDocument{}
		out = append(out, a)
		docIDs = append(docIDs, p.DocumentIDs)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sealed, err := sealedDocuments(ctx, tx, g.OrgID, g.ProjectID, now)
	if err != nil {
		return nil, err
	}
	for i, ids := range docIDs {
		var kept []string
		for _, id := range ids {
			if _, ok := sealed[strings.ToLower(id)]; !ok {
				kept = append(kept, id)
			}
		}
		if kept, err = withoutCommercial(ctx, tx, g.OrgID, g.ProjectID, kept); err != nil {
			return nil, err
		}
		if len(kept) == 0 {
			continue
		}
		values, err := reportDocumentScheduleSelection(ctx, tx, g.OrgID, g.ProjectID, kept)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			out[i].Documents = append(out[i].Documents, guestDocumentRow(v))
		}
	}
	return out, nil
}

// GuestAddendumFile admits only an issued addendum of a package link's
// tender; anything else is ErrNotFound. A declined firm reads none.
func (s *Store) GuestAddendumFile(ctx context.Context, g GuestGrant, version string) (IssuedReport, int, error) {
	if g.Kind != GuestPackage || !validUUID(version) {
		return IssuedReport{}, 0, ErrNotFound
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return IssuedReport{}, 0, err
	}
	defer tx.Rollback(ctx)
	list, err := guestAddenda(ctx, tx, g, time.Now())
	if err != nil {
		return IssuedReport{}, 0, err
	}
	for _, a := range list {
		if a.ID == strings.ToLower(version) {
			var report string
			if err := tx.QueryRow(ctx, `SELECT report_id::text FROM report_versions WHERE org_id=$1::uuid AND id=$2::uuid`, g.OrgID, a.ID).Scan(&report); err != nil {
				return IssuedReport{}, 0, err
			}
			tx.Rollback(ctx)
			out, err := s.ReadIssuedReport(ctx, g.OrgID, report, a.ID)
			return out, a.Number, err
		}
	}
	return IssuedReport{}, 0, ErrNotFound
}

// addendaHistory is a line per issued addendum for the sheet's history.
func (st *tenderState) addendaHistory() []TenderEvent {
	var h []TenderEvent
	for _, a := range st.addenda {
		w := fmt.Sprintf("%s issued to %s", a.Title, countWords(a.Recipients, "firm"))
		if a.ClosesAt != nil {
			w += "; closing extended to " + ClosingWords(*a.ClosesAt)
		}
		h = append(h, TenderEvent{At: *a.IssuedAt, Kind: "addendum", Words: w})
	}
	return h
}
