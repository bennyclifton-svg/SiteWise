package httpapi

import (
	"context"
)

// A work run acts as its actor (docs/plans/2026-12-08-work-runs.md,
// section 2). Its operations go through the same routes a screen's do, so
// those routes need a session. The run's session is carried in the
// context under a key no other package can name, set only by the runner
// (work_runner.go), and honoured at the one seam every member route goes
// through (memberSession). Nothing in a request can set a context value,
// whatever its headers or cookies; TestNoRequestActsAsARun holds that.

type workActorKey struct{}

type workActor struct {
	org, user, run string
}

// withWorkActor marks a context as a run acting as a member. Only the
// runner calls it.
func withWorkActor(ctx context.Context, org, user, run string) context.Context {
	return context.WithValue(ctx, workActorKey{}, workActor{org: org, user: user, run: run})
}

// workActorOf is the run a context acts for, if any.
func workActorOf(ctx context.Context) (workActor, bool) {
	a, ok := ctx.Value(workActorKey{}).(workActor)
	return a, ok && a.org != "" && a.user != ""
}

// WorkRunOf is the id of the run a write is made in, or "": an operation
// that records its value as drafted names the run as its source
// (reports.rfp_set records basis {"drafted": {"source", "run"}}).
func workRunOf(ctx context.Context) string {
	a, _ := workActorOf(ctx)
	return a.run
}
