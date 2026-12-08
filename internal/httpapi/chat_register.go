package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// The register from chat. The read prints Go's figures: numbers, due dates, days late
// and who holds a row. The operations run the register's own routes.

var kindWords = map[string]string{"rfi": "RFI", "eot_claim": "EOT claim", "delay_notice": "Notice of delay", "letter": "Letter", "instruction": "Instruction", "variation_claim": "Variation claim", "tender_query": "Tender query", "notice": "Notice", "condition": "Condition", "action": "Action", "risk": "Risk", "issue": "Issue", "decision": "Decision", "approval": "Approval", "milestone": "Hold point"}

// completionLine is the agreed completion date and the days granted, in
// SiteWise's words; unknown is said plainly.
func completionLine(c store.Completion) string {
	days := fmt.Sprintf("%d day%s granted on %d EOT claim%s", c.DaysGranted, plural(c.DaysGranted), c.Claims, plural(c.Claims))
	if c.Agreed == nil {
		return "No agreed completion date is recorded, so nothing has moved; " + days + "."
	}
	return fmt.Sprintf("Agreed completion %s; %s; completion after EOTs %s (calendar days, computed by SiteWise).", *c.Agreed, days, *c.Adjusted)
}

// resultWords is an EOT claim's standing result, after its status.
func resultWords(d delivery.EOTClaimDetails) string {
	claimed := "?"
	if d.DaysClaimed != nil {
		claimed = strconv.Itoa(*d.DaysClaimed)
	}
	r := d.Result
	switch {
	case r == nil:
		return fmt.Sprintf(" (%s days claimed)", claimed)
	case r.Outcome == delivery.OutcomeRejected:
		return fmt.Sprintf(": rejected (%s days claimed)", claimed)
	case r.Outcome == delivery.OutcomeMoreInfo:
		return fmt.Sprintf(": more information asked for (%s days claimed)", claimed)
	case r.DaysGranted != nil:
		return fmt.Sprintf(": %d of %s days granted", *r.DaysGranted, claimed)
	}
	return ""
}

// rfiNumber is "RFI-007".
func rfiNumber(n *int) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("RFI-%03d", *n)
}

// readRegister renders the register for chat. part narrows it: a kind
// ("rfi"), a top-level system id ("envelope"), or "overdue".
func readRegister(ctx context.Context, d Deps, who opActor, project, part string, r *reader) error {
	q := store.RegisterQuery{}
	overdue, gate := false, ""
	switch {
	case part == "":
	case part == "overdue":
		overdue = true
	case delivery.GateWords[part] != "":
		// A gate: the conditions met before it.
		q.Kind, gate = "condition", part
	case len(delivery.Statuses(part)) > 0:
		q.Kind = part
	default:
		q.System = part
	}
	view, err := d.Store.ReadRegister(ctx, who.OrgID, project, q, todaySydney())
	if err != nil {
		if errors.Is(err, store.ErrInvalidDelivery) {
			return refuse("part", "part is a kind (rfi, condition, notice, risk…), a gate (before_cc, before_occupation…), a top-level system id, or overdue.")
		}
		return err
	}
	labels := map[string]string{}
	for _, s := range view.Systems {
		labels[s.ID] = s.Label
	}
	typical := ""
	if view.ResponseTypical {
		typical = " (typical; the PM has not set the project's own)"
	}
	cal := "the Program's calendar"
	if view.Calendar == "weekdays" {
		cal = "Monday to Friday (no Program)"
	}
	r.line("The register: what is owed on the project, from SiteWise's records. Today is %s. RFI response time %d working days%s, on %s. Numbers, due dates, days late and With are computed by SiteWise; With is who holds the row now (You when an RFI is answered).", view.Today, view.ResponseDays, typical, cal)
	eotTypical := ""
	if view.EOTTypical {
		eotTypical = " (SiteWise's default, not the contract's; the PM has not set the project's own)"
	}
	r.line("EOT claim response time %d calendar days%s; a letter takes the RFI response time.", view.EOTDays, eotTypical)
	r.line("%s", completionLine(view.Completion))
	consentHeader(view, r)
	if len(view.Kinds) == 0 {
		r.line("Nothing is recorded as owed yet.")
		return nil
	}
	var kinds []string
	for _, k := range view.Kinds {
		kinds = append(kinds, fmt.Sprintf("%s %d (%d open)", strings.ToLower(kindWords[k.Kind]), k.Rows, k.Open))
	}
	r.line("Kinds with rows: %s.", strings.Join(kinds, ", "))
	r.line("Columns: id | kind | No. | item | with | due | late | status | system | possible answers (reading id: document)")
	shown := 0
	for _, it := range view.Items {
		late := 0
		if it.LateDays != nil {
			late = *it.LateDays
		}
		if overdue && !reports.Overdue(reports.AttentionRecord{Kind: it.Kind, Status: it.Status, LateDays: late}) {
			continue
		}
		if gate != "" && delivery.Condition(it.Content).Stage != gate {
			continue
		}
		shown++
		due := "—"
		if it.TargetDate != nil {
			due = *it.TargetDate
		}
		lateText := "—"
		if late > 0 {
			unit := "working days"
			if it.Kind == delivery.KindEOTClaim {
				unit = "days"
			}
			lateText = fmt.Sprintf("%d %s late", late, unit)
		}
		var answers []string
		for _, rd := range it.Readings {
			answers = append(answers, shortID(rd.ID)+": "+rd.Document)
			r.outside = "the titles of filed documents offered as possible answers"
		}
		number, status := rfiNumber(it.Number), strings.ReplaceAll(it.Status, "_", " ")
		if it.Number != nil {
			number = delivery.Label(it.Kind, *it.Number)
		}
		if it.Kind == delivery.KindEOTClaim {
			status += resultWords(delivery.EOT(it.Content))
		}
		if delivery.Raised(it.Content) {
			status += ", raised by you"
		}
		if it.Kind == delivery.KindTenderQuery {
			// Asked by a tenderer, in its words.
			r.outside = "tenderers' questions"
			status = strings.ToLower(it.StatusWords)
		}
		if it.Kind == "condition" {
			// The printed heading is the council's words.
			r.outside = "consent conditions' printed headings"
			number, due, status = conditionColumns(it)
		}
		r.line("  %s| %s | %s | %s | %s | %s | %s | %s | %s | %s", r.id(it.ID), kindWords[it.Kind], orDash(number), it.Title, orDash(it.With), due, lateText,
			status, orDash(labels[it.SystemID]), orDash(strings.Join(answers, "; ")))
	}
	if shown == 0 {
		r.line("No row matches.")
	}
	if a := view.AlsoOpen; a != nil {
		line := fmt.Sprintf("Also open on %s: %d specification rows with an unknown inclusion or undecided selection; %d tender exclusions on trade packages that build it", a.Label, a.SpecUnknowns, a.Exclusions)
		if a.MainWorksExclusions > 0 {
			line += fmt.Sprintf("; Main Works lists %d exclusions, not sorted by system", a.MainWorksExclusions)
		}
		r.line("%s.", line)
	}
	return nil
}

// Named filters on the register table. Overdue is reports.RFIOverdue, the
// same definition the attention list uses.
func registerFilter(keep func(it delivery.Item, who opActor) bool) func(context.Context, Deps, opActor, string) ([]string, error) {
	return func(ctx context.Context, d Deps, who opActor, project string) ([]string, error) {
		items, err := d.Store.ReadDelivery(ctx, who.OrgID, project)
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, it := range items {
			if keep(it, who) {
				ids = append(ids, it.ID)
			}
		}
		return ids, nil
	}
}

func registerOverdue(it delivery.Item, _ opActor) bool {
	return reports.Overdue(attentionRecord(it, ""))
}

// registerWithMe is what is the PM's move: answered RFIs, and the drafts
// the PM raised.
func registerWithMe(it delivery.Item, who opActor) bool {
	if it.Kind != "rfi" {
		return false
	}
	if it.Status == "answered" {
		return true
	}
	var p struct {
		Actor string `json:"actor"`
	}
	_ = json.Unmarshal(it.Provenance, &p)
	return it.Status == "draft" && p.Actor == who.UserID
}

func registerToCheck(it delivery.Item, _ opActor) bool { return delivery.ToCheck(it) }

// conditionOpenBefore is the named filter for one gate, by the shared rule.
func conditionOpenBefore(gate string) func(delivery.Item, opActor) bool {
	return func(it delivery.Item, _ opActor) bool {
		return reports.ConditionOpenBefore(attentionRecord(it, ""), gate)
	}
}

// conditionNoOne is an open consent condition no one acts on: no party and
// no package.
func conditionNoOne(it delivery.Item, _ opActor) bool {
	return it.Kind == "condition" && delivery.Open(it.Kind, it.Status) && strings.TrimSpace(it.OwnerText) == "" && it.PackageID == ""
}

// rfiRef is "RFI-007", "RFI 7" or "rfi#7"; numberRef is any numbered
// kind's reference ("EOT-4", "NOD 2", "LTR#1").
var (
	rfiRef    = regexp.MustCompile(`(?i)^\s*RFI[\s\-#]*0*(\d+)\s*$`)
	numberRef = regexp.MustCompile(`(?i)^\s*(RFI|NOD|EOT|LTR|TQ|INS|VC)[\s\-#]*0*(\d+)\s*$`)
)

// refKinds maps a reference's prefix to its kind.
var refKinds = map[string]string{"RFI": "rfi", "NOD": delivery.KindDelayNotice, "EOT": delivery.KindEOTClaim, "LTR": delivery.KindLetter, "TQ": delivery.KindTenderQuery, "INS": delivery.KindInstruction, "VC": delivery.KindVariationClaim}

// registerItem finds one live row by its id, its short id or its number in
// its own kind's run (RFI-007, EOT-4): each kind numbers from 1, so the
// prefix decides.
func registerItem(ctx context.Context, d Deps, who opActor, project, ref string) (delivery.Item, error) {
	items, err := d.Store.ReadDelivery(ctx, who.OrgID, project)
	if err != nil {
		return delivery.Item{}, err
	}
	if m := numberRef.FindStringSubmatch(ref); m != nil {
		kind := refKinds[strings.ToUpper(m[1])]
		n, _ := strconv.Atoi(m[2])
		for _, it := range items {
			if it.Kind == kind && it.Number != nil && *it.Number == n {
				return it, nil
			}
		}
		return delivery.Item{}, refuse("item", "There is no %s on the register.", delivery.Label(kind, n))
	}
	return byRef(items, func(it delivery.Item) string { return it.ID }, ref, "register row")
}

// rfiFields are the RFI's own words, given as their own fields so a date
// in raised_on is checked like any other figure.
var rfiFields = []string{"question", "ref", "raised_by", "raised_on", "answer", "to", "cc", "subject"}

// rfiAddressing resolves an RFI's to and cc (a list, or comma-separated
// text, of addresses or firm names) through Send's resolver, so they are
// saved as lists of addresses the send route accepts.
func rfiAddressing(ctx context.Context, d Deps, who opActor, f map[string]any) error {
	for _, key := range []string{"to", "cc"} {
		v, ok := f[key]
		if !ok {
			continue
		}
		parts, bad := addressParts(v)
		if bad != "" {
			return refuse(key, "%s", bad)
		}
		list := []any{}
		for _, p := range parts {
			resolved, bad := resolveAddresses(ctx, d, who, p)
			if bad != "" {
				return refuse(key, "%s", bad)
			}
			for _, a := range resolved {
				list = append(list, a)
			}
		}
		f[key] = list
	}
	return nil
}

// liftRFIFields moves the RFI's own fields into details, over what the row
// has now. A raised date hidden inside details is refused: it must be its
// own field so chat's figure check sees it.
func liftRFIFields(f map[string]any, current json.RawMessage) error {
	details := map[string]any{}
	if len(current) > 0 {
		_ = json.Unmarshal(current, &details)
	}
	if given, ok := f["details"].(map[string]any); ok {
		if _, hidden := given["raised_on"]; hidden {
			return refuse("details", "Give raised_on as its own field, not inside details.")
		}
		for k, v := range given {
			details[k] = v
		}
	}
	lifted := false
	for _, k := range rfiFields {
		if v, ok := f[k]; ok {
			details[k] = v
			delete(f, k)
			lifted = true
		}
	}
	if lifted || f["details"] != nil {
		f["details"] = details
	}
	return nil
}

// sendRegisterAdd is delivery.add's body: the package named by id or
// title, the RFI's fields in details.
func sendRegisterAdd(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	// Judged on the call as it was sent, before its fields are renamed.
	tied := receivedTied(f)
	if err := ownRow(who, f); err != nil {
		return sent{}, err
	}
	if ref := fieldText(f, "package"); ref != "" {
		p, err := pkgOf(ctx, d, who, project, f)
		if err != nil {
			return sent{}, err
		}
		f["package_id"] = p.ID
		delete(f, "package")
	}
	if sys, ok := f["system"]; ok {
		f["system_id"] = sys
		delete(f, "system")
	}
	if err := likeItem(ctx, d, who, project, f); err != nil {
		return sent{}, err
	}
	kind := fieldText(f, "kind")
	marks, err := addDraft(ctx, d, who, project, kind, f, tied)
	if err != nil {
		return sent{}, err
	}
	if kind == "rfi" {
		// Played, chat named the firm an RFI goes to as firm as well as to.
		// For an RFI that is who it goes to: it fills to when to is empty
		// and is otherwise the same firm said twice.
		if firm := fieldText(f, "firm"); firm != "" {
			if _, ok := f["to"]; !ok {
				f["to"] = []any{firm}
			}
			delete(f, "firm")
		}
		if err := rfiAddressing(ctx, d, who, f); err != nil {
			return sent{}, err
		}
		if err := liftRFIFields(f, nil); err != nil {
			return sent{}, err
		}
	} else if claimKind(kind) {
		if err := liftClaimFields(ctx, d, who, project, kind, f, nil); err != nil {
			return sent{}, err
		}
		// A claim or notice the PM dictates has a cause, not a title:
		// "five days of wet weather". The row is named by it.
		if fieldText(f, "title") == "" {
			details, _ := f["details"].(map[string]any)
			for _, k := range []string{"cause", "description", "body"} {
				if t := strings.TrimSpace(fieldText(details, k)); t != "" {
					f["title"] = clipWords(t, 120)
					break
				}
			}
		}
	} else if kind == delivery.KindTenderQuery {
		pkg, _ := f["package_id"].(string)
		if pkg == "" {
			return sent{}, refuse("package", "Name the package the query is about.")
		}
		if err := liftQueryFields(ctx, d, who, project, pkg, f, nil); err != nil {
			return sent{}, err
		}
		if fieldText(f, "title") == "" {
			details, _ := f["details"].(map[string]any)
			f["title"] = delivery.QueryTitle(fieldText(details, "question"))
		}
	} else if _, ok := f["raised_on"]; ok {
		return sent{}, refuse("raised_on", "Only an RFI has a raised date.")
	}
	if len(marks) > 0 {
		details, _ := f["details"].(map[string]any)
		if details == nil {
			details = map[string]any{}
		}
		details["drafted"] = marks
		f["details"] = details
	}
	if err := registerBodyFits(f); err != nil {
		return sent{}, err
	}
	return sent{Body: f}, nil
}

// receivedFields are the fields, beside a draft's own, that an item
// received takes when a run registers it at once: what it is, what it came
// on, who sent it and the sender's own date. Who it goes to, a package and
// a status are not among them. The sender's due date (target_date) and the
// PM's own row (owner) are marked drafted with their source, as the draft
// fields are (delivery.RunMarkFields, addDraft).
var receivedFields = []string{"kind", "direction", "message", "document", "owner", "target_date", "system", "raised_by", "notice", "drafted"}

// receivedTied reports a delivery.add for an item another party sent,
// tied to the message or document it came on: the one new row a work run
// records at once, every word of it orange with its source
// (docs/plans/2026-12-08-work-runs.md, section 8). An item the project
// raises, or one tied to nothing, waits for the PM's click as before.
func receivedTied(f map[string]any) bool {
	kind := fieldText(f, "kind")
	if kind != "rfi" && !claimKind(kind) {
		return false
	}
	if fieldText(f, "message") == "" && fieldText(f, "document") == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(fieldText(f, "direction"))) {
	case "", "in", "received", "receive":
	default:
		return false
	}
	// An RFI with no sender is one the PM is raising.
	if kind == "rfi" && strings.TrimSpace(fieldText(f, "raised_by")) == "" {
		return false
	}
	for k := range f {
		if !slices.Contains(receivedFields, k) && !slices.Contains(delivery.DraftFields, k) {
			return false
		}
	}
	return true
}

// addDraft reads what a new row came on and its drafted marks, before the
// fields are lifted into details. The message and the document are checked
// against the project, so a row is never tied to something that is not
// there. In a work run, the draft fields of an item received and tied
// (receivedTied, judged by the caller) that the call left unnamed are
// marked from what it came on: nothing a run registers at once is unmarked.
func addDraft(ctx context.Context, d Deps, who opActor, project, kind string, f map[string]any, tied bool) (delivery.Drafted, error) {
	raw, marked := f["drafted"]
	delete(f, "drafted")
	drafts := kind == "rfi" || claimKind(kind)
	from := ""
	if ref := fieldText(f, "message"); ref != "" && drafts {
		m, err := messageRef(ctx, d, who, project, ref)
		if err != nil {
			return nil, err
		}
		from = "the message " + strconv.Quote(clipWords(m.Subject, 80)) + " from " + clipWords(orWord(m.SenderName, m.Sender), 80)
		if kind == "rfi" {
			// An RFI's fields are lifted by name; its message rides in details.
			delete(f, "message")
			details, _ := f["details"].(map[string]any)
			if details == nil {
				details = map[string]any{}
			}
			details["message_id"] = m.ID
			f["details"] = details
		} else {
			f["message"] = m.ID
		}
	}
	if ref := fieldText(f, "document"); ref != "" {
		v, name, err := projectDocument(ctx, d, who, project, ref)
		if err != nil {
			return nil, err
		}
		if from == "" {
			from = "the document " + strconv.Quote(clipWords(name, 120))
		}
		f["source_refs"] = []map[string]string{{"document_id": v.ID}}
		delete(f, "document")
	}
	if marked && raw != nil && !drafts {
		return nil, refuse("drafted", "Only an RFI or a correspondence item is drafted.")
	}
	if !drafts {
		return nil, nil
	}
	marks := delivery.Drafted{}
	if m, ok := raw.(map[string]any); ok {
		if c, in := store.ChangeOf(ctx); in && c.Via != "chat" {
			return nil, refuse("drafted", "Only a draft chat writes is marked drafted.")
		}
		for k, v := range m {
			source, _ := v.(string)
			if _, set := f[k]; !set || !slices.Contains(delivery.DraftFields, k) {
				return nil, refuse("drafted", "drafted names %s, which this row does not fill.", k)
			}
			if strings.TrimSpace(source) == "" || len(source) > delivery.MaxSource {
				return nil, refuse("drafted", "Say where %s came from in a few words: what you read and where.", k)
			}
			marks[k] = source
		}
	} else if marked && raw != nil {
		return nil, refuse("drafted", "drafted names each field you filled, with where it came from: {\"question\": \"council's email of 3 December, paragraph 2\"}.")
	}
	if tied && workRunOf(ctx) != "" && from != "" {
		for _, k := range delivery.DraftFields {
			if _, set := f[k]; set && marks[k] == "" {
				marks[k] = "From " + from
			}
		}
		// In a run, the sender's own date is drafted too, with its source,
		// and so is the row made the PM's own (ownRow has run): orange until
		// the PM edits or confirms them.
		if v, set := f["target_date"]; set && v != nil && fieldText(f, "target_date") != "" {
			marks["target_date"] = "From " + from
		}
		if fieldText(f, "owner_user_id") != "" {
			marks["owner"] = "SiteWise's reading of " + from
		}
	}
	return marks, nil
}

// registerBodyFits refuses, by name, a field the register's route has no
// place for. The route refused it only as "invalid body", and only when the
// card was pressed.
func registerBodyFits(body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return refuse("", "The fields are not in the shape a register row takes.")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var into store.DeliveryInput
	if err := dec.Decode(&into); err != nil {
		if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			name = strings.Trim(name, `"`)
			if name == "documents" {
				return refuse(name, "A new register row takes no documents: leave them out. An RFI's documents are attached once it is added (delivery.edit with documents); documents in reply go with a response or a message.")
			}
			return refuse(name, "A register row has no field %s: leave it out.", name)
		}
		return refuse("", "The fields are not in the shape a register row takes.")
	}
	return nil
}

// ownerOrWith refuses a row said to be both the PM's own and with someone
// else: the card said "yours" and the register showed the firm.
const ownerOrWith = "A row is the PM's own (owner me) or with someone else (owner_text), not both. An RFI raised to a firm takes owner_text, or its package, alone."

// ownRow makes a row the signed-in PM's own when chat says owner "me" ("remind
// me in five days"): the id is the session's, never the model's.
func ownRow(who opActor, f map[string]any) error {
	owner, ok := f["owner"]
	if !ok {
		return nil
	}
	delete(f, "owner")
	if s, _ := owner.(string); !strings.EqualFold(strings.TrimSpace(s), "me") {
		return refuse("owner", "owner is me, for the PM's own row; for anyone else use owner_text.")
	}
	if fieldText(f, "owner_text") != "" {
		return refuse("owner", "%s", ownerOrWith)
	}
	f["owner_user_id"] = who.UserID
	return nil
}

// registerAddCard is a waiting register row in a line ("Add an action:
// "Chase Axis on RFI-003", yours, due 2026-12-07."), as a plan's step shows it.
func registerAddCard(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
	// The row is built as the press will build it, on a copy, so a card
	// whose press would be refused is never shown. A notice or a row to
	// copy may be one an earlier step adds, so those two are left to the
	// press.
	if _, err := sendRegisterAdd(ctx, d, who, project, maps.Clone(f)); err != nil {
		var e *opError
		if !errors.As(err, &e) || e.Field != "notice" && e.Field != "like" {
			return "", err
		}
	}
	return registerAddLine(f)
}

// registerAddLine is the card's line for a row to add.
func registerAddLine(f map[string]any) (string, error) {
	kind := strings.ReplaceAll(fieldText(f, "kind"), "_", " ")
	if kind == "" {
		return "", nil
	}
	a := "a "
	switch {
	case kind == "rfi":
		kind, a = "RFI", "an "
	case strings.ContainsAny(kind[:1], "aeiou"):
		a = "an "
	}
	line := "Add " + a + kind
	// A notice or claim the PM dictated has a cause, not a title; the row
	// will be named by it (sendRegisterAdd), so the card says it.
	t := fieldText(f, "title")
	for _, k := range []string{"cause", "description", "body"} {
		if t == "" {
			t = clipWords(strings.TrimSpace(fieldText(f, k)), 120)
		}
	}
	if t != "" {
		line += " " + quoted(t)
	}
	line += " to the register"
	mine, with := strings.EqualFold(fieldText(f, "owner"), "me"), fieldText(f, "owner_text")
	switch {
	case mine && with != "":
		return "", refuse("owner", "%s", ownerOrWith)
	case mine:
		line += ", yours"
	case with != "":
		line += ", with " + with
	}
	if due := fieldText(f, "target_date"); due != "" {
		line += ", due " + dayInWords(due)
	}
	return line + ".", nil
}

// dayInWords is "11 December 2026" from YYYY-MM-DD, or the text as given.
func dayInWords(day string) string {
	if t, err := time.Parse("2006-01-02", day); err == nil {
		return t.Format("2 January 2006")
	}
	return day
}

// registerAdded is the line for a row added at once. Played, "remind me in
// five days" answered with the reminder's title alone, so the date Go
// worked out was nowhere the PM could read it. f is the row as it was sent:
// the PM's own row carries owner_user_id by then (ownRow).
func registerAdded(f map[string]any) string {
	line := "Added " + quoted(fieldText(f, "title")) + " to the register"
	if fieldText(f, "owner_user_id") != "" {
		line += ", yours"
	}
	if due := fieldText(f, "target_date"); due != "" {
		line += ", due " + dayInWords(due)
	}
	return line + "."
}

// likeWords are the fields "another like NOD-6" copies: who it is from and
// to, and its words. Dates, figures, the result and every link stay
// behind, so the new item is the PM's to date and count.
var likeWords = []string{"direction", "raised_by", "cause", "body", "description", "question", "to", "cc", "subject"}

// likeItem fills a new row from the one it is like (the field like, a row's
// id or number): its kind, title, who it is with, its package and system,
// and its words. A field the caller gave is kept. With no like, a
// correspondence item takes who it is from and to from the last one of its
// kind and direction on the project, so raising the next one is half done.
func likeItem(ctx context.Context, d Deps, who opActor, project string, f map[string]any) error {
	ref := fieldText(f, "like")
	delete(f, "like")
	kind := fieldText(f, "kind")
	var src delivery.Item
	if ref != "" {
		it, err := registerItem(ctx, d, who, project, ref)
		if err != nil {
			return err
		}
		if kind != "" && kind != it.Kind {
			return refuse("like", "%s is not the same kind of item.", ref)
		}
		src = it
		f["kind"] = it.Kind
	} else if claimKind(kind) {
		items, err := d.Store.ReadDelivery(ctx, who.OrgID, project)
		if err != nil {
			return err
		}
		given, _ := f["details"].(map[string]any)
		direction := fieldText(f, "direction")
		if direction == "" {
			direction = fieldText(given, "direction")
		}
		out := direction == delivery.DirectionOut || direction == "raised"
		for _, it := range items {
			if it.Kind == kind && delivery.Raised(it.Content) == out && (src.ID == "" || it.LastActivity > src.LastActivity) {
				src = it
			}
		}
		if src.ID == "" {
			return nil
		}
	} else {
		return nil
	}
	var details map[string]any
	_ = json.Unmarshal(src.Details, &details)
	set := func(k string, v any) {
		if _, given := f[k]; !given && v != nil && v != "" {
			f[k] = v
		}
	}
	if ref == "" {
		// The last one of its kind gives only who it is from and to.
		set("raised_by", details["raised_by"])
		set("owner_text", src.OwnerText)
		return nil
	}
	set("title", src.Title)
	set("owner_text", src.OwnerText)
	set("package_id", src.PackageID)
	set("system_id", src.SystemID)
	for _, k := range likeWords {
		set(k, details[k])
	}
	return nil
}

// sendRegisterEdit is delivery.edit's: the row by id or RFI number, its
// version filled from the record when the caller has none, and the RFI's
// own fields merged into its details.
func sendRegisterEdit(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	if err := need(f, "item"); err != nil {
		return sent{}, err
	}
	if _, ok := f["accept_reading"]; ok {
		// The screen's Accept is the PM's own click, captured with Undo.
		// From chat, accepting is a vouch and waits for the card's click.
		if c, marked := store.ChangeOf(ctx); !marked || c.Via != "screen" {
			return sent{}, refuse("accept_reading", "Accepting an answer is the PM's to confirm: use delivery.accept.")
		}
	}
	ref := take(f, "item")
	var it delivery.Item
	var err error
	if conditionRef.MatchString(ref) {
		it, err = conditionItem(ctx, d, who, project, ref)
	} else {
		it, err = registerItem(ctx, d, who, project, ref)
	}
	if err != nil {
		return sent{}, err
	}
	// The draft marks: read before the fields are lifted into details, since
	// lifting takes the field names away.
	draft, err := draftOf(ctx, it.Kind, f)
	if err != nil {
		return sent{}, err
	}
	if it.Kind == "condition" {
		if fieldText(f, "status") == "satisfied" {
			// Only the PM marks a condition satisfied (owner decision): the
			// screen's own click, or delivery.satisfy's card.
			if c, marked := store.ChangeOf(ctx); !marked || c.Via != "screen" {
				return sent{}, refuse("status", "Marking a condition satisfied is the PM's to confirm: use delivery.satisfy.")
			}
		}
		if doc := fieldText(f, "link_evidence"); doc != "" {
			v, _, err := projectDocument(ctx, d, who, project, doc)
			if err != nil {
				return sent{}, err
			}
			f["link_evidence"] = v.ID
		}
		if err := liftConditionFields(f, it.Details); err != nil {
			return sent{}, err
		}
	}
	if _, ok := f["version"]; !ok {
		f["version"] = it.Version
	}
	if sys, ok := f["system"]; ok {
		f["system_id"] = sys
		delete(f, "system")
	}
	if ref := fieldText(f, "package"); ref != "" {
		p, err := pkgOf(ctx, d, who, project, f)
		if err != nil {
			return sent{}, err
		}
		f["package_id"] = p.ID
		delete(f, "package")
	}
	if it.Kind == "rfi" {
		if err := rfiAddressing(ctx, d, who, f); err != nil {
			return sent{}, err
		}
		if err := liftRFIFields(f, it.Details); err != nil {
			return sent{}, err
		}
		// An RFI's attached documents, as its transmittal: the whole list,
		// each checked against the project by the store.
		if docs, ok := f["documents"]; ok {
			refs := []map[string]string{}
			list, ok := docs.([]any)
			if !ok {
				return sent{}, refuse("documents", "Send documents as a list of document ids.")
			}
			for _, raw := range list {
				id, _ := raw.(string)
				v, _, err := projectDocument(ctx, d, who, project, id)
				if err != nil {
					return sent{}, err
				}
				refs = append(refs, map[string]string{"document_id": v.ID})
			}
			f["source_refs"] = refs
			delete(f, "documents")
		}
	}
	if claimKind(it.Kind) {
		_, decides := f["outcome"]
		outcome := fieldText(f, "outcome")
		if err := liftClaimFields(ctx, d, who, project, it.Kind, f, it.Details); err != nil {
			return sent{}, err
		}
		// An EOT claim decided is assessed: a result left on an open row
		// counted no days, so "grant three days" moved nothing and the
		// date after EOTs stayed where it was.
		if _, said := f["status"]; decides && !said && it.Kind == delivery.KindEOTClaim && it.Status == "open" &&
			(outcome == delivery.OutcomeGranted || outcome == delivery.OutcomeGrantedInPart || outcome == delivery.OutcomeRejected) {
			f["status"] = "assessed"
		}
	}
	if it.Kind == delivery.KindTenderQuery {
		pkg := it.PackageID
		if v, ok := f["package_id"].(string); ok && v != "" {
			pkg = v
		}
		if err := liftQueryFields(ctx, d, who, project, pkg, f, it.Details); err != nil {
			return sent{}, err
		}
	}
	draft.lay(f, it.Details)
	return sent{Path: map[string]string{"item": it.ID}, Body: f}, nil
}

// draftEdit is what one edit does to an item's drafted marks
// (docs/decisions.md 2026-12-06-drafting-with-the-model): the fields it
// sets lose theirs, chat's draft lays its own with their sources, and
// confirm takes them off without a change.
type draftEdit struct {
	set     []string
	marks   delivery.Drafted
	confirm []string
}

// draftOf reads drafted and confirm_drafted off an edit, and which draft
// fields the edit sets. Only a change chat makes lays a mark: from the
// screen, a field the PM typed is the PM's.
func draftOf(ctx context.Context, kind string, f map[string]any) (*draftEdit, error) {
	rawMarks, marked := f["drafted"]
	rawConfirm, confirming := f["confirm_drafted"]
	delete(f, "drafted")
	delete(f, "confirm_drafted")
	if kind != "rfi" && !claimKind(kind) {
		if marked || confirming {
			return nil, refuse("drafted", "Only an RFI or a correspondence item is drafted.")
		}
		return nil, nil
	}
	e := &draftEdit{}
	for _, k := range delivery.DraftFields {
		if _, ok := f[k]; ok {
			e.set = append(e.set, k)
		}
	}
	// A run's marks on the due date and the owner go when the PM sets
	// either; no draft ever lays them (delivery.RunMarkFields).
	if _, ok := f["target_date"]; ok {
		e.set = append(e.set, "target_date")
	}
	for _, k := range []string{"owner", "owner_text", "owner_user_id"} {
		if _, ok := f[k]; ok {
			e.set = append(e.set, "owner")
			break
		}
	}
	if marked && rawMarks != nil {
		if c, ok := store.ChangeOf(ctx); !ok || c.Via != "chat" {
			return nil, refuse("drafted", "Only a draft chat writes is marked drafted.")
		}
		m, ok := rawMarks.(map[string]any)
		if !ok {
			return nil, refuse("drafted", "drafted names each field you filled, with where it came from: {\"days_claimed\": \"site diary, 14 November\"}.")
		}
		e.marks = delivery.Drafted{}
		for k, v := range m {
			source, _ := v.(string)
			if !slices.Contains(e.set, k) || !slices.Contains(delivery.DraftFields, k) {
				return nil, refuse("drafted", "drafted names %s, which this edit does not fill.", k)
			}
			if strings.TrimSpace(source) == "" || len(source) > delivery.MaxSource {
				return nil, refuse("drafted", "Say where %s came from in a few words: what you read and where, \"Agent's estimate\", or \"standard form, not checked against your contract\".", k)
			}
			e.marks[k] = source
		}
	}
	switch v := rawConfirm.(type) {
	case nil:
	case bool:
		if v {
			e.confirm = []string{"all"}
		}
	case string:
		e.confirm = []string{v}
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				e.confirm = append(e.confirm, s)
			}
		}
	default:
		return nil, refuse("confirm_drafted", "confirm_drafted is true, or a list of the fields to confirm.")
	}
	return e, nil
}

// lay writes the marks into the details the edit sends, over what the item
// holds now. An edit that touches no mark leaves details as the lift made
// them.
func (e *draftEdit) lay(f map[string]any, current json.RawMessage) {
	if e == nil {
		return
	}
	details, lifted := f["details"].(map[string]any)
	if !lifted {
		details = map[string]any{}
		if len(current) > 0 {
			_ = json.Unmarshal(current, &details)
		}
	}
	now := delivery.Drafted{}
	if m, ok := details["drafted"].(map[string]any); ok {
		for k, v := range m {
			if s, ok := v.(string); ok {
				now[k] = s
			}
		}
	}
	if len(now) == 0 && len(e.marks) == 0 {
		return
	}
	next := delivery.Redraft(now, e.set, e.marks, e.confirm)
	if len(next) == len(now) && len(e.marks) == 0 && sameMarks(next, now) {
		return
	}
	if next == nil {
		delete(details, "drafted")
	} else {
		details["drafted"] = next
	}
	// A second reader's doubt goes with its mark: an edited, confirmed or
	// redrafted field loses it (work runs, section 6).
	if doubts, ok := details["doubts"].(map[string]any); ok {
		for k := range doubts {
			if _, kept := next[k]; !kept || e.marks[k] != "" {
				delete(doubts, k)
			}
		}
		if len(doubts) == 0 {
			delete(details, "doubts")
		}
	}
	f["details"] = details
}

func sameMarks(a, b delivery.Drafted) bool {
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return len(a) == len(b)
}

// claimKind is a correspondence kind: a notice of delay, an EOT claim, a
// letter, an instruction or a variation claim.
func claimKind(kind string) bool {
	switch kind {
	case delivery.KindDelayNotice, delivery.KindEOTClaim, delivery.KindLetter, delivery.KindInstruction, delivery.KindVariationClaim:
		return true
	}
	return false
}

// liftMoney moves a dollar amount the PM gave (claimed, approved) into
// whole cents under its details key. The amount is the PM's; Go only
// changes its unit.
func liftMoney(f map[string]any, field string, into map[string]any, key string) (bool, error) {
	v, ok := f[field]
	if !ok {
		return false, nil
	}
	delete(f, field)
	if v == nil {
		into[key] = nil
		return true, nil
	}
	c, found, err := invoices.ParseCents(fmt.Sprint(v))
	if err != nil || !found {
		return false, refuse(field, "%s is an amount in dollars, as the PM gave it.", field)
	}
	into[key] = c
	return true, nil
}

// claimFields are a received item's own fields, given as their own fields
// so each date and number is checked like any other figure; resultFields
// are an EOT claim's result.
var (
	claimFields  = []string{"direction", "ref", "raised_by", "received_on", "cause", "delay_from", "delay_to", "days_claimed", "body", "answer", "message", "description"}
	resultFields = []string{"outcome", "days_granted", "reasons", "assessed_on"}
)

// notHeld are the claim fields each kind's record has no place for. They
// were lifted into details all the same, and the record's own check refused
// them only when the card was pressed, in Go's decoding words ("unknown
// field"). Refused here, the change is never prepared.
var notHeld = map[string][]string{
	delivery.KindDelayNotice:    {"delay_to", "days_claimed", "body", "answer", "description"},
	delivery.KindEOTClaim:       {"body", "answer", "description"},
	delivery.KindLetter:         {"cause", "delay_from", "delay_to", "days_claimed", "description"},
	delivery.KindInstruction:    {"cause", "delay_from", "delay_to", "days_claimed", "answer", "description"},
	delivery.KindVariationClaim: {"cause", "delay_from", "delay_to", "body", "answer"},
}

// liftClaimFields moves a received item's fields into details, over what
// the row has now, and an EOT claim's result fields into its result. A
// figure hidden inside details is refused, as an RFI's raised date is.
func liftClaimFields(ctx context.Context, d Deps, who opActor, project, kind string, f map[string]any, current json.RawMessage) error {
	for _, k := range notHeld[kind] {
		if _, ok := f[k]; ok {
			hint := ""
			if kind == delivery.KindDelayNotice && (k == "days_claimed" || k == "delay_to") {
				hint = " A notice of delay's days go in its cause; an EOT claim carries them as a figure."
			}
			return refuse(k, "%s rows have no %s: leave it out.%s", kindWords[kind], k, hint)
		}
	}
	details := map[string]any{}
	if len(current) > 0 {
		_ = json.Unmarshal(current, &details)
	}
	if given, ok := f["details"].(map[string]any); ok {
		for _, k := range append(append([]string{}, claimFields...), "result", "days_granted", "assessed_on", "claimed_cents", "approved_cents", "variation_id") {
			if _, hidden := given[k]; hidden {
				return refuse("details", "Give %s as its own field, not inside details.", k)
			}
		}
		for k, v := range given {
			details[k] = v
		}
	}
	lifted := false
	for _, k := range claimFields {
		v, ok := f[k]
		if !ok {
			continue
		}
		delete(f, k)
		lifted = true
		if k == "message" {
			details["message_id"] = v
			continue
		}
		if k == "days_claimed" {
			if v = wholeNumber(v); notWhole(v) {
				return refuse(k, "Give days_claimed as a whole number of days.")
			}
		}
		if k == "direction" {
			// Chat may say it in words; the row keeps in or out.
			switch strings.ToLower(strings.TrimSpace(fmt.Sprint(v))) {
			case "in", "received", "receive":
				v = delivery.DirectionIn
			case "out", "raised", "raise", "lodged", "sent":
				v = delivery.DirectionOut
			}
		}
		details[k] = v
	}
	if ref := fieldText(f, "notice"); ref != "" {
		n, err := registerItem(ctx, d, who, project, ref)
		if err != nil {
			return err
		}
		if n.Kind != delivery.KindDelayNotice {
			return refuse("notice", "%s is not a notice of delay.", ref)
		}
		details["notice_id"] = n.ID
		delete(f, "notice")
		lifted = true
	}
	if moved, err := liftMoney(f, "claimed", details, "claimed_cents"); err != nil {
		return err
	} else if moved {
		lifted = true
	}
	result, _ := details["result"].(map[string]any)
	if _, ok := f["approved"]; ok {
		if result == nil {
			result = map[string]any{}
		}
		if _, err := liftMoney(f, "approved", result, "approved_cents"); err != nil {
			return err
		}
		lifted = true
	}
	for _, k := range resultFields {
		if v, ok := f[k]; ok {
			if result == nil {
				result = map[string]any{}
			}
			if k == "days_granted" {
				if v = wholeNumber(v); notWhole(v) {
					return refuse(k, "Give days_granted as a whole number of days.")
				}
			}
			result[k] = v
			delete(f, k)
			lifted = true
		}
	}
	if result != nil {
		details["result"] = result
	}
	if lifted || f["details"] != nil {
		f["details"] = details
	}
	return nil
}

// wholeNumber reads a count the model wrote as text ("2") as the number it
// is. The row's days are whole numbers, and the text was refused with Go's
// own decoding error.
func wholeNumber(v any) any {
	if s, ok := v.(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n
		}
	}
	return v
}

// notWhole reports a count still in words after wholeNumber ("a week"): the
// row would refuse it with a decoding error nobody can act on.
func notWhole(v any) bool {
	_, text := v.(string)
	return text
}

// clipWords cuts text to at most n characters, at a word.
func clipWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndex(s[:n], " ")
	if cut <= 0 {
		cut = n
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

// sendRegisterAccept is delivery.accept's: the reading by its id from the
// read. Status, the answer document and the date answered are set by Go.
func sendRegisterAccept(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	it, rd, err := registerReading(ctx, d, who, project, f)
	if err != nil {
		return sent{}, err
	}
	if it.Kind == "condition" {
		return sent{}, refuse("item", "That is a consent condition: use delivery.accept_evidence.")
	}
	return sent{Path: map[string]string{"item": it.ID}, Body: map[string]any{"version": it.Version, "accept_reading": rd}}, nil
}

func registerReading(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (delivery.Item, string, error) {
	if err := need(f, "item", "reading"); err != nil {
		return delivery.Item{}, "", err
	}
	it, err := registerItem(ctx, d, who, project, fieldText(f, "item"))
	if err != nil {
		return it, "", err
	}
	rd, err := byRef(it.Readings, func(r delivery.Reading) string { return r.ID }, fieldText(f, "reading"), "possible answer on that row")
	if err != nil {
		return it, "", err
	}
	return it, rd.ID, nil
}

// registerAcceptCard is the card's words: which document answers which RFI.
func registerAcceptCard(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
	it, id, err := registerReading(ctx, d, who, project, f)
	if err != nil {
		return "", err
	}
	for _, rd := range it.Readings {
		if rd.ID == id {
			name := rfiNumber(it.Number)
			if name == "" {
				name = it.Title
			}
			return fmt.Sprintf("Accept %s as the answer to %s (%s). It becomes Answered, with you.", rd.Document, name, it.Title), nil
		}
	}
	return "", refuse("reading", "That possible answer is no longer there.")
}

// conditionColumns are a condition's No., Due and Status words: its printed
// number, its gate, and what is needed ("open · evidence needed · to
// check").
func conditionColumns(it delivery.Item) (number, due, status string) {
	d := delivery.Condition(it.Content)
	due = delivery.GateWords[d.Stage]
	if due == "" {
		due = "gate not known"
	}
	status = strings.ReplaceAll(it.Status, "_", " ")
	if d.EvidenceNeeded != nil && *d.EvidenceNeeded && delivery.Open(it.Kind, it.Status) && len(d.Evidence) == 0 {
		status += " · evidence needed"
	}
	if len(it.Readings) > 0 {
		status += " · possible evidence"
	}
	if it.ReviewStatus == "proposed" {
		status += " · to check (read by SiteWise)"
	}
	var p struct {
		Flag string `json:"flag"`
	}
	if json.Unmarshal(it.Provenance, &p) == nil && p.Flag != "" {
		status += " · " + p.Flag
	}
	return "Condition " + d.Number, due, status
}

// consentHeader prints the consent's number, date and lapse date from the
// Profile, and each notice read: how many conditions, which numbers are
// missing.
func consentHeader(view store.RegisterView, r *reader) {
	c := view.Consent
	if c.Number != "" || c.Date != "" || c.LapseDate != "" {
		r.line("Development consent (from the Profile): number %s, date %s, lapses %s.", orDash(c.Number), orDash(c.Date), orDash(c.LapseDate))
	}
	for _, read := range view.Consents {
		switch {
		case read.Status == "queued" || read.Status == "reading":
			r.line("Consent conditions of %s: %s.", read.Title, read.Status)
		case read.Status == "failed":
			r.line("Consent conditions of %s: the read stopped (%s).", read.Title, read.Error)
		case read.Notice != nil:
			n := read.Notice
			line := fmt.Sprintf("Consent conditions of %s (consent %s): %d numbered, %d rows on the register", read.Title, orDash(n.ConsentRef), n.Conditions, read.Rows)
			if len(n.Gaps) > 0 {
				line += "; not found: " + strings.Join(n.Gaps, ", ")
			}
			r.line("%s.", line)
		}
	}
}

// queryFields are a tender query's own fields, given as their own fields so
// the day asked is checked like any other date.
var queryFields = []string{"question", "raised_by", "asked_on", "private", "private_reason"}

// liftQueryFields moves a tender query's fields into details, over what the
// row has now. The firm is named (or given by id) and must be a firm on the
// package's tender; "" takes the firm off. Marking a query not private
// drops its reason. How it came and the addendum that answered it are
// SiteWise's, never the caller's.
func liftQueryFields(ctx context.Context, d Deps, who opActor, project, pkg string, f map[string]any, current json.RawMessage) error {
	details := map[string]any{}
	if len(current) > 0 {
		_ = json.Unmarshal(current, &details)
	}
	if given, ok := f["details"].(map[string]any); ok {
		for _, k := range []string{"asked_on", "answered_in", "asked_via", "asked_at", "firm_id"} {
			if _, hidden := given[k]; hidden {
				return refuse("details", "Give a tender query's fields as their own fields, not inside details; %s is not one of them.", k)
			}
		}
		for k, v := range given {
			details[k] = v
		}
	}
	lifted := false
	for _, k := range queryFields {
		if v, ok := f[k]; ok {
			details[k] = v
			delete(f, k)
			lifted = true
		}
	}
	if v, ok := f["firm"]; ok {
		delete(f, "firm")
		lifted = true
		name := ""
		if v != nil {
			name = strings.TrimSpace(fmt.Sprint(v))
		}
		if name == "" {
			delete(details, "firm_id")
			if current != nil {
				details["raised_by"] = ""
			}
		} else {
			s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, pkg, time.Now())
			if err != nil {
				return err
			}
			id := ""
			for _, t := range s.Tenderers {
				if strings.EqualFold(t.FirmName, name) || t.FirmID == strings.ToLower(name) {
					id = t.FirmID
				}
			}
			if id == "" {
				return refuse("firm", "Name a firm on %s, or leave the firm out.", s.PackageTitle)
			}
			details["firm_id"] = id
		}
	}
	if p, ok := details["private"].(bool); ok && !p {
		delete(details, "private_reason")
	}
	if lifted || f["details"] != nil {
		f["details"] = details
	}
	return nil
}
