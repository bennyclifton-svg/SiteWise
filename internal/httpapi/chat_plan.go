package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sitewise/internal/agent"
	"sitewise/internal/store"
)

// One instruction, several steps (plan 2026-12-02, Slice 2). When a turn
// leaves two or more changes waiting (presses, and anything held for a click
// because a document was read), they are one plan card: its steps in the
// order the turn prepared them, pressed in that order by one "Do all" or the
// PM's "send it". A plan is not stored apart: it is the turn's "plan" event,
// which names the turn's prepared rows, and each row keeps its own state and,
// once pressed, what came of it (chat_prepared.result). So a reload shows the
// plan with its steps done, refused and waiting.
//
// Order is Go's, not the model's: once a turn has a step waiting, every later
// apply of the turn waits with it, even one that could be undone, so nothing
// the PM said after a press runs before that press.
//
// A later step often needs what an earlier one makes (issue the schedule,
// then send it). There is no plumbing between steps: the later step names a
// stable id (the claim, the report) that resolves when it runs. Only the card
// is a problem, because preparing a send of a schedule not yet issued is
// refused. So while a step is prepared, its checks may ask whether a waiting
// step before it in the same turn will make what it needs (relyOn), and the
// card says so ("Uses the payment schedule issued in step 1."). At the press
// nothing is ahead: the card is worked out in full again, after the earlier
// step has really run, and compared with what the PM was shown.

// maxPlanSteps is the most steps one card holds (plan, Slice 2).
const maxPlanSteps = 12

type aheadKey struct{}

// ahead is what preparing a step knows of the turn's waiting steps before
// it, and which of them its checks relied on.
type ahead struct {
	steps [][]opCall
	used  []string
}

func withAhead(ctx context.Context, a *ahead) context.Context {
	return context.WithValue(ctx, aheadKey{}, a)
}

// relyOn reports whether a waiting step before this one, an operation named
// op whose fields match, will have run first. what names it for the card,
// with %d for the step's number. Outside preparing a step it is always
// false, so a press always runs every check in full.
func relyOn(ctx context.Context, op string, match func(f map[string]any) bool, what string) bool {
	a, _ := ctx.Value(aheadKey{}).(*ahead)
	if a == nil {
		return false
	}
	for i := len(a.steps) - 1; i >= 0; i-- {
		for _, call := range a.steps[i] {
			var f map[string]any
			if call.Op != op || json.Unmarshal(call.Fields, &f) != nil {
				continue
			}
			if match == nil || match(f) {
				a.used = append(a.used, fmt.Sprintf(what, i+1))
				return true
			}
		}
	}
	return false
}

// usesLine is the card's line for what it relies on, or "".
func (a *ahead) usesLine() string {
	if len(a.used) == 0 {
		return ""
	}
	return "Uses " + strings.Join(a.used, " and ") + ", which runs first."
}

// recipientWords are a step's recipients, each one listed: "a, b; cc c".
func recipientWords(to, cc []string) string {
	out := strings.Join(to, ", ")
	if len(cc) > 0 {
		out += "; cc " + strings.Join(cc, ", ")
	}
	return out
}

// newPlan makes the plan of a turn's cards, or nil when fewer than two wait.
func newPlan(cards []agent.Card) *agent.Plan {
	var p agent.Plan
	for _, c := range cards {
		if c.Kind != "prepared" || c.Prepared == "" {
			continue
		}
		line := c.Step
		if line == "" {
			line = strings.Join(c.Lines, " ")
		}
		p.Steps = append(p.Steps, agent.PlanStep{Prepared: c.Prepared, Line: line, Act: c.Act, Final: c.Final})
	}
	if len(p.Steps) < 2 {
		return nil
	}
	lines := make([]string, len(p.Steps))
	for i, s := range p.Steps {
		lines[i] = strings.TrimSuffix(s.Line, ".")
	}
	p.Say = fmt.Sprintf("%d steps are ready: %s. Say do it, or cancel.", len(p.Steps), strings.Join(lines, "; then "))
	return &p
}

// turnPlan is the plan a stored turn made, or nil.
func turnPlan(t store.ChatTurn) *agent.Plan {
	var stored struct {
		Events []agent.Event `json:"events"`
	}
	_ = json.Unmarshal(t.Answer, &stored)
	for _, e := range stored.Events {
		if e.Type == "plan" && e.Plan != nil {
			return e.Plan
		}
	}
	return nil
}

// planWaiting are the plan's steps that still wait, in order.
func planWaiting(ctx context.Context, d Deps, who opActor, project string, plan agent.Plan) []agent.PlanStep {
	var out []agent.PlanStep
	for _, s := range plan.Steps {
		if p, err := d.Store.ChatPreparedOf(ctx, who.OrgID, project, who.UserID, s.Prepared); err == nil && p.State == "waiting" {
			out = append(out, s)
		}
	}
	return out
}

// runPlan presses a plan's waiting steps in order with the PM's session,
// each through decidePrepared as its own button would, and reports each as
// it is done. It stops at the first refusal; the steps after it are not run
// and still wait. It returns the outcome in words.
func runPlan(ctx context.Context, r *http.Request, d Deps, who opActor, project string, plan agent.Plan, emit func(agent.Event)) string {
	waiting := planWaiting(ctx, d, who, project, plan)
	if len(waiting) == 0 {
		return "Nothing on that card is waiting."
	}
	number := map[string]int{}
	for i, s := range plan.Steps {
		number[s.Prepared] = i + 1
	}
	done := 0
	for i, s := range waiting {
		card, bad := decidePrepared(ctx, r, d, who, project, s.Prepared, true)
		if bad != nil {
			p, err := d.Store.ChatPreparedOf(ctx, who.OrgID, project, who.UserID, s.Prepared)
			open := err == nil && p.State == "waiting"
			emit(agent.Event{Type: "step", Step: &agent.Step{Prepared: s.Prepared, State: "refused", Note: bad.Message, Open: open}})
			return refusedWords(done, number[s.Prepared], bad.Message, len(waiting)-i-1)
		}
		emit(agent.Event{Type: "step", Step: &agent.Step{Prepared: s.Prepared, State: "done", Card: &card}})
		done++
	}
	if done == 1 {
		return "Done."
	}
	return fmt.Sprintf("Done: all %d steps.", done)
}

// refusedWords say how a plan stopped: what was done, which step was
// refused and why, and what did not run.
func refusedWords(done, step int, why string, notRun int) string {
	var b strings.Builder
	if done > 0 {
		b.WriteString(countOf(done, "step") + " done. ")
	}
	fmt.Fprintf(&b, "Step %d was refused: %s", step, strings.TrimSpace(why))
	switch {
	case notRun == 1:
		b.WriteString(" The step after it did not run; it still waits.")
	case notRun > 1:
		fmt.Fprintf(&b, " The %d steps after it did not run; they still wait.", notRun)
	}
	return b.String()
}

// dismissPlan dismisses every step that still waits and reports each.
func dismissPlan(ctx context.Context, r *http.Request, d Deps, who opActor, project string, plan agent.Plan, emit func(agent.Event)) int {
	n := 0
	for _, s := range planWaiting(ctx, d, who, project, plan) {
		if _, bad := decidePrepared(ctx, r, d, who, project, s.Prepared, false); bad == nil {
			emit(agent.Event{Type: "dismissed", Text: s.Prepared})
			n++
		}
	}
	return n
}

// keepResult stores what came of a press for the strip to show on reload.
// It is a record of the card only; a failure to keep it is logged.
func keepResult(ctx context.Context, d Deps, who opActor, id string, card *agent.Card, refused string) {
	result := map[string]any{"refused": refused}
	if card != nil {
		result = map[string]any{"card": card}
	}
	raw, _ := json.Marshal(result)
	if err := d.Store.SetChatPreparedResult(context.WithoutCancel(ctx), who.OrgID, id, raw); err != nil {
		d.Log.Printf("chat: keeping a press's result failed: %v", err)
	}
}

// closePlan ends a turn's preparing. Over the limit, every change the turn
// left waiting is dismissed and Go says so; two or more waiting are one plan.
func closePlan(ctx context.Context, r *http.Request, d Deps, who opActor, project string, box *chatBox, cards []agent.Card, emit func(agent.Event)) {
	if box.overPlan {
		for _, c := range cards {
			if c.Kind != "prepared" || c.Prepared == "" {
				continue
			}
			if _, bad := decidePrepared(ctx, r, d, who, project, c.Prepared, false); bad == nil {
				emit(agent.Event{Type: "dismissed", Text: c.Prepared})
			}
		}
		emit(agent.Event{Type: "answer", Answer: &agent.Answer{Text: fmt.Sprintf("That is more than %d steps for one card, so nothing was prepared. Ask for it in parts.", maxPlanSteps)}})
		return
	}
	if p := newPlan(cards); p != nil {
		emit(agent.Event{Type: "plan", Plan: p})
	}
}

// postChatPlan is POST /projects/{id}/chat/plans/{turn}/apply and
// …/dismiss: the PM's one press on a plan card, with their session. Apply
// answers with a stream of events, a "step" as each step is done, then an
// answer in words and done; dismiss answers with JSON.
func postChatPlan(w http.ResponseWriter, r *http.Request, d Deps) {
	if !pathIDs(w, r, "turn") {
		return
	}
	s, ok := deliverySession(w, r, d, true)
	if !ok {
		return
	}
	who, project := opActor{s.OrgID, s.UserID}, r.PathValue("id")
	ctx := context.WithoutCancel(r.Context())
	t, err := d.Store.ChatTurnOf(ctx, who.OrgID, project, who.UserID, r.PathValue("turn"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	plan := turnPlan(t)
	if plan == nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/dismiss") {
		n := dismissPlan(ctx, r, d, who, project, *plan, func(agent.Event) {})
		writeJSON(w, http.StatusOK, map[string]any{"dismissed": n})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)
	send := func(v any) {
		raw, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	// The steps run to the end even if the PM closes the strip: each step is
	// whole, and the next one is never left half started.
	text := runPlan(ctx, r, d, who, project, *plan, func(e agent.Event) { send(e) })
	send(agent.Event{Type: "answer", Answer: &agent.Answer{Text: text}})
	send(map[string]string{"type": "done"})
}
