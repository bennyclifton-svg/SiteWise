package program

import "testing"

func TestBusinessDayBefore(t *testing.T) {
	for _, c := range []struct {
		from string
		n    int
		want string
	}{
		{"2026-12-11", 7, "2026-12-02"}, // Friday back seven working days: Wednesday the week before
		{"2026-12-14", 1, "2026-12-11"}, // Monday back one: Friday
		{"2026-12-13", 1, "2026-12-11"}, // Sunday back one: Friday
		{"2026-12-12", 5, "2026-12-07"}, // Saturday back five: Monday
		{"2026-12-11", 0, "2026-12-11"},
	} {
		got, ok := BusinessDayBefore(Calendar{}, c.from, c.n)
		if !ok || got != c.want {
			t.Errorf("%s - %d = %s %v, want %s", c.from, c.n, got, ok, c.want)
		}
	}
	// On a working day it is BusinessDayAfter's inverse.
	if back, _ := BusinessDayAfter(Calendar{}, "2026-12-02", 7); back != "2026-12-11" {
		t.Errorf("2026-12-02 + 7 = %s", back)
	}
	if _, ok := BusinessDayBefore(Calendar{}, "12/11/2026", 3); ok {
		t.Fatal("a malformed date was read")
	}
}
