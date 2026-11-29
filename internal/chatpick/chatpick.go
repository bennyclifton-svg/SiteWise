// Package chatpick is Jev's pick of where the answer to a PM's chat question
// is held (docs/plans/2026-11-29-chat-jev-picker.md; owner decision,
// 29 November 2026, AGENTS.md rule 1).
//
// One request carries one yes/no question per place. TypeSafe's own advice
// for a checklist is "ask many Noul questions in one request: one question
// per condition, and the code decides what the combination means"
// (https://docs.typesafe.ai/primitives/noul.md), and questions in a request
// are answered in parallel, so eighteen cost about what one does
// (https://docs.typesafe.ai/patterns, speculative fan-out). Measured on
// the key, 29 November 2026: p50 195 ms, p90 214 ms
// (docs/evidence/2026-11-29-chat-jev-picker.md).
//
// The pick only chooses what Go reads ahead of the model. It is never
// shown, is never a record and changes nothing: a wrong pick costs input
// tokens or one model round, never a wrong answer, because the model can
// still read whatever else it needs.
package chatpick

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sitewise/internal/jev"
)

// Version names the wording of the questions and the shape of the state. A
// cut-off fitted for another wording is refused (Load).
const Version = "chatpick-3"

// The three stores of words, beside the read areas.
const (
	Documents = "documents" // which filed documents there are, and which are about a subject
	Passages  = "passages"  // the words inside filed documents
	Messages  = "messages"  // the project's mail
)

// Place is one place an answer can be held: a read area of chat, or one of
// the three stores of words.
type Place struct {
	ID string
	// Name is what a PM would call it. It is how an earlier turn's reads are
	// named to Jev.
	Name string
	// Holds is what the place holds, in the PM's own nouns, and Elsewhere is
	// the nearest things it does not hold and where they are. Together they
	// are the whole of what Jev knows about the place and are sent as the
	// question's true and false criteria
	// (https://docs.typesafe.ai/primitives/noul.md: "make the boundary
	// between yes and no unambiguous"; https://docs.typesafe.ai/api: a
	// noul's criteria is an object with "true" and "false").
	Holds     string
	Elsewhere string
}

// Places are the eighteen, in a fixed order. The ids of the first fifteen
// are chat's read areas; TestPlacesAreTheReadAreas in internal/httpapi
// holds the two lists together.
var Places = []Place{
	{"cost_plan", "the cost plan", "the budget and the contract sum of each cost line, the amount claimed to date and remaining on it, contingency, allowances and the total cost of the project",
		"the details of one invoice or claim, whether a variation is approved, a price tendered by a firm, or what a document says"},
	{"profile", "the project profile", "the facts of the site and the building: address, lot, council, zoning, the client, building class, floor area, storeys, height, unit mix, the scope of works and the building's systems",
		"money, dates, firms, single rooms, or what a document says"},
	{"accommodation", "the accommodation schedule", "the list of single rooms and spaces, each with its level and its area",
		"the building as a whole (its total floor area, storeys or unit mix), or anything that is not a room or a space"},
	{"program", "the program", "the activities and stages of the works with their start and finish dates, durations, milestones, the critical path, hold points, completion, and which activities run late",
		"the due date of a request, claim, notice or condition, the closing date of a tender, or the date a payment is due"},
	{"procurement", "the procurement table", "the consultant and trade packages, which firm is engaged or awarded for each, the firms invited, the quotes and tender prices received and how the firms compare",
		"who was sent a tender and who opened it, the invoices of a firm, or the budget of a package"},
	{"implications", "the implications list", "the risks, rules and requirements that the site and the building bring to the project, such as a boundary, heritage, bushfire or flood, and whether each is dealt with",
		"a list of what is overdue, a plain fact of the site, or what a document says"},
	{"delivery", "the correspondence register", "the formal items owed between the parties: requests for information, extension of time claims and the days granted, notices of delay, letters and consent conditions, each with its due date, who it is with and whether it is answered or overdue",
		"the words of an email, the dates of an activity, or the amounts of a payment claim"},
	{"gaps", "the package gap check", "the items of work that belong to no package, and so which trade or consultant, if any, is responsible for an item of work",
		"which firm was awarded a package, or anything that is not about who is responsible for an item of work"},
	{"invoices", "the invoices and progress claims", "the invoices and progress claims received from each firm, their amounts, what has been paid, retention held, and the payment schedule of each claim",
		"budgets and contract sums, whether a variation is approved, or a price tendered by a firm"},
	{"specifications", "the specification workspace", "the specification sections the team is writing in SiteWise, the products and finishes selected in them, and whether each section is reviewed or issued",
		"what a filed report, drawing, contract or consultant's document says, or anything about money, dates or firms"},
	{"attention", "the attention list", "the short list of what the project manager should do next across the whole project, and its largest risks right now: how the project is going overall",
		"one named fact, figure, date, firm or document"},
	{"report", "the project report", "the report written for the client each period: what it says, its period, its sections and comments, and whether it has been issued",
		"the cost, program or procurement figures themselves, asked for directly"},
	{"shares", "the guest links", "the links given to people outside the team to see documents, a report or a tender, who holds each link and whether they have opened it",
		"who was emailed a document, or which firms were sent a tender"},
	{"variations", "the variations register", "the variations and extras to each contract: what was claimed for each, what was assessed, agreed or approved, and their effect on the contract sum",
		"the first budget or contract sum of a cost line, or progress claims and invoices"},
	{"tender", "the tender sheet of a package", "one package while it is out to tender: which firms were sent it, who has opened it, who declined or withdrew, when it closes, and its addenda",
		"the prices received, how the firms compare, or who was awarded"},
	{Documents, "the list of filed documents", "which drawings, reports, certificates, contracts and other documents are on file, how many, their revisions and whether one is superseded, and which of them are about a subject",
		"what a document says inside it, or the records of costs, dates, firms and rooms"},
	{Passages, "the text of the filed documents", "the words inside a filed report, drawing, certificate, consent, contract or consultant's specification: what that document says, requires, assumes or allows",
		"a figure, date, status or name held as a record of the project: budgets, program dates, firms and their prices, rooms, register items and invoices"},
	{Messages, "the project's email", "the emails sent and received on the project: who wrote, what an email said, whether there was a reply, which wait for an answer, and who was sent a document",
		"the formal register items and their due dates, or what a filed report or drawing says"},
}

// Last is the turn before this one: what the PM asked and where the answer
// came from. A follow-up ("and last month?") names no place of its own.
type Last struct {
	Question     string   `json:"question"`
	AnsweredFrom []string `json:"answered_from,omitempty"`
}

// State is everything Jev sees: the PM's own words and Go's own labels.
// Nothing from a document or a message is ever in it, so nothing a third
// party wrote can steer the pick ("give only the context it needs",
// https://docs.typesafe.ai/concepts/how-to-build-with-system-one; "accuracy
// falls as the state grows with content unrelated to the decision",
// https://docs.typesafe.ai/model-jaggedness/jev-1.13).
type State struct {
	Question string `json:"question"`
	// OnScreen is Go's name for the view the PM is on.
	OnScreen string `json:"on_screen,omitempty"`
	Previous *Last  `json:"previous,omitempty"`
}

// Call is the one request for a turn: a noul per place, each phrased so
// that a high value means yes, with its boundary in the criteria and the
// state's values named by their paths
// (https://docs.typesafe.ai/primitives/noul.md,
// https://docs.typesafe.ai/concepts/how-to-build-with-system-one). It is an
// interactive call with one attempt; wait covers queueing and transport.
func Call(st State, wait time.Duration) jev.Call {
	// The same sentence is added to every question, and only when the state
	// has the values it names: Jev reads a question at face value, so it is
	// not pointed at a path that is not there.
	context := ""
	if st.OnScreen != "" {
		context += " `on_screen` is the screen the project manager is looking at, and \"this\", \"these\" or \"here\" in `question` mean what is on it."
	}
	if st.Previous != nil {
		context += " `previous` is the question asked just before; when `question` is short and continues it, read the two together."
	}
	questions := make(map[string]jev.Question, len(Places))
	for _, p := range Places {
		questions[p.ID] = jev.Question{Type: jev.TypeNoul,
			Instructions: fmt.Sprintf("`question` is a question from the project manager of a construction project. Is the answer, or a part of it, found in %s?%s", p.Name, context),
			Criteria: map[string]string{
				"true":  fmt.Sprintf("The answer, or one part of it, is found in %s, which holds %s.", p.Name, p.Holds),
				"false": fmt.Sprintf("The whole answer is found somewhere else. %s does not hold %s.", strings.ToUpper(p.Name[:1])+p.Name[1:], p.Elsewhere),
			}}
	}
	return jev.Call{State: st, Questions: questions, Priority: jev.PriorityInteractive, QuestionVersion: Version, Deadline: wait}
}

// Thresholds turn the probabilities into reads. The zero value picks
// nothing, which leaves chat on its keyword list.
type Thresholds struct {
	// Cutoff is the least probability that makes a place a pick. It leans
	// low on purpose: a wrong extra read costs tokens, a missed one costs a
	// model round ("set the threshold by the cost of error",
	// https://docs.typesafe.ai/primitives/noul.md).
	Cutoff float64
	// Within is how far below the strongest place a pick may be. A low
	// cut-off alone reads every place Jev is unsure of; this keeps only
	// those it finds about as likely as its best.
	Within float64
	// Cap is the most places one turn reads ahead.
	Cap int
}

// On reports whether there is a cut-off to pick with.
func (t Thresholds) On() bool { return t.Cutoff > 0 && t.Within > 0 && t.Cap > 0 }

// Scored is one place and Jev's probability for it.
type Scored struct {
	ID string
	P  float64
}

// Scores is every answered place, strongest first; ties keep the order of
// Places. A place Jev did not answer is left out, never guessed.
func Scores(res jev.Result) []Scored {
	out := make([]Scored, 0, len(Places))
	for _, p := range Places {
		if a, ok := res.Answers[p.ID]; ok && a.Type == jev.TypeNoul {
			out = append(out, Scored{p.ID, a.Noul})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].P > out[j].P })
	return out
}

// Pick is the places to read ahead: those at or past the cut-off and
// within the margin of the strongest, strongest first, at most Cap.
func (t Thresholds) Pick(res jev.Result) []string {
	if !t.On() {
		return nil
	}
	var out []string
	scores := Scores(res)
	for _, s := range scores {
		if s.P < t.Cutoff || s.P < scores[0].P-t.Within || len(out) == t.Cap {
			break
		}
		out = append(out, s.ID)
	}
	return out
}

// Name is a place's name for the PM, or "" for an id that is not a place.
func Name(id string) string {
	for _, p := range Places {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

// Load reads dir/thresholds.json. A missing file is no cut-off, so the
// picker is off; a file for another wording is refused, so an old cut-off
// never judges new questions.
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
		Within          float64 `json:"within"`
		Cap             int     `json:"cap"`
	}
	if err := json.Unmarshal(body, &t); err != nil {
		return Thresholds{}, err
	}
	if t.QuestionVersion != Version || t.Cutoff <= 0 || t.Cutoff > 1 || t.Within <= 0 || t.Within > 1 || t.Cap < 1 || t.Cap > len(Places) {
		return Thresholds{}, fmt.Errorf("chat pick thresholds: want question_version %q, a cutoff and a within in (0, 1] and a cap of 1 to %d", Version, len(Places))
	}
	return Thresholds{Cutoff: t.Cutoff, Within: t.Within, Cap: t.Cap}, nil
}

// Read is the places a turn read, in order, each once: what Go read ahead
// (the already_read blocks of the PM's turn) and the model's own calls (a
// read's area, or the documents, passages or messages tool). It is taken
// from the provider's messages, which hold both exactly.
func Read(messages []json.RawMessage) []string {
	var out []string
	seen := map[string]bool{}
	add := func(place string) {
		if Name(place) != "" && !seen[place] {
			seen[place] = true
			out = append(out, place)
		}
	}
	for _, raw := range messages {
		var m struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		var blocks []struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Name  string `json:"name"`
			Input struct {
				Area string `json:"area"`
			} `json:"input"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case m.Role == "user" && b.Type == "text":
				for _, part := range strings.Split(b.Text, aheadOpen)[1:] {
					if end := strings.IndexByte(part, '"'); end > 0 {
						add(part[:end])
					}
				}
			case m.Role == "assistant" && b.Type == "tool_use" && b.Name == "read":
				add(b.Input.Area)
			case m.Role == "assistant" && b.Type == "tool_use":
				add(b.Name)
			}
		}
	}
	return out
}

// aheadOpen opens a block Go read ahead in the PM's turn (internal/agent).
const aheadOpen = `<already_read area="`
