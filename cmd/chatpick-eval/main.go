// Command chatpick-eval scores chat's read-ahead pick against its key
// (data/eval/chatpick/questions.json), beside the keyword list it replaces
// (docs/plans/2026-11-29-chat-jev-picker.md).
//
//	chatpick-eval -live -out recording.json   ask Jev every case and score
//	chatpick-eval -replay recording.json      score a recording, no Jev call
//	chatpick-eval -replay recording.json -fit sweep the cut-off and the cap
//	chatpick-eval -mine -org <org id> -out data/eval/chatpick/private/mined.json
//
// -live needs SITEWISE_JEV_API_KEY. -mine reads SITEWISE_DATABASE_URL and
// lists the questions of the one org named, the owner's own, each labelled
// with the places its turn read; the file holds real messages and stays out
// of git.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"sitewise/internal/chatpick"
	"sitewise/internal/httpapi"
	"sitewise/internal/jev"
	"sitewise/internal/store"
)

// Case is one question of the key.
type Case struct {
	ID     string `json:"id"`
	Group  string `json:"group"`
	Q      string `json:"q"`
	Screen string `json:"screen,omitempty"`
	Prev   *struct {
		Q    string   `json:"q"`
		From []string `json:"from,omitempty"`
	} `json:"prev,omitempty"`
	// Needs must all be read to answer; Also are fair extra reads.
	Needs []string `json:"needs"`
	Also  []string `json:"also,omitempty"`
}

// Key is the file.
type Key struct {
	Status          string `json:"status"`
	QuestionVersion string `json:"question_version"`
	Note            string `json:"note,omitempty"`
	Cases           []Case `json:"cases"`
}

// Recorded is Jev's answer for one case.
type Recorded struct {
	P  map[string]float64 `json:"p"`
	MS int64              `json:"ms"`
	// Err is why there is no answer.
	Err string `json:"err,omitempty"`
}

// Recording is one live run.
type Recording struct {
	QuestionVersion string              `json:"question_version"`
	Model           string              `json:"model"`
	At              string              `json:"at"`
	Cases           map[string]Recorded `json:"cases"`
}

func main() {
	keyPath := flag.String("key", "data/eval/chatpick/questions.json", "the key")
	live := flag.Bool("live", false, "ask Jev every case")
	replay := flag.String("replay", "", "a recording to score")
	out := flag.String("out", "", "write the recording (or the mined key) here")
	fit := flag.Bool("fit", false, "sweep the cut-off and the cap")
	cutoff := flag.Float64("cutoff", 0, "cut-off to score at; 0 uses -thresholds")
	within := flag.Float64("within", 0, "margin below the strongest to score at; 0 uses -thresholds")
	limit := flag.Int("cap", 0, "cap to score at; 0 uses -thresholds")
	thDir := flag.String("thresholds", "data/chat", "thresholds directory")
	workers := flag.Int("workers", 4, "calls at once for -live")
	misses := flag.Bool("misses", false, "list every case not fully covered")
	mine := flag.Bool("mine", false, "build a key from one org's recorded turns")
	org := flag.String("org", "", "for -mine: the owner's own org id")
	weeks := flag.Int("weeks", 12, "for -mine: weeks back")
	flag.Parse()
	if *mine {
		if err := mineKey(*org, *weeks, *out); err != nil {
			fail(err)
		}
		return
	}
	key, err := loadKey(*keyPath)
	if err != nil {
		fail(err)
	}
	th, err := chatpick.Load(*thDir)
	if err != nil {
		fail(err)
	}
	if *cutoff > 0 {
		th.Cutoff = *cutoff
	}
	if *within > 0 {
		th.Within = *within
	}
	if *limit > 0 {
		th.Cap = *limit
	}
	var rec Recording
	switch {
	case *live:
		if rec, err = runLive(key, *workers); err != nil {
			fail(err)
		}
		if *out != "" {
			raw, _ := json.MarshalIndent(rec, "", " ")
			if err := os.WriteFile(*out, raw, 0o600); err != nil {
				fail(err)
			}
		}
	case *replay != "":
		raw, err := os.ReadFile(*replay)
		if err != nil {
			fail(err)
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			fail(err)
		}
	default:
		fail(fmt.Errorf("give -live, -replay or -mine"))
	}
	if rec.QuestionVersion != chatpick.Version {
		fail(fmt.Errorf("the recording is for %q, the questions are %q", rec.QuestionVersion, chatpick.Version))
	}
	report(os.Stdout, key, rec, th, *misses)
	if *fit {
		sweep(os.Stdout, key, rec)
	}
}

func loadKey(path string) (Key, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Key{}, err
	}
	var key Key
	if err := json.Unmarshal(raw, &key); err != nil {
		return Key{}, err
	}
	seen := map[string]bool{}
	for _, c := range key.Cases {
		if c.ID == "" || seen[c.ID] || strings.TrimSpace(c.Q) == "" {
			return Key{}, fmt.Errorf("case %q: an id is needed once, with a question", c.ID)
		}
		seen[c.ID] = true
		for _, p := range append(append([]string{}, c.Needs...), c.Also...) {
			if chatpick.Name(p) == "" {
				return Key{}, fmt.Errorf("case %s: %q is not a place", c.ID, p)
			}
		}
		if c.Prev != nil {
			for _, p := range c.Prev.From {
				if chatpick.Name(p) == "" {
					return Key{}, fmt.Errorf("case %s: %q is not a place", c.ID, p)
				}
			}
		}
	}
	return key, nil
}

// stateOf is the state the server would send for a case.
func stateOf(c Case) chatpick.State {
	var prev *chatpick.Last
	if c.Prev != nil {
		prev = &chatpick.Last{Question: c.Prev.Q}
		for _, id := range c.Prev.From {
			prev.AnsweredFrom = append(prev.AnsweredFrom, chatpick.Name(id))
		}
	}
	return httpapi.ChatPickState(c.Q, c.Screen, prev)
}

func runLive(key Key, workers int) (Recording, error) {
	apiKey := os.Getenv("SITEWISE_JEV_API_KEY")
	if apiKey == "" {
		return Recording{}, fmt.Errorf("SITEWISE_JEV_API_KEY is not set")
	}
	client, err := jev.New(jev.Options{APIKey: apiKey, Model: os.Getenv("SITEWISE_JEV_MODEL"), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CompressRequests: true})
	if err != nil {
		return Recording{}, err
	}
	ctx := context.Background()
	if err := client.Warm(ctx); err != nil {
		return Recording{}, fmt.Errorf("jev warm-up: %w", err)
	}
	rec := Recording{QuestionVersion: chatpick.Version, At: time.Now().Format(time.RFC3339), Cases: map[string]Recorded{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(workers, 1))
	for _, c := range key.Cases {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			// A long deadline: this run measures the picks and how long
			// they take, not the half-second cap the server holds.
			res, err := client.Ask(ctx, chatpick.Call(stateOf(c), 10*time.Second))
			r := Recorded{P: map[string]float64{}, MS: res.Latency.Milliseconds()}
			if err != nil {
				r.Err = err.Error()
			}
			for _, s := range chatpick.Scores(res) {
				r.P[s.ID] = s.P
			}
			mu.Lock()
			rec.Cases[c.ID] = r
			if res.Model != "" {
				rec.Model = res.Model
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return rec, nil
}

// picksOf is what the server would read ahead for a recorded answer.
func picksOf(r Recorded, th chatpick.Thresholds) []string {
	res := jev.Result{Answers: map[string]jev.Answer{}}
	for id, p := range r.P {
		res.Answers[id] = jev.Answer{Type: jev.TypeNoul, Noul: p}
	}
	return th.Pick(res)
}

// tally scores a set of picks over the cases.
type tally struct {
	cases, covered  int // cases with something needed, and those fully read ahead
	needed, hit     int // needed places, and those read ahead
	extra           int // reads neither needed nor a fair extra
	reads           int
	quiet, quietHit int // cases needing nothing, and those left alone
}

func (t *tally) add(c Case, picks []string) (missed []string) {
	in := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	t.reads += len(picks)
	for _, p := range picks {
		if !in(c.Needs, p) && !in(c.Also, p) {
			t.extra++
		}
	}
	if len(c.Needs) == 0 {
		t.quiet++
		if len(picks) == 0 {
			t.quietHit++
		}
		return nil
	}
	t.cases++
	for _, n := range c.Needs {
		t.needed++
		if in(picks, n) {
			t.hit++
		} else {
			missed = append(missed, n)
		}
	}
	if len(missed) == 0 {
		t.covered++
	}
	return missed
}

func pct(a, b int) string {
	if b == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(a)/float64(b))
}

func (t tally) row() string {
	return fmt.Sprintf("%s (%d/%d) | %s (%d/%d) | %.2f | %.2f | %s (%d/%d)", pct(t.hit, t.needed), t.hit, t.needed, pct(t.covered, t.cases), t.covered, t.cases,
		float64(t.reads)/float64(max(t.cases+t.quiet, 1)), float64(t.extra)/float64(max(t.cases+t.quiet, 1)), pct(t.quietHit, t.quiet), t.quietHit, t.quiet)
}

const head = "| Needed places read ahead | Questions fully covered | Reads per question | Wrong extra reads per question | Left alone when nothing is needed |\n|---|---|---|---|---|---|---|"

func report(w io.Writer, key Key, rec Recording, th chatpick.Thresholds, listMisses bool) {
	fmt.Fprintf(w, "Chat pick %s on %d cases (key status: %s), model %s, recorded %s. Cut-off %.2f, within %.2f of the strongest, at most %d places.\n\n",
		chatpick.Version, len(key.Cases), key.Status, rec.Model, rec.At, th.Cutoff, th.Within, th.Cap)
	groups := map[string]*[2]tally{}
	var names []string
	var all [2]tally
	var failed int
	var ms []int64
	type miss struct {
		c      Case
		missed []string
		picks  []string
	}
	var missedCases []miss
	for _, c := range key.Cases {
		r, ok := rec.Cases[c.ID]
		if !ok || r.Err != "" {
			failed++
			continue
		}
		ms = append(ms, r.MS)
		g := groups[c.Group]
		if g == nil {
			g = &[2]tally{}
			groups[c.Group] = g
			names = append(names, c.Group)
		}
		// Scored as the server acts: a message Go does not take for a
		// question, or takes for a request, is never sent to Jev.
		var picks []string
		if httpapi.IsChatQuestion(c.Q) && !httpapi.IsChatRequest(c.Q) {
			picks = picksOf(r, th)
		}
		// The keyword list is scored as the server uses it: on a question
		// only, at most two areas.
		keyword := httpapi.KeywordPlaces(c.Q)
		missed := all[0].add(c, picks)
		g[0].add(c, picks)
		all[1].add(c, keyword)
		g[1].add(c, keyword)
		if len(missed) > 0 || (len(c.Needs) == 0 && len(picks) > 0) {
			missedCases = append(missedCases, miss{c, missed, picks})
		}
	}
	fmt.Fprintln(w, "| Group | Chooser "+head)
	for _, name := range names {
		g := groups[name]
		fmt.Fprintf(w, "| %s | Jev | %s |\n| | keywords | %s |\n", name, g[0].row(), g[1].row())
	}
	fmt.Fprintf(w, "| all | Jev | %s |\n| | keywords | %s |\n\n", all[0].row(), all[1].row())
	if failed > 0 {
		fmt.Fprintf(w, "%d cases have no answer and are not scored.\n", failed)
	}
	if len(ms) > 0 {
		sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
		late := 0
		for _, v := range ms {
			if v > 500 {
				late++
			}
		}
		fmt.Fprintf(w, "Jev call time over %d calls: p50 %d ms, p90 %d ms, slowest %d ms; %d (%s) took longer than the 500 ms the server waits.\n",
			len(ms), ms[len(ms)/2], ms[len(ms)*9/10], ms[len(ms)-1], late, pct(late, len(ms)))
	}
	if listMisses {
		fmt.Fprintln(w, "\nNot fully covered, or read when nothing was needed:")
		for _, m := range missedCases {
			r := rec.Cases[m.c.ID]
			var why []string
			for _, n := range m.missed {
				why = append(why, fmt.Sprintf("%s %.2f", n, r.P[n]))
			}
			fmt.Fprintf(w, "- %s %q: missed [%s], read %v\n", m.c.ID, m.c.Q, strings.Join(why, ", "), m.picks)
		}
	}
}

// sweep prints the whole-key scores at each cut-off and cap, so the
// cut-off is chosen by what a miss and an extra read cost, not by eye.
func sweep(w io.Writer, key Key, rec Recording) {
	fmt.Fprintln(w, "\n| Cut-off | Within | Cap "+strings.Replace(head[1:], "|---|", "|---|---|---|", 1))
	for _, limit := range []int{2, 3, 4} {
		for _, cut := range []float64{0.2, 0.3, 0.4, 0.5, 0.6} {
			for _, within := range []float64{1, 0.3, 0.25, 0.2, 0.15} {
				var t tally
				for _, c := range key.Cases {
					r, ok := rec.Cases[c.ID]
					switch {
					case !ok || r.Err != "":
					case httpapi.IsChatQuestion(c.Q) && !httpapi.IsChatRequest(c.Q):
						t.add(c, picksOf(r, chatpick.Thresholds{Cutoff: cut, Within: within, Cap: limit}))
					default:
						t.add(c, nil)
					}
				}
				fmt.Fprintf(w, "| %.1f | %.2f | %d | %s |\n", cut, within, limit, t.row())
			}
		}
	}
}

var uuidLike = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// mineKey writes a key from one org's recorded turns: each question, the
// one before it in its conversation, and the places its turn read. The
// places a turn read are a wide label (the model may have read more than it
// needed), so a mined key measures misses better than extras.
func mineKey(org string, weeks int, out string) error {
	if !uuidLike.MatchString(org) {
		return fmt.Errorf("-org must be an org id: the words of one org's messages only")
	}
	if out == "" {
		return fmt.Errorf("-out names the file; keep it under data/eval/chatpick/private/")
	}
	dsn := os.Getenv("SITEWISE_DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("SITEWISE_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer st.Close()
	turns, err := st.ChatAskedTurns(ctx, org, time.Now().AddDate(0, 0, -7*weeks), 5000)
	if err != nil {
		return err
	}
	key := Key{Status: "mined", QuestionVersion: chatpick.Version,
		Note: "Recorded questions of one org with the places each turn read (ahead or by the model). Real messages: not for git."}
	seen := map[string]bool{}
	lastConv, lastQ := "", ""
	var lastFrom []string
	for _, t := range turns {
		if t.ConversationID != lastConv {
			lastConv, lastQ, lastFrom = t.ConversationID, "", nil
		}
		read := chatpick.Read(t.Blocks)
		if httpapi.IsChatQuestion(t.Text) && len(read) > 0 && !seen[strings.ToLower(t.Text)+"|"+lastQ] {
			seen[strings.ToLower(t.Text)+"|"+lastQ] = true
			c := Case{ID: fmt.Sprintf("mined-%03d", len(key.Cases)+1), Group: "mined", Q: t.Text, Needs: read}
			if lastQ != "" {
				c.Group = "mined-follow"
				c.Prev = &struct {
					Q    string   `json:"q"`
					From []string `json:"from,omitempty"`
				}{lastQ, lastFrom}
			}
			key.Cases = append(key.Cases, c)
		}
		lastQ, lastFrom = t.Text, read
	}
	raw, _ := json.MarshalIndent(key, "", " ")
	if err := os.WriteFile(out, raw, 0o600); err != nil {
		return err
	}
	fmt.Printf("%d questions from %d finished turns written to %s\n", len(key.Cases), len(turns), out)
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "chatpick-eval:", err)
	os.Exit(1)
}
