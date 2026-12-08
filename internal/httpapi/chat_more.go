package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"sitewise/internal/figures"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// The read areas beyond the four screens chat can change:
// what SiteWise already knows, read-only. Chat may show records that have
// no screen yet (owner, 15 November).

func readMore(ctx context.Context, d Deps, who opActor, project, area string, r *reader) error {
	switch area {
	case "implications":
		return readImplications(ctx, d, who, project, r)
	case "attention":
		return readAttention(ctx, d, who, project, r)
	case "report":
		return readProjectReport(ctx, d, who, project, "", r)
	case "shares":
		return readShares(ctx, d, who, project, r)
	case "mail":
		return readMessages(ctx, d, who, project, "", r)
	case "gaps":
		items, err := d.Store.ReadGaps(ctx, who.OrgID, project)
		if err != nil {
			return err
		}
		r.line("Package gap check: work items and who is responsible for them. A state of unassigned is a gap.")
		return compact(r, items, 0)
	case "delivery":
		return readRegister(ctx, d, who, project, "", r)
	case "variations":
		return readVariationsArea(ctx, d, who, project, r)
	case "invoices":
		v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, time.Now().Format("2006-01-02"))
		if err != nil {
			return err
		}
		r.outside = "invoices, which are suppliers' documents"
		r.line("Invoice ledger: %d invoices. Amounts are as the ledger holds them; the checks are SiteWise's.", len(v.Invoices))
		return compact(r, map[string]any{"summary": v.Summary, "invoices": v.Invoices, "flags": v.Flags, "status": v.Status}, 0)
	case "specifications":
		snap, err := d.Store.ReadSpecifications(ctx, who.OrgID, project)
		if err != nil {
			return err
		}
		r.outside = "the specification workspace, which holds text from documents"
		r.line("Specifications workspace.")
		return compact(r, snap, 0)
	}
	return refuse("area", "Areas are %s.", strings.Join(readAreas, ", "))
}

// noisy are keys a reader of the record does not need.
var noisy = map[string]bool{"provenance": true, "version": true, "inputs_fingerprint": true, "knowledge_version": true, "org_id": true,
	"project_id": true, "created_at": true, "updated_at": true, "projection_hash": true, "source_key": true}

// compact writes a store read as trimmed JSON: no empty values and none of
// the bookkeeping keys. It is the plain form for records with no chat
// renderer of their own yet.
func compact(r *reader, v any, _ int) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var x any
	if err := json.Unmarshal(raw, &x); err != nil {
		return err
	}
	var trim func(any) any
	trim = func(x any) any {
		switch n := x.(type) {
		case map[string]any:
			for k, c := range n {
				c = trim(c)
				if noisy[k] || c == nil || c == "" {
					delete(n, k)
					continue
				}
				n[k] = c
			}
			if len(n) == 0 {
				return nil
			}
		case []any:
			out := n[:0]
			for _, c := range n {
				if c = trim(c); c != nil {
					out = append(out, c)
				}
			}
			if len(out) == 0 {
				return nil
			}
			return out
		case string:
			if uuidPattern.MatchString(n) {
				return shortID(n)
			}
		}
		return x
	}
	x = trim(x)
	if x == nil {
		r.line("Nothing is recorded.")
		return nil
	}
	out, _ := json.Marshal(x)
	r.line("%s", out)
	return nil
}

// readImplications renders the proposals table in Go's own order: rank,
// severity, the critical flag, and whether each is open, accepted or
// dismissed.
func readImplications(ctx context.Context, d Deps, who opActor, project string, r *reader) error {
	items, err := d.Store.ReadProposals(ctx, who.OrgID, project)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		r.line("Implications: none are recorded for this project.")
		return nil
	}
	r.line("Implications, in SiteWise's order (rank). They come from a draft checklist applied to this project's profile; they are prompts to check, not findings. \"Addressed\" means a document states it.")
	open := 0
	for _, it := range items {
		state := "open"
		if it.Decision != nil {
			state = it.Decision.Decision
		} else {
			open++
		}
		parts := []string{fmt.Sprintf("%d", it.Rank), it.Label, "severity " + orDash(it.Severity), state}
		if !r.plain {
			parts = append(parts, "key "+it.Key)
		}
		if it.Critical {
			parts = append(parts, "critical")
		}
		if it.Draft {
			parts = append(parts, "draft checklist")
		}
		// Rule and clause numbers behind an implication are not printed
		// here: chat cannot yet show each with its verified flag, and an
		// unverified number must never read as a verified one.
		r.line("  %s", strings.Join(parts, " | "))
	}
	r.line("%d open of %d.", open, len(items))
	return nil
}

// readAttention renders what needs attention from explicit states only
// (docs/design/2026-11-12-project-report.md, section 4 row 2). The rules are
// reports.Attention's; this loads the records and shows its list, each line
// with its source, at most reports.MaxAttentionShown of them.
func readAttention(ctx context.Context, d Deps, who opActor, project string, r *reader) error {
	r.line("What needs attention, from SiteWise's records only, each with its source. This is a list of explicit states, not a judgment of risk.")
	in, err := loadAttention(ctx, d, who, project, attentionAll)
	if err != nil {
		// A record that could not be read leaves its rules silent, as
		// before; the rest are still shown.
		d.Log.Printf("chat attention read: %v", err)
	}
	shown, more := reports.AttentionShown(reports.Attention(in))
	for i, it := range shown {
		sentence := it.Sentence(func(f reports.AttentionFigure) string {
			return r.fig(plainMoney(&f.Amount), dollars(f.Amount), f.Label, it.Source)
		})
		r.line("  %d. %s (source: %s)", i+1, sentence, it.Source)
	}
	if more > 0 {
		r.line("  and %d more.", more)
	}
	if len(shown) == 0 {
		r.line("  Nothing is flagged by the records. That is not a statement that the project is low risk: it means no explicit state is flagged.")
	}
	r.line("The Program holds no progress and there is no inbox, so nothing here says what is late or which emails are unanswered.")
	return nil
}

// readTender renders one package's tender comparison: each firm's column,
// its lines and exclusions, and the adds and subs. These are the firms'
// words, so the turn is marked as having read outside text.
func readTender(ctx context.Context, d Deps, who opActor, project, ref string, r *reader) error {
	pkgs, err := d.Store.ReadPackages(ctx, who.OrgID, project)
	if err != nil {
		return err
	}
	pkg, err := packageByRef(pkgs, ref)
	if err != nil {
		return err
	}
	t, err := d.Store.ReadPriceTable(ctx, who.OrgID, project, pkg.ID)
	if err != nil {
		return err
	}
	if t.HeldUntil != nil {
		// Held until closing (owner decision): no figure reaches the model.
		r.line("%s (package %s): %s %s.", pkg.Title, shortID(pkg.ID), store.FiguresHeldError{ClosesAt: *t.HeldUntil}.Error(), countOf(len(t.Columns), "tender")+" received so far")
		return nil
	}
	firm := map[string]string{}
	var names []string
	for _, c := range t.Columns {
		name := "a firm"
		if c.Firm != nil {
			name = c.Firm.Name
		}
		firm[c.Submission.ID] = name
		names = append(names, name)
	}
	r.outside = "the tenders for " + pkg.Title
	if len(names) > 0 {
		r.outside = "the tender of " + strings.Join(names, ", ")
	}
	r.line("Tender comparison for %s (package %s). Amounts are ex GST. The lines are each firm's own words.", pkg.Title, shortID(pkg.ID))
	if t.Tender == nil || len(t.Tender.Columns) == 0 {
		for _, c := range t.Columns {
			r.line("  %s | column %s | %s | no tender comparison has been read for it", firm[c.Submission.ID], shortID(c.Submission.ID), c.Submission.Status)
		}
		if len(t.Columns) == 0 {
			r.line("  No firm has quoted.")
		}
		return nil
	}
	row := map[string]string{}
	var rows []string
	for _, tr := range t.Tender.Rows {
		row[tr.Key] = tr.Label
		rows = append(rows, tr.Key+" ("+tr.Label+")")
	}
	r.line("Rows a line can be moved to: %s", strings.Join(rows, "; "))
	for _, c := range t.Tender.Columns {
		name := firm[c.SubmissionID]
		checked := "not checked"
		if c.Checked {
			checked = "checked"
		}
		sum := "tender sum unknown"
		if m := centsMoney(c.Sum); m != nil {
			sum = "tender sum " + r.fig(plainMoney(m), dollars(*m), name+", tender sum", "Procurement")
		}
		if m := centsMoney(c.LikeForLike); m != nil {
			sum += " | like for like " + r.fig(plainMoney(m), dollars(*m), name+", like for like", "Procurement")
		}
		r.line("%s | column %s | %s | %s", name, shortID(c.SubmissionID), sum, checked)
		for _, l := range c.Lines {
			amount := "no amount"
			if m := centsMoney(l.Cents); m != nil {
				amount = plainMoney(m)
			}
			counted := ""
			if !l.Counted {
				counted = " | not counted"
			}
			r.line("    line %s | %s | %s | row %s | page %d%s", shortID(l.ID), l.Label, amount, orDash(row[l.Row]), l.Page, counted)
		}
		for _, e := range c.Exclusions {
			r.line("    exclusion (page %d): %s", e.P, e.Text)
		}
	}
	for _, a := range t.Tender.Adjustments {
		var amounts []string
		for sub, amt := range a.Amounts {
			if m := centsMoney(amt.Cents); m != nil {
				amounts = append(amounts, firm[sub]+" "+plainMoney(m)+" ("+amt.State+")")
			}
		}
		sort.Strings(amounts)
		r.line("  adjustment %s | %s | %s", shortID(a.ID), a.Label, strings.Join(amounts, "; "))
	}
	return nil
}

// getChatRead is GET /projects/{id}/chat/read?area=…: an area exactly as
// chat reads it, in the plain form (no ids, no tags). The command key
// compares it before and after a turn; it is also how to see what the
// agent sees. It calls no model.
func getChatRead(w http.ResponseWriter, r *http.Request, d Deps) {
	s, ok := deliverySession(w, r, d, false)
	if !ok {
		return
	}
	who, project := opActor{s.OrgID, s.UserID}, r.PathValue("id")
	rd := &reader{plain: true}
	var err error
	switch r.URL.Query().Get("area") {
	case "outline":
		// The outline exactly as a turn opens with it.
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(chatOutline(r.Context(), d, who, project, "", "")))
		return
	case "cost_plan":
		err = readCostPlan(r.Context(), d, who, project, rd)
	case "profile":
		err = readProfile(r.Context(), d, who, project, rd)
	case "accommodation":
		err = chatAccommodation(withOpRequest(r.Context(), r), d, project, rd)
	case "program":
		err = readProgram(r.Context(), d, who, project, rd, false)
	case "procurement":
		err = readProcurement(r.Context(), d, who, project, rd)
	case "attention":
		err = readAttention(r.Context(), d, who, project, rd)
	case "report":
		err = readProjectReport(r.Context(), d, who, project, r.URL.Query().Get("part"), rd)
	case "delivery":
		if item := r.URL.Query().Get("item"); item != "" {
			err = readRegisterItem(r.Context(), d, who, project, item, rd)
		} else {
			err = readRegister(r.Context(), d, who, project, r.URL.Query().Get("part"), rd)
		}
	case "shares":
		err = readShares(r.Context(), d, who, project, rd)
	case "mail":
		// part names one message, as the messages tool's id does.
		if id := r.URL.Query().Get("part"); id != "" {
			err = readOneMessage(r.Context(), d, who, project, id, rd)
		} else {
			err = readMessages(r.Context(), d, who, project, "", rd)
		}
	case "variations":
		err = readVariationsArea(r.Context(), d, who, project, rd)
	case "tender":
		err = readTenderSheet(r.Context(), d, who, project, r.URL.Query().Get("part"), rd)
	case "comments":
		err = readComments(r.Context(), d, who, project, r.URL.Query().Get("part"), rd)
	case "rfp":
		err = readRFPArea(r.Context(), d, who, project, r.URL.Query().Get("part"), rd)
	default:
		http.Error(w, "area is cost_plan, profile, accommodation, program, procurement, attention, delivery, report, shares, mail, variations, tender, comments, rfp or outline", http.StatusUnprocessableEntity)
		return
	}
	// A read refused in words (a part missing or unknown) is the caller's
	// to put right, as chat's own tool refuses it.
	var refused *opError
	if errors.As(err, &refused) {
		http.Error(w, refused.Message, http.StatusBadRequest)
		return
	}
	if err != nil {
		d.Log.Printf("chat read failed: %v", err)
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(rd.b.String()))
}

// reportBehind says why a report's draft is behind its sources and what
// clears each reason. reports.update rebuilds the draft from the records; it
// cannot update the Profile or finish a document's reading. Chat was told
// one sentence for all of them and updated the report in a circle.
func reportBehind(stale []string) string {
	var own, other []string
	for _, s := range stale {
		switch s {
		case "saved_profile":
			other = append(other, "the Profile is behind its documents or its knowledge and needs its own Update first (profile.update, a read the PM clicks)")
		case "reading_pending":
			other = append(other, "documents are still being read into the Profile")
		case "reading_failed":
			other = append(other, "a document's reading into the Profile failed, and the PM reads it again on the Profile")
		case "package_retired":
			other = append(other, "its package is retired")
		default:
			own = append(own, s)
		}
	}
	var out []string
	if len(own) > 0 {
		out = append(out, fmt.Sprintf("The draft's sources changed since it was built (%s): reports.update rebuilds it.", strings.Join(own, ", ")))
	}
	if len(other) > 0 {
		out = append(out, "The draft is behind for a reason reports.update does not clear: "+strings.Join(other, "; ")+".")
	}
	return strings.Join(out, " ")
}

// readProjectReport renders the project report's draft for chat: each
// block in the report's order, the cost table's amounts behind their tags,
// the movements since the last issue and which comments wait for review.
// It reads the saved draft; it builds nothing and calls no model.
func readProjectReport(ctx context.Context, d Deps, who opActor, project, part string, r *reader) error {
	rep, err := d.Store.MonthlyReport(ctx, who.OrgID, project)
	if errors.Is(err, store.ErrNotFound) {
		r.line("There is no project report yet. apply reports.update creates it and builds its draft from the screens' figures.")
		return nil
	}
	if err != nil {
		return err
	}
	view, err := d.Store.ReadReport(ctx, who.OrgID, rep.ID, d.ReportBuild)
	if err != nil {
		return err
	}
	for _, issue := range view.Issues {
		r.line("Issued: report %d on %s (frozen).", issue.Number, issue.ReportingDate)
	}
	if view.Draft == nil {
		r.line("The project report has no draft. apply reports.update builds the next one.")
		return nil
	}
	dr := view.Draft
	r.line("Project report draft %d, figures as at %s. Every sentence is SiteWise's from the Cost Plan, Program, Procurement and register records; a comment marked PM is the PM's own words.", dr.Number, dr.ReportingDate)
	if len(view.Stale) > 0 {
		r.line("%s", reportBehind(view.Stale))
	}
	if dr.PeriodLabel != nil {
		r.line("Period: %s.", *dr.PeriodLabel)
	}
	var parts []string
	for _, s := range dr.Sections {
		parts = append(parts, s.ID)
		if part != "" && s.ID != part {
			continue
		}
		review := ""
		if s.Internal {
			review = " (review list, not issued)"
		}
		r.line("%s: [part %s]%s", s.Title, s.ID, review)
		for _, b := range s.Blocks {
			if b.Table != nil && b.Table.ID != "" && b.Table.Meta != nil {
				readReportTable(r, b)
				continue
			}
			mark := ""
			switch {
			case b.Conflict:
				mark = " (PM comment, waiting for review: its figures or period changed; issue waits until it is kept, rewritten or cleared)"
			case b.Edited:
				mark = " (PM)"
			}
			label := b.Label
			if label != "" {
				label += ": "
			}
			r.line("  %s%s%s", label, b.Text, mark)
			if b.Table == nil {
				continue
			}
			r.line("    %s", strings.Join(b.Table.Columns, " | "))
			for _, row := range b.Table.Rows {
				cells := make([]string, len(row))
				for i, cell := range row {
					cells[i] = cell
					if b.ID != "cost:table" || i == 0 {
						continue
					}
					if plain, ok := figures.Amount(cell); ok {
						cells[i] = r.fig(plain, cell, row[0]+", "+strings.ToLower(b.Table.Columns[i]), "Project report, cost")
					}
				}
				r.line("    %s", strings.Join(cells, " | "))
			}
		}
	}
	if part != "" && !containsID(parts, part) {
		return refuse("part", "The report's parts are %s.", strings.Join(parts, ", "))
	}
	r.line("A table row is changed with reports.set_cell, reports.add_row, reports.remove_row, reports.restore_row or reports.move_row, naming the table and the row's key. A row from a record (an EOT, a variation, a contract) is changed at source with that screen's operation, then reports.update.")
	r.line("Issuing is the PM's: open the report with view (dialog report, issue yes); the PM presses Issue.")
	return nil
}

// readReportTable prints one of the report's tables with each row's key,
// so an operation can name the row. A cell whose words came from a
// document counts as outside text: a change made on it waits for a click.
func readReportTable(r *reader, b reports.Block) {
	t := b.Table
	if b.Label != "" {
		r.line("  %s (table %s; columns %s):", b.Label, t.ID, strings.Join(t.Columns, " | "))
	}
	if b.Text != "" {
		r.line("  %s", b.Text)
	}
	for i, row := range t.Rows {
		f := t.Meta[i]
		key := f.Key
		if key == "" {
			key = f.ID
		}
		var marks []string
		switch f.Kind {
		case reports.RowPlaceholder:
			marks = append(marks, "placeholder")
		case reports.RowOwn:
			marks = append(marks, "PM's row")
		case reports.RowHistory:
			marks = append(marks, "an earlier period, as issued")
		}
		for c, typed := range f.Typed {
			if typed && c < len(t.Columns) {
				marks = append(marks, "PM typed "+t.Columns[c])
			}
		}
		switch f.Flag {
		case "moved":
			marks = append(marks, "SiteWise's value moved under the PM's words; issue waits until the PM keeps theirs or takes SiteWise's")
		case "missing":
			marks = append(marks, "its record is gone; issue waits")
		}
		if f.New {
			marks = append(marks, "new this period")
		}
		if f.Source != "" {
			marks = append(marks, "words from document "+f.Source)
			r.outside = "the project report's words read from a document"
		}
		mark := ""
		if len(marks) > 0 {
			mark = " (" + strings.Join(marks, "; ") + ")"
		}
		r.line("    [%s] %s%s", key, strings.ReplaceAll(strings.Join(row, " | "), "\n", " / "), mark)
	}
	if t.Hidden > 0 {
		r.line("    %d hidden by the PM (keys %s; reports.restore_row brings one back).", t.Hidden, strings.Join(t.HiddenKeys, ", "))
	}
}
