package httpapi_test

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"sitewise/internal/store"
)

// Two fixes from the owner's own exchange of 5 December 2026. "Send a
// message to x with the files", then "you come up with the heading", was
// refused for an address the PM had typed one message earlier. And a reply
// carried the question's own email back to its sender instead of the
// report its answer quoted.

// lastToolResult is the text the model was last given back by a tool.
func lastToolResult(m *scriptModel) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.sent[len(m.sent)-1]
	return string(c.History[len(c.History)-1])
}

// An address the PM typed in an earlier message of the same conversation is
// the PM's choice; in another conversation, where nobody typed it, it is
// refused.
func TestChatSendKeepsAnAddressFromAnEarlierMessage(t *testing.T) {
	p := newPlanFixture(t)
	doc := p.doc(t, p.m, p.project, "Stormwater report.pdf", "SWM-001", "A", []byte("%PDF-1.4 stormwater"))
	send := func() map[string]any {
		return op("mail.send", map[string]any{"to": "jo@builder.example", "subject": "Stormwater report",
			"note": "Attached is the stormwater report.", "documents": []string{doc}})
	}

	p.next("mail", send())
	for _, e := range p.m.chat(t, p.project, "", "You come up with the heading") {
		if e.Type == "prepared" {
			t.Fatalf("a card for an address nobody typed: %+v", e.Card)
		}
	}
	if got := lastToolResult(p.model); !strings.Contains(got, "jo@builder.example is not in anything the PM typed") {
		t.Fatalf("refusal: %s", got)
	}

	// The model asks first (no apply), then the PM leaves the words to it.
	events := p.m.chat(t, p.project, "", "Send a message to jo@builder.example with the stormwater report attached")
	conversation := events[len(events)-1].ConversationID
	p.next("mail", send())
	card := cardOf(t, p.m.chat(t, p.project, conversation, "You come up with the heading"), "prepared")
	if lines := strings.Join(card.Card.Lines, "\n"); !strings.Contains(lines, "To: jo@builder.example") || !strings.Contains(lines, "Document: Stormwater report.pdf") {
		t.Fatalf("card %q", lines)
	}
	if p.messages(t) != 0 {
		t.Fatal("something was sent before the press")
	}
}

// A reply never attaches the message it answers: the sender has it. The
// documents the answer quotes go.
func TestChatReplyNeverAttachesTheMessageItAnswers(t *testing.T) {
	p := newPlanFixture(t)
	ctx := context.Background()
	text := []byte("From: jo@builder.example\nSubject: OSD tank volume\n\nWhat is the OSD tank volume?\n")
	sum := sha256.Sum256(text)
	rec, err := p.a.store.RecordMail(ctx, p.m.orgID, store.MailIn{ProjectID: p.project, MessageID: "<q-" + newUUID(t) + "@builder.example>", Token: newUUID(t),
		Sender: "jo@builder.example", Subject: "OSD tank volume", To: p.address, Body: "What is the OSD tank volume?", ReceivedAt: time.Now(), Direction: "in",
		Parts: []store.MailPartIn{{N: 0, Filename: "OSD tank volume (email 2026-12-05).md", ContentType: "text/markdown", SHA256: sum[:], Size: int64(len(text))}}})
	if err != nil {
		t.Fatal(err)
	}
	question := p.doc(t, p.m, p.project, "OSD tank volume (email 2026-12-05).md", "", "", text)
	if err := p.a.store.SetMailPartDocument(ctx, p.m.orgID, rec.ID, 0, question); err != nil {
		t.Fatal(err)
	}
	report := p.doc(t, p.m, p.project, "Stormwater report.pdf", "SWM-001", "A", []byte("%PDF-1.4 stormwater"))
	reply := func(docs ...string) map[string]any {
		return op("mail.send", map[string]any{"reply_to": rec.ID, "note": "The detention volume is in the stormwater report, attached.", "documents": docs})
	}

	p.next("mail", reply(question, report))
	for _, e := range p.m.chat(t, p.project, "", "Reply to Jo with the answer") {
		if e.Type == "prepared" {
			t.Fatalf("a reply carrying its own question was prepared: %+v", e.Card)
		}
	}
	if got := lastToolResult(p.model); !strings.Contains(got, "is the text of the message this replies to") {
		t.Fatalf("refusal: %s", got)
	}

	p.next("mail", reply(report))
	card := cardOf(t, p.m.chat(t, p.project, "", "Reply to Jo with the answer"), "prepared")
	lines := strings.Join(card.Card.Lines, "\n")
	if !strings.Contains(lines, "To: jo@builder.example") || !strings.Contains(lines, "Document: Stormwater report.pdf") || strings.Contains(lines, "OSD tank volume (email") {
		t.Fatalf("card %q", lines)
	}
}
