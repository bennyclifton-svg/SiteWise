package delivery

import (
	"fmt"
	"strings"
)

// Drafted marks the fields of an item that chat filled in a draft the PM
// asked for, each with where it came from: what it read and where, "Agent's
// estimate", or "standard form, not checked against your contract" (owner,
// 6 December 2026, docs/decisions.md 2026-12-06-drafting-with-the-model).
// The screen shows each as to check until the PM edits or confirms it.
// Keys are the edit's own field names (claimed, not claimed_cents).
type Drafted map[string]string

// DraftFields are the fields a draft may fill: an item's words and its own
// figures. A result, who it is with, its status and its due date never are:
// those are another party's decision, the PM's, or Go's.
var DraftFields = []string{"title", "subject", "question", "cause", "body", "description", "ref",
	"raised_on", "received_on", "delay_from", "delay_to", "days_claimed", "claimed"}

// MaxSource bounds one source's words.
const MaxSource = 300

func isDraftField(k string) bool {
	for _, f := range DraftFields {
		if f == k {
			return true
		}
	}
	return false
}

func (d Drafted) check() error {
	if len(d) > len(DraftFields) {
		return fmt.Errorf("too many drafted fields")
	}
	for k, v := range d {
		if !isDraftField(k) {
			return fmt.Errorf("%s is not a field a draft fills", k)
		}
		if strings.TrimSpace(v) == "" || !bounded(v, MaxSource) {
			return fmt.Errorf("each drafted field says where it came from, in at most %d characters", MaxSource)
		}
	}
	return nil
}

// Redraft is the drafted marks after an edit: every field the edit set
// loses its mark, then the edit's own marks (chat's draft) are laid on, and
// confirm takes marks off ("all", or the fields named). A nil result means
// no marks are left.
func Redraft(now Drafted, set []string, marks Drafted, confirm []string) Drafted {
	out := Drafted{}
	for k, v := range now {
		out[k] = v
	}
	for _, k := range set {
		delete(out, k)
	}
	for _, k := range confirm {
		if k == "all" {
			out = Drafted{}
			break
		}
		delete(out, k)
	}
	for k, v := range marks {
		out[k] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
