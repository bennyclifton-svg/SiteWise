package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"sitewise/internal/consent"
	"sitewise/internal/delivery"
	"sitewise/internal/store"
)

func deliverySession(w http.ResponseWriter, r *http.Request, deps Deps, write bool) (store.Session, bool) {
	if write && !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return store.Session{}, false
	}
	session, ok := memberSession(w, r, deps)
	if !ok {
		return session, false
	}
	if !uuidPattern.MatchString(r.PathValue("id")) {
		http.Error(w, "not found", http.StatusNotFound)
		return session, false
	}
	if item := r.PathValue("item"); item != "" && !uuidPattern.MatchString(item) {
		http.Error(w, "not found", http.StatusNotFound)
		return session, false
	}
	if _, err := deps.Store.GetProject(r.Context(), session.OrgID, r.PathValue("id")); err != nil {
		deliveryError(w, err)
		return session, false
	}
	return session, true
}

func getDelivery(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, false)
	if !ok {
		return
	}
	q := store.RegisterQuery{Kind: r.URL.Query().Get("kind"), System: r.URL.Query().Get("system")}
	if q.Kind != "" && len(delivery.Statuses(q.Kind)) == 0 {
		http.Error(w, "unknown kind", http.StatusUnprocessableEntity)
		return
	}
	view, err := deps.Store.ReadRegister(r.Context(), session.OrgID, r.PathValue("id"), q, todaySydney())
	if err != nil {
		deliveryError(w, err)
		return
	}
	// SendOff is why the RFI sheet's Send is off, in the send route's own
	// words, so the button says so before it is pressed. Other refusals
	// (an unconfirmed email, the daily cap) come back when it is pressed.
	out := struct {
		store.RegisterView
		SendOff string `json:"send_off,omitempty"`
		// Parties is true where items can be addressed to people outside
		// the organisation and lodged with them.
		Parties bool `json:"parties,omitempty"`
	}{RegisterView: view, Parties: deps.Parties}
	if deps.Outbox == nil {
		out.SendOff = "Sending mail is not set up on this server."
	}
	writeJSON(w, http.StatusOK, out)
}

// putDeliverySettings sets the project's RFI response time
// (operation delivery.settings).
func putDeliverySettings(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	// Each term is optional: a field left out keeps its value and a null
	// clears it (back to SiteWise's default, or unknown for the date).
	var body map[string]json.RawMessage
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	patch, err := termsPatch(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := deps.Store.SetDeliveryTerms(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, patch); err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, body)
}

func postDelivery(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var input store.DeliveryInput
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &input); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.CreateDelivery(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, input)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusCreated, item)
}

func patchDelivery(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var patch store.DeliveryPatch
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &patch); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.PatchDelivery(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("item"), session.UserID, patch)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, item)
}

// postItemMessage writes a response on a register item:
// POST /projects/{id}/delivery/{item}/messages. With a result it is formal
// and sets the item's standing result in the same write. A response is
// frozen once written and is not undone; a later one supersedes it. It is
// the person's own act, so it is not a chat operation: chat opens the form
// filled in.
func postItemMessage(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var in store.ItemResponse
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.Respond(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("item"), store.Author{UserID: session.UserID}, in)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Parties {
		// The response is the press: each outside address it went to (the
		// ones named, or the raiser when none was) is sent the item's link.
		named := append(append([]string{}, in.To...), in.Cc...)
		if len(named) == 0 && len(item.Messages) == 0 {
			for _, a := range itemRaisers(r.Context(), deps, session.OrgID, r.PathValue("id"), item.ID) {
				named = append(named, a)
			}
		}
		if outside, err := deps.Store.AddMessageAddressees(r.Context(), session.OrgID, r.PathValue("id"), item.ID, session.UserID, named); err != nil {
			deps.Log.Printf("response addressees not recorded item=%s: %v", item.ID, err)
		} else if len(outside) > 0 {
			notifyItem(r.Context(), deps, session, r.PathValue("id"), item.ID, outside, "has responded on")
		}
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusCreated, item)
}

// itemRaisers are the outside addresses that raised an item.
func itemRaisers(ctx context.Context, deps Deps, org, project, item string) []string {
	items, err := deps.Store.ReadDelivery(ctx, org, project)
	if err != nil {
		return nil
	}
	var out []string
	for _, it := range items {
		if it.ID != item {
			continue
		}
		for _, a := range it.Addressees {
			if a.Role == "raiser" && a.Outside {
				out = append(out, a.Email)
			}
		}
	}
	return out
}

// postItemApproval records the principal's approval of a result the
// approval limit held: POST /projects/{id}/delivery/{item}/approve
// {version}. Only an owner of the organisation may record it.
func postItemApproval(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	session, ok := ownerSession(w, r, deps)
	if !ok {
		return
	}
	if !uuidPattern.MatchString(r.PathValue("id")) || !uuidPattern.MatchString(r.PathValue("item")) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var body struct {
		Version int64 `json:"version"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.ApproveHeld(r.Context(), session.OrgID, r.PathValue("id"), r.PathValue("item"), store.Author{UserID: session.UserID}, body.Version)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, item)
}

// postItemVariation adds a variation claim to the Cost Plan:
// POST /projects/{id}/delivery/{item}/variation {version, package, line}.
// It runs the Cost Plan's own variation add on the package's live contract
// and links the claim to it. Chat adds a variation with variations.add.
func postItemVariation(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Version int64   `json:"version"`
		Package string  `json:"package"`
		Line    *string `json:"line"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil || !uuidPattern.MatchString(body.Package) {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.AddClaimToCostPlan(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, r.PathValue("item"), body.Version, body.Package, body.Line, time.Now())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidVariation), errors.Is(err, store.ErrVariationNumber):
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, "That package has no live contract, so there is nothing to vary yet.", http.StatusUnprocessableEntity)
		default:
			deliveryError(w, err)
		}
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusCreated, item)
}

func deliveryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrVersionConflict):
		http.Error(w, "delivery record changed", http.StatusConflict)
	case errors.Is(err, store.ErrInvalidDelivery), errors.Is(err, store.ErrInvalidPackage):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	default:
		http.Error(w, "delivery operation failed", http.StatusInternalServerError)
	}
}

// postDeliveryImport is Read conditions: POST /projects/{id}/delivery/imports
// {document_id}, the one read route into the register. Go checks the
// document's stored text is a notice of determination and queues the
// background read; nothing here calls Jev while the PM waits. It is the
// operation delivery.read_notice, which chat prepares for the PM's click.
func postDeliveryImport(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		DocumentID string `json:"document_id"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil || !uuidPattern.MatchString(body.DocumentID) {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	project := r.PathValue("id")
	pages, err := deps.Store.ConsentDocument(r.Context(), session.OrgID, project, body.DocumentID)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if msg := consentRefusal(pages); msg != "" {
		http.Error(w, msg, http.StatusUnprocessableEntity)
		return
	}
	switch err := deps.Store.QueueConsent(r.Context(), session.OrgID, project, body.DocumentID, session.UserID); {
	case errors.Is(err, store.ErrConsentBusy):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "Wait for the document to finish filing.", http.StatusUnprocessableEntity)
		return
	case err != nil:
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"document_id": body.DocumentID, "status": "queued"})
}

// consentRefusal is why a document cannot be read for conditions, in one
// plain line, or "".
func consentRefusal(pages []store.SourcePage) string {
	if len(pages) == 0 {
		return "No text has been read from this document yet."
	}
	in := make([]consent.Page, len(pages))
	for i, p := range pages {
		in[i] = consent.Page{Page: p.Page, Text: p.Text}
	}
	if !consent.Detect(in) {
		return "No numbered conditions found"
	}
	if n := len(consent.Split(in).Conditions); n > consent.MaxConditions {
		return fmt.Sprintf("The notice has %d numbered conditions, more than %d; split the document.", n, consent.MaxConditions)
	}
	return ""
}
