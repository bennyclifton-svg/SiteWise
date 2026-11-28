package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"sitewise/internal/latency"
)

// TestCloseOutBudgets holds tender_record and tender_close_out in
// bench/budgets.json on the local test database: the tender record of a
// package with 8 firms, 6 addenda and 40 queries, request to the last byte;
// and the close-out letters to its 8 firms, press to the 202. Between
// close-out samples the day's messages are cleared, and the letters with
// them, as the Release bench clears its own.
func TestCloseOutBudgets(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 8)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := budgets.MinSamples
	if n < 10 {
		n = 10
	}
	for i := 0; i < 6; i++ {
		d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": fmt.Sprintf("Question %d?", i+1), "answer": "Answered."}}}, http.StatusOK)
		if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
			t.Fatalf("issue %d = %d %s", i+1, code, text)
		}
	}
	for i := 0; i < 40; i++ {
		f.m.ops(t, f.project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "tender_query", "package": f.pkg, "question": fmt.Sprintf("Typed question %d?", i+1), "firm": f.names[i%8]}))
	}
	var winner string
	for i := 0; i < 8; i++ {
		sub := f.lodgeFile(t, i)
		if i == 0 {
			winner = sub
		}
	}
	f.setClosing(t, time.Now().Add(-time.Minute))
	f.awardTo(t, winner, "250000.00")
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
	samples := map[string][]int64{}
	timed := func(path string, run func()) {
		start := time.Now()
		run()
		samples[path] = append(samples[path], time.Since(start).Microseconds())
	}
	hits := f.a.jevHits.Load()
	for i := 0; i < n; i++ {
		timed("tender_record", func() {
			resp := f.m.do(t, http.MethodGet, f.base()+"/record", nil)
			body := make([]byte, 4)
			_, _ = resp.Body.Read(body)
			for {
				if _, err := resp.Body.Read(make([]byte, 32<<10)); err != nil {
					break
				}
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || string(body) != "%PDF" {
				t.Fatalf("record = %d", resp.StatusCode)
			}
		})
	}
	for i := 0; i < n; i++ {
		clearMail()
		letters := defaultLetters(f.sheet(t))
		if len(letters) != 8 {
			t.Fatalf("%d letters to send", len(letters))
		}
		timed("tender_close_out", func() {
			if code, text := f.closeOut(t, letters); code != http.StatusAccepted {
				t.Fatalf("close-out = %d %s", code, text)
			}
		})
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("close out called Jev")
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
