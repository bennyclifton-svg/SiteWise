package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/invoices"
	"sitewise/internal/reports"
	"sitewise/internal/reports/render"
)

// The tender record (tender plan 3.3 item 10, 3.5 "Record kept", slice 5):
// one PDF of the whole tender, read from the records and nothing else. It
// is an internal record, so it names who asked each query. It lists every
// lodgement, so it is refused while figures are held. No Jev, no model.

// KindTenderRecord is the tender record's kind on the rendered PDF.
const KindTenderRecord = reports.KindTenderRecord

// recordTime is a time as the record prints it: "12 Dec 2026, 5:00 pm AEDT".
func recordTime(t time.Time) string {
	return t.In(SydneyLocation()).Format("2 Jan 2006, 3:04 pm MST")
}

func recordTimeOf(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return recordTime(*t)
}

// recordAward is one award on the package, live or undone.
type recordAward struct {
	firm, by string
	at       time.Time
	undone   *time.Time
	cents    int64
	lines    int
	live     bool
}

// TenderRecord renders the tender record of one package as an issue
// snapshot for the PDF renderer, in one read-only snapshot. Refused while
// the tender's figures are held (FiguresHeldError).
func (s *Store) TenderRecord(ctx context.Context, org, project, pkg string, now time.Time) (reports.IssueSnapshot, error) {
	sheet, err := s.ReadTenderSheet(ctx, org, project, pkg, now)
	if err != nil {
		return reports.IssueSnapshot{}, err
	}
	if sheet.Tender.Held && sheet.Tender.ClosesAt != nil {
		return reports.IssueSnapshot{}, FiguresHeldError{ClosesAt: *sheet.Tender.ClosesAt}
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return reports.IssueSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	pkg = sheet.PackageID
	var projectName string
	if err := tx.QueryRow(ctx, `SELECT name FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&projectName); err != nil {
		return reports.IssueSnapshot{}, err
	}
	// Each firm's link: when first opened (since migration 087) and last.
	first, last := map[string]*time.Time{}, map[string]*time.Time{}
	rows, err := tx.Query(ctx, `SELECT g.firm_id::text, min(g.first_opened_at), max(g.last_opened_at) FROM guest_grants g
WHERE g.org_id=$1::uuid AND g.project_id=$2::uuid AND g.kind='package' AND g.firm_id IS NOT NULL
  AND g.package_id IN (SELECT k.id FROM packages k WHERE k.org_id=$1::uuid AND (k.id=$3::uuid OR k.group_id=$3::uuid)) GROUP BY 1`, org, project, pkg)
	if err != nil {
		return reports.IssueSnapshot{}, err
	}
	for rows.Next() {
		var firm string
		var f, l *time.Time
		if err := rows.Scan(&firm, &f, &l); err != nil {
			rows.Close()
			return reports.IssueSnapshot{}, err
		}
		first[firm], last[firm] = f, l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return reports.IssueSnapshot{}, err
	}
	receipts, err := tenderReceipts(ctx, tx, org, project, pkg)
	if err != nil {
		return reports.IssueSnapshot{}, err
	}
	awards, err := recordAwards(ctx, tx, org, project, pkg)
	if err != nil {
		return reports.IssueSnapshot{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return reports.IssueSnapshot{}, err
	}
	// The contract sum is the live award's, from its cost lines (what Award
	// wrote from the firm's priced cells), read as the award reads it.
	if live, err := s.ReadAward(ctx, org, project, pkg); err != nil {
		return reports.IssueSnapshot{}, err
	} else if live != nil {
		for i := range awards {
			if awards[i].live {
				awards[i].cents, awards[i].lines = live.Total, len(live.Lines)
			}
		}
	}
	sections := tenderRecordSections(projectName, sheet, first, last, receipts, awards, now)
	today := SydneyDate(now)
	return reports.IssueSnapshot{SchemaVersion: 1, ReportID: pkg, VersionID: newID(), Kind: reports.KindTenderRecord, Title: "Tender record: " + oneLine(sheet.PackageTitle),
		ReportingDate: today, SourceRevisions: reports.SourceState{TemplateID: "tender_record", Domains: map[string]int64{}}, Sections: sections,
		References: []reports.Reference{}, RendererVersion: render.Version}, nil
}

// recordAwards are the package's awards, oldest first, with who made each.
func recordAwards(ctx context.Context, tx pgx.Tx, org, project, pkg string) ([]recordAward, error) {
	rows, err := tx.Query(ctx, `SELECT COALESCE(f.name, s.filename), COALESCE(u.email,''), a.created_at, a.undone_at
FROM awards a JOIN submissions s ON s.org_id=a.org_id AND s.id=a.submission_id
LEFT JOIN firms f ON f.org_id=s.org_id AND f.id=s.firm_id LEFT JOIN users u ON u.org_id=a.org_id AND u.id=a.created_by
WHERE a.org_id=$1::uuid AND a.project_id=$2::uuid AND a.package_id=$3::uuid ORDER BY a.created_at, a.id`, org, project, pkg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recordAward
	for rows.Next() {
		var a recordAward
		if err := rows.Scan(&a.firm, &a.by, &a.at, &a.undone); err != nil {
			return nil, err
		}
		a.live = a.undone == nil
		out = append(out, a)
	}
	return out, rows.Err()
}

func recordBlock(id, text string) reports.Block {
	return reports.Block{ID: id, Text: text, Origin: "calculation", ReviewStatus: "accepted_for_planning", Meaning: "stated"}
}

func recordTable(id string, columns []string, rows [][]string) reports.Block {
	return reports.Block{ID: id, Table: &reports.Table{Columns: columns, Rows: rows, Display: "document"}, Origin: "calculation", ReviewStatus: "accepted_for_planning", Meaning: "stated"}
}

// recordCell keeps a cell printable: one line of the org's words, or "-".
func recordCell(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
	if s = strings.Join(strings.Fields(s), " "); s == "" {
		return "-"
	}
	return s
}

// tenderRecordSections are the record's sections in the tender's order.
func tenderRecordSections(project string, sheet TenderSheet, first, last map[string]*time.Time, receipts []TenderReceipt, awards []recordAward, now time.Time) []reports.Section {
	t, p := sheet.Tender, sheet.Particulars
	sec := func(id, title string, blocks ...reports.Block) reports.Section {
		return reports.Section{ID: id, Title: title, Essential: true, Blocks: blocks}
	}
	name := map[string]string{}
	for _, f := range sheet.Tenderers {
		name[f.FirmID] = f.FirmName
	}
	// The tender.
	lines := []string{"Project: " + recordCell(project), "Package: " + recordCell(sheet.PackageTitle)}
	if p.IssuedAt != nil {
		lines = append(lines, fmt.Sprintf("Request: %s, issue %d, issued %s", recordCell(p.ReportTitle), p.IssueNumber, recordTime(*p.IssuedAt)))
	} else {
		lines = append(lines, "Request: not issued")
	}
	lines = append(lines, "Status: "+recordCell(t.Words))
	if p.Contact != "" {
		lines = append(lines, "Contact: "+recordCell(p.Contact))
	}
	if p.ValidityDays > 0 {
		lines = append(lines, fmt.Sprintf("Validity: %d days from closing", p.ValidityDays))
	}
	lines = append(lines, "Times are Sydney time. Printed "+recordTime(now)+".")
	out := []reports.Section{sec("tender", "Tender", recordBlock("tender", strings.Join(lines, "\n")))}

	// The closing, and each extension with its addendum.
	var closing [][]string
	original := t.ClosesAt
	for _, a := range sheet.Addenda {
		if a.ClosesAt != nil {
			original = a.ClosesBefore
			break
		}
	}
	if t.ReleasedAt != nil {
		late := "late tenders refused after closing"
		if t.AcceptLate {
			late = "late tenders accepted and marked late"
		}
		at := "No closing date"
		if original != nil {
			at = recordTime(*original)
		}
		closing = append(closing, []string{"Set at Release", at, late})
		for _, a := range sheet.Addenda {
			if a.ClosesAt != nil {
				closing = append(closing, []string{fmt.Sprintf("Extended by Addendum %d, issued %s", a.Number, recordTimeOf(a.IssuedAt)), recordTime(*a.ClosesAt), "-"})
			}
		}
	}
	if len(closing) == 0 {
		out = append(out, sec("closing", "Closing", recordBlock("closing", "Not released: no closing in force.")))
	} else {
		out = append(out, sec("closing", "Closing", recordTable("closing", []string{"When", "Closing", "Late tenders"}, closing)))
	}

	// Invited firms and Release.
	var firms [][]string
	var numbers []string
	for _, f := range sheet.Tenderers {
		if !f.Invited {
			continue
		}
		release := "-"
		if f.Transmittal > 0 && f.SentAt != nil {
			release = TransmittalNumber(f.Transmittal) + ", " + recordTime(*f.SentAt)
			numbers = append(numbers, TransmittalNumber(f.Transmittal))
		}
		opened := "-"
		switch {
		case first[f.FirmID] != nil:
			opened = recordTime(*first[f.FirmID])
		case last[f.FirmID] != nil:
			opened = "last " + recordTime(*last[f.FirmID])
		}
		status := f.Words
		if f.DeclinedAt != nil {
			status = "Declined " + recordTime(*f.DeclinedAt)
			if f.DeclinedReason != "" {
				status += ": " + f.DeclinedReason
			}
		}
		firms = append(firms, []string{recordCell(f.FirmName), recordCell(f.Email), release, opened, recordCell(status)})
	}
	released := "Not released."
	if t.ReleasedAt != nil {
		sort.Strings(numbers)
		released = "Released " + recordTime(*t.ReleasedAt) + " to " + countWords(len(numbers), "firm")
		if len(numbers) > 0 {
			released += " (" + strings.Join(numbers, ", ") + ")"
		}
		released += ". Each firm was sent its own email and link."
	}
	firmBlocks := []reports.Block{recordBlock("release", released)}
	if len(firms) > 0 {
		firmBlocks = append(firmBlocks, recordTable("firms", []string{"Firm", "Email", "Release", "Link first opened", "Status"}, firms))
	} else {
		firmBlocks = append(firmBlocks, recordBlock("firms-none", "No firm was invited."))
	}
	out = append(out, sec("firms", "Invited firms and Release", firmBlocks...))

	// Addenda: what each carried, who it went to, who acknowledged it.
	if len(sheet.Addenda) > 0 {
		var rows [][]string
		for _, a := range sheet.Addenda {
			var to, acked []string
			for _, id := range a.parts.SentTo {
				to = append(to, name[id])
			}
			for _, f := range sheet.Tenderers {
				for _, x := range f.Addenda {
					if x.ReportID == a.ReportID && x.State == "acknowledged" {
						acked = append(acked, f.FirmName)
					}
				}
			}
			closes := "Unchanged"
			if a.ClosesAt != nil {
				closes = "Extended to " + recordTime(*a.ClosesAt)
			}
			rows = append(rows, []string{fmt.Sprint(a.Number), recordTimeOf(a.IssuedAt), recordCell(a.Contents) + "; closing " + strings.ToLower(closes[:1]) + closes[1:],
				recordCell(strings.Join(to, ", ")), recordCell(strings.Join(acked, ", "))})
		}
		out = append(out, sec("addenda", "Addenda", recordTable("addenda", []string{"No.", "Issued", "Contents", "Sent to", "Acknowledged by"}, rows)))
	} else {
		out = append(out, sec("addenda", "Addenda", recordBlock("addenda", "No addendum was issued.")))
	}

	// Queries: an internal record, so the asker is named.
	if len(sheet.Queries) > 0 {
		var rows [][]string
		for _, q := range sheet.Queries {
			asked := q.AskedOn
			if at, err := time.Parse(time.RFC3339, q.AskedAt); err == nil {
				asked = recordTime(at)
			}
			how := "typed in by the project team"
			if q.AskedVia == "link" {
				how = "asked on its link"
			}
			outcome := q.Words
			switch {
			case q.Addendum > 0:
				outcome = fmt.Sprintf("Answered in Addendum %d", q.Addendum)
			case q.Private:
				outcome = "Private"
				if q.PrivateReason != "" {
					outcome += ": " + q.PrivateReason
				}
			}
			rows = append(rows, []string{recordCell(q.Label), recordCell(q.Question), recordCell(q.FirmName), recordCell(asked) + " (" + how + ")", recordCell(outcome)})
		}
		out = append(out, sec("queries", "Queries", recordBlock("queries-note", "An internal record: the firm that asked is named here and in no notice to tenderers."),
			recordTable("queries", []string{"No.", "Question", "Asked by", "Asked", "Outcome"}, rows)))
	} else {
		out = append(out, sec("queries", "Queries", recordBlock("queries", "No query was asked.")))
	}

	// Lodgements, the closing, and the receipt.
	held := "Figures were not held: the tender had no closing."
	if t.ClosesAt != nil {
		held = "Figures were held until closing, " + recordTime(*t.ClosesAt) + "."
		if !now.Before(*t.ClosesAt) {
			held += " The tender closed then with " + countWords(t.Tenders, "tender") + "."
		}
	}
	lodged := []reports.Block{recordBlock("held", held)}
	var rows [][]string
	for _, r := range receipts {
		for _, f := range r.Files {
			when := "Filed by the project team"
			if r.ByLink {
				when = "On time"
				if r.Late {
					when = "Late"
				}
			}
			var note []string
			if f.Replaced {
				note = append(note, "superseded by a later lodgement")
			}
			if f.Withdrawn {
				note = append(note, "withdrawn")
			}
			rows = append(rows, []string{recordCell(r.FirmName), recordCell(f.Filename), recordTime(f.LodgedAt), when, recordCell(strings.Join(note, "; "))})
		}
	}
	if len(rows) > 0 {
		lodged = append(lodged, recordTable("lodgements", []string{"Firm", "File", "Lodged", "On time / Late", "Note"}, rows))
	} else {
		lodged = append(lodged, recordBlock("lodgements", "No tender was lodged."))
	}
	var declined []string
	for _, f := range sheet.Tenderers {
		if f.DeclinedAt != nil {
			d := f.FirmName + " declined " + recordTime(*f.DeclinedAt)
			if f.DeclinedReason != "" {
				d += " (" + f.DeclinedReason + ")"
			}
			declined = append(declined, recordCell(d))
		}
	}
	if len(declined) > 0 {
		lodged = append(lodged, recordBlock("declined", strings.Join(declined, ".\n")+"."))
	}
	out = append(out, sec("lodgements", "Lodgements", lodged...))

	// The award, from the award record; an undone award is kept too.
	var award []string
	for _, a := range awards {
		line := "Awarded to " + recordCell(a.firm) + " on " + recordTime(a.at)
		if a.by != "" {
			line += " by " + recordCell(a.by)
		}
		switch {
		case a.undone != nil:
			line += "; undone " + recordTime(*a.undone)
		case a.lines > 0:
			line += ". Contract sum $" + invoices.DisplayCents(a.cents) + ", the award's cost lines"
		default:
			line += ". Contract sum not recorded on the award"
		}
		award = append(award, line+".")
	}
	if len(award) == 0 {
		award = []string{"Not awarded."}
	}
	out = append(out, sec("award", "Award", recordBlock("award", strings.Join(award, "\n"))))

	// Clarifications and close-out letters, as sent.
	var letters []TenderLetter
	letters = append(letters, sheet.Clarifications...)
	if co := sheet.CloseOut; co != nil {
		for _, l := range co.Letters {
			if l.Sent != nil {
				letters = append(letters, *l.Sent)
			}
		}
		for _, l := range co.Earlier {
			if !containsLetter(letters, l.MessageID) {
				letters = append(letters, l)
			}
		}
	}
	sort.SliceStable(letters, func(i, j int) bool {
		if letters[i].SentAt.Equal(letters[j].SentAt) {
			return letters[i].Number < letters[j].Number
		}
		return letters[i].SentAt.Before(letters[j].SentAt)
	})
	if len(letters) > 0 {
		var rows [][]string
		for _, l := range letters {
			what := map[string]string{LetterClarification: "Clarification", LetterAward: "Award letter", LetterUnsuccessful: "Unsuccessful notice"}[l.Kind]
			if l.Earlier {
				what += " (under an award since undone)"
			}
			rows = append(rows, []string{recordTime(l.SentAt), what, recordCell(l.FirmName), TransmittalNumber(l.Number), recordCell(l.SendStatus)})
		}
		out = append(out, sec("letters", "Clarifications and close-out letters", recordTable("letters", []string{"Sent", "Letter", "Firm", "Number", "Delivery"}, rows)))
	} else {
		out = append(out, sec("letters", "Clarifications and close-out letters", recordBlock("letters", "None sent.")))
	}
	return out
}

func containsLetter(list []TenderLetter, id string) bool {
	for _, l := range list {
		if l.MessageID == id {
			return true
		}
	}
	return false
}
