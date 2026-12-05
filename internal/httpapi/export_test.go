package httpapi

import (
	"sort"
	"time"
)

// HoldCommentGate takes the gate a send with comments draws under, as a
// send drawing copies would hold it; release gives it back.
func HoldCommentGate() (release func()) {
	commentGate <- struct{}{}
	return func() { <-commentGate }
}

// SetCommentDeadline shortens a send with comments' deadline for a test;
// restore puts it back.
func SetCommentDeadline(d time.Duration) (restore func()) {
	was := commentDeadline
	commentDeadline = d
	return func() { commentDeadline = was }
}

// RoutePatterns is every pattern the server serves, so the guest sweep can
// walk the same table.
func RoutePatterns() []string {
	var out []string
	for pattern := range apiRoutes() {
		out = append(out, pattern)
	}
	sort.Strings(out)
	return out
}

// SettleStaged is the webhook's settling of one request's staged blob, for
// the two-request staging test (review LOW-5).
var SettleStaged = settleStaged
