package httpapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"sitewise/internal/jev"
	"sitewise/internal/workpick"
)

// The one Jev call of a work run (docs/plans/2026-12-08-work-runs.md,
// section 3). It runs before the model is asked, at background priority,
// and waits at most two seconds; past that, or on any failure, Go's own
// ranking chooses (the documents' labels and chat's keyword ranking). The
// pick is never shown, is never a record and changes nothing: a document
// it leaves out is still listed by id in the project file. This is the
// only work file that reaches Jev; TestOnlyThePickReachesJevFromWork holds
// that.

// workAsker is the Jev client as the run's pick uses it.
type workAsker interface {
	Ask(context.Context, jev.Call) (jev.Result, error)
}

// workPicked is what the pick came to: the documents to read whole,
// strongest first, whether a message asks for anything (nil: unknown, so
// the run goes on), how it was chosen and how long it took.
type workPicked struct {
	Docs []docInfo
	Asks *bool
	How  string // "jev", "keywords"
	Jev  string // "picked", "none", "late", "failed" or "" (not asked)
	MS   int64
}

// pickWork chooses what a run reads. docs are the project's documents,
// current first; only current revisions are offered.
func (r *workRunner) pickWork(ctx context.Context, b *chatBox, subject string, about string, docs []docInfo, msg *workpick.Message) workPicked {
	var current []docInfo
	var labels []workpick.Document
	for _, d := range docs {
		if d.SupersededBy != "" || d.NoText || d.Reading {
			continue
		}
		current = append(current, d)
		labels = append(labels, workpick.Document{Title: d.Title, Kind: d.Kind, Discipline: d.Discipline, Number: d.Number, Revision: d.Revision})
		if len(current) == workpick.MaxDocuments {
			break
		}
	}
	out := workPicked{How: "keywords"}
	th := r.cfg.Thresholds
	if r.cfg.Jev != nil && th.On() && (len(current) > 0 || msg != nil) {
		st := workpick.NewState(subject, labels, msg)
		wait := r.cfg.PickWait
		if wait <= 0 {
			wait = workpick.Wait
		}
		began := time.Now()
		pctx, cancel := context.WithTimeout(ctx, wait)
		type answer struct {
			res jev.Result
			err error
		}
		// Buffered, so a client that answers late is not left blocked.
		done := make(chan answer, 1)
		go func() {
			res, err := r.cfg.Jev.Ask(pctx, workpick.Call(st, wait))
			done <- answer{res, err}
		}()
		select {
		case a := <-done:
			switch {
			case errors.Is(a.err, context.DeadlineExceeded):
				out.Jev = "late"
			case a.err != nil:
				out.Jev = "failed"
			default:
				p := th.Pick(st, a.res)
				out.Asks = p.Asks
				for _, key := range p.Documents {
					i := 0
					for j := 1; j < len(key); j++ {
						i = i*10 + int(key[j]-'0')
					}
					if i >= 1 && i <= len(current) {
						out.Docs = append(out.Docs, current[i-1])
					}
				}
				out.Jev = "none"
				if len(out.Docs) > 0 {
					out.Jev, out.How = "picked", "jev"
				}
			}
		case <-pctx.Done():
			out.Jev = "late"
		}
		cancel()
		out.MS = time.Since(began).Milliseconds()
		if r.observe != nil {
			r.observe(pathWorkPick, time.Since(began))
		}
	}
	if out.How == "jev" {
		return out
	}
	// Go's fallback: chat's own ranking of the documents about the run's
	// subject, by title, text and the profile's system labels.
	if strings.TrimSpace(about) != "" && len(current) > 0 {
		if ids := b.rankedAbout(ctx, about, current); len(ids) > 0 {
			out.Docs = ids
		}
	}
	return out
}
