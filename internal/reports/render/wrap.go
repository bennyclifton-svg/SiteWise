package render

import (
	"strings"

	"github.com/signintech/gopdf"
)

// wrap breaks one paragraph into lines no wider than width in the current
// font, at spaces where it can and inside a word where it must. Unlike
// gopdf's own word wrap it always makes progress: every line holds at
// least one rune, so a token wider than its cell (a long email address, a
// comma-joined list) or a cell narrower than one glyph cannot loop for
// ever (the tender record hung so on a six-firm tender).
func wrap(gp *gopdf.GoPdf, paragraph string, width float64) ([]string, error) {
	if paragraph == "" {
		return []string{""}, nil
	}
	measure := func(s string) (float64, error) { return gp.MeasureTextWidth(s) }
	space, err := measure(" ")
	if err != nil {
		return nil, err
	}
	var lines []string
	var line strings.Builder
	used := 0.0
	flush := func() {
		lines = append(lines, line.String())
		line.Reset()
		used = 0
	}
	for _, word := range strings.Split(paragraph, " ") {
		w, err := measure(word)
		if err != nil {
			return nil, err
		}
		gap := 0.0
		if line.Len() > 0 {
			gap = space
		}
		if used+gap+w <= width {
			if gap > 0 {
				line.WriteByte(' ')
			}
			line.WriteString(word)
			used += gap + w
			continue
		}
		if line.Len() > 0 {
			flush()
		}
		if w <= width {
			line.WriteString(word)
			used = w
			continue
		}
		// Wider than the cell: break inside the word, at least one rune a line.
		for _, r := range word {
			rw, err := measure(string(r))
			if err != nil {
				return nil, err
			}
			if line.Len() > 0 && used+rw > width {
				flush()
			}
			line.WriteRune(r)
			used += rw
		}
	}
	if line.Len() > 0 || len(lines) == 0 {
		flush()
	}
	return lines, nil
}
