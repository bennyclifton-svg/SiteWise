package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"sitewise/internal/agent"
	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// The view tool: chat moves
// the screen. A move changes no record, so it has no Undo and no click.

// viewFilters are the named filters per table (chat_filters.go): sets that
// are a rule, not a judgement, computed in Go so the model picks them in
// one round. A later plan adds its own here ("awaiting a reply", "overdue",
// "to check"); the tool description lists whatever is in this map.
var viewFilters = map[string]map[string]namedFilter{
	"cost_lines": {
		"no_budget":   {rows: costNoBudget, shown: "with no budget", none: "Every cost line in the totals has a budget."},
		"over_budget": {rows: costOverBudget, shown: "over budget on claims to date", none: "No cost line has claimed more than its budget."},
		"excluded":    {rows: costExcluded, shown: "excluded from the totals", none: "No cost line is excluded."},
	},
	"documents": {
		"not_filed":  {rows: attentionRule(attentionDocuments, reports.RuleDocumentNotFiled), shown: "not filed", none: "No document is marked not filed."},
		"not_read":   {rows: docFilter(isNotRead), shown: "the profile does not read", none: "The profile reads every document."},
		"superseded": {rows: docFilter(isSuperseded), shown: "superseded by a newer revision", none: "No document has been superseded."},
	},
	"program": {
		"no_duration": {rows: attentionRule(attentionProgram, reports.RuleProgramNoDuration), shown: "with no duration", none: "Every Program activity has a duration."},
		"critical":    {rows: programFilter(programCritical), shown: "on the critical path", none: "No Program row is on the critical path."},
	},
	"procurement": {
		"no_quote":        {rows: packageNoQuote, shown: "with no quote", none: "Every package has at least one quote."},
		"link_not_opened": {rows: packageLinkNotOpened, shown: "with an invited firm that has not opened its link", none: "Every firm sent a link has opened it, or none has a link."},
	},
	"register": {
		"overdue":  {rows: registerFilter(registerOverdue), shown: "past the response date", none: "No RFI is past its response date."},
		"with_me":  {rows: registerFilter(registerWithMe), shown: "with you (answered, or your drafts)", none: "Nothing on the register is with you."},
		"to_check": {rows: registerFilter(registerToCheck), shown: "to check (a possible answer or evidence, or a condition SiteWise read)", none: "No register row has anything to check."},
		// Consent conditions. Open before a gate is
		// reports.ConditionOpenBefore, the definition the attention rules use.
		"open_before_cc": {rows: registerFilter(conditionOpenBefore(delivery.GateConstructionCertificate)), shown: "consent conditions open before the construction certificate", none: "No consent condition is open before the construction certificate."},
		"open_before_oc": {rows: registerFilter(conditionOpenBefore(delivery.GateOccupation)), shown: "consent conditions open before occupation", none: "No consent condition is open before occupation."},
		"no_one":         {rows: registerFilter(conditionNoOne), shown: "consent conditions with no one to act", none: "Every open consent condition has someone to act."},
	},
	// Variations and claims: each is reports.Attention's own rule
	// or the claim's figures, so the screen, chat and the report agree.
	"variations": {
		"undecided": {rows: attentionRule(attentionLedger, reports.RuleVariationsUndecided), shown: "waiting for a decision", none: "No variation is waiting for a decision."},
	},
	"claims": {
		"schedule_due":     {rows: claimsScheduleDue, shown: "with a payment schedule due, past due or to check", none: "No payment schedule is due or past due."},
		"awaiting_invoice": {rows: claimsAwaitingInvoice, shown: "waiting for their tax invoice", none: "Every claim has its tax invoice, or is its own."},
	},
	"claim_rows": {
		"unassessed": {rows: claimRowsUnassessed, shown: "not yet assessed", none: "Every row of every open claim is assessed."},
	},
}

// viewDialogs are the dialogs chat may open, filled in, when the PM asks to
// see or check. It opens them; the PM presses the button inside. When the PM
// asks for the act itself, chat prepares its press instead (ops_press.go).
var viewDialogs = map[string]string{"award": "the award dialog", "share": "Share", "report": "the project report", "claim": "the claim's panel",
	"tenders": "Procurement's tenders", "tender": "the Tender sheet", "release": "the Release dialog", "addendum": "the Add addendum dialog",
	"clarification": "Send, as a clarification to one firm", "closeout": "the Close-out letters dialog", "respond": "the item's response form"}

// viewIn is the view tool's input.
type viewIn struct {
	Do     string            `json:"do"`
	Table  string            `json:"table"`
	IDs    []string          `json:"ids"`
	Filter string            `json:"filter"`
	Dialog string            `json:"dialog"`
	Fields map[string]string `json:"fields"`
	Final  bool              `json:"final"`
}

// view is the tool that moves the screen. It checks the table, every id and
// the dialog, and returns the move as a view event. It writes nothing, so
// it is done at once even in a turn that read a document.
func (b *chatBox) view(ctx context.Context, st *agent.State, input json.RawMessage) agent.Output {
	var in viewIn
	if err := json.Unmarshal(input, &in); err != nil {
		return toolError("The view input is not valid.")
	}
	v, bad := checkView(ctx, b.d, b.who, b.project, in)
	if bad != "" {
		return toolError("%s", bad)
	}
	if v.Dialog == "send" && st != nil && st.Outside {
		contacts, err := b.d.Store.ProjectMailContacts(ctx, b.who.OrgID, b.project)
		if err != nil {
			return toolError("The project's firms could not be read.")
		}
		guardSendFields(v.Fields, st.Said, contacts)
	}
	return agent.Output{Text: "Done on the PM's screen: " + v.Line, Views: []agent.View{v}, Final: in.Final}
}

// checkView turns the model's view call into a move the strip can make, or
// says what is wrong with it.
func checkView(ctx context.Context, d Deps, who opActor, project string, in viewIn) (agent.View, string) {
	if in.Dialog != "" || in.Do == "open" && in.Table == "" {
		return checkDialog(ctx, d, who, project, in)
	}
	t, ok := viewTables[in.Table]
	if !ok {
		return agent.View{}, "Tables are " + strings.Join(viewTableNames, ", ") + ". If the PM asked for another table, say \"" + declineWords + "\" and name the screen; nothing on screen was changed."
	}
	if in.Filter != "" {
		return checkFilter(ctx, d, who, project, in, t)
	}
	v := agent.View{Do: in.Do, Table: in.Table}
	switch in.Do {
	case "show":
		v.Line = "Showed the " + t.many + "."
		return v, ""
	case "clear":
		v.Line = "Cleared the " + t.many + " back to all rows."
		return v, ""
	case "select", "only", "open":
	default:
		return agent.View{}, "do is show, open, select, only or clear."
	}
	if len(in.IDs) == 0 {
		return agent.View{}, "Name the rows by id."
	}
	if len(in.IDs) > maxScreenIDs {
		return agent.View{}, fmt.Sprintf("That is %d rows; chat moves at most %d at once. Narrow the set.", len(in.IDs), maxScreenIDs)
	}
	if in.Do == "open" && len(in.IDs) != 1 {
		return agent.View{}, "open takes one id."
	}
	rows, err := tableRows(ctx, d, who, project, in.Table)
	if err != nil {
		d.Log.Printf("chat view %s failed: %v", in.Table, err)
		return agent.View{}, "The " + t.many + " could not be read."
	}
	for _, ref := range in.IDs {
		full, err := byRef(rows, func(id string) string { return id }, ref, t.one)
		if err != nil {
			return agent.View{}, err.Error() + " Nothing on screen was changed."
		}
		if !containsID(v.IDs, full) {
			v.IDs = append(v.IDs, full)
		}
	}
	switch in.Do {
	case "select":
		v.Line = "Selected " + t.count(len(v.IDs)) + "."
	case "only":
		v.Line = "Showing only " + t.count(len(v.IDs)) + "."
	default:
		v.Line = "Opened " + t.one + " " + shortID(v.IDs[0]) + "."
	}
	return v, ""
}

// checkDialog fills a dialog from ids Go has checked. The award dialog
// opens on one firm's column of one package; the PM presses Award.
func checkDialog(ctx context.Context, d Deps, who opActor, project string, in viewIn) (agent.View, string) {
	if in.Do != "open" {
		return agent.View{}, "A dialog is opened with do open."
	}
	what, ok := viewDialogs[in.Dialog]
	if !ok {
		return agent.View{}, "The dialogs chat can open are award (fields package and column), share (fields kind, then documents, report, or package and firm; shared_with and days if the PM said them), report (field issue yes to open its issue form), send (documents, to, cc, subject, note, reply_to, issue; or claim to send that claim's issued payment schedule; or rfi with to, cc and subject to open that RFI's sheet), claim (field claim: its id or number), tenders (no fields: shows Procurement's table, where each package's RFP or RFT cell says where its tender stands), tender (field package: opens its Tender sheet), release (field package: opens its Release dialog filled in; the PM presses Release), addendum (field package: opens Add addendum with its draft while out to tender; the PM presses Issue), clarification (fields package and firm: opens Send to that firm alone about its own tender, after closing; the PM presses Send) closeout (field package: opens the Close-out letters dialog after award, the award letter first; the PM presses Send) and respond (fields item, as RFI-003, and body: opens the item's sheet with the reply written in; the PM presses Record reply)."
	}
	if in.Dialog == "share" {
		fields, line, bad := checkShareDialog(ctx, d, who, project, in.Fields)
		if bad != "" {
			return agent.View{}, bad
		}
		return agent.View{Do: "open", Dialog: "share", Fields: fields, Line: line}, ""
	}
	if in.Dialog == "report" {
		return checkReportDialog(ctx, d, who, project, in)
	}
	if in.Dialog == "send" {
		fields, line, bad := checkSendDialog(ctx, d, who, project, in.Fields)
		if bad != "" {
			return agent.View{}, bad
		}
		return agent.View{Do: "open", Dialog: "send", Fields: fields, Line: line}, ""
	}
	if in.Dialog == "claim" {
		return checkClaimDialog(ctx, d, who, project, in)
	}
	if in.Dialog == "respond" {
		return checkRespondDialog(ctx, d, who, project, in.Fields)
	}
	// Procurement's table shows every tender; it names nothing, so there is
	// nothing to check (tender assembly 4.6).
	if in.Dialog == "tenders" {
		return agent.View{Do: "open", Dialog: "tenders", Line: "Showed the tenders in Procurement."}, ""
	}
	if in.Dialog == "tender" || in.Dialog == "release" || in.Dialog == "addendum" || in.Dialog == "clarification" || in.Dialog == "closeout" {
		return checkTenderDialog(ctx, d, who, project, in)
	}
	pkgs, err := d.Store.ReadPackages(ctx, who.OrgID, project)
	if err != nil {
		return agent.View{}, "Procurement could not be read."
	}
	board, _, err := d.Store.ProcurementBoard(ctx, who.OrgID, project)
	if err != nil {
		return agent.View{}, "Procurement could not be read."
	}
	var live []string
	title := map[string]string{}
	for _, p := range pkgs {
		if p.RetiredAt == nil {
			live = append(live, p.ID)
			title[p.ID] = p.Title
		}
	}
	pkg, err := byRef(live, func(id string) string { return id }, in.Fields["package"], "package")
	if err != nil {
		return agent.View{}, err.Error()
	}
	var columns []string
	firm := map[string]string{}
	for _, c := range board[pkg] {
		if c.SubmissionID != "" {
			columns = append(columns, c.SubmissionID)
			firm[c.SubmissionID] = c.FirmName
		}
	}
	col, err := byRef(columns, func(id string) string { return id }, in.Fields["column"], "quoted firm (column) on that package")
	if err != nil {
		return agent.View{}, err.Error()
	}
	return agent.View{Do: "open", Dialog: in.Dialog, Fields: map[string]string{"package": pkg, "column": col},
		Line: fmt.Sprintf("Opened %s for %s on %s. Press Award there to award it.", what, firm[col], title[pkg])}, ""
}

// checkFilter turns a filter name into the move it makes.
func checkFilter(ctx context.Context, d Deps, who opActor, project string, in viewIn, t viewTable) (agent.View, string) {
	f, ok := viewFilters[in.Table][in.Filter]
	if !ok {
		return agent.View{}, fmt.Sprintf("There is no filter %q for %s. The filters for %s are %s. Any other set: pick the rows by id from a read.", in.Filter, t.many, t.many, strings.Join(filterNames(in.Table), ", "))
	}
	if in.Do != "select" && in.Do != "only" {
		return agent.View{}, "A filter goes with do select or only."
	}
	if len(in.IDs) > 0 {
		return agent.View{}, "Give a filter or ids, not both."
	}
	ids, err := f.rows(ctx, d, who, project)
	var refusal filterRefusal
	if errors.As(err, &refusal) {
		return agent.View{}, refusal.Error() + " Nothing on screen was changed."
	}
	if err != nil {
		d.Log.Printf("chat filter %s %s failed: %v", in.Table, in.Filter, err)
		return agent.View{}, "The " + t.many + " could not be read."
	}
	if len(ids) == 0 {
		// Nothing to select or show alone: the table is shown and the line
		// says so, so the PM is not left with an empty table.
		return agent.View{Do: "show", Table: in.Table, Line: f.none}, ""
	}
	if len(ids) > maxScreenIDs {
		return agent.View{}, fmt.Sprintf("There are %s %s, more than chat can move at once (%d). Nothing on screen was changed; ask the PM to narrow it.", t.count(len(ids)), f.shown, maxScreenIDs)
	}
	v := agent.View{Do: in.Do, Table: in.Table, IDs: ids, Filter: in.Filter, Shown: f.shown}
	if in.Do == "select" {
		v.Line = "Selected " + t.count(len(ids)) + " " + f.shown + "."
	} else {
		v.Line = "Showing " + t.count(len(ids)) + " " + f.shown + "."
	}
	return v, ""
}

// checkReportDialog opens the project report in its reader, with its issue
// form when asked. Issuing leaves the building, so the PM presses Issue.
func checkReportDialog(ctx context.Context, d Deps, who opActor, project string, in viewIn) (agent.View, string) {
	r, err := d.Store.MonthlyReport(ctx, who.OrgID, project)
	if err != nil {
		return agent.View{}, "There is no project report yet. Prepare it first with apply reports.update. Nothing on screen was changed."
	}
	fields := map[string]string{"report": r.ID}
	line := "Opened the project report."
	if strings.EqualFold(strings.TrimSpace(in.Fields["issue"]), "yes") {
		fields["issue"] = "yes"
		line = "Opened the project report's issue form. Press Freeze and issue PDF there to issue it."
	}
	return agent.View{Do: "open", Dialog: "report", Fields: fields, Line: line}, ""
}

// checkRespondDialog opens an item's sheet with its reply box filled in, by
// the same reading the press uses (readResponse), so what the form shows is
// what delivery.respond would send. The PM presses Record reply there.
func checkRespondDialog(ctx context.Context, d Deps, who opActor, project string, f map[string]string) (agent.View, string) {
	body := f["body"]
	if body == "" && f["outcome"] != "" {
		// A proposed result alone: its reasons are the words.
		body = f["reasons"]
	}
	r, err := readResponse(ctx, d, who, project, map[string]any{"item": f["item"], "body": body})
	if err != nil {
		return agent.View{}, asOpError(-1, err).Message + " Nothing on screen was changed."
	}
	if len(r.body) > 20000 {
		return agent.View{}, "The response is too long. Nothing on screen was changed."
	}
	out := map[string]string{"item": r.item.ID, "body": r.body}
	line := "Opened " + itemWords(r.item) + " with the response written in. Press Record reply there to send it."
	proposed, bad := proposedResult(r.item, f)
	if bad != "" {
		return agent.View{}, bad + " Nothing on screen was changed."
	}
	switch {
	case proposed != nil:
		maps.Copy(out, proposed)
		line = "Opened " + itemWords(r.item) + " with a result proposed in its result form, to check. Nothing is recorded until the PM presses Record result."
	case f["outcome"] != "" && delivery.Raised(r.item.Content):
		// Guardrail 3: what the other party decided is the PM's to record.
		line += " Their result is yours to record from what they sent, so it was left blank."
	}
	if out["body"] != "" {
		out["drafted"] = draftSource(f["sources"])
	}
	return agent.View{Do: "open", Dialog: "respond", Fields: out, Line: line}, ""
}

// draftSource is a drafted fill's sources, as the screen shows them.
func draftSource(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Drafted by SiteWise"
	}
	if len(s) > delivery.MaxSource {
		s = s[:delivery.MaxSource]
	}
	return s
}

// proposedResult is a result chat proposes on a claim received, where the
// PM assesses it: the outcome, the days granted or the amount approved, and
// the reasons, for the result form, unrecorded (docs/decisions.md
// 2026-12-06-drafting-with-the-model, guardrail 3). On an item the host
// raised, or a kind with no result, there is none.
func proposedResult(it delivery.Item, f map[string]string) (map[string]string, string) {
	outcome := strings.TrimSpace(f["outcome"])
	if outcome == "" || delivery.Raised(it.Content) {
		return nil, ""
	}
	out := map[string]string{"outcome": outcome, "reasons": strings.TrimSpace(f["reasons"]), "result_drafted": draftSource(f["sources"])}
	switch it.Kind {
	case delivery.KindEOTClaim:
		switch outcome {
		case delivery.OutcomeGranted, delivery.OutcomeGrantedInPart:
			n, err := strconv.Atoi(strings.TrimSpace(f["days_granted"]))
			if err != nil || n < 1 || n > 3650 {
				return nil, "A grant needs days_granted as a whole number of days."
			}
			out["days_granted"] = strconv.Itoa(n)
		case delivery.OutcomeRejected, delivery.OutcomeMoreInfo:
		default:
			return nil, "An EOT claim's outcome is granted, granted_in_part, rejected or more_information."
		}
	case delivery.KindVariationClaim:
		switch outcome {
		case delivery.OutcomeApproved:
			c, found, err := invoices.ParseCents(f["approved"])
			if err != nil || !found {
				return nil, "An approval needs approved, the amount in dollars."
			}
			out["approved"] = centsPlain(c)
		case delivery.OutcomeRejected, delivery.OutcomeMoreInfo:
		default:
			return nil, "A variation claim's outcome is approved, rejected or more_information."
		}
	default:
		return nil, ""
	}
	return out, ""
}

// centsPlain is whole cents as dollars the result form reads: 1234.50.
func centsPlain(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// checkClaimDialog opens one progress claim's panel with its assessment in
// place. Issuing leaves the building, so the PM presses Issue payment
// schedule there; chat never issues.
func checkClaimDialog(ctx context.Context, d Deps, who opActor, project string, in viewIn) (agent.View, string) {
	v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, todaySydney())
	if err != nil {
		return agent.View{}, "The claims could not be read."
	}
	c, err := claimRef(v, in.Fields["claim"])
	if err != nil {
		return agent.View{}, err.Error() + " Nothing on screen was changed."
	}
	line := fmt.Sprintf("Opened claim %s. Press Issue payment schedule there to issue it.", c.Number)
	if c.Figures.Unassessed > 0 || c.Figures.MissingReasons > 0 {
		line = fmt.Sprintf("Opened claim %s. It cannot be issued yet: %d rows are not assessed and %d need a reason.", c.Number, c.Figures.Unassessed, c.Figures.MissingReasons)
	}
	return agent.View{Do: "open", Dialog: "claim", Fields: map[string]string{"claim": c.InvoiceID}, Line: line}, ""
}

// claimsAwaitingInvoice are the claims with no tax invoice linked that are
// not their own.
func claimsAwaitingInvoice(ctx context.Context, d Deps, who opActor, project string) ([]string, error) {
	v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, todaySydney())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range v.Claims {
		if c.AwaitingInvoice {
			ids = append(ids, c.InvoiceID)
		}
	}
	return ids, nil
}

// claimsScheduleDue is the claims attention names: past due, due within two
// business days, or with a date to check (reports.ScheduleDue).
func claimsScheduleDue(ctx context.Context, d Deps, who opActor, project string) ([]string, error) {
	in, err := loadAttention(ctx, d, who, project, attentionLedger)
	if err != nil || in.Ledger == nil {
		return nil, err
	}
	var ids []string
	for _, c := range in.Ledger.Claims {
		if c.Alert == invoices.AlertOverdue || reports.ScheduleDue(c) {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}

// claimRowsUnassessed are the rows of claims not yet issued that have no
// assessed amount.
func claimRowsUnassessed(ctx context.Context, d Deps, who opActor, project string) ([]string, error) {
	v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, todaySydney())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range v.Claims {
		if len(c.Issued) > 0 {
			continue
		}
		for _, r := range c.Rows {
			if r.Assessed == nil {
				ids = append(ids, r.ID)
			}
		}
	}
	return ids, nil
}

// checkClarificationDialog opens Send as a clarification to one firm that
// tendered, after closing: the screen fills in To that firm alone and the
// neutral opening. The PM presses Send.
func checkClarificationDialog(s store.TenderSheet, ref string) (agent.View, string) {
	ref = strings.TrimSpace(ref)
	if s.Tender.Held || s.Tender.ReleasedAt == nil && s.Tender.Status != store.TenderAwarded {
		return agent.View{}, s.PackageTitle + " is " + s.Tender.Words + ": a clarification goes after closing. Nothing on screen was changed."
	}
	var found []store.Tenderer
	for _, f := range s.Tenderers {
		if f.FirmID == strings.ToLower(ref) || strings.EqualFold(f.FirmName, ref) || len(ref) >= 4 && strings.Contains(strings.ToLower(f.FirmName), strings.ToLower(ref)) {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		return agent.View{}, fmt.Sprintf("Name one firm on %s (field firm); %q matches %d. Nothing on screen was changed.", s.PackageTitle, ref, len(found))
	}
	f := found[0]
	if f.SubmissionID == "" || f.Status == store.TendererWithdrawn {
		return agent.View{}, f.FirmName + " has no tender on " + s.PackageTitle + " to clarify. Nothing on screen was changed."
	}
	if f.Email == "" {
		return agent.View{}, f.FirmName + " has no email; add it on the Tender sheet first. Nothing on screen was changed."
	}
	return agent.View{Do: "open", Dialog: "clarification", Fields: map[string]string{"package": s.PackageID, "firm": f.FirmID},
		Line: "Opened Send to " + f.FirmName + " alone, as a clarification of its tender for " + s.PackageTitle + ". Write the question and press Send."}, ""
}

// checkTenderDialog opens a package's Tender sheet, or its Release dialog
// filled in from the package's own closing and late switch. Release sends
// mail, so the PM presses it; chat never does.
func checkTenderDialog(ctx context.Context, d Deps, who opActor, project string, in viewIn) (agent.View, string) {
	p, err := pkgOf(ctx, d, who, project, map[string]any{"package": in.Fields["package"]})
	if err != nil {
		return agent.View{}, "Name the package by its id from the outline. Nothing on screen was changed."
	}
	s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return agent.View{}, "The tender could not be read. Nothing on screen was changed."
	}
	fields := map[string]string{"package": s.PackageID}
	if in.Dialog == "tender" {
		return agent.View{Do: "open", Dialog: "tender", Fields: fields, Line: "Opened the Tender sheet for " + s.PackageTitle + "."}, ""
	}
	if in.Dialog == "addendum" {
		// Issue sends mail to every firm, so the PM presses it; chat opens
		// the dialog with the draft in it.
		if s.Tender.Status != "out_to_tender" {
			return agent.View{}, s.PackageTitle + " is not out to tender (" + s.Tender.Words + "): an addendum goes only after Release and before closing. Nothing on screen was changed."
		}
		line := "Opened Add addendum for " + s.PackageTitle + ". Press Issue there to send it to every firm not declined."
		if s.AddendumDraft != nil {
			line = "Opened Add addendum for " + s.PackageTitle + " with the draft (" + s.AddendumDraft.Contents + "). Press Issue there to send it to every firm not declined."
		}
		if w := s.AddendumWindow; w != nil {
			line += " Closing is " + countOf(w.WorkingDaysLeft, "working day") + " away; the dialog offers to extend it."
		}
		return agent.View{Do: "open", Dialog: "addendum", Fields: fields, Line: line}, ""
	}
	if in.Dialog == "clarification" {
		return checkClarificationDialog(s, in.Fields["firm"])
	}
	if in.Dialog == "closeout" {
		// Sending is the PM's press; chat opens the dialog with Go's wording.
		co := s.CloseOut
		if s.Tender.Status != store.TenderAwarded || co == nil {
			return agent.View{}, s.PackageTitle + " is not awarded (" + s.Tender.Words + "): close-out letters go after award. Nothing on screen was changed."
		}
		line := "Opened Close-out letters for " + s.PackageTitle + ". Press Send there: the award letter goes first."
		if co.Unsent == 0 {
			line = "Opened Close-out letters for " + s.PackageTitle + ". Every letter has been sent; none goes twice."
		}
		return agent.View{Do: "open", Dialog: "closeout", Fields: fields, Line: line}, ""
	}
	if s.Tender.ReleasedAt != nil {
		return agent.View{}, s.PackageTitle + " was released already; Release goes once. Nothing on screen was changed."
	}
	line := "Opened Release for " + s.PackageTitle + ". Press Release there to send it to every invited firm."
	if !s.Release.Ready {
		line = "Opened Release for " + s.PackageTitle + ". It cannot go yet: " + strings.Join(s.Release.Blockers, " ")
	}
	return agent.View{Do: "open", Dialog: "release", Fields: fields, Line: line}, ""
}
