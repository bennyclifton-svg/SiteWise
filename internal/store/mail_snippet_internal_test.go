package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The list's preview: the body's start on one line, control characters
// gone, cut on a rune with an ellipsis.
func TestMailSnippet(t *testing.T) {
	if got := mailSnippet("What is the\r\n\r\nOSD tank\tvolume?"); got != "What is the OSD tank volume?" {
		t.Fatalf("folded %q", got)
	}
	long := mailSnippet(strings.Repeat("é", 300))
	if !strings.HasSuffix(long, "…") || utf8.RuneCountInString(long) != snippetRunes+1 || !utf8.ValidString(long) {
		t.Fatalf("cut %d runes, valid %t", utf8.RuneCountInString(long), utf8.ValidString(long))
	}
	if got := mailSnippet(""); got != "" {
		t.Fatalf("empty %q", got)
	}
}

// A received message's own words are its part 0 in Markdown; a message
// SiteWise sent has none, though its first attachment is part 0.
func TestBodyDocument(t *testing.T) {
	in := MailMessage{Parts: []MailPart{{N: 0, ContentType: "text/markdown", DocumentID: "body"}, {N: 1, ContentType: "application/pdf", DocumentID: "pdf"}}}
	if got := in.BodyDocument(); got != "body" {
		t.Fatalf("received %q", got)
	}
	sent := MailMessage{SendStatus: "sent", Parts: []MailPart{{N: 0, ContentType: "text/markdown", DocumentID: "notes"}}}
	if got := sent.BodyDocument(); got != "" {
		t.Fatalf("sent %q", got)
	}
}
