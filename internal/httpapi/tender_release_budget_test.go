package httpapi_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"sitewise/internal/latency"
)

// TestTenderPeriodBudgets holds tender_sheet and tender_release in
// bench/budgets.json on the local test database: the sheet with 8 firms,
// and Release to 8 firms to the 202 (links, sheets and messages in one
// transaction). Between Release samples the package is put back as it was
// before Release; the sends leave through the sink after the clock stops.
func TestTenderPeriodBudgets(t *testing.T) {
	ctx := context.Background()
	f := newTenderFixture(t, 8)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := budgets.MinSamples
	if n < 10 {
		n = 10
	}
	samples := map[string][]int64{}
	timed := func(path string, run func()) {
		start := time.Now()
		run()
		samples[path] = append(samples[path], time.Since(start).Microseconds())
	}
	hits := f.a.jevHits.Load()
	for i := 0; i < n; i++ {
		timed("tender_sheet", func() {
			if s := f.sheet(t); len(s.Tenderers) != 8 {
				t.Fatalf("sheet lists %d firms", len(s.Tenderers))
			}
		})
	}
	invitation := "/api/projects/" + f.project + "/procurement/packages/" + f.pkg + "/invitations/" + f.firms[7]
	for i := 0; i < n; i++ {
		late := map[bool]string{true: "true", false: "false"}[i%2 == 0]
		timed("tender_edit_record", func() {
			f.m.call(t, http.MethodPatch, f.base(), []byte(`{"closes_on":"2099-12-11","closes_time":"16:00","accept_late":`+late+`}`), http.StatusOK, nil)
		})
		timed("tender_edit_record", func() {
			f.m.call(t, http.MethodPatch, invitation, []byte(`{"declined":`+late+`,"reason":""}`), http.StatusOK, nil)
		})
	}
	f.m.call(t, http.MethodPatch, invitation, []byte(`{"declined":false}`), http.StatusOK, nil)
	reset := func() {
		tx, err := f.conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		// The one write a sent message allows is the project's own delete;
		// the bench takes it to start each sample from the same day's count.
		for _, sql := range []string{`SET LOCAL sitewise.deleting_project = '1'`,
			`DELETE FROM mail_messages WHERE org_id=$1::uuid`, `DELETE FROM guest_grants WHERE org_id=$1::uuid`,
			// The tender row keeps its list (tender assembly): only the release goes.
			`UPDATE package_tenders SET released_at=NULL, released_document_ids=NULL, closes_at=NULL, closes_set=false WHERE org_id=$1::uuid`} {
			args := []any{f.m.orgID}
			if sql[0] == 'S' {
				args = nil
			}
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < n; i++ {
		reset()
		timed("tender_release", func() {
			if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00"}); code != http.StatusAccepted {
				t.Fatalf("release = %d %s", code, text)
			}
		})
	}
	// Addenda on the released package (slice 3): each draft written is a
	// record edit; each issue to the 8 firms is timed to the 202, the day's
	// messages cleared before it as Release's reset does.
	clearMail := func() {
		tx, err := f.conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		for _, sql := range []string{`SET LOCAL sitewise.deleting_project = '1'`, `DELETE FROM mail_messages WHERE org_id=$1::uuid`} {
			args := []any{f.m.orgID}
			if sql[0] == 'S' {
				args = nil
			}
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < n; i++ {
		clearMail()
		var d struct {
			ReportID string `json:"report_id"`
		}
		timed("tender_edit_record", func() {
			f.m.call(t, http.MethodPost, f.base()+"/addenda", []byte(`{"answers":[{"question":"Is scaffold by others?","answer":"No."}],"document_ids":["`+f.docs[0]+`"]}`), http.StatusOK, &d)
		})
		timed("tender_addendum", func() {
			f.m.call(t, http.MethodPost, f.base()+"/addenda/"+d.ReportID+"/issue", []byte(`{}`), http.StatusAccepted, nil)
		})
	}
	// The sheet again, now with every addendum on it (plan 5.7: 6 or more).
	for i := 0; i < n; i++ {
		timed("tender_sheet", func() {
			if s := f.sheet(t); len(s.Addenda) != n {
				t.Fatalf("sheet lists %d addenda", len(s.Addenda))
			}
		})
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("the tender period called Jev")
	}
	var scoped latency.Budgets
	scoped.MinSamples = budgets.MinSamples
	for _, p := range budgets.Paths {
		if _, ok := samples[p.Name]; ok {
			scoped.Paths = append(scoped.Paths, p)
		}
	}
	for name, got := range samples {
		p50, _ := latency.Percentile(got, 0.5)
		p90, _ := latency.Percentile(got, 0.9)
		t.Logf("%s: %d samples, p50 %d us, p90 %d us", name, len(got), p50, p90)
	}
	if code, report := latency.Gate(scoped, samples, true); code != 0 {
		t.Fatal(report)
	}
}
