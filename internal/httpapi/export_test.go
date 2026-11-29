package httpapi

import "sort"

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
