package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/store"
)

// The queue's own rules (review findings, 9 December 2026): a restart never
// runs twice what already wrote, a server with work off leaves nothing
// hanging, one org cannot take both slots ahead of another, and three an
// hour holds when triggers race.

// actorOf is the member's user id.
func actorOf(t *testing.T, a *app, m *member) string {
	t.Helper()
	team, _, err := a.store.Team(context.Background(), m.orgID, time.Now())
	if err != nil || len(team) == 0 {
		t.Fatalf("team %v %v", team, err)
	}
	return team[0].UserID
}

// claimOurs claims queued runs until one of ids comes up, and returns it.
func claimOurs(t *testing.T, a *app, at time.Time, ids ...string) store.WorkRun {
	t.Helper()
	for i := 0; i < 50; i++ {
		run, ok, err := a.store.ClaimWorkRun(context.Background(), at, time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim: %v %v", ok, err)
		}
		for _, id := range ids {
			if run.ID == id {
				return run
			}
		}
	}
	t.Fatal("never claimed")
	return store.WorkRun{}
}

// A run a restart stopped after it had changed something is not run again:
// it ends failed with Go's note, and what it wrote stays. A run that had
// changed nothing is put back once, as before.
func TestWorkRunThatWroteIsNotRunAgainAfterARestart(t *testing.T) {
	a := newApp(t) // no runner: nothing claims but the test
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Restart after writing")
	ctx := context.Background()
	actor := actorOf(t, a, m)
	queue := func(key string) store.WorkRun {
		run, err := a.store.QueueWorkRun(ctx, m.orgID, store.WorkRun{ProjectID: project, Kind: "review", Subject: map[string]string{"instruction": key},
			SubjectKey: key, Trigger: "asked", ActorID: actor, Title: "Review"})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	wrote, idle := queue("review:wrote"), queue("review:idle")
	now := time.Now()
	claimOurs(t, a, now, wrote.ID)
	claimOurs(t, a, now, idle.ID)
	// The first run's turn registered a row, as a respond run does.
	for _, run := range []store.WorkRun{wrote, idle} {
		turn, err := a.store.StartChatTurn(ctx, m.orgID, project, actor, "", "Draft the response.")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.store.SetWorkTurn(ctx, m.orgID, run.ID, turn.ConversationID, turn.ID, "scripted-work"); err != nil {
			t.Fatal(err)
		}
		if run.ID != wrote.ID {
			continue
		}
		changed := store.WithChange(ctx, store.Change{ID: store.NewChangeID(), OrgID: m.orgID, ProjectID: project, Actor: actor, Via: "chat", TurnID: turn.ID, Area: "delivery"})
		if _, err := a.store.CreateDelivery(changed, m.orgID, project, actor, store.DeliveryInput{Content: delivery.Content{Kind: "rfi", Title: "Footing depth"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := a.store.SweepWorkRuns(ctx, now.Add(2*time.Minute), "swept", "Stopped by a restart. What it had done is in its thread."); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.store.GetWorkRun(ctx, m.orgID, project, wrote.ID); got.Status != "failed" || got.Note != "Stopped by a restart. What it had done is in its thread." {
		t.Fatalf("a run that wrote: %s %q", got.Status, got.Note)
	}
	if got, _ := a.store.GetWorkRun(ctx, m.orgID, project, idle.ID); got.Status != "queued" {
		t.Fatalf("a run that wrote nothing: %s", got.Status)
	}
	items, err := a.store.ReadDelivery(ctx, m.orgID, project)
	if err != nil || len(items) != 1 {
		t.Fatalf("what the run wrote stays: %d items %v", len(items), err)
	}
}

// With background work off, a start ends every run left queued or running:
// the screens stop showing it at work, and its subject is free again.
func TestWorkRunsEndWhenTheServerStartsWithWorkOff(t *testing.T) {
	a := newApp(t) // no runner
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Work off")
	ctx := context.Background()
	actor := actorOf(t, a, m)
	subject := store.WorkRun{ProjectID: project, Kind: "cost_tailor", Subject: map[string]string{}, SubjectKey: "cost", Trigger: "asked", ActorID: actor, Title: "Tailor: Cost Plan"}
	queued, err := a.store.QueueWorkRun(ctx, m.orgID, subject)
	if err != nil {
		t.Fatal(err)
	}
	program := subject
	program.Kind, program.SubjectKey, program.Title = "program_tailor", "program", "Tailor: Program"
	running, err := a.store.QueueWorkRun(ctx, m.orgID, program)
	if err != nil {
		t.Fatal(err)
	}
	claimOurs(t, a, time.Now(), running.ID)
	if _, err := a.srv.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{queued.ID, running.ID} {
		got, _ := a.store.GetWorkRun(ctx, m.orgID, project, id)
		if got.Status != "failed" || got.Note == "" || got.FinishedAt == nil {
			t.Fatalf("run %s after a start with work off: %+v", id, got)
		}
	}
	if _, err := a.store.QueueWorkRun(ctx, m.orgID, subject); err != nil {
		t.Fatalf("the subject is still held: %v", err)
	}
	if runs := m.runs(t, project); len(runs) != 3 {
		t.Fatalf("runs %d", len(runs))
	} else if runs[0].Status != "queued" || runs[1].Status != "failed" || runs[2].Status != "failed" {
		t.Fatalf("runs %+v", runs)
	}
}

// One org with a run going does not take the second slot while another
// org has a run waiting, however much earlier its own was queued.
func TestWorkRunSlotsAreShared(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	if _, err := a.store.EndWorkRuns(ctx, time.Now(), "cleared for the test"); err != nil {
		t.Fatal(err)
	}
	busy, other := a.member(t, newUUID(t)), a.member(t, newUUID(t))
	busyProject, otherProject := busy.createProject(t, "Busy"), other.createProject(t, "Other")
	queue := func(m *member, project, key string) store.WorkRun {
		t.Helper()
		run, err := a.store.QueueWorkRun(ctx, m.orgID, store.WorkRun{ProjectID: project, Kind: "review", Subject: map[string]string{"instruction": key},
			SubjectKey: key, Trigger: "asked", ActorID: actorOf(t, a, m), Title: "Review"})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	first := queue(busy, busyProject, "review:1")
	second := queue(busy, busyProject, "review:2")
	time.Sleep(5 * time.Millisecond)
	theirs := queue(other, otherProject, "review:3")
	now := time.Now()
	if got := claimOurs(t, a, now, first.ID, second.ID, theirs.ID); got.ID != first.ID {
		t.Fatalf("the oldest goes first: %s", got.ID)
	}
	if got := claimOurs(t, a, now, second.ID, theirs.ID); got.ID != theirs.ID {
		t.Fatal("one org took both slots while another org waited")
	}
	// With no other org waiting, the busy org's next run is taken.
	if got := claimOurs(t, a, now, second.ID); got.ID != second.ID {
		t.Fatal("never claimed")
	}
}

// Three an hour holds when triggers race: the count and the insert are one.
func TestTriggeredRunsHoldThreeAnHourUnderRace(t *testing.T) {
	a := newApp(t)
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Race")
	ctx := context.Background()
	actor := actorOf(t, a, m)
	var wg sync.WaitGroup
	var mu sync.Mutex
	queued, refused := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.store.QueueTriggeredWorkRun(ctx, m.orgID, store.WorkRun{ProjectID: project, Kind: "respond", Subject: map[string]string{"message": fmt.Sprint(i)},
				SubjectKey: fmt.Sprintf("message:%d", i), Trigger: "mail", ActorID: actor, Title: "Respond"}, time.Now().Add(-time.Hour), 3)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				queued++
			case errors.Is(err, store.ErrTooManyTriggered):
				refused++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if queued != 3 || refused != 5 {
		t.Fatalf("queued %d, refused %d: want 3 and 5", queued, refused)
	}
}
