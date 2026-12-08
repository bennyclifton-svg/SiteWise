package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sitewise/internal/store"
)

// Work runs' routes (docs/plans/2026-12-08-work-runs.md, section 2). None
// calls the model or Jev: POST /runs only queues, and the runner
// (work_runner.go) does the work outside any request.

// Budget paths (bench/budgets.json).
const (
	pathWorkQueue = "work_run_queue"
	pathWorkRead  = "work_runs_read"
	pathWorkPick  = "work_pick"
	pathWorkFile  = "work_project_file"
)

// workRoutes is a function, as chatRoutes is: a run's operations call
// routes in process, so a table would refer to itself.
func workRoutes() map[string]func(http.ResponseWriter, *http.Request, Deps) {
	return map[string]func(http.ResponseWriter, *http.Request, Deps){
		"POST /projects/{id}/runs":            postWorkRun,
		"GET /projects/{id}/runs":             getWorkRuns,
		"POST /projects/{id}/runs/{run}/stop": postWorkStop,
		"GET /org/work-notes":                 getWorkNotes,
		"PUT /org/work-notes":                 putWorkNotes,
		"PUT /projects/{id}/auto-work":        putAutoWork,
	}
}

func init() {
	routePaths["POST /projects/{id}/runs"] = pathWorkQueue
	routePaths["GET /projects/{id}/runs"] = pathWorkRead
	routePaths["POST /projects/{id}/runs/{run}/stop"] = pathWorkQueue
}

// Words a member reads when a run cannot start or ended early.
const (
	workNotSetUp    = "Work runs are not set up on this server."
	workModelOff    = "The model is switched off for your organisation. The owner can switch it on under Account."
	workAutoOff     = "Work ahead is off for this project."
	workTooMany     = "This project has started three runs on its own in the last hour; the next waits for the hour to pass."
	workActorGone   = "The member this run acts for is no longer in the organisation, so it stopped. What it wrote stays, with Undo."
	workStoppedNote = "Stopped on request. What it wrote before it stopped stays, with Undo."
)

// workCapWords say the month's limit is reached, in plain words.
func workCapWords(cap float64) string {
	return fmt.Sprintf("Background work has reached this month's limit for your organisation (US$%.0f, an estimate from the model's token counts). Runs start again next month.", cap)
}

// maxTriggeredAnHour is the most runs a project starts on its own in an
// hour.
const maxTriggeredAnHour = 3

// maxReviewInstruction bounds a review run's instruction.
const maxReviewInstruction = 2000

// workKindTitles are the words a run's chat thread is titled with.
var workKindTitles = map[string]string{"rfp_tailor": "Tailor", "respond": "Respond", "cost_tailor": "Tailor", "program_tailor": "Tailor", "review": "Review"}

// errWorkOff, errWorkModelOff, errWorkAutoOff and errWorkTooMany are why a
// run was not queued.
var (
	errWorkOff      = errors.New(workNotSetUp)
	errWorkModelOff = errors.New(workModelOff)
	errWorkAutoOff  = errors.New(workAutoOff)
	errWorkTooMany  = errors.New(workTooMany)
)

// workSubject is a checked subject: its key (one live run each), its
// title and its stored form.
type workSubject struct {
	Key, Title string
	Stored     map[string]string
}

// checkWorkSubject checks a subject against the project's records.
func checkWorkSubject(ctx context.Context, d Deps, org, project, kind string, subject map[string]string) (workSubject, error) {
	one := func(fields ...string) (string, string, error) {
		field, id := "", ""
		for _, f := range fields {
			if v := strings.TrimSpace(subject[f]); v != "" {
				if field != "" {
					return "", "", refuse("subject", "Name one of %s.", strings.Join(fields, ", "))
				}
				field, id = f, v
			}
		}
		if field == "" {
			return "", "", refuse("subject", "Name one of %s.", strings.Join(fields, ", "))
		}
		return field, id, nil
	}
	for k := range subject {
		switch k {
		case "report", "message", "document", "item", "instruction":
		default:
			return workSubject{}, refuse("subject", "%s is not part of a run's subject.", k)
		}
	}
	switch kind {
	case "rfp_tailor":
		_, id, err := one("report")
		if err != nil {
			return workSubject{}, err
		}
		s, err := d.Store.ReadWorkSubject(ctx, org, project, "report", id)
		if err != nil {
			return workSubject{}, err
		}
		if s.ReportKind != "rfp" && s.ReportKind != "rft" {
			return workSubject{}, refuse("subject", "Only an RFP or an RFT is tailored.")
		}
		return workSubject{Key: "report:" + id, Title: "Tailor: " + s.Title, Stored: map[string]string{"report": id}}, nil
	case "respond":
		field, id, err := one("message", "document", "item")
		if err != nil {
			return workSubject{}, err
		}
		s, err := d.Store.ReadWorkSubject(ctx, org, project, field, id)
		if err != nil {
			return workSubject{}, err
		}
		if field == "message" && s.Status != "filed" {
			return workSubject{}, refuse("subject", "That message is held. Accept it first, then ask for a response.")
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = "the message"
		}
		return workSubject{Key: field + ":" + id, Title: "Respond: " + clip(title, 80), Stored: map[string]string{field: id}}, nil
	case "review":
		text := strings.TrimSpace(subject["instruction"])
		if text == "" || len([]rune(text)) > maxReviewInstruction || len(subject) != 1 {
			return workSubject{}, refuse("subject", "A review takes your instruction, 1 to %d characters, and nothing else.", maxReviewInstruction)
		}
		return workSubject{Key: "review", Title: "Review: " + clip(text, 80), Stored: map[string]string{"instruction": text}}, nil
	case "cost_tailor", "program_tailor":
		if len(subject) != 0 {
			return workSubject{}, refuse("subject", "This kind of run takes no subject.")
		}
		if kind == "cost_tailor" {
			return workSubject{Key: "cost", Title: "Tailor: Cost Plan", Stored: map[string]string{}}, nil
		}
		return workSubject{Key: "program", Title: "Tailor: Program", Stored: map[string]string{}}, nil
	}
	return workSubject{}, refuse("kind", "Kinds are rfp_tailor, respond, cost_tailor, program_tailor and review.")
}

// QueueWorkRun queues a run on a project as actor, for Agent C's buttons
// and triggers as for the PM's own request. trigger is "asked" (a member
// asked), "mail" (a message filed and accepted) or "profile" (a finished
// Profile update); a triggered run needs the project's switch and acts as
// the member who switched it on, at most three an hour. Over the month's
// cap the run is recorded as refused, with its words, and returned
// without error. A subject with a live run returns that run and
// store.ErrRunLive.
func QueueWorkRun(ctx context.Context, d Deps, org, project, actor, kind string, subject map[string]string, trigger string) (store.WorkRun, error) {
	// The server makes a runner only beside chat (server.go).
	if d.Work == nil {
		return store.WorkRun{}, errWorkOff
	}
	switch trigger {
	case "asked":
	case "mail", "profile":
		by, err := d.Store.AutoWorkBy(ctx, org, project)
		if err != nil {
			return store.WorkRun{}, err
		}
		if by == "" || by != actor {
			return store.WorkRun{}, errWorkAutoOff
		}
	default:
		return store.WorkRun{}, refuse("trigger", "A run is asked for, or started by mail or a Profile update.")
	}
	if subject == nil {
		subject = map[string]string{}
	}
	s, err := checkWorkSubject(ctx, d, org, project, kind, subject)
	if err != nil {
		return store.WorkRun{}, err
	}
	on, err := d.Store.ModelEnabled(ctx, org)
	if err != nil {
		return store.WorkRun{}, err
	}
	if !on {
		return store.WorkRun{}, errWorkModelOff
	}
	run := store.WorkRun{ProjectID: project, Kind: kind, Subject: s.Stored, SubjectKey: s.Key, Trigger: trigger, ActorID: actor, Title: s.Title}
	if over, err := d.Work.overCap(ctx, org); err != nil {
		return store.WorkRun{}, err
	} else if over {
		run.Status, run.Note = "refused", workCapWords(d.Work.cfg.CapUSD)
	}
	var out store.WorkRun
	if trigger == "asked" {
		out, err = d.Store.QueueWorkRun(ctx, org, run)
	} else {
		// At most three an hour: counted and queued under one lock.
		out, err = d.Store.QueueTriggeredWorkRun(ctx, org, run, time.Now().Add(-time.Hour), maxTriggeredAnHour)
		if errors.Is(err, store.ErrTooManyTriggered) {
			err = errWorkTooMany
		}
	}
	if err != nil {
		return out, err
	}
	if out.Status == "queued" {
		d.Work.pump()
	}
	tellWork(d.Store, d.Broker, d.Log, org, project, out.ID, out.Status)
	return out, nil
}

// postWorkRun is POST /projects/{id}/runs {"kind","subject"}: 202 with the
// run queued (or refused over the cap), 409 with the live run when the
// subject has one.
func postWorkRun(w http.ResponseWriter, r *http.Request, d Deps) {
	s, ok := deliverySession(w, r, d, true)
	if !ok {
		return
	}
	var in struct {
		Kind    string            `json:"kind"`
		Subject map[string]string `json:"subject"`
	}
	if readProposalJSON(w, r, d.MaxBodyBytes, &in) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	run, err := QueueWorkRun(r.Context(), d, s.OrgID, r.PathValue("id"), s.UserID, in.Kind, in.Subject, "asked")
	writeWorkQueued(w, d, run, err)
}

func writeWorkQueued(w http.ResponseWriter, d Deps, run store.WorkRun, err error) {
	var bad *opError
	switch {
	case err == nil:
		writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
	case errors.Is(err, store.ErrRunLive):
		writeJSON(w, http.StatusConflict, map[string]any{"run": run})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "That is not in this project."})
	case errors.As(err, &bad):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": bad.Message})
	case errors.Is(err, errWorkOff), errors.Is(err, errWorkModelOff), errors.Is(err, errWorkAutoOff), errors.Is(err, errWorkTooMany):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		d.Log.Printf("work run queue: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The run could not be queued."})
	}
}

// getWorkRuns is GET /projects/{id}/runs: the latest 30, newest first, and
// whether work ahead is switched on for the project (the chat menu's
// switch reads it here, so there is no second read).
func getWorkRuns(w http.ResponseWriter, r *http.Request, d Deps) {
	s, ok := deliverySession(w, r, d, false)
	if !ok {
		return
	}
	runs, err := d.Store.WorkRuns(r.Context(), s.OrgID, r.PathValue("id"), 30)
	if err != nil {
		readFailed(w, d, "work runs", err)
		return
	}
	by, err := d.Store.AutoWorkBy(r.Context(), s.OrgID, r.PathValue("id"))
	if err != nil {
		readFailed(w, d, "work runs", err)
		return
	}
	for i := range runs {
		runs[i].Mine = runs[i].ActorID == s.UserID
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "auto_work": by != ""})
}

// postWorkStop is POST /projects/{id}/runs/{run}/stop. A queued run ends
// at once; a running one is cancelled where it stands, and what it wrote
// stays, with Undo. A run already ended is returned as it is.
func postWorkStop(w http.ResponseWriter, r *http.Request, d Deps) {
	if !pathIDs(w, r, "run") {
		return
	}
	s, ok := deliverySession(w, r, d, true)
	if !ok {
		return
	}
	run, err := stopWorkRun(r.Context(), d, opActor{s.OrgID, s.UserID}, r.PathValue("id"), r.PathValue("run"))
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "That is not in this project."})
		return
	}
	if err != nil {
		readFailed(w, d, "work stop", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func stopWorkRun(ctx context.Context, d Deps, who opActor, project, id string) (store.WorkRun, error) {
	run, err := d.Store.StopWorkRun(ctx, who.OrgID, project, id, workStoppedNote, time.Now())
	if err != nil {
		return run, err
	}
	if d.Work != nil {
		d.Work.cancel(run.ID)
	}
	tellWork(d.Store, d.Broker, d.Log, who.OrgID, project, run.ID, run.Status)
	return run, nil
}

// getWorkNotes is GET /org/work-notes: the org's standing notes.
func getWorkNotes(w http.ResponseWriter, r *http.Request, d Deps) {
	s, ok := memberSession(w, r, d)
	if !ok {
		return
	}
	notes, err := d.Store.WorkNotes(r.Context(), s.OrgID)
	if err != nil {
		readFailed(w, d, "work notes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"notes": notes})
}

// putWorkNotes is PUT /org/work-notes {"notes"}: the owner's words, read
// by every run after its playbook.
func putWorkNotes(w http.ResponseWriter, r *http.Request, d Deps) {
	if !originOK(r, d.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	s, ok := ownerSession(w, r, d)
	if !ok {
		return
	}
	var in struct {
		Notes *string `json:"notes"`
	}
	if readProposalJSON(w, r, d.MaxBodyBytes, &in) != nil || in.Notes == nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	notes := strings.TrimSpace(*in.Notes)
	if len([]rune(notes)) > store.MaxWorkNotes {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": fmt.Sprintf("Standing notes are at most %d characters.", store.MaxWorkNotes)})
		return
	}
	if err := d.Store.SetWorkNotes(r.Context(), s.OrgID, s.UserID, notes); err != nil {
		readFailed(w, d, "work notes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"notes": notes})
}

// putAutoWork is PUT /projects/{id}/auto-work {"on"}: the project's switch
// for triggered runs. On, they act as the member who switched it on.
func putAutoWork(w http.ResponseWriter, r *http.Request, d Deps) {
	s, ok := deliverySession(w, r, d, true)
	if !ok {
		return
	}
	var in struct {
		On *bool `json:"on"`
	}
	if readProposalJSON(w, r, d.MaxBodyBytes, &in) != nil || in.On == nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if err := setAutoWork(r.Context(), d, opActor{s.OrgID, s.UserID}, r.PathValue("id"), *in.On); err != nil {
		readFailed(w, d, "auto work", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"on": *in.On})
}

func setAutoWork(ctx context.Context, d Deps, who opActor, project string, on bool) error {
	by := ""
	if on {
		by = who.UserID
	}
	if err := d.Store.SetAutoWork(ctx, who.OrgID, project, by); err != nil {
		return err
	}
	if d.Broker != nil {
		d.Broker.Wake(who.OrgID)
	}
	return nil
}

// workOperations are chat's three: start a run (it changes no record, so
// it applies at once), stop one, and the project's switch, which is the
// PM's click.
func workOperations() []operation {
	return []operation{
		{Name: "work.start", About: "Start background work on this project: tailor an RFP or RFT, prepare a response to a message, a document or a register item, tailor the Cost Plan or the Program, or review against the PM's instruction. It only queues the work; the result arrives later as its own chat thread.",
			Fields: "kind (rfp_tailor|respond|cost_tailor|program_tailor|review); for rfp_tailor report (the RFP's or RFT's report id); for respond one of message (a message id), document (a document id) or item (a register item id); for review instruction (the PM's own words)",
			Routes: []string{"POST /projects/{id}/runs"}, NoUndo: true,
			Run: func(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
				var in struct {
					Kind        string `json:"kind"`
					Report      string `json:"report"`
					Message     string `json:"message"`
					Document    string `json:"document"`
					Item        string `json:"item"`
					Instruction string `json:"instruction"`
				}
				if err := decodeFields(raw, &in); err != nil {
					return "", err
				}
				subject := map[string]string{}
				for k, v := range map[string]string{"report": in.Report, "message": in.Message, "document": in.Document, "item": in.Item, "instruction": in.Instruction} {
					if strings.TrimSpace(v) != "" {
						subject[k] = v
					}
				}
				run, err := QueueWorkRun(ctx, d, who.OrgID, project, who.UserID, in.Kind, subject, "asked")
				switch {
				case errors.Is(err, store.ErrRunLive):
					return "", refuse("", "%s is already %s.", run.Title, map[bool]string{true: "running", false: "queued"}[run.Status == "running"])
				case errors.Is(err, errWorkOff), errors.Is(err, errWorkModelOff):
					return "", refuse("", "%s", err.Error())
				case err != nil:
					return "", err
				case run.Status == "refused":
					return "", refuse("", "%s", run.Note)
				}
				return "Queued: " + run.Title + ". The result arrives as its own chat thread.", nil
			}},
		{Name: "work.stop", About: "Stop background work that is queued or running. What it already wrote stays, with Undo.",
			Fields: "run (a run id; or leave it out to stop the latest run that is queued or running)",
			Routes: []string{"POST /projects/{id}/runs/{run}/stop"}, NoUndo: true,
			Run: func(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
				var in struct {
					Run string `json:"run"`
				}
				if err := decodeFields(raw, &in); err != nil {
					return "", err
				}
				runs, err := d.Store.WorkRuns(ctx, who.OrgID, project, 30)
				if err != nil {
					return "", err
				}
				var live []store.WorkRun
				for _, run := range runs {
					if run.Live() {
						live = append(live, run)
					}
				}
				var target store.WorkRun
				if strings.TrimSpace(in.Run) == "" {
					if len(live) == 0 {
						return "", refuse("run", "No work is queued or running on this project.")
					}
					target = live[0]
				} else if target, err = byRef(runs, func(r store.WorkRun) string { return r.ID }, in.Run, "run"); err != nil {
					return "", err
				}
				run, err := stopWorkRun(ctx, d, who, project, target.ID)
				if err != nil {
					return "", err
				}
				if run.Status != "stopped" {
					return run.Title + " had already ended.", nil
				}
				return "Stopped: " + run.Title + ".", nil
			}},
		{Name: "work.auto", About: "Switch work ahead on or off for this project: while on, a message filed and accepted and a finished Profile update start work on their own, acting as you.",
			Fields: "on (true|false)",
			Routes: []string{"PUT /projects/{id}/auto-work"}, Click: true,
			Run: func(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
				var in struct {
					On *bool `json:"on"`
				}
				if err := decodeFields(raw, &in); err != nil {
					return "", err
				}
				if in.On == nil {
					return "", refuse("on", "Say on true or false.")
				}
				if err := setAutoWork(ctx, d, who, project, *in.On); err != nil {
					return "", err
				}
				if *in.On {
					return "Work ahead is on for this project.", nil
				}
				return "Work ahead is off for this project.", nil
			}},
	}
}
