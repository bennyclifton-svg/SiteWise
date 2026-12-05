package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
	"sitewise/internal/store"
)

// One register item's words for chat (plan 2026-12-05-document-comments,
// section 9): read delivery with item. The list read gives columns only;
// drafting a reply needs the question, who raised it, every response and the
// documents, which passages can then read by id. Go prints what the record
// holds and nothing more. An item the host did not raise is another party's
// words, title and all, so a turn that read one prepares its changes for the
// PM's click.

// itemWordFields are the details that hold an item's own words, in the order
// a reader wants them, with the label each is printed under.
var itemWordFields = []struct{ key, label string }{
	{"question", "Question"}, {"body", "Words"}, {"cause", "Cause"}, {"description", "Description"},
	{"heading", "Heading"}, {"text", "Words"}, {"notice", "Notice"}, {"answer", "Answer recorded"},
}

// readRegisterItem prints one item of this project's register by its id,
// short id or number (RFI-003, EOT-2, condition 14).
func readRegisterItem(ctx context.Context, d Deps, who opActor, project, ref string, r *reader) error {
	var it delivery.Item
	var err error
	if conditionRef.MatchString(ref) {
		it, err = conditionItem(ctx, d, who, project, ref)
	} else {
		it, err = registerItem(ctx, d, who, project, ref)
	}
	if err != nil {
		return err
	}
	var details map[string]any
	_ = json.Unmarshal(it.Details, &details)
	text := func(key string) string { return strings.TrimSpace(fieldText(details, key)) }

	head := itemWords(it)
	if it.Kind == "condition" {
		head = "Condition " + text("number") + " " + it.Title
	}
	r.line("%s%s (%s). Status %s.", r.id(it.ID), strings.TrimSpace(head), kindWords[it.Kind], strings.ReplaceAll(it.Status, "_", " "))
	raised := delivery.Raised(it.Content)
	switch {
	case raised:
		r.line("Raised by you and lodged with %s.", orDash(it.OwnerText))
	case claimKind(it.Kind):
		r.line("Received from another party.")
	}
	if by := text("raised_by"); by != "" {
		r.line("From: %s.", by)
	}
	if it.RaisedBy != "" {
		r.line("Added to the register by %s.", it.RaisedBy)
	}
	if it.With != "" {
		r.line("With: %s.", it.With)
	}
	for _, k := range []struct{ key, label string }{{"raised_on", "Raised on"}, {"received_on", "Received on"}, {"asked_on", "Asked on"}} {
		if v := text(k.key); v != "" {
			r.line("%s %s.", k.label, v)
		}
	}
	if it.TargetDate != nil && *it.TargetDate != "" {
		r.line("Response due %s (worked out by SiteWise).", *it.TargetDate)
	}
	if ref := text("ref"); ref != "" {
		r.line("Their reference: %s.", ref)
	}
	// The item's own words: another party's unless the host raised it.
	wrote := false
	for _, f := range itemWordFields {
		if v := text(f.key); v != "" {
			r.line("%s: %s", f.label, v)
			wrote = true
		}
	}
	// An item the host did not raise is another party's whatever was
	// printed: its title, From, their reference and a condition's heading
	// come from outside too (independent review, 6 December 2026).
	if !raised {
		r.outside = "a register item's words from another party"
	}
	if !wrote {
		r.line("The item holds no words beyond its title.")
	}
	if m := text("message_id"); m != "" {
		r.line("It arrived on message %s (the messages tool reads it).", shortID(m))
	}

	if len(it.Messages) == 0 {
		r.line("No responses yet.")
	} else {
		r.line("Responses, oldest first:")
	}
	for i, m := range it.Messages {
		speaker := m.Author
		if m.RecordedFor != "" {
			speaker = m.RecordedFor + " (recorded by " + m.Author + ")"
		}
		side := "your organisation"
		if m.Side != "host" || m.RecordedFor != "" {
			side = "another party"
			if strings.TrimSpace(m.Body) != "" {
				r.outside = "a register item's words from another party"
			}
		}
		at := m.At
		if when, err := time.Parse(time.RFC3339Nano, m.At); err == nil {
			at = when.In(sydneyLocation()).Format("2006-01-02 15:04")
		}
		line := fmt.Sprintf("  %d. %s, %s, %s", i+1, speaker, side, at)
		if res := itemResultWords(m.Result); res != "" {
			line += "; result: " + res
		}
		if m.Superseded {
			line += "; superseded"
		}
		r.line("%s:", line)
		if body := strings.TrimSpace(m.Body); body != "" {
			r.line("     %s", body)
		}
	}

	docs, err := itemDocuments(ctx, d, who, project, it)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		r.line("No documents are attached to it.")
		return nil
	}
	r.line("Documents (passages reads each by its id):")
	for _, doc := range docs {
		r.line("  %s%s (%s)", r.id(doc.view.ID), markDocName(doc.view, documentName(doc.view)), doc.why)
	}
	// The titles are what someone filed under; as in the register's read.
	if r.outside == "" {
		r.outside = "the titles of filed documents"
	}
	return nil
}

// itemDocument is a filed document an item names, and why.
type itemDocument struct {
	view store.DocumentView
	why  string
}

// itemDocuments are the documents an item names: those attached to it (its
// sources), an RFI's answer documents, a condition's evidence and each
// response's documents. Each is this project's and filed; a document
// deleted since, or a sealed tender, is left out.
func itemDocuments(ctx context.Context, d Deps, who opActor, project string, it delivery.Item) ([]itemDocument, error) {
	views, err := chatDocumentViews(ctx, d, who.OrgID, project)
	if err != nil {
		return nil, err
	}
	byID := map[string]store.DocumentView{}
	for _, v := range views {
		byID[v.ID] = v
	}
	var out []itemDocument
	seen := map[string]bool{}
	add := func(id, why string) {
		v, ok := byID[id]
		if !ok || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, itemDocument{v, why})
	}
	var p struct {
		Sources []struct {
			DocumentID string `json:"document_id"`
		} `json:"sources"`
	}
	_ = json.Unmarshal(it.Provenance, &p)
	for _, s := range p.Sources {
		add(s.DocumentID, "attached")
	}
	var details struct {
		AnswerDocuments []string `json:"answer_documents"`
		Evidence        []struct {
			DocumentID string `json:"document_id"`
		} `json:"evidence"`
	}
	_ = json.Unmarshal(it.Details, &details)
	for _, id := range details.AnswerDocuments {
		add(id, "its answer")
	}
	for _, e := range details.Evidence {
		add(e.DocumentID, "evidence")
	}
	for i, m := range it.Messages {
		for _, doc := range m.Documents {
			add(doc.ID, fmt.Sprintf("with response %d", i+1))
		}
	}
	return out, nil
}

// itemResultWords is what a formal response decided, in words; the figures
// are the record's own.
func itemResultWords(raw json.RawMessage) string {
	var r struct {
		Outcome       string `json:"outcome"`
		DaysGranted   *int   `json:"days_granted"`
		ApprovedCents *int64 `json:"approved_cents"`
		Held          bool   `json:"held"`
		Reasons       string `json:"reasons"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &r) != nil || r.Outcome == "" {
		return ""
	}
	out := strings.ReplaceAll(r.Outcome, "_", " ")
	if r.DaysGranted != nil {
		out += fmt.Sprintf(", %d days granted", *r.DaysGranted)
	}
	if r.ApprovedCents != nil {
		out += ", approved at $" + invoices.DisplayCents(*r.ApprovedCents)
		if r.Held {
			out += ", waiting for the principal"
		}
	}
	if s := strings.TrimSpace(r.Reasons); s != "" {
		out += "; reasons: " + s
	}
	return out
}
