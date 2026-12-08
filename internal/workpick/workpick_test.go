package workpick

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sitewise/internal/jev"
)

func noul(p float64) jev.Answer { return jev.Answer{Type: jev.TypeNoul, Noul: p} }

func TestPickKeepsTheStrongestUpToTheCap(t *testing.T) {
	docs := []Document{{Title: "a"}, {Title: "b"}, {Title: "c"}, {Title: "d"}}
	st := NewState("Tailor the structural RFP.", docs, nil)
	res := jev.Result{Answers: map[string]jev.Answer{"d1": noul(0.6), "d2": noul(0.9), "d3": noul(0.6), "d4": noul(0.2)}}
	got := Thresholds{Cutoff: 0.5, AsksCutoff: 0.3, Cap: 2}.Pick(st, res)
	if strings.Join(got.Documents, ",") != "d2,d1" {
		t.Fatalf("strongest first, ties in the documents' order, at most the cap: %v", got.Documents)
	}
	if got.Asks != nil {
		t.Fatal("no message, no asks answer")
	}
}

func TestAnUnansweredDocumentIsLeftOut(t *testing.T) {
	st := NewState("x", []Document{{Title: "a"}, {Title: "b"}}, nil)
	got := Thresholds{Cutoff: 0.5, AsksCutoff: 0.3, Cap: 5}.Pick(st, jev.Result{Answers: map[string]jev.Answer{"d2": noul(0.7)}})
	if strings.Join(got.Documents, ",") != "d2" {
		t.Fatalf("never guessed: %v", got.Documents)
	}
}

func TestTheMessageQuestion(t *testing.T) {
	msg := &Message{From: "council@example.test", Subject: "RFI", Body: strings.Repeat("words ", 2000)}
	st := NewState("Respond.", nil, msg)
	if len([]rune(st.Message.Body)) != MaxBody {
		t.Fatalf("the body is clipped to %d: %d", MaxBody, len([]rune(st.Message.Body)))
	}
	call := Call(st, Wait)
	if _, ok := call.Questions[Asks]; !ok || call.Priority != jev.PriorityBackground || call.Deadline != 2*time.Second || call.QuestionVersion != Version {
		t.Fatalf("one background request with the asks question: %+v", call)
	}
	th := Thresholds{Cutoff: 0.5, AsksCutoff: 0.3, Cap: 5}
	low := th.Pick(st, jev.Result{Answers: map[string]jev.Answer{Asks: noul(0.1)}})
	if low.Asks == nil || *low.Asks {
		t.Fatal("a message below the cut-off asks for nothing")
	}
	none := th.Pick(st, jev.Result{})
	if none.Asks != nil {
		t.Fatal("no answer is not a no")
	}
	if off := (Thresholds{}).Pick(st, jev.Result{Answers: map[string]jev.Answer{Asks: noul(0.9)}}); off.Asks != nil || off.Documents != nil {
		t.Fatal("no cut-off picks nothing")
	}
}

func TestNoMoreThanSixtyDocumentsAreAsked(t *testing.T) {
	docs := make([]Document, 75)
	for i := range docs {
		docs[i] = Document{Title: "doc"}
	}
	call := Call(NewState("x", docs, nil), Wait)
	if len(call.Questions) != MaxDocuments {
		t.Fatalf("%d questions", len(call.Questions))
	}
	for key, q := range call.Questions {
		if !strings.Contains(q.Instructions.(string), "`documents."+key+"`") {
			t.Fatalf("each question names its own document by path: %s", key)
		}
	}
}

// The thresholds file in the repository loads, and a file for another
// wording is refused.
func TestThresholdsFile(t *testing.T) {
	th, err := Load(filepath.Join("..", "..", "data", "work"))
	if err != nil || !th.On() {
		t.Fatalf("data/work/thresholds.json: %v %+v", err, th)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "thresholds.json"), []byte(`{"question_version":"workpick-0","cutoff":0.5,"asks_cutoff":0.3,"cap":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("an old wording's cut-off must not judge new questions")
	}
	if th, err := Load(t.TempDir()); err != nil || th.On() {
		t.Fatal("no file is off")
	}
}

// The draft key is in the shape the scorer will read: every needed
// document exists in its case.
func TestTheDraftKeyIsWellFormed(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "eval", "workpick", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var key struct {
		QuestionVersion string `json:"question_version"`
		Cases           []struct {
			ID        string     `json:"id"`
			Subject   string     `json:"subject"`
			Documents []Document `json:"documents"`
			Message   *Message   `json:"message"`
			Needs     []string   `json:"needs"`
			May       []string   `json:"may"`
			Asks      *bool      `json:"asks"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &key); err != nil {
		t.Fatal(err)
	}
	if key.QuestionVersion != Version || len(key.Cases) == 0 {
		t.Fatalf("key for %q with cases", Version)
	}
	for _, c := range key.Cases {
		st := NewState(c.Subject, c.Documents, c.Message)
		for _, k := range append(append([]string{}, c.Needs...), c.May...) {
			if _, ok := st.Documents[k]; !ok {
				t.Errorf("%s names %s, which it does not hold", c.ID, k)
			}
		}
		if (c.Message == nil) != (c.Asks == nil) {
			t.Errorf("%s: a message case says whether it asks, and only a message case", c.ID)
		}
	}
}
