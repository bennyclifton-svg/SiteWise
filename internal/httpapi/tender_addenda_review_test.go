package httpapi_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// The addenda review's rules: a closing set by addendum on a package
// released with none, and an addendum issued after a firm's tender.

// lodge puts a standing tender from firm on the package, lodged now.
func (f *tenderFixture) lodge(t *testing.T, firm string) string {
	t.Helper()
	sub := newUUID(t)
	if _, err := f.conn.Exec(context.Background(), `INSERT INTO submissions (org_id,id,project_id,package_id,firm_id,filename,status,received_on,lodged_at)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,'received',current_date,now())`, f.m.orgID, sub, f.project, f.pkg, firm, sub[:8]+".pdf"); err != nil {
		t.Fatal(err)
	}
	return sub
}

// Released with no closing, nothing is held: a tender in is open to the
// PM, and a closing set by addendum would hold it again. Refused then;
// allowed while no tender is in.
func TestAddendumClosingOnAnOpenTender(t *testing.T) {
	f := newTenderFixture(t, 2)
	if code, text := f.release(t, map[string]any{"closes_on": nil}); code != http.StatusAccepted {
		t.Fatalf("release = %d %s", code, text)
	}
	d := f.draft(t, map[string]any{"closes_on": "2099-12-20"}, http.StatusOK)
	if d.ClosesAt == nil {
		t.Fatalf("no tender in: the closing is allowed %+v", d)
	}
	f.m.call(t, http.MethodDelete, f.addenda()+"/"+d.ReportID, nil, http.StatusNoContent, nil)
	f.lodge(t, f.firms[0])
	resp := f.m.do(t, http.MethodPost, f.addenda(), []byte(`{"closes_on":"2099-12-20"}`))
	defer resp.Body.Close()
	text := make([]byte, 300)
	n, _ := resp.Body.Read(text)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(text[:n]), "A closing cannot be set once a tender is in") {
		t.Fatalf("closing with a tender in = %d %s", resp.StatusCode, text[:n])
	}
	if s := f.sheet(t); s.Tender.ClosesAt != nil || s.Tender.Held || s.AddendumDraft != nil {
		t.Fatalf("after the refusal %+v", s.Tender)
	}
	// An addendum with no closing still goes.
	a := f.draft(t, map[string]any{"answers": []map[string]string{{"question": "Q", "answer": "A"}}}, http.StatusOK)
	if code, text := f.issue(t, a.ReportID); code != http.StatusAccepted {
		t.Fatalf("issue = %d %s", code, text)
	}
}

// An addendum issued after a firm's tender came reads "after_tender"
// before closing, and "to check" once the package closes: it counts in
// Attention rule 5 and the PM can tick it (provisional, for the owner to confirm).
func TestAddendumAfterTenderAtClosing(t *testing.T) {
	ctx := context.Background()
	f := releasedTender(t, 2)
	issue := func(q string) string {
		d := f.draft(t, map[string]any{"answers": []map[string]string{{"question": q, "answer": "A"}}}, http.StatusOK)
		if code, text := f.issue(t, d.ReportID); code != http.StatusAccepted {
			t.Fatalf("issue = %d %s", code, text)
		}
		return d.ReportID
	}
	issue("Q1")
	sub := f.lodge(t, f.firms[0])
	second := issue("Q2")
	states := func() (string, int) {
		s := f.sheet(t)
		var parts []string
		for _, x := range s.Tenderers {
			if x.FirmID == f.firms[0] {
				for _, a := range x.Addenda {
					parts = append(parts, a.State)
				}
			}
		}
		return strings.Join(parts, " "), s.Tender.AddendaToCheck
	}
	if got, n := states(); got != "to_check after_tender" || n != 1 {
		t.Fatalf("before closing %q %d", got, n)
	}
	if _, err := f.conn.Exec(ctx, `UPDATE package_tenders SET closes_at=now() - interval '1 minute' WHERE org_id=$1::uuid AND package_id=$2::uuid`, f.m.orgID, f.pkg); err != nil {
		t.Fatal(err)
	}
	if got, n := states(); got != "to_check to_check" || n != 1 {
		t.Fatalf("after closing %q %d", got, n)
	}
	var board struct {
		Packages map[string][]struct {
			SubmissionID   string `json:"submission_id"`
			AddendaToCheck []int  `json:"addenda_to_check"`
		} `json:"packages"`
	}
	f.m.getJSON(t, "/api/projects/"+f.project+"/procurement/board", &board)
	cell := ""
	for _, c := range board.Packages[f.pkg] {
		if c.SubmissionID == sub {
			cell = fmtInts(c.AddendaToCheck)
		}
	}
	if cell != "1,2" {
		t.Fatalf("board cell %q", cell)
	}
	f.m.call(t, http.MethodPut, "/api/projects/"+f.project+"/submissions/"+sub+"/acknowledgements", []byte(`{"addendum":"`+second+`","acknowledged":true}`), http.StatusOK, nil)
	if got, _ := states(); got != "to_check acknowledged" {
		t.Fatalf("after the tick %q", got)
	}
}

// fmtInts is "1,2".
func fmtInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}
