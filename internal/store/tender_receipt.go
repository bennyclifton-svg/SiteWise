package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"sitewise/internal/proposals"
)

// Receive and close (docs/plans/2026-11-26-tender-management.md, slice 2):
// the closing in force when a tender was lodged, late judged against it,
// figures held until closing (owner, D7) and the receipt record at closing.
// Nothing here calls Jev or the model.

// FiguresHeldError refuses a write to a held tender's figures, and is what
// every figure read says instead of an amount. It is a conflict (409).
// Document says it is a tender document that is sealed, not its figures.
type FiguresHeldError struct {
	ClosesAt time.Time
	Document bool
}

func (e FiguresHeldError) Error() string {
	what := "Figures are held"
	if e.Document {
		what = "This tender is sealed"
	}
	if e.ClosesAt.IsZero() {
		return what + " until closing."
	}
	return what + " until closing at " + ClosingWords(e.ClosesAt) + "."
}

func (e FiguresHeldError) Is(target error) bool { return target == ErrConflict }

// AsFiguresHeld is err as a FiguresHeldError when it is one, including the
// database's own refusal (migration 082's trigger, SQLSTATE SWH01, the
// closing in Unix seconds in its detail), so a write the Go check did not
// stop is still answered in the same words.
func AsFiguresHeld(err error) (FiguresHeldError, bool) {
	var held FiguresHeldError
	if errors.As(err, &held) {
		return held, true
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "SWH01" {
		if secs, perr := strconv.ParseInt(pg.Detail, 10, 64); perr == nil {
			return FiguresHeldError{ClosesAt: time.Unix(secs, 0)}, true
		}
		return FiguresHeldError{}, true
	}
	return FiguresHeldError{}, false
}

// heldUntil is the closing pkg's figures are held until at now, or nil:
// the one rule every figure read and write asks, the database function
// migration 082's trigger asks too. A member of a combined engagement
// answers to its group's tender.
func heldUntil(ctx context.Context, q querier, org, pkg string, now time.Time) (*time.Time, error) {
	if pkg == "" || !validUUID(pkg) {
		return nil, nil
	}
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT tender_figures_held($1::uuid, $2::uuid, $3)`, org, pkg, now).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return at, err
}

// heldPackages is every package of the project whose figures are held at
// now, with its closing: one read for the board, the report and Attention.
func heldPackages(ctx context.Context, q querier, org, project string, now time.Time) (map[string]time.Time, error) {
	rows, err := q.Query(ctx, `SELECT k.id::text, h.at FROM packages k
CROSS JOIN LATERAL (SELECT tender_figures_held(k.org_id, k.id, $3) AS at) h
WHERE k.org_id=$1::uuid AND k.project_id=$2::uuid AND h.at IS NOT NULL`, org, project, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = at
	}
	return out, rows.Err()
}

// FiguresHeldUntil is heldUntil for a caller outside the store: chat's
// prepared cards ask it before offering what the route would refuse.
func (s *Store) FiguresHeldUntil(ctx context.Context, org, pkg string, now time.Time) (*time.Time, error) {
	return heldUntil(ctx, s.pool, org, pkg, now)
}

// refuseHeld is FiguresHeldError when pkg's figures are held now. Every
// write to a tender's figures asks it first; the trigger backs it.
func refuseHeld(ctx context.Context, q querier, org, pkg string) error {
	at, err := heldUntil(ctx, q, org, pkg, time.Now())
	if err != nil || at == nil {
		return err
	}
	return FiguresHeldError{ClosesAt: *at}
}

// refuseHeldSubmissions is refuseHeld for the packages of these submissions.
func refuseHeldSubmissions(ctx context.Context, q querier, org string, subs []string) error {
	for _, sub := range subs {
		var pkg string
		err := q.QueryRow(ctx, `SELECT COALESCE(package_id::text,'') FROM submissions WHERE org_id=$1::uuid AND id::text=$2`, org, sub).Scan(&pkg)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := refuseHeld(ctx, q, org, pkg); err != nil {
			return err
		}
	}
	return nil
}

// markReading lets the reading that runs on a tender's arrival write its
// figures while they are held: the trigger lets through a transaction that
// set this, and set_config's third argument keeps it to this transaction.
// Only the two read commits call it; no screen, chat or Undo path does.
func markReading(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT set_config('sitewise.tender_reading', 'on', true)`)
	return err
}

// lodgedLate is a tender lodged by link at or after the closing in force
// when it arrived. The link refuses at the closing itself (refuseLateTx),
// so a tender taken at that instant is late too.
func lodgedLate(lodged, closesAtReceipt *time.Time) bool {
	return lodged != nil && closesAtReceipt != nil && !lodged.Before(*closesAtReceipt)
}

// lateSQL is lodgedLate in SQL over the submission alias x.
func lateSQL(x string) string {
	return `(` + x + `.closes_at_receipt IS NOT NULL AND ` + x + `.lodged_at >= ` + x + `.closes_at_receipt)`
}

// afterClosingSQL is which side of the closing submission x came, for the
// supersede rule only: a link lodgement by the closing in force when it
// came (lateSQL); a PM's own drop by its upload against its package's
// closing now, so a drop after closing never replaces a tender lodged on
// time. A PM's drop is still never marked Late.
func afterClosingSQL(x string) string {
	return `(CASE WHEN ` + x + `.lodged_at IS NOT NULL THEN ` + lateSQL(x) + `
 ELSE COALESCE((SELECT ` + x + `.created_at >= t.closes_at FROM packages k JOIN package_tenders t ON t.org_id=k.org_id AND t.package_id=COALESCE(k.group_id, k.id)
  WHERE k.org_id=` + x + `.org_id AND k.id=` + x + `.package_id AND t.released_at IS NOT NULL AND t.closes_at IS NOT NULL), false) END)`
}

// recordLodgementTx writes, on a tender just lodged by link, the time of
// lodgement and the closing in force then, when the link's package (or its
// group) was released. Not released: a quote by link as before, never late.
func recordLodgementTx(ctx context.Context, tx pgx.Tx, g GuestGrant, sub string, now time.Time) error {
	var closes *time.Time
	err := tx.QueryRow(ctx, `SELECT closes_at FROM package_tenders WHERE org_id=$1::uuid AND package_id=`+linkTenderSQL+` AND released_at IS NOT NULL`, g.OrgID, g.PackageID).Scan(&closes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE submissions SET lodged_at=$3, closes_at_receipt=$4 WHERE org_id=$1::uuid AND id=$2::uuid`, g.OrgID, sub, now, closes)
	return err
}

// TenderReceipt is one line of the receipt record at closing (plan 3.3
// item 10): a firm's tender on one side of the closing, with its files.
type TenderReceipt struct {
	FirmID   string `json:"firm_id,omitempty"`
	FirmName string `json:"firm_name"`
	// LodgedAt is the newest file's time: the server's time of lodgement
	// by link, or when the PM filed it.
	LodgedAt time.Time `json:"lodged_at"`
	// Late: lodged by link at or after the closing in force then.
	Late bool `json:"late"`
	// ByLink: every file came through the firm's link; a PM's own drop of
	// an emailed tender has no lodgement time and is never judged late.
	ByLink bool                `json:"by_link"`
	Files  []TenderReceiptFile `json:"files"`
}

// TenderReceiptFile is one file of a receipt line.
type TenderReceiptFile struct {
	SubmissionID string    `json:"submission_id"`
	Filename     string    `json:"filename"`
	LodgedAt     time.Time `json:"lodged_at"`
	// Replaced: a later lodgement before closing replaced it.
	Replaced bool `json:"replaced,omitempty"`
	// Withdrawn: the PM marked the tender withdrawn.
	Withdrawn bool `json:"withdrawn,omitempty"`
}

// tenderReceipts reads the receipt record of one package from its
// submissions: every file the package holds, grouped by firm and by side
// of the closing, oldest first.
func tenderReceipts(ctx context.Context, q querier, org, project, pkg string) ([]TenderReceipt, error) {
	rows, err := q.Query(ctx, `SELECT s.id::text, s.filename, COALESCE(s.firm_id::text,''), COALESCE(f.name,''), COALESCE(s.lodged_at, s.created_at), s.lodged_at, s.closes_at_receipt, s.status
FROM submissions s LEFT JOIN firms f ON f.org_id=s.org_id AND f.id=s.firm_id
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.package_id::text=$3 AND s.document_id IS NOT NULL
ORDER BY COALESCE(s.lodged_at, s.created_at), s.id`, org, project, pkg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TenderReceipt
	at := map[string]int{}
	for rows.Next() {
		var f TenderReceiptFile
		var firm, name, status string
		var lodged, closes *time.Time
		if err := rows.Scan(&f.SubmissionID, &f.Filename, &firm, &name, &f.LodgedAt, &lodged, &closes, &status); err != nil {
			return nil, err
		}
		f.Replaced = status == SubmissionSuperseded
		f.Withdrawn = status == SubmissionWithdrawn
		late := lodgedLate(lodged, closes)
		key := fmt.Sprintf("%s/%t", firm, late)
		if firm == "" {
			key = "file/" + f.SubmissionID // a firm not known yet stands alone
		}
		i, ok := at[key]
		if !ok {
			if name == "" {
				name = "Firm not known yet"
			}
			i = len(out)
			at[key] = i
			out = append(out, TenderReceipt{FirmID: firm, FirmName: name, Late: late, ByLink: true})
		}
		r := &out[i]
		r.Files = append(r.Files, f)
		r.ByLink = r.ByLink && lodged != nil
		if f.LodgedAt.After(r.LodgedAt) {
			r.LodgedAt = f.LodgedAt
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LodgedAt.Before(out[j].LodgedAt) })
	return out, nil
}

// holdCards takes every figure off the cards of packages whose figures are
// held: the board, the report, Attention and chat read the board, so none
// of them sees an amount. The card says when the tender came instead.
func holdCards(board map[string][]FirmCard, held map[string]time.Time, sealed map[string]SealedTender) {
	for pkg, until := range held {
		cards := board[pkg]
		for i := range cards {
			c := &cards[i]
			if c.SubmissionID == "" {
				continue
			}
			c.BaseTotal, c.KnownBase, c.StatedTotal, c.NotPriced, c.Unread, c.Lowest, c.LikeForLike = nil, 0, nil, 0, 0, false, false
			c.PILimitCents = nil
			u := until
			c.HeldUntil = &u
			if t, ok := sealed[c.SubmissionID]; ok {
				c.HeldRead = t.Read
			}
		}
	}
}

// holdTable takes every figure off a price table whose package's figures
// are held: each firm keeps its column, its file and when it came, and
// nothing priced. The comparison report, the export and chat read this.
func holdTable(t *PriceTable, until time.Time, sealed map[string]SealedTender) {
	u := until
	t.HeldUntil = &u
	t.HeldRead = map[string]string{}
	for _, c := range t.Columns {
		if s, ok := sealed[c.Submission.ID]; ok {
			t.HeldRead[c.Submission.ID] = s.Read
		}
	}
	for i := range t.Columns {
		c := &t.Columns[i]
		c.Submission.StatedTotal, c.Submission.PILimitCents = nil, nil
		*c = FirmColumn{Submission: c.Submission, Firm: c.Firm, Cells: map[string]proposals.Cell{}, Others: []proposals.Cell{}, Decisions: map[string]proposals.Decision{}, NeedsReview: c.NeedsReview}
	}
	for i := range t.Earlier {
		t.Earlier[i].StatedTotal, t.Earlier[i].PILimitCents = nil, nil
	}
	if t.Tender != nil {
		t.Tender.Columns, t.Tender.Adjustments, t.Tender.Suggested = []TenderColumn{}, []TenderAdjustment{}, 0
	}
}

// SealedTender is what anyone may know of a tender document while its
// package holds its figures (owner, 26 November 2026: a held tender's
// document is sealed until closing): that it came, when, how big, and
// whether it could be read. Never its text, its pages or its bytes.
type SealedTender struct {
	ClosesAt time.Time `json:"closes_at"`
	LodgedAt time.Time `json:"lodged_at"`
	Bytes    int64     `json:"bytes"`
	// Read is "read", "reading" or "unreadable".
	Read string `json:"read"`
}

// Words is "Tender received 3:46 pm, held until closing".
func (t SealedTender) Words() string {
	return "Tender received " + t.LodgedAt.In(SydneyLocation()).Format("3:04 pm") + ", held until closing"
}

// sealedSQL lists the documents of a project ($2) that are a tender on a
// package whose figures are held at $3, with what may be said of each. A
// document is sealed when any submission of it sits on a held package.
const sealedSQL = `SELECT s.document_id::text, s.id::text, h.at, COALESCE(s.lodged_at, s.created_at), COALESCE(f.byte_size, 0),
 CASE WHEN s.status='reading' OR d.status='pending' THEN 'reading'
  WHEN d.status='not_filed' OR (ds.pages > 0 AND ds.pages = cardinality(ds.empty_pages)) THEN 'unreadable'
  ELSE 'read' END
FROM submissions s
JOIN documents d ON d.org_id=s.org_id AND d.id=s.document_id
LEFT JOIN document_sources ds ON ds.org_id=d.org_id AND ds.document_id=d.id
LEFT JOIN files f ON f.org_id=d.org_id AND f.id=d.file_id
CROSS JOIN LATERAL (SELECT tender_figures_held(s.org_id, s.package_id, $3) AS at) h
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.package_id IS NOT NULL AND h.at IS NOT NULL`

// SealedDocuments is every sealed tender document of the project at now:
// the one rule the Documents list, the viewer, downloads, chat's document
// tools, shares, sends and deletion all ask.
func (s *Store) SealedDocuments(ctx context.Context, org, project string, now time.Time) (map[string]SealedTender, error) {
	return sealedDocuments(ctx, s.pool, org, project, now)
}

func sealedDocuments(ctx context.Context, q querier, org, project string, now time.Time) (map[string]SealedTender, error) {
	docs, _, err := sealedTenders(ctx, q, org, project, now)
	return docs, err
}

// sealedTenders is the seal by document and by submission.
func sealedTenders(ctx context.Context, q querier, org, project string, now time.Time) (map[string]SealedTender, map[string]SealedTender, error) {
	docs, subs := map[string]SealedTender{}, map[string]SealedTender{}
	if !validUUID(org) || !validUUID(project) {
		return docs, subs, nil
	}
	rows, err := q.Query(ctx, sealedSQL+` ORDER BY s.document_id, s.created_at`, org, project, now)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var doc, sub string
		var t SealedTender
		if err := rows.Scan(&doc, &sub, &t.ClosesAt, &t.LodgedAt, &t.Bytes, &t.Read); err != nil {
			return nil, nil, err
		}
		docs[doc], subs[sub] = t, t
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	if len(docs) == 0 {
		return docs, subs, nil
	}
	// A sealed tender split into sheets seals every sheet: each is its own
	// document with its own bytes and text.
	sheets, err := q.Query(ctx, `SELECT source_id::text, document_id::text FROM drawing_sheets WHERE org_id=$1::uuid AND source_id::text=ANY($2::text[])`, org, sealIDs(docs))
	if err != nil {
		return nil, nil, err
	}
	defer sheets.Close()
	for sheets.Next() {
		var source, sheet string
		if err := sheets.Scan(&source, &sheet); err != nil {
			return nil, nil, err
		}
		docs[sheet] = docs[source]
	}
	return docs, subs, sheets.Err()
}

// SealedDocument is one document's seal at now, or nil.
func (s *Store) SealedDocument(ctx context.Context, org, document string, now time.Time) (*SealedTender, error) {
	return sealedDocument(ctx, s.pool, org, document, now)
}

func sealedDocument(ctx context.Context, q querier, org, document string, now time.Time) (*SealedTender, error) {
	if !validUUID(org) || !validUUID(document) {
		return nil, nil
	}
	var project string
	err := q.QueryRow(ctx, `SELECT project_id::text FROM documents WHERE org_id=$1::uuid AND id=$2::uuid`, org, document).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	all, err := sealedDocuments(ctx, q, org, project, now)
	if err != nil {
		return nil, err
	}
	if t, ok := all[document]; ok {
		return &t, nil
	}
	return nil, nil
}

// refuseSealed is FiguresHeldError when any of the documents is sealed.
func refuseSealed(ctx context.Context, q querier, org, project string, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	all, err := sealedDocuments(ctx, q, org, project, now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if t, ok := all[strings.ToLower(id)]; ok {
			return FiguresHeldError{ClosesAt: t.ClosesAt, Document: true}
		}
	}
	return nil
}

// sealIDs is the sealed documents' ids, for a query's exclusion list.
func sealIDs(m map[string]SealedTender) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	return ids
}

// sealViews marks the sealed documents of a list and takes everything off
// them but their name and when they came: no fields read from them, no
// title, number or revision, no text counts.
func sealViews(views []DocumentView, sealed map[string]SealedTender) {
	for i := range views {
		t, ok := sealed[views[i].ID]
		if !ok {
			continue
		}
		sealView(&views[i], t)
	}
}

func sealView(v *DocumentView, t SealedTender) {
	*v = DocumentView{ID: v.ID, ProjectID: v.ProjectID, Filename: v.Filename, Status: v.Status, ProfileRead: v.ProfileRead, CreatedAt: v.CreatedAt,
		Fields: []FieldView{}, Sealed: &t}
}

// sealedDocSQL is SealedDocuments as a condition on the document alias x,
// for the profile's reading queries (a sheet of a sealed set included).
func sealedDocSQL(x string) string {
	return `EXISTS(SELECT 1 FROM submissions hs WHERE hs.org_id=` + x + `.org_id AND hs.package_id IS NOT NULL
 AND (hs.document_id=` + x + `.id OR hs.document_id IN (SELECT sh.source_id FROM drawing_sheets sh WHERE sh.org_id=` + x + `.org_id AND sh.document_id=` + x + `.id))
 AND tender_figures_held(hs.org_id, hs.package_id, now()) IS NOT NULL)`
}
