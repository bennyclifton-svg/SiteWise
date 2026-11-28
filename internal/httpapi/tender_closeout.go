package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"sitewise/internal/reports/render"
	"sitewise/internal/store"
)

// Close out, slice 5 of the tender plan (docs/plans/2026-11-26-tender-
// management.md): the close-out letters after award, the award letter
// queued first (D10), and the tender record PDF. A clarification goes
// through Send (postTransmittal with package_id and firm_id). None calls
// Jev or the model. Sending is the PM's press: chat opens the close-out
// dialog and Send filled in, and never presses either (ops_routes.go).

const (
	// pathTenderCloseOut: every close-out letter of a package, press to the
	// 202, held to 2 × transmittal_send for 8 letters, as Release is.
	pathTenderCloseOut = "tender_close_out"
	// pathTenderRecord: the tender record PDF, 8 firms, 6 addenda and 40
	// queries.
	pathTenderRecord = "tender_record"
)

func init() {
	tenderRoutes["POST /projects/{id}/packages/{pkg}/tender/close-out"] = postCloseOut
	tenderRoutes["GET /projects/{id}/packages/{pkg}/tender/record"] = getTenderRecord
	routePaths["POST /projects/{id}/packages/{pkg}/tender/close-out"] = pathTenderCloseOut
	routePaths["GET /projects/{id}/packages/{pkg}/tender/record"] = pathTenderRecord
}

func closeOutError(w http.ResponseWriter, deps Deps, err error) {
	var refused store.CloseOutRefused
	switch {
	case errors.As(err, &refused):
		http.Error(w, refused.Words, http.StatusUnprocessableEntity)
	case errors.Is(err, store.ErrCloseOutNotAwarded):
		http.Error(w, "Close-out letters go once the package is awarded.", http.StatusConflict)
	case errors.Is(err, store.ErrCloseOutSent):
		http.Error(w, "Every close-out letter has been sent. A letter is never sent twice; write to a firm through Send.", http.StatusConflict)
	case errors.Is(err, store.ErrConflict):
		http.Error(w, "The letters changed while the dialog was open. The sheet has been refreshed; nothing was sent.", http.StatusConflict)
	default:
		tenderError(w, deps, err)
	}
}

// postCloseOut is the PM's press of Send in the close-out dialog: every
// letter still to send, each with the PM's wording ({letters: [{firm_id,
// body}]}), the award letter first, each To that firm alone and Cc the PM,
// in one transaction or none.
func postCloseOut(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Letters []store.CloseOutWrite `json:"letters"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil || len(body.Letters) == 0 || len(body.Letters) > 200 {
		http.Error(w, "Give letters as [{firm_id, body}].", http.StatusBadRequest)
		return
	}
	for _, l := range body.Letters {
		if !uuidPattern.MatchString(l.FirmID) {
			http.Error(w, "Give letters as [{firm_id, body}].", http.StatusBadRequest)
			return
		}
	}
	project := r.PathValue("id")
	sender, err := newOutboundSender(r.Context(), deps, session, project)
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	// Each letter is the PM's wording as sent, with no sheet: a letter
	// carries no documents. The store sets each message's package (the
	// tender's, a group's when combined) before its checks.
	build := func(_ string, letters []store.CloseOutLetter) ([]store.Outbound, error) {
		out := make([]store.Outbound, 0, len(letters))
		for _, l := range letters {
			msg, err := sender.prepare(store.Outbound{To: []string{l.Email}, Subject: l.Subject, Body: l.Body, FirmID: l.FirmID}, false, "")
			if err != nil {
				return nil, err
			}
			out = append(out, msg)
		}
		return out, nil
	}
	ms, err := deps.Store.SendCloseOutLetters(r.Context(), session.OrgID, project, r.PathValue("pkg"), session.UserID, body.Letters, time.Now(), build)
	sender.finish()
	if err != nil {
		closeOutError(w, deps, err)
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
	writeJSON(w, http.StatusAccepted, struct {
		Messages []store.MailMessage `json:"messages"`
	}{ms})
}

// getTenderRecord downloads the tender record PDF, printed now from the
// records. Refused while figures are held: it lists every lodgement.
func getTenderRecord(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !pathIDs(w, r, "pkg") {
		return
	}
	session, ok := deliverySession(w, r, deps, false)
	if !ok {
		return
	}
	snap, err := deps.Store.TenderRecord(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("pkg"), time.Now())
	if err != nil {
		tenderError(w, deps, err)
		return
	}
	pdf, err := render.PDFUnlimited(snap)
	if errors.Is(err, render.ErrContent) {
		http.Error(w, "The tender record could not be printed: "+strings.TrimPrefix(err.Error(), render.ErrContent.Error()+": ")+".", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		readFailed(w, deps, "tender record", err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": cleanFileTitle(snap.Title) + ".pdf"}))
	_, _ = w.Write(pdf.PDF)
}
