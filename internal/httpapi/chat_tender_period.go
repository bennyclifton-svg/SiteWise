package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/figures"
	"sitewise/internal/store"
)

// The tender period in chat: the sheet as a read, a
// decline and the closing and late switch before Release as operations with
// Undo, and Release opened filled in for the PM's press. A closing date in
// an operation must be in the PM's own words (the date figure check).

var tenderForwards = []forward{
	{Name: "procurement.decline_firm", Undo: true, About: "Mark an invited firm as declined to tender, with its reason; or take the mark off.",
		Fields: `package (id); firm (its name); reason (the firm's own words, optional); declined (false takes the mark off; default true)`,
		Route:  "PATCH /projects/{id}/procurement/packages/{pkg}/invitations/{firm}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			id, _, shown, err := firmOn(ctx, d, who, project, p.ID, fieldText(f, "firm"))
			if err != nil {
				return sent{}, err
			}
			declined := true
			if v, ok := f["declined"].(bool); ok {
				declined = v
			}
			body := map[string]any{"declined": declined}
			if declined {
				body["reason"] = fieldText(f, "reason")
			}
			f["_title"], f["firm"], f["_declined"] = p.Title, shown, declined
			return sent{Path: map[string]string{"pkg": p.ID, "firm": id}, Body: body}, nil
		},
		Done: func(f map[string]any) string {
			if d, _ := f["_declined"].(bool); !d {
				return fmt.Sprintf("%s is no longer marked declined on %s.", fieldText(f, "firm"), fieldText(f, "_title"))
			}
			return fmt.Sprintf("Marked %s declined on %s.", fieldText(f, "firm"), fieldText(f, "_title"))
		}},
	{Name: "procurement.start_tender", Undo: true, Hold: startTenderHold,
		About:  "Start a tender (it sends nothing): on a live package, on a catalogue discipline with no package yet, or on a package of the PM's own title. The PM then assembles it on its Tender page (procurement.set_tender) and presses Release. A package it makes has no id until it runs: operations after it in the same apply name that package by the discipline id or the title.",
		Fields: `package (id) for a live package; or discipline (an id such as trade.landscaping or consultant.architect: read procurement lists them); or title (the PM's own words) with kind (works or services; works when the PM did not say)`,
		Route:  "POST /projects/{id}/tenders",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			body, shown, err := startTenderBody(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_title"] = shown
			return sent{Body: body}, nil
		},
		Card: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
			_, shown, err := startTenderBody(ctx, d, who, project, f)
			if err != nil {
				return "", err
			}
			return "Start the tender for " + shown + ". It sends nothing.", nil
		},
		Done: func(f map[string]any) string {
			return "Started the tender for " + fieldText(f, "_title") + ". Nothing is sent: it is assembled on its Tender page, then the PM presses Release."
		}},
	{Name: "procurement.set_tender", Undo: true, About: "Before Release: assemble a package's tender: its closing date and time or none, the late switch, the questions close, the tender document (the package's RFP or RFT, or one of the project's documents) and the documents it sends.",
		Fields: `package (id); closes_on (YYYY-MM-DD as the PM said it, or null for no closing date); closes_time (HH:MM, 24-hour, Sydney; leave it out when the PM gave no time: 5:00 pm is the default); accept_late (true or false); ` +
			`questions_close (YYYY-MM-DD as the PM said it, or null for SiteWise's default, 7 working days before closing); ` +
			`tender_document (report for the package's RFP or RFT; for the PM's own document, its id from documents, or words of its name such as "request for tender" when one filed document holds them); ` +
			`documents (the whole list the tender sends, document ids from documents; [] for none), or add_documents and remove_documents (document ids) to change the list it has; ` +
			`add_kinds (filing kinds, as ["drawing", "report"]: every current filed document of those kinds is added, so "attach the drawings and reports" or "the tender set" needs no ids)`,
		Figures: map[string]string{"closes_on": "date", "closes_time": "time", "questions_close": "date"},
		Route:   "PATCH /projects/{id}/packages/{pkg}/tender",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			body := map[string]any{}
			if v, ok := f["closes_on"]; ok {
				on := strings.TrimSpace(fmt.Sprint(v))
				if v == nil || strings.EqualFold(on, "none") || on == "" {
					body["closes_on"] = nil
				} else {
					body["closes_on"] = on
					body["closes_time"] = fieldText(f, "closes_time")
				}
			}
			if v, ok := f["accept_late"].(bool); ok {
				body["accept_late"] = v
			}
			if v, ok := f["questions_close"]; ok {
				on := strings.TrimSpace(fmt.Sprint(v))
				if v == nil || on == "" || strings.EqualFold(on, "none") || strings.EqualFold(on, "default") {
					body["questions_close"] = nil
				} else {
					body["questions_close"] = on
				}
			}
			if err := tenderAssemblyFields(ctx, d, who, project, p.ID, f, body); err != nil {
				return sent{}, err
			}
			if len(body) == 0 {
				return sent{}, refuse("closes_on", "Name what to set: the closing (closes_on), the late switch (accept_late), questions_close, tender_document or the documents.")
			}
			f["_title"] = p.Title
			return sent{Path: map[string]string{"pkg": p.ID}, Body: body}, nil
		},
		// A document the tender names is checked when the card is prepared,
		// so a card whose press would be refused for it is never shown.
		Card: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
			body := map[string]any{}
			if err := tenderAssemblyFields(ctx, d, who, project, "", f, body); err != nil {
				return "", err
			}
			return setTenderWords(ctx, d, who, project, f, body), nil
		},
		Done: func(f map[string]any) string { return "Set the tender terms for " + fieldText(f, "_title") + "." }},
	{Name: "procurement.draft_addendum", Undo: true,
		About:   "While a package is out to tender: draft its addendum, or add to the draft already open: answers to questions, documents to issue, a new (later) closing. It stays a draft: the PM presses Issue in the Add addendum dialog, which chat may open.",
		Fields:  `package (id); answers (list of {query, question, answer}: query is the tender query it answers, as TQ-3, when there is one, and the issue then marks it answered; question is required for a query a firm asked on its link: reword it in neutral terms so no tenderer can tell who asked, never copying the firm's wording or naming a firm (for a query the PM typed in it may be left out); the answer as the PM gave it; a private query is never answered here); documents (list of document ids from documents); closes_on (YYYY-MM-DD as the PM said it, for a new closing); closes_time (HH:MM, 24-hour, Sydney; leave it out when the PM gave no time: the closing keeps its time of day)`,
		Figures: map[string]string{"closes_on": "date", "closes_time": "time"},
		Route:   "POST /projects/{id}/packages/{pkg}/tender/addenda",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			body := map[string]any{}
			if list, ok := f["answers"].([]any); ok && len(list) > 0 {
				answers := make([]map[string]string, 0, len(list))
				for _, v := range list {
					m, _ := v.(map[string]any)
					q, a := fieldText(m, "question"), fieldText(m, "answer")
					answer := map[string]string{}
					// An answer to a query on the register: the issue marks it
					// answered. Its question is the query's unless reworded.
					if ref := fieldText(m, "query"); ref != "" {
						it, err := registerItem(ctx, d, who, project, ref)
						if err != nil {
							return sent{}, err
						}
						if it.Kind != delivery.KindTenderQuery {
							return sent{}, refuse("answers", "%s is not a tender query.", ref)
						}
						answer["query_id"] = it.ID
						asked := delivery.TenderQuery(it.Content)
						// A firm's own words from its link are never copied into
						// a notice to all: the question is written afresh.
						if q == "" && asked.AskedVia == delivery.AskedViaLink {
							return sent{}, refuse("answers", "Give the question for %s in neutral words that do not show who asked; the firm's own wording is not copied into an addendum.", ref)
						}
						if q == "" {
							q = asked.Question
						}
					}
					if q == "" || a == "" {
						return sent{}, refuse("answers", "Give each answer its question and its answer.")
					}
					answer["question"], answer["answer"] = q, a
					answers = append(answers, answer)
				}
				body["answers"] = answers
			}
			if refs, ok := f["documents"].([]any); ok && len(refs) > 0 {
				views, err := chatDocumentViews(ctx, d, who.OrgID, project)
				if err != nil {
					return sent{}, err
				}
				ids := make([]string, 0, len(refs))
				for _, r := range refs {
					ref, _ := r.(string)
					v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, ref, "document")
					if err != nil {
						return sent{}, err
					}
					ids = append(ids, v.ID)
				}
				body["document_ids"] = ids
			}
			if on := fieldText(f, "closes_on"); on != "" {
				at := fieldText(f, "closes_time")
				if at == "" {
					// A new date with no time keeps the closing's time of
					// day, not SiteWise's 5:00 pm.
					s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
					if err != nil {
						return sent{}, err
					}
					if c := s.Tender.ClosesAt; c != nil {
						at = c.In(store.SydneyLocation()).Format("15:04")
					}
				}
				body["closes_on"], body["closes_time"] = on, at
			}
			if len(body) == 0 {
				return sent{}, refuse("answers", "Name an answer, a document or a new closing for the addendum.")
			}
			f["_title"] = p.Title
			return sent{Path: map[string]string{"pkg": p.ID}, Body: body}, nil
		},
		Done: func(f map[string]any) string {
			return "Drafted the addendum for " + fieldText(f, "_title") + ". It is not issued: press Issue in the Add addendum dialog."
		}},
	{Name: "procurement.acknowledge_addendum", Undo: true, About: "Mark whether a firm's tender acknowledges an issued addendum, or take the mark off (the PM's tick).",
		Fields: `package (id); firm (its name); addendum (its number, as 2); acknowledged (false: the tender does not acknowledge it; default true)`,
		Route:  "PUT /projects/{id}/submissions/{sub}/acknowledgements",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, err := pkgOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
			if err != nil {
				return sent{}, err
			}
			n := addendumNumber(f["addendum"])
			rep := ""
			for _, a := range s.Addenda {
				if a.Number == n {
					rep = a.ReportID
				}
			}
			if rep == "" {
				return sent{}, refuse("addendum", "Name an issued addendum of %s by its number.", s.PackageTitle)
			}
			name := strings.ToLower(fieldText(f, "firm"))
			var firm *store.Tenderer
			for i, t := range s.Tenderers {
				if strings.ToLower(t.FirmName) == name || t.FirmID == name {
					firm = &s.Tenderers[i]
				}
			}
			if firm == nil || firm.SubmissionID == "" {
				return sent{}, refuse("firm", "Name a firm on %s that has tendered.", s.PackageTitle)
			}
			acknowledged := true
			if v, ok := f["acknowledged"].(bool); ok {
				acknowledged = v
			}
			f["firm"], f["_n"], f["_ack"] = firm.FirmName, n, acknowledged
			return sent{Path: map[string]string{"sub": firm.SubmissionID}, Body: map[string]any{"addendum": rep, "acknowledged": acknowledged}}, nil
		},
		Done: func(f map[string]any) string {
			if a, _ := f["_ack"].(bool); !a {
				return fmt.Sprintf("Marked %s's tender as not acknowledging Addendum %v.", fieldText(f, "firm"), f["_n"])
			}
			return fmt.Sprintf("Marked %s's tender as acknowledging Addendum %v.", fieldText(f, "firm"), f["_n"])
		}},
}

// startTenderBody turns start_tender's fields into what New tender sends:
// exactly one of a live package, a catalogue discipline or a title, and the
// words that name it on the card.
func startTenderBody(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (map[string]any, string, error) {
	ref, discipline, title := fieldText(f, "package"), fieldText(f, "discipline"), fieldText(f, "title")
	named := 0
	for _, v := range []string{ref, discipline, title} {
		if v != "" {
			named++
		}
	}
	if named != 1 {
		return nil, "", refuse("package", "Name exactly one of package (a live package's id), discipline or title.")
	}
	switch {
	case ref != "":
		p, err := pkgOf(ctx, d, who, project, f)
		if err != nil {
			return nil, "", err
		}
		return map[string]any{"package_id": p.ID}, p.Title, nil
	case discipline != "":
		for _, o := range rowDisciplines(d) {
			if o.ID == discipline {
				return map[string]any{"discipline_id": o.ID}, o.Label, nil
			}
		}
		return nil, "", refuse("discipline", "%s is not a discipline in the catalogue; read procurement for the list, or give a title.", discipline)
	}
	kind := strings.ToLower(fieldText(f, "kind"))
	if kind == "" {
		kind = "works"
	}
	if kind != "works" && kind != "services" {
		return nil, "", refuse("kind", "A tender buys works or services.")
	}
	return map[string]any{"title": title, "kind": kind}, title, nil
}

// packageTitleFor names a package for a card: a live package by its title,
// or one a tender in the same batch will make, by its discipline's label.
// "" when neither is found, and the card keeps its own words.
func packageTitleFor(ctx context.Context, d Deps, who opActor, project, ref string) string {
	if p, err := pkgOf(ctx, d, who, project, map[string]any{"package": ref}); err == nil {
		return p.Title
	}
	for _, o := range rowDisciplines(d) {
		if o.ID == ref {
			return o.Label
		}
	}
	return ""
}

// setTenderWords say procurement.set_tender's fields as the PM would read
// them back. Played, the card printed the operation's description and its
// field names. body is what tenderAssemblyFields made of the document
// fields.
func setTenderWords(ctx context.Context, d Deps, who opActor, project string, f map[string]any, body map[string]any) string {
	var parts []string
	if v, ok := f["closes_on"]; ok {
		on := strings.TrimSpace(fmt.Sprint(v))
		if v == nil || on == "" || strings.EqualFold(on, "none") {
			parts = append(parts, "no closing date")
		} else {
			at := "5:00 pm"
			if t, err := time.Parse("15:04", fieldText(f, "closes_time")); err == nil {
				at = strings.ToLower(t.Format("3:04 PM"))
			}
			parts = append(parts, "closes "+longDate(on)+" at "+at)
		}
	}
	if v, ok := f["accept_late"].(bool); ok {
		parts = append(parts, map[bool]string{true: "late tenders accepted, marked late", false: "late tenders refused"}[v])
	}
	if v, ok := f["questions_close"]; ok {
		on := strings.TrimSpace(fmt.Sprint(v))
		if v == nil || on == "" || strings.EqualFold(on, "none") || strings.EqualFold(on, "default") {
			parts = append(parts, "questions close 7 working days before closing")
		} else {
			parts = append(parts, "questions close "+longDate(on))
		}
	}
	if r, ok := body["request"].(map[string]string); ok {
		if r["kind"] == "report" {
			parts = append(parts, "the tender document is its RFP or RFT, drafted from the profile")
		} else if views, err := chatDocumentViews(ctx, d, who.OrgID, project); err == nil {
			for _, v := range views {
				if v.ID == r["document_id"] {
					parts = append(parts, "the tender document is "+documentName(v))
				}
			}
		}
	}
	if kinds := kindList(f["add_kinds"]); len(kinds) > 0 {
		parts = append(parts, "attach every current "+andList(kinds))
	}
	if _, ok := f["documents"]; ok {
		parts = append(parts, countOf(len(refList(f["documents"])), "document")+" to send")
	}
	if n := len(refList(f["add_documents"])); n > 0 {
		parts = append(parts, "add "+countOf(n, "document"))
	}
	if n := len(refList(f["remove_documents"])); n > 0 {
		parts = append(parts, "take off "+countOf(n, "document"))
	}
	title := packageTitleFor(ctx, d, who, project, fieldText(f, "package"))
	if title == "" || len(parts) == 0 {
		return ""
	}
	line := strings.Join(parts, "; ")
	return "Set the " + title + " tender: " + line + "."
}

// andList joins words as a reader says them: "drawing and report".
func andList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// startTenderHold: a tender on a package that does not exist yet makes the
// package too, and packages carry no capture trigger, so Undo would take
// the tender away and leave the package. That one waits for the PM's click.
func startTenderHold(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
	f, err := forwardFields(raw)
	if err != nil {
		return "", err
	}
	// Fields it would refuse are refused now, not held for a click.
	if _, _, err := startTenderBody(ctx, d, who, project, f); err != nil {
		return "", err
	}
	if fieldText(f, "package") != "" {
		return "", nil
	}
	return "Starting this tender adds a package to Procurement, which Undo would leave behind, so it waits for your click.", nil
}

// tenderAssemblyFields reads set_tender's tender document and document list
// into the PATCH body. Each id is checked against the project's documents
// here (the route checks them again); when chat names only what to add or
// remove, the list is changed against the one the tender has. With no
// package it only checks the documents named, which is all a card can check
// of a tender whose package the same card makes.
func tenderAssemblyFields(ctx context.Context, d Deps, who opActor, project, pkg string, f map[string]any, body map[string]any) error {
	_, whole := f["documents"]
	adds, removes := refList(f["add_documents"]), refList(f["remove_documents"])
	kinds := kindList(f["add_kinds"])
	choice := fieldText(f, "tender_document")
	if !whole && len(adds) == 0 && len(removes) == 0 && len(kinds) == 0 && choice == "" {
		return nil
	}
	views, err := chatDocumentViews(ctx, d, who.OrgID, project)
	if err != nil {
		return err
	}
	// "The drawings and reports" is a set Go can list; the model need not
	// carry forty ids, or stop to ask which.
	for _, k := range kinds {
		ids := currentOfKind(views, k)
		if len(ids) == 0 {
			return refuse("add_kinds", "No current filed document is a %s. Kinds are as documents lists them: drawing, report, specification, schedule.", k)
		}
		adds = append(adds, ids...)
	}
	resolve := func(field string, refs []string) ([]string, error) {
		ids := make([]string, 0, len(refs))
		for _, ref := range refs {
			v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, ref, field)
			if err != nil {
				return nil, err
			}
			ids = append(ids, v.ID)
		}
		return ids, nil
	}
	switch {
	case strings.EqualFold(choice, "report"):
		body["request"] = map[string]string{"kind": "report"}
	case choice != "":
		id, err := tenderDocumentRef(views, choice)
		if err != nil {
			return err
		}
		body["request"] = map[string]string{"kind": "document", "document_id": id}
	}
	if whole {
		if len(adds) > 0 || len(removes) > 0 {
			return refuse("documents", "Give the whole list (documents), or what to add and remove, not both.")
		}
		if _, ok := f["documents"].([]any); !ok && f["documents"] != nil {
			return refuse("documents", "Give documents as a list of document ids ([] for none).")
		}
		ids, err := resolve("documents", refList(f["documents"]))
		if err != nil {
			return err
		}
		body["document_ids"] = ids
		return nil
	}
	if len(adds) == 0 && len(removes) == 0 {
		return nil
	}
	add, err := resolve("add_documents", adds)
	if err != nil {
		return err
	}
	drop, err := resolve("remove_documents", removes)
	if err != nil {
		return err
	}
	if pkg == "" {
		return nil // the card's check: the list is worked out when it runs
	}
	s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, pkg, time.Now())
	if err != nil {
		return err
	}
	list := []string{}
	for _, id := range append(append([]string{}, s.Particulars.DocumentIDs...), add...) {
		// The own tender document stays on the list unless it is removed.
		if !slices.Contains(drop, id) && !slices.Contains(list, id) {
			list = append(list, id)
		}
	}
	body["document_ids"] = list
	return nil
}

// tenderDocumentRef is the PM's own tender document: an id from documents,
// or words of its name ("request for tender") when exactly one current filed
// document holds them. Go finds it, so the model need not read the titles
// first, and a turn that read nothing from outside still applies at once.
func tenderDocumentRef(views []store.DocumentView, ref string) (string, error) {
	if v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, ref, "tender_document"); err == nil {
		return v.ID, nil
	}
	old := supersededBy(views)
	var found []string
	for _, v := range views {
		if _, gone := old[v.ID]; gone || v.Status != store.StatusFiled {
			continue
		}
		title := v.Filename
		for _, f := range v.Fields {
			if f.Field == "title" && strings.TrimSpace(f.Value) != "" {
				title = f.Value
			}
		}
		if hasWords(title+" "+v.Number, ref) {
			found = append(found, v.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", refuse("tender_document", "No filed document is named %q. For the RFP or RFT SiteWise drafts for the package, give report; for the PM's own filed document, find it with documents and give its id.", ref)
	}
	return "", refuse("tender_document", "%d filed documents are named %q. Find the one with documents and give its id.", len(found), ref)
}

// kindList reads filing kinds as chat sends them: a list, or "drawing,
// report" in one string.
func kindList(v any) []string {
	var out []string
	for _, r := range refList(v) {
		for _, k := range strings.Split(r, ",") {
			if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
				out = append(out, k)
			}
		}
	}
	return out
}

// currentOfKind are the filed documents of one kind, current revisions only.
func currentOfKind(views []store.DocumentView, kind string) []string {
	old := supersededBy(views)
	var ids []string
	for _, v := range views {
		if _, gone := old[v.ID]; gone || v.Status != store.StatusFiled {
			continue
		}
		for _, f := range v.Fields {
			if f.Field == "kind" && f.Value != "" && matches(f.Value, kind) {
				ids = append(ids, v.ID)
			}
		}
	}
	return ids
}

// refList reads a list of ids, or one id, as chat sends it.
func refList(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, r := range x {
			if s, ok := r.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		// Chat sometimes sends two ids as one string, "38c1f2a4,bf10583b".
		// Only ids are split: a title may hold a comma of its own.
		parts := []string{x}
		if ids := strings.Split(x, ","); !slices.ContainsFunc(ids, func(p string) bool { return !idLike.MatchString(strings.TrimSpace(p)) }) {
			parts = ids
		}
		var out []string
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

// idLike is a record's id or the short form chat reads from the outline.
var idLike = regexp.MustCompile(`^[0-9a-f]{6,8}(-[0-9a-f-]{4,28})?$`)

// addendumNumber reads an addendum named as 2, "2", "A2" or "Addendum 2".
func addendumNumber(v any) int {
	if n, ok := v.(float64); ok {
		return int(n)
	}
	s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "addendum"), "a"))
	n, _ := strconv.Atoi(s)
	return n
}

// readTenderSheet prints one package's Tender sheet for chat: the status,
// the closing, each firm with its status and contact, and the history. It
// names no figure: a tender's prices are read on the price table.
func readTenderSheet(ctx context.Context, d Deps, who opActor, project, ref string, r *reader) error {
	if strings.TrimSpace(ref) == "" {
		return refuse("part", "Name the package (part) whose tender to read.")
	}
	p, err := pkgOf(ctx, d, who, project, map[string]any{"package": ref})
	if err != nil {
		return err
	}
	s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return err
	}
	r.outside = "the tender sheet, which holds firms' names, a decline reason they gave and the questions they asked"
	r.line("Tender for %s%s: %s.", r.id(s.PackageID), s.PackageTitle, s.Tender.Words)
	switch {
	case s.Tender.ClosesAt != nil:
		r.line("Closes %s (Sydney time). Late tenders %s.", store.ClosingWords(*s.Tender.ClosesAt), map[bool]string{true: "are taken and marked late", false: "are refused"}[s.Tender.AcceptLate])
	case s.Tender.ReleasedAt != nil:
		r.line("No closing date is set, so nothing is late.")
	case s.Particulars.ProposedClosesOn != "":
		r.line("Not released. Release would fill in closing %s at %s.", s.Particulars.ProposedClosesOn, s.Particulars.ProposedClosesTime)
	default:
		r.line("Not released, and no closing date is set.")
	}
	if s.Tender.Held {
		r.line("Every tender's figures are held until closing: nobody sees or changes them before then.")
	}
	if s.Tender.Late > 0 {
		r.line("%s lodged late: taken, compared and marked late.", countOf(s.Tender.Late, "firm"))
	}
	if s.Particulars.IssueNumber > 0 {
		r.line("Issued: %s issue %d, %d documents on the transmittal.", s.Particulars.ReportTitle, s.Particulars.IssueNumber, len(s.Particulars.DocumentIDs))
	}
	if s.Particulars.QuestionsClose != "" {
		r.line("Questions close %s%s.", s.Particulars.QuestionsClose, map[bool]string{true: " (SiteWise's default, 7 working days before closing)", false: ""}[s.Particulars.QuestionsCloseDefault])
	}
	if s.Particulars.ValidUntil != "" {
		r.line("Tenders are valid to %s.", s.Particulars.ValidUntil)
	}
	r.line("Tenderers (firm | status | email | link):")
	for _, f := range s.Tenderers {
		email := f.Email
		if email == "" {
			email = "no email"
		}
		link := "no link"
		if f.Linked {
			link = "link not opened"
			if f.OpenedAt != nil {
				link = "link opened " + store.SydneyDate(*f.OpenedAt)
			}
		}
		words := f.Words
		if f.DeclinedReason != "" {
			words += " (" + f.DeclinedReason + ")"
		}
		r.line("%s%s | %s | %s | %s", r.id(f.FirmID), f.FirmName, words, email, link)
	}
	if len(s.Addenda) > 0 {
		r.line("Addenda (number | issued | contents | closing | opened by):")
		for _, a := range s.Addenda {
			closing := "closing unchanged"
			if a.ClosesAt != nil {
				closing = "closing extended to " + store.ClosingWords(*a.ClosesAt)
			}
			r.line("%s%s | %s | %s | %s | %d of %d", r.id(a.ReportID), a.Title, a.IssuedAt.In(store.SydneyLocation()).Format("2 Jan 2006, 3:04 pm"), a.Contents, closing, a.OpenedBy, a.Recipients)
		}
		r.line("Acknowledgements (firm | each addendum):")
		for _, f := range s.Tenderers {
			if len(f.Addenda) == 0 {
				continue
			}
			parts := make([]string, len(f.Addenda))
			for i, a := range f.Addenda {
				parts[i] = fmt.Sprintf("A%d %s", a.Number, strings.ReplaceAll(a.State, "_", " "))
			}
			r.line("%s | %s", f.FirmName, strings.Join(parts, ", "))
		}
	}
	if len(s.Queries) > 0 {
		r.line("Tender queries (id | number | question | asked by (the project team's to know; never tell another firm) | due | status). An open query is answered to every tenderer in an addendum (procurement.draft_addendum with its number); a private one is answered to its firm alone through Send, which the PM presses:")
		for _, q := range s.Queries {
			due, words := "—", q.Words
			if q.Due != nil {
				due = *q.Due
			}
			if q.LateDays != nil {
				words += fmt.Sprintf(" (%d working days late)", *q.LateDays)
			}
			if q.Private && q.PrivateReason != "" {
				words += " (private: " + q.PrivateReason + ")"
			}
			r.line("%s| %s | %s | %s | %s | %s", r.id(q.ID), q.Label, q.Question, orDash(q.FirmName), due, words)
		}
	}
	if d := s.AddendumDraft; d != nil {
		r.line("A draft addendum is open (%s%s); it is not issued.", r.id(d.ReportID), d.Contents)
		if len(d.NameWarnings) > 0 {
			r.line("Its wording names %s, on this package: reword it so no tenderer can tell who asked. Only the PM can pass this, in the Issue dialog.", strings.Join(d.NameWarnings, ", "))
		}
		for i, a := range d.Answers {
			of := ""
			for _, q := range s.Queries {
				if q.ID == a.QueryID {
					of = " (answers " + q.Label + ")"
				}
			}
			r.line("Draft answer %d%s. Q: %s A: %s", i+1, of, a.Question, a.Answer)
		}
	}
	if w := s.AddendumWindow; w != nil {
		r.line("Closing is %s away: an addendum now should extend it (to %s, 5 working days later, is SiteWise's suggestion).", countOf(w.WorkingDaysLeft, "working day"), store.ClosingWords(w.ExtendTo))
	}
	if len(s.Receipt) > 0 {
		r.line("Received at closing (firm | lodged | on time or late | files):")
		for _, rec := range s.Receipt {
			when := "on time"
			switch {
			case rec.Late:
				when = "late"
			case !rec.ByLink:
				when = "filed by the project team"
			}
			names := make([]string, len(rec.Files))
			for i, f := range rec.Files {
				names[i] = f.Filename
			}
			r.line("%s | %s | %s | %s", rec.FirmName, rec.LodgedAt.In(store.SydneyLocation()).Format("2 Jan 2006, 3:04 pm"), when, strings.Join(names, ", "))
		}
	}
	if len(s.Clarifications) > 0 {
		r.line("Clarifications sent (to one firm each, about its own tender):")
		for _, l := range s.Clarifications {
			r.line("%s | %s | %s", l.SentAt.In(store.SydneyLocation()).Format("2 Jan 2006, 3:04 pm"), l.FirmName, store.TransmittalNumber(l.Number))
		}
	}
	if co := s.CloseOut; co != nil {
		if co.Awarded {
			r.line("Close-out letters (the award letter first; the PM presses Send in the Close-out letters dialog, which chat may open):")
			for _, l := range co.Letters {
				state := "not sent"
				if l.Other {
					state = l.Words
				} else if l.Sent != nil {
					state = "sent " + l.Sent.SentAt.In(store.SydneyLocation()).Format("2 Jan 2006, 3:04 pm") + ", " + store.TransmittalNumber(l.Sent.Number)
				}
				r.line("%s | %s | %s", map[string]string{store.LetterAward: "award letter", store.LetterUnsuccessful: "unsuccessful notice"}[l.Kind], l.FirmName, state)
			}
			if len(co.NoLetter) > 0 {
				r.line("No letter (did not tender, declined or withdrew): %s.", strings.Join(co.NoLetter, ", "))
			}
		}
		for _, l := range co.Earlier {
			r.line("Sent under an award since undone, and it stays sent: %s to %s, %s.", map[string]string{store.LetterAward: "award letter", store.LetterUnsuccessful: "unsuccessful notice"}[l.Kind], l.FirmName, store.TransmittalNumber(l.Number))
		}
	}
	if !s.Release.Ready && s.Tender.ReleasedAt == nil {
		r.line("Release cannot go yet: %s", strings.Join(s.Release.Blockers, " "))
	}
	return nil
}

// timeGiven reports whether a clock time (HH:MM) is the PM's: 17:00 is
// SiteWise's own default closing time; any other must have its hour in the
// PM's words or a tool result, as 24-hour or 12-hour ("2 pm" gives 14:00),
// and its minutes too unless they are 00.
func timeGiven(b *figures.Book, value string) bool {
	if value == store.DefaultClosingTime {
		return true
	}
	t, err := time.Parse("15:04", value)
	if err != nil {
		return false // not a time: the route refuses it
	}
	h, m := t.Hour(), t.Minute()
	hour := b.HasNumber(strconv.Itoa(h)) || h > 12 && b.HasNumber(strconv.Itoa(h-12)) || h == 12 && b.HasNumber("12")
	return hour && (m == 0 || b.HasNumber(strconv.Itoa(m)))
}
