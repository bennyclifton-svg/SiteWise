package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"sitewise/internal/costs"
	"sitewise/internal/delivery"
	"sitewise/internal/figures"
	"sitewise/internal/store"
)

// Go's two checks on a card that carries words out of the building
// (docs/plans/2026-12-08-work-runs.md, section 6): how many drafted values
// on what it stands on are still orange, and whether the words to an
// address outside the organisation hold a figure that should stay inside.
// Both are said to the PM and refuse nothing: the PM reads the card and
// presses or does not. Neither is part of the card's stored text, so a
// value the PM confirms after the card was made does not refuse the press.

// pressChecks lays both on a card. to are the addresses it goes to, words
// what it says, items the register items it stands on.
func pressChecks(ctx context.Context, d Deps, who opActor, project string, w pressWords, to []string, words string, items ...delivery.Item) pressWords {
	// In a plan, an item an earlier step stands on is counted on that step:
	// each step counts its own (review finding 9).
	if earlier := aheadItems(ctx, d, who, project); len(earlier) > 0 {
		items = slices.DeleteFunc(slices.Clone(items), func(it delivery.Item) bool { return earlier[it.ID] })
	}
	if note := draftedNote(items); note != "" {
		w.Notes = append(w.Notes, note)
	}
	w.Flag = outsideFlag(ctx, d, who, project, to, words)
	return w
}

// bracketed is text in square brackets on one line; gapTag and gapRef are
// the brackets that are not gaps: Go's own figure and passage tags ([f3],
// [p4]) and a plain reference ([1], [2-4]).
var (
	bracketed = regexp.MustCompile(`\[([^\[\]\n]{1,120})\]`)
	gapTag    = regexp.MustCompile(`^[a-z]{1,3}\d{1,4}$`)
	gapRef    = regexp.MustCompile(`^\d+(\s*[-,–]\s*\d+)*$`)
)

// gapIn is the first bracketed gap left to fill in words that would leave
// the building ("[first date]", "[Name and role]"), or "". A played
// respond run left two in a reply one press would have sent.
func gapIn(words string) string {
	for _, m := range bracketed.FindAllStringSubmatch(words, -1) {
		inner := strings.TrimSpace(m[1])
		switch {
		case gapTag.MatchString(inner), gapRef.MatchString(inner):
		case strings.EqualFold(inner, "sic"), strings.EqualFold(inner, "cut"):
		default:
			return m[0]
		}
	}
	return ""
}

// noGaps refuses a press card, and its press, while its words hold a gap:
// a card shows exactly what goes, so nothing goes with a blank in it.
func noGaps(field, words string) error {
	if g := gapIn(words); g != "" {
		return refuse(field, "The words still hold a gap to fill: %s. Write in what goes there, or take it out, and nothing is prepared until then.", g)
	}
	return nil
}

// aheadItems are the register items the turn's waiting steps before this
// one stand on, by the item or rfi they name. Outside preparing a step
// there are none, so a press counts everything it stands on.
func aheadItems(ctx context.Context, d Deps, who opActor, project string) map[string]bool {
	a, _ := ctx.Value(aheadKey{}).(*ahead)
	if a == nil {
		return nil
	}
	out := map[string]bool{}
	for _, step := range a.steps {
		for _, call := range step {
			var f map[string]any
			if json.Unmarshal(call.Fields, &f) != nil {
				continue
			}
			for _, key := range []string{"item", "rfi"} {
				if ref := strings.TrimSpace(fieldText(f, key)); ref != "" {
					if it, err := registerItem(ctx, d, who, project, ref); err == nil {
						out[it.ID] = true
					}
				}
			}
		}
	}
	return out
}

// draftedNote counts the drafted marks still on the items: "2 drafted
// values still to check on RFI-003", the screen's own words for them
// (DescribeBar).
func draftedNote(items []delivery.Item) string {
	n := 0
	var on []string
	for _, it := range items {
		if c := len(draftedMarks(it)); c > 0 {
			n += c
			on = append(on, itemLabel(it))
		}
	}
	if n == 0 {
		return ""
	}
	return countOf(n, "drafted value") + " still to check on " + strings.Join(on, ", ") + "."
}

// draftedMarks are an item's drafted marks, field to source.
func draftedMarks(it delivery.Item) map[string]string {
	var d struct {
		Drafted map[string]string `json:"drafted"`
	}
	_ = json.Unmarshal(it.Details, &d)
	return d.Drafted
}

// itemText is an item's own words, as lodging freezes them.
func itemText(it delivery.Item) string {
	var d struct {
		Question, Cause, Body, Description string
	}
	_ = json.Unmarshal(it.Details, &d)
	return strings.Join([]string{it.Title, d.Question, d.Cause, d.Body, d.Description}, "\n")
}

// itemsOnMessage are the register items that came on a message.
func itemsOnMessage(ctx context.Context, d Deps, who opActor, project, message string) []delivery.Item {
	if message == "" {
		return nil
	}
	items, err := d.Store.ReadDelivery(ctx, who.OrgID, project)
	if err != nil {
		return nil
	}
	var out []delivery.Item
	for _, it := range items {
		var det struct {
			MessageID string `json:"message_id"`
		}
		if json.Unmarshal(it.Details, &det) == nil && det.MessageID == message {
			out = append(out, it)
		}
	}
	return out
}

// leakFloor is the smallest amount the check compares: below it a figure
// in a letter (a clause, a day count, a small fee) matches by chance.
const leakFloor = 1000

// outsideFlag is the card's warning when words going to an address outside
// the organisation hold the Cost Plan's budget total, or the price of a
// tenderer other than the one they go to. Numbers are compared, never
// meanings: the same figure there for another reason is flagged too, and a
// figure written another way is missed. It returns "" when there is
// nothing to say or a record could not be read.
func outsideFlag(ctx context.Context, d Deps, who opActor, project string, to []string, words string) string {
	outside := outsideAddresses(ctx, d, who, to)
	if len(outside) == 0 || strings.TrimSpace(words) == "" {
		return ""
	}
	said := map[string]bool{}
	for _, n := range figures.Numbers(words) {
		said[n] = true
	}
	if len(said) == 0 {
		return ""
	}
	var found []string
	if p, err := d.Store.ReadCostPlan(ctx, who.OrgID, project, ""); err == nil && len(p.Items) > 0 {
		if totals, err := costs.Summarize(p, "overall"); err == nil {
			known := totals.Overall["budget"].KnownSubtotal
			if plain, ok := figures.Plain(string(known)); ok && atLeast(plain, leakFloor) && said[plain] {
				found = append(found, "the Cost Plan's budget total ("+figures.Dollars(plain)+")")
			}
		}
	}
	if board, _, err := d.Store.ProcurementBoard(ctx, who.OrgID, project); err == nil {
		seen := map[string]bool{}
		for _, cards := range board {
			for _, c := range cards {
				for _, cents := range []*int64{c.BaseTotal, c.StatedTotal} {
					if cents == nil || *cents < leakFloor*100 {
						continue
					}
					plain, _ := figures.Plain(fmt.Sprintf("%d.%02d", *cents/100, *cents%100))
					if !said[plain] || seen[c.FirmName+plain] || firmIsOnly(ctx, d, who, c.FirmName, outside) {
						continue
					}
					seen[c.FirmName+plain] = true
					found = append(found, c.FirmName+"'s price ("+figures.Dollars(plain)+")")
				}
			}
		}
	}
	if len(found) == 0 {
		return ""
	}
	return "Check before you press: these words hold " + strings.Join(found, " and ") + ", and " + strings.Join(outside, ", ") + " is outside your organisation."
}

// atLeast reports a plain decimal of at least n.
func atLeast(plain string, n int) bool {
	whole, _, _ := strings.Cut(plain, ".")
	return !strings.HasPrefix(whole, "-") && (len(whole) > len(fmt.Sprint(n)) || len(whole) == len(fmt.Sprint(n)) && whole >= fmt.Sprint(n))
}

// outsideAddresses are the addresses that are not a member's of this
// organisation, bare and lower-case.
func outsideAddresses(ctx context.Context, d Deps, who opActor, to []string) []string {
	if len(to) == 0 {
		return nil
	}
	team, _, err := d.Store.Team(ctx, who.OrgID, time.Now())
	if err != nil {
		return nil
	}
	var out []string
	for _, raw := range to {
		a := strings.ToLower(strings.TrimSpace(raw))
		if p, err := mail.ParseAddress(raw); err == nil {
			a = strings.ToLower(p.Address)
		}
		inside := slices.ContainsFunc(team, func(m store.TeamMember) bool { return strings.EqualFold(m.Email, a) })
		if a != "" && !inside && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// firmIsOnly reports that every outside address is the firm's own recorded
// address: a firm's own price said back to it is not another tenderer's.
func firmIsOnly(ctx context.Context, d Deps, who opActor, firm string, outside []string) bool {
	f, err := d.Store.MailFirm(ctx, who.OrgID, firm)
	if err != nil || f.Email == "" {
		return false
	}
	for _, a := range outside {
		if !strings.EqualFold(a, f.Email) {
			return false
		}
	}
	return true
}
