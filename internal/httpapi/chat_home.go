package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"sitewise/internal/store"
)

// The chat strip on the Projects page (plan 2026-12-02, Slice 4). Go
// answers three things and calls no model: the brief across every project
// the PM can open; "open Petersham"; and an instruction that names a
// project, which the strip carries into that project's own chat. Anything
// else is pointed at a project. The route reads the session's organisation
// only, and only the projects the Projects list shows it; no project id
// comes from the request. This file must not import the agent loop or the
// model client, nor touch Deps.Chat (TestOnlyChatReachesTheModel).

// maxBriefProjects is how many projects, most recently active first, the
// Projects page's brief reads; maxBriefShown is how many lines it shows.
const (
	maxBriefProjects = 30
	maxBriefShown    = 8
	briefWorkers     = 6
)

// homeLine is one line of the Projects page's answer; a click opens the
// project.
type homeLine struct {
	Text    string `json:"text"`
	Project string `json:"project,omitempty"`
}

type homeAnswer struct {
	Text  string     `json:"text"`
	Lines []homeLine `json:"lines,omitempty"`
	Say   string     `json:"say,omitempty"`
	// Question: the answer asks which project.
	Question bool `json:"question,omitempty"`
}

// homeReply is what the strip does: show the answer; open a project; and,
// with HandOff, send those words to that project's chat as if typed there.
type homeReply struct {
	Answer  homeAnswer `json:"answer"`
	Open    string     `json:"open,omitempty"`
	HandOff string     `json:"hand_off,omitempty"`
}

const homeElse = "Open a project and ask there, or start with the project's name: “in Petersham, …”."

// postHomeChat is POST /chat {"text","spoken"}.
func postHomeChat(w http.ResponseWriter, r *http.Request, d Deps) {
	began := time.Now()
	if !originOK(r, d.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	s, ok := memberSession(w, r, d)
	if !ok {
		return
	}
	var in struct {
		Text   string `json:"text"`
		Spoken bool   `json:"spoken"`
	}
	if readProposalJSON(w, r, d.MaxBodyBytes, &in) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || len(in.Text) > 4000 {
		http.Error(w, "a message is 1 to 4,000 characters", http.StatusUnprocessableEntity)
		return
	}
	ctx := r.Context()
	projects, err := d.Store.ProjectSummaries(ctx, s.OrgID)
	if err != nil {
		http.Error(w, "chat failed", http.StatusInternalServerError)
		return
	}
	who := opActor{s.OrgID, s.UserID}
	reply := homeTurn(ctx, d, who, projects, in.Text)
	if d.Speed != nil && briefAsked(in.Text) {
		d.Speed.Observe("chat_brief_all", time.Since(began))
	}
	d.Log.Printf("chat home spoken=%t open=%t hand_off=%t total_ms=%d", in.Spoken, reply.Open != "", reply.HandOff != "", time.Since(began).Milliseconds())
	writeJSON(w, http.StatusOK, reply)
}

// homeTurn answers one message on the Projects page.
func homeTurn(ctx context.Context, d Deps, who opActor, projects []store.ProjectSummary, text string) homeReply {
	if briefAsked(text) {
		a, err := briefAll(ctx, d, who, projects)
		if err != nil {
			d.Log.Printf("chat home brief failed: %v", err)
			return homeReply{Answer: homeAnswer{Text: "The brief could not be read. Try again."}}
		}
		return homeReply{Answer: a}
	}
	if name, ok := openWords(text); ok {
		return openReply(matchProjects(projects, name), name, "")
	}
	if name, rest, ok := handOff(text); ok {
		found := matchProjects(projects, name)
		if len(found) > 0 {
			return openReply(found, name, rest)
		}
	}
	return homeReply{Answer: homeAnswer{Text: homeElse, Say: "Open a project and ask there, or start with the project's name."}}
}

// openReply opens the one project named, or asks which, or says none is.
func openReply(found []store.ProjectSummary, name, rest string) homeReply {
	switch len(found) {
	case 0:
		text := "No project is called “" + name + "”."
		return homeReply{Answer: homeAnswer{Text: text, Say: text}}
	case 1:
		p := found[0]
		text := "Opening " + p.Name + "."
		return homeReply{Answer: homeAnswer{Text: text, Say: text}, Open: p.ID, HandOff: rest}
	}
	var lines []homeLine
	var names []string
	for i, p := range found {
		if i == maxBriefShown {
			break
		}
		lines = append(lines, homeLine{Text: p.Name, Project: p.ID})
		names = append(names, p.Name)
	}
	text := fmt.Sprintf("%d projects match “%s”. Which one?", len(found), name)
	return homeReply{Answer: homeAnswer{Text: text, Lines: lines, Question: true, Say: text + " " + strings.Join(names, ", ") + "."}}
}

// openPrefixes are the ways to ask to open a project by name.
var openPrefixes = []string{"open up ", "open ", "go to ", "take me to ", "switch to "}

// openWords is the name in "open Petersham" or "go to Petersham", or false.
func openWords(text string) (string, bool) {
	s := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), ".!?"))
	low := strings.ToLower(s)
	for _, p := range openPrefixes {
		if strings.HasPrefix(low, p) {
			name := strings.TrimSpace(s[len(p):])
			name = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(name, "the "), "The "))
			for _, tail := range []string{" project", " job"} {
				if strings.HasSuffix(strings.ToLower(name), tail) {
					name = strings.TrimSpace(name[:len(name)-len(tail)])
				}
			}
			return name, name != ""
		}
	}
	return "", false
}

// handOff splits an instruction that names its project first: "in X, …",
// "on X, …", "for X, …" or "X: …". The rest is the PM's own words, unchanged.
func handOff(text string) (name, rest string, ok bool) {
	s := strings.TrimSpace(text)
	low := strings.ToLower(s)
	for _, p := range []string{"in ", "on ", "for ", "at "} {
		if !strings.HasPrefix(low, p) {
			continue
		}
		i := strings.IndexAny(s, ",:")
		if i <= len(p) {
			return "", "", false
		}
		return handOffParts(strings.TrimSpace(s[len(p):i]), strings.TrimSpace(s[i+1:]))
	}
	if i := strings.Index(s, ":"); i > 0 && len(strings.Fields(s[:i])) <= 6 {
		return handOffParts(strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]))
	}
	return "", "", false
}

func handOffParts(name, rest string) (string, string, bool) {
	if name == "" || rest == "" {
		return "", "", false
	}
	return name, rest, true
}

// matchProjects finds the projects a name means: the one whose name is it
// exactly; else those whose name starts with it; else those whose name holds
// every word of it. Case and punctuation are ignored.
func matchProjects(projects []store.ProjectSummary, name string) []store.ProjectSummary {
	want := nameKey(name)
	if want == "" {
		return nil
	}
	var exact, prefix, words []store.ProjectSummary
	for _, p := range projects {
		have := nameKey(p.Name)
		switch {
		case have == want:
			exact = append(exact, p)
		case strings.HasPrefix(have, want):
			prefix = append(prefix, p)
		case holdsWords(have, want):
			words = append(words, p)
		}
	}
	switch {
	case len(exact) > 0:
		return exact
	case len(prefix) > 0:
		return prefix
	}
	return words
}

// nameKey is a name in lower case with punctuation as spaces.
func nameKey(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '\'' || r > 127 {
			return r
		}
		return ' '
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func holdsWords(have, want string) bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(have) {
		words[w] = true
	}
	for _, w := range strings.Fields(want) {
		if !words[w] {
			return false
		}
	}
	return true
}

// briefAll is the brief across the org's projects that are not archived:
// the 30 most recently active (the Projects list's order), each read once
// with a few projects at a time, one line per project with something owed,
// worst first.
func briefAll(ctx context.Context, d Deps, who opActor, projects []store.ProjectSummary) (homeAnswer, error) {
	var live []store.ProjectSummary
	for _, p := range projects {
		if !p.Archived && len(live) < maxBriefProjects {
			live = append(live, p)
		}
	}
	briefs := make([]brief, len(live))
	errs := make([]error, len(live))
	since := time.Now().Add(-24 * time.Hour)
	var wg sync.WaitGroup
	slots := make(chan struct{}, briefWorkers)
	for i, p := range live {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			briefs[i], errs[i] = projectBrief(ctx, d, who, p.ID, briefHome, since, false)
		}()
	}
	wg.Wait()
	type owed struct {
		p store.ProjectSummary
		b brief
	}
	var list []owed
	for i, p := range live {
		if errs[i] != nil {
			return homeAnswer{}, errs[i]
		}
		if len(briefs[i].Lines) > 0 {
			list = append(list, owed{p, briefs[i]})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].b.rank, list[j].b.rank
		for k := range a {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return false
	})
	if len(list) == 0 {
		return homeAnswer{Text: "Nothing is owed today on any project.", Say: "Nothing is owed today on any project."}, nil
	}
	var a homeAnswer
	var text []string
	for i, o := range list {
		if i == maxBriefShown {
			more := fmt.Sprintf("and %d more.", len(list)-maxBriefShown)
			a.Lines = append(a.Lines, homeLine{Text: more})
			text = append(text, more)
			break
		}
		line := o.p.Name + ": " + o.b.Lines[0].short
		if len(o.b.Lines) > 1 {
			line += ", " + o.b.Lines[1].short
		}
		a.Lines = append(a.Lines, homeLine{Text: line, Project: o.p.ID})
		text = append(text, line)
	}
	a.Text = strings.Join(text, "\n")
	first := list[0]
	count := "One project has something owed."
	if len(list) > 1 {
		count = capital(numberWord(len(list))) + " projects have something owed."
	}
	a.Say = count + " " + first.p.Name + ": " + first.b.Lines[0].say
	return a, nil
}
