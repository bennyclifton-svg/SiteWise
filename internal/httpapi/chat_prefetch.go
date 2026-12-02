package httpapi

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"sitewise/internal/agent"
	"sitewise/internal/chatpick"
	"sitewise/internal/llm"
	"sitewise/internal/store"
)

// Reading ahead (speed rule 4: nothing a model call is spent on that Go can
// do). A question about figures used to cost two model calls: one to ask
// for a read, one to answer. When the PM's words already say which area
// the question is about, Go reads that area before the model is asked and
// the answer takes one call. A wrong guess costs input tokens, not a
// call: the model can still read whatever else it needs.
//
// Only questions are read ahead. A command needs names and ids, which the
// outline has, and a read on a command turn could make its change wait
// for a click (a profile read can carry document text).

// prefetchWords maps words in the PM's question to the area that holds the
// answer. Order within an area does not matter; a word is matched whole.
var prefetchWords = map[string][]string{
	"cost_plan": {"budget", "budgets", "cost", "costs", "contract", "claimed", "remaining", "left", "contingency",
		"spend", "spent", "how much", "amount", "amounts", "allowance", "allowances", "cost line", "cost lines", "cost plan"},
	"program": {"program", "programme", "schedule", "when", "finish", "finishes", "start", "starts", "duration",
		"milestone", "milestones", "late", "completion", "stage", "stages", "hold point", "hold points"},
	"profile": {"site area", "zone", "zoning", "gfa", "floor area", "storeys", "classification", "class", "client",
		"address", "lot", "council", "lga", "height", "unit mix"},
	"procurement": {"tender", "tenders", "tendered", "quote", "quotes", "quoted", "firm", "firms", "package",
		"packages", "award", "awarded", "invited", "consultant", "consultants"},
	// What is risky comes from both lists (knowledge/chat/system.md), so
	// the risk words name both.
	"attention":    {"attention", "outstanding", "to do", "next", "risk", "risks", "risky"},
	"implications": {"risk", "risks", "risky", "implication", "implications"},
	"invoices":     {"invoice", "invoices", "paid"},
	"report":       {"report", "monthly report", "project report", "moved"},
	// "accomodation" is how it is often typed; a miss here made chat ask
	// for what the schedule already held (owner, 29 Nov 2026).
	"accommodation": {"room", "rooms", "accommodation", "accomodation", "bedroom", "bedrooms", "spaces", "floor areas"},
	"shares":        {"link", "links", "shared", "guest", "guests", "opened", "can see"},
}

// questionStart is a first word that makes a message a question even
// without a question mark ("show me the budget").
var questionStart = map[string]bool{"what": true, "what's": true, "whats": true, "how": true, "when": true, "which": true,
	"who": true, "where": true, "why": true, "is": true, "are": true, "does": true, "do": true, "did": true, "has": true,
	"have": true, "can": true, "could": true, "show": true, "list": true, "tell": true, "give": true, "any": true,
	"summarise": true, "summarize": true}

var nonWord = regexp.MustCompile(`[^a-z0-9']+`)

// maxPrefetch bounds what a question adds to the first call.
const maxPrefetch = 2

// prefetchFor is the reads to run ahead for the PM's message: none unless
// it is a question, then the areas its words name, earliest named first.
func prefetchFor(text string) []agent.Prefetch {
	if !isQuestion(text) {
		return nil
	}
	words := strings.Fields(nonWord.ReplaceAllString(strings.ToLower(text), " "))
	padded := " " + strings.Join(words, " ") + " "
	type hit struct {
		area string
		at   int
	}
	var hits []hit
	for area, list := range prefetchWords {
		first := -1
		for _, w := range list {
			if at := strings.Index(padded, " "+w+" "); at >= 0 && (first < 0 || at < first) {
				first = at
			}
		}
		if first >= 0 {
			hits = append(hits, hit{area, first})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].at != hits[j].at {
			return hits[i].at < hits[j].at
		}
		return hits[i].area < hits[j].area
	})
	if len(hits) > maxPrefetch {
		hits = hits[:maxPrefetch]
	}
	out := make([]agent.Prefetch, 0, len(hits))
	for _, h := range hits {
		input, _ := json.Marshal(map[string]string{"area": h.area})
		out = append(out, agent.Prefetch{Area: h.area, Call: llm.ToolCall{Name: "read", Input: input}})
	}
	return out
}

// fillVerbs ask chat to fill a table; fillAreas are the tables it can
// fill and the words that name each. Their reads are SiteWise's own
// records and carry no text from outside, so reading one ahead never makes
// the change wait for a click.
var fillVerbs = map[string]bool{"populate": true, "fill": true, "complete": true, "estimate": true, "prefill": true}

var fillAreas = []struct {
	area  string
	words []string
}{
	{"accommodation", []string{"accommodation", "accomodation", "room", "rooms", "spaces"}},
	{"cost_plan", []string{"cost plan", "budget", "budgets", "cost lines", "costs"}},
	{"program", []string{"program", "programme", "durations"}},
}

// fillAhead is the one read run ahead of a command: a request to fill a
// table cannot be done without what the table already holds, and without
// it chat asked the PM for what the schedule showed (owner, 29 Nov 2026).
// It calls nothing but the read.
func fillAhead(text string) []agent.Prefetch {
	words := strings.Fields(nonWord.ReplaceAllString(strings.ToLower(text), " "))
	asked := false
	for _, w := range words {
		asked = asked || fillVerbs[w]
	}
	if !asked {
		return nil
	}
	padded := " " + strings.Join(words, " ") + " "
	for _, a := range fillAreas {
		for _, w := range a.words {
			if strings.Contains(padded, " "+w+" ") {
				input, _ := json.Marshal(map[string]string{"area": a.area})
				return []agent.Prefetch{{Area: a.area, Call: llm.ToolCall{Name: "read", Input: input}}}
			}
		}
	}
	return nil
}

// isQuestion reports whether the PM's message asks something: it has a
// question mark or opens with a question word. Only a question is read
// ahead, and only a question is sent to Jev's pick, so a command keeps its
// time and never waits on Jev.
func isQuestion(text string) bool {
	words := strings.Fields(nonWord.ReplaceAllString(strings.ToLower(text), " "))
	return len(words) > 0 && (strings.Contains(text, "?") || questionStart[words[0]])
}

// requestVerbs open a request to do something. "Can you add a joinery
// line?" passes the question test, and Jev, asked where its answer is,
// names the cost plan; a read on a command turn can make its change wait
// for a click, so Go keeps such a message from Jev by rule. (A screening
// noul was tried and could not tell these from real questions:
// docs/evidence/2026-11-29-chat-jev-picker.md.)
var requestVerbs = map[string]bool{"add": true, "set": true, "change": true, "rename": true, "remove": true, "delete": true, "create": true,
	"make": true, "move": true, "update": true, "increase": true, "decrease": true, "reduce": true, "raise": true, "lower": true, "put": true,
	"mark": true, "award": true, "issue": true, "send": true, "share": true, "open": true, "select": true, "hide": true, "clear": true,
	"filter": true, "invite": true, "start": true, "release": true, "split": true, "undo": true, "draft": true, "write": true}

// isRequest reports a message that asks chat to do something in the form
// of a question: "can you", "could you", "would you", "will you" or
// "please", then a verb that does.
func isRequest(text string) bool {
	words := strings.Fields(nonWord.ReplaceAllString(strings.ToLower(text), " "))
	switch {
	case len(words) >= 3 && words[1] == "you" && (words[0] == "can" || words[0] == "could" || words[0] == "would" || words[0] == "will"):
		words = words[2:]
	case len(words) >= 2 && words[0] == "please":
		words = words[1:]
	default:
		return false
	}
	if words[0] == "please" && len(words) > 1 {
		words = words[1:]
	}
	return requestVerbs[words[0]]
}

// readAhead chooses the reads to run before the model is asked. Jev's pick
// is used when it comes in time and names a place; otherwise the keyword
// list is, exactly as before the picker. A message that is not a question
// calls nothing, and reads nothing ahead unless it asks for a table to be
// filled (fillAhead).
func readAhead(ctx context.Context, pick *ChatPick, org, text, view string, earlier []store.ChatTurn) ([]agent.Prefetch, picked) {
	if !isQuestion(text) {
		reads := fillAhead(text)
		if len(reads) == 0 {
			return nil, picked{}
		}
		return reads, picked{How: "fill", Places: []string{reads[0].Area}}
	}
	var how picked
	if !isRequest(text) {
		how = pick.pick(ctx, org, text, view, earlier)
	}
	if reads := prefetchPlaces(how.Places, text); len(reads) > 0 {
		how.How = "jev"
		return reads, how
	}
	reads := prefetchFor(text)
	how.Places = nil
	for _, r := range reads {
		how.Places = append(how.Places, r.Area)
	}
	if len(reads) > 0 {
		how.How = "keywords"
	}
	return reads, how
}

// prefetchPlaces turns picked places into the calls that read them: a read
// of an area, the subject find over the documents, a search of their text,
// or the latest messages. The two searches use the PM's own words; with no
// word to search for they are left to the model.
func prefetchPlaces(places []string, text string) []agent.Prefetch {
	var out []agent.Prefetch
	subject := subjectWords(text)
	for _, place := range places {
		name, input := "read", map[string]string{"area": place}
		switch place {
		case chatpick.Documents:
			name, input = "documents", map[string]string{"about": subject}
		case chatpick.Passages:
			name, input = "passages", map[string]string{"words": subject}
		case chatpick.Messages:
			name, input = "messages", map[string]string{}
		}
		if (place == chatpick.Documents || place == chatpick.Passages) && subject == "" {
			continue
		}
		raw, _ := json.Marshal(input)
		out = append(out, agent.Prefetch{Area: place, Call: llm.ToolCall{Name: name, Input: raw}})
	}
	return out
}

// maxSubjectWords bounds the alternatives a read-ahead search tries.
const maxSubjectWords = 6

// subjectFiller are the words of a question that name no subject.
var subjectFiller = map[string]bool{"the": true, "a": true, "an": true, "and": true, "or": true, "of": true, "in": true, "on": true, "at": true,
	"to": true, "for": true, "from": true, "by": true, "with": true, "about": true, "into": true, "this": true, "that": true, "these": true,
	"those": true, "there": true, "it": true, "its": true, "we": true, "our": true, "us": true, "i": true, "me": true, "my": true, "you": true,
	"be": true, "been": true, "was": true, "were": true, "will": true, "would": true, "should": true, "must": true, "may": true, "might": true,
	"not": true, "no": true, "yes": true, "all": true, "anything": true, "something": true, "thing": true, "things": true, "please": true,
	"say": true, "says": true, "said": true, "mention": true, "mentions": true, "mentioned": true, "state": true, "states": true,
	"require": true, "requires": true, "required": true, "need": true, "needs": true, "get": true, "got": true, "find": true, "know": true,
	"document": true, "documents": true, "docs": true, "file": true, "files": true, "project": true, "involved": true, "much": true, "many": true}

// subjectWords is the subject of a question as search alternatives: its own
// words with the question words and filler taken out, each once, separated
// by commas as the documents and passages tools take alternatives.
func subjectWords(text string) string {
	var keep []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(nonWord.ReplaceAllString(strings.ToLower(text), " ")) {
		// "arborist's" is "arborist" and "who's" is "who".
		w = strings.TrimSuffix(strings.Trim(w, "'"), "'s")
		if len(w) < 3 || subjectFiller[w] || questionStart[w] || seen[w] {
			continue
		}
		seen[w] = true
		if keep = append(keep, w); len(keep) == maxSubjectWords {
			break
		}
	}
	return strings.Join(keep, ", ")
}

// IsChatQuestion and KeywordPlaces are the question test and the keyword
// list as cmd/chatpick-eval scores them beside Jev's pick.
func IsChatQuestion(text string) bool { return isQuestion(text) }

// IsChatRequest is the rule that keeps a request put as a question from Jev.
func IsChatRequest(text string) bool { return isRequest(text) }

// KeywordPlaces is the areas the keyword list reads ahead for a message.
func KeywordPlaces(text string) []string {
	var out []string
	for _, p := range prefetchFor(text) {
		out = append(out, p.Area)
	}
	return out
}
