package delivery

import (
	"strings"
	"testing"
)

func TestDaysDoubt(t *testing.T) {
	cases := []struct {
		from, to string
		days     int
		want     string
	}{
		{"2026-11-16", "2026-11-20", 5, ""}, // Monday to Friday: 5 either way
		{"2026-11-16", "2026-11-24", 9, ""}, // calendar days
		{"2026-11-16", "2026-11-24", 7, ""}, // working days
		{"2026-11-16", "2026-11-24", 12, "9 calendar days, or 7 working days Monday to Friday, not 12"},
		{"2026-11-24", "2026-11-16", 3, "before it starts"},
		{"", "2026-11-16", 3, ""}, // a date missing: nothing to check
		{"16 November", "2026-11-20", 3, ""},
	}
	for _, c := range cases {
		got := DaysDoubt(c.from, c.to, c.days)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) || len([]rune(got)) > MaxDoubt {
			t.Errorf("DaysDoubt(%q, %q, %d) = %q, want %q", c.from, c.to, c.days, got, c.want)
		}
	}
}
