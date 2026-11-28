package store

import (
	"strings"
	"testing"

	"sitewise/internal/reports"
)

// The name warning matches a firm's name as whole words without its
// company endings: a material or a trade word that only contains a firm's
// name is no match, and neither is a name split across the question and
// the answer.
func TestFirmsNamed(t *testing.T) {
	firms := []string{"Smith Roofing Pty Ltd", "Steel Co", "Glass Pty. Ltd.", "Bayside Roof & Co", "Acme Group Holdings", "AB Pty Ltd", "Trust Limited", "Northern Civil Trust"}
	named := func(question, answer string) string {
		return strings.Join(FirmsNamed([]reports.AddendumAnswer{{Question: question, Answer: answer}}, firms), "|")
	}
	cases := []struct{ question, answer, want string }{
		{"Smith Roofing asked whether scaffold is by others", "No.", "Smith Roofing Pty Ltd"},
		{"Is scaffold by others?", "As SMITH  ROOFING, PTY LTD noted, no.", "Smith Roofing Pty Ltd"},
		{"Is the steelwork galvanised?", "Yes, all steelwork.", ""},
		{"Is fibreglass insulation acceptable?", "Yes: fibreglass or glasswool.", ""},
		{"Is steel by others?", "No.", "Steel Co"}, // a whole word: the PM checks it
		{"Bayside Roof's question on gutters", "See A-401.", "Bayside Roof & Co"},
		{"Is the roof by Bayside?", "No.", ""}, // part of a name is not the name
		{"Acme asked about the survey", "It is current.", "Acme Group Holdings"},
		{"Is level AB included?", "Yes.", ""}, // two letters are not a name to match
		{"Is the trust deed required?", "No.", ""},
		{"Does Northern Civil need access?", "No.", "Northern Civil Trust"},
		{"Asked by Smith", "Roofing is included.", ""}, // never joined across the two fields
		{"Smith Roofing and Steel Co both asked", "Noted.", "Smith Roofing Pty Ltd|Steel Co"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := named(c.question, c.answer); got != c.want {
			t.Errorf("%q / %q names %q, want %q", c.question, c.answer, got, c.want)
		}
	}
	// A name of nothing but company endings matches nothing.
	if got := FirmsNamed([]reports.AddendumAnswer{{Question: "Pty Ltd group holdings", Answer: "co"}}, []string{"Pty Ltd", "Group Holdings"}); len(got) != 0 {
		t.Errorf("company endings alone named %v", got)
	}
}

// A question keeps its line breaks and loses what could disguise it.
func TestCleanQuestion(t *testing.T) {
	got, ok := CleanQuestion("  Is it\u202e gnp.exe\u202c safe?\r\nSecond\u2066 line\u2069\x00" + string(rune(0xfeff)) + "  ")
	if !ok || got != "Is it gnp.exe safe?\nSecond line" {
		t.Errorf("cleaned %q %v", got, ok)
	}
	if _, ok := CleanQuestion(" \u202e\n "); ok {
		t.Error("nothing but controls accepted")
	}
	if _, ok := CleanQuestion(strings.Repeat("é", 2000)); !ok {
		t.Error("2,000 characters refused")
	}
	if _, ok := CleanQuestion(strings.Repeat("é", 2001)); ok {
		t.Error("2,001 characters accepted")
	}
}
