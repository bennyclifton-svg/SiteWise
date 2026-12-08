package httpapi

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"sitewise/internal/delivery"
	"sitewise/internal/procurement"
	"sitewise/internal/store"
)

// The forwarded operations. Each runs the screen's own handler (ops_forward.go). One with Undo applies at once;
// one without waits for the PM's click; a vouching one always waits.

type sender = func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error)

// forwardedOperations lists them by area.
func forwardedOperations(area string) []operation {
	var out []operation
	for _, fw := range slices.Concat(forwards, readForwards, shareForwards, consentForwards, mailForwards, tenderForwards, pressForwards, markForwards, pendingForwards) {
		if opArea(fw.Name) == area {
			out = append(out, fw.operation())
		}
	}
	return out
}

func pkgOf(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (procurement.Package, error) {
	pkgs, err := d.Store.ReadPackages(ctx, who.OrgID, project)
	if err != nil {
		return procurement.Package{}, err
	}
	ref := fieldText(f, "package")
	if p, err := packageByRef(pkgs, ref); err == nil {
		return p, nil
	}
	// A package may also be named by its title, or by its discipline
	// (consultant.civil): that is how a batch names the package the tender
	// it starts on a discipline makes, which has no id until it runs. The
	// outline prints a package as "Architect: Axis Studio Pty Ltd", so the
	// title may come with its firms after a colon.
	title, _, _ := strings.Cut(ref, ": ")
	for _, same := range []func(procurement.Package) bool{
		func(p procurement.Package) bool {
			return strings.EqualFold(p.Title, ref) || strings.EqualFold(p.Title, title)
		},
		func(p procurement.Package) bool { return p.DisciplineID != "" && p.DisciplineID == ref },
	} {
		var found []procurement.Package
		for _, p := range pkgs {
			if p.RetiredAt == nil && same(p) {
				found = append(found, p)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
	}
	return procurement.Package{}, refuse("package", "Name the package by its id from the outline.")
}

// spokenFirm is the directory firm a PM means by the first words of its
// name: "Basinworks" for "Basinworks Engineering Pty Ltd". It answers only
// when no firm has the typed name as its own and exactly one firm's name
// begins with it; otherwise the name goes as typed, as the screen sends it.
func spokenFirm(ctx context.Context, d Deps, who opActor, name string) (store.Firm, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if len(name) < 4 {
		return store.Firm{}, false
	}
	firms, err := d.Store.ReadFirms(ctx, who.OrgID, name)
	if err != nil {
		return store.Firm{}, false
	}
	var begins []store.Firm
	for _, f := range firms {
		n := strings.ToLower(f.Name)
		if n == name || spokenFirmName(n) == name {
			return store.Firm{}, false
		}
		if strings.HasPrefix(n, name+" ") {
			begins = append(begins, f)
		}
	}
	if len(begins) != 1 {
		return store.Firm{}, false
	}
	return begins[0], true
}

// firmOn finds a firm on a package's row by name or id.
func firmOn(ctx context.Context, d Deps, who opActor, project, pkg, name string) (id, submission, shown string, err error) {
	board, _, err := d.Store.ProcurementBoard(ctx, who.OrgID, project)
	if err != nil {
		return "", "", "", err
	}
	// The firm's own name or id first: "Basinworks" is that firm even when
	// "Basinworks Engineering Pty Ltd" is on the same row. Words of a name
	// are tried only when no firm is called exactly that.
	n := 0
	for _, whole := range []bool{true, false} {
		for _, c := range board[pkg] {
			own := strings.EqualFold(c.FirmName, name) || c.FirmID == name
			if whole && own || !whole && len(name) >= 4 && strings.Contains(strings.ToLower(c.FirmName), strings.ToLower(name)) {
				id, submission, shown = c.FirmID, c.SubmissionID, c.FirmName
				n++
			}
		}
		if n > 0 {
			break
		}
	}
	if n != 1 {
		return "", "", "", refuse("firm", "There is not exactly one firm called %q on that package.", name)
	}
	return id, submission, shown, nil
}

// withPlan adds the draft plan's id and version to a cost plan body.
func withPlan(path func(f map[string]any) map[string]string) sender {
	return func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
		p, err := draftPlan(ctx, d, who, project)
		if err != nil {
			return sent{}, err
		}
		s := sent{Body: f}
		if path != nil {
			s.Path = path(f)
		}
		if ref := fieldText(f, "line"); ref != "" {
			item, err := costLine(p, ref)
			if err != nil {
				return sent{}, err
			}
			s.Path = map[string]string{"item": item.ID}
			delete(f, "line")
		}
		f["plan_version_id"], f["version"] = p.ID, p.Version
		return s, nil
	}
}

func take(f map[string]any, name string) string {
	v := fieldText(f, name)
	delete(f, name)
	return v
}

var forwards = []forward{
	// ---- Procurement
	{Name: "procurement.add_package", About: "Add a consultant or trade package for one discipline.",
		Fields: `discipline (an id such as consultant.structural, consultant.acoustic, trade.mechanical; read procurement lists them)`,
		Route:  "POST /projects/{id}/procurement/rows",
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			if err := need(f, "discipline"); err != nil {
				return sent{}, err
			}
			return sent{Body: map[string]any{"discipline_id": fieldText(f, "discipline")}}, nil
		},
		Done: func(f map[string]any) string { return "Added a package for " + fieldText(f, "discipline") + "." }},
	{Name: "procurement.edit_package", About: "Rename a package or change how it is engaged.",
		Fields: `package (id); title; novation (no|option|yes); engaged_by (client|lead)`,
		Route:  "PATCH /projects/{id}/packages/{pkg}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			delete(f, "package")
			delete(f, "retired")
			delete(f, "remove_cost_lines")
			f["version"] = p.Version
			return sent{Path: map[string]string{"pkg": p.ID}, Body: f}, nil
		},
		Done: func(map[string]any) string { return "Changed the package." }},
	{Name: "procurement.remove_package", Click: true, About: "remove a package from Procurement; its draft cost lines go with it, frozen baselines and issued history stay.",
		Fields: `package (id)`, Route: "PATCH /projects/{id}/packages/{pkg}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			plan, err := draftPlan(ctx, d, who, project)
			if err != nil {
				return sent{}, err
			}
			retired := true
			body := map[string]any{"retired": retired, "version": p.Version}
			if plan.ID != "" {
				body["remove_cost_lines"], body["cost_plan_id"], body["cost_plan_version"] = true, plan.ID, plan.Version
			}
			return sent{Path: map[string]string{"pkg": p.ID}, Body: body}, nil
		},
		Done: func(map[string]any) string { return "Removed the package and its draft cost lines." }},
	{Name: "procurement.invite_firm", Undo: true, About: "Name a firm on a package before its quote arrives.",
		Fields: `package (id); name (the firm)`, Route: "POST /projects/{id}/procurement/packages/{pkg}/invitations",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			if err := need(f, "name"); err != nil {
				return sent{}, err
			}
			f["_title"] = p.Title
			if firm, ok := spokenFirm(ctx, d, who, fieldText(f, "name")); ok {
				f["name"] = firm.Name
				return sent{Path: map[string]string{"pkg": p.ID}, Body: map[string]any{"firm_id": firm.ID}}, nil
			}
			return sent{Path: map[string]string{"pkg": p.ID}, Body: map[string]any{"name": fieldText(f, "name")}}, nil
		},
		Card: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
			title := packageTitleFor(ctx, d, who, project, fieldText(f, "package"))
			if title == "" || fieldText(f, "name") == "" {
				return "", nil
			}
			return fmt.Sprintf("Invite %s to %s.", fieldText(f, "name"), title), nil
		},
		Done: func(f map[string]any) string {
			return fmt.Sprintf("Invited %s to %s.", fieldText(f, "name"), fieldText(f, "_title"))
		}},
	{Name: "procurement.remove_invitation", Undo: true, About: "Take an invited firm that has not quoted off a package.",
		Fields: `package (id); firm (its name)`, Route: "DELETE /projects/{id}/procurement/packages/{pkg}/invitations/{firm}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			id, sub, shown, err := firmOn(ctx, d, who, project, p.ID, fieldText(f, "firm"))
			if err != nil {
				return sent{}, err
			}
			if sub != "" {
				return sent{}, refuse("firm", "%s has quoted, so it is not an invitation to remove.", shown)
			}
			f["_title"], f["firm"] = p.Title, shown
			return sent{Path: map[string]string{"pkg": p.ID, "firm": id}}, nil
		},
		Done: func(f map[string]any) string {
			return fmt.Sprintf("Removed %s from %s.", fieldText(f, "firm"), fieldText(f, "_title"))
		}},
	{Name: "procurement.rename_invitation", About: "Correct the name of an invited firm.",
		Fields: `package (id); firm (its name now); name (the right name)`, Route: "PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			id, _, _, err := firmOn(ctx, d, who, project, p.ID, fieldText(f, "firm"))
			if err != nil {
				return sent{}, err
			}
			return sent{Path: map[string]string{"pkg": p.ID, "firm": id}, Body: map[string]any{"name": fieldText(f, "name")}}, nil
		}},
	{Name: "procurement.award", Click: true, About: "award a package to a firm the PM named.",
		Fields: `package (id); firm (its name)`, Route: "POST /projects/{id}/procurement/packages/{pkg}/award",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			// The lines an award writes are chosen by the PM in the award
			// dialog; chat does not choose them. The click takes them there.
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			return sent{}, refuse("", "An award's lines are chosen in the award dialog. Open Procurement, %s, and press Award beside the firm.", p.Title)
		}},
	{Name: "procurement.undo_award", Click: true, About: "undo a package's award.",
		Fields: `package (id)`, Route: "DELETE /projects/{id}/procurement/packages/{pkg}/award",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			return sent{Path: map[string]string{"pkg": p.ID}}, err
		}},
	{Name: "procurement.sign_off", Click: true, About: "sign off a package's comparison report with a recommendation.",
		Fields: `package (id); text (the recommendation, the PM's words)`, Route: "PUT /projects/{id}/procurement/packages/{pkg}/report",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			return sent{Path: map[string]string{"pkg": p.ID}, Body: map[string]any{"text": fieldText(f, "text"), "sign_off": true}}, err
		}},
	{Name: "procurement.create_report", About: "Prepare the RFP or RFT draft for a package.",
		Fields: `package (id)`, Route: "POST /projects/{id}/procurement/create",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			return sent{Body: map[string]any{"package_id": p.ID}}, err
		}},

	// ---- Profile
	{Name: "profile.set_scope", About: "Say whether building systems are in or out of scope.",
		Fields: `systems (an object: system id to "in", "out" or null to clear; ids are from read profile's scope list, e.g. site.landscaping)`,
		Route:  "PUT /projects/{id}/profile/scope"},
	{Name: "profile.accommodation", Undo: true, About: "Edit lines of the accommodation schedule.",
		Fields: `op (set|confirm|reset|delete|split|duplicate); lines (line ids from read accommodation); set: field (name|level|area|comment), value, and estimate (true when a level or area is your estimate, which the PM asked for; it fills blank cells only); ` +
			`confirm makes the lines' estimates the PM's own`,
		Figures: map[string]string{"value": "value"}, Estimates: []string{"value"},
		Route: "POST /projects/{id}/profile/accommodation",
		// Said per edit, so a card reads as what was set, not "done".
		Done: func(f map[string]any) string {
			n := 0
			if lines, ok := f["lines"].([]any); ok {
				n = len(lines)
			}
			estimate, _ := f["estimate"].(bool)
			switch fieldText(f, "op") {
			case "set":
				said := fmt.Sprintf("Set the %s of %s to %s", fieldText(f, "field"), countOf(n, "line"), strings.TrimSpace(fmt.Sprint(f["value"])))
				if estimate {
					said += ", as an estimate to check"
				}
				return said + "."
			case "confirm":
				return "Confirmed the estimates on " + countOf(n, "line") + "."
			}
			return "Edited " + countOf(n, "line") + " of the accommodation schedule (" + fieldText(f, "op") + ")."
		}},
	{Name: "profile.set_planning", About: "Record a planning value (gross floor area, construction duration and the like) with why.",
		Fields: `key (without plan., e.g. gross_floor_area); value; rationale (the PM's reason)`, Figures: map[string]string{"value": "value"},
		Route: "PUT /projects/{id}/planning/{key}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			key := strings.TrimPrefix(take(f, "key"), "plan.")
			live, err := d.Store.PlanningValues(ctx, who.OrgID, project, false)
			if err != nil {
				return sent{}, err
			}
			f["origin"], f["meaning"] = "user", "stated"
			for _, v := range live {
				if v.Key == key {
					f["version"] = v.Version
				}
			}
			return sent{Path: map[string]string{"key": key}, Body: f}, nil
		}},
	{Name: "profile.clear_planning", About: "Withdraw a planning value; it is kept as history.",
		Fields: `key`, Route: "DELETE /projects/{id}/planning/{key}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			key := strings.TrimPrefix(take(f, "key"), "plan.")
			live, err := d.Store.PlanningValues(ctx, who.OrgID, project, false)
			if err != nil {
				return sent{}, err
			}
			for _, v := range live {
				if v.Key == key {
					return sent{Path: map[string]string{"key": key}, Query: url.Values{"version": {strconv.FormatInt(v.Version, 10)}, "part_id": {v.PartID}}}, nil
				}
			}
			return sent{}, refuse("key", "There is no planning value %q to withdraw.", key)
		}},
	{Name: "profile.add_part", About: "Add a part of the building (a stage, a block, a tenancy).",
		Fields: `label; kind (as read profile lists them); ncc_class (optional)`, Route: "POST /projects/{id}/parts"},
	{Name: "profile.edit_part", About: "Rename or reclassify a part of the building.",
		Fields: `part (id); label; kind; ncc_class`, Route: "PATCH /projects/{id}/parts/{part}"},
	{Name: "profile.add_work_item", About: "Add a work item to the scope.",
		Fields: `part_id; system_id; action (new|upgrade|replace|retain|remove); title`, Route: "POST /projects/{id}/works"},
	{Name: "profile.edit_work_item", About: "Change a work item.",
		Fields: `wi (id); version; title; action; the other fields the Works screen sends`, Route: "PATCH /projects/{id}/works/{wi}"},
	{Name: "profile.retire_work_item", About: "Retire a work item.",
		Fields: `wi (id); the fields the Works screen sends`, Route: "POST /projects/{id}/works/{wi}/retire"},
	{Name: "profile.accept_implication", Click: true, About: "accept an implication: you are saying it applies and should be acted on.",
		Fields: `key (from read implications); action (optional)`, Route: "POST /projects/{id}/proposals/{key}/accept", Send: implicationSend},
	{Name: "profile.dismiss_implication", Click: true, About: "dismiss an implication: you are saying it does not apply.",
		Fields: `key (from read implications); rationale (the PM's reason)`, Route: "POST /projects/{id}/proposals/{key}/dismiss", Send: implicationSend},
	{Name: "profile.reopen_implication", About: "Undo a decision on an implication.",
		Fields: `key`, Route: "DELETE /projects/{id}/proposals/{key}/decision", Send: implicationSend},

	// ---- Program
	{Name: "program.accept_readings", Click: true, About: "accept proposed Program rows or document readings into the program.",
		Fields: `ids (the proposed rows or readings), or all: true`, Route: "POST /projects/{id}/program/accept",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			st, err := loadProgramForOps(ctx, d, who, project)
			f["version"] = st.Program.Version
			return sent{Body: f}, err
		}},
	{Name: "program.dismiss_readings", About: "Dismiss proposed document readings on the Program.",
		Fields: `the fields the Program screen sends`, Route: "POST /projects/{id}/program/readings/dismiss"},
	{Name: "program.decide_changes", Click: true, About: "accept or decline changes the Program proposes after its inputs changed.",
		Fields: `the fields the Program screen sends`, Route: "POST /projects/{id}/program/changes/decide"},

	// ---- Cost Plan: the further writes. All are covered by Undo.
	{Name: "cost_plan.reorder", Undo: true, About: "Put cost lines in a new order.",
		Fields: `ids (every line of one section, in the new order)`, Route: "PUT /projects/{id}/cost-plan/order", Send: withPlan(nil)},
	{Name: "cost_plan.subdivide", Undo: true, About: "Split one line into a group of lines.",
		Fields: `line (id); parts (the screen's list: label and amount each)`, Figures: map[string]string{"amount": "money"},
		Route: "POST /projects/{id}/cost-plan/items/{item}/subdivide", Send: withPlan(nil)},
	{Name: "cost_plan.settings", Undo: true, About: "Set the plan's GST basis, GST rate, price date or coverage note.",
		Fields: `currency (AUD); tax_basis (ex_tax|inc_tax); tax_rate (0.1 is 10%); price_date; coverage`, Figures: map[string]string{"tax_rate": "value", "price_date": "date"},
		Route: "PUT /projects/{id}/cost-plan", Send: withPlan(nil)},
	{Name: "cost_plan.accept_suggestions", Undo: true, About: "Add the cost lines SiteWise suggests: one by its key, or all.",
		Fields: `key (one suggestion), or none for all`, Route: "POST /projects/{id}/cost-plan/suggestions/accept",
		Also: []string{"POST /projects/{id}/cost-plan/suggestions/{key}/accept"},
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			key := take(f, "key")
			s, err := withPlan(nil)(ctx, d, who, project, f)
			if key != "" {
				s.Route, s.Path = "POST /projects/{id}/cost-plan/suggestions/{key}/accept", map[string]string{"key": key}
			}
			return s, err
		}},
	{Name: "cost_plan.dismiss_suggestion", Undo: true, About: "Dismiss a suggested cost line, or bring a dismissed one back.",
		Fields: `key; restore (true brings it back)`, Route: "POST /projects/{id}/cost-plan/suggestions/{key}/dismiss",
		Also: []string{"DELETE /projects/{id}/cost-plan/suggestions/{key}/dismiss"},
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			key := take(f, "key")
			restore, _ := f["restore"].(bool)
			delete(f, "restore")
			s, err := withPlan(nil)(ctx, d, who, project, f)
			s.Path = map[string]string{"key": key}
			if restore {
				s.Route = "DELETE /projects/{id}/cost-plan/suggestions/{key}/dismiss"
			}
			return s, err
		}},
	{Name: "cost_plan.link_scope", Undo: true, About: "Link or unlink a package scope item and a cost line.",
		Fields: `the fields the Cost Plan screen sends`, Route: "PUT /projects/{id}/cost-plan/links", Send: withPlan(nil)},
	{Name: "cost_plan.apply_benchmark", Undo: true, About: "Set a line's budget from one of its benchmarks.",
		Fields: `line (id); the benchmark fields the screen sends`, Route: "POST /projects/{id}/cost-plan/items/{item}/benchmarks", Send: withPlan(nil)},
	{Name: "cost_plan.prepare", Undo: true, About: "Fill the cost plan with the lines SiteWise proposes from the packages and scope.",
		Fields: `(none)`, Route: "POST /projects/{id}/cost-plan/prepare"},

	// ---- Invoices
	{Name: "invoices.edit", About: "Correct an invoice's fields, or void, restore or mark it as replacing another; say a tax invoice is for a progress claim (settles), not for a claim (not_claim), or put it back for SiteWise's rule (unsettle); say a progress claim is its own tax invoice (fields tax_invoice yes or no).",
		Fields: `invoice (id from read invoices); fields (an object of field to value, null clears); action (void|restore|keep_both|replaces|settles|unsettle|not_claim); target (the other invoice for replaces; the progress claim's invoice id for settles)`,
		Route:  "PATCH /projects/{id}/invoices/{inv}", Send: renamePath("invoice", "inv")},
	{Name: "invoices.allocate", About: "Split an invoice across cost lines.",
		Fields: `invoice (id); shares (the screen's list: a cost line and an amount each)`, Figures: map[string]string{"amount": "money"},
		Route: "PUT /projects/{id}/invoices/{inv}/allocations", Send: renamePath("invoice", "inv")},
	{Name: "invoices.confirm_supplier", Click: true, About: "confirm who an invoice is from.",
		Fields: `invoice (id); fields (an object with the supplier fields as the Invoices screen sends them)`,
		Route:  "PATCH /projects/{id}/invoices/{inv}", Send: renamePath("invoice", "inv")},

	// ---- Delivery records
	{Name: "delivery.add", Undo: true, About: "Add a register row: an RFI (saved as Draft; nothing is sent), a notice of delay, an extension of time claim, a variation claim (what was claimed; it moves nothing in the Cost Plan), an instruction, a letter owed a response, a tender query (a tenderer's question on a package out to tender, typed in by the PM), a notice, a risk, an approval, a decision, an issue or an action. SiteWise numbers RFIs, notices of delay (NOD-1), EOT claims (EOT-1), letters (LTR-1), instructions (INS-1), variation claims (VC-1) and tender queries (TQ-1) and works out their due dates.",
		Fields: `like (another like this one: a row's id or number such as NOD-6; the new row takes its kind, title, who it is from and to and its words, never its dates or figures; any field given here replaces what is copied); kind (rfi|delay_notice|eot_claim|variation_claim|instruction|letter|tender_query|notice|risk|approval|decision|issue|action); for a tender query: package (required), question (the question as asked), firm (the firm that asked, by name; optional), raised_by (who asked in the PM's words when no firm is named, such as a phone call), asked_on (only a date the PM gave; today otherwise); it is answered to every tenderer through procurement.draft_addendum, never here; for a notice of delay, an EOT claim or a letter: direction (in when another party sent it to the PM, the default; out when the PM raises or lodges it with another party, such as a builder lodging an EOT claim with the principal), ref (the sender's own number), raised_by (who sent it; leave it out when the PM raised it), received_on (the date it was received, or lodged when raised; only a date the PM gave); a notice of delay also takes cause and delay_from (a date the PM gave) and holds no number of days: say them in the cause; an EOT claim takes cause, delay_from and delay_to (dates the PM gave), days_claimed (only a number the PM gave) and notice (its notice of delay, e.g. NOD-2); body (a letter's or an instruction's words), description (what a variation claim is for), claimed (a variation claim's amount in dollars; only an amount the PM gave), message (a message id from read messages it came on); owner_text on these is who must respond: left out when the PM answers a received one; the other party when the PM raised it; title (an RFI's subject); owner_text (who it is with; leave it out for an RFI to a package and SiteWise fills the appointed firm); package (a package id or title); system (a top-level system id, e.g. envelope); status; for an RFI: question (its wording; one RFI per firm the PM names, so "an RFI to Axis on the deep soil and the crossover" is one RFI holding both matters), ref (the sender's number), raised_by, raised_on (only a date the PM gave), to and cc (addresses the PM gave, or firms the PM named), subject; a request for information another party sent the PM ("council's RFI is in: register it") is an RFI too, with raised_by, ref and owner me; target_date (only a date the PM gave, one calc worked out, or the date the sender's own document asks for the response by, read this turn: a request council wants answered by 18 December is due 18 December; SiteWise works out an RFI's due date from raised_on); owner (me: the row is the PM's own to answer or do, as a reminder is, or a request another party sent the PM; never together with owner_text); document (a document id from documents the row came in as, on any kind; an RFI also takes message); drafted (only in a draft the PM asked for, on an RFI or a correspondence item: an object naming each field you filled with where it came from, as {"question": "council's email of 3 December, paragraph 2"}; every figure must still be one given or read)`,
		Figures: map[string]string{"target_date": "date", "forecast_date": "date", "actual_date": "date", "baseline_date": "date", "raised_on": "date",
			"received_on": "date", "delay_from": "date", "delay_to": "date", "assessed_on": "date", "asked_on": "date", "days_claimed": "number", "days_granted": "number", "claimed": "money"},
		Drafts: delivery.DraftFields, DraftsRead: true, RunDraftWhen: receivedTied,
		Route: "POST /projects/{id}/delivery", Send: sendRegisterAdd, Card: registerAddCard,
		Done: registerAdded},
	{Name: "delivery.edit", Undo: true, About: "Change a register row: close (settle), withdraw or reopen it, record an EOT claim's result (outcome granted|granted_in_part|rejected|more_information, days_granted, reasons; status assessed once decided), record a variation claim's result (outcome approved|rejected|more_information, approved, reasons; an amount above the project's approval limit waits for the principal and SiteWise says so), set who it is with, its due date or its system, edit an RFI's wording, dismiss possible answers; for a consent condition set its gate, who acts and whether evidence is needed, link a document as its evidence, or mark it not applicable.",
		Fields: `item (a row id from read delivery, a number such as RFI-004, EOT-2, NOD-1 or LTR-3, or a condition number such as condition 46); status (an RFI: draft|open|answered|closed|withdrawn; an EOT claim: open|assessed|closed|withdrawn; a variation claim (item VC-2): open|assessed|closed|withdrawn, with description, claimed and its result's approved (dollars; only an amount the PM gave); a letter: open|answered|closed|withdrawn; a notice, a notice of delay or an instruction: open|closed|withdrawn; a tender query (item TQ-3): open|withdrawn, and answered only when it is private; it also takes question, firm, raised_by, asked_on, private (true: the answer is commercially sensitive to the firm that asked and goes to that firm alone, never in an addendum) with private_reason (required with private, in the PM's words); an EOT claim or letter also takes direction (in|out), ref, raised_by, received_on, cause, delay_from, delay_to, days_claimed, notice, body, answer; an EOT claim's result: outcome, days_granted (only a number the PM gave), reasons (needed when fewer days than claimed, or rejected), assessed_on; a condition: open|evidence_filed|not_applicable, never satisfied, which is delivery.satisfy); title; owner_text; target_date; system; package; question; ref; raised_on; answer; documents (an RFI's attached documents: the whole list of document ids from documents, replacing what is attached); to, cc (who the RFI's sheet sends it to: a list of addresses the PM gave, or firms the PM named, which SiteWise turns into their recorded addresses; the whole list, replacing what is there); subject (the sheet's subject line); for a condition: gate (before_cc|before_work|during_works|before_occupation|before_subdivision|ongoing|throughout), discipline (who acts, a discipline id), evidence_needed (true|false), link_evidence (a document id from documents: its evidence); dismiss_readings (reading ids from read delivery); retired; drafted (only when the PM asked for a draft: an object naming each field you filled, with where it came from in a few words, as {"delay_from": "site diary, 14 November", "days_claimed": "Agent's estimate", "cause": "contract cl 34.3, p 41"}; a draft fills title, subject, question, cause, body, description, ref, raised_on, received_on, delay_from, delay_to, days_claimed and claimed, never a result, status, due date or who it is with); confirm_drafted (true, or the fields, to mark drafted fields as checked)`,
		Figures: map[string]string{"target_date": "date", "forecast_date": "date", "actual_date": "date", "baseline_date": "date", "raised_on": "date",
			"received_on": "date", "delay_from": "date", "delay_to": "date", "assessed_on": "date", "asked_on": "date", "days_claimed": "number", "days_granted": "number", "claimed": "money", "approved": "money"},
		Drafts: delivery.DraftFields,
		Route:  "PATCH /projects/{id}/delivery/{item}", Send: sendRegisterEdit,
		Done: func(f map[string]any) string { return "Changed the register row." }},
	{Name: "delivery.accept", Click: true, About: "accept a possible answer: you vouch that the document answers the RFI.",
		Fields: `item (the RFI's id or number); reading (the possible answer's id from read delivery)`, Route: "PATCH /projects/{id}/delivery/{item}",
		Send: sendRegisterAccept, Card: registerAcceptCard,
		Done: func(f map[string]any) string { return "Accepted the answer." }},
	{Name: "delivery.settings", Undo: true, About: "Set the project's terms: the RFI and letter response time in working days, the EOT claim response time in calendar days, the agreed completion date, the approval limit (an approved variation claim above it waits for the principal), and the parties a payment schedule names (the principal, its ABN and email, the principal's representative, its company number, and the approver's name). Each is optional; null puts it back to SiteWise's default (or unknown, or not entered).",
		Fields:  `any of: rfi_response_days (a whole number of working days, 1 to 60, as the PM said it); eot_response_days (calendar days, 1 to 120, as the PM said it); agreed_completion (only a date the PM gave); approval_limit (dollars, only an amount the PM gave); principal_name; principal_abn (as the PM typed it); principal_email; assessor_org (the principal's representative); assessor_company_no (its ACN or ABN, as the PM typed it); assessor_name (who approves payment schedules)`,
		Figures: map[string]string{"rfi_response_days": "number", "eot_response_days": "number", "agreed_completion": "date", "approval_limit": "money"},
		Route:   "PUT /projects/{id}/delivery/settings", Send: sendTerms,
		Done: termsDone},
	{Name: "delivery.verify", Click: true, About: "mark a delivery record as verified by you.",
		Fields: `item (id); version`, Route: "PATCH /projects/{id}/delivery/{item}",
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			return sent{Path: map[string]string{"item": take(f, "item")}, Body: map[string]any{"version": f["version"], "review_status": "verified"}}, nil
		}},
	{Name: "delivery.link", About: "Say one delivery record depends on another, or remove that.",
		Fields: `remove (true removes); the fields the screen sends`, Route: "POST /projects/{id}/delivery/dependencies",
		Also: []string{"DELETE /projects/{id}/delivery/dependencies"},
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			s := sent{Body: f}
			if remove, _ := f["remove"].(bool); remove {
				s.Route = "DELETE /projects/{id}/delivery/dependencies"
			}
			delete(f, "remove")
			return s, nil
		}},

	// ---- Reports
	{Name: "reports.create", About: "Create a report draft.",
		Fields: `kind; package_id (for a package's report)`, Route: "POST /projects/{id}/reports"},

	// ---- Documents
	{Name: "documents.correct_field", About: "Correct how a document is filed: its kind, discipline, title, number or revision.",
		Fields: `document (id from documents); field (kind|discipline|title|number|revision); value`,
		Route:  "PUT /documents/{id}/fields/{field}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			views, err := chatDocumentViews(ctx, d, who.OrgID, project)
			if err != nil {
				return sent{}, err
			}
			ids := make([]string, len(views))
			for i, v := range views {
				ids[i] = v.ID
			}
			id, err := byRef(ids, func(s string) string { return s }, fieldText(f, "document"), "document")
			if err != nil {
				return sent{}, err
			}
			return sent{Path: map[string]string{"id": id, "field": fieldText(f, "field")}, Body: map[string]any{"value": f["value"]}}, nil
		}},

	// ---- Specifications
	{Name: "specifications.edit", About: "A direct edit to the specification schedule.",
		Fields: `what (cells|types|applications|assertions|relationships|coverage); type, application (ids, when editing one); body (what the Specifications screen sends for that edit)`,
		Route:  "POST /projects/{id}/specifications/cells",
		Also: []string{"POST /projects/{id}/specifications/types", "PUT /projects/{id}/specifications/types/{type}", "POST /projects/{id}/specifications/types/{type}/link",
			"POST /projects/{id}/specifications/applications", "PUT /projects/{id}/specifications/applications/{application}",
			"POST /projects/{id}/specifications/assertions", "POST /projects/{id}/specifications/relationships", "POST /projects/{id}/specifications/coverage"},
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			typ, app := fieldText(f, "type"), fieldText(f, "application")
			s := sent{Body: f["body"]}
			switch what := fieldText(f, "what"); {
			case what == "cells" || what == "assertions" || what == "relationships" || what == "coverage":
				s.Route = "POST /projects/{id}/specifications/" + what
			case what == "types" && typ == "":
				s.Route = "POST /projects/{id}/specifications/types"
			case what == "types":
				s.Route, s.Path = "PUT /projects/{id}/specifications/types/{type}", map[string]string{"type": typ}
			case what == "link" && typ != "":
				s.Route, s.Path = "POST /projects/{id}/specifications/types/{type}/link", map[string]string{"type": typ}
			case what == "applications" && app == "":
				s.Route = "POST /projects/{id}/specifications/applications"
			case what == "applications":
				s.Route, s.Path = "PUT /projects/{id}/specifications/applications/{application}", map[string]string{"application": app}
			default:
				return sent{}, refuse("what", "what is cells, types, link, applications, assertions, relationships or coverage.")
			}
			return s, nil
		}},
	{Name: "specifications.adopt", Click: true, About: "adopt a specification type from a consultant's document into the schedule.",
		Fields: `type (id); body (what the screen sends)`, Route: "POST /projects/{id}/specifications/types/{type}/adopt",
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			return sent{Path: map[string]string{"type": fieldText(f, "type")}, Body: f["body"]}, nil
		}},
	{Name: "specifications.review", Click: true, About: "mark a specification value as reviewed by you.",
		Fields: `assertion (id); body (what the screen sends)`, Route: "POST /projects/{id}/specifications/assertions/{assertion}/review",
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			return sent{Path: map[string]string{"assertion": fieldText(f, "assertion")}, Body: f["body"]}, nil
		}},
	{Name: "specifications.issue", Click: true, About: "issue the specification: it is frozen and leaves the building.",
		Fields: `body (what the screen sends)`, Route: "POST /projects/{id}/specifications/issues",
		Send: func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
			return sent{Body: f["body"]}, nil
		}},
}

func renamePath(field, name string) sender {
	return func(_ context.Context, _ Deps, _ opActor, _ string, f map[string]any) (sent, error) {
		if err := need(f, field); err != nil {
			return sent{}, err
		}
		return sent{Path: map[string]string{name: take(f, field)}, Body: f}, nil
	}
}

// implicationSend fills the fingerprint the decision is pinned to, so a
// decision made on a stale reading is refused by the handler as it is for
// the screen.
func implicationSend(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	key := take(f, "key")
	items, err := d.Store.ReadProposals(ctx, who.OrgID, project)
	if err != nil {
		return sent{}, err
	}
	for _, it := range items {
		if it.Key == key {
			f["inputs_fingerprint"] = it.InputsFingerprint
			return sent{Path: map[string]string{"key": key}, Body: f}, nil
		}
	}
	return sent{}, refuse("key", "There is no implication with key %q. Use a key from read implications.", key)
}
