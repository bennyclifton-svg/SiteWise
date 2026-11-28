package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sitewise/internal/auth"
	"sitewise/internal/procurement"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// The tender period, slice 1 (docs/plans/2026-11-26-tender-management.md):
// the Tender sheet's read, the closing and the late switch before Release,
// Release itself, and a firm's decline. None calls Jev or the model.
// Release is the PM's press: chat opens its dialog filled in and never
// presses it (ops_routes.go).

const (
	pathTenderSheet   = "tender_sheet"
	pathTenderRelease = "tender_release"
	// pathTenderEditRecord: the closing and late switch before Release, and
	// a decline (plan 5.7; addenda drafts and acknowledgements join later).
	pathTenderEditRecord = "tender_edit_record"
)

var tenderRoutes = map[string]func(http.ResponseWriter, *http.Request, Deps){
	"GET /projects/{id}/packages/{pkg}/tender":                               getTenderSheet,
	"PATCH /projects/{id}/packages/{pkg}/tender":                             patchTender,
	"POST /projects/{id}/tenders":                                            postTender,
	"POST /projects/{id}/packages/{pkg}/tender/release":                      postTenderRelease,
	"PATCH /projects/{id}/procurement/packages/{pkg}/invitations/{firm}":     patchInvitation,
	"PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}/email": putTendererEmail,
}

func init() {
	routePaths["GET /projects/{id}/packages/{pkg}/tender"] = pathTenderSheet
	routePaths["PATCH /projects/{id}/packages/{pkg}/tender"] = pathTenderEditRecord
	routePaths["POST /projects/{id}/tenders"] = pathTenderEditRecord
	routePaths["POST /projects/{id}/packages/{pkg}/tender/release"] = pathTenderRelease
	routePaths["PATCH /projects/{id}/procurement/packages/{pkg}/invitations/{firm}"] = pathTenderEditRecord
	routePaths["PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}/email"] = pathTenderEditRecord
}

func tenderError(w http.ResponseWriter, deps Deps, err error) {
	var noEmail store.TenderNoEmail
	var blocked store.TenderBlockedError
	var commercial store.CommercialDocumentError
	switch {
	case errors.As(err, &noEmail):
		http.Error(w, "Add an email for "+strings.Join(noEmail.Firms, ", ")+", or remove it.", http.StatusConflict)
	case errors.As(err, &blocked):
		http.Error(w, blocked.Words, http.StatusConflict)
	case errors.As(err, &commercial):
		http.Error(w, commercial.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrTenderReleased):
		// tender_released: every assembly write after Release (plan 7).
		w.Header().Set("X-Error-Code", "tender_released")
		http.Error(w, "This tender has been released. Documents go out as an addendum, and the closing moves only through an addendum.", http.StatusConflict)
	case errors.Is(err, store.ErrTenderNotIssued):
		http.Error(w, "Choose the tender document, or finalise the RFP or RFT, before releasing.", http.StatusConflict)
	case errors.Is(err, store.ErrTenderAwarded):
		http.Error(w, "This package is awarded.", http.StatusConflict)
	case errors.Is(err, store.ErrTenderNoFirms):
		http.Error(w, "Invite at least one firm before releasing.", http.StatusConflict)
	case errors.Is(err, store.ErrTenderClosingPast):
		http.Error(w, "The closing is in the past. Choose a later date and time, or no closing date.", http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrProjectArchived), errors.Is(err, store.ErrMailCap), errors.Is(err, store.ErrMailGlobalCap):
		writeSendError(w, deps, err)
	default:
		var se *sendError
		var big store.MailTooLarge
		if errors.As(err, &se) || errors.As(err, &big) {
			writeSendError(w, deps, err)
			return
		}
		procurementError(w, deps, err)
	}
}

func getTenderSheet(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, false)
	if !ok {
		return
	}
	sheet, err := deps.Store.ReadTenderSheet(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), time.Now())
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	writeJSON(w, http.StatusOK, sheet)
}

// closingBody is how the screen and chat name a closing: a date
// (YYYY-MM-DD, null or "" for none) and a time ("17:00" when left out),
// Sydney time.
type closingBody struct {
	ClosesOn   presentString `json:"closes_on"`
	ClosesTime presentString `json:"closes_time"`
	AcceptLate *bool         `json:"accept_late"`
	Version    int64         `json:"version"`
	// The tender's assembly (tender assembly 4.1), on PATCH only: the whole
	// transmittal, the tender document ({"kind":"document","document_id"}
	// or {"kind":"report"}, null for the report) and the questions close
	// (a date, null for SiteWise's default).
	DocumentIDs    json.RawMessage `json:"document_ids"`
	Request        json.RawMessage `json:"request"`
	QuestionsClose presentString   `json:"questions_close"`
}

// assembly reads the body's assembly fields into settings; a message
// for the PM when one is not in the shape it takes.
func (b closingBody) assembly(in *store.TenderSettings) string {
	if len(b.DocumentIDs) > 0 {
		var ids []string
		if json.Unmarshal(b.DocumentIDs, &ids) != nil || ids == nil {
			return "Give document_ids as a list of document ids ([] for none)."
		}
		if len(ids) > store.GuestMaxDocuments {
			return fmt.Sprintf("A tender lists at most %d documents.", store.GuestMaxDocuments)
		}
		in.SetDocuments, in.DocumentIDs = true, ids
	}
	if len(b.Request) > 0 {
		in.SetRequest = true
		if string(b.Request) != "null" {
			var r struct {
				Kind       string `json:"kind"`
				DocumentID string `json:"document_id"`
			}
			if json.Unmarshal(b.Request, &r) != nil {
				return `Give request as {"kind":"document","document_id":"…"} or {"kind":"report"}.`
			}
			switch r.Kind {
			case "report":
			case "document":
				if !uuidPattern.MatchString(r.DocumentID) {
					return "Name the tender document by its document id."
				}
				in.RequestDocumentID = r.DocumentID
			default:
				return `Give request as {"kind":"document","document_id":"…"} or {"kind":"report"}.`
			}
		}
	}
	if b.QuestionsClose.Set {
		in.SetQuestionsClose, in.QuestionsClose = true, strings.TrimSpace(b.QuestionsClose.Value)
	}
	return ""
}

// presentString is a JSON string that may be null, and says whether the
// body named it at all.
type presentString struct {
	Set   bool
	Value string
}

func (p *presentString) UnmarshalJSON(b []byte) error {
	p.Set = true
	if string(b) == "null" {
		p.Value = ""
		return nil
	}
	return json.Unmarshal(b, &p.Value)
}

// closing reads the body's closing; set says the body named one (or none).
func (b closingBody) closing() (closes *time.Time, set bool, err error) {
	if !b.ClosesOn.Set && !b.ClosesTime.Set {
		return nil, false, nil
	}
	on := strings.TrimSpace(b.ClosesOn.Value)
	if on == "" {
		return nil, true, nil
	}
	t, err := store.SydneyClosing(on, strings.TrimSpace(b.ClosesTime.Value))
	if err != nil {
		return nil, true, err
	}
	return &t, true, nil
}

func readClosing(w http.ResponseWriter, r *http.Request, deps Deps) (closingBody, bool) {
	var body closingBody
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "Give closes_on as a date, closes_time as 17:00 and accept_late as true or false.", http.StatusBadRequest)
		return body, false
	}
	return body, true
}

// patchTender sets the closing, the late switch and the tender's assembly
// (its documents, its tender document and its questions close) before
// Release. Each document id must be this project's, never commercial or
// sealed; after Release every write is refused (tender_released).
func patchTender(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	body, ok := readClosing(w, r, deps)
	if !ok {
		return
	}
	closes, set, err := body.closing()
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	in := store.TenderSettings{SetCloses: set, ClosesAt: closes, AcceptLate: body.AcceptLate, Version: body.Version}
	if msg := body.assembly(&in); msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	// The write is one change the change log can put back (tender
	// assembly slice 3): from the screen it is marked here; from chat the
	// operation has marked it already, and its card carries the Undo.
	ctx := r.Context()
	change, marked := store.ChangeOf(ctx)
	if !marked {
		change = store.Change{ID: store.NewChangeID(), OrgID: session.OrgID, ProjectID: r.PathValue("id"), Actor: session.UserID, Via: "screen", Area: "procurement"}
		ctx = store.WithChange(ctx, change)
	}
	t, err := deps.Store.SetTender(ctx, session.OrgID, r.PathValue("id"), r.PathValue("pkg"), in, time.Now())
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	out := struct {
		store.PackageTender
		ChangeID string `json:"change_id,omitempty"`
	}{PackageTender: t}
	if !marked {
		recorded, err := deps.Store.ChangeRecorded(r.Context(), session.OrgID, change.ID)
		if err != nil {
			deps.Log.Printf("tender: change %s not read back: %v", change.ID, err)
		}
		if recorded {
			out.ChangeID = change.ID
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// postTender starts a tender (tender assembly 4.1): on an existing live
// package ({"package_id"}), on a catalogue discipline's row, made as
// procurement/rows makes it ({"discipline_id"}), or on a package of the
// PM's own title ({"title","kind"}, kind works or services, works when
// left out). It makes the tender row, once per package, and sends nothing.
func postTender(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		PackageID    string `json:"package_id"`
		DisciplineID string `json:"discipline_id"`
		Title        string `json:"title"`
		Kind         string `json:"kind"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "Name the package (package_id), a discipline (discipline_id) or a title.", http.StatusBadRequest)
		return
	}
	named := 0
	for _, v := range []string{body.PackageID, body.DisciplineID, strings.TrimSpace(body.Title)} {
		if v != "" {
			named++
		}
	}
	if named != 1 || len(body.DisciplineID) > 100 || len(body.Title) > 1000 {
		http.Error(w, "Name exactly one of package_id, discipline_id or title.", http.StatusBadRequest)
		return
	}
	if body.PackageID != "" && !uuidPattern.MatchString(body.PackageID) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	in := store.NewTender{PackageID: body.PackageID, Title: body.Title, Kind: body.Kind}
	if body.DisciplineID != "" {
		for _, d := range rowDisciplines(deps) {
			if d.ID == body.DisciplineID {
				if p, found := procurement.DisciplinePackage(d.ID, d.Label); found {
					in.Discipline = &p
				}
				break
			}
		}
		if in.Discipline == nil {
			http.Error(w, "unknown or unsupported discipline", http.StatusUnprocessableEntity)
			return
		}
	}
	p, t, created, err := deps.Store.CreateTender(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, in, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrInvalidPackage) {
			packageError(w, err)
			return
		}
		tenderError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"package": p, "tender": t})
}

// releaseResult is Release's answer: the tender after it, and the queued
// messages with their bodies left out (each holds a firm's link).
type releaseResult struct {
	Tender   store.PackageTender `json:"tender"`
	Messages []store.MailMessage `json:"messages"`
}

// postTenderRelease is the PM's press of Release. Its body is the Release
// dialog's closing and late switch (closingBody); left out, the package's
// own (set by PATCH) stand. The press: one message per firm,
// To that firm alone and Cc the PM, carrying the transmittal sheet (the
// documents listed, not attached) and the firm's own new link, all queued
// in one transaction with the links and the release, or none.
func postTenderRelease(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	body, ok := readClosing(w, r, deps)
	if !ok {
		return
	}
	project, pkg := r.PathValue("id"), r.PathValue("pkg")
	now := time.Now()
	sheet, targets, err := deps.Store.ReleaseTargets(r.Context(), session.OrgID, project, pkg, now)
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	if !sheet.Release.Ready {
		http.Error(w, sheet.Release.Blockers[0], http.StatusConflict)
		return
	}
	closes, set, err := body.closing()
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	if !set {
		closes = sheet.Tender.ClosesAt
	}
	late := sheet.Tender.AcceptLate
	if body.AcceptLate != nil {
		late = *body.AcceptLate
	}
	sender, err := newOutboundSender(r.Context(), deps, session, project)
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	in := store.ReleaseInput{ClosesAt: closes, AcceptLate: late}
	// Questions close against the closing nominated now, not the request's
	// proposed one (F61).
	particulars := sheet.Particulars
	particulars.QuestionsClose = sheet.QuestionsCloseAt(closes, now)
	// With the PM's own tender document, its contact is the releasing user
	// (plan 4.1); the validity is unknown.
	if particulars.RequestKind == store.RequestOwnDocument && particulars.Contact == "" {
		particulars.Contact = sender.who.Email
	}
	// Each sheet is rendered inside the store's transaction, under the
	// project lock, as every send's sheet is (its number is known there).
	title := oneLine(sheet.PackageTitle)
	for _, t := range targets {
		token, hash, err := auth.NewToken()
		if err != nil {
			tenderError(w, deps, err)
			return
		}
		in.Firms = append(in.Firms, store.ReleaseFirm{FirmID: t.FirmID, TokenHash: hash})
		msg := store.Outbound{To: []string{t.Email}, Subject: reports.WordsFor(sheet.Particulars.Request).InvitationSubject(title), PackageID: sheet.PackageID, FirmID: t.FirmID,
			DocumentIDs: sheet.Particulars.DocumentIDs, Listed: true,
			Body: releaseBody(sender.who.ProjectName, title, t.FirmName, particulars, closes, late, deps.PublicOrigin+"/g#t="+token)}
		note := "Issued for tender. The documents are on your link page; none is attached."
		if msg, err = sender.prepare(msg, true, note); err != nil {
			tenderError(w, deps, err)
			return
		}
		in.Messages = append(in.Messages, msg)
	}
	ms, err := deps.Store.ReleaseTender(r.Context(), session.OrgID, project, sheet.PackageID, session.UserID, in, now)
	sender.finish()
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	sender.start(ms)
	// Each body holds that firm's own link; the answer carries none.
	for i := range ms {
		ms[i].Body = ""
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	after, err := deps.Store.ReadTenderSheet(r.Context(), session.OrgID, project, sheet.PackageID, time.Now())
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, releaseResult{Tender: after.Tender, Messages: ms})
}

// oneLine keeps an org's words on one line for a subject or a sentence.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)), " ")
}

// releaseBody is one firm's invitation: its own name and link, the
// closing and the late rule. It names no other firm.
func releaseBody(project, pkg, firm string, p store.TenderParticulars, closes *time.Time, late bool, link string) string {
	var b strings.Builder
	// A consultant's request is answered with a proposal; an RFT with a tender.
	words := reports.WordsFor(p.Request)
	what, one, invited := words.Many, words.One, words.Invited
	fmt.Fprintf(&b, "%s,\n\n%s %s on %s.\n\n", oneLine(firm), invited, pkg, oneLine(project))
	if closes != nil {
		fmt.Fprintf(&b, "%s close: %s (Sydney time).\n", what, store.ClosingWords(*closes))
	} else {
		fmt.Fprintf(&b, "%s close: no closing date is set yet. You will be told of one in writing.\n", what)
	}
	if late {
		fmt.Fprintf(&b, "Late %s: may be considered.\n", strings.ToLower(what))
	} else {
		fmt.Fprintf(&b, "Late %s: will not be accepted.\n", strings.ToLower(what))
	}
	if p.QuestionsClose != "" && closes != nil {
		fmt.Fprintf(&b, "Questions close: %s.\n", store.DateWords(p.QuestionsClose))
	}
	if p.Contact != "" {
		fmt.Fprintf(&b, "Contact: %s.\n", oneLine(p.Contact))
	}
	fmt.Fprintf(&b, "\nDownload the documents and lodge your %s through your own link:\n%s\n\n", one, link)
	b.WriteString("The link is for your firm alone; please do not forward it. You may lodge at any time before closing; a later lodgement replaces an earlier one. The attached transmittal lists the documents issued; they are on your link page, not attached to this email.\n")
	return b.String()
}

// patchInvitation marks an invited firm declined with its reason, or takes
// the mark off ({"declined": false}). Undo puts it back.
func patchInvitation(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg", "firm") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Declined *bool  `json:"declined"`
		Reason   string `json:"reason"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil || body.Declined == nil {
		http.Error(w, "declined (true or false) is required", http.StatusBadRequest)
		return
	}
	if len([]rune(strings.TrimSpace(body.Reason))) > store.DeclinedReasonMax {
		http.Error(w, fmt.Sprintf("Keep the reason to %d characters.", store.DeclinedReasonMax), http.StatusUnprocessableEntity)
		return
	}
	t, err := deps.Store.DeclineInvitation(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), r.PathValue("firm"), *body.Declined, body.Reason, time.Now())
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, t)
}

// putTendererEmail writes an invited firm's contact email on the firm
// record, from the Tender sheet's email cell: Release reads it from there.
func putTendererEmail(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg", "firm") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Email   *string `json:"email"`
		Version int64   `json:"version"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil || body.Email == nil {
		http.Error(w, "email is required (\"\" clears it)", http.StatusBadRequest)
		return
	}
	t, err := deps.Store.SetTendererEmail(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), r.PathValue("firm"), *body.Email, body.Version, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrVersionConflict) {
			http.Error(w, "This firm changed. The sheet has been refreshed.", http.StatusConflict)
			return
		}
		tenderError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, t)
}
