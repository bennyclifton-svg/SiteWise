package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// Addenda, slice 3 of the tender plan (docs/plans/2026-11-26-tender-
// management.md, 5.3): a draft addendum's writes, its issue to every firm
// not declined, the PM's tick of an acknowledgement, and the firm's
// download of an issued notice. None calls Jev or the model. Issue sends
// mail, so it is the PM's press: chat drafts with Undo and opens the Add
// addendum dialog filled in (ops_routes.go). There is no route that sends
// an addendum to one firm.

// pathTenderAddendum: an addendum's issue to every firm (plan 5.7: held to
// 2 × transmittal_send for 8 firms, as Release is).
const pathTenderAddendum = "tender_addendum"

func init() {
	tenderRoutes["POST /projects/{id}/packages/{pkg}/tender/addenda"] = postAddendum
	tenderRoutes["PATCH /projects/{id}/packages/{pkg}/tender/addenda/{rep}"] = patchAddendum
	tenderRoutes["DELETE /projects/{id}/packages/{pkg}/tender/addenda/{rep}"] = deleteAddendum
	tenderRoutes["POST /projects/{id}/packages/{pkg}/tender/addenda/{rep}/issue"] = postAddendumIssue
	tenderRoutes["PUT /projects/{id}/submissions/{sub}/acknowledgements"] = putAcknowledgement
	guestRoutes["GET /guest/addenda/{version}/file"] = getGuestAddendum
	routePaths["POST /projects/{id}/packages/{pkg}/tender/addenda"] = pathTenderEditRecord
	routePaths["PATCH /projects/{id}/packages/{pkg}/tender/addenda/{rep}"] = pathTenderEditRecord
	routePaths["DELETE /projects/{id}/packages/{pkg}/tender/addenda/{rep}"] = pathTenderEditRecord
	routePaths["POST /projects/{id}/packages/{pkg}/tender/addenda/{rep}/issue"] = pathTenderAddendum
	routePaths["PUT /projects/{id}/submissions/{sub}/acknowledgements"] = pathTenderEditRecord
}

func addendumError(w http.ResponseWriter, deps Deps, err error) {
	var refused store.QueryRefused
	var named store.AddendumNamesFirms
	switch {
	case errors.As(err, &named):
		http.Error(w, named.Error(), http.StatusConflict)
	case errors.As(err, &refused):
		http.Error(w, refused.Words, http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrAddendumNotOut):
		http.Error(w, "An addendum goes only while the tender is out to tender: after Release and before closing. An addendum or an extension after closing is refused.", http.StatusConflict)
	case errors.Is(err, store.ErrAddendumIssued):
		http.Error(w, "This addendum is issued. An issued addendum is never changed; issue another.", http.StatusConflict)
	case errors.Is(err, store.ErrAddendumEmpty):
		http.Error(w, "Give the addendum an answer, a document or a new closing.", http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrAddendumEarlier):
		http.Error(w, "An addendum extends the closing; it does not bring it forward. Choose a later date and time.", http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrAddendumClosingAfterTender):
		http.Error(w, "A closing cannot be set once a tender is in; figures already open cannot be held again.", http.StatusConflict)
	case errors.Is(err, store.ErrVersionConflict):
		http.Error(w, "The draft addendum changed. The sheet has been refreshed.", http.StatusConflict)
	default:
		tenderError(w, deps, err)
	}
}

// addendumBody is a draft's write as the dialog and chat send it: the
// answers (question and answer, typed), the documents (filed document ids)
// and the closing it carries (closes_on null: none).
type addendumBody struct {
	Answers     *[]reports.AddendumAnswer `json:"answers"`
	DocumentIDs *[]string                 `json:"document_ids"`
	ClosesOn    presentString             `json:"closes_on"`
	ClosesTime  presentString             `json:"closes_time"`
	Version     int64                     `json:"version"`
}

func readAddendum(w http.ResponseWriter, r *http.Request, deps Deps, merge bool) (store.AddendumDraft, bool) {
	var body addendumBody
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "Give answers as [{question, answer, query_id}], document_ids as a list, and closes_on as a date with closes_time as 17:00.", http.StatusBadRequest)
		return store.AddendumDraft{}, false
	}
	closes, set, err := closingBody{ClosesOn: body.ClosesOn, ClosesTime: body.ClosesTime}.closing()
	if err != nil {
		addendumError(w, deps, err)
		return store.AddendumDraft{}, false
	}
	return store.AddendumDraft{Answers: body.Answers, DocumentIDs: body.DocumentIDs, SetCloses: set, ClosesAt: closes, Merge: merge, Version: body.Version}, true
}

// postAddendum makes the package's draft addendum, or adds to the one
// open: answers are appended and documents added; a closing replaces the
// draft's. Made through chat's operation, Undo takes it back.
func postAddendum(w http.ResponseWriter, r *http.Request, deps Deps) {
	saveAddendum(w, r, deps, "", true)
}

// patchAddendum replaces the parts the body names on a draft.
func patchAddendum(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "rep") {
		return
	}
	saveAddendum(w, r, deps, r.PathValue("rep"), false)
}

func saveAddendum(w http.ResponseWriter, r *http.Request, deps Deps, rep string, merge bool) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	in, ok := readAddendum(w, r, deps, merge)
	if !ok {
		return
	}
	a, err := deps.Store.SaveAddendumDraft(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), rep, in, time.Now())
	if err != nil {
		addendumError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, a)
}

// deleteAddendum discards a draft. An issued addendum is refused.
func deleteAddendum(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg", "rep") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	if err := deps.Store.DiscardAddendumDraft(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), r.PathValue("rep")); err != nil {
		addendumError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	w.WriteHeader(http.StatusNoContent)
}

type addendumResult struct {
	Addendum store.Addendum      `json:"addendum"`
	Messages []store.MailMessage `json:"messages"`
}

// postAddendumIssue is the PM's press of Issue: the draft frozen and
// numbered, the closing moved when it carries one, and one message per
// firm not declined (To that firm, Cc the PM, the notice attached, its
// documents listed and not attached), all in one transaction or none.
func postAddendumIssue(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg", "rep") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	// names_checked is the PM's tick in the Issue dialog: the wording names a
	// firm on the package and the PM has checked it identifies no one who
	// asked. Only this route takes it; chat has no operation that issues.
	var body struct {
		NamesChecked bool `json:"names_checked"`
	}
	_ = readJSON(w, r, deps.MaxBodyBytes, &body)
	project := r.PathValue("id")
	sender, err := newOutboundSender(r.Context(), deps, session, project)
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	build := func(n store.AddendumNotice) ([]store.Outbound, error) {
		out := make([]store.Outbound, 0, len(n.Targets))
		for _, t := range n.Targets {
			msg := store.Outbound{To: []string{t.Email}, Subject: n.Title + ": " + oneLine(n.PackageTitle), PackageID: n.PackageID, FirmID: t.FirmID,
				DocumentIDs: n.DocumentIDs, Listed: true, Files: []store.OutboundFile{n.PDF},
				Body: addendumMail(sender.who.ProjectName, t.FirmName, t.Linked, n)}
			note := n.Title + ". The notice is attached; the documents are on your link page, not attached."
			msg, err := sender.prepare(msg, true, note)
			if err != nil {
				return nil, err
			}
			out = append(out, msg)
		}
		return out, nil
	}
	a, ms, err := deps.Store.IssueAddendum(r.Context(), session.OrgID, project, r.PathValue("pkg"), r.PathValue("rep"), session.UserID, body.NamesChecked, time.Now(), deps.Blobs, build)
	sender.finish()
	if err != nil {
		addendumError(w, deps, err)
		return
	}
	sender.start(ms)
	for i := range ms {
		ms[i].Body = ""
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, addendumResult{Addendum: a, Messages: ms})
}

// addendumMail is one firm's addendum email. The firm's link token is kept
// only as a hash, so no link can be written again: the firm opens its link
// from the invitation, where the addendum and its documents are listed.
// It names no other firm.
func addendumMail(project, firm string, linked bool, n store.AddendumNotice) string {
	var b strings.Builder
	words := reports.WordsFor(n.Request)
	fmt.Fprintf(&b, "%s,\n\n%s to the %s for %s on %s is attached. It forms part of the %s; acknowledge it in your %s by its number.\n\n",
		oneLine(firm), n.Title, words.Request, oneLine(n.PackageTitle), oneLine(project), words.Documents, words.One)
	switch {
	case n.Extended && n.ClosesAt != nil:
		fmt.Fprintf(&b, "The closing is extended. %s now close: %s (Sydney time).\n", words.Many, store.ClosingWords(*n.ClosesAt))
	case n.ClosesAt != nil:
		fmt.Fprintf(&b, "The closing is unchanged: %s (Sydney time).\n", store.ClosingWords(*n.ClosesAt))
	}
	where := "Download them from your " + words.One + " link: open it from the invitation email."
	if !linked {
		// Invited after Release, with no link yet: the PM sends one.
		where = "Ask the sender for your " + words.One + " link to download them."
	}
	switch {
	case len(n.DocumentIDs) > 0:
		fmt.Fprintf(&b, "\nIt issues %s, listed on the attached transmittal. %s\n", countOf(len(n.DocumentIDs), "document"), where)
	case linked:
		b.WriteString("\nIt is also on your " + words.One + " link page: open the link from the invitation email.\n")
	}
	return b.String()
}

// putAcknowledgement is the PM's tick, or untick, of one issued addendum on
// one tender. Through chat's operation it has Undo; on the screen the PM
// presses the chip again.
func putAcknowledgement(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "sub") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Addendum     string `json:"addendum"`
		Acknowledged *bool  `json:"acknowledged"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil || body.Acknowledged == nil || !uuidPattern.MatchString(body.Addendum) {
		http.Error(w, "addendum (its id) and acknowledged (true or false) are required", http.StatusBadRequest)
		return
	}
	t, err := deps.Store.SetAcknowledgement(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("sub"), body.Addendum, session.UserID, *body.Acknowledged, time.Now())
	if err != nil {
		addendumError(w, deps, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, t)
}

// getGuestAddendum serves an issued addendum's notice to a firm whose link
// is on that tender; anything else is 404.
func getGuestAddendum(w http.ResponseWriter, r *http.Request, deps Deps) {
	g, ok := guestGrant(w, r, deps, false)
	if !ok || !sameShare(w, r, g) {
		return
	}
	issue, n, err := deps.Store.GuestAddendumFile(r.Context(), g, r.PathValue("version"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		deps.Log.Printf("guest addendum download share=%s: %v", g.ID, err)
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	serveFile(w, r, deps, issue.ExportSHA256, "application/pdf", reports.AddendumTitle(n)+".pdf")
}
