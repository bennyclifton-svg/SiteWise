// Package workpick is Jev's pick of what a work run reads, made once before
// the model is asked (docs/plans/2026-12-08-work-runs.md, section 3; owner
// decision, 8 December 2026).
//
// One request carries one yes/no question per filed document, "does this
// document bear on the run's subject", and for a run that answers a message
// one more, "does this message ask the project team for anything". It
// follows TypeSafe's patterns page: many Noul questions in one request,
// answered in parallel, with the code deciding what the combination means
// (https://docs.typesafe.ai/patterns, speculative fan-out and
// checklists). Each question names the state's value by its path and puts
// the boundary between yes and no in its criteria
// (https://docs.typesafe.ai/concepts/how-to-build-with-system-one). A
// noul's value is a probability, and the cut-off is set by what an error
// costs (https://docs.typesafe.ai/confidence): a document wrongly left out
// is still listed by id in the project file for the model to read, so the
// cut-off leans low; a message wrongly judged to ask for nothing ends the
// run with no draft, so "asks" leans lower still.
//
// The state is Go's labels for each document (its title, kind, discipline,
// number and revision as filing recorded them) and, for a respond run, the
// message's sender, subject and body, clipped. It holds no document text:
// "accuracy falls as the state grows with content unrelated to the
// decision" (https://docs.typesafe.ai/model-jaggedness/jev-1.13).
//
// The pick is never shown, is never a record and changes nothing. Its
// cut-off is engineering's (data/work/thresholds.json) and its key
// (data/eval/workpick/) is a draft the agent wrote.
package workpick

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"sitewise/internal/jev"
)

// Version names the wording of the questions and the shape of the state. A
// cut-off fitted for another wording is refused (Load).
const Version = "workpick-1"

// MaxDocuments is the most documents one request asks about: the newest
// revisions only, newest first.
const MaxDocuments = 60

// Asks is the id of the message question.
const Asks = "asks"

// Wait is the longest a run waits for the pick, queueing included. Past it
// the run goes on with Go's own ranking.
const Wait = 2 * time.Second

// MaxBody bounds the message's words sent to Jev.
const MaxBody = 4000

// Document is one filed document as filing labelled it.
type Document struct {
	Title      string `json:"title"`
	Kind       string `json:"kind,omitempty"`
	Discipline string `json:"discipline,omitempty"`
	Number     string `json:"number,omitempty"`
	Revision   string `json:"revision,omitempty"`
}

// Message is the message a respond run answers.
type Message struct {
	From    string `json:"from,omitempty"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
}

// State is everything Jev sees. Subject is Go's own sentence for what the
// run is about ("the structural engineer's RFP for this project").
// Documents are keyed d1, d2, … in the order given.
type State struct {
	Subject   string              `json:"subject"`
	Documents map[string]Document `json:"documents,omitempty"`
	Message   *Message            `json:"message,omitempty"`
}

// Key is the state's key for the i-th document.
func Key(i int) string { return "d" + strconv.Itoa(i+1) }

// NewState keys the documents in order, at most MaxDocuments, and clips
// the message body.
func NewState(subject string, docs []Document, msg *Message) State {
	st := State{Subject: subject}
	if len(docs) > MaxDocuments {
		docs = docs[:MaxDocuments]
	}
	if len(docs) > 0 {
		st.Documents = make(map[string]Document, len(docs))
		for i, d := range docs {
			st.Documents[Key(i)] = d
		}
	}
	if msg != nil {
		m := *msg
		if r := []rune(m.Body); len(r) > MaxBody {
			m.Body = string(r[:MaxBody])
		}
		st.Message = &m
	}
	return st
}

// Call is the one request for a run: a noul per document and, with a
// message, the asks question. It is a background call: a run waits on no
// person, so it must never take an interactive slot from filing.
func Call(st State, wait time.Duration) jev.Call {
	questions := make(map[string]jev.Question, len(st.Documents)+1)
	for key := range st.Documents {
		questions[key] = jev.Question{Type: jev.TypeNoul,
			Instructions: fmt.Sprintf("`subject` is a piece of work on a construction project. `documents.%s` is one filed document of that project, described by its title, kind, discipline, number and revision. Does the document bear on `subject`: would someone doing that work need to read it?", key),
			Criteria: map[string]string{
				"true":  "The document is about the same part of the building, the same discipline, package or party, or sets a requirement, a constraint or a decision that the work must take into account.",
				"false": "The document is about another part of the building, another discipline or another party, and nothing in its title, kind or discipline touches the work.",
			}}
	}
	if st.Message != nil {
		questions[Asks] = jev.Question{Type: jev.TypeNoul,
			Instructions: "`message` is an email received by the project team of a construction project. Does `message` ask the project team for information, a decision, a document or a response?",
			Criteria: map[string]string{
				"true":  "The message asks a question, requests information, a document, a decision, an approval or a reply, or gives a notice that needs an answer.",
				"false": "The message only informs, thanks, confirms receipt, or is an automatic reply or a newsletter, and asks the project team for nothing.",
			}}
	}
	return jev.Call{State: st, Questions: questions, Priority: jev.PriorityBackground, QuestionVersion: Version, Deadline: wait}
}

// Thresholds turn the probabilities into a pick. The zero value picks
// nothing, which leaves the run on Go's ranking.
type Thresholds struct {
	// Cutoff is the least probability that makes a document a pick.
	Cutoff float64
	// AsksCutoff is the least probability at which a message is taken to
	// ask for something. Below it the run is skipped.
	AsksCutoff float64
	// Cap is the most documents one run reads whole.
	Cap int
}

// On reports whether there is a cut-off to pick with.
func (t Thresholds) On() bool { return t.Cutoff > 0 && t.AsksCutoff > 0 && t.Cap > 0 }

// Pick is what a run reads and whether its message asks for anything.
type Pick struct {
	// Documents are the picked keys, strongest first.
	Documents []string
	// Asks is Jev's answer on the message: nil when there was no message,
	// no answer, or no cut-off.
	Asks *bool
}

// Pick applies the cut-offs. A document Jev did not answer is left out,
// never guessed; ties keep the documents' order.
func (t Thresholds) Pick(st State, res jev.Result) Pick {
	var out Pick
	if !t.On() {
		return out
	}
	type scored struct {
		key string
		i   int
		p   float64
	}
	var all []scored
	for key := range st.Documents {
		a, ok := res.Answers[key]
		if !ok || a.Type != jev.TypeNoul || a.Noul < t.Cutoff {
			continue
		}
		i, _ := strconv.Atoi(key[1:])
		all = append(all, scored{key, i, a.Noul})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].p != all[j].p {
			return all[i].p > all[j].p
		}
		return all[i].i < all[j].i
	})
	for _, s := range all {
		if len(out.Documents) == t.Cap {
			break
		}
		out.Documents = append(out.Documents, s.key)
	}
	if st.Message != nil {
		if a, ok := res.Answers[Asks]; ok && a.Type == jev.TypeNoul {
			asks := a.Noul >= t.AsksCutoff
			out.Asks = &asks
		}
	}
	return out
}

// Load reads dir/thresholds.json. A missing file is no cut-off, so the
// pick is off; a file for another wording is refused.
func Load(dir string) (Thresholds, error) {
	body, err := os.ReadFile(filepath.Join(dir, "thresholds.json"))
	if os.IsNotExist(err) {
		return Thresholds{}, nil
	}
	if err != nil {
		return Thresholds{}, err
	}
	var t struct {
		QuestionVersion string  `json:"question_version"`
		Cutoff          float64 `json:"cutoff"`
		AsksCutoff      float64 `json:"asks_cutoff"`
		Cap             int     `json:"cap"`
	}
	if err := json.Unmarshal(body, &t); err != nil {
		return Thresholds{}, err
	}
	if t.QuestionVersion != Version || t.Cutoff <= 0 || t.Cutoff > 1 || t.AsksCutoff <= 0 || t.AsksCutoff > 1 || t.Cap < 1 || t.Cap > MaxDocuments {
		return Thresholds{}, fmt.Errorf("work pick thresholds: want question_version %q, a cutoff and an asks_cutoff in (0, 1] and a cap of 1 to %d", Version, MaxDocuments)
	}
	return Thresholds{Cutoff: t.Cutoff, AsksCutoff: t.AsksCutoff, Cap: t.Cap}, nil
}
