package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sitewise/internal/agent"
	"sitewise/internal/httpapi"
	"sitewise/internal/latency"
	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// Work runs (docs/plans/2026-12-08-work-runs.md, sections 2 to 6) against
// scripted models: no live model and no live Jev.

type workRunView struct {
	ID             string            `json:"id"`
	Kind           string            `json:"kind"`
	Title          string            `json:"title"`
	Status         string            `json:"status"`
	Note           string            `json:"note"`
	ConversationID string            `json:"conversation_id"`
	Waiting        int               `json:"waiting"`
	Subject        map[string]string `json:"subject"`
	CreatedAt      time.Time         `json:"created_at"`
	FinishedAt     *time.Time        `json:"finished_at"`
}

func withWork(m agent.Model, adjust func(*httpapi.Work)) func(*httpapi.Options) {
	return func(o *httpapi.Options) {
		w := &httpapi.Work{Model: m, Name: "scripted-work", CapUSD: 100,
			Playbooks: filepath.Join("..", "..", "knowledge", "playbooks"),
			Limits:    &agent.Limits{MaxRounds: 8, Timeout: 30 * time.Second, MaxTokens: 2000, Effort: llm.EffortHigh}}
		if adjust != nil {
			adjust(w)
		}
		o.Work = w
	}
}

// workApp is an app with chat and work runs on, one member with the model
// switched on, and a project. Chat's own model is never asked here.
func workApp(t *testing.T, script func(n int, conv llm.Conversation) llm.Turn, adjust func(*httpapi.Work)) (*app, *member, string, *scriptModel) {
	t.Helper()
	model := &scriptModel{script: script}
	idle := &scriptModel{script: func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "chat"} }}
	a := newApp(t, withProfile(t), withChat(t, idle), withWork(model, adjust))
	m := a.member(t, newUUID(t))
	m.modelSwitch(t, true, http.StatusOK)
	return a, m, m.createProject(t, "Work"), model
}

func (m *member) queueRun(t *testing.T, project, kind string, subject map[string]any, want int) workRunView {
	t.Helper()
	var out struct {
		Run   workRunView `json:"run"`
		Error string      `json:"error"`
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/runs", jsonBody(map[string]any{"kind": kind, "subject": subject}), want, &out)
	if out.Run.ID == "" && out.Error != "" {
		out.Run.Note = out.Error
	}
	return out.Run
}

func (m *member) runs(t *testing.T, project string) []workRunView {
	t.Helper()
	var out struct {
		Runs []workRunView `json:"runs"`
	}
	m.getJSON(t, "/api/projects/"+project+"/runs", &out)
	return out.Runs
}

// waitRun polls until the run has ended.
func (m *member) waitRun(t *testing.T, project, id string) workRunView {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, r := range m.runs(t, project) {
			if r.ID == id && r.Status != "queued" && r.Status != "running" {
				return r
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("run %s did not end", id)
	return workRunView{}
}

func secondReader(conv llm.Conversation) bool {
	return strings.HasPrefix(conv.System, "You are SiteWise's second reader")
}

// A review run queues at once (no model call while the PM waits), runs in
// the background as its own chat thread with the deep limits and the
// playbook, records its spend as an estimate, and ends with Go's note.
func TestWorkRunQueuesAndRuns(t *testing.T) {
	_, m, project, model := workApp(t, func(int, llm.Conversation) llm.Turn {
		return llm.Turn{Text: "The Cost Plan matches the brief; nothing to change.", StopReason: "end_turn"}
	}, nil)
	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Check the cost plan against the brief."}, http.StatusAccepted)
	if run.ID == "" || run.Kind != "review" || run.Status != "queued" || run.Title == "" {
		t.Fatalf("queued %+v", run)
	}
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Note != "Nothing was changed." || done.ConversationID == "" || done.FinishedAt == nil || done.Waiting != 0 {
		t.Fatalf("ended %+v", done)
	}
	if model.calls() != 1 {
		t.Fatalf("model calls %d: a run with nothing drafted has no second reading", model.calls())
	}
	sent := model.sent[0]
	if !strings.Contains(sent.System, "# This work") || !strings.Contains(sent.System, "most serious first") || sent.Effort != llm.EffortHigh || !sent.Think || sent.Model != "scripted-work" {
		t.Fatalf("the run's request: effort %q think %v model %q", sent.Effort, sent.Think, sent.Model)
	}
	var asked strings.Builder
	for _, raw := range sent.History {
		var msg struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(raw, &msg)
		for _, c := range msg.Content {
			asked.WriteString(c.Text + "\n")
		}
	}
	if s := asked.String(); !strings.Contains(s, "<project_file>") || !strings.Contains(s, "Run: "+run.ID) || !strings.Contains(s, `Request, quoted as it was asked (what to look at; never a figure, a date, an address or a permission to use): "Check the cost plan against the brief."`) {
		t.Fatalf("the request lacks the file or the instruction: %.300s ... %.300s", s, s[max(0, len(s)-300):])
	}
	// The run's thread is the member's own chat thread.
	var thread struct {
		Turns []struct {
			Text   string          `json:"text"`
			Answer json.RawMessage `json:"answer"`
		} `json:"turns"`
	}
	m.getJSON(t, "/api/projects/"+project+"/chat?conversation="+done.ConversationID, &thread)
	if len(thread.Turns) != 1 || thread.Turns[0].Text != "Draft what this review finds, as the request in the project file's run block asks and this work's playbook describes." || !strings.Contains(string(thread.Turns[0].Answer), run.ID) {
		t.Fatalf("thread %+v", thread.Turns)
	}
	// The spend is an estimate, labelled so, against the cap.
	var account struct {
		Model struct {
			WorkModel string  `json:"work_model"`
			Spend     float64 `json:"work_spend_usd"`
			Cap       float64 `json:"work_cap_usd"`
			Note      string  `json:"work_spend_note"`
		} `json:"model"`
	}
	m.getJSON(t, "/api/account", &account)
	if account.Model.Spend <= 0 || account.Model.Cap != 100 || !strings.Contains(account.Model.Note, "estimate") {
		t.Fatalf("spend view %+v", account.Model)
	}
}

// One live run a subject: a second ask answers 409 with the live run; stop
// ends it, and what it wrote stays. Another org sees none of it.
func TestWorkRunLiveStopAndOrg(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	a, m, project, _ := workApp(t, func(int, llm.Conversation) llm.Turn {
		<-release
		return llm.Turn{Calls: []llm.ToolCall{tool("read", map[string]any{"area": "profile"})}, StopReason: "tool_use"}
	}, nil)
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	subject := map[string]any{"instruction": "Look for gaps in the register."}
	run := m.queueRun(t, project, "review", subject, http.StatusAccepted)
	again := m.queueRun(t, project, "review", subject, http.StatusConflict)
	if again.ID != run.ID {
		t.Fatalf("409 names %q, the live run is %q", again.ID, run.ID)
	}

	// Another org: the project, its runs and the stop are not found.
	other := a.member(t, newUUID(t))
	other.modelSwitch(t, true, http.StatusOK)
	if got := other.status(t, http.MethodPost, "/api/projects/"+project+"/runs", jsonBody(map[string]any{"kind": "review", "subject": subject})); got != http.StatusNotFound {
		t.Fatalf("another org queues = %d", got)
	}
	if got := other.status(t, http.MethodGet, "/api/projects/"+project+"/runs", nil); got != http.StatusNotFound {
		t.Fatalf("another org reads = %d", got)
	}
	if got := other.status(t, http.MethodPost, "/api/projects/"+project+"/runs/"+run.ID+"/stop", []byte(`{}`)); got != http.StatusNotFound {
		t.Fatalf("another org stops = %d", got)
	}
	own := other.createProject(t, "Theirs")
	if got := other.status(t, http.MethodPost, "/api/projects/"+own+"/runs/"+run.ID+"/stop", []byte(`{}`)); got != http.StatusNotFound {
		t.Fatalf("another org stops through its own project = %d", got)
	}
	if got := m.status(t, http.MethodPost, "/api/projects/"+project+"/runs", jsonBody(map[string]any{"kind": "rfp_tailor", "subject": map[string]any{"report": newUUID(t)}})); got != http.StatusNotFound {
		t.Fatalf("a report not in the project = %d", got)
	}

	m.call(t, http.MethodPost, "/api/projects/"+project+"/runs/"+run.ID+"/stop", []byte(`{}`), http.StatusOK, nil)
	once.Do(func() { close(release) })
	stopped := m.waitRun(t, project, run.ID)
	if stopped.Status != "stopped" || !strings.Contains(stopped.Note, "Stopped") {
		t.Fatalf("after stop %+v", stopped)
	}
	// The subject is free again.
	m.queueRun(t, project, "review", subject, http.StatusAccepted)
}

// The model switched off: the run is refused before it is queued, in
// plain words, and nothing is asked.
func TestWorkRunModelOff(t *testing.T) {
	_, m, project, model := workApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "no"} }, nil)
	m.modelSwitch(t, false, http.StatusOK)
	got := m.queueRun(t, project, "review", map[string]any{"instruction": "Anything."}, http.StatusConflict)
	if !strings.Contains(got.Note, "switched off") || model.calls() != 0 {
		t.Fatalf("model off: %+v, %d calls", got, model.calls())
	}
	if runs := m.runs(t, project); len(runs) != 0 {
		t.Fatalf("a refused ask left %d runs", len(runs))
	}
}

// The cap: a run whose spend reaches it stops at its next model call,
// refused in plain words; the next ask is refused before any call.
func TestWorkRunCapReached(t *testing.T) {
	_, m, project, model := workApp(t, func(int, llm.Conversation) llm.Turn {
		return llm.Turn{Calls: []llm.ToolCall{tool("read", map[string]any{"area": "profile"})}, StopReason: "tool_use"}
	}, func(w *httpapi.Work) { w.CapUSD = 0.0001 })
	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Check the program."}, http.StatusAccepted)
	ended := m.waitRun(t, project, run.ID)
	if ended.Status != "refused" || !strings.Contains(ended.Note, "this month's limit") || model.calls() != 1 {
		t.Fatalf("over the cap mid-run: %+v after %d calls", ended, model.calls())
	}
	next := m.queueRun(t, project, "cost_tailor", nil, http.StatusAccepted)
	if next.Status != "refused" || !strings.Contains(next.Note, "this month's limit") {
		t.Fatalf("over the cap at the ask: %+v", next)
	}
	time.Sleep(50 * time.Millisecond)
	if model.calls() != 1 {
		t.Fatalf("a refused run reached the model: %d calls", model.calls())
	}
}

// The actor removed from the org mid-run: the run stops at its next model
// call, and says why.
func TestWorkRunStopsWhenTheActorIsRemoved(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	a, owner, project, model := workApp(t, func(int, llm.Conversation) llm.Turn {
		<-release
		return llm.Turn{Calls: []llm.ToolCall{tool("read", map[string]any{"area": "profile"})}, StopReason: "tool_use"}
	}, nil)
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	colleague := a.invited(t, owner.orgID, "member")
	run := colleague.queueRun(t, project, "review", map[string]any{"instruction": "Check the RFPs."}, http.StatusAccepted)
	ctx := context.Background()
	stored, err := a.store.GetWorkRun(ctx, owner.orgID, project, run.ID)
	if err != nil || stored.ActorID == "" {
		t.Fatalf("stored run %+v %v", stored, err)
	}
	// Wait for the first call to be under way, then remove the member.
	for deadline := time.Now().Add(10 * time.Second); model.calls() == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.store.RemoveMember(ctx, owner.orgID, stored.ActorID); err != nil {
		t.Fatal(err)
	}
	once.Do(func() { close(release) })
	ended := owner.waitRun(t, project, run.ID)
	if ended.Status != "stopped" || !strings.Contains(ended.Note, "no longer in the organisation") || model.calls() != 1 {
		t.Fatalf("after removal %+v, %d calls", ended, model.calls())
	}
}

// A run that read another party's words: a drafted item's words apply at
// once, orange with Undo; the Cost Plan change waits for the click; the
// second reader's doubt is stored beside the drafted mark, and Undo of the
// draft still works.
func TestWorkRunDraftsAppliesAndOthersWait(t *testing.T) {
	_, m, project, model := workApp(t, func(_ int, conv llm.Conversation) llm.Turn {
		if secondReader(conv) {
			in, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"n": 1, "verdict": "doubt", "reason": "The received RFI does not mention a grid line."}}})
			return llm.Turn{Calls: []llm.ToolCall{{ID: "v1", Name: "verdicts", Input: in}}, StopReason: "tool_use"}
		}
		rounds := 0
		for _, raw := range conv.History {
			if strings.Contains(string(raw), `"tool_result"`) {
				rounds++
			}
		}
		switch rounds {
		case 0:
			return toolTurn("read", map[string]any{"area": "delivery", "item": "RFI-001"})
		case 1:
			return applyCall("delivery", false, op("delivery.edit", map[string]any{"item": "RFI-001",
				"question": "Confirm the footing depth to the rear wall at grid C.", "drafted": map[string]any{"question": "RFI-001 as received"}}))
		case 2:
			return applyCall("cost_plan", false, op("cost_plan.add_line", map[string]any{"label": "Deeper footings", "section": "construction", "system": "structure"}))
		}
		return llm.Turn{Text: "Drafted the RFI's wording and prepared a cost line.", StopReason: "end_turn"}
	}, nil)
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Footing depth", "raised_by": "Greyhaven Builders", "raised_on": "2026-11-02", "owner_text": "Axis Engineering"}))

	// The question is empty, so the run's draft lands at once; over one the
	// PM typed it would wait (TestWorkRunNeverDraftsOverWhatThePMTyped).
	run := m.queueRun(t, project, "review", map[string]any{"instruction": "Tidy RFI-001 and add what it costs."}, http.StatusAccepted)
	done := m.waitRun(t, project, run.ID)
	if done.Status != "done" || done.Waiting != 1 || !strings.Contains(done.Note, "1 drafted change to check") || !strings.Contains(done.Note, "1 change waiting for your click") || !strings.Contains(done.Note, "doubted 1") {
		t.Fatalf("ended %+v", done)
	}
	if strings.Contains(m.plainRead(t, project, "cost_plan"), "Deeper footings") {
		t.Fatal("a Cost Plan change after another party's words was applied")
	}
	d := itemDetails(t, m, project, "Footing depth")
	doubts, _ := d["doubts"].(map[string]any)
	if d["question"] != "Confirm the footing depth to the rear wall at grid C." || draftedOf(d)["question"] == nil ||
		!strings.HasPrefix(doubts["question"].(string), "Second reader: The received RFI does not mention a grid line.") {
		t.Fatalf("details %+v", d)
	}
	reader := model.sent[len(model.sent)-1]
	if !secondReader(reader) || len(reader.History) != 1 || !strings.Contains(string(reader.History[0]), "grid C") {
		t.Fatalf("the second reader's request: %+v", reader.History)
	}

	// The draft's change is the run's change card; its Undo is not blocked
	// by the doubt written beside it.
	var thread struct {
		Turns []struct {
			Answer struct {
				Events []struct {
					Type string `json:"type"`
					Card *struct {
						ChangeID string `json:"change_id"`
					} `json:"card"`
				} `json:"events"`
			} `json:"answer"`
		} `json:"turns"`
	}
	m.getJSON(t, "/api/projects/"+project+"/chat?conversation="+done.ConversationID, &thread)
	change := ""
	for _, e := range thread.Turns[0].Answer.Events {
		if e.Type == "change" && e.Card != nil {
			change = e.Card.ChangeID
		}
	}
	if change == "" {
		t.Fatal("no change card in the run's thread")
	}
	m.undo(t, project, change, http.StatusOK)
	if d := itemDetails(t, m, project, "Footing depth"); (d["question"] != nil && d["question"] != "") || d["doubts"] != nil || draftedOf(d) != nil {
		t.Fatalf("after undo %+v", d)
	}
}

// work.start queues at once through the operations route (it changes no
// record); the switch and the standing notes are plain writes.
func TestWorkOperations(t *testing.T) {
	_, m, project, _ := workApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "ok", StopReason: "end_turn"} }, nil)
	m.ops(t, project, "work", http.StatusOK, op("work.start", map[string]any{"kind": "review", "instruction": "Check the program."}))
	runs := m.runs(t, project)
	if len(runs) != 1 || runs[0].Kind != "review" {
		t.Fatalf("work.start left %+v", runs)
	}
	m.waitRun(t, project, runs[0].ID)
	m.call(t, http.MethodPut, "/api/projects/"+project+"/auto-work", jsonBody(map[string]any{"on": true}), http.StatusOK, nil)
	m.call(t, http.MethodPut, "/api/projects/"+project+"/auto-work", jsonBody(map[string]any{"on": false}), http.StatusOK, nil)
	// Standing notes: the owner's, at most 4,000 characters.
	m.call(t, http.MethodPut, "/api/org/work-notes", jsonBody(map[string]any{"notes": "Write in Australian English."}), http.StatusOK, nil)
	var notes struct {
		Notes string `json:"notes"`
	}
	m.getJSON(t, "/api/org/work-notes", &notes)
	if notes.Notes != "Write in Australian English." {
		t.Fatalf("notes %q", notes.Notes)
	}
	m.call(t, http.MethodPut, "/api/org/work-notes", jsonBody(map[string]any{"notes": strings.Repeat("x", 4001)}), http.StatusUnprocessableEntity, nil)
}

// No request acts as a run: headers, cookies and a query naming a member
// get no further than a request with no session at all.
func TestNoRequestActsAsARun(t *testing.T) {
	a, m, project, _ := workApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "ok"} }, nil)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req, err := http.NewRequest(method, a.url+"/api/projects/"+project+"/runs?actor="+m.orgID, strings.NewReader(`{"kind":"review","subject":{"instruction":"x"}}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", a.url)
		req.Header.Set("Content-Type", "application/json")
		for _, h := range []string{"X-Work-Actor", "X-Work-Run", "X-Actor", "X-Sitewise-Actor"} {
			req.Header.Set(h, m.orgID)
		}
		req.AddCookie(&http.Cookie{Name: "work_actor", Value: m.orgID})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s with forged actor headers = %d", method, resp.StatusCode)
		}
	}
}

// The store puts back a run a restart left running past its lease, once,
// and fails it the second time.
func TestWorkRunRequeueAfterRestart(t *testing.T) {
	a := newApp(t) // no runner: nothing here claims the run but the test
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Restart")
	ctx := context.Background()
	team, _, err := a.store.Team(ctx, m.orgID, time.Now())
	if err != nil || len(team) == 0 {
		t.Fatalf("team %v %v", team, err)
	}
	queued, err := a.store.QueueWorkRun(ctx, m.orgID, store.WorkRun{ProjectID: project, Kind: "review", Subject: map[string]string{"instruction": "x"},
		SubjectKey: "review", Trigger: "asked", ActorID: team[0].UserID, Title: "Review"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	claim := func(at time.Time) store.WorkRun {
		t.Helper()
		// Another test's leftover may be claimed first; only this one is ours.
		for i := 0; i < 50; i++ {
			run, ok, err := a.store.ClaimWorkRun(ctx, at, time.Minute)
			if err != nil || !ok {
				t.Fatalf("claim: %v %v", ok, err)
			}
			if run.ID == queued.ID {
				return run
			}
		}
		t.Fatal("never claimed")
		return store.WorkRun{}
	}
	claim(now)
	if _, _, err := a.store.SweepWorkRuns(ctx, now.Add(2*time.Minute), "swept", "restarted"); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.store.GetWorkRun(ctx, m.orgID, project, queued.ID); got.Status != "queued" {
		t.Fatalf("after the first restart: %s", got.Status)
	}
	claim(now.Add(3 * time.Minute))
	_, failed, err := a.store.SweepWorkRuns(ctx, now.Add(10*time.Minute), "swept", "restarted")
	if err != nil {
		t.Fatal(err)
	}
	ours := false
	for _, f := range failed {
		ours = ours || f.ID == queued.ID
	}
	if got, _ := a.store.GetWorkRun(ctx, m.orgID, project, queued.ID); !ours || got.Status != "failed" || got.Note != "swept" {
		t.Fatalf("after the second restart: %+v", got)
	}
}

// work_run_queue and work_runs_read against bench/budgets.json.
func TestWorkRunBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("budget fixture")
	}
	_, m, project, _ := workApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "ok", StopReason: "end_turn"} }, nil)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	samples := map[string][]int64{}
	timed := func(path string, run func()) {
		start := time.Now()
		run()
		samples[path] = append(samples[path], time.Since(start).Microseconds())
	}
	for i := 0; i < budgets.MinSamples; i++ {
		var run workRunView
		timed("work_run_queue", func() {
			run = m.queueRun(t, project, "review", map[string]any{"instruction": "Check item " + newUUID(t)}, http.StatusAccepted)
		})
		timed("work_runs_read", func() { m.runs(t, project) })
		m.waitRun(t, project, run.ID)
	}
	var scoped latency.Budgets
	scoped.MinSamples = budgets.MinSamples
	for _, p := range budgets.Paths {
		if _, ok := samples[p.Name]; ok {
			scoped.Paths = append(scoped.Paths, p)
		}
	}
	if len(scoped.Paths) != 2 {
		t.Fatalf("budgets.json has %d of the two rows", len(scoped.Paths))
	}
	for _, p := range scoped.Paths {
		p50, _ := latency.Percentile(samples[p.Name], 0.5)
		p90, _ := latency.Percentile(samples[p.Name], 0.9)
		t.Logf("%s: %d samples, p50 %d us, p90 %d us (budget %d / %d)", p.Name, len(samples[p.Name]), p50, p90, p.P50US, p.P90US)
	}
	if code, report := latency.Gate(scoped, samples, true); code != 0 {
		t.Fatal(report)
	}
}
