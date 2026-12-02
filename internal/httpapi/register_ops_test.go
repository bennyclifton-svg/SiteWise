package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"sitewise/internal/delivery"
)

// The register's operations: each screen action through POST /ops has one Undo; accepting an
// answer from chat waits for the PM's click.
func TestRegisterOperationsApplyWithUndo(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Register ops")
	base := "/api/projects/" + project + "/delivery"
	added := m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Basement wall waterproofing", "question": "Which membrane?", "raised_on": "2026-11-20", "system": "substructure"}))
	if added.Undo.Kind != "change" || added.ChangeID == "" {
		t.Fatalf("add not undoable %+v", added)
	}
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	m.getJSON(t, base, &view)
	if len(view.Items) != 1 || *view.Items[0].Number != 1 || delivery.RFI(view.Items[0].Content).Question != "Which membrane?" || *view.Items[0].TargetDate != "2026-11-27" {
		t.Fatalf("added %+v", view.Items)
	}
	// Three edits by RFI number in one batch, undone as one change.
	before := withoutVersions(t, m, base)
	batch := m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.edit", map[string]any{"item": "RFI-001", "status": "open"}),
		op("delivery.edit", map[string]any{"item": "RFI 1", "owner_text": "Structural Co"}),
		op("delivery.edit", map[string]any{"item": "rfi-001", "system": "envelope"}))
	m.getJSON(t, base, &view)
	if view.Items[0].Status != "open" || view.Items[0].With != "Structural Co" || view.Items[0].SystemID != "envelope" {
		t.Fatalf("edited %+v", view.Items[0])
	}
	m.undo(t, project, batch.ChangeID, http.StatusOK)
	if after := withoutVersions(t, m, base); !reflect.DeepEqual(before, after) {
		t.Fatalf("undo did not put the row back:\n%v\n%v", before, after)
	}
	// The response time is an operation with Undo too.
	set := m.ops(t, project, "delivery", http.StatusOK, op("delivery.settings", map[string]any{"rfi_response_days": 10}))
	m.undo(t, project, set.ChangeID, http.StatusOK)
	var settings struct {
		ResponseDays    int  `json:"response_days"`
		ResponseTypical bool `json:"response_typical"`
	}
	m.getJSON(t, base, &settings)
	if settings.ResponseDays != 5 || !settings.ResponseTypical {
		t.Fatalf("settings after undo %+v", settings)
	}
	// Accepting from the operations call is the PM's to confirm.
	refused := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.accept", map[string]any{"item": "RFI-001", "reading": "00000000"}))
	if !refused.NeedsClick {
		t.Fatalf("accept did not wait for a click %+v", refused)
	}
	// A raised date hidden in details is refused, so chat's figure check sees every date.
	hidden := m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "rfi", "title": "Hidden", "details": map[string]any{"raised_on": "2026-11-20"}}))
	if hidden.Field != "details" {
		t.Fatalf("hidden date %+v", hidden)
	}
	m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "RFI-009", "status": "closed"}))
	if a.jevHits.Load() != 0 {
		t.Fatal("a register operation called Jev")
	}
}

// Remaining slices, steps A and B: a variation claim's amount is given in
// dollars and kept in cents; "another like" copies words and never dates or
// figures; the next item of a kind takes who it is from and to from the
// last; a response is not an operation and has no Undo.
func TestRegisterClaimsLikeAndRespond(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Register like")
	base := "/api/projects/" + project + "/delivery"
	var view struct {
		Items              []delivery.Item `json:"items"`
		ApprovalLimitCents *int64          `json:"approval_limit_cents"`
	}
	byLabel := func(label string) delivery.Item {
		t.Helper()
		m.getJSON(t, base, &view)
		for _, it := range view.Items {
			if it.Number != nil && delivery.Label(it.Kind, *it.Number) == label {
				return it
			}
		}
		t.Fatalf("%s is not on the register", label)
		return delivery.Item{}
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "delay_notice", "title": "Rain, week 46", "raised_by": "Acme Builders",
		"received_on": "2026-11-16", "delay_from": "2026-11-12", "cause": "Rain stopped the slab pour."}))
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"like": "NOD-1", "received_on": "2026-11-23"}))
	nod := byLabel("NOD-2")
	d := delivery.DelayNotice(nod.Content)
	if nod.Title != "Rain, week 46" || d.RaisedBy != "Acme Builders" || d.Cause != "Rain stopped the slab pour." || d.DelayFrom != nil || *d.ReceivedOn != "2026-11-23" {
		t.Fatalf("another like NOD-1: %q %+v", nod.Title, d)
	}
	// A different kind cannot be "like" it.
	m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"like": "NOD-1", "kind": "letter"}))
	// The next EOT claim has no earlier one to take from; the one after
	// takes who it is from.
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "First", "raised_by": "Acme Builders", "received_on": "2026-11-23", "days_claimed": 5}))
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Second", "received_on": "2026-11-24"}))
	if e := delivery.EOT(byLabel("EOT-2").Content); e.RaisedBy != "Acme Builders" || e.DaysClaimed != nil {
		t.Fatalf("the next EOT claim: %+v", e)
	}
	// A variation claim: dollars in, cents kept; the limit in dollars too.
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.settings", map[string]any{"approval_limit": "10,000"}))
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "variation_claim", "title": "Rock", "claimed": "25000.50", "description": "Rock in the footings."}))
	vc := byLabel("VC-1")
	if c := delivery.VariationClaim(vc.Content); c.ClaimedCents == nil || *c.ClaimedCents != 2500050 || c.Description != "Rock in the footings." {
		t.Fatalf("variation claim %+v", c)
	}
	if view.ApprovalLimitCents == nil || *view.ApprovalLimitCents != 1000000 {
		t.Fatalf("approval limit %v", view.ApprovalLimitCents)
	}
	m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "variation_claim", "title": "Hidden", "details": map[string]any{"claimed_cents": 5}}))
	// Chat may record a result with Undo; above the limit Go holds it.
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "VC-1", "outcome": "approved", "approved": "25000.50", "status": "assessed"}))
	held := byLabel("VC-1")
	if r := delivery.VariationClaim(held.Content).Result; held.Status != "open" || r == nil || !r.Held || held.With != "Principal" {
		t.Fatalf("held: %s %+v with %q", held.Status, r, held.With)
	}
	// A response is the person's own press: the route, not an operation.
	// A member records a reply; an owner (this test's member owns its
	// organisation) records the approval, and the result then stands.
	var item delivery.Item
	reply, _ := json.Marshal(map[string]any{"body": "Send the dockets."})
	m.call(t, http.MethodPost, base+"/"+held.ID+"/messages", reply, http.StatusCreated, &item)
	if got := byLabel("VC-1"); len(got.Messages) != 1 || got.Messages[0].Body != "Send the dockets." || got.Version != held.Version {
		t.Fatalf("reply: %+v", got.Messages)
	}
	approve, _ := json.Marshal(map[string]any{"version": held.Version})
	m.call(t, http.MethodPost, base+"/"+held.ID+"/approve", approve, http.StatusOK, &item)
	if r := delivery.VariationClaim(item.Content).Result; item.Status != "assessed" || r.Held || r.ApprovedBy == "" {
		t.Fatalf("approved: %s %+v", item.Status, r)
	}
	// The EOT that carries the variation's time points back at it.
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Rock, time", "received_on": "2026-11-24", "details": map[string]any{"variation_item_id": held.ID}}))
	m.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Bad link", "details": map[string]any{"variation_item_id": nod.ID}}))
	// A caller cannot say an item was sent: the link is Go's.
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "NOD-2", "details": map[string]any{"sent_message_id": newUUID(t)}}))
	if delivery.SentMessage(byLabel("NOD-2").Content) != "" {
		t.Fatal("a typed sent message was kept")
	}
	if a.jevHits.Load() != 0 {
		t.Fatal("a register write called Jev")
	}
}

// Step C: one item exports as a PDF with its thread; another organisation
// cannot read it.
func TestRegisterItemExport(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Register export")
	base := "/api/projects/" + project + "/delivery"
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Rain, week 46", "raised_by": "Acme Builders",
		"received_on": "2026-11-23", "days_claimed": 5, "cause": "Rain stopped the slab pour."}))
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	m.getJSON(t, base, &view)
	id := view.Items[0].ID
	body, _ := json.Marshal(map[string]any{"version": view.Items[0].Version, "body": "Two days were critical.", "result": map[string]any{"outcome": "granted_in_part", "days_granted": 2}})
	m.call(t, http.MethodPost, base+"/"+id+"/messages", body, http.StatusCreated, nil)
	resp := m.do(t, http.MethodGet, base+"/"+id+"/export?format=pdf", nil)
	defer resp.Body.Close()
	pdf, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 1000 {
		t.Fatalf("export = %d %s, %d bytes", resp.StatusCode, resp.Header.Get("Content-Type"), len(pdf))
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "EOT-1") {
		t.Fatalf("file name %q", cd)
	}
	if got := m.status(t, http.MethodGet, base+"/"+id+"/export?format=docx", nil); got != http.StatusBadRequest {
		t.Fatalf("docx = %d", got)
	}
	if got := m.status(t, http.MethodGet, base+"/"+newUUID(t)+"/export", nil); got != http.StatusNotFound {
		t.Fatalf("unknown item = %d", got)
	}
	other := a.member(t, newUUID(t))
	if got := other.status(t, http.MethodGet, base+"/"+id+"/export", nil); got != http.StatusNotFound {
		t.Fatalf("another organisation's export = %d", got)
	}
}
