package httpapi

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sitewise/internal/agent"
	"sitewise/internal/jev"
	"sitewise/internal/store"
	"sitewise/internal/workpick"
)

func seamStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("SITEWISE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("SITEWISE_TEST_DATABASE_URL is required")
	}
	if u, err := url.Parse(dsn); err != nil || strings.TrimPrefix(u.Path, "/") != "sitewise_test" {
		t.Fatalf("refusing to use %q", dsn)
	}
	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func seamID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// The actor seam: a run's context acts as its member, who must still be a
// working member; nothing a request carries (a header, a cookie, a query)
// makes it act as a run, and without the context value it needs a session.
func TestWorkActorSeam(t *testing.T) {
	ctx := context.Background()
	st := seamStore(t)
	org, user := seamID(), seamID()
	if err := st.CreateOrg(ctx, org, "Seam"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.DeleteOrg(context.Background(), org) })
	if err := st.CreateUser(ctx, org, user, user+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMembership(ctx, org, user, "member"); err != nil {
		t.Fatal(err)
	}
	d := Deps{Store: st}
	const origin = "https://sitewise.example"

	run := httptest.NewRequest(http.MethodPost, "/api/projects/x/ops", nil).WithContext(withWorkActor(ctx, org, user, "run-1"))
	w := httptest.NewRecorder()
	if s, ok := memberSession(w, run, d); !ok || s.OrgID != org || s.UserID != user || !originOK(run, origin) || workRunOf(run.Context()) != "run-1" {
		t.Fatalf("a run's member: %v %+v (%d)", ok, s, w.Code)
	}
	stranger := httptest.NewRequest(http.MethodPost, "/api/projects/x/ops", nil).WithContext(withWorkActor(ctx, org, seamID(), "run-2"))
	w = httptest.NewRecorder()
	if _, ok := memberSession(w, stranger, d); ok || w.Code != http.StatusForbidden {
		t.Fatalf("a run acting for someone outside the org = %v %d", ok, w.Code)
	}

	forged := httptest.NewRequest(http.MethodPost, "/api/projects/x/ops?actor="+user+"&org="+org+"&run=run-1", nil)
	for _, h := range []string{"X-Work-Actor", "X-Work-Run", "X-Actor", "X-Sitewise-Actor", "X-Forwarded-User", "Authorization"} {
		forged.Header.Set(h, org+"/"+user)
	}
	for _, c := range []string{"work_actor", "actor", "sitewise_actor", "work_run"} {
		forged.AddCookie(&http.Cookie{Name: c, Value: org + ":" + user})
	}
	w = httptest.NewRecorder()
	if _, ok := memberSession(w, forged, d); ok || w.Code != http.StatusUnauthorized {
		t.Fatalf("a forged request = %v %d", ok, w.Code)
	}
	if _, ok := workActorOf(forged.Context()); ok || originOK(forged, origin) || workRunOf(forged.Context()) != "" {
		t.Fatal("a forged request reads as a run")
	}
	// Half an actor is none.
	if _, ok := workActorOf(withWorkActor(ctx, org, "", "run-3")); ok {
		t.Fatal("an actor with no member")
	}
}

type workJev struct {
	answer func(context.Context, jev.Call) (jev.Result, error)
	calls  int
}

func (j *workJev) Ask(ctx context.Context, c jev.Call) (jev.Result, error) {
	j.calls++
	return j.answer(ctx, c)
}

// The pick: Jev's answer chooses when it comes in time; a failed or late
// call leaves Go's ranking to choose and the run goes on; no cut-off asks
// nothing.
func TestWorkPickFallsBack(t *testing.T) {
	ctx := context.Background()
	docs := []docInfo{{ID: "a", Title: "Structural drawings"}, {ID: "b", Title: "Old structure", SupersededBy: "Structural drawings"},
		{ID: "c", Title: "Geotechnical report"}, {ID: "d", Title: "Scan", NoText: true}}
	th := workpick.Thresholds{Cutoff: 0.5, AsksCutoff: 0.3, Cap: 5}
	noul := func(p float64) jev.Answer { return jev.Answer{Type: jev.TypeNoul, Noul: p} }
	var observed []string
	pick := func(j *workJev, th workpick.Thresholds, msg *workpick.Message) workPicked {
		r := &workRunner{cfg: Work{Jev: j, Thresholds: th, PickWait: 80 * time.Millisecond}, observe: func(p string, _ time.Duration) { observed = append(observed, p) }}
		return r.pickWork(ctx, &chatBox{}, "Tailoring the structural RFP.", "", docs, msg)
	}

	// Only current documents with text are offered: d1 is a, d2 is c.
	var sent jev.Call
	good := &workJev{answer: func(_ context.Context, c jev.Call) (jev.Result, error) {
		sent = c
		return jev.Result{Answers: map[string]jev.Answer{"d1": noul(0.2), "d2": noul(0.9), workpick.Asks: noul(0.1)}}, nil
	}}
	got := pick(good, th, &workpick.Message{Subject: "Thanks", Body: "Noted."})
	if got.How != "jev" || got.Jev != "picked" || len(got.Docs) != 1 || got.Docs[0].ID != "c" || got.Asks == nil || *got.Asks {
		t.Fatalf("picked %+v", got)
	}
	if sent.Priority != jev.PriorityBackground || len(sent.Questions) != 3 {
		t.Fatalf("the call: priority %v, %d questions", sent.Priority, len(sent.Questions))
	}

	failed := &workJev{answer: func(context.Context, jev.Call) (jev.Result, error) { return jev.Result{}, errors.New("jev is down") }}
	if got := pick(failed, th, nil); got.How != "keywords" || got.Jev != "failed" || got.Asks != nil {
		t.Fatalf("Jev down: %+v", got)
	}
	late := &workJev{answer: func(ctx context.Context, _ jev.Call) (jev.Result, error) {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		return jev.Result{}, ctx.Err()
	}}
	began := time.Now()
	if got := pick(late, th, nil); got.How != "keywords" || got.Jev != "late" || time.Since(began) > time.Second {
		t.Fatalf("Jev late: %+v after %v", got, time.Since(began))
	}
	off := &workJev{answer: good.answer}
	if got := pick(off, workpick.Thresholds{}, nil); off.calls != 0 || got.How != "keywords" || got.Jev != "" {
		t.Fatalf("no cut-off asked Jev: %+v", got)
	}
	if len(observed) != 3 {
		t.Fatalf("work_pick observed %d times, want 3", len(observed))
	}
}

// The second reader is shown what a source cites as a person writes it: a
// document by title and page, where "p10" is page 10 and not passage p10,
// and a revision "P1" is not a page. A tag in brackets is always a tag,
// and one of SiteWise's own records says it is not shown, so the reader
// does not take that for "not read".
func TestSourceTextReadsAPersonsSource(t *testing.T) {
	st := &agent.State{
		Passages: map[string]agent.Passage{
			"p10": {ID: "p10", Document: "Fee proposal", Page: 3, Text: "Our fee is as set out."},
			"p78": {ID: "p78", Document: "Design Brief", Page: 9, Text: "Slab surface tolerance to be no less than FF50 and FL30."},
			"p79": {ID: "p79", Document: "Design Brief rev P1", Page: 10, Text: "Existing external wall to be maintained."},
			"p70": {ID: "p70", Document: "Design Brief", Page: 1, Text: "Design Brief P1"},
		},
		Facts: map[string]agent.Fact{"f34": {Label: "Develop the schematic design", Value: "20 d", Source: "Program"}},
	}
	got := sourceText(st, `Design Brief rev P1 p10, s4.06: "Existing external wall to be maintained"`)
	if !strings.Contains(got, "[p79] Design Brief rev P1, page 10: Existing external wall") || strings.Contains(got, "fee") || strings.Contains(got, "[p70]") {
		t.Fatalf("title and page: %q", got)
	}
	if got := sourceText(st, "Design Brief rev P1 pp. 9-10"); !strings.Contains(got, "[p78]") || !strings.Contains(got, "[p79]") || strings.Index(got, "[p78]") > strings.Index(got, "[p79]") {
		t.Fatalf("a page range: %q", got)
	}
	if got := sourceText(st, "Program row [f34], fortnightly"); !strings.Contains(got, "[f34] Develop the schematic design: 20 d (Program)") {
		t.Fatalf("a bracketed tag: %q", got)
	}
	if got := sourceText(st, "quoted in p10"); !strings.Contains(got, "[p10] Fee proposal, page 3") {
		t.Fatalf("a bare tag still reads when nothing else does: %q", got)
	}
	if got := sourceText(st, "Profile: industrial warehouse, not a house"); !strings.Contains(got, "SiteWise's own record") || !strings.Contains(got, "Profile") {
		t.Fatalf("a record: %q", got)
	}
	if got := sourceText(st, "the email's date"); got != "(the source names no passage or figure read in this run)" {
		t.Fatalf("nothing: %q", got)
	}
}

// A run's note counts an RFP's drafted settings, not the cards that wrote
// them: four applies that left nine settings are nine changes to check.
func TestWorkSummaryCountsRFPSettings(t *testing.T) {
	cards := []agent.Card{{Kind: "change", Area: "reports", Lines: []string{"Tailored: 3 changes"}}, {Kind: "change", Area: "reports", Lines: []string{"Tailored: 6 changes"}},
		{Kind: "change", Area: "delivery", Lines: []string{"Added RFI-5"}}, {Kind: "prepared"}}
	if got := workSummary(cards, 9, 2, ""); got != "10 drafted changes to check, each with Undo; 1 change waiting for your click; the second reader doubted 2." {
		t.Fatalf("note: %q", got)
	}
	if got := workSummary(cards[:2], 0, 0, ""); got != "2 drafted changes to check, each with Undo." {
		t.Fatalf("no settings left: %q", got)
	}
}
