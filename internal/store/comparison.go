package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"sitewise/internal/invoices"
	"sitewise/internal/procurement"
	"sitewise/internal/proposals"
	"sitewise/internal/rfp"
)

// FirmColumn is one firm in a package's price table. Totals are computed in
// Go from the stored cells.
type FirmColumn struct {
	AppointmentRows  []AppointmentRow `json:"appointment_rows,omitempty"`
	AppointmentTotal *int64           `json:"-"`
	// AppointmentBasis is how the included source fees relate to the
	// letter's printed total: BasisReconciled, BasisListed or "".
	AppointmentBasis string                 `json:"appointment_basis,omitempty"`
	Quote            *proposals.QuoteReview `json:"quote,omitempty"`
	// AwardStages are the source stages that add to the confirmed fee, so
	// the award can write them as separate lines. Empty otherwise.
	AwardStages   []proposals.QuotedFee         `json:"award_stages,omitempty"`
	Builder       *proposals.BuilderReview      `json:"builder,omitempty"`
	Submission    Submission                    `json:"submission"`
	Firm          *Firm                         `json:"firm"`
	Cells         map[string]proposals.Cell     `json:"cells"`
	Others        []proposals.Cell              `json:"others"`
	Totals        proposals.Column              `json:"-"`
	NeedsReview   bool                          `json:"needs_review"`
	Decisions     map[string]proposals.Decision `json:"decisions"`
	UndoAlignment bool                          `json:"undo_alignment"`
	// Tender is the firm's tender pass, when one was asked for.
	Tender *TenderColumn `json:"-"`
}

// PriceTable is a package's schedule down the side and its firms across.
type PriceTable struct {
	Builder    bool           `json:"builder"`
	PackageID  string         `json:"package_id"`
	Title      string         `json:"title"`
	Discipline string         `json:"discipline_id"`
	Lifecycle  string         `json:"lifecycle_status"`
	Items      []ScheduleItem `json:"items"`
	Columns    []FirmColumn   `json:"columns"`
	// Group is set for a combined engagement: its disciplines in order and
	// the rows of members that left (shown, never awarded).
	Group *GroupTable `json:"group,omitempty"`
	// Earlier is superseded, withdrawn and not-a-proposal submissions,
	// kept and shown below the table.
	Earlier []Submission `json:"earlier"`
	// Tender is the two tender tables (contract C5).
	Tender *TenderTable `json:"-"`
	// HeldUntil is set while the package's figures are held (owner, D7):
	// the table then carries no figure (holdTable).
	HeldUntil *time.Time `json:"held_until,omitempty"`
	// HeldRead says of each held tender, by submission, only whether it
	// could be read: "read", "reading" or "unreadable".
	HeldRead map[string]string `json:"held_read,omitempty"`
}

// liveColumn is a submission that appears in the table.
func liveColumn(status string) bool {
	switch status {
	case SubmissionReading, SubmissionReceived, SubmissionNeedsReview, SubmissionAwarded, SubmissionUnsuccess:
		return true
	}
	return false
}

// ReadPriceTable is one package's price table in one read-only snapshot,
// its figures held or not as the clock has it now.
func (s *Store) ReadPriceTable(ctx context.Context, org, project, pkg string) (PriceTable, error) {
	return s.ReadPriceTableAt(ctx, org, project, pkg, time.Now())
}

// ReadPriceTableAt is ReadPriceTable with the caller's clock for the hold.
func (s *Store) ReadPriceTableAt(ctx context.Context, org, project, pkg string, now time.Time) (PriceTable, error) {
	// The read keeps the package's rows in step with its RFP as it goes, so
	// it can meet a writer doing the same (a reading that has just landed).
	// The snapshot then refuses to serialize; the read simply starts again.
	var t PriceTable
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if t, err = s.readPriceTableOnce(ctx, org, project, pkg, now); !serializationFailure(err) {
			return t, err
		}
	}
	return t, err
}

func serializationFailure(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "40001"
}

func (s *Store) readPriceTableOnce(ctx context.Context, org, project, pkg string, now time.Time) (PriceTable, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return PriceTable{}, err
	}
	defer tx.Rollback(ctx)
	t, err := s.priceTable(ctx, tx, org, project, pkg)
	if err != nil {
		return t, err
	}
	// Held figures are taken off here, the one door every price table
	// read goes through: the screen, the report, the export and chat.
	until, err := heldUntil(ctx, tx, org, pkg, now)
	if err != nil {
		return t, err
	}
	if until != nil {
		_, sealed, err := sealedTenders(ctx, tx, org, project, now)
		if err != nil {
			return t, err
		}
		holdTable(&t, *until, sealed)
	}
	return t, tx.Commit(ctx)
}

func (s *Store) priceTable(ctx context.Context, tx pgx.Tx, org, project, pkg string) (PriceTable, error) {
	t := PriceTable{PackageID: pkg, Items: []ScheduleItem{}, Columns: []FirmColumn{}, Earlier: []Submission{}}
	err := tx.QueryRow(ctx, `SELECT title, COALESCE(discipline_id,''), lifecycle_status FROM packages WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=$3`, org, project, pkg).Scan(&t.Title, &t.Discipline, &t.Lifecycle)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	if t.Builder, err = builderPackage(ctx, tx, org, pkg); err != nil {
		return t, err
	}
	group, err := groupPackage(ctx, tx, org, project, pkg)
	if err != nil {
		return t, err
	}
	if group {
		g, err := s.ensureGroupSchedule(ctx, tx, org, project, pkg)
		if err != nil {
			return t, err
		}
		t.Group = groupTable(g)
	} else if err := s.ensureSchedule(ctx, tx, org, project, pkg); err != nil {
		return t, err
	}
	items, err := readSchedule(ctx, tx, org, pkg)
	if err != nil {
		return t, err
	}
	var live []rfp.ScheduleItem
	for _, it := range items {
		if !it.Retired {
			t.Items = append(t.Items, it)
			live = append(live, it.ScheduleItem)
		} else if t.Group != nil && t.Group.left(it.Key) {
			t.Group.Left = append(t.Group.Left, it)
		}
	}
	cols, earlier, extras, err := s.packageColumnsTender(ctx, tx, org, project, pkg, live)
	if err != nil {
		return t, err
	}
	t.Columns, t.Earlier = cols, earlier
	t.Tender = &TenderTable{Rows: tenderRowsOf(t.Items), Columns: []TenderColumn{}, Adjustments: extras.Adjustments, Suggested: extras.Suggested}
	if t.Tender.Adjustments == nil {
		t.Tender.Adjustments = []TenderAdjustment{}
	}
	if t.Tender.Version, t.Tender.On, err = tenderVersion(ctx, tx, org, pkg); err != nil {
		return t, err
	}
	for i := range cols {
		if cols[i].Tender != nil {
			t.Tender.Columns = append(t.Tender.Columns, *cols[i].Tender)
		}
	}
	return t, nil
}

// packageColumns loads every submission of one package with its firm, cells
// and decisions, and computes each live column's totals.
func (s *Store) packageColumns(ctx context.Context, tx pgx.Tx, org, project, pkg string, all []rfp.ScheduleItem) ([]FirmColumn, []Submission, error) {
	cols, earlier, _, err := s.packageColumnsTender(ctx, tx, org, project, pkg, all)
	return cols, earlier, err
}

// packageColumnsTender is packageColumns with the package's adds and subs.
func (s *Store) packageColumnsTender(ctx context.Context, tx pgx.Tx, org, project, pkg string, all []rfp.ScheduleItem) ([]FirmColumn, []Submission, tenderExtras, error) {
	var extras tenderExtras
	cols, earlier, err := s.packageColumnsInner(ctx, tx, org, project, pkg, all, &extras)
	return cols, earlier, extras, err
}

func (s *Store) packageColumnsInner(ctx context.Context, tx pgx.Tx, org, project, pkg string, all []rfp.ScheduleItem, extras *tenderExtras) ([]FirmColumn, []Submission, error) {
	// The "Not broken down" row belongs to tender-read columns only: an
	// old-style column's totals and review must not see it.
	var items []rfp.ScheduleItem
	var stored []ScheduleItem
	lumpSum := false
	for _, it := range all {
		lumpSum = lumpSum || it.Key == "stage:lump_sum"
	}
	for _, it := range all {
		stored = append(stored, ScheduleItem{ScheduleItem: it})
		// A head contract that still has its single quoted-price row is
		// judged on that row alone when read the old way: the Main Works
		// rows beside it belong to tender-read columns.
		works := lumpSum && it.Base && it.Key != "stage:lump_sum" && !strings.HasPrefix(it.Key, "comparison:")
		if !isTenderKey(it.Key) && !works {
			items = append(items, it)
		}
	}
	isBuilder, err := builderPackage(ctx, tx, org, pkg)
	if err != nil {
		return nil, nil, err
	}
	isGroup, err := groupPackage(ctx, tx, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	// Firms stand in the order the manager set (firm_order), then as received.
	rows, err := tx.Query(ctx, `SELECT s.id::text FROM submissions s JOIN packages p ON p.org_id=s.org_id AND p.id=s.package_id
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.package_id::text=$3
ORDER BY array_position(p.firm_order, s.id) NULLS LAST, s.received_on, s.created_at`, org, project, pkg)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	cols := []FirmColumn{}
	earlier := []Submission{}
	var totals []proposals.Column
	for _, id := range ids {
		sub, err := readSubmission(ctx, tx, org, id)
		if err != nil {
			return nil, nil, err
		}
		if !liveColumn(sub.Status) {
			earlier = append(earlier, sub)
			continue
		}
		col := FirmColumn{Submission: sub, Cells: map[string]proposals.Cell{}, Others: []proposals.Cell{}}
		if sub.FirmID != "" {
			f, err := readFirm(ctx, tx, org, sub.FirmID)
			if err != nil {
				return nil, nil, err
			}
			col.Firm = &f
		}
		cells, err := tx.Query(ctx, `SELECT id::text, COALESCE(item_key,''), label, amount_cents, state, basis, page, passage, band, decided_by
FROM submission_prices WHERE org_id=$1::uuid AND submission_id::text=$2 ORDER BY ordinal, id`, org, id)
		if err != nil {
			return nil, nil, err
		}
		for cells.Next() {
			var c proposals.Cell
			var page int32
			if err := cells.Scan(&c.ID, &c.Key, &c.Label, &c.Cents, &c.State, &c.Basis, &page, &c.Passage, &c.Band, &c.DecidedBy); err != nil {
				cells.Close()
				return nil, nil, err
			}
			c.Page = int(page)
			// An unread cell is stored without a figure; show it as unread.
			if c.Band == proposals.BandBlank && c.DecidedBy == proposals.ByJev || c.Band == proposals.BandGrey {
				c.State = ""
				c.Cents = nil
			}
			if c.Key == "" {
				col.Others = append(col.Others, c)
				continue
			}
			col.Cells[c.Key] = c
		}
		cells.Close()
		if err := cells.Err(); err != nil {
			return nil, nil, err
		}
		if col.Decisions, err = submissionDecisions(ctx, tx, org, id); err != nil {
			return nil, nil, err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM comparison_alignment WHERE org_id=$1::uuid AND submission_id=$2::uuid AND version=$3)`, org, id, sub.Version).Scan(&col.UndoAlignment); err != nil {
			return nil, nil, err
		}
		col.Totals = proposals.Totals(items, col.Cells, col.Others, sub.StatedTotal)
		if isGroup {
			// A group is compared and awarded on its fee schedule's cells:
			// a source quote's stages would land under one line, not each
			// discipline's, so they are not offered here.
			col.Totals = proposals.GroupTotals(items, col.Cells, col.Others, sub.StatedTotal)
		} else if !isBuilder {
			col.Quote, err = quotedReview(ctx, tx, org, id)
			if err != nil {
				return nil, nil, err
			}
			if _, confirmed := col.Cells["comparison:appointment"]; col.Quote != nil || confirmed {
				appointmentItems := []rfp.ScheduleItem{{Key: "comparison:appointment", Kind: rfp.ItemStage, Base: true}}
				for _, it := range items {
					if strings.HasPrefix(it.Key, "comparison:") && it.Key != "comparison:appointment" {
						appointmentItems = append(appointmentItems, it)
					}
				}
				col.Totals = proposals.Totals(appointmentItems, col.Cells, nil, nil)
				// Use the printed ex-GST total once, never its source breakdown.
				displayCells := make(map[string]proposals.Cell, len(col.Cells)+1)
				for key, cell := range col.Cells {
					displayCells[key] = cell
				}
				if _, ok := displayCells["comparison:appointment"]; !ok && sub.GSTBasis == "ex" && sub.StatedTotal != nil {
					displayCells["comparison:appointment"] = proposals.Cell{State: proposals.StatePriced, Cents: sub.StatedTotal}
				}
				col.AppointmentTotal = proposals.Totals(appointmentItems, displayCells, nil, nil).BaseTotal
			}
			if a, ok := col.Cells["comparison:appointment"]; ok && a.DecidedBy == proposals.ByUser && a.State == proposals.StatePriced && a.Cents != nil {
				col.AwardStages = awardStages(col.Quote, *a.Cents)
			}
			if col.Quote != nil {
				col.AppointmentRows, col.AppointmentTotal, col.AppointmentBasis = appointmentRows(items, col)
				for key := range col.Decisions {
					if strings.HasPrefix(key, appointmentPrefix) {
						col.Totals.BaseTotal = col.AppointmentTotal
						col.Totals.KnownBase = 0
						col.Totals.NotPriced, col.Totals.Unread = 0, 0
						for _, row := range col.AppointmentRows {
							if row.Included {
								if row.Amount != nil {
									c, ok, _ := invoices.ParseCents(*row.Amount)
									if ok {
										col.Totals.KnownBase += c
									}
								} else if row.State != proposals.StateIncluded {
									col.Totals.NotPriced++
								}
							}
						}
						break
					}
				}
			}
		}
		if isBuilder {
			col.Builder, err = builderReview(ctx, tx, org, id)
			if err != nil {
				return nil, nil, err
			}
		}
		col.NeedsReview = needsReview(items, col)
		cols = append(cols, col)
		totals = append(totals, col.Totals)
	}
	hasQuoted := false
	for _, col := range cols {
		hasQuoted = hasQuoted || col.Quote != nil
	}
	if !isBuilder && !hasQuoted {
		proposals.MarkLowest(totals)
	}
	live := make([]string, len(cols))
	for i := range cols {
		live[i] = cols[i].Submission.ID
	}
	tcols, more, err := packageTender(ctx, tx, org, pkg, stored, live)
	if err != nil {
		return nil, nil, err
	}
	*extras = more
	applyTender(cols, totals, tcols)
	for i := range cols {
		cols[i].Totals = totals[i]
	}
	return cols, earlier, nil
}

// needsReview is a column a PM should look at before relying on it: a base
// cell unread or amber, a gap to the stated total, or a flag that changes
// how the price reads.
func needsReview(items []rfp.ScheduleItem, c FirmColumn) bool {
	if c.Submission.Status == SubmissionReading || c.Submission.Status == SubmissionNeedsReview || c.Totals.Gap != nil || c.Firm == nil || c.Firm.Status == "draft" {
		return true
	}
	for _, it := range items {
		if !it.Price() {
			continue
		}
		cell, ok := c.Cells[it.Key]
		if !ok || cell.State == "" || cell.Band == proposals.BandAmber || cell.Band == proposals.BandGrey {
			return true
		}
	}
	for _, f := range c.Submission.Flags {
		switch f {
		case proposals.FlagOptionsAB, proposals.FlagRatesOnly, proposals.FlagNoText, proposals.FlagTotalGap:
			return true
		}
	}
	return false
}

func readFirm(ctx context.Context, q querier, org, id string) (Firm, error) {
	var f Firm
	err := q.QueryRow(ctx, `SELECT id::text,name,COALESCE(abn,''),address,contact,email,phone,status,version FROM firms WHERE org_id=$1::uuid AND id::text=$2`, org, id).Scan(&f.ID, &f.Name, &f.ABN, &f.Address, &f.Contact, &f.Email, &f.Phone, &f.Status, &f.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// FirmCard is one firm under a package on the Procurement page: a proposal,
// or an invited firm with none yet (status "invited", no submission).
type FirmCard struct {
	SubmissionID string `json:"submission_id"`
	FirmID       string `json:"firm_id,omitempty"`
	FirmName     string `json:"firm_name"`
	InvitedOn    string `json:"invited_on,omitempty"`
	Filename     string `json:"filename"`
	ReceivedOn   string `json:"received_on"`
	Status       string `json:"status"`
	BaseTotal    *int64 `json:"-"`
	KnownBase    int64  `json:"-"`
	// StatedTotal is the firm's own printed total (ex GST), shown until the
	// schedule cells are priced.
	StatedTotal *int64   `json:"-"`
	NotPriced   int      `json:"not_priced"`
	Unread      int      `json:"unread"`
	Lowest      bool     `json:"lowest"`
	NeedsReview bool     `json:"needs_review"`
	Flags       []string `json:"flags"`
	// PIExpiresOn is the last day of the professional indemnity period the
	// document states; PIExpired is true once that day has passed in Sydney.
	PIExpiresOn  string `json:"pi_expires_on,omitempty"`
	PIExpired    bool   `json:"pi_expired,omitempty"`
	PILimitCents *int64 `json:"pi_limit_cents,omitempty"`
	// Combined marks an unplaced proposal filed as a combined discipline
	// ("Services Engineer"): the PM combines rows for it or places it.
	Combined bool `json:"combined,omitempty"`
	// LikeForLike marks a tender-read firm: its figure is the tender sum
	// plus the applied adds and subs.
	LikeForLike bool `json:"like_for_like,omitempty"`
	// Linked: the firm holds a live guest link to this row's RFP or RFT;
	// LinkOpenedOn is the Sydney date it was last opened, "" if never
	// (docs/plans/2026-11-17-guest-access.md, Task 6).
	Linked       bool   `json:"linked,omitempty"`
	LinkOpenedOn string `json:"link_opened_on,omitempty"`
	// TenderIssued: the row's RFP or RFT has an issue, so the firm can be
	// sent a link to it.
	TenderIssued bool `json:"tender_issued,omitempty"`
	// TenderStatus is the firm's status in its package's tender (invited,
	// sent, opened, tendered, late, declined, withdrawn, successful,
	// unsuccessful) and TenderWords the same in words, worked out at read
	// (docs/plans/2026-11-26-tender-management.md, section 4).
	TenderStatus string `json:"tender_status,omitempty"`
	TenderWords  string `json:"tender_words,omitempty"`
	// HeldUntil is set on a tender whose package holds its figures until
	// closing (owner, D7): the card then carries no figure (holdCards).
	HeldUntil *time.Time `json:"held_until,omitempty"`
	// AddendaToCheck are the addenda (by number) issued before this tender
	// came that it does not acknowledge: amber "to check" on its cell.
	AddendaToCheck []int `json:"addenda_to_check,omitempty"`
	// HeldRead is whether a held tender could be read ("read", "reading",
	// "unreadable"): the PM sees it arrived and was legible, nothing more.
	HeldRead string `json:"held_read,omitempty"`
	// joined is when the card's firm took its place on the row.
	joined time.Time
}

// CardInvited is an invited firm's card: named before its quote arrived.
const CardInvited = "invited"

// ProcurementBoard is every package's live firm cards, and the submissions
// read but not yet tied to a package, in one snapshot.
func (s *Store) ProcurementBoard(ctx context.Context, org, project string) (map[string][]FirmCard, []FirmCard, error) {
	out, loose, _, err := s.ProcurementBoardAt(ctx, org, project, time.Now())
	return out, loose, err
}

// BoardTenders is each live package's tender state and firms, read in the
// board's own snapshot so the cards, the RFP/RFT cell and Attention agree.
type BoardTenders struct {
	Tenders map[string]PackageTender
	Firms   map[string][]Tenderer
}

// ProcurementBoardAt is the board with its tender states, worked out once
// at now.
func (s *Store) ProcurementBoardAt(ctx context.Context, org, project string, now time.Time) (map[string][]FirmCard, []FirmCard, BoardTenders, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, nil, BoardTenders{}, err
	}
	defer tx.Rollback(ctx)
	out, loose, tenders, err := s.procurementBoardTendersTx(ctx, tx, org, project, now)
	if err != nil {
		return nil, nil, BoardTenders{}, err
	}
	return out, loose, tenders, tx.Commit(ctx)
}

// procurementBoardTendersTx is the board and its tender states on the
// caller's snapshot, each card marked with its firm's tender status.
func (s *Store) procurementBoardTendersTx(ctx context.Context, tx pgx.Tx, org, project string, now time.Time) (map[string][]FirmCard, []FirmCard, BoardTenders, error) {
	out, loose, err := s.procurementBoardTx(ctx, tx, org, project)
	if err != nil {
		return nil, nil, BoardTenders{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, "", now)
	if err != nil {
		return nil, nil, BoardTenders{}, err
	}
	markTenderStatus(states, out)
	held, err := heldPackages(ctx, tx, org, project, now)
	if err != nil {
		return nil, nil, BoardTenders{}, err
	}
	var sealed map[string]SealedTender
	if len(held) > 0 {
		if _, sealed, err = sealedTenders(ctx, tx, org, project, now); err != nil {
			return nil, nil, BoardTenders{}, err
		}
	}
	holdCards(out, held, sealed)
	var b BoardTenders
	b.Tenders, b.Firms = tenderMaps(states)
	return out, loose, b, nil
}

// procurementBoardTx is the board on the caller's snapshot, so the project
// report counts firms and quotes exactly as Procurement and chat do.
func (s *Store) procurementBoardTx(ctx context.Context, tx pgx.Tx, org, project string) (map[string][]FirmCard, []FirmCard, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT package_id::text FROM submissions WHERE org_id=$1::uuid AND project_id=$2::uuid AND package_id IS NOT NULL`, org, project)
	if err != nil {
		return nil, nil, err
	}
	var pkgs []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, nil, err
		}
		pkgs = append(pkgs, p)
	}
	rows.Close()
	invited, err := boardInvitations(ctx, tx, org, project)
	if err != nil {
		return nil, nil, err
	}
	joined, err := firmsJoined(ctx, tx, org, project)
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]FirmCard{}
	for _, pkg := range pkgs {
		items, err := readSchedule(ctx, tx, org, pkg)
		if err != nil {
			return nil, nil, err
		}
		var live []rfp.ScheduleItem
		for _, it := range items {
			if !it.Retired {
				live = append(live, it.ScheduleItem)
			}
		}
		cols, earlier, err := s.packageColumns(ctx, tx, org, project, pkg, live)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range cols {
			out[pkg] = append(out[pkg], cardOf(c))
		}
		// A document dropped on the row that is not a proposal but names a
		// firm (an invited builder's email, a consultant's advice) shows that
		// firm as named. Nothing is priced or awarded from it (Walsh, 2026-10-27).
		for _, sub := range earlier {
			if sub.Status != SubmissionNotProposal || sub.FirmID == "" {
				continue
			}
			f, err := readFirm(ctx, tx, org, sub.FirmID)
			if err != nil {
				return nil, nil, err
			}
			out[pkg] = append(out[pkg], cardOf(FirmColumn{Submission: sub, Firm: &f}))
		}
	}
	// Invited firms take their cells, and every firm keeps the cell it first
	// took (owner, 11 Nov 2026).
	for pkg := range invited {
		if _, ok := out[pkg]; !ok {
			out[pkg] = nil
		}
	}
	for pkg, cards := range out {
		out[pkg] = placeFirms(pkg, cards, invited[pkg], joined)
	}
	if err := markGuestLinks(ctx, tx, org, project, out); err != nil {
		return nil, nil, err
	}
	loose := []FirmCard{}
	// A proposal filed as the combined services discipline is marked, so
	// Procurement offers Combine for this proposal (slice 5).
	rows, err = tx.Query(ctx, `SELECT s.id::text, COALESCE(d.value,'')=$3 FROM submissions s
LEFT JOIN decisions d ON d.org_id=s.org_id AND d.document_id=s.document_id AND d.field='discipline'
WHERE s.org_id=$1::uuid AND s.project_id=$2::uuid AND s.package_id IS NULL AND s.status IN ('reading','received','needs_review') ORDER BY s.created_at`, org, project, procurement.ServicesFiling)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	combined := map[string]bool{}
	for rows.Next() {
		var id string
		var services bool
		if err := rows.Scan(&id, &services); err != nil {
			rows.Close()
			return nil, nil, err
		}
		ids = append(ids, id)
		combined[id] = services
	}
	rows.Close()
	for _, id := range ids {
		sub, err := readSubmission(ctx, tx, org, id)
		if err != nil {
			return nil, nil, err
		}
		c := FirmColumn{Submission: sub}
		if sub.FirmID != "" {
			if f, err := readFirm(ctx, tx, org, sub.FirmID); err == nil {
				c.Firm = &f
			}
		}
		card := cardOf(c)
		card.NeedsReview = true
		card.Combined = combined[id]
		loose = append(loose, card)
	}
	return out, loose, nil
}

func cardOf(c FirmColumn) FirmCard {
	card := FirmCard{SubmissionID: c.Submission.ID, FirmID: c.Submission.FirmID, joined: c.Submission.CreatedAt, Filename: c.Submission.Filename, ReceivedOn: c.Submission.ReceivedOn, Status: c.Submission.Status,
		BaseTotal: c.Totals.BaseTotal, KnownBase: c.Totals.KnownBase, StatedTotal: c.Submission.StatedTotal, NotPriced: c.Totals.NotPriced, Unread: c.Totals.Unread, Lowest: c.Totals.Lowest,
		NeedsReview: c.NeedsReview, Flags: stringsOrEmpty(c.Submission.Flags),
		PIExpiresOn: c.Submission.PIExpiresOn, PILimitCents: c.Submission.PILimitCents,
		PIExpired: c.Submission.PIExpiresOn != "" && c.Submission.PIExpiresOn < SydneyDate(time.Now())}
	if c.Firm != nil {
		card.FirmName = c.Firm.Name
	}
	if t := c.Tender; t != nil && t.State == TenderRead {
		// A tender-read firm's card shows its like-for-like total.
		card.BaseTotal, card.LikeForLike = t.LikeForLike, true
		if t.LikeForLike != nil {
			card.KnownBase = *t.LikeForLike
		}
	}
	return card
}

// CellInput is a user's answer for one cell: an amount, not priced,
// included in another item, or excluded.
type CellInput struct {
	State  string `json:"state"`
	Amount string `json:"amount"`
	Note   string `json:"note"`
}

// SetSubmissionCell records a user's cell. The user's word is final: a
// later read keeps it. The decision keeps what the machine said.
func (s *Store) SetSubmissionCell(ctx context.Context, org, project, id, key string, in CellInput) error {
	if len(in.Note) > 500 {
		return ErrInvalidInput
	}
	var cents *int64
	switch in.State {
	case proposals.StatePriced:
		c, ok, err := invoices.ParseCents(in.Amount)
		if err != nil || !ok || c < 0 {
			return ErrInvalidInput
		}
		cents = &c
	case proposals.StateNotPriced, proposals.StateIncluded, proposals.StateExcluded:
	default:
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	initial, err := readSubmission(ctx, tx, org, id)
	if err != nil {
		return err
	}
	if initial.ProjectID != project {
		return ErrNotFound
	}
	if err := refuseHeld(ctx, tx, org, initial.PackageID); err != nil {
		return err
	}
	if err = lockComparison(ctx, tx, org, project, initial.PackageID); err != nil {
		return err
	}
	sub, err := lockSubmission(ctx, tx, org, project, id)
	if err != nil {
		return err
	}
	if sub.Status != SubmissionReceived && sub.Status != SubmissionNeedsReview {
		return ErrConflict
	}
	if key == "comparison:appointment" {
		if strings.TrimSpace(in.Note) == "" {
			return ErrInvalidInput
		}
		_, err = tx.Exec(ctx, `INSERT INTO schedule_items(org_id,project_id,package_id,key,kind,label,detail,base,ordinal,source,comparison_custom) VALUES($1::uuid,$2::uuid,$3::uuid,'comparison:appointment','stage','Confirmed comparison fee','User-confirmed scope and amount; source breakdown is not additive',true,0,'generic',true) ON CONFLICT(org_id,package_id,key) DO NOTHING`, org, project, sub.PackageID)
		if err != nil {
			return err
		}
	}
	var label string
	err = tx.QueryRow(ctx, `SELECT label FROM schedule_items WHERE org_id=$1::uuid AND package_id::text=$2 AND key=$3`, org, sub.PackageID, key).Scan(&label)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	value := in.State
	if cents != nil {
		value = "cents:" + strconv.FormatInt(*cents, 10)
	}
	if err := upsertSubmissionDecision(ctx, tx, org, project, id, proposals.Decision{Field: proposals.PricePrefix + key, Value: value}, true); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO submission_prices (org_id,id,project_id,submission_id,item_key,label,amount_cents,state,band,decided_by,basis)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,'green','user',$9)
ON CONFLICT (org_id,submission_id,item_key) WHERE item_key IS NOT NULL DO UPDATE SET amount_cents=EXCLUDED.amount_cents, state=EXCLUDED.state,
 band='green', decided_by='user', basis=EXCLUDED.basis, updated_at=now()`, org, newID(), project, id, key, clipText(label, 500), cents, in.State, in.Note); err != nil {
		return err
	}
	return s.finishSubmissionWrite(ctx, tx, org, project, id)
}

func lockSubmission(ctx context.Context, tx pgx.Tx, org, project, id string) (Submission, error) {
	var got string
	err := tx.QueryRow(ctx, `SELECT id::text FROM submissions WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=$3 FOR UPDATE`, org, project, id).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return Submission{}, ErrNotFound
	}
	if err != nil {
		return Submission{}, err
	}
	return readSubmission(ctx, tx, org, id)
}

func (s *Store) finishSubmissionWrite(ctx context.Context, tx pgx.Tx, org, project, id string) error {
	if _, err := tx.Exec(ctx, `UPDATE submissions SET updated_at=now(), version=version+1 WHERE org_id=$1::uuid AND id::text=$2`, org, id); err != nil {
		return err
	}
	if err := procurementEvent(ctx, tx, s, org, project, id, "edited"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SubmissionEdit is a user's change to a submission. Nil leaves a field.
type SubmissionEdit struct {
	PackageID *string     `json:"package_id"`
	FirmID    *string     `json:"firm_id"`
	Firm      *FirmFields `json:"firm"`
	Status    *string     `json:"status"`
	Received  *string     `json:"received_on"`
}

// FirmFields are a firm's editable details.
type FirmFields struct {
	Name    string `json:"name"`
	ABN     string `json:"abn"`
	Address string `json:"address"`
	Contact string `json:"contact"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
}

// EditSubmission applies a user's change. Editing the firm's details
// confirms the directory firm; choosing a directory firm links it; a status
// may move between received and withdrawn only.
func (s *Store) EditSubmission(ctx context.Context, org, project, id string, e SubmissionEdit) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return err
	}
	sub, err := lockSubmission(ctx, tx, org, project, id)
	if err != nil {
		return err
	}
	// A held tender stays on its package until closing: moved off it, its
	// figures would show on another row.
	if e.PackageID != nil && *e.PackageID != sub.PackageID {
		if err := refuseHeld(ctx, tx, org, sub.PackageID); err != nil {
			return err
		}
	}
	if e.PackageID != nil {
		if err := placeSubmission(ctx, tx, org, project, sub, *e.PackageID); err != nil {
			return err
		}
	}
	if e.FirmID != nil {
		if *e.FirmID != "" {
			if _, err := readFirm(ctx, tx, org, *e.FirmID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE submissions SET firm_id=NULLIF($3,'')::uuid WHERE org_id=$1::uuid AND id::text=$2`, org, id, *e.FirmID); err != nil {
			return err
		}
		sub.FirmID = *e.FirmID
	}
	if e.Firm != nil {
		if err := s.saveFirm(ctx, tx, org, project, id, sub.FirmID, *e.Firm); err != nil {
			return err
		}
	}
	if e.Status != nil {
		switch {
		case *e.Status == SubmissionWithdrawn && liveColumn(sub.Status) && sub.Status != SubmissionAwarded:
		case *e.Status == SubmissionReceived && (sub.Status == SubmissionWithdrawn || sub.Status == SubmissionNotProposal || sub.Status == SubmissionNeedsReview):
		default:
			return ErrInvalidInput
		}
		if _, err := tx.Exec(ctx, `UPDATE submissions SET status=$3 WHERE org_id=$1::uuid AND id::text=$2`, org, id, *e.Status); err != nil {
			return err
		}
	}
	if e.Received != nil {
		if _, err := time.Parse("2006-01-02", *e.Received); err != nil {
			return ErrInvalidInput
		}
		if _, err := tx.Exec(ctx, `UPDATE submissions SET received_on=$3::date WHERE org_id=$1::uuid AND id::text=$2`, org, id, *e.Received); err != nil {
			return err
		}
	}
	if err := supersedeEarlier(ctx, tx, org, project, id); err != nil {
		return err
	}
	return s.finishSubmissionWrite(ctx, tx, org, project, id)
}

// placeSubmission puts a proposal on pkg ("" detaches it) as the user's
// choice, which a later read keeps. A grouped member's proposals go to its
// group. The caller holds the project lock and the submission's row.
func placeSubmission(ctx context.Context, tx pgx.Tx, org, project string, sub Submission, pkg string) error {
	if pkg != "" {
		if err := packageInProject(ctx, tx, org, project, pkg); err != nil {
			return err
		}
		routed, err := routeToGroup(ctx, tx, org, project, pkg)
		if err != nil {
			return err
		}
		pkg = routed
	}
	if sub.Status == SubmissionAwarded {
		return ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE submissions SET package_id=NULLIF($3,'')::uuid WHERE org_id=$1::uuid AND id::text=$2`, org, sub.ID, pkg); err != nil {
		return err
	}
	// Moved to a package: which of its addenda the tender cites (Go's rule).
	if err := acknowledgeByRuleTx(ctx, tx, org, project, sub.ID); err != nil {
		return err
	}
	return upsertSubmissionDecision(ctx, tx, org, project, sub.ID, proposals.Decision{Field: proposals.FieldPackage, Value: pkg}, true)
}

// saveFirm writes the user's firm details: the linked firm is updated and
// confirmed, or a new confirmed firm is made and linked. An ABN already in
// the directory links that firm instead of making a second.
func (s *Store) saveFirm(ctx context.Context, tx pgx.Tx, org, project, sub, firmID string, f FirmFields) error {
	f.Name = strings.TrimSpace(f.Name)
	abn := invoices.NormalizeABN(f.ABN)
	if f.Name == "" || len(f.Name) > 200 || (strings.TrimSpace(f.ABN) != "" && (abn == "" || !invoices.ValidABN(abn))) || len(f.Address) > 500 || len(f.Contact) > 200 || len(f.Email) > 254 || len(f.Phone) > 50 {
		return ErrInvalidInput
	}
	if abn != "" {
		var other string
		err := tx.QueryRow(ctx, `SELECT id::text FROM firms WHERE org_id=$1::uuid AND abn=$2 AND id::text<>$3`, org, abn, firmID).Scan(&other)
		if err == nil {
			firmID = other
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	if firmID == "" {
		firmID = newID()
		if _, err := tx.Exec(ctx, `INSERT INTO firms (org_id,id,name,name_key,abn,address,contact,email,phone,status) VALUES ($1::uuid,$2::uuid,$3,$4,NULLIF($5,''),$6,$7,$8,$9,'confirmed')`,
			org, firmID, f.Name, nameKeyOrName(f.Name), abn, f.Address, f.Contact, f.Email, f.Phone); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE firms SET name=$3, name_key=$4, abn=NULLIF($5,''), address=$6, contact=$7, email=$8, phone=$9, status='confirmed', updated_at=now(), version=version+1
WHERE org_id=$1::uuid AND id::text=$2`, org, firmID, f.Name, nameKeyOrName(f.Name), abn, f.Address, f.Contact, f.Email, f.Phone); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE submissions SET firm_id=$3::uuid WHERE org_id=$1::uuid AND id::text=$2`, org, sub, firmID)
	return err
}

func nameKeyOrName(name string) string {
	if k := proposals.NameKey(name); k != "" {
		return k
	}
	return clipText(strings.ToLower(name), 200)
}

// ReadFirms is the org's directory, matching a query by name or ABN.
func (s *Store) ReadFirms(ctx context.Context, org, query string) ([]Firm, error) {
	q := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := s.pool.Query(ctx, `SELECT id::text,name,COALESCE(abn,''),address,contact,email,phone,status,version FROM firms
WHERE org_id=$1::uuid AND (lower(name) LIKE $2 OR COALESCE(abn,'') LIKE $3) ORDER BY status='confirmed' DESC, name LIMIT 50`, org, q, strings.ReplaceAll(q, " ", ""))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Firm{}
	for rows.Next() {
		var f Firm
		if err := rows.Scan(&f.ID, &f.Name, &f.ABN, &f.Address, &f.Contact, &f.Email, &f.Phone, &f.Status, &f.Version); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SubmissionFile is the proposal's file, for the viewer beside its fields.
func (s *Store) SubmissionFile(ctx context.Context, org, project, id string) (File, string, error) {
	var docID string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(document_id::text,'') FROM submissions WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=$3`, org, project, id).Scan(&docID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && docID == "" {
		return File{}, "", ErrNotFound
	}
	if err != nil {
		return File{}, "", err
	}
	if err := refuseSealed(ctx, s.pool, org, project, []string{docID}, time.Now()); err != nil {
		return File{}, "", err
	}
	doc, err := s.GetDocument(ctx, org, docID)
	if err != nil {
		return File{}, "", err
	}
	f, err := s.GetFile(ctx, org, doc.FileID)
	return f, doc.Filename, err
}

// SubmissionPassages is the proposal's sections, for the non-price report.
// A sealed tender's sections are not read out (refuseHeld on its package).
func (s *Store) SubmissionPassages(ctx context.Context, org, project, id string) ([]proposals.Passage, error) {
	var pkg string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(package_id::text,'') FROM submissions WHERE org_id=$1::uuid AND project_id=$2::uuid AND id::text=$3`, org, project, id).Scan(&pkg); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err := refuseHeld(ctx, s.pool, org, pkg); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT ordinal, heading, page, body FROM submission_passages WHERE org_id=$1::uuid AND project_id=$2::uuid AND submission_id::text=$3 ORDER BY ordinal`, org, project, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []proposals.Passage
	for rows.Next() {
		var p proposals.Passage
		var ord, page int32
		if err := rows.Scan(&ord, &p.Heading, &page, &p.Body); err != nil {
			return nil, err
		}
		p.Ordinal, p.Page = int(ord), int(page)
		out = append(out, p)
	}
	return out, rows.Err()
}
