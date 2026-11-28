package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"sitewise/internal/latency"
)

// TestTenderAssemblyBudgets holds the tender page's assembly writes to
// tender_edit_record and its read to tender_sheet (tender assembly 4.7):
// PATCH …/tender listing 40 documents (39 and 40 in turn, so every sample
// writes, rebuilds nothing it need not and records one change), the own
// tender document chosen among them, POST /tenders on a title of the PM's
// own, and the sheet read with the 40 listed. No Jev, no model.
func TestTenderAssemblyBudgets(t *testing.T) {
	f := newTenderFixture(t, 8)
	budgets, err := latency.LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := budgets.MinSamples
	if n < 10 {
		n = 10
	}
	docs := make([]string, 40)
	for i := range docs {
		docs[i] = f.doc(t, f.m, f.project, fmt.Sprintf("A-%03d Sheet.pdf", i+1), fmt.Sprintf("A-%03d", i+1), "A", []byte(fmt.Sprintf("%%PDF sheet %d", i+1)))
	}
	samples := map[string][]int64{}
	// Each write's own samples too, for the evidence note.
	each := map[string][]int64{}
	timedAs := func(path, what string, run func()) {
		start := time.Now()
		run()
		took := time.Since(start).Microseconds()
		samples[path] = append(samples[path], took)
		each[what] = append(each[what], took)
	}
	timed := func(path string, run func()) { timedAs(path, path, run) }
	hits := f.a.jevHits.Load()
	for i := 0; i < n; i++ {
		list := docs
		if i%2 == 1 {
			list = docs[1:]
		}
		body, _ := json.Marshal(map[string]any{"document_ids": list})
		var out struct {
			ChangeID string `json:"change_id"`
		}
		timedAs("tender_edit_record", "PATCH tender, 40 documents", func() { f.m.call(t, http.MethodPatch, f.base(), body, http.StatusOK, &out) })
		if out.ChangeID == "" {
			t.Fatal("a 40-document write recorded no change")
		}
		own, _ := json.Marshal(map[string]any{"request": map[string]string{"kind": "document", "document_id": list[i%len(list)]}})
		timedAs("tender_edit_record", "PATCH tender, own document", func() { f.m.call(t, http.MethodPatch, f.base(), own, http.StatusOK, nil) })
		titled, _ := json.Marshal(map[string]string{"title": fmt.Sprintf("Package %02d", i), "kind": "works"})
		timedAs("tender_edit_record", "POST tenders", func() {
			f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/tenders", titled, http.StatusCreated, nil)
		})
	}
	for i := 0; i < n; i++ {
		timed("tender_sheet", func() {
			if s := f.sheet(t); len(s.Particulars.DocumentIDs) < 39 || len(s.Tenderers) != 8 {
				t.Fatalf("sheet lists %d documents, %d firms", len(s.Particulars.DocumentIDs), len(s.Tenderers))
			}
		})
	}
	if f.a.jevHits.Load() != hits {
		t.Fatal("tender assembly called Jev")
	}
	for what, got := range each {
		p50, _ := latency.Percentile(got, .5)
		p90, _ := latency.Percentile(got, .9)
		t.Logf("%s: p50=%d us p90=%d us", what, p50, p90)
	}
	gateTender(t, []string{"tender_edit_record", "tender_sheet"}, samples)
}
