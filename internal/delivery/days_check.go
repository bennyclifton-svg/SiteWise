package delivery

import (
	"fmt"
	"time"
)

// DaysDoubt checks the days an EOT claim states against its own two dates
// (docs/plans/2026-12-08-work-runs.md, section 6: Go's checks on a draft).
// A claim counts days either as calendar days or as working days, and the
// project's contract says which, so both counts, each including the first
// and the last day, are accepted. It returns "" when the days are one of
// them or a date is missing, and otherwise one sentence for the PM. Working
// days here are Monday to Friday: a public holiday is not known to this
// check, which is why it only doubts and never corrects.
func DaysDoubt(from, to string, days int) string {
	a, errA := time.Parse(time.DateOnly, from)
	b, errB := time.Parse(time.DateOnly, to)
	if errA != nil || errB != nil {
		return ""
	}
	if b.Before(a) {
		return fmt.Sprintf("SiteWise's check: the delay ends on %s, before it starts on %s.", dayWords(b), dayWords(a))
	}
	calendar := int(b.Sub(a).Hours()/24) + 1
	working := 0
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			working++
		}
	}
	if days == calendar || days == working {
		return ""
	}
	return fmt.Sprintf("SiteWise's check: %s to %s is %d calendar days, or %d working days Monday to Friday, not %d.", dayWords(a), dayWords(b), calendar, working, days)
}

func dayWords(t time.Time) string { return t.Format("2 January 2006") }
