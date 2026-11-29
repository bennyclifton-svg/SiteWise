package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitewise/internal/procurement"
	"sitewise/internal/store"
)

// The first live tender simulation run (testing/synthetic/FINDINGS.md):
// F56, no firm is ever sent another firm's prices; F58, a lodged tender is
// never deleted; F61, an RFP's words and dates. Every firm is invented.

// packageListing makes a new package whose issued transmittal lists docs
// (an issue is frozen, so each transmittal is its own package).
func (f *tenderFixture) packageListing(t *testing.T, discipline string, docs ...string) {
	t.Helper()
	f.docs = docs
	f.addPackageOf(t, 2, discipline)
}

// markCommercial files a document as kind "commercial", as filing does a
// fee proposal.
func (f *tenderFixture) markCommercial(t *testing.T, doc string) {
	t.Helper()
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO decisions (org_id,id,document_id,field,value,band,decided_by) VALUES ($1::uuid,$2::uuid,$3::uuid,'kind','commercial','green','rule')`, f.m.orgID, newUUID(t), doc); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseRefusesACommercialDocument(t *testing.T) {
	f := newTenderFixture(t, 2)
	// Another consultant's fee proposal, filed as commercial, on the transmittal.
	fee := f.doc(t, f.m, f.project, "Geotech fee proposal.pdf", "GT-77", "A", []byte("%PDF fee $12,400"))
	f.markCommercial(t, fee)
	plan := f.docs
	f.packageListing(t, "consultant.civil", plan[0], plan[1], fee)
	s := f.sheet(t)
	if s.Release.Ready || len(s.Release.Blockers) != 1 || !strings.Contains(s.Release.Blockers[0], "Geotech fee proposal.pdf") {
		t.Fatalf("release check %+v", s.Release)
	}
	code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00"})
	// Filed commercial by a rule, so the words say how to fix a wrong reading (F62).
	if code != http.StatusConflict || !strings.Contains(text, "SiteWise read Geotech fee proposal.pdf as a quote or tender") || !strings.Contains(text, "correct its kind in Documents") {
		t.Fatalf("release = %d %s", code, text)
	}
	f.nothingReleased(t, "a commercial document on the transmittal")
	// The tender page refuses to list it at all.
	raw, _ := json.Marshal(map[string]any{"document_ids": []string{plan[0], fee}})
	if resp := f.m.do(t, http.MethodPatch, f.base(), raw); resp.StatusCode != http.StatusConflict {
		t.Fatalf("listing a fee proposal = %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}

	// The package's own earlier proposal (a submission's document, filed as
	// a drawing because it cites one): refused by name, not as "sealed".
	own := f.doc(t, f.m, f.project, "Tallow TCE-2603.pdf", "", "", []byte("%PDF tallow"))
	f.packageListing(t, "consultant.structural", plan[0], plan[1], own)
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on,document_id)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,'Tallow TCE-2603.pdf','received',current_date,$6::uuid)`, f.m.orgID, newUUID(t), f.project, f.pkg, f.firms[0], own); err != nil {
		t.Fatal(err)
	}
	code, text = f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00"})
	if code != http.StatusConflict || !strings.Contains(text, "Tallow TCE-2603.pdf") || strings.Contains(text, "sealed") {
		t.Fatalf("release with its own proposal = %d %s", code, text)
	}
	f.nothingReleased(t, "the package's own proposal on the transmittal")

	// Taken off, Release goes.
	f.packageListing(t, "consultant.acoustic", plan...)
	if code, text := f.release(t, map[string]any{"closes_on": "2099-12-11", "closes_time": "17:00"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
}

func TestAddendumRefusesACommercialDocument(t *testing.T) {
	f := releasedTender(t, 2)
	fee := f.doc(t, f.m, f.project, "Civil fee proposal.pdf", "CV-1", "A", []byte("%PDF civil fee"))
	f.markCommercial(t, fee)
	raw, _ := json.Marshal(map[string]any{"document_ids": []string{fee}})
	resp := f.m.do(t, http.MethodPost, f.addenda(), raw)
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(text), "Civil fee proposal.pdf") {
		t.Fatalf("addendum draft = %d %s", resp.StatusCode, text)
	}
}

// An issue frozen before the rule lists a document that is commercial now:
// the link page, its download and Download all leave it out.
func TestLinkPageNeverServesACommercialDocument(t *testing.T) {
	f := releasedTender(t, 1)
	f.markCommercial(t, f.docs[1])
	g := f.firmGuest(t, 0)
	p, _ := guestPage(t, g)
	if len(p.Documents) != 1 || p.Documents[0].ID != f.docs[0] {
		t.Fatalf("page documents %+v", p.Documents)
	}
	if code, _ := g.raw(t, http.MethodGet, "/api/guest/documents/"+f.docs[1]+"/file?share="+g.share, nil, false); code != http.StatusNotFound {
		t.Fatalf("commercial download = %d", code)
	}
	resp := g.send(t, http.MethodGet, "/api/guest/documents.zip", nil, false, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2 || zr.File[1].Name != "A-101 Plan.pdf" {
		t.Fatalf("zip %v %v", err, zr)
	}
}

func TestLodgedTenderIsNeverDeleted(t *testing.T) {
	f := releasedTender(t, 2)
	subA := f.lodgeFile(t, 0)
	f.lodgeFile(t, 1)
	var doc string
	if err := f.conn.QueryRow(context.Background(), `SELECT document_id::text FROM submissions WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, subA).Scan(&doc); err != nil {
		t.Fatal(err)
	}
	del := func(what string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"document_ids": []string{doc}})
		resp := f.m.do(t, http.MethodPost, "/api/projects/"+f.project+"/documents/delete", raw)
		text, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusConflict || !strings.Contains(string(text), "never deleted") || !strings.Contains(string(text), "withdraw") {
			t.Fatalf("delete %s = %d %s", what, resp.StatusCode, text)
		}
		if n := f.count(t, `SELECT count(*) FROM documents WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, doc); n != 1 {
			t.Fatalf("delete %s removed the tender", what)
		}
	}
	f.setClosing(t, time.Now().Add(-time.Minute))
	del("after closing")
	f.awardTo(t, subA, "100000.00")
	del("after award")
	// Withdrawn, it is still the record.
	if _, err := f.conn.Exec(context.Background(), `UPDATE submissions SET status='withdrawn' WHERE org_id=$1::uuid AND id=$2::uuid`, f.m.orgID, subA); err != nil {
		t.Fatal(err)
	}
	del("withdrawn")
	// A document that is no tender still goes.
	plain := f.doc(t, f.m, f.project, "Sketch.pdf", "", "", []byte("%PDF sketch"))
	f.m.call(t, http.MethodPost, "/api/projects/"+f.project+"/documents/delete", []byte(`{"document_ids":["`+plain+`"]}`), http.StatusOK, nil)
}

// An RFP's invitation says proposals, and every date is in words; the
// questions close against the closing nominated at Release, not the
// request's proposed closing.
func TestRFPInvitationWordsAndQuestionsClose(t *testing.T) {
	f := newTenderFixture(t, 1)
	if s := f.sheet(t); s.Particulars.Request != "rfp" || s.Particulars.QuestionsClose != "" {
		t.Fatalf("before a closing is nominated %+v", s.Particulars)
	}
	// Nominated at Release, ten days ahead (the RFT said 2099-12-11).
	closes := time.Now().In(store.SydneyLocation()).AddDate(0, 0, 14)
	on := closes.Format("2006-01-02")
	if code, text := f.release(t, map[string]any{"closes_on": on, "closes_time": "17:00"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	s := f.sheet(t)
	want := s.Particulars.QuestionsClose
	if !s.Particulars.QuestionsCloseDefault || want == "" || want >= on || want < store.SydneyDate(time.Now()) {
		t.Fatalf("questions close %q against %s", want, on)
	}
	body := f.released(t)[0].body
	if !strings.Contains(body, "You are invited to submit a proposal for") || !strings.Contains(body, "Proposals close: ") || !strings.Contains(body, "Late proposals: ") ||
		strings.Contains(body, "Tenders close") || !strings.Contains(body, "Questions close: "+store.DateWords(want)+".") || strings.Contains(body, want) {
		t.Fatalf("invitation %q", body)
	}
	g := f.firmGuest(t, 0)
	if p, _ := guestPage(t, g); p.Quote == nil || p.Quote.Request != "rfp" {
		t.Fatalf("link page %+v", p.Quote)
	}
}

// A closing nominated inside 7 working days leaves questions open on the
// day of Release, never closed before the firm is invited.
func TestQuestionsNeverCloseBeforeRelease(t *testing.T) {
	f := newTenderFixture(t, 1)
	on := time.Now().In(store.SydneyLocation()).AddDate(0, 0, 1).Format("2006-01-02")
	if code, text := f.release(t, map[string]any{"closes_on": on, "closes_time": "17:00"}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	if q := f.sheet(t).Particulars.QuestionsClose; q != store.SydneyDate(time.Now()) {
		t.Fatalf("questions close %q, want the day of Release", q)
	}
}

// F56, since tender assembly: the RFP prints the tender's list, empty until
// the PM chooses documents on the tender page, which never lists a fee
// proposal.
func TestRFPDefaultTransmittalLeavesOutAFeeProposal(t *testing.T) {
	a := newApp(t, withProfile(t))
	m := a.member(t, newUUID(t))
	project := m.createProject(t, "Default transmittal")
	plan := m.upload(t, project, "identity-page.pdf", http.StatusCreated)
	fee := m.upload(t, project, "rotated-title-block.pdf", http.StatusCreated)
	m.correct(t, fee.ID, "kind", "commercial", http.StatusOK)
	var p procurement.Package
	m.call(t, http.MethodPost, "/api/projects/"+project+"/packages", []byte(`{"kind":"services","title":"Architect","discipline_id":"consultant.architect"}`), http.StatusCreated, &p)
	var r store.Report
	raw, _ := json.Marshal(map[string]string{"kind": "rfp", "package_id": p.ID})
	m.call(t, http.MethodPost, "/api/projects/"+project+"/reports", raw, http.StatusCreated, &r)
	var draft store.ReportDraft
	m.call(t, http.MethodPost, "/api/reports/"+r.ID+"/draft", []byte(`{"use_last_completed":true}`), http.StatusOK, &draft)
	tender := "/api/projects/" + project + "/packages/" + p.ID + "/tender"
	m.call(t, http.MethodPatch, tender, []byte(`{"document_ids":["`+plan.ID+`","`+fee.ID+`"]}`), http.StatusConflict, nil)
	m.call(t, http.MethodPatch, tender, []byte(`{"document_ids":["`+plan.ID+`"]}`), http.StatusOK, nil)
	var view store.ReportView
	m.getJSON(t, "/api/reports/"+r.ID, &view)
	draft = *view.Draft
	for _, section := range draft.Sections {
		for _, block := range section.Blocks {
			if block.ID != "rfp:project:information" {
				continue
			}
			var basis struct {
				DocumentIDs []string `json:"document_ids"`
			}
			if json.Unmarshal(block.Basis, &basis) != nil || len(basis.DocumentIDs) != 1 || basis.DocumentIDs[0] != plan.ID {
				t.Fatalf("default transmittal %s, want only %s", block.Basis, plan.ID)
			}
			return
		}
	}
	t.Fatal("no transmittal block")
}
