package proposals

import (
	"regexp"
	"sort"
	"strconv"
)

// CitedAddenda is Go's cited-number rule for a tender's acknowledgement of
// addenda (tender plan 5.4): every addendum number the text names, as
// "Addendum 2", "Addenda 1 and 2", "Add. No. 3", "Addendum No.2",
// "Addenda 1-3" or "Addenda Nos 1 to 3". A mention with no number ("the
// addendum"), a letter ("Addendum A") or a date ("Addendum 12/03/2026")
// names none. The caller matches the numbers against the package's issued
// addenda; nothing here asks Jev.
func CitedAddenda(text string) []int {
	seen := map[int]bool{}
	for _, m := range citedAddendaPattern.FindAllStringSubmatchIndex(text, -1) {
		end := m[1]
		// "Addendum 2026" or "Addendum 12/03": a longer number or a date
		// follows, so this is not an addendum number.
		if end < len(text) {
			next := text[end]
			if next >= '0' && next <= '9' || next == '/' || next == '.' && end+1 < len(text) && text[end+1] >= '0' && text[end+1] <= '9' {
				continue
			}
		}
		for _, n := range addendaList(text[m[2]:m[3]]) {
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

// The keyword, an optional "No."/"Nos."/"Number"/"#", then a list of one-
// or two-digit numbers joined by commas, "&", "and", or a range ("-", "–",
// "to", "through").
var citedAddendaPattern = regexp.MustCompile(`(?i)\b(?:addend(?:um|ums|a)\b|add\.)\s*:?\s*(?:(?:nos?\.?|numbers?|#)\s*)?(\d{1,2}(?:\s*(?:,|&|and|to|through|-|–)\s*(?:(?:nos?\.?|#)\s*)?\d{1,2})*)`)

var addendaToken = regexp.MustCompile(`(?i)\d{1,2}|to|through|-|–`)

// addendaList reads "1, 2 and 4-6" as 1, 2, 4, 5, 6. A range runs at most
// 20 numbers, so a misread never claims every addendum.
func addendaList(s string) []int {
	var out []int
	rangeNext := false
	last := 0
	for _, tok := range addendaToken.FindAllString(s, -1) {
		n, err := strconv.Atoi(tok)
		if err != nil {
			rangeNext = last > 0
			continue
		}
		if n == 0 {
			rangeNext = false
			continue
		}
		if rangeNext && n > last && n-last <= 20 {
			for k := last + 1; k <= n; k++ {
				out = append(out, k)
			}
		} else {
			out = append(out, n)
		}
		last, rangeNext = n, false
	}
	return out
}
