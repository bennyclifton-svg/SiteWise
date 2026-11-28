package store_test

import (
	"context"
	"testing"

	"sitewise/internal/store"
)

// F57 (testing/synthetic/FINDINGS.md): a tender citing "Site plan A-101
// Rev B" took that drawing's identity, filing stopped on
// documents_identity_uq, and the tender stayed pending, never read. No
// filing stops on a taken identity, and a tender never takes a drawing's
// number.
func TestFilingNeverStopsOnATakenIdentity(t *testing.T) {
	ctx := context.Background()
	st := openHealthStore(t)
	pool := rawPool(t)
	for _, id := range []string{orgA, orgB} {
		if err := st.DeleteOrg(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, id := range []string{orgA, orgB} {
			_ = st.DeleteOrg(ctx, id)
		}
	})
	if err := seedTenants(ctx, st); err != nil {
		t.Fatal(err)
	}
	identity := func(number, revision string) []store.DecisionWrite {
		return []store.DecisionWrite{
			{Field: "kind", Value: "drawing", Band: "green", DecidedBy: "rule", QuestionVersion: "test"},
			{Field: "number", Value: number, Band: "green", DecidedBy: "rule", QuestionVersion: "test"},
			{Field: "revision", Value: revision, Band: "green", DecidedBy: "rule", QuestionVersion: "test"},
		}
	}
	upload := func(b byte, name string) string {
		t.Helper()
		up, err := st.CommitIntake(ctx, orgA, store.CommitIntake{ProjectID: projectA, SHA256: bytes32(b), ByteSize: 100, MediaType: "application/pdf", Filename: name})
		if err != nil {
			t.Fatal(err)
		}
		return up.DocumentID
	}
	file := func(doc string, writes []store.DecisionWrite, prior ...string) store.FilingOutcome {
		t.Helper()
		in := store.CommitFiling{Decisions: writes}
		if len(prior) > 0 {
			in.PriorID = prior[0]
		}
		out, err := st.CommitFiling(ctx, orgA, doc, in)
		if err != nil {
			t.Fatalf("filing stopped: %v", err)
		}
		return out
	}
	held := func(doc string) (status, number, band string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT d.status, COALESCE(d.document_number,''), COALESCE((SELECT band FROM decisions k WHERE k.org_id=d.org_id AND k.document_id=d.id AND k.field='number'),'')
FROM documents d WHERE d.org_id=$1::uuid AND d.id=$2::uuid`, orgA, doc).Scan(&status, &number, &band); err != nil {
			t.Fatal(err)
		}
		return
	}
	submission := func(doc string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO submissions (org_id,id,project_id,document_id,filename,status,received_on) VALUES ($1::uuid,gen_random_uuid(),$2::uuid,$3::uuid,'tender.pdf','reading',current_date)`, orgA, projectA, doc); err != nil {
			t.Fatal(err)
		}
	}

	drawing := upload(71, "A-101 Site plan.pdf")
	if out := file(drawing, identity("A-101", "B")); out.Number != "A-101" || out.Revision != "B" {
		t.Fatalf("drawing %+v", out)
	}
	// Any document that reads the same identity files without it, to check.
	copyDoc := upload(72, "A-101 Site plan copy.pdf")
	file(copyDoc, identity("A-101", "B"))
	if status, number, band := held(copyDoc); status != "filed" || number != "" || band != "amber" {
		t.Fatalf("a copy with a taken identity: %s %q %s", status, number, band)
	}
	// A tender that cites the drawing: same identity, or a revision not yet
	// filed, it never takes the drawing's number or supersedes it.
	for i, rev := range []string{"B", "C"} {
		tender := upload(byte(73+i), "Marlow tender.pdf")
		submission(tender)
		out := file(tender, append(identity("A-101", rev), store.DecisionWrite{Field: "supersedes", Value: drawing, Band: "green", DecidedBy: "rule", QuestionVersion: "test"}), drawing)
		if status, number, band := held(tender); status != "filed" || number != "" || band != "amber" || out.SupersedesID != "" {
			t.Fatalf("tender citing Rev %s: %s %q %s supersedes %q", rev, status, number, band, out.SupersedesID)
		}
	}
	// A tender filed first gives a drawing its number back when the
	// drawing arrives.
	early := upload(75, "Okoro tender.pdf")
	submission(early)
	file(early, identity("S-201", "A"))
	if _, number, _ := held(early); number != "S-201" {
		t.Fatalf("a tender alone keeps its number, got %q", number)
	}
	real := upload(76, "S-201 Footings.pdf")
	file(real, identity("S-201", "A"))
	if _, number, _ := held(real); number != "S-201" {
		t.Fatalf("the drawing did not get its number: %q", number)
	}
	if _, number, band := held(early); number != "" || band != "amber" {
		t.Fatalf("the tender kept the drawing's number: %q %s", number, band)
	}
}
