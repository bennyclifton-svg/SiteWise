package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"sitewise/internal/agent"
	"sitewise/internal/costs"
	"sitewise/internal/figures"
)

// calc is the chat's calculator: Go does every sum, so
// the model never does. It takes only figures that are in the turn's book
// (the PM typed them or a tool returned them) and its result is SiteWise's
// figure, with a tag the answer can name.
func (b *chatBox) calc(ctx context.Context, st *agent.State, input json.RawMessage) agent.Output {
	var in struct {
		Op     string   `json:"op"`
		Values []string `json:"values"`
		Date   string   `json:"date"`
		Span   string   `json:"span"`
		// Before counts back from the date: "a week before council's date".
		Before bool `json:"before"`
		// Names label the values of lowest, in the same order.
		Names []string `json:"names"`
	}
	_ = json.Unmarshal(input, &in)
	nums := make([]*big.Rat, 0, len(in.Values))
	for _, v := range in.Values {
		a, ok := figures.Amount(strings.TrimSuffix(strings.TrimSpace(v), "%"))
		if !ok {
			return toolError("%q is not a number.", v)
		}
		if !st.Book.HasNumber(a) {
			return toolError("%s is not in the PM's message or in anything read this turn. calc only works on figures that were given.", v)
		}
		r, _ := new(big.Rat).SetString(a)
		nums = append(nums, r)
	}
	need := func(n int) *agent.Output {
		if len(nums) != n {
			out := toolError("%s takes %d values.", in.Op, n)
			return &out
		}
		return nil
	}
	money := func(r *big.Rat) string { p, _ := figures.Plain(r.FloatString(2)); return p }
	result := func(value, shown, label string) agent.Output {
		tag := b.nextTag("f")()
		return agent.Output{Text: fmt.Sprintf("%s = %s [%s]", label, value, tag), Facts: map[string]agent.Fact{tag: {Label: label, Value: shown, Source: "calculated by SiteWise", Plain: strings.TrimSuffix(value, "%")}}}
	}
	// A date keeps its ISO form in the result, which is what an operation
	// takes; an answer prints it in words. The model is told so here, or it
	// writes the date out again beside the tag.
	dated := func(d time.Time, label string) agent.Output {
		words := d.Format("2 January 2006")
		out := result(d.Format("2006-01-02"), words, label)
		out.Text += " In an answer the tag alone prints as " + words + "."
		return out
	}
	list := func(sep string) string {
		parts := make([]string, len(nums))
		for i, n := range nums {
			parts[i] = dollars(costs.Money(money(n)))
		}
		return strings.Join(parts, sep)
	}
	hundred := big.NewRat(100, 1)
	switch in.Op {
	case "sum":
		if len(nums) < 2 {
			return toolError("sum takes two or more values.")
		}
		total := new(big.Rat)
		for _, n := range nums {
			total.Add(total, n)
		}
		return result(money(total), dollars(costs.Money(money(total))), "Sum of "+list(", "))
	case "lowest":
		// Which of several figures is lowest is arithmetic too: the model
		// has ranked three tender sums wrongly. Go orders them and works out
		// how far each is above the lowest.
		if len(nums) < 2 {
			return toolError("lowest takes two or more values.")
		}
		if len(in.Names) != 0 && len(in.Names) != len(nums) {
			return toolError("Give one name for each value, in the same order.")
		}
		order := make([]int, len(nums))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool { return nums[order[i]].Cmp(nums[order[j]]) < 0 })
		name := func(i int) string {
			if len(in.Names) > 0 && strings.TrimSpace(in.Names[i]) != "" {
				return strings.TrimSpace(in.Names[i]) + " "
			}
			return ""
		}
		// No tag: each amount is printed once, as the model will repeat it.
		parts := make([]string, len(order))
		for k, i := range order {
			parts[k] = name(i) + dollars(costs.Money(money(nums[i])))
			if d := new(big.Rat).Sub(nums[i], nums[order[0]]); k > 0 && d.Sign() > 0 {
				parts[k] += " (" + dollars(costs.Money(money(d))) + " above the lowest)"
			} else if k > 0 {
				parts[k] += " (equal lowest)"
			}
		}
		return agent.Output{Text: "Lowest first: " + strings.Join(parts, "; ") + ". Calculated by SiteWise: write these amounts as they are, with no tag."}
	case "difference":
		if bad := need(2); bad != nil {
			return *bad
		}
		d := new(big.Rat).Sub(nums[0], nums[1])
		return result(money(d), dollars(costs.Money(money(d))), list(" less "))
	case "percentage", "ratio":
		if bad := need(2); bad != nil {
			return *bad
		}
		if nums[1].Sign() == 0 {
			return toolError("The second value is zero.")
		}
		q := new(big.Rat).Quo(nums[0], nums[1])
		if in.Op == "ratio" {
			// A ratio is often of counts (24 rooms over 3 levels): printed
			// whole when it is whole, never "8.000", and to three places
			// with no trailing zeros otherwise; its values as they were given.
			r, _ := figures.Plain(q.FloatString(3))
			given := make([]string, len(in.Values))
			for i, v := range in.Values {
				given[i] = strings.TrimSpace(v)
			}
			return result(r, r, strings.Join(given, " over "))
		}
		pct := new(big.Rat).Mul(q, hundred).FloatString(1)
		return result(pct+"%", pct+"%", list(" as a share of "))
	case "percent_of":
		if bad := need(2); bad != nil {
			return *bad
		}
		v := new(big.Rat).Quo(new(big.Rat).Mul(nums[0], nums[1]), hundred)
		pct, _ := figures.Plain(nums[0].FloatString(4))
		return result(money(v), dollars(costs.Money(money(v))), pct+"% of "+dollars(costs.Money(money(nums[1]))))
	case "gst_ex", "gst_inc":
		if bad := need(1); bad != nil {
			return *bad
		}
		plan, err := b.d.Store.ReadCostPlan(ctx, b.who.OrgID, b.project, "")
		if err != nil || plan.TaxRate == nil {
			return toolError("The cost plan has no GST rate set, so this cannot be converted.")
		}
		rate, _ := new(big.Rat).SetString(string(*plan.TaxRate))
		// The plan stores the rate as a percentage (10) or a fraction (0.1).
		if rate.Cmp(big.NewRat(1, 1)) >= 0 {
			rate.Quo(rate, hundred)
		}
		factor := new(big.Rat).Add(big.NewRat(1, 1), rate)
		var v *big.Rat
		label := dollars(costs.Money(money(nums[0])))
		if in.Op == "gst_ex" {
			v = new(big.Rat).Quo(nums[0], factor)
			label += " including GST, with GST taken out"
		} else {
			v = new(big.Rat).Mul(nums[0], factor)
			label += " excluding GST, with GST added"
		}
		return result(money(v), dollars(costs.Money(money(v))), label)
	case "add_days":
		// "Remind me in five days": calendar days unless the PM said working
		// days, which is shift_date.
		n, unit, ok := figures.Duration(in.Span)
		if !ok || !(st.Book.HasNumber(fmt.Sprint(n)) || strings.Contains(strings.ToLower(in.Span), "fortnight")) {
			return toolError("Give span as the PM said it, for example \"5 days\".")
		}
		from, err := time.Parse("2006-01-02", in.Date)
		if err != nil || !dateGiven(st, in.Date) {
			return toolError("Give date as YYYY-MM-DD: today, a date from a read or from the PM.")
		}
		if in.Before {
			n = -n
		}
		switch unit {
		case "week":
			from = from.AddDate(0, 0, 7*n)
		case "month":
			from = from.AddDate(0, n, 0)
		default:
			from = from.AddDate(0, 0, n)
		}
		return dated(from, fmt.Sprintf("%s moved %s by %s, calendar days", in.Date, movedWord(in.Before), in.Span))
	case "working_days", "shift_date":
		week := 5
		if prog, err := b.d.Store.LoadProgram(ctx, b.who.OrgID, b.project); err == nil {
			week = workingDays(prog.Program.WorkingWeek)
		}
		n, _, ok := figures.Duration(in.Span)
		days, ok2 := figures.WorkingDays(in.Span, week)
		if !ok || !ok2 || !(st.Book.HasNumber(fmt.Sprint(n)) || strings.Contains(strings.ToLower(in.Span), "fortnight")) {
			return toolError("Give span as the PM said it, for example \"2 weeks\".")
		}
		if in.Op == "working_days" {
			return result(fmt.Sprintf("%d working days", days), fmt.Sprintf("%d working days", days), fmt.Sprintf("%s on a %d-day week", in.Span, week))
		}
		from, err := time.Parse("2006-01-02", in.Date)
		if err != nil || !dateGiven(st, in.Date) {
			return toolError("Give date as YYYY-MM-DD: today, a date from a read or from the PM.")
		}
		// A plain shift over the working week; public holidays are in the
		// Program's own calendar, which computes the real dates.
		step := 1
		if in.Before {
			step = -1
		}
		for left := days; left > 0; {
			from = from.AddDate(0, 0, step)
			wd := (int(from.Weekday()) + 6) % 7 // Monday is 0
			if wd < week {
				left--
			}
		}
		return dated(from, fmt.Sprintf("%s moved %s by %s on a %d-day week, public holidays not counted", in.Date, movedWord(in.Before), in.Span, week))
	}
	return toolError("calc does not know %q.", in.Op)
}

// movedWord is the word for which way a date was moved.
func movedWord(before bool) string {
	if before {
		return "back"
	}
	return "on"
}

// dateGiven reports whether a date may be counted from: one the PM gave or
// a read returned, or today, which is SiteWise's clock and nobody's figure
// ("in five days", "close in three weeks").
func dateGiven(st *agent.State, iso string) bool {
	return iso == st.Today.Format("2006-01-02") || st.Book.HasDate(iso, st.Today)
}
