package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"sitewise/internal/delivery"
	"sitewise/internal/store"
)

// Responses on register items (remaining slices, step A).

func find(t *testing.T, s *store.Store, id string) delivery.Item {
	t.Helper()
	view, err := s.ReadRegister(context.Background(), orgA, projectA, store.RegisterQuery{}, "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range view.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("item %s is not on the register", id)
	return delivery.Item{}
}

func TestRespondLatestResultStands(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	eot, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("eot_claim", "Rain, week 46", `{"received_on":"2026-11-23","days_claimed":5}`))
	if err != nil {
		t.Fatal(err)
	}
	me := store.Author{UserID: userA}
	// A reply is correspondence: the item does not move.
	after, err := s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Body: "Please send the site diary.", To: []string{"Builder <Site@Builder.example>"}})
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != eot.Version || after.Status != "open" {
		t.Fatalf("a reply moved the item: v%d %s", after.Version, after.Status)
	}
	// A formal response decides: two of five days, with reasons.
	after, err = s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Version: eot.Version, Body: "Two days were critical.",
		Result: json.RawMessage(`{"outcome":"granted_in_part","days_granted":2,"reasons":"","assessed_on":null}`)})
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "assessed" || delivery.DaysGranted(after.Content) != 2 {
		t.Fatalf("status %s, %d days", after.Status, delivery.DaysGranted(after.Content))
	}
	if r := delivery.EOT(after.Content).Result; r.Reasons != "Two days were critical." || r.AssessedOn == nil {
		t.Fatalf("the response's words are the reasons, dated: %+v", r)
	}
	// A stale version is refused and writes no message.
	if _, err := s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Version: eot.Version, Body: "x",
		Result: json.RawMessage(`{"outcome":"granted","days_granted":5}`)}); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale formal response: %v", err)
	}
	// The kind's own rules hold: granted in part needs fewer days than claimed.
	if _, err := s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Version: after.Version,
		Result: json.RawMessage(`{"outcome":"granted_in_part","days_granted":5,"reasons":"r"}`)}); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("a bad result was taken: %v", err)
	}
	// A later formal response supersedes the first; the latest stands.
	after, err = s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Version: after.Version, Body: "On review, all five.",
		Result: json.RawMessage(`{"outcome":"granted","days_granted":5}`)})
	if err != nil {
		t.Fatal(err)
	}
	got := find(t, s, eot.ID)
	if len(got.Messages) != 3 {
		t.Fatalf("%d messages, want 3", len(got.Messages))
	}
	reply, first, second := got.Messages[0], got.Messages[1], got.Messages[2]
	if reply.Formal || reply.Superseded || len(reply.To) != 1 || reply.To[0] != "site@builder.example" || reply.Side != "host" {
		t.Fatalf("reply %+v", reply)
	}
	if !first.Formal || !first.Superseded || !second.Formal || second.Superseded {
		t.Fatalf("superseded marks: first %v, second %v", first.Superseded, second.Superseded)
	}
	if delivery.DaysGranted(got.Content) != 5 || got.LastActivity == "" {
		t.Fatalf("standing result %d days, last activity %q", delivery.DaysGranted(got.Content), got.LastActivity)
	}
	// Another organisation cannot respond, and a withdrawn item takes none.
	if _, err := s.Respond(ctx, orgB, projectA, eot.ID, store.Author{UserID: userA}, store.ItemResponse{Body: "x"}); err == nil {
		t.Fatal("another organisation responded")
	}
	withdrawn := "withdrawn"
	if _, err := s.PatchDelivery(ctx, orgA, projectA, eot.ID, userA, store.DeliveryPatch{Patch: delivery.Patch{Version: after.Version, Status: &withdrawn}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Respond(ctx, orgA, projectA, eot.ID, me, store.ItemResponse{Body: "x"}); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("a withdrawn item took a response: %v", err)
	}
}

func TestRespondAnswersAnRFIAndALetter(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	me := store.Author{UserID: userA}
	rfi, err := s.CreateDelivery(ctx, orgA, projectA, userA, rfiInput("Which membrane", ""))
	if err != nil {
		t.Fatal(err)
	}
	open := "open"
	if rfi, err = s.PatchDelivery(ctx, orgA, projectA, rfi.ID, userA, store.DeliveryPatch{Patch: delivery.Patch{Version: rfi.Version, Status: &open}}); err != nil {
		t.Fatal(err)
	}
	after, err := s.Respond(ctx, orgA, projectA, rfi.ID, me, store.ItemResponse{Version: rfi.Version, Body: "Use the sheet membrane.", From: "The architect",
		Result: json.RawMessage(`{"outcome":"answered"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "answered" || delivery.RFI(after.Content).Answer != "Use the sheet membrane." || after.ActualDate == nil {
		t.Fatalf("RFI %s, answer %q, answered on %v", after.Status, delivery.RFI(after.Content).Answer, after.ActualDate)
	}
	if m := find(t, s, rfi.ID).Messages; len(m) != 1 || m[0].RecordedFor != "The architect" {
		t.Fatalf("messages %+v", m)
	}
	// A notice of delay takes replies but no result.
	nod, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("delay_notice", "Rain", `{"received_on":"2026-11-16"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Respond(ctx, orgA, projectA, nod.ID, me, store.ItemResponse{Version: nod.Version, Result: json.RawMessage(`{"outcome":"answered"}`)}); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("a notice took a result: %v", err)
	}
	if _, err := s.Respond(ctx, orgA, projectA, nod.ID, me, store.ItemResponse{Body: "Noted."}); err != nil {
		t.Fatal(err)
	}
	// An empty reply and a bad address are refused.
	if _, err := s.Respond(ctx, orgA, projectA, nod.ID, me, store.ItemResponse{Body: "  "}); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("empty reply: %v", err)
	}
	if _, err := s.Respond(ctx, orgA, projectA, nod.ID, me, store.ItemResponse{Body: "x", To: []string{"not an address"}}); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("bad address: %v", err)
	}
}

func TestVariationClaimHeldAboveTheLimit(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	me := store.Author{UserID: userA}
	limit := int64(1_000_000) // $10,000
	if err := s.SetDeliveryTerms(ctx, orgA, projectA, userA, store.TermsPatch{ApprovalLimit: store.Optional[int64]{Present: true, Value: &limit}}); err != nil {
		t.Fatal(err)
	}
	vc, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("variation_claim", "Rock excavation", `{"received_on":"2026-11-23","claimed_cents":2500000,"days_claimed":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if vc.Number == nil || delivery.Label(vc.Kind, *vc.Number) != "VC-1" {
		t.Fatalf("numbered %v", vc.Number)
	}
	ins, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("instruction", "Use the eastern gate", `{"direction":"out"}`))
	if err != nil || ins.Number == nil || delivery.Label(ins.Kind, *ins.Number) != "INS-1" {
		t.Fatalf("instruction %v %v", ins.Number, err)
	}
	// Approved under the limit stands at once.
	under, err := s.Respond(ctx, orgA, projectA, vc.ID, me, store.ItemResponse{Version: vc.Version, Body: "Only the first cut.",
		Result: json.RawMessage(`{"outcome":"approved","approved_cents":900000}`)})
	if err != nil {
		t.Fatal(err)
	}
	if under.Status != "assessed" || delivery.VariationClaim(under.Content).Result.Held {
		t.Fatalf("under the limit: %s held=%v", under.Status, delivery.VariationClaim(under.Content).Result.Held)
	}
	// Above it, the result waits for the principal and the claim stays open.
	// The caller cannot say otherwise.
	held, err := s.Respond(ctx, orgA, projectA, vc.ID, me, store.ItemResponse{Version: under.Version, Body: "As claimed.",
		Result: json.RawMessage(`{"outcome":"approved","approved_cents":2500000,"held":false,"approved_by":"me"}`)})
	if err != nil {
		t.Fatal(err)
	}
	r := delivery.VariationClaim(held.Content).Result
	if held.Status != "open" || !r.Held || r.ApprovedBy != "" || r.Decided() {
		t.Fatalf("above the limit: %s %+v", held.Status, r)
	}
	if got := find(t, s, vc.ID); got.With != "Principal" {
		t.Fatalf("with %q", got.With)
	}
	// Approval is under the item's version, and then the result stands.
	if _, err := s.ApproveHeld(ctx, orgA, projectA, vc.ID, me, held.Version-1); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale approval: %v", err)
	}
	approved, err := s.ApproveHeld(ctx, orgA, projectA, vc.ID, me, held.Version)
	if err != nil {
		t.Fatal(err)
	}
	r = delivery.VariationClaim(approved.Content).Result
	if approved.Status != "assessed" || r.Held || r.ApprovedBy == "" || r.ApprovedOn == nil {
		t.Fatalf("approved: %s %+v", approved.Status, r)
	}
	// A later edit that keeps the amount keeps the approval; a new amount
	// above the limit is held again.
	title := "Rock excavation, grid C"
	kept, err := s.PatchDelivery(ctx, orgA, projectA, vc.ID, userA, store.DeliveryPatch{Patch: delivery.Patch{Version: approved.Version, Title: &title}})
	if err != nil {
		t.Fatal(err)
	}
	if r := delivery.VariationClaim(kept.Content).Result; r.Held || r.ApprovedBy == "" || kept.Status != "assessed" {
		t.Fatalf("an edit lost the approval: %s %+v", kept.Status, r)
	}
	again, err := s.Respond(ctx, orgA, projectA, vc.ID, me, store.ItemResponse{Version: kept.Version, Body: "Plus the second cut.",
		Result: json.RawMessage(`{"outcome":"approved","approved_cents":3000000}`)})
	if err != nil {
		t.Fatal(err)
	}
	if r := delivery.VariationClaim(again.Content).Result; !r.Held || again.Status != "open" {
		t.Fatalf("a new amount was not held: %s %+v", again.Status, r)
	}
	// Nothing to approve on an item that is not held.
	if _, err := s.ApproveHeld(ctx, orgA, projectA, ins.ID, me, ins.Version); !errors.Is(err, store.ErrInvalidDelivery) {
		t.Fatalf("approved an instruction: %v", err)
	}
}

// Step B: Send carries any correspondence item, not only an RFI.
func TestSendCarriesCorrespondenceItems(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	eot, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("eot_claim", "Wet weather", `{"direction":"out","received_on":"2026-11-23"}`))
	if err != nil {
		t.Fatal(err)
	}
	if n, title, err := s.RFIToSend(ctx, orgA, projectA, eot.ID); err != nil || n != 1 || title != "Wet weather" {
		t.Fatalf("an EOT claim to send: %d %q %v", n, title, err)
	}
	risk, err := s.CreateDelivery(ctx, orgA, projectA, userA, claimInput("risk", "Rock", `{"likelihood":"","consequence":""}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RFIToSend(ctx, orgA, projectA, risk.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a risk was sendable: %v", err)
	}
	if _, _, err := s.RFIToSend(ctx, orgB, projectA, eot.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another organisation's item was sendable: %v", err)
	}
}
