package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"sitewise/internal/events"
	"sitewise/internal/store"
)

// Work ahead (docs/plans/2026-12-08-work-runs.md, section 8): the two
// events that queue a run on their own, and only while the project's
// switch is on. Each runs after the event is committed, reads a few rows
// and queues; it never calls Jev or the model, and it cannot fail or hold
// up what set it off: an error is logged and the PM's own button remains.
// The run acts as the member who switched work ahead on (QueueWorkRun
// refuses anyone else), and three an hour is the most a project starts on
// its own.

// queueTriggered is QueueWorkRun, set at start-up: the mail routes' table
// reaches a trigger, a run reaches every route, and named directly the two
// would initialise in a circle (as workRoutes says of itself).
var queueTriggered func(ctx context.Context, d Deps, org, project, actor, kind string, subject map[string]string, trigger string) (store.WorkRun, error)

func init() { queueTriggered = QueueWorkRun }

// triggerWait bounds a trigger's own reads and its one insert.
const triggerWait = 2 * time.Second

// workAheadActor is the member a project's triggered runs act as, or ""
// when the switch is off, the server runs no background work, or that
// member has left the organisation.
func workAheadActor(ctx context.Context, d Deps, org, project string) string {
	if d.Work == nil {
		return ""
	}
	by, err := d.Store.AutoWorkBy(ctx, org, project)
	if err != nil || by == "" {
		return ""
	}
	if member, err := d.Store.Member(ctx, org, by); err != nil || !member {
		return ""
	}
	return by
}

// mailWorkAhead queues a respond run for a message that was just filed: one
// that came in, was filed (never one still held, and a discarded one is
// gone) and has words to answer.
func mailWorkAhead(d Deps, org, project, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), triggerWait)
	defer cancel()
	by := workAheadActor(ctx, d, org, project)
	if by == "" {
		return
	}
	m, err := d.Store.MailMessageByID(ctx, org, project, message)
	if err != nil || m.Direction != "in" || m.Status != "filed" || strings.TrimSpace(m.Body) == "" {
		return
	}
	queueAhead(ctx, d, org, project, by, "respond", map[string]string{"message": message}, "mail")
}

// ProfileRead is the background worker's word that a document's evidence
// pass is done. When that leaves the project's Profile update finished, each
// RFP and RFT draft that may be tailored gets a run (store.ReportsToTailor).
func (s *Server) ProfileRead(org, document string) {
	if s.work == nil {
		return
	}
	s.work.mu.Lock()
	d := s.work.deps
	s.work.mu.Unlock()
	if d == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), triggerWait)
	defer cancel()
	// The switch first: a project with work ahead off pays for no scan of
	// its jobs on each evidence pass.
	project, err := d.Store.DocumentProject(ctx, org, document)
	if err != nil || project == "" {
		return
	}
	by := workAheadActor(ctx, *d, org, project)
	if by == "" {
		return
	}
	if _, settled, err := d.Store.ProfileSettled(ctx, org, document); err != nil || !settled {
		return
	}
	reports, err := d.Store.ReportsToTailor(ctx, org, project)
	if err != nil {
		d.Log.Printf("work ahead org=%s: listing drafts to tailor: %v", org, err)
		return
	}
	for _, id := range reports {
		if !queueAhead(ctx, *d, org, project, by, "rfp_tailor", map[string]string{"report": id}, "profile") {
			return
		}
	}
}

// queueAhead queues one triggered run and reports whether another may
// follow. A subject with a live run, and the hour's limit, are not errors.
func queueAhead(ctx context.Context, d Deps, org, project, by, kind string, subject map[string]string, trigger string) bool {
	_, err := queueTriggered(ctx, d, org, project, by, kind, subject, trigger)
	switch {
	case err == nil, errors.Is(err, store.ErrRunLive):
		return true
	case errors.Is(err, errWorkTooMany), errors.Is(err, errWorkAutoOff), errors.Is(err, errWorkModelOff), errors.Is(err, errWorkOff):
		return false
	}
	d.Log.Printf("work ahead org=%s kind=%s: not queued: %v", org, kind, err)
	return false
}

// tellWork tells the project's screens a run moved: queued, started or
// ended. The payload names the run and nothing it read or wrote.
func tellWork(st *store.Store, broker *events.Broker, logger *log.Logger, org, project, run, status string) {
	payload, _ := json.Marshal(map[string]string{"project_id": project, "run_id": run, "status": status})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := st.AppendEvent(ctx, org, "work", "", string(payload)); err != nil && logger != nil {
		logger.Printf("work event org=%s: %v", org, err)
	}
	if broker != nil {
		broker.Wake(org)
	}
}
