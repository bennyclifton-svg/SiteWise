package httpapi_test

import (
	"encoding/json"
	"net/http"
	"sitewise/internal/procurement"
	"sitewise/internal/store"
	"strings"
	"testing"
)

// The RFP's transmittal is the tender's list (tender assembly 4.3): set on
// the tender, printed by the RFP's draft, refused as an RFP setting, and
// never another org's or project's document.
func TestRFPTransmittalIsolationAndSnapshot(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Transmittal")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated)
	m.correct(t, doc.ID, "title", "Survey issued for pricing", http.StatusOK)
	foreign := a.member(t, newUUID(t))
	foreignProject := foreign.createProject(t, "Foreign")
	foreignDoc := foreign.upload(t, foreignProject, "identity-page.pdf", http.StatusCreated)
	otherProject := m.createProject(t, "Other project")
	otherDoc := m.upload(t, otherProject, "identity-page.pdf", http.StatusCreated)
	var p procurement.Package
	m.call(t, http.MethodPost, "/api/projects/"+project+"/packages", []byte(`{"kind":"services","title":"Architect","discipline_id":"consultant.architect"}`), http.StatusCreated, &p)
	var r store.Report
	raw, _ := json.Marshal(map[string]string{"kind": "rfp", "package_id": p.ID})
	m.call(t, http.MethodPost, "/api/projects/"+project+"/reports", raw, http.StatusCreated, &r)
	base := "/api/reports/" + r.ID
	var draft store.ReportDraft
	m.call(t, http.MethodPost, base+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, &draft)
	tender := "/api/projects/" + project + "/packages/" + p.ID + "/tender"
	put := func(ids []string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"document_ids": ids})
		m.call(t, http.MethodPatch, tender, body, want, nil)
	}
	put([]string{foreignDoc.ID}, http.StatusNotFound)
	put([]string{otherDoc.ID}, http.StatusNotFound)
	put([]string{newUUID(t)}, http.StatusNotFound)
	put([]string{doc.ID, doc.ID}, http.StatusOK)
	check := func(want int, title string) {
		t.Helper()
		var view store.ReportView
		m.getJSON(t, base, &view)
		if view.Draft == nil {
			t.Fatal("no draft")
		}
		draft = *view.Draft
		for _, section := range draft.Sections {
			for _, block := range section.Blocks {
				if block.ID == "rfp:project:information" {
					if block.Table == nil || len(block.Table.Rows) != want {
						t.Fatalf("schedule: %+v", block.Table)
					}
					if want > 0 && block.Table.Rows[0][1] != title {
						t.Fatalf("title: %v", block.Table.Rows)
					}
					return
				}
			}
		}
		t.Fatal("missing transmittal")
	}
	// The PATCH rebuilt the draft: it prints the tender's list at once.
	check(1, "Survey issued for pricing")
	// A refresh prints the documents as they now read.
	m.correct(t, doc.ID, "title", "Later title", http.StatusOK)
	m.call(t, http.MethodPost, base+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, nil)
	check(1, "Later title")
	put([]string{}, http.StatusOK)
	check(0, "")
	m.call(t, http.MethodPost, base+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, nil)
	check(0, "")
	// The RFP's own transmittal and dates are refused: they are the tender's.
	for _, key := range []string{"transmittal", "field:closes", "field:questions_close"} {
		body, _ := json.Marshal(map[string]any{"value": []string{}, "version": draft.Version})
		if key != "transmittal" {
			body, _ = json.Marshal(map[string]any{"value": "2099-12-01", "version": draft.Version})
		}
		resp := m.do(t, http.MethodPut, base+"/settings/"+key, body)
		var out struct{ Error, Message string }
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if resp.StatusCode != http.StatusConflict || out.Error != "moved_to_tender" || !strings.Contains(out.Message, "Set this on the tender") {
			t.Fatalf("%s = %d %+v", key, resp.StatusCode, out)
		}
	}
	raw, _ = json.Marshal(map[string]any{"value": []string{}, "version": draft.Version})
	foreign.call(t, http.MethodPut, base+"/settings/transmittal", raw, http.StatusNotFound, nil)
}

// Only a package's RFP or RFT sends its transmittal and dates to the
// tender: another report (the project management plan) is not told to set
// its settings on a tender it has none of (review M7).
func TestTransmittalSettingMovesOnlyOnAPackage(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Plan transmittal")
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated)
	var r store.Report
	m.call(t, http.MethodPost, "/api/projects/"+project+"/reports", []byte(`{"kind":"pmp"}`), http.StatusCreated, &r)
	var draft store.ReportDraft
	m.call(t, http.MethodPost, "/api/reports/"+r.ID+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, &draft)
	for _, key := range []string{"transmittal", "field:closes", "field:questions_close"} {
		body, _ := json.Marshal(map[string]any{"value": []map[string]string{{"ID": doc.ID}}, "version": draft.Version})
		if key != "transmittal" {
			body, _ = json.Marshal(map[string]any{"value": "2099-12-01", "version": draft.Version})
		}
		resp := m.do(t, http.MethodPut, "/api/reports/"+r.ID+"/settings/"+key, body)
		var out struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if out.Error == "moved_to_tender" {
			t.Fatalf("%s on a plan = %d moved_to_tender", key, resp.StatusCode)
		}
	}
}
