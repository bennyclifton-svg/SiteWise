package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"sitewise/internal/chatpick"
	"sitewise/internal/httpapi"
	"sitewise/internal/jev"
	"sitewise/internal/llm"
)

// pickAsker is a stand-in Jev for the chat pick: it answers every place
// with the probability the test gives it (0.05 otherwise), after a delay.
type pickAsker struct {
	mu    sync.Mutex
	calls []jev.Call
	yes   map[string]float64
	delay time.Duration
	err   error
}

func (p *pickAsker) Ask(ctx context.Context, call jev.Call) (jev.Result, error) {
	p.mu.Lock()
	p.calls = append(p.calls, call)
	p.mu.Unlock()
	if p.delay > 0 {
		select {
		case <-time.After(p.delay):
		case <-ctx.Done():
			return jev.Result{}, ctx.Err()
		}
	}
	if p.err != nil {
		return jev.Result{}, p.err
	}
	res := jev.Result{Answers: map[string]jev.Answer{}}
	for id := range call.Questions {
		v, ok := p.yes[id]
		if !ok {
			v = 0.05
		}
		res.Answers[id] = jev.Answer{Type: jev.TypeNoul, Noul: v}
	}
	return res, nil
}

func (p *pickAsker) sent() []jev.Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]jev.Call{}, p.calls...)
}

// pickApp is a chat app whose model answers in words and whose pick is the
// stand-in. adjust may change the pick before the server starts.
func pickApp(t *testing.T, asker *pickAsker, adjust func(*httpapi.ChatPick)) (*member, string, *scriptModel) {
	t.Helper()
	model := &scriptModel{script: func(int, llm.Conversation) llm.Turn {
		return llm.Turn{Text: "It is in hand.", StopReason: "end_turn"}
	}}
	a := newApp(t, withProfile(t), withChat(t, model), func(o *httpapi.Options) {
		o.Chat.Pick = &httpapi.ChatPick{Ask: asker, Thresholds: chatpick.Thresholds{Cutoff: 0.5, Within: 0.25, Cap: 3}}
		if adjust != nil {
			adjust(o.Chat.Pick)
		}
	})
	m := a.member(t, newUUID(t))
	m.modelSwitch(t, true, http.StatusOK)
	return m, m.createProject(t, "Pick"), model
}

// readAheadOf is the places the model was handed already read, in order.
func readAheadOf(t *testing.T, model *scriptModel) []string {
	t.Helper()
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.sent) == 0 {
		t.Fatal("the model was not asked")
	}
	history := model.sent[0].History
	var msg struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(history[len(history)-1], &msg); err != nil || len(msg.Content) == 0 {
		t.Fatalf("the PM's turn: %v", err)
	}
	var out []string
	for _, part := range strings.Split(msg.Content[0].Text, `<already_read area="`)[1:] {
		out = append(out, part[:strings.Index(part, `"`)])
	}
	return out
}

// A question no keyword names is read ahead from the places Jev picked,
// strongest first, and the model answers in one round. Jev is sent the PM's
// words and one yes/no question per place, and nothing else.
func TestChatPickReadsAheadWhatJevPicks(t *testing.T) {
	asker := &pickAsker{yes: map[string]float64{"program": 0.7, "cost_plan": 0.9, "procurement": 0.6, "profile": 0.3}}
	m, project, model := pickApp(t, asker, nil)
	events := m.chat(t, project, "", "Are we exposed on the façade?")
	if done := events[len(events)-1]; done.Rounds != 1 {
		t.Fatalf("rounds = %d", done.Rounds)
	}
	if got := strings.Join(readAheadOf(t, model), " "); got != "cost_plan program" {
		t.Fatalf("read ahead %q, want the two picks past the cut-off and near the strongest, strongest first", got)
	}
	calls := asker.sent()
	if len(calls) != 1 {
		t.Fatalf("Jev was asked %d times in one turn; a turn makes one call", len(calls))
	}
	call := calls[0]
	if call.Priority != jev.PriorityInteractive || call.QuestionVersion != chatpick.Version || call.Deadline <= 0 || call.Deadline > time.Second || len(call.Images) != 0 {
		t.Fatalf("call %+v", call)
	}
	if len(call.Questions) != len(chatpick.Places) {
		t.Fatalf("%d questions, want one per place (%d)", len(call.Questions), len(chatpick.Places))
	}
	for id, q := range call.Questions {
		text, _ := q.Instructions.(string)
		if q.Type != jev.TypeNoul || q.Criteria == nil || !strings.Contains(text, "`question`") || chatpick.Name(id) == "" {
			t.Errorf("question %s: %+v", id, q)
		}
	}
	// The state is the PM's question and nothing else: no outline, no
	// record, no document text.
	raw, _ := json.Marshal(call.State)
	if string(raw) != `{"question":"Are we exposed on the façade?"}` {
		t.Fatalf("state %s", raw)
	}
}

// At most Cap places are read ahead, however many pass.
func TestChatPickReadsAtMostTheCap(t *testing.T) {
	asker := &pickAsker{yes: map[string]float64{"cost_plan": 0.9, "program": 0.85, "procurement": 0.8, "profile": 0.75, "attention": 0.7}}
	m, project, model := pickApp(t, asker, nil)
	m.chat(t, project, "", "How is the project going?")
	if got := strings.Join(readAheadOf(t, model), " "); got != "cost_plan program procurement" {
		t.Fatalf("read ahead %q", got)
	}
}

// A command is never sent to Jev, whatever it names and however politely
// it is put: it keeps its time, and nothing Jev picked can make its change
// wait for a click.
func TestChatPickIsNotAskedAboutACommand(t *testing.T) {
	for _, text := range []string{
		"Set the budget for mechanical to $120,000",
		"Can you add a joinery line to Fitout?",
		"Could you please rename the Planning stage to Approvals?",
		"Please open the award dialog for Hartley",
	} {
		asker := &pickAsker{yes: map[string]float64{"profile": 0.99}}
		m, project, model := pickApp(t, asker, nil)
		m.chat(t, project, "", text)
		if len(asker.sent()) != 0 || contains(readAheadOf(t, model), "profile") {
			t.Fatalf("%q called Jev %d times and read ahead %v", text, len(asker.sent()), readAheadOf(t, model))
		}
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// A Jev that stalls, fails or picks nothing leaves the turn on the keyword
// list, and a stalled one holds the turn no longer than the wait.
func TestChatPickFallsBackToTheKeywordList(t *testing.T) {
	for name, asker := range map[string]*pickAsker{
		"stalled": {delay: 5 * time.Second, yes: map[string]float64{"program": 0.9}},
		"failed":  {err: jev.ErrCircuitOpen},
		"refused": {err: errors.New("402 payment required")},
		"none":    {yes: map[string]float64{"program": 0.4}},
	} {
		t.Run(name, func(t *testing.T) {
			m, project, model := pickApp(t, asker, func(p *httpapi.ChatPick) { p.Wait = 100 * time.Millisecond })
			began := time.Now()
			events := m.chat(t, project, "", "What's the total budget?")
			if took := time.Since(began); took > 3*time.Second {
				t.Fatalf("the turn took %s behind Jev", took)
			}
			if events[len(events)-1].Type != "done" || events[len(events)-1].Rounds != 1 {
				t.Fatalf("events %s", eventKinds(events))
			}
			if got := strings.Join(readAheadOf(t, model), " "); got != "cost_plan" {
				t.Fatalf("read ahead %q, want the keyword list's cost_plan", got)
			}
			if len(asker.sent()) != 1 {
				t.Fatalf("Jev was asked %d times; a failure is not retried", len(asker.sent()))
			}
		})
	}
}

// A follow-up carries the question before and where it was answered from,
// and the screen's name as Go holds it. The keys of the state are fixed.
func TestChatPickSeesTheLastQuestionAndTheScreen(t *testing.T) {
	asker := &pickAsker{yes: map[string]float64{"cost_plan": 0.9}}
	m, project, _ := pickApp(t, asker, nil)
	first := m.chat(t, project, "", "What's the total budget?")
	m.chatOn(t, project, first[len(first)-1].ConversationID, "And what about last month?", map[string]any{"view": "costs"})
	calls := asker.sent()
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	raw, _ := json.Marshal(calls[1].State)
	var st map[string]json.RawMessage
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range st {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, " ") != "on_screen previous question" {
		t.Fatalf("state keys %v", keys)
	}
	want := `{"question":"And what about last month?","on_screen":"Cost Plan","previous":{"question":"What's the total budget?","answered_from":["the cost plan"]}}`
	if string(raw) != want {
		t.Fatalf("state\n got %s\nwant %s", raw, want)
	}
	text, _ := calls[1].Questions["invoices"].Instructions.(string)
	if !strings.Contains(text, "`previous`") || !strings.Contains(text, "`on_screen`") {
		t.Fatalf("a follow-up's question does not name the context: %s", text)
	}
	first1, _ := calls[0].Questions["invoices"].Instructions.(string)
	if strings.Contains(first1, "`previous`") || strings.Contains(first1, "`on_screen`") {
		t.Fatalf("a first question names context the state does not have: %s", first1)
	}
}

// The pick runs only for the organisations the server names.
func TestChatPickRunsOnlyForNamedOrgs(t *testing.T) {
	asker := &pickAsker{yes: map[string]float64{"program": 0.9}}
	m, project, model := pickApp(t, asker, func(p *httpapi.ChatPick) { p.Orgs = map[string]bool{"another-org": true} })
	m.chat(t, project, "", "What's the total budget?")
	if len(asker.sent()) != 0 {
		t.Fatal("Jev was asked for an org the server did not name")
	}
	if got := strings.Join(readAheadOf(t, model), " "); got != "cost_plan" {
		t.Fatalf("read ahead %q, want the keyword list", got)
	}
}
