package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"sitewise/internal/invoices"
	"sitewise/internal/procurement"
	"sitewise/internal/store"
)

// Procurement operations. procurement.tender is passed whole to
// ApplyTenderOps, which is one transaction and returns the change the
// change log can undo.

func procurementOperations() []operation {
	return []operation{
		{Name: "procurement.tender", About: "One edit to a package's tender comparison. Edits of a batch are for one package and apply together.",
			Fields: `package (id); op (add_adjustment|set_adjustment|remove_adjustment|set_adjustment_amount|apply_adjustment|move_line|take_out_line|edit_line); ` +
				`add_adjustment: label, note; set_adjustment_amount: adjustment (its id, or new for the one an add_adjustment earlier in the same apply makes), submission (the firm's column id), amount; ` +
				`apply_adjustment: adjustment, submission, applied (true|false); move_line: line (id), row (a row key); take_out_line: line; ` +
				`check_column: submission, checked (true) — the PM vouches for the column, so SiteWise prepares it for their click`,
			Figures: map[string]string{"amount": "money"},
			Routes:  []string{"POST /projects/{id}/procurement/packages/{pkg}/tender/ops"}, Hold: tenderHold, Batch: tenderBatch, Card: tenderCard},
	}
}

// tenderEdit is a TenderOp as chat sends it, with the package it is for.
type tenderEdit struct {
	Package string `json:"package"`
	store.TenderOp
}

func packageByRef(pkgs []procurement.Package, ref string) (procurement.Package, error) {
	if strings.TrimSpace(ref) == "" {
		return procurement.Package{}, refuse("package", "Name the package by its id.")
	}
	return byRef(pkgs, func(p procurement.Package) string { return p.ID }, ref, "package")
}

func decodeTender(call opCall) (tenderEdit, error) {
	var e tenderEdit
	// The model sometimes writes a switch as the word: "applied": "true".
	fields := call.Fields
	var loose map[string]any
	if json.Unmarshal(fields, &loose) == nil {
		for _, k := range []string{"applied", "checked", "counted"} {
			switch s, _ := loose[k].(string); strings.ToLower(strings.TrimSpace(s)) {
			case "true", "yes":
				loose[k] = true
			case "false", "no":
				loose[k] = false
			}
		}
		if b, err := json.Marshal(loose); err == nil {
			fields = b
		}
	}
	dec := json.NewDecoder(bytes.NewReader(fields))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return e, refuse("", "The fields are not in the shape a tender edit takes.")
	}
	return e, nil
}

// tenderCard says an add or sub as the PM would read it back: its label,
// the amount and the firm by name. Played, the card printed the operation's
// description and the column's id. Other edits keep the card's own words.
func tenderCard(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
	e, err := decodeTender(opCall{Fields: raw})
	if err != nil {
		return "", err
	}
	firm := "the firm"
	var stands *int64
	var others []firmSum
	if e.Submission != "" {
		pkgs, err := d.Store.ReadPackages(ctx, who.OrgID, project)
		if err != nil {
			return "", err
		}
		pkg, err := packageByRef(pkgs, e.Package)
		if err != nil {
			return "", err
		}
		table, err := d.Store.ReadPriceTable(ctx, who.OrgID, project, pkg.ID)
		if err != nil {
			return "", err
		}
		every := true
		for _, c := range table.Columns {
			switch {
			case c.Firm == nil:
			case strings.HasPrefix(c.Submission.ID, e.Submission):
				firm = c.Firm.Name
				if c.Tender != nil {
					stands = c.Tender.LikeForLike
				}
			case c.Tender != nil && c.Tender.LikeForLike != nil:
				others = append(others, firmSum{c.Firm.Name, *c.Tender.LikeForLike})
			default:
				every = false
			}
		}
		if !every {
			// An order that leaves a firm out is not the comparison's.
			others = nil
		}
	}
	return tenderCardWords(e.TenderOp, firm, stands, others), nil
}

// firmSum is one firm's like-for-like sum, in cents, as the comparison has
// it now.
type firmSum struct {
	Firm  string
	Cents int64
}

// tenderCardWords are an add or sub's three edits in plain words; "" leaves
// any other edit to the card's own words. stands is the firm's like-for-like
// sum in cents as the table has it now, nil when it has none; others are the
// other firms' sums, empty unless every one of them has a sum.
func tenderCardWords(op store.TenderOp, firm string, stands *int64, others []firmSum) string {
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	switch op.Op.Op {
	case "add_adjustment":
		return fmt.Sprintf("Add %q to the comparison as an add or sub.", str(op.Label))
	case "set_adjustment_amount":
		out := fmt.Sprintf("Price it at %s for %s", dollarsText(str(op.Amount)), firm)
		// The sum and the order are Go's, on the card and in what chat reads
		// back. Played, chat added the two itself (the answer's figure was
		// marked to check) or left the comparison until after the press.
		// Only for a new add priced ex GST: an add the firm already carries
		// is in the sum as it stands.
		add, ok, err := invoices.ParseCents(str(op.Amount))
		if err != nil || !ok || stands == nil || op.Adjustment != store.NewAdjustment || (op.GST != nil && *op.GST == "inc") {
			return out + "."
		}
		with := *stands + add
		out += fmt.Sprintf(": %s like for like as it stands, %s with it.", dollars(*centsMoney(stands)), dollars(*centsMoney(&with)))
		if len(others) == 0 {
			return out
		}
		return out + " Like for like the order is then " + orderWords(append([]firmSum{{firm, with}}, others...)) + "."
	case "apply_adjustment":
		if op.Applied != nil && !*op.Applied {
			return fmt.Sprintf("Leave it out of %s's like-for-like sum.", firm)
		}
		return fmt.Sprintf("Count it in %s's like-for-like sum. The quoted price stays as quoted.", firm)
	}
	return ""
}

// tenderHold: checking a firm's column is the PM vouching for it, so it
// waits for a click.
func tenderHold(_ context.Context, _ Deps, _ opActor, _ string, raw json.RawMessage) (string, error) {
	e, err := decodeTender(opCall{Fields: raw})
	if err != nil {
		return "", err
	}
	if e.Checked != nil || strings.Contains(e.Op.Op, "check") {
		return "Checking a tender column is yours to confirm, so it waits for your click.", nil
	}
	return "", nil
}

func tenderBatch(ctx context.Context, d Deps, who opActor, project string, in opBatch) (opApplied, error) {
	pkgs, err := d.Store.ReadPackages(ctx, who.OrgID, project)
	if err != nil {
		return opApplied{}, err
	}
	var pkg procurement.Package
	ops := make([]store.TenderOp, len(in.Calls))
	for i, call := range in.Calls {
		e, err := decodeTender(call)
		if err != nil {
			return opApplied{}, asOpError(i, err)
		}
		p, err := packageByRef(pkgs, e.Package)
		if err != nil {
			return opApplied{}, asOpError(i, err)
		}
		if i > 0 && p.ID != pkg.ID {
			return opApplied{}, &opError{Index: i, Field: "package", Message: "A batch of tender edits is for one package."}
		}
		pkg, ops[i] = p, e.TenderOp
	}
	table, err := d.Store.ReadPriceTable(ctx, who.OrgID, project, pkg.ID)
	if err != nil {
		return opApplied{}, err
	}
	if table.Tender == nil {
		return opApplied{}, &opError{Index: -1, Message: fmt.Sprintf("%q has no tender comparison yet.", pkg.Title)}
	}
	if err := wholeTenderRefs(table.Tender, ops); err != nil {
		return opApplied{}, err
	}
	change, err := d.Store.ApplyTenderOps(ctx, who.OrgID, project, pkg.ID, who.UserID, table.Tender.Version, ops)
	if err != nil {
		return opApplied{}, err
	}
	out := opApplied{ChangeID: change, Undo: opUndo{Kind: "change"}}
	if change == "" {
		out.Undo.Kind = "none"
	}
	last := -1
	for i, op := range ops {
		out.Results = append(out.Results, opResult{Op: in.Calls[i].Op, Summary: tenderSummary(op, pkg.Title)})
		if op.Op.Op == "set_adjustment_amount" || op.Op.Op == "apply_adjustment" {
			last = i
		}
	}
	// "Add $38,500 for the tanks and compare the three again": the order
	// after an add or sub is Go's and is said with the change. Played, chat
	// applied the add and compared nothing. The change stands whether or
	// not this second read works.
	if last >= 0 {
		if after, err := d.Store.ReadPriceTable(ctx, who.OrgID, project, pkg.ID); err == nil {
			if sums := likeForLikeSums(after); len(sums) > 1 {
				out.Results[last].Summary += " Like for like the order is now " + orderWords(sums) + "."
			}
		}
	}
	return out, nil
}

// likeForLikeSums are the firms' like-for-like sums as the table has them,
// nil unless every firm on it has one: an order that leaves a firm out is
// not the comparison's.
func likeForLikeSums(t store.PriceTable) []firmSum {
	var sums []firmSum
	for _, c := range t.Columns {
		if c.Firm == nil {
			continue
		}
		if c.Tender == nil || c.Tender.LikeForLike == nil {
			return nil
		}
		sums = append(sums, firmSum{c.Firm.Name, *c.Tender.LikeForLike})
	}
	return sums
}

// orderWords lists firms and their sums, lowest first.
func orderWords(sums []firmSum) string {
	order := append([]firmSum(nil), sums...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].Cents < order[j].Cents })
	parts := make([]string, len(order))
	for i, f := range order {
		parts[i] = f.Firm + " " + dollars(*centsMoney(&f.Cents))
	}
	return strings.Join(parts, ", ")
}

// wholeTenderRefs makes whole ids of the short ones chat's read printed: a
// firm's column, a line, an add or sub. The store takes only whole ids, so
// without this every edit chat named by a read's id was refused. "new" is
// left alone: it names the add or sub an earlier edit of the same batch
// makes, whose id nobody has yet (store.ApplyTenderOps).
func wholeTenderRefs(t *store.TenderTable, ops []store.TenderOp) error {
	var columns, lines, adjustments []string
	for _, c := range t.Columns {
		columns = append(columns, c.SubmissionID)
		for _, l := range c.Lines {
			lines = append(lines, l.ID)
		}
	}
	for _, a := range t.Adjustments {
		adjustments = append(adjustments, a.ID)
	}
	whole := func(i int, field, what string, ids []string, ref *string) error {
		if *ref == "" || field == "adjustment" && *ref == store.NewAdjustment {
			return nil
		}
		id, err := byRef(ids, func(s string) string { return s }, *ref, what)
		if err != nil {
			e := asOpError(i, err)
			e.Field = field
			return e
		}
		*ref = id
		return nil
	}
	for i := range ops {
		if err := whole(i, "submission", "firm's column", columns, &ops[i].Submission); err != nil {
			return err
		}
		if err := whole(i, "line", "tender line", lines, &ops[i].Line); err != nil {
			return err
		}
		if err := whole(i, "adjustment", "add or sub", adjustments, &ops[i].Adjustment); err != nil {
			return err
		}
	}
	return nil
}

func tenderSummary(op store.TenderOp, pkg string) string {
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	switch op.Op.Op {
	case "add_adjustment":
		return fmt.Sprintf("Added the adjustment %q to the %s comparison.", str(op.Label), pkg)
	case "set_adjustment_amount":
		return fmt.Sprintf("Set an adjustment amount of %s on the %s comparison.", dollarsText(str(op.Amount)), pkg)
	case "apply_adjustment":
		return fmt.Sprintf("Applied an adjustment on the %s comparison.", pkg)
	case "move_line":
		return fmt.Sprintf("Moved a tender line on the %s comparison.", pkg)
	}
	return fmt.Sprintf("Tender edit on %s: %s.", pkg, op.Op.Op)
}

func dollarsText(s string) string {
	if s == "" {
		return "unknown"
	}
	m, err := typedAmount("amount", s)
	if err != nil {
		return s
	}
	return dollars(m)
}
