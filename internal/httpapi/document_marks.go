package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"sitewise/internal/store"
)

// Comments on documents, the record (docs/plans/2026-12-05-document-comments.md,
// section 6): one document's marks, and a mark's create, edit and delete.
// PATCH with closed alone closes or reopens a sent comment (section 11).
// Every route is the session's org and the route's project; a document of
// another project or org is a 404, and a tender sealed until closing takes
// no marks. Nothing here calls Jev or the model.

// Budget paths (bench/budgets.json).
const (
	pathMarksRead  = "document_marks_read"
	pathMarksWrite = "document_marks_write"
)

func init() {
	routePaths["GET /projects/{id}/documents/{doc}/marks"] = pathMarksRead
	for _, route := range []string{"POST /projects/{id}/documents/{doc}/marks", "PATCH /projects/{id}/documents/{doc}/marks/{mark}", "DELETE /projects/{id}/documents/{doc}/marks/{mark}"} {
		routePaths[route] = pathMarksWrite
	}
}

var markRoutes = map[string]func(http.ResponseWriter, *http.Request, Deps){
	"GET /projects/{id}/documents/{doc}/marks":           getMarks,
	"POST /projects/{id}/documents/{doc}/marks":          postMark,
	"PATCH /projects/{id}/documents/{doc}/marks/{mark}":  patchMark,
	"DELETE /projects/{id}/documents/{doc}/marks/{mark}": deleteMark,
}

// markSession is the member's session on a project of their org, with the
// document's id (and the mark's, when the route has one) well formed.
func markSession(w http.ResponseWriter, r *http.Request, deps Deps, write bool) (store.Session, bool) {
	session, ok := deliverySession(w, r, deps, write)
	if !ok {
		return session, false
	}
	if !uuidPattern.MatchString(r.PathValue("doc")) {
		http.NotFound(w, r)
		return session, false
	}
	if mark := r.PathValue("mark"); mark != "" && !uuidPattern.MatchString(mark) {
		http.NotFound(w, r)
		return session, false
	}
	return session, true
}

type marksReply struct {
	Marks []store.DocumentMark `json:"marks"`
	// ReplyTo is where the document came from, as Send's To: the sender of
	// the message it arrived on, else its submission's firm. Read only
	// while it has unsent marks, for Send comments… to fill To.
	ReplyTo string `json:"reply_to,omitempty"`
}

func getMarks(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := markSession(w, r, deps, false)
	if !ok {
		return
	}
	project, doc := r.PathValue("id"), r.PathValue("doc")
	marks, err := deps.Store.DocumentMarks(r.Context(), session.OrgID, project, doc)
	if err != nil {
		markError(w, deps, err)
		return
	}
	reply := marksReply{Marks: marks}
	for _, m := range marks {
		if !m.Sent() {
			if reply.ReplyTo, err = documentsOrigin(r.Context(), deps, session.OrgID, project, []string{doc}); err != nil {
				markError(w, deps, err)
				return
			}
			break
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

func postMark(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := markSession(w, r, deps, true)
	if !ok {
		return
	}
	var in store.MarkInput
	if readProposalJSON(w, r, deps.MaxBodyBytes, &in) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	m, err := deps.Store.CreateMark(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, r.PathValue("doc"), in)
	if err != nil {
		markError(w, deps, err)
		return
	}
	marksWritten(deps, session)
	writeJSON(w, http.StatusCreated, m)
}

func patchMark(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := markSession(w, r, deps, true)
	if !ok {
		return
	}
	var in store.MarkEdit
	if readProposalJSON(w, r, deps.MaxBodyBytes, &in) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	var m store.DocumentMark
	var err error
	if in.Closed != nil && in.Body == nil && len(in.Shape) == 0 && in.Colour == nil && in.Report == nil {
		// Closing or reopening a sent comment, ticked on the next revision.
		m, err = deps.Store.CloseMark(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, r.PathValue("doc"), r.PathValue("mark"), in.Version, *in.Closed)
	} else {
		m, err = deps.Store.EditMark(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("doc"), r.PathValue("mark"), in)
	}
	if err != nil {
		markError(w, deps, err)
		return
	}
	marksWritten(deps, session)
	writeJSON(w, http.StatusOK, m)
}

// deleteMark takes an optional ?version=, so a tab holding an older copy
// of the mark is refused rather than removing what it has not seen.
func deleteMark(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := markSession(w, r, deps, true)
	if !ok {
		return
	}
	var version int64
	if v := r.URL.Query().Get("version"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			http.Error(w, "invalid version", http.StatusBadRequest)
			return
		}
		version = n
	}
	if err := deps.Store.DeleteMark(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("doc"), r.PathValue("mark"), version); err != nil {
		markError(w, deps, err)
		return
	}
	marksWritten(deps, session)
	w.WriteHeader(http.StatusNoContent)
}

func marksWritten(deps Deps, session store.Session) {
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
}

func markError(w http.ResponseWriter, deps Deps, err error) {
	if heldRefused(w, err) {
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrMarkSent):
		http.Error(w, store.ErrMarkSent.Error(), http.StatusConflict)
	case errors.Is(err, store.ErrVersionConflict):
		http.Error(w, "This comment changed since it was read. Read it again.", http.StatusConflict)
	case errors.Is(err, store.ErrInvalidMark):
		http.Error(w, store.MarkRefusal(err), http.StatusUnprocessableEntity)
	default:
		deps.Log.Printf("document marks: %v", err)
		http.Error(w, "the comment could not be saved", http.StatusInternalServerError)
	}
}
