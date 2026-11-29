package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/program"
	"sitewise/internal/reports"
)

// The tender period on one package (docs/plans/2026-11-26-tender-
// management.md, slice 1): Release to every invited firm at once, the
// closing and the late switch, declined firms, and the statuses the sheet,
// the board, chat and Attention read. Every status is worked out here at
// read from records; none is stored or typed. Nothing here calls Jev or the
// model.

// Package tender statuses (plan section 4).
const (
	TenderDraft   = "draft"         // the RFT is not issued
	TenderIssued  = "issued"        // issued, not released
	TenderOut     = "out_to_tender" // released, before closing
	TenderClosed  = "closed"        // past closing, not awarded
	TenderAwarded = "awarded"       // a live award, as awardedSQL says
)

// Tenderer statuses.
const (
	TendererInvited = "invited"
	TendererSent    = "sent"
	// TendererSendFailed: its Release message was not sent after every
	// attempt; the PM retries it from Messages.
	TendererSendFailed   = "send_failed"
	TendererOpened       = "opened"
	TendererTendered     = "tendered"
	TendererLate         = "late"
	TendererDeclined     = "declined"
	TendererWithdrawn    = "withdrawn"
	TendererSuccessful   = "successful"
	TendererUnsuccessful = "unsuccessful"
	// TendererNoTender: awarded, and the firm never tendered (silent).
	TendererNoTender = "no_tender"
)

// GuestAwardGraceDays is how long a package link lives after its award
// (decision D5), which liveGrantSQL applies to every package link. A link
// Release makes also carries the longest life any link has, GuestMaxDays,
// so a tender never awarded does not leave its links open for good.
const GuestAwardGraceDays = 30

// DeclinedReasonMax is the longest reason a decline keeps.
const DeclinedReasonMax = 300

var (
	// ErrTenderReleased: the tender went out already; Release is once, and
	// the closing moves after it only through an addendum.
	ErrTenderReleased = errors.New("this tender has been released")
	// ErrTenderNotIssued: there is no issued RFP or RFT to release.
	ErrTenderNotIssued = errors.New("the RFP or RFT is not issued")
	// ErrTenderAwarded: the package is awarded.
	ErrTenderAwarded = errors.New("this package is awarded")
	// ErrTenderNoFirms: no firm is invited, or every one declined.
	ErrTenderNoFirms = errors.New("no firm to release to")
	// ErrTenderClosingPast: a closing nominated in the past.
	ErrTenderClosingPast = errors.New("the closing is in the past")
)

// TenderNoEmail names the firms Release cannot reach.
type TenderNoEmail struct{ Firms []string }

func (e TenderNoEmail) Error() string {
	return "no email for " + strings.Join(e.Firms, ", ")
}

// PackageTender is one package's tender state.
type PackageTender struct {
	PackageID  string     `json:"package_id"`
	Status     string     `json:"status"`
	Words      string     `json:"words"`
	ReleasedAt *time.Time `json:"released_at"`
	ClosesAt   *time.Time `json:"closes_at"`
	AcceptLate bool       `json:"accept_late"`
	// Version is the tender row's version, 0 before anything is set.
	Version int64 `json:"version"`
	// Firms is the invited firms not declined; Tenders the firms with a
	// tender lodged.
	Firms   int `json:"firms"`
	Tenders int `json:"tenders"`
	// ValidUntil is the closing date plus the issued validity, the last
	// day an offer stands; "" when either is unknown.
	ValidUntil string `json:"valid_until,omitempty"`
	// ClosesState says where the closing stands: "set" (a closing is in
	// force or nominated), "cleared" (the PM chose no closing date before
	// Release, or Release went with none), "proposed" (nothing named yet;
	// the issued RFT's date pre-fills Release) or "none" (nothing named and
	// nothing to pre-fill).
	ClosesState string `json:"closes_state"`
	closesSet   bool
	// Held: out to tender with a closing still to come, so its figures are
	// held until then (owner, D7). The same rule as tender_figures_held.
	Held bool `json:"held"`
	// Late is how many firms have a tender lodged late standing.
	Late int `json:"late"`
	// AddendaToCheck is how many firms' standing tenders miss an addendum
	// issued before they came (slice 3): to check, never a block.
	AddendaToCheck int `json:"addenda_to_check"`
	// AwardedAt is the live award's time; LettersUnsent how many close-out
	// letters are still to send under it (slice 5).
	AwardedAt     *time.Time `json:"awarded_at,omitempty"`
	LettersUnsent int        `json:"letters_unsent,omitempty"`
	// The tender document (tender assembly 4.1): RequestKind "document" (the
	// PM's own file, RequestID its document) or "report" (the package's RFP
	// or RFT, RequestID the report); "" when there is neither.
	RequestKind  string `json:"request_kind"`
	RequestTitle string `json:"request_title,omitempty"`
	RequestID    string `json:"request_id,omitempty"`
	// Addenda is how many addenda are issued; Queries the tender queries on
	// the register (withdrawn ones left out), QueriesOpen those still open.
	Addenda     int `json:"addenda"`
	Queries     int `json:"queries"`
	QueriesOpen int `json:"queries_open"`
	// HasTender: a tender row exists, so the Tenders tab lists the package.
	HasTender bool `json:"has_tender"`
}

// Tender document kinds (PackageTender.RequestKind).
const (
	RequestOwnDocument = "document"
	RequestReport      = "report"
)

// Tenderer is one firm on the package as the Tender sheet lists it.
type Tenderer struct {
	FirmID   string `json:"firm_id"`
	FirmName string `json:"firm_name"`
	Contact  string `json:"contact"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	// Invited: named on the row; a firm that tendered unasked is listed too.
	Invited        bool       `json:"invited"`
	Status         string     `json:"status"`
	Words          string     `json:"words"`
	SentAt         *time.Time `json:"sent_at,omitempty"`
	SendStatus     string     `json:"send_status,omitempty"`
	MessageID      string     `json:"message_id,omitempty"`
	Transmittal    int        `json:"transmittal,omitempty"`
	Linked         bool       `json:"linked"`
	OpenedAt       *time.Time `json:"opened_at,omitempty"`
	TenderedAt     *time.Time `json:"tendered_at,omitempty"`
	SubmissionID   string     `json:"submission_id,omitempty"`
	DeclinedAt     *time.Time `json:"declined_at,omitempty"`
	DeclinedReason string     `json:"declined_reason,omitempty"`
	FirmVersion    int64      `json:"firm_version"`
	invitedAt      time.Time
	subStatus      string
	// late: the firm's tender (SubmissionID) was lodged late, judged only
	// on a lodgement through the link in a released tender (lodged_at,
	// migration 082). A PM's own drop of an emailed tender has an unknown
	// lodgement time and is never judged late automatically. LateAt is
	// when its newest late tender came, also when an on-time one stands.
	late   bool
	LateAt *time.Time `json:"late_at,omitempty"`
	// Addenda is the firm against each issued addendum, in number order.
	Addenda []TendererAddendum `json:"addenda"`
}

// TenderParticulars is the sheet's particulars: the issued request and the
// terms the period runs on.
type TenderParticulars struct {
	ReportID    string `json:"report_id,omitempty"`
	ReportTitle string `json:"report_title,omitempty"`
	// Request is the request's kind: "rfp" (a consultant's request for
	// proposal: proposals close) or "rft" (tenders close). With the PM's
	// own tender document and no RFP or RFT it follows the package:
	// services is "rfp".
	Request string `json:"request,omitempty"`
	// RequestKind is "document" (the PM's own tender document,
	// RequestDocument) or "report" (the RFP or RFT); "" when neither.
	RequestKind     string                 `json:"request_kind"`
	RequestDocument *TenderRequestDocument `json:"request_document,omitempty"`
	IssueID         string                 `json:"issue_id,omitempty"`
	IssueNumber     int                    `json:"issue_number,omitempty"`
	IssuedAt        *time.Time             `json:"issued_at,omitempty"`
	// DocumentIDs is what each firm's link lists: before Release the own
	// tender document (first) and the tender's list, after it the list
	// Release froze.
	DocumentIDs []string `json:"document_ids"`
	Contact     string   `json:"contact,omitempty"`
	// QuestionsClose is a date; Default says SiteWise worked it out (7
	// working days before closing) rather than the PM setting it.
	QuestionsClose        string `json:"questions_close,omitempty"`
	QuestionsCloseDefault bool   `json:"questions_close_default,omitempty"`
	ValidityDays          int    `json:"validity_days,omitempty"`
	// ValidUntil is the closing date plus the validity, the last day an
	// offer stands; "" without a closing or a validity.
	ValidUntil string `json:"valid_until,omitempty"`
	// ProposedClosesOn and ProposedClosesTime are what Release fills in:
	// the closing set on the tender (none: no date, and 5:00 pm).
	ProposedClosesOn   string `json:"proposed_closes_on,omitempty"`
	ProposedClosesTime string `json:"proposed_closes_time"`
	TimeZone           string `json:"time_zone"`
}

// TenderRequestDocument is the PM's own tender document.
type TenderRequestDocument struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// TenderEvent is one line of the sheet's history.
type TenderEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Words  string    `json:"words"`
	FirmID string    `json:"firm_id,omitempty"`
}

// TenderReleaseCheck says whether Release can go, and what stops it.
type TenderReleaseCheck struct {
	Ready    bool     `json:"ready"`
	Blockers []string `json:"blockers"`
	// NoEmail are the firms (ids) with no email, which block Release.
	NoEmail []string `json:"no_email"`
}

// TenderSheet is the Tender sheet's read.
type TenderSheet struct {
	// questionsAt works out the questions close against another closing
	// (QuestionsCloseAt), as Release needs for the closing it nominates.
	questionsAt  func(closes, released *time.Time) (string, bool)
	PackageID    string            `json:"package_id"`
	PackageTitle string            `json:"package_title"`
	Tender       PackageTender     `json:"tender"`
	Particulars  TenderParticulars `json:"particulars"`
	Tenderers    []Tenderer        `json:"tenderers"`
	// Addenda are the issued addenda in number order; AddendumDraft the
	// one draft, if any; AddendumWindow the warning when closing is inside
	// AddendumWarnDays working days.
	Addenda        []Addendum      `json:"addenda"`
	AddendumDraft  *Addendum       `json:"addendum_draft,omitempty"`
	AddendumWindow *AddendumWindow `json:"addendum_window,omitempty"`
	// Queries are the package's tender queries (slice 4), in number order.
	Queries []TenderQueryRow   `json:"queries"`
	History []TenderEvent      `json:"history"`
	Release TenderReleaseCheck `json:"release"`
	// Receipt is the receipt record at closing: every tender the package
	// holds, by firm and side of the closing. Empty until it closes.
	Receipt []TenderReceipt `json:"receipt"`
	// CloseOut is the close-out letters (slice 5): set once awarded, or
	// when letters were sent under an award since undone.
	CloseOut *TenderCloseOut `json:"close_out,omitempty"`
	// Clarifications are the clarifications sent, oldest first.
	Clarifications []TenderLetter `json:"clarifications"`
}

// tenderState is everything one package's statuses are worked out from.
type tenderState struct {
	pkg, title string
	// cal is the project's Program calendar (Monday to Friday with none):
	// the default questions close counts its working days.
	cal       program.Calendar
	tender    PackageTender
	issued    bool
	awarded   bool
	awardFirm string
	// awardID is the live award (slice 5: the close-out letters go under it).
	awardID string
	// letters are the clarifications and close-out letters sent on the
	// package (tender_letters), oldest first.
	letters     []TenderLetter
	firms       []Tenderer
	report      TenderParticulars
	fields      map[string]string
	fieldSource map[string]string
	// lodged is each standing tender by submission: when it came, and
	// whether late.
	lodged map[string]lodgement
	// addenda are the issued addenda in number order, draft the one draft;
	// acks each tender's acknowledgements by addendum, missing each lodged
	// tender's addenda to check (by number).
	addenda []Addendum
	draft   *Addendum
	acks    map[string]map[string]acknowledgement
	missing map[string][]int
	// commercial are the refusals (CommercialDocumentError words) of the commercial documents the tender
	// lists (tender_probity.go): each one blocks Release.
	commercial []string
	// The tender row's assembly (migration 095): the package's kind, the
	// list being assembled, the own tender document, the PM's questions
	// close, and what Release froze (nil before Release).
	kind          string
	docs          []string
	requestDoc    string
	questionsDate string
	releasedDocs  []string
	// issuedDocs is the newest issue's printed transmittal; docInfo every
	// listed document still in Documents, by id.
	issuedDocs []string
	docInfo    map[string]listedDocument
}

type listedDocument struct{ filename, status, reason string }

type lodgement struct {
	at           time.Time
	late         bool
	firm, status string
}

// DefaultClosingTime is the closing time Release fills in (owner, D2).
const DefaultClosingTime = "17:00"

// SydneyLocation is every tender time's zone (decision D9), the one
// SydneyDate uses.
func SydneyLocation() *time.Location { return sydney }

// SydneyClosing is a closing date and time ("17:00", "" for 5:00 pm) as an
// instant in Sydney.
func SydneyClosing(date, clock string) (time.Time, error) {
	if clock == "" {
		clock = DefaultClosingTime
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, SydneyLocation())
	if err != nil || t.Format("2006-01-02") != date {
		return time.Time{}, fmt.Errorf("%w: give the closing as a date and a time such as 17:00", ErrInvalidInput)
	}
	return t, nil
}

// ClosingWords is a closing as a firm reads it: "Friday 12 December 2026,
// 5:00 pm AEDT".
func ClosingWords(t time.Time) string {
	s := t.In(SydneyLocation())
	return s.Format("Monday 2 January 2006, 3:04 pm MST")
}

// DateWords is a date as a firm reads it: "Friday 12 December 2026". A
// value that is not a date is returned as it is.
func DateWords(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("Monday 2 January 2006")
}

// sydneyDay is "25 Nov", for a status's words on the sheet and the firm's chip.
func sydneyDay(t time.Time) string {
	return t.In(SydneyLocation()).Format("2 Jan")
}

func sydneyMinute(t time.Time) string {
	return t.In(SydneyLocation()).Format("2 Jan 2006, 3:04 pm")
}

// tenderStates reads the tender state of one package, or of every live
// package when pkg is "", on the caller's snapshot.
func tenderStates(ctx context.Context, tx pgx.Tx, org, project, pkg string, now time.Time) (map[string]*tenderState, []string, error) {
	out := map[string]*tenderState{}
	var order []string
	rows, err := tx.Query(ctx, `SELECT p.id::text, p.title, t.closes_at, t.released_at, COALESCE(t.accept_late, true), COALESCE(t.version, 0), COALESCE(t.closes_set, false),
 aw.id IS NOT NULL, COALESCE(aw.firm, ''), COALESCE(aw.id, ''), aw.created_at,
 t.package_id IS NOT NULL, p.kind, COALESCE(t.document_ids::text[], '{}'), COALESCE(t.request_document_id::text, ''), COALESCE(t.questions_close::text, ''), t.released_document_ids::text[]
FROM packages p LEFT JOIN package_tenders t ON t.org_id=p.org_id AND t.package_id=p.id
LEFT JOIN LATERAL (SELECT a.id::text AS id, a.created_at, s.firm_id::text AS firm FROM awards a JOIN submissions s ON s.org_id=a.org_id AND s.id=a.submission_id
   WHERE a.org_id=p.org_id AND a.package_id IN (p.id, p.group_id) AND a.undone_at IS NULL ORDER BY a.created_at LIMIT 1) aw ON true
WHERE p.org_id=$1::uuid AND p.project_id=$2::uuid AND p.retired_at IS NULL AND ($3='' OR p.id::text=$3)
ORDER BY p.id`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		st := &tenderState{fields: map[string]string{}, fieldSource: map[string]string{}, lodged: map[string]lodgement{}, acks: map[string]map[string]acknowledgement{}, docInfo: map[string]listedDocument{}}
		if err := rows.Scan(&st.pkg, &st.title, &st.tender.ClosesAt, &st.tender.ReleasedAt, &st.tender.AcceptLate, &st.tender.Version, &st.tender.closesSet, &st.awarded, &st.awardFirm, &st.awardID, &st.tender.AwardedAt,
			&st.tender.HasTender, &st.kind, &st.docs, &st.requestDoc, &st.questionsDate, &st.releasedDocs); err != nil {
			rows.Close()
			return nil, nil, err
		}
		st.tender.PackageID = st.pkg
		st.report.DocumentIDs = []string{}
		out[st.pkg] = st
		order = append(order, st.pkg)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(out) == 0 {
		return out, order, nil
	}
	// Each package's RFP or RFT, issued or not: the one with an issue first,
	// as the guest page picks it (packageTenderReport).
	rows, err = tx.Query(ctx, `SELECT DISTINCT ON (r.package_id) r.package_id::text, r.id::text, r.title, r.kind
FROM reports r
WHERE r.org_id=$1::uuid AND r.project_id=$2::uuid AND r.kind IN ('rfp','rft') AND r.package_id IS NOT NULL AND ($3='' OR r.package_id::text=$3)
ORDER BY r.package_id, EXISTS(SELECT 1 FROM report_versions v WHERE v.org_id=r.org_id AND v.report_id=r.id AND v.status='issued') DESC, r.created_at, r.id`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var p, id, title, kind string
		if err := rows.Scan(&p, &id, &title, &kind); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if st := out[p]; st != nil {
			st.report.ReportID, st.report.ReportTitle, st.report.Request = id, title, kind
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// The newest issue of each package's RFP or RFT, as the guest page
	// shows it: its fields and its printed transmittal.
	rows, err = tx.Query(ctx, `SELECT DISTINCT ON (r.package_id) r.package_id::text, r.id::text, r.title, r.kind, v.id::text, v.number, v.issued_at,
 COALESCE(jsonb_path_query_first(v.sections, '$[*].blocks[*] ? (@.id == "rfp:header").basis.fields'), '{}'::jsonb),
 COALESCE(jsonb_path_query_first(v.sections, '$[*].blocks[*] ? (@.id == "rfp:project:information").basis.document_ids'), '[]'::jsonb)
FROM reports r JOIN report_versions v ON v.org_id=r.org_id AND v.report_id=r.id AND v.status='issued'
WHERE r.org_id=$1::uuid AND r.project_id=$2::uuid AND r.kind IN ('rfp','rft') AND r.package_id IS NOT NULL AND ($3='' OR r.package_id::text=$3)
ORDER BY r.package_id, r.created_at, r.id, v.number DESC`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var p string
		var rep TenderParticulars
		var fields, docs []byte
		if err := rows.Scan(&p, &rep.ReportID, &rep.ReportTitle, &rep.Request, &rep.IssueID, &rep.IssueNumber, &rep.IssuedAt, &fields, &docs); err != nil {
			rows.Close()
			return nil, nil, err
		}
		st := out[p]
		if st == nil {
			continue
		}
		st.issued = true
		var fv map[string]struct{ Value, Source string }
		_ = json.Unmarshal(fields, &fv)
		for k, v := range fv {
			st.fields[k], st.fieldSource[k] = strings.TrimSpace(v.Value), v.Source
		}
		var ids []string
		if json.Unmarshal(docs, &ids) == nil {
			st.issuedDocs = unique(lowerAll(ids))
		}
		rep.DocumentIDs = []string{}
		st.report = rep
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var listed []string
	for _, st := range out {
		st.assemble()
		listed = append(listed, st.report.DocumentIDs...)
		listed = append(listed, st.docs...)
	}
	if err := readListedDocuments(ctx, tx, org, project, listed, out); err != nil {
		return nil, nil, err
	}
	commercial, err := commercialDocuments(ctx, tx, org, project, listed)
	if err != nil {
		return nil, nil, err
	}
	for _, st := range out {
		for _, id := range st.report.DocumentIDs {
			if e, ok := commercial[strings.ToLower(id)]; ok {
				st.commercial = append(st.commercial, e.Error())
			}
		}
		if st.requestDoc != "" {
			title := st.docInfo[st.requestDoc].filename
			st.report.RequestDocument = &TenderRequestDocument{ID: st.requestDoc, Title: title}
			st.tender.RequestTitle = title
		}
	}
	if err := countTenderQueries(ctx, tx, org, project, pkg, out); err != nil {
		return nil, nil, err
	}
	// The invited firms, in the order they were named.
	rows, err = tx.Query(ctx, `SELECT i.package_id::text, i.firm_id::text, f.name, f.contact, f.email, f.phone, f.version, i.created_at, i.declined_at, i.declined_reason
FROM package_invitations i JOIN firms f ON f.org_id=i.org_id AND f.id=i.firm_id
WHERE i.org_id=$1::uuid AND i.project_id=$2::uuid AND ($3='' OR i.package_id::text=$3)
ORDER BY i.created_at, i.firm_id`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	index := map[string]int{} // pkg/firm -> position in its state's firms
	for rows.Next() {
		var p string
		t := Tenderer{Invited: true}
		if err := rows.Scan(&p, &t.FirmID, &t.FirmName, &t.Contact, &t.Email, &t.Phone, &t.FirmVersion, &t.invitedAt, &t.DeclinedAt, &t.DeclinedReason); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if st := out[p]; st != nil {
			index[p+"/"+t.FirmID] = len(st.firms)
			st.firms = append(st.firms, t)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Each firm's standing tenders, newest first; a firm that tendered
	// unasked joins. A tender lodged by link keeps its lodgement time and
	// the closing in force then (migration 082), so late is judged against
	// that closing and a later extension changes nothing. One on time and
	// one late both stand (supersedeEarlier): the firm's tender is its
	// newest on time, and the late one is marked on its own cell.
	rows, err = tx.Query(ctx, `SELECT s.package_id::text, s.firm_id::text, f.name, f.contact, f.email, f.phone, f.version, s.id::text, s.status, COALESCE(s.lodged_at, s.created_at), s.lodged_at, s.closes_at_receipt
FROM submissions s JOIN firms f ON f.org_id=s.org_id AND f.id=s.firm_id
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.package_id IS NOT NULL AND s.firm_id IS NOT NULL AND ($3='' OR s.package_id::text=$3)
  AND s.status NOT IN ('superseded','not_proposal')
ORDER BY s.package_id, s.firm_id, COALESCE(s.lodged_at, s.created_at) DESC, s.id`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var p string
		var t Tenderer
		var at time.Time
		var lodged, closes *time.Time
		if err := rows.Scan(&p, &t.FirmID, &t.FirmName, &t.Contact, &t.Email, &t.Phone, &t.FirmVersion, &t.SubmissionID, &t.subStatus, &at, &lodged, &closes); err != nil {
			rows.Close()
			return nil, nil, err
		}
		st := out[p]
		if st == nil {
			continue
		}
		late := lodgedLate(lodged, closes)
		st.lodged[t.SubmissionID] = lodgement{at: at, late: late, firm: t.FirmID, status: t.subStatus}
		sub, subStatus := t.SubmissionID, t.subStatus
		i, ok := index[p+"/"+t.FirmID]
		if !ok {
			t.invitedAt, t.SubmissionID, t.subStatus = at, "", ""
			i = len(st.firms)
			index[p+"/"+t.FirmID] = i
			st.firms = append(st.firms, t)
		}
		f := &st.firms[i]
		switch {
		// The newest first; an on-time tender is the firm's, though a late
		// one came after it.
		case f.SubmissionID == "" || f.late && !late:
			f.SubmissionID, f.subStatus, f.TenderedAt, f.late = sub, subStatus, &at, late
			if late && f.LateAt == nil {
				f.LateAt = &at
			}
		case late && f.LateAt == nil:
			f.LateAt = &at
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Links: whether a firm holds a live one, and when it last opened any.
	rows, err = tx.Query(ctx, `SELECT g.package_id::text, g.firm_id::text, max(g.last_opened_at), bool_or(`+liveGrantSQL+`)
FROM guest_grants g WHERE g.org_id=$1::uuid AND g.project_id=$3::uuid AND g.kind='package' AND ($4='' OR g.package_id::text=$4)
GROUP BY 1,2`, org, now, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var p, firm string
		var opened *time.Time
		var live bool
		if err := rows.Scan(&p, &firm, &opened, &live); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if i, ok := index[p+"/"+firm]; ok {
			f := &out[p].firms[i]
			f.OpenedAt, f.Linked = opened, live
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// The Release message each firm was sent.
	rows, err = tx.Query(ctx, `SELECT DISTINCT ON (m.package_id, m.firm_id) m.package_id::text, m.firm_id::text, m.id::text, m.number, m.received_at, m.send_status
FROM mail_messages m JOIN package_tenders t ON t.org_id=m.org_id AND t.package_id=m.package_id AND t.released_at IS NOT NULL
WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid AND m.direction='out' AND m.number IS NOT NULL AND m.firm_id IS NOT NULL
  AND m.received_at >= t.released_at AND ($3='' OR m.package_id::text=$3)
ORDER BY m.package_id, m.firm_id, m.received_at, m.id`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var p, firm, id, status string
		var number int
		var at time.Time
		if err := rows.Scan(&p, &firm, &id, &number, &at, &status); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if i, ok := index[p+"/"+firm]; ok {
			f := &out[p].firms[i]
			f.MessageID, f.Transmittal, f.SentAt, f.SendStatus = id, number, &at, status
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if err := readAddenda(ctx, tx, org, project, pkg, out); err != nil {
		return nil, nil, err
	}
	if err := readTenderLetters(ctx, tx, org, project, pkg, out); err != nil {
		return nil, nil, err
	}
	cal, _, err := projectCalendar(ctx, tx, org, project)
	if err != nil {
		return nil, nil, err
	}
	for _, st := range out {
		st.cal = cal
		st.settle(now)
		st.settleAddenda()
		st.tender.Addenda = len(st.addenda)
		if st.awarded {
			st.tender.LettersUnsent = st.closeOut("").Unsent
		}
		if st.draft != nil {
			st.draft.NameWarnings = st.namesInDraft(st.draft.Answers)
		}
	}
	return out, order, nil
}

// settle works out every status from the records read.
func (st *tenderState) settle(now time.Time) {
	t := &st.tender
	t.Firms, t.Tenders = 0, 0
	for i := range st.firms {
		f := &st.firms[i]
		f.Status, f.Words = st.firmStatus(*f)
		if f.Invited && f.DeclinedAt == nil {
			t.Firms++
		}
		if f.SubmissionID != "" && f.subStatus != SubmissionWithdrawn {
			t.Tenders++
		}
	}
	switch {
	case st.awarded:
		t.Status, t.Words = TenderAwarded, "Awarded"
	case !st.issued:
		t.Status, t.Words = TenderDraft, "Draft"
	case t.ReleasedAt == nil:
		t.Status, t.Words = TenderIssued, "Issued"
	case t.ClosesAt != nil && !now.Before(*t.ClosesAt):
		t.Status, t.Words = TenderClosed, "Closed · "+countWords(t.Tenders, "tender")
	default:
		t.Status, t.Words = TenderOut, "Out to tender"
		if t.ClosesAt != nil {
			t.Words += " · " + closesInWords(*t.ClosesAt, now)
			t.Held = true
		}
	}
	switch {
	case t.ClosesAt != nil:
		t.ClosesState = "set"
	case t.closesSet || t.ReleasedAt != nil:
		t.ClosesState = "cleared"
	default:
		t.ClosesState = "none"
	}
	if n, err := strconv.Atoi(st.fields["validity_days"]); err == nil && n > 0 && t.ClosesAt != nil {
		t.ValidUntil = t.ClosesAt.In(SydneyLocation()).AddDate(0, 0, n).Format("2006-01-02")
	}
	// Late is judged on lodgement through the link only, against the
	// closing in force when it came (migration 082), never today's.
	// Late counts firms with a late tender standing, judged on that late
	// tender's own status, not the firm's on-time one.
	lateFirms := map[string]bool{}
	for _, l := range st.lodged {
		if l.late && l.status != SubmissionWithdrawn {
			lateFirms[l.firm] = true
		}
	}
	t.Late = len(lateFirms)
	for i := range st.firms {
		f := &st.firms[i]
		switch {
		case f.Status == TendererTendered && f.late:
			f.Status, f.Words = TendererLate, "Late "+sydneyMinute(*f.TenderedAt)
		case f.Status == TendererTendered && f.LateAt != nil:
			f.Words += "; late tender " + sydneyMinute(*f.LateAt)
		}
	}
}

// closesInWords is "closes in 9 days", "closes tomorrow" or "closes today",
// in Sydney calendar days.
func closesInWords(closes, now time.Time) string {
	loc := SydneyLocation()
	a, _ := time.ParseInLocation("2006-01-02", now.In(loc).Format("2006-01-02"), loc)
	b, _ := time.ParseInLocation("2006-01-02", closes.In(loc).Format("2006-01-02"), loc)
	days := int(b.Sub(a).Hours()/24 + 0.5)
	switch days {
	case 0:
		return "closes today"
	case 1:
		return "closes tomorrow"
	}
	return "closes in " + strconv.Itoa(days) + " days"
}

func (st *tenderState) firmStatus(f Tenderer) (string, string) {
	switch {
	case st.awarded && st.awardFirm != "" && f.FirmID == st.awardFirm:
		return TendererSuccessful, "Successful"
	case f.DeclinedAt != nil:
		return TendererDeclined, "Declined"
	case st.awarded && f.SubmissionID == "":
		// A silent firm was never in the running: it did not tender.
		return TendererNoTender, "Did not tender"
	case st.awarded && f.subStatus == SubmissionWithdrawn:
		return TendererWithdrawn, "Withdrawn"
	case st.awarded:
		return TendererUnsuccessful, "Unsuccessful"
	case f.SubmissionID != "" && f.subStatus == SubmissionWithdrawn:
		return TendererWithdrawn, "Withdrawn"
	case f.SubmissionID != "":
		return TendererTendered, "Tendered " + sydneyMinute(*f.TenderedAt)
	case f.OpenedAt != nil:
		return TendererOpened, "Opened " + sydneyDay(*f.OpenedAt)
	case f.SentAt != nil && f.SendStatus == "failed":
		return TendererSendFailed, "Not sent: retry it from Messages"
	case f.SentAt != nil:
		return TendererSent, "Sent " + sydneyDay(*f.SentAt)
	}
	return TendererInvited, "Invited"
}

// particulars fills the sheet's particulars from the issued request and
// the tender row.
func (st *tenderState) particulars() TenderParticulars {
	p := st.report
	p.TimeZone = "Australia/Sydney"
	p.Contact = st.fields["contact"]
	if n, err := strconv.Atoi(st.fields["validity_days"]); err == nil && n > 0 {
		p.ValidityDays = n
	}
	p.ProposedClosesTime = DefaultClosingTime
	if c := st.tender.ClosesAt; c != nil {
		local := c.In(SydneyLocation())
		p.ProposedClosesOn, p.ProposedClosesTime = local.Format("2006-01-02"), local.Format("15:04")
	}
	p.QuestionsClose, p.QuestionsCloseDefault = st.questionsClose(st.tender.ClosesAt, st.tender.ReleasedAt)
	p.ValidUntil = st.tender.ValidUntil
	return p
}

// questionsClose is the questions-close date against a closing: the PM's
// own date on the tender when set, else SiteWise's default, 7 working days before that
// closing and never before the day of Release (a firm is never invited
// with questions already closed). The closing is the one nominated at
// Release, or the current one after an extension; never the request's
// proposed closing (F61). No closing, no default.
func (st *tenderState) questionsClose(closes, released *time.Time) (string, bool) {
	if st.questionsDate != "" {
		return st.questionsDate, false
	}
	if closes == nil {
		return "", false
	}
	d, ok := program.BusinessDayBefore(st.cal, SydneyDate(*closes), 7)
	if !ok {
		return "", false
	}
	if released != nil && d < SydneyDate(*released) {
		d = SydneyDate(*released)
	}
	return d, true
}

// releaseCheck says what stops Release now.
func (st *tenderState) releaseCheck(archived bool) TenderReleaseCheck {
	c := TenderReleaseCheck{Blockers: []string{}, NoEmail: []string{}}
	switch {
	case archived:
		c.Blockers = append(c.Blockers, "This project is archived.")
	case st.awarded:
		c.Blockers = append(c.Blockers, "This package is awarded.")
	case st.tender.ReleasedAt != nil:
		c.Blockers = append(c.Blockers, "Released "+sydneyMinute(*st.tender.ReleasedAt)+".")
	default:
		c.Blockers = append(c.Blockers, st.documentBlockers()...)
	}
	live := 0
	for _, f := range st.firms {
		if !f.Invited || f.DeclinedAt != nil {
			continue
		}
		live++
		if _, err := mail.ParseAddress(f.Email); f.Email == "" || err != nil {
			c.NoEmail = append(c.NoEmail, f.FirmID)
			c.Blockers = append(c.Blockers, "Add an email for "+f.FirmName+", or remove it.")
		}
	}
	if live == 0 {
		c.Blockers = append(c.Blockers, "Invite at least one firm.")
	}
	c.Ready = len(c.Blockers) == 0
	return c
}

func (st *tenderState) history(now time.Time) []TenderEvent {
	h := []TenderEvent{}
	if r := st.report.IssuedAt; r != nil {
		h = append(h, TenderEvent{At: *r, Kind: "issued", Words: fmt.Sprintf("%s issue %d issued", st.report.ReportTitle, st.report.IssueNumber)})
	}
	if r := st.tender.ReleasedAt; r != nil {
		var numbers []string
		for _, f := range st.firms {
			if f.Transmittal > 0 {
				numbers = append(numbers, TransmittalNumber(f.Transmittal))
			}
		}
		sort.Strings(numbers)
		words := "Released to " + countWords(len(numbers), "firm")
		if len(numbers) > 0 {
			words += " (" + strings.Join(numbers, ", ") + ")"
		}
		h = append(h, TenderEvent{At: *r, Kind: "released", Words: words})
	}
	for _, f := range st.firms {
		if f.DeclinedAt != nil {
			w := f.FirmName + " declined"
			if f.DeclinedReason != "" {
				w += ": " + f.DeclinedReason
			}
			h = append(h, TenderEvent{At: *f.DeclinedAt, Kind: "declined", Words: w, FirmID: f.FirmID})
		}
		if f.TenderedAt != nil {
			w := "Tender received from "
			if f.late {
				w = "Late tender received from "
			}
			h = append(h, TenderEvent{At: *f.TenderedAt, Kind: "tendered", Words: w + f.FirmName + ", " + sydneyMinute(*f.TenderedAt), FirmID: f.FirmID})
		}
		if f.LateAt != nil && !f.late {
			h = append(h, TenderEvent{At: *f.LateAt, Kind: "tendered", Words: "Late tender received from " + f.FirmName + ", " + sydneyMinute(*f.LateAt), FirmID: f.FirmID})
		}
	}
	h = append(h, st.addendaHistory()...)
	h = append(h, st.lettersHistory()...)
	if c, r := st.tender.ClosesAt, st.tender.ReleasedAt; c != nil && r != nil && !now.Before(*c) {
		h = append(h, TenderEvent{At: *c, Kind: "closed", Words: "Closed with " + countWords(st.tender.Tenders, "tender")})
	}
	sort.SliceStable(h, func(i, j int) bool { return h[i].At.Before(h[j].At) })
	return h
}

// PackageTenders is every live package's tender state, for the board and
// Attention, in one read-only snapshot.
func (s *Store) PackageTenders(ctx context.Context, org, project string, now time.Time) (map[string]PackageTender, map[string][]Tenderer, error) {
	if !validUUID(org) || !validUUID(project) {
		return nil, nil, ErrNotFound
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	return packageTendersTx(ctx, tx, org, project, now)
}

func packageTendersTx(ctx context.Context, tx pgx.Tx, org, project string, now time.Time) (map[string]PackageTender, map[string][]Tenderer, error) {
	states, _, err := tenderStates(ctx, tx, org, project, "", now)
	if err != nil {
		return nil, nil, err
	}
	tenders, firms := tenderMaps(states)
	return tenders, firms, nil
}

// ReadTenderSheet is the Tender sheet of one package, in one read-only
// snapshot. A member of a combined engagement reads its group's.
func (s *Store) ReadTenderSheet(ctx context.Context, org, project, pkg string, now time.Time) (TenderSheet, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) {
		return TenderSheet{}, ErrNotFound
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return TenderSheet{}, err
	}
	defer tx.Rollback(ctx)
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return TenderSheet{}, err
	}
	var archived bool
	var projectName string
	err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, name FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&archived, &projectName)
	if errors.Is(err, pgx.ErrNoRows) {
		return TenderSheet{}, ErrNotFound
	}
	if err != nil {
		return TenderSheet{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return TenderSheet{}, err
	}
	st := states[pkg]
	if st == nil {
		return TenderSheet{}, ErrNotFound
	}
	firms := st.firms
	if firms == nil {
		firms = []Tenderer{}
	}
	sheet := TenderSheet{questionsAt: st.questionsClose, PackageID: st.pkg, PackageTitle: st.title, Tender: st.tender, Particulars: st.particulars(), Tenderers: firms,
		Addenda: st.addenda, AddendumDraft: st.draft, Queries: []TenderQueryRow{}, History: st.history(now), Release: st.releaseCheck(archived), Receipt: []TenderReceipt{}}
	if sheet.Addenda == nil {
		sheet.Addenda = []Addendum{}
	}
	list := []*Addendum{}
	for i := range sheet.Addenda {
		list = append(list, &sheet.Addenda[i])
	}
	if sheet.AddendumDraft != nil {
		list = append(list, sheet.AddendumDraft)
	}
	if err := addendumDocuments(ctx, tx, org, project, list); err != nil {
		return TenderSheet{}, err
	}
	if sheet.Queries, err = readTenderQueries(ctx, tx, org, project, pkg, st.addenda, SydneyDate(now)); err != nil {
		return TenderSheet{}, err
	}
	sheet.History = withQueryHistory(sheet.History, sheet.Queries)
	// Close out (slice 5): the dialog's letters once awarded, and the
	// letters sent, which stay sent after an Undo of the award.
	if st.awarded || len(st.letters) > 0 {
		sheet.CloseOut = st.closeOut(projectName)
	}
	for _, l := range st.letters {
		if l.Kind == LetterClarification {
			sheet.Clarifications = append(sheet.Clarifications, l)
		}
	}
	if sheet.Clarifications == nil {
		sheet.Clarifications = []TenderLetter{}
	}
	if c := st.tender.ClosesAt; c != nil && st.tender.Status == TenderOut {
		if w, inside := AddendumWindowAt(*c, now); inside {
			sheet.AddendumWindow = &w
		}
	}
	// The receipt record is the closing's: shown once the package closes.
	if c := st.tender.ClosesAt; c != nil && st.tender.ReleasedAt != nil && !now.Before(*c) {
		if sheet.Receipt, err = tenderReceipts(ctx, tx, org, project, pkg); err != nil {
			return TenderSheet{}, err
		}
		if sheet.Receipt == nil {
			sheet.Receipt = []TenderReceipt{}
		}
	}
	return sheet, nil
}

// TenderSettings is the PM's closing and late switch before Release.
type TenderSettings struct {
	// SetCloses: ClosesAt is the closing to keep (nil clears it).
	SetCloses  bool
	ClosesAt   *time.Time
	AcceptLate *bool
	// SetDocuments: DocumentIDs is the whole transmittal (tender assembly
	// 4.1). SetRequest: RequestDocumentID is the PM's own tender document,
	// "" for the package's RFP or RFT. SetQuestionsClose: QuestionsClose is
	// a date, "" for SiteWise's default.
	SetDocuments      bool
	DocumentIDs       []string
	SetRequest        bool
	RequestDocumentID string
	SetQuestionsClose bool
	QuestionsClose    string
	// Version, when above zero, is the tender row's version the PM saw.
	Version int64
}

// SetTender writes the closing and the late switch before Release. After
// Release the closing moves only through an addendum (slice 3), so a
// released tender refuses.
func (s *Store) SetTender(ctx context.Context, org, project, pkg string, in TenderSettings, now time.Time) (PackageTender, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) {
		return PackageTender{}, ErrNotFound
	}
	if in.SetCloses && in.ClosesAt != nil && !in.ClosesAt.After(now) {
		return PackageTender{}, ErrTenderClosingPast
	}
	if in.SetDocuments {
		in.DocumentIDs = idList(unique(lowerAll(in.DocumentIDs)))
		if len(in.DocumentIDs) > GuestMaxDocuments {
			return PackageTender{}, fmt.Errorf("%w: a tender lists at most %d documents", ErrInvalidInput, GuestMaxDocuments)
		}
	}
	in.RequestDocumentID = strings.ToLower(in.RequestDocumentID)
	if in.SetQuestionsClose && in.QuestionsClose != "" && !validDate(in.QuestionsClose) {
		return PackageTender{}, fmt.Errorf("%w: give the questions close as a date", ErrInvalidInput)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PackageTender{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return PackageTender{}, err
	}
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return PackageTender{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return PackageTender{}, err
	}
	st := states[pkg]
	if st == nil {
		return PackageTender{}, ErrNotFound
	}
	if st.awarded {
		return PackageTender{}, ErrTenderAwarded
	}
	if st.tender.ReleasedAt != nil {
		return PackageTender{}, ErrTenderReleased
	}
	if in.Version > 0 && in.Version != st.tender.Version {
		return PackageTender{}, ErrConflict
	}
	closes, late := st.tender.ClosesAt, st.tender.AcceptLate
	if in.SetCloses {
		closes = in.ClosesAt
	}
	if in.AcceptLate != nil {
		late = *in.AcceptLate
	}
	named := st.tender.closesSet || in.SetCloses
	docs, request, questions := st.docs, st.requestDoc, st.questionsDate
	if in.SetDocuments {
		docs = in.DocumentIDs
	}
	if in.SetRequest {
		request = in.RequestDocumentID
	}
	if in.SetQuestionsClose {
		questions = in.QuestionsClose
	}
	// The questions close is a day from today to the closing (review I3):
	// a firm cannot ask by a day gone, or after tenders are in.
	if in.SetQuestionsClose && questions != "" && questions < SydneyDate(now) {
		return PackageTender{}, fmt.Errorf("%w: questions cannot close before today", ErrInvalidInput)
	}
	if questions != "" && closes != nil && questions > SydneyDate(*closes) {
		return PackageTender{}, fmt.Errorf("%w: questions must close on or before the closing date (%s)", ErrInvalidInput, DateWords(SydneyDate(*closes)))
	}
	// A document the PM puts on the tender is not a proposal the reader
	// opened by itself (review I2); a placed one stays commercial below.
	if in.SetDocuments {
		if err := notProposals(ctx, tx, org, project, docs); err != nil {
			return PackageTender{}, err
		}
	}
	if in.SetRequest && request != "" {
		if err := notProposals(ctx, tx, org, project, []string{request}); err != nil {
			return PackageTender{}, err
		}
	}
	// Each listed id is a document of this project and org, never a
	// commercial document or a sealed tender (Release refuses them too).
	if _, err := tx.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,accept_late,updated_at,closes_set,document_ids,request_document_id,questions_close)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8::text[]::uuid[],NULLIF($9,'')::uuid,NULLIF($10,'')::date)
ON CONFLICT (org_id,package_id) DO UPDATE SET closes_at=EXCLUDED.closes_at, accept_late=EXCLUDED.accept_late, closes_set=EXCLUDED.closes_set,
 document_ids=EXCLUDED.document_ids, request_document_id=EXCLUDED.request_document_id, questions_close=EXCLUDED.questions_close,
 version=package_tenders.version+1, updated_at=EXCLUDED.updated_at`,
		org, project, pkg, closes, late, now, named, docs, request, questions); err != nil {
		return PackageTender{}, err
	}
	// Checked with the row written (the transaction is dropped on a
	// refusal): the commercial rule reads the tender's own tender document
	// from it (F62).
	if in.SetDocuments {
		if err := checkTenderDocuments(ctx, tx, org, project, docs, now); err != nil {
			return PackageTender{}, err
		}
	}
	if in.SetRequest && request != "" {
		if err := checkTenderDocuments(ctx, tx, org, project, []string{request}, now); err != nil {
			return PackageTender{}, err
		}
	}
	// The RFP or RFT prints the tender's list: its draft is rebuilt in this
	// transaction, so the document and the tender never disagree.
	if in.SetDocuments {
		if err := s.rebuildTenderRFPs(ctx, tx, org, project, pkg); err != nil {
			return PackageTender{}, err
		}
	}
	if err := invitationEvent(ctx, tx, s, org, project, pkg, "tender"); err != nil {
		return PackageTender{}, err
	}
	states, _, err = tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return PackageTender{}, err
	}
	return states[pkg].tender, tx.Commit(ctx)
}

// DeclineInvitation marks an invited firm declined, with its reason, or
// takes the mark off. A firm that has tendered is not declined: its tender
// is withdrawn on the price table instead. A decline leaves the firm's link
// live: Undo puts the firm back as it was, link and all, and the PM revokes
// a link on Share. A tender a declined firm lodges still lands on its cell;
// it changes no decline, and the sheet shows the firm Declined until the PM
// takes the mark off.
func (s *Store) DeclineInvitation(ctx context.Context, org, project, pkg, firm string, declined bool, reason string, now time.Time) (Tenderer, error) {
	reason = strings.Join(strings.Fields(reason), " ")
	if len([]rune(reason)) > DeclinedReasonMax || !declined && reason != "" {
		return Tenderer{}, ErrInvalidInput
	}
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(firm) {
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
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return Tenderer{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Tenderer{}, err
	}
	st := states[pkg]
	if st == nil {
		return Tenderer{}, ErrNotFound
	}
	var f *Tenderer
	for i := range st.firms {
		if st.firms[i].FirmID == strings.ToLower(firm) && st.firms[i].Invited {
			f = &st.firms[i]
		}
	}
	if f == nil {
		return Tenderer{}, ErrNotFound
	}
	if declined && f.SubmissionID != "" && f.subStatus != SubmissionWithdrawn {
		return Tenderer{}, fmt.Errorf("%w: %s has tendered", ErrConflict, f.FirmName)
	}
	var at *time.Time
	if declined {
		at = &now
		if f.DeclinedAt != nil {
			at = f.DeclinedAt // a second decline only changes the reason
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE package_invitations SET declined_at=$5, declined_reason=$6 WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND firm_id=$4::uuid`,
		org, project, pkg, f.FirmID, at, reason); err != nil {
		return Tenderer{}, err
	}
	if err := invitationEvent(ctx, tx, s, org, project, pkg, "declined"); err != nil {
		return Tenderer{}, err
	}
	states, _, err = tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Tenderer{}, err
	}
	for _, t := range states[pkg].firms {
		if t.FirmID == f.FirmID {
			return t, tx.Commit(ctx)
		}
	}
	return Tenderer{}, ErrNotFound
}

// ReleaseFirm is one firm's part of a Release: the hash of its new link's
// token. The caller keeps the token only to write it into that firm's
// message.
type ReleaseFirm struct {
	FirmID    string
	TokenHash []byte
}

// ReleaseInput is the PM's press of Release: the closing (nil: none), the
// late switch, and one link and one message per firm.
type ReleaseInput struct {
	ClosesAt   *time.Time
	AcceptLate bool
	Firms      []ReleaseFirm
	Messages   []Outbound
}

// ReleaseTarget is one firm Release goes to, for the caller to write its
// message: read in the snapshot Release then checks again under its lock.
type ReleaseTarget struct {
	FirmID, FirmName, Email string
	// Linked: the firm holds a live link (an addendum's email says where
	// its documents are; a firm invited after Release may have none).
	Linked bool
}

// QuestionsCloseAt is the questions-close date a Release at now with this
// closing would print: the PM's date, or the default against that closing.
func (s TenderSheet) QuestionsCloseAt(closes *time.Time, now time.Time) string {
	if s.questionsAt == nil {
		return s.Particulars.QuestionsClose
	}
	q, _ := s.questionsAt(closes, &now)
	return q
}

// ReleaseTargets are the firms a Release now would go to, every invited
// firm not declined, with its address. TenderNoEmail when one has none.
func (s *Store) ReleaseTargets(ctx context.Context, org, project, pkg string, now time.Time) (TenderSheet, []ReleaseTarget, error) {
	sheet, err := s.ReadTenderSheet(ctx, org, project, pkg, now)
	if err != nil {
		return sheet, nil, err
	}
	var out []ReleaseTarget
	for _, f := range sheet.Tenderers {
		if f.Invited && f.DeclinedAt == nil {
			out = append(out, ReleaseTarget{FirmID: f.FirmID, FirmName: f.FirmName, Email: f.Email})
		}
	}
	return sheet, out, nil
}

// ReleaseTender sends the tender to every invited firm not declined, all
// or nothing, in one transaction under the project lock: it records the
// release and the closing, makes each firm's link and queues one message
// per firm (QueueOutboundSet's body). Each message must be To that firm's
// own address only and must not name another firm's address anywhere, or
// nothing is sent (ErrConflict). It refuses an archived project, a package
// with no issue, an awarded or already released package, and a firm with
// no email.
func (s *Store) ReleaseTender(ctx context.Context, org, project, pkg, actor string, in ReleaseInput, now time.Time) ([]MailMessage, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(actor) {
		return nil, ErrNotFound
	}
	if in.ClosesAt != nil && !in.ClosesAt.After(now) {
		return nil, ErrTenderClosingPast
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return nil, err
	}
	var archived bool
	err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if archived {
		return nil, ErrProjectArchived
	}
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return nil, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return nil, err
	}
	st := states[pkg]
	switch {
	case st == nil:
		return nil, ErrNotFound
	case st.awarded:
		return nil, ErrTenderAwarded
	case !st.issued:
		return nil, ErrTenderNotIssued
	case st.tender.ReleasedAt != nil:
		return nil, ErrTenderReleased
	}
	// No firm is sent another firm's prices: a transmittal that lists a
	// commercial document is refused before anything is sealed or queued.
	if err := refuseCommercial(ctx, tx, org, project, st.report.DocumentIDs); err != nil {
		return nil, err
	}
	// The release check again, under the lock: the tender document, the
	// list and its filing (tender assembly 4.1).
	if blockers := st.documentBlockers(); len(blockers) > 0 {
		return nil, TenderBlockedError{Words: blockers[0]}
	}
	// The messages list what Release freezes, or nothing goes.
	for _, m := range in.Messages {
		if !sameSet(m.DocumentIDs, st.report.DocumentIDs) {
			return nil, fmt.Errorf("%w: the documents changed while Release was open", ErrConflict)
		}
	}
	frozen := st.report.DocumentIDs
	emails := map[string]string{} // firm -> its address, lower case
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
	}
	if len(missing) > 0 {
		return nil, TenderNoEmail{Firms: missing}
	}
	if len(emails) == 0 {
		return nil, ErrTenderNoFirms
	}
	if err := checkReleaseSet(project, pkg, emails, in); err != nil {
		return nil, err
	}
	expires := now.Add(GuestMaxDays * 24 * time.Hour)
	for _, f := range in.Firms {
		g := GuestGrant{ID: newID(), OrgID: org, ProjectID: project, Kind: GuestPackage, SharedWith: emails[f.FirmID], PackageID: pkg, FirmID: f.FirmID, CreatedBy: actor, ExpiresAt: expires}
		if err := insertGuestGrantTx(ctx, tx, g, f.TokenHash, now); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO package_tenders (org_id,project_id,package_id,closes_at,released_at,accept_late,updated_at,closes_set,released_document_ids) VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$5,true,$7::text[]::uuid[])
ON CONFLICT (org_id,package_id) DO UPDATE SET closes_at=EXCLUDED.closes_at, released_at=EXCLUDED.released_at, accept_late=EXCLUDED.accept_late, closes_set=true,
 released_document_ids=EXCLUDED.released_document_ids, version=package_tenders.version+1, updated_at=EXCLUDED.updated_at`, org, project, pkg, in.ClosesAt, now, in.AcceptLate, frozen); err != nil {
		return nil, err
	}
	ids, err := queueOutboundSetTx(ctx, tx, org, in.Messages, now)
	if err != nil {
		return nil, err
	}
	if err := invitationEvent(ctx, tx, s, org, project, pkg, "released"); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.mailMessagesByID(ctx, org, project, ids)
}

// checkReleaseSet holds Release's one promise about addresses: one link
// and one message per live firm, each message To that firm's own address
// and nothing else, its project and package this one, and no other firm's
// address in its To, Cc or body. The handler built the messages; the store
// trusts none of it.
func checkReleaseSet(project, pkg string, emails map[string]string, in ReleaseInput) error {
	if len(in.Firms) != len(emails) || len(in.Messages) != len(emails) {
		return fmt.Errorf("%w: the firms changed while Release was open", ErrConflict)
	}
	linked := map[string]bool{}
	for _, f := range in.Firms {
		if _, ok := emails[f.FirmID]; !ok || linked[f.FirmID] || len(f.TokenHash) != 32 {
			return fmt.Errorf("%w: the firms changed while Release was open", ErrConflict)
		}
		linked[f.FirmID] = true
	}
	return checkFirmMessages(project, pkg, emails, in.Messages)
}

// GuestTenderOpen says whether a package link's tender takes a tender now
// (released, not awarded, and before closing or taking late tenders): its
// page takes larger uploads, several at once. A late tender a package
// accepts gets the same limits as one on time.
func (s *Store) GuestTenderOpen(ctx context.Context, g GuestGrant, now time.Time) (bool, error) {
	if g.Kind != GuestPackage {
		return false, nil
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	return guestTenderOpenTx(ctx, tx, g, now)
}

func guestTenderOpenTx(ctx context.Context, tx pgx.Tx, g GuestGrant, now time.Time) (bool, error) {
	var open bool
	err := tx.QueryRow(ctx, `SELECT t.released_at IS NOT NULL AND (t.closes_at IS NULL OR t.closes_at > $3 OR t.accept_late) AND NOT `+awardedExistsSQL+`
FROM package_tenders t WHERE t.org_id=$1::uuid AND t.package_id=`+linkTenderSQL, g.OrgID, g.PackageID, now).Scan(&open)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return open, err
}

// linkTenderSQL is the package whose tender a link ($2, a package of org
// $1) answers to: its group's when it was combined after the link was made,
// as routeToGroup routes it, else its own.
const linkTenderSQL = `COALESCE((SELECT k.group_id FROM packages k WHERE k.org_id=$1::uuid AND k.id=$2::uuid), $2::uuid)`

// TendersClosedError refuses a tender after closing on a package that does not
// take late tenders (decision D1). Words is what the firm is told.
type TendersClosedError struct{ Words string }

func (e TendersClosedError) Error() string { return e.Words }

// TendersClosedWords is "Tenders closed at 5:00 pm on 12 December.", or
// "Proposals closed at …" on an RFP (F61).
func TendersClosedWords(request string, closes time.Time) string {
	return reports.WordsFor(request).Many + " closed at " + closes.In(sydney).Format("3:04 pm on 2 January") + "."
}

// grantRequest is the kind of the request a package link answers ("rfp" or
// "rft"), for the words the firm reads; "" when none is issued.
func grantRequest(ctx context.Context, tx pgx.Tx, g GuestGrant) (string, error) {
	report, err := packageTenderReport(ctx, tx, g.OrgID, g.ProjectID, g.PackageID)
	if err != nil {
		return "", err
	}
	if report == "" {
		// No RFP or RFT (the PM's own tender document): the package's kind.
		lt, err := readLinkTender(ctx, tx, g)
		if err != nil || lt.kind == "" {
			return "", err
		}
		return requestForKind(lt.kind), nil
	}
	var kind string
	err = tx.QueryRow(ctx, `SELECT kind FROM reports WHERE org_id=$1::uuid AND id::text=$2`, g.OrgID, report).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// refuseLateTx is TendersClosedError when the link's package was released, has
// closed and does not take late tenders; nil otherwise.
func refuseLateTx(ctx context.Context, tx pgx.Tx, g GuestGrant, now time.Time) error {
	var closes *time.Time
	err := tx.QueryRow(ctx, `SELECT closes_at FROM package_tenders WHERE org_id=$1::uuid AND package_id=`+linkTenderSQL+`
 AND released_at IS NOT NULL AND NOT accept_late AND closes_at IS NOT NULL AND closes_at <= $3`, g.OrgID, g.PackageID, now).Scan(&closes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	request, err := grantRequest(ctx, tx, g)
	if err != nil {
		return err
	}
	return TendersClosedError{Words: TendersClosedWords(request, *closes)}
}

// GuestRefuseLate is refuseLateTx for the upload route, so a refused
// tender is refused before its bytes are read. OpenGuestQuote checks again
// under the project lock.
func (s *Store) GuestRefuseLate(ctx context.Context, g GuestGrant, now time.Time) error {
	if g.Kind != GuestPackage {
		return nil
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	return refuseLateTx(ctx, tx, g, now)
}

// markTenderStatus gives each firm card its tender status from the states
// read in the board's own snapshot. A card on a group's row reads the
// group's tender.
func markTenderStatus(states map[string]*tenderState, board map[string][]FirmCard) {
	for pkg, cards := range board {
		st := states[pkg]
		if st == nil {
			continue
		}
		for i := range cards {
			for _, f := range st.firms {
				if f.FirmID != "" && f.FirmID == cards[i].FirmID {
					cards[i].TenderStatus, cards[i].TenderWords = f.Status, f.Words
				}
			}
			// Each tender's own cell: a late one reads Late, beside an on-time
			// one from the same firm that reads Tendered.
			l, ok := st.lodged[cards[i].SubmissionID]
			if !ok || cards[i].SubmissionID == "" || (cards[i].TenderStatus != TendererTendered && cards[i].TenderStatus != TendererLate) {
				continue
			}
			cards[i].AddendaToCheck = st.missing[cards[i].SubmissionID]
			if l.late {
				cards[i].TenderStatus, cards[i].TenderWords = TendererLate, "Late "+sydneyMinute(l.at)
			} else {
				cards[i].TenderStatus, cards[i].TenderWords = TendererTendered, "Tendered "+sydneyMinute(l.at)
			}
		}
	}
}

// tenderMaps splits states into what the board and Attention read.
func tenderMaps(states map[string]*tenderState) (map[string]PackageTender, map[string][]Tenderer) {
	tenders, firms := map[string]PackageTender{}, map[string][]Tenderer{}
	for id, st := range states {
		tenders[id], firms[id] = st.tender, st.firms
	}
	return tenders, firms
}

// TenderAttention is a package's tender as reports.Attention reads it, and
// the board's firm cells with each one's Release and link state.
func TenderAttention(t PackageTender, firms []Tenderer, cards []FirmCard) (*reports.AttentionTender, []reports.AttentionFirm) {
	at := &reports.AttentionTender{Status: t.Status, ValidUntil: t.ValidUntil, Firms: t.Firms, Tenders: t.Tenders, Late: t.Late, AddendaToCheck: t.AddendaToCheck}
	if t.ClosesAt != nil {
		at.ClosesOn = SydneyDate(*t.ClosesAt)
	}
	if t.AwardedAt != nil {
		at.AwardedOn, at.LettersUnsent = SydneyDate(*t.AwardedAt), t.LettersUnsent
	}
	byFirm := map[string]Tenderer{}
	for _, f := range firms {
		byFirm[f.FirmID] = f
	}
	out := make([]reports.AttentionFirm, 0, len(cards))
	for _, c := range cards {
		af := reports.AttentionFirm{Quoted: c.SubmissionID != "", NeedsReview: c.NeedsReview}
		if f, ok := byFirm[c.FirmID]; ok && c.FirmID != "" {
			if f.SentAt != nil {
				af.SentOn = SydneyDate(*f.SentAt)
			}
			af.Opened, af.Declined = f.OpenedAt != nil, f.DeclinedAt != nil
		}
		out = append(out, af)
	}
	return at, out
}

// SetTendererEmail writes the contact email of a firm invited on the
// package: the firm record itself, as the Tender sheet's email cell edits
// it (plan 6.2). The firm must be invited on this package of this project.
// version, when not 0, is the firm's version the PM saw. "" clears it.
func (s *Store) SetTendererEmail(ctx context.Context, org, project, pkg, firm, email string, version int64, now time.Time) (Tenderer, error) {
	email = strings.TrimSpace(email)
	if email != "" {
		a, err := mail.ParseAddress(email)
		if err != nil || a.Address != email || a.Name != "" || len(email) > 254 {
			return Tenderer{}, fmt.Errorf("%w: give one email address, like name@example.com", ErrInvalidInput)
		}
	}
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(firm) {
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
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return Tenderer{}, err
	}
	var invited bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM package_invitations WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id=$3::uuid AND firm_id=$4::uuid)`,
		org, project, pkg, strings.ToLower(firm)).Scan(&invited); err != nil {
		return Tenderer{}, err
	}
	if !invited {
		return Tenderer{}, ErrNotFound
	}
	tag, err := tx.Exec(ctx, `UPDATE firms SET email=$3, updated_at=now(), version=version+1 WHERE org_id=$1::uuid AND id=$2::uuid AND ($4=0 OR version=$4)`,
		org, strings.ToLower(firm), email, version)
	if err != nil {
		return Tenderer{}, err
	}
	if tag.RowsAffected() == 0 {
		return Tenderer{}, ErrVersionConflict
	}
	if err := invitationEvent(ctx, tx, s, org, project, pkg, "email"); err != nil {
		return Tenderer{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return Tenderer{}, err
	}
	if st := states[pkg]; st != nil {
		for _, t := range st.firms {
			if t.FirmID == strings.ToLower(firm) {
				return t, tx.Commit(ctx)
			}
		}
	}
	return Tenderer{}, ErrNotFound
}
