package httpapi

import (
	"errors"
	"net/http"
	"time"

	"sitewise/internal/store"
)

// A firm's question from its link page (tender plan slice 4, decision D3;
// 5.3). It is a guest route: it reads only the guest cookie, and the
// package and the firm come from the grant, never from the request. The
// question is plain text, kept and shown as text. It lands on the register
// as a tender query with the server's time. It calls neither Jev nor the
// model, and sends nothing: the PM answers it in an addendum.

const (
	pathGuestQuestion = "guest_question"
	// guestQuestionHour is how many questions one link may ask an hour; the
	// lifetime cap is store.GuestQuestionLifetime.
	guestQuestionHour = 10
	// guestQuestionBody bounds the request: 2,000 characters of any script,
	// each up to 12 bytes once escaped as JSON, with room to spare.
	guestQuestionBody = 32 << 10
)

func init() {
	guestRoutes["POST /guest/question"] = postGuestQuestion
	routePaths["POST /guest/question"] = pathGuestQuestion
}

func postGuestQuestion(w http.ResponseWriter, r *http.Request, deps Deps) {
	g, ok := guestGrant(w, r, deps, true)
	if !ok || !sameShare(w, r, g) {
		return
	}
	if g.Kind != store.GuestPackage {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Question string `json:"question"`
	}
	if err := readJSON(w, r, guestQuestionBody, &body); err != nil {
		http.Error(w, "Type your question, up to 2,000 characters.", http.StatusBadRequest)
		return
	}
	question, fits := store.CleanQuestion(body.Question)
	if !fits {
		http.Error(w, "Type your question, up to 2,000 characters.", http.StatusUnprocessableEntity)
		return
	}
	if !deps.limits.allow("guest-question:"+g.ID, guestQuestionHour, time.Hour) {
		w.Header().Set("Retry-After", "3600")
		http.Error(w, "That is a lot of questions for one link. Wait an hour and try again.", http.StatusTooManyRequests)
		return
	}
	asked, err := deps.Store.AskGuestQuestion(r.Context(), g, question, time.Now())
	var refused store.QueryRefused
	switch {
	case errors.Is(err, store.ErrGuestGone):
		guestGone(w, deps)
		return
	case errors.As(err, &refused):
		http.Error(w, refused.Words, http.StatusConflict)
		return
	case errors.Is(err, store.ErrInvalidInput):
		http.Error(w, "Type your question, up to 2,000 characters.", http.StatusUnprocessableEntity)
		return
	case err != nil:
		deps.Log.Printf("guest question share=%s: %v", g.ID, err)
		http.Error(w, "Your question was not sent. Try again.", http.StatusInternalServerError)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(g.OrgID)
	}
	writeJSON(w, http.StatusCreated, asked)
}
