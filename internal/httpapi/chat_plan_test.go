package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/httpapi"
	"sitewise/internal/llm"
)

// planFixture is a project with mail that sends and chat on, the model
// played by a script that sends the applies of one round.
type planFixture struct {
	*sendFixture
	model *scriptModel
	mu    sync.Mutex
	round []llm.ToolCall // the next turn's first round; nil answers in words
}

func newPlanFixture(t *testing.T) *planFixture {
	t.Helper()
	p := &planFixture{}
	p.model = &scriptModel{script: func(_ int, conv llm.Conversation) llm.Turn {
		p.mu.Lock()
		defer p.mu.Unlock()
		if last := string(conv.History[len(conv.History)-1]); strings.Contains(last, "tool_result") || p.round == nil {
			return llm.Turn{Text: "Ready."}
		}
		calls := p.round
		p.round = nil
		return llm.Turn{Calls: calls, StopReason: "tool_use"}
	}}
	p.sendFixture = newSendFixture(t, withProfile(t), withChat(t, p.model), func(o *httpapi.Options) {
		// The shared test database counts every org's mail of the day.
		o.MailGlobalPerDay, o.MailFreeGlobalPerDay = 1_000_000, 1_000_000
	})
	p.m.modelSwitch(t, true, http.StatusOK)
	return p
}

// next sets the applies the model sends in the next turn's first round, in
// that order, the last one final.
func (p *planFixture) next(area string, ops ...map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.round = nil
	for i, o := range ops {
		a := area
		if s, ok := o["_area"].(string); ok {
			a = s
			delete(o, "_area")
		}
		in, _ := json.Marshal(map[string]any{"area": a, "ops": []map[string]any{o}, "final": i == len(ops)-1})
		p.round = append(p.round, llm.ToolCall{ID: fmt.Sprintf("call-%d", i), Name: "apply", Input: in})
	}
}

func (p *planFixture) register(t *testing.T) []delivery.Item {
	t.Helper()
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	p.m.getJSON(t, "/api/projects/"+p.project+"/delivery", &view)
	return view.Items
}

func (p *planFixture) item(t *testing.T, title string) delivery.Item {
	t.Helper()
	for _, it := range p.register(t) {
		if it.Title == title {
			return it
		}
	}
	t.Fatalf("no %q on the register", title)
	return delivery.Item{}
}

// press presses a turn's plan card: its stream of steps, to done.
func (p *planFixture) press(t *testing.T, turn string) []chatEvent {
	t.Helper()
	return p.m.stream(t, "/api/projects/"+p.project+"/chat/plans/"+turn+"/apply", []byte(`{}`))
}

func planEvent(t *testing.T, events []chatEvent) chatEvent {
	t.Helper()
	for _, e := range events {
		if e.Type == "plan" && e.Plan != nil {
			return e
		}
	}
	t.Fatalf("no plan in %s", eventKinds(events))
	return chatEvent{}
}

func stepsOf(events []chatEvent) (states []string) {
	for _, e := range events {
		if e.Type == "step" && e.Step != nil {
			states = append(states, e.Step.State)
		}
	}
	return states
}

func lastAnswer(events []chatEvent) string {
	text := ""
	for _, e := range events {
		if e.Type == "answer" && e.Answer != nil {
			text = e.Answer.Text
		}
	}
	return text
}

// The RFI story: answer it, send the answer, remind me in five days. One
// card of three steps; the reminder, which could be undone, waits because
// the PM said it after a press. "Do all" runs the three in order.
func TestChatPlanRunsInOrder(t *testing.T) {
	p := newPlanFixture(t)
	p.m.ops(t, p.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Tree protection zone", "question": "How far from the trunk?"}))
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	words := "The tree protection zone is 6 m from the trunk."
	p.next("delivery",
		op("delivery.respond", map[string]any{"item": "RFI-001", "body": words, "outcome": "answered"}),
		map[string]any{"_area": "mail", "op": "mail.send", "fields": map[string]any{"to": "info@axis.example", "subject": "RFI-001 answer", "note": words}},
		op("delivery.add", map[string]any{"kind": "action", "title": "Chase Axis on RFI-001", "owner": "me", "target_date": due}))
	events := p.m.chat(t, p.project, "", "Answer RFI-001: the tree protection zone is 6 m from the trunk. Send it to info@axis.example and remind me on "+due+".")
	// The card says the date in words.
	day, _ := time.Parse("2006-01-02", due)
	dueWords := day.Format("2 January 2006")
	plan := planEvent(t, events)
	if n := len(plan.Plan.Steps); n != 3 {
		t.Fatalf("plan of %d steps: %s", n, eventKinds(events))
	}
	lines := []string{plan.Plan.Steps[0].Line, plan.Plan.Steps[1].Line, plan.Plan.Steps[2].Line}
	if !strings.HasPrefix(lines[0], "Respond on RFI-001") || lines[1] != `Send "RFI-001 answer" to info@axis.example` ||
		!strings.Contains(lines[2], `Add an action "Chase Axis on RFI-001" to the register, yours, due `+dueWords) || !strings.Contains(lines[2], "can be undone") ||
		!plan.Plan.Steps[0].Final || plan.Plan.Steps[2].Final || !strings.HasSuffix(plan.Plan.Say, "Say do it, or cancel.") {
		t.Fatalf("plan %+v", plan.Plan)
	}
	for _, e := range events {
		if e.Type == "change" {
			t.Fatalf("the reminder ran before the press it follows: %+v", e.Card)
		}
	}
	if n := len(p.register(t)); n != 1 || p.messages(t) != 0 {
		t.Fatalf("before the press: %d rows, %d messages", n, p.messages(t))
	}

	calls := p.model.calls()
	done := p.press(t, events[len(events)-1].TurnID)
	if got := strings.Join(stepsOf(done), " "); got != "done done done" || lastAnswer(done) != "Done: all 3 steps." || p.model.calls() != calls {
		t.Fatalf("pressed: %s %q", got, lastAnswer(done))
	}
	for i, e := range done[:3] {
		if e.Step.Prepared != plan.Plan.Steps[i].Prepared {
			t.Fatalf("step %d ran out of order", i+1)
		}
	}
	rfi := p.item(t, "Tree protection zone")
	reminder := p.item(t, "Chase Axis on RFI-001")
	if rfi.Status != "answered" || len(rfi.Messages) != 1 || p.messages(t) != 1 || reminder.Kind != "action" || reminder.OwnerUserID == "" ||
		reminder.TargetDate == nil || *reminder.TargetDate != due {
		t.Fatalf("after: rfi %s %d, messages %d, reminder %+v", rfi.Status, len(rfi.Messages), p.messages(t), reminder)
	}

	// A reload brings each step back as it was left.
	var read struct {
		Turns []struct {
			Prepared []struct {
				State  string          `json:"state"`
				Result json.RawMessage `json:"result"`
			} `json:"prepared"`
		} `json:"turns"`
	}
	p.m.getJSON(t, "/api/projects/"+p.project+"/chat", &read)
	if got := read.Turns[0].Prepared; len(got) != 3 || got[0].State != "applied" || !strings.Contains(string(got[0].Result), `"card"`) {
		t.Fatalf("read back: %+v", read.Turns)
	}
}

// A plan stops at the first refusal: what was done stays done, the refused
// step says why in the route's words, the steps after it did not run and
// still wait. "Cancel" then dismisses what waits, with no model call.
func TestChatPlanStopsAtARefusal(t *testing.T) {
	p := newPlanFixture(t)
	for _, title := range []string{"Footings", "Slab"} {
		p.m.ops(t, p.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": title, "question": "Depth?"}))
	}
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	p.next("delivery",
		op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn."}),
		op("delivery.respond", map[string]any{"item": "RFI-002", "body": "As specified."}),
		op("delivery.add", map[string]any{"kind": "action", "title": "Check the slab", "owner": "me", "target_date": due}))
	events := p.m.chat(t, p.project, "", "Reply to both RFIs and remind me on "+due)
	conversation, turn := events[len(events)-1].ConversationID, events[len(events)-1].TurnID
	planEvent(t, events)
	p.m.ops(t, p.project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-002", "status": "withdrawn"}))

	done := p.press(t, turn)
	answer := lastAnswer(done)
	if got := strings.Join(stepsOf(done), " "); got != "done refused" || !strings.Contains(answer, "1 step done. Step 2 was refused:") ||
		!strings.Contains(answer, "withdrawn") || !strings.Contains(answer, "did not run; it still waits") {
		t.Fatalf("stopped: %s %q", got, answer)
	}
	if len(p.item(t, "Footings").Messages) != 1 || len(p.item(t, "Slab").Messages) != 0 || len(p.register(t)) != 2 {
		t.Fatal("the steps after the refusal ran, or the first did not")
	}
	var read struct {
		Turns []struct {
			Prepared []struct {
				ID     string          `json:"id"`
				State  string          `json:"state"`
				Result json.RawMessage `json:"result"`
			} `json:"prepared"`
		} `json:"turns"`
	}
	p.m.getJSON(t, "/api/projects/"+p.project+"/chat", &read)
	states := map[string]int{}
	for _, s := range read.Turns[0].Prepared {
		states[s.State]++
		if s.State == "dismissed" && !strings.Contains(string(s.Result), "withdrawn") {
			t.Fatalf("the refusal was not kept: %s", s.Result)
		}
	}
	if states["applied"] != 1 || states["dismissed"] != 1 || states["waiting"] != 1 {
		t.Fatalf("states %v", states)
	}

	calls := p.model.calls()
	cancel := p.m.chat(t, p.project, conversation, "cancel")
	if p.model.calls() != calls || !strings.HasPrefix(lastAnswer(cancel), "Dismissed") || len(p.register(t)) != 2 {
		t.Fatalf("cancel: %s %q", eventKinds(cancel), lastAnswer(cancel))
	}
}

// "Do it" presses the latest turn's plan whole, with no model call.
func TestChatPlanDoItInWords(t *testing.T) {
	p := newPlanFixture(t)
	p.m.ops(t, p.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?"}))
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	p.next("delivery",
		op("delivery.respond", map[string]any{"item": "RFI-001", "body": "As drawn.", "outcome": "answered"}),
		op("delivery.add", map[string]any{"kind": "action", "title": "Check the footings", "owner": "me", "target_date": due}))
	events := p.m.chat(t, p.project, "", "Answer RFI-001 as drawn and remind me on "+due)
	planEvent(t, events)
	calls := p.model.calls()
	began := time.Now()
	done := p.m.chat(t, p.project, events[len(events)-1].ConversationID, "Yes, do it.")
	t.Logf("a plan of 2 pressed by words in %d ms", time.Since(began).Milliseconds())
	if got := strings.Join(stepsOf(done), " "); got != "done done" || p.model.calls() != calls || p.item(t, "Footings").Status != "answered" || len(p.register(t)) != 2 {
		t.Fatalf("do it: %s, calls %d→%d", eventKinds(done), calls, p.model.calls())
	}
}

// One card holds at most twelve steps: a thirteenth prepares nothing, and
// Go says so.
func TestChatPlanHoldsTwelveSteps(t *testing.T) {
	p := newPlanFixture(t)
	p.m.ops(t, p.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "rfi", "title": "Footings", "question": "Depth?"}))
	var ops []map[string]any
	for i := 1; i <= 13; i++ {
		ops = append(ops, op("delivery.respond", map[string]any{"item": "RFI-001", "body": fmt.Sprintf("Note %d.", i)}))
	}
	p.next("delivery", ops...)
	events := p.m.chat(t, p.project, "", "Add thirteen notes to RFI-001")
	dismissed := 0
	for _, e := range events {
		if e.Type == "plan" {
			t.Fatal("a plan of more than twelve steps")
		}
		if e.Type == "dismissed" {
			dismissed++
		}
	}
	if dismissed != 12 || !strings.Contains(lastAnswer(events), "more than 12 steps") || len(p.item(t, "Footings").Messages) != 0 {
		t.Fatalf("dismissed %d, answer %q", dismissed, lastAnswer(events))
	}
}

// Issue the schedule, then send it: the send needs the schedule the first
// step issues. It is accepted when prepared, saying it uses step 1, and
// checked in full when pressed, after the issue has really run.
func TestChatPlanSendsWhatAnEarlierStepIssues(t *testing.T) {
	p := newPlanFixture(t)
	pkg, _, _ := liveContract(t, p.m, p.project)
	base := "/api/projects/" + p.project
	raw, err := os.ReadFile("../invoices/testdata/claim-pc04.md")
	if err != nil {
		t.Fatal(err)
	}
	var claim struct{ ID string }
	p.m.call(t, http.MethodPost, base+"/invoices?name=pc04.md&kind=progress_claim&package="+pkg, raw, http.StatusCreated, &claim)
	p.m.waitInvoices(t, p.project, 1)
	p.m.ops(t, p.project, "claims", http.StatusOK, op("claims.accept_claimed", map[string]any{"claim": claim.ID}))

	// Alone, a send of a schedule not yet issued is refused.
	p.next("mail", op("mail.send", map[string]any{"claim": "PC-04", "to": "builder@example.test", "subject": "Payment schedule PC-04"}))
	for _, e := range p.m.chat(t, p.project, "", "Send PC-04's schedule to builder@example.test") {
		if e.Type == "prepared" {
			t.Fatalf("a send of a schedule nobody issued was prepared: %+v", e.Card)
		}
	}

	p.next("claims",
		op("claims.issue_schedule", map[string]any{"claim": "PC-04"}),
		map[string]any{"_area": "mail", "op": "mail.send", "fields": map[string]any{"claim": "PC-04", "to": "builder@example.test", "subject": "Payment schedule PC-04"}})
	events := p.m.chat(t, p.project, "", "Issue PC-04's schedule and send it to builder@example.test")
	plan := planEvent(t, events)
	var send []string
	for _, e := range events {
		if e.Type == "prepared" && e.Card.Act == "Send" {
			send = e.Card.Lines
		}
	}
	if len(plan.Plan.Steps) != 2 || !strings.Contains(strings.Join(send, "\n"), "Uses the payment schedule issued in step 1, which runs first.") {
		t.Fatalf("plan %+v, send card %q", plan.Plan, send)
	}
	var v sendLedger
	p.m.getJSON(t, base+"/invoices", &v)
	if len(v.Claims[0].Issued) != 0 || p.messages(t) != 0 {
		t.Fatal("something was issued or sent before the press")
	}

	done := p.press(t, events[len(events)-1].TurnID)
	p.m.getJSON(t, base+"/invoices", &v)
	if got := strings.Join(stepsOf(done), " "); got != "done done" || len(v.Claims[0].Issued) != 1 || p.messages(t) != 1 {
		t.Fatalf("pressed: %s %q; issued %d, messages %d", got, lastAnswer(done), len(v.Claims[0].Issued), p.messages(t))
	}
}
