package proposals

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// CitedAddenda is Go's cited-number rule for a tender's acknowledgement of
// addenda (tender plan 5.4): every addendum number the text names, as
// "Addendum 2", "Addendum No.2", "Add. No. 3", "Addenda 1 and 2", "Addenda
// 1-3" or "Addenda Nos 1 to 3". Only the plural ("Addenda", "Addendums")
// or "Nos" takes a list or a range; "Addendum 1 and 2 storey" names 1. A
// mention with no number ("the addendum"), a letter ("Addendum A") or a
// date ("Addendum 12/03/2026", "Addenda 1 - 12 November") names no date's
// number. "Add." counts only with "No." after it. A sentence that says it
// did not receive or include them ("not received", "no addenda", "nil")
// names none. The caller matches the numbers against the package's issued
// addenda; nothing here asks Jev.
func CitedAddenda(text string) []int {
	seen := map[int]bool{}
	for _, m := range addendaKeyword.FindAllStringIndex(text, -1) {
		if negated(text, m[0], m[1]) {
			continue
		}
		for _, n := range addendaAfter(text, strings.ToLower(text[m[0]:m[1]]), m[1]) {
			seen[n] = true
		}
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

var (
	addendaKeyword = regexp.MustCompile(`(?i)\baddend(?:ums|um|a)\b|\badd\.`)
	// The number marker after the keyword: "No.", "Nos", "Number(s)", "#".
	addendaMarker = regexp.MustCompile(`(?i)^\s*:?\s*(nos?\b\.?|numbers?\b|#)?\s*`)
	addendaNumber = regexp.MustCompile(`^\d{1,2}`)
	// A list's joint: a comma, "&", "and", or a range ("-", "–", "to", "through").
	addendaJoint = regexp.MustCompile(`(?i)^\s*(,|&|and\b|to\b|through\b|-|–)\s*(?:(?:nos?\b\.?|#)\s*)?`)
	addendaWord  = regexp.MustCompile(`^\s*([A-Za-z]+)`)
	// A sentence that says the addenda were not received or included.
	addendaNegation = regexp.MustCompile(`(?i)\b(not|nil|none|didn't|haven't|hasn't|without)\b|\bno\s+addend`)
)

var months = map[string]bool{"jan": true, "january": true, "feb": true, "february": true, "mar": true, "march": true, "apr": true, "april": true, "may": true,
	"jun": true, "june": true, "jul": true, "july": true, "aug": true, "august": true, "sep": true, "sept": true, "september": true,
	"oct": true, "october": true, "nov": true, "november": true, "dec": true, "december": true}

// afterList are the words that may follow a list of addendum numbers
// ("Addenda 1 and 2 are included"); any other word makes the last number a
// quantity ("2 storey") and it is dropped.
var afterList = map[string]bool{"are": true, "is": true, "was": true, "were": true, "have": true, "has": true, "had": true, "been": true,
	"and": true, "or": true, "as": true, "inclusive": true, "included": true, "incl": true, "acknowledged": true, "received": true,
	"issued": true, "apply": true, "applies": true, "of": true, "in": true, "with": true, "which": true, "that": true, "dated": true,
	"we": true, "our": true, "the": true, "for": true, "allowed": true, "accepted": true, "noted": true, "attached": true}

// addendaAfter reads the numbers after a keyword that ends at at.
func addendaAfter(text, keyword string, at int) []int {
	rest := text[at:]
	marker := addendaMarker.FindStringSubmatch(rest)
	m := strings.ToLower(strings.TrimRight(marker[1], "."))
	if keyword == "add." && m != "no" && m != "nos" {
		return nil
	}
	plural := keyword == "addenda" || keyword == "addendums" || m == "nos" || m == "numbers"
	rest = rest[len(marker[0]):]
	first, rest, ok := addendaNumberAt(rest)
	if !ok || first == 0 || months[nextWord(rest)] {
		return nil
	}
	out := []int{first}
	last := first
	for plural {
		joint := addendaJoint.FindStringSubmatch(rest)
		if joint == nil {
			break
		}
		n, after, ok := addendaNumberAt(rest[len(joint[0]):])
		if !ok || n == 0 {
			break
		}
		// "Addenda 1 - 12 November", "Addenda 1 and 2 storey": a date or a
		// quantity, not a number of the list.
		if w := nextWord(after); w != "" && (months[w] || !afterList[w]) {
			break
		}
		switch j := strings.ToLower(joint[1]); {
		case (j == "-" || j == "–" || j == "to" || j == "through") && n > last && n-last <= 20:
			for k := last + 1; k <= n; k++ {
				out = append(out, k)
			}
		default:
			out = append(out, n)
		}
		last, rest = n, after
	}
	return out
}

// addendaNumberAt reads a one- or two-digit number at the start of s. A
// longer number or a date ("2026", "12/03", "3.5") is none.
func addendaNumberAt(s string) (int, string, bool) {
	d := addendaNumber.FindString(s)
	if d == "" {
		return 0, s, false
	}
	after := s[len(d):]
	if after != "" {
		c := after[0]
		if c >= '0' && c <= '9' || c == '/' || c == '.' && len(after) > 1 && after[1] >= '0' && after[1] <= '9' {
			return 0, s, false
		}
	}
	n, _ := strconv.Atoi(d)
	return n, after, true
}

// nextWord is the word that follows, lower case, or "" when punctuation or
// the end comes first.
func nextWord(s string) string {
	m := addendaWord.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// negated says whether the sentence around [start, end) says the addenda
// were not received or included.
func negated(text string, start, end int) bool {
	from, to := start, end
	for from > 0 && !sentenceEnd(text, from-1) {
		from--
	}
	for to < len(text) && !sentenceEnd(text, to) {
		to++
	}
	return addendaNegation.MatchString(text[from:to])
}

// sentenceEnd says whether text[i] ends a sentence: ".", "!" or "?" before
// a space or the end, not the point of "No." or "Add.", or a blank line.
func sentenceEnd(text string, i int) bool {
	c := text[i]
	if c == '\n' {
		return i+1 < len(text) && text[i+1] == '\n'
	}
	if c != '.' && c != '!' && c != '?' {
		return false
	}
	if i+1 < len(text) && text[i+1] != ' ' && text[i+1] != '\n' {
		return false
	}
	if c == '.' {
		w := strings.ToLower(text[max(0, i-3):i])
		if strings.HasSuffix(w, "no") || strings.HasSuffix(w, "nos") || strings.HasSuffix(w, "add") {
			return false
		}
	}
	return true
}
