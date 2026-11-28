package store

import (
	"strings"
	"time"
	"unicode"

	"sitewise/internal/reports"
)

// An addendum goes to every tenderer, so its wording must not say who asked
// (the brief's rule 2). Go cannot judge that; it can see when an answer's
// words contain the name of a firm on the package. That is a warning for
// the PM to check, never a block: "steel" may be a material and "Steel Co"
// a tenderer. The PM's override is recorded on the addendum when it issues.

// companyWords are the endings of a company's name that are not the name.
var companyWords = map[string]bool{"pty": true, "ltd": true, "limited": true, "group": true, "co": true, "trust": true, "holdings": true}

// words splits text into lower-case words of letters and digits.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// firmCore is a firm's name as people write it: its words without the
// company endings ("Smith Roofing Pty Ltd", "Smith Roofing & Co" and
// "Smith Roofing Group" are all "smith roofing"). Nil when nothing of at
// least three characters is left.
func firmCore(name string) []string {
	w := words(name)
	for len(w) > 0 && companyWords[w[len(w)-1]] {
		w = w[:len(w)-1]
	}
	if len(w) == 0 || len(w) == 1 && len([]rune(w[0])) < 3 {
		return nil
	}
	return w
}

// namesFirm reports text that contains a firm's name as whole words, in
// order: "Smith Roofing asked" names Smith Roofing Pty Ltd; "steelwork"
// does not name Steel Co, and "fibreglass" does not name Glass Pty Ltd.
func namesFirm(text []string, core []string) bool {
	if len(core) == 0 {
		return false
	}
	for i := 0; i+len(core) <= len(text); i++ {
		match := true
		for j, c := range core {
			if text[i+j] != c {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// FirmsNamed are the firms, of those given, that the answers' questions or
// answers name, in the order given, each once.
func FirmsNamed(answers []reports.AddendumAnswer, firms []string) []string {
	var text []string
	for _, a := range answers {
		// A gap between the two, so a name is never made of both.
		text = append(append(append(text, words(a.Question)...), ""), words(a.Answer)...)
		text = append(text, "")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, f := range firms {
		if !seen[f] && namesFirm(text, firmCore(f)) {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// NamesChecked is the PM's override of the name warning, recorded when the
// addendum issues: who checked the wording, when, and the names it held.
type NamesChecked struct {
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	Firms []string  `json:"firms"`
}

// AddendumNamesFirms refuses an issue whose wording names a firm on the
// package until the PM has checked it.
type AddendumNamesFirms struct{ Firms []string }

func (e AddendumNamesFirms) Error() string {
	return "The wording names " + strings.Join(e.Firms, ", ") + ", a firm on this package. Reword it so no tenderer can tell who asked, or confirm you have checked it."
}

// namesInDraft are the firms on the package that the answers name.
func (st *tenderState) namesInDraft(answers []reports.AddendumAnswer) []string {
	firms := make([]string, 0, len(st.firms))
	for _, f := range st.firms {
		firms = append(firms, f.FirmName)
	}
	return FirmsNamed(answers, firms)
}
