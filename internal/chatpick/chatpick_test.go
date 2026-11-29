package chatpick

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sitewise/internal/jev"
)

func nouls(p map[string]float64) jev.Result {
	res := jev.Result{Answers: map[string]jev.Answer{}}
	for id, v := range p {
		res.Answers[id] = jev.Answer{Type: jev.TypeNoul, Noul: v}
	}
	return res
}

func TestPick(t *testing.T) {
	th := Thresholds{Cutoff: 0.5, Within: 0.25, Cap: 3}
	for name, c := range map[string]struct {
		res  jev.Result
		want string
	}{
		"past the cut-off, strongest first":  {nouls(map[string]float64{"program": 0.7, "cost_plan": 0.9, "profile": 0.49}), "cost_plan program"},
		"at the cut-off counts":              {nouls(map[string]float64{"program": 0.5}), "program"},
		"capped":                             {nouls(map[string]float64{"program": 0.7, "cost_plan": 0.9, "profile": 0.75, "tender": 0.8}), "cost_plan tender profile"},
		"within the margin of the strongest": {nouls(map[string]float64{"program": 0.6, "cost_plan": 0.9, "profile": 0.65}), "cost_plan profile"},
		"the margin holds at its edge":       {nouls(map[string]float64{"program": 0.5, "cost_plan": 0.75}), "cost_plan program"},
		"a tie keeps the listed order":       {nouls(map[string]float64{"program": 0.8, "cost_plan": 0.8}), "cost_plan program"},
		"nothing passes":                     {nouls(map[string]float64{"program": 0.2}), ""},
		"no answers":                         {jev.Result{}, ""},
		"an id that is not a place":          {nouls(map[string]float64{"payroll": 0.99}), ""},
		"an answer of another type": {jev.Result{Answers: map[string]jev.Answer{"program": {Type: jev.TypeChoice, Choice: "yes"},
			"cost_plan": {Type: jev.TypeNoul, Noul: 0.7}}}, "cost_plan"},
	} {
		if got := strings.Join(th.Pick(c.res), " "); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	// With no cut-off, no margin or no cap nothing is picked, however sure
	// Jev is.
	for _, off := range []Thresholds{{}, {Cutoff: 0.5, Cap: 3}, {Within: 0.25, Cap: 3}, {Cutoff: 0.5, Within: 0.25}} {
		if got := off.Pick(nouls(map[string]float64{"program": 0.99})); got != nil || off.On() {
			t.Errorf("%+v picked %v", off, got)
		}
	}
}

// The questions are the wording TypeSafe's noul page asks for: one yes/no
// per place, a high value meaning yes, no negation, and the state's values
// named by path only when the state has them.
func TestCallAsksOneNoulPerPlace(t *testing.T) {
	call := Call(State{Question: "When is the slab RFI due?"}, 500*time.Millisecond)
	if len(call.Questions) != len(Places) || call.Priority != jev.PriorityInteractive || call.QuestionVersion != Version || call.Deadline != 500*time.Millisecond {
		t.Fatalf("call %+v", call)
	}
	for _, p := range Places {
		q := call.Questions[p.ID]
		text, _ := q.Instructions.(string)
		if q.Type != jev.TypeNoul || !strings.HasSuffix(text, "Is the answer, or a part of it, found in "+p.Name+"?") {
			t.Errorf("%s: %q", p.ID, text)
		}
		// The question itself carries no negation and names no path the
		// state lacks; the boundary is in the criteria.
		for _, bad := range []string{" not ", " never ", " no ", "n't", "`previous`", "`on_screen`"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s: the question has %q: %s", p.ID, bad, text)
			}
		}
		crit, _ := q.Criteria.(map[string]string)
		if len(crit) != 2 || !strings.Contains(crit["true"], p.Holds) || !strings.Contains(crit["false"], p.Elsewhere) {
			t.Errorf("%s: criteria %v", p.ID, q.Criteria)
		}
		if p.Name == "" || p.Holds == "" || p.Elsewhere == "" || Name(p.ID) != p.Name {
			t.Errorf("%s: a place needs a name, what it holds and what it does not", p.ID)
		}
	}
	raw, _ := json.Marshal(call.State)
	if string(raw) != `{"question":"When is the slab RFI due?"}` {
		t.Fatalf("state %s", raw)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if th, err := Load(dir); err != nil || th.On() {
		t.Fatalf("a missing file is no cut-off: %+v %v", th, err)
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "thresholds.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"question_version":"` + Version + `","cutoff":0.4,"within":0.2,"cap":3}`)
	if th, err := Load(dir); err != nil || th.Cutoff != 0.4 || th.Within != 0.2 || th.Cap != 3 || !th.On() {
		t.Fatalf("%+v %v", th, err)
	}
	for _, bad := range []string{
		`{"question_version":"chatpick-0","cutoff":0.4,"within":0.2,"cap":3}`,
		`{"question_version":"` + Version + `","cutoff":0,"within":0.2,"cap":3}`,
		`{"question_version":"` + Version + `","cutoff":1.2,"within":0.2,"cap":3}`,
		`{"question_version":"` + Version + `","cutoff":0.4,"cap":3}`,
		`{"question_version":"` + Version + `","cutoff":0.4,"within":0.2,"cap":0}`,
		`{"question_version":"` + Version + `","cutoff":0.4,"within":0.2,"cap":99}`,
		`not json`,
	} {
		write(bad)
		if th, err := Load(dir); err == nil {
			t.Errorf("%s loaded as %+v", bad, th)
		}
	}
}

// The repo's own cut-off file loads for this wording.
func TestRepoThresholdsLoad(t *testing.T) {
	th, err := Load(filepath.Join("..", "..", "data", "chat"))
	if err != nil || !th.On() {
		t.Fatalf("data/chat/thresholds.json: %+v %v", th, err)
	}
}

// Read takes what Go read ahead and the model's own calls from a turn's
// messages.
func TestRead(t *testing.T) {
	msgs := []json.RawMessage{
		json.RawMessage(`{"role":"user","content":[{"type":"text","text":"<project_outline>x</project_outline>\n\n<already_read area=\"cost_plan\">\nlines\n</already_read>\n\n<pm_message>read program</pm_message>"}]}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"text","text":"Reading."},{"type":"tool_use","id":"a","name":"read","input":{"area":"program"}},{"type":"tool_use","id":"b","name":"passages","input":{"words":"rock"}}]}`),
		json.RawMessage(`{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"<already_read area=\"shares\">"}]}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"tool_use","id":"c","name":"read","input":{"area":"program"}},{"type":"tool_use","id":"d","name":"apply","input":{"area":"invoices"}},{"type":"tool_use","id":"e","name":"read","input":{"area":"nowhere"}}]}`),
		json.RawMessage(`{"role":"user","content":"plain"}`),
	}
	if got := strings.Join(Read(msgs), " "); got != "cost_plan program passages" {
		t.Fatalf("got %q", got)
	}
}
