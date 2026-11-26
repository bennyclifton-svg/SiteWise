package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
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
type FiguresHeldError struct{ ClosesAt time.Time }

func (e FiguresHeldError) Error() string {
	return "Figures are held until closing at " + ClosingWords(e.ClosesAt) + "."
}

func (e FiguresHeldError) Is(target error) bool { return target == ErrConflict }

// HeldWords is "Received 3:46 pm, held until closing": a held tender's
// place on the board, the sheet and in chat, with no figure.
func HeldWords(lodged time.Time) string {
	return "Received " + lodged.In(SydneyLocation()).Format("3:04 pm") + ", held until closing"
}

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
func holdCards(board map[string][]FirmCard, held map[string]time.Time) {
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
		}
	}
}

// holdTable takes every figure off a price table whose package's figures
// are held: each firm keeps its column, its file and when it came, and
// nothing priced. The comparison report, the export and chat read this.
func holdTable(t *PriceTable, until time.Time) {
	u := until
	t.HeldUntil = &u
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
