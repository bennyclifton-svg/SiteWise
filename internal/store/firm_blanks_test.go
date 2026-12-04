package store_test

import (
	"context"
	"testing"
	"time"

	"sitewise/internal/procurement"
	"sitewise/internal/store"
)

// A firm the PM named as an invitee is in the directory without an email
// until its proposal arrives. The proposal's own contact details fill the
// directory's blanks, so the awarded firm can be written to; a detail the
// directory holds is never replaced. The firm and its details are invented.
func TestProposalFillsAnInvitedFirmsBlanks(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	row, _ := procurement.DisciplinePackage("consultant.town_planner", "Town Planner")
	pkg, err := s.CreateDisciplinePackage(ctx, orgA, projectA, userA, row)
	if err != nil {
		t.Fatal(err)
	}
	firmID, err := s.CreateFirm(ctx, orgA, store.FirmFields{Name: "Catchment Works Pty Ltd", Phone: "02 9555 0100"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteFirm(ctx, orgA, projectA, pkg.ID, firmID, ""); err != nil {
		t.Fatal(err)
	}
	id, err := s.OpenSubmission(ctx, orgA, projectA, docA, pkg.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	readInto(t, s, id, pageText(
		[]string{"Catchment Works Pty Ltd"},
		[]string{"Email: tenders@catchmentworks.example"},
		[]string{"Phone: 02 9555 0199"},
		[]string{"1. FEE PROPOSAL"},
		[]string{"Total (excl. GST)", "$12,000"},
	), answers{})
	firms, err := s.ReadFirms(ctx, orgA, "catchment works")
	if err != nil || len(firms) != 1 || firms[0].ID != firmID {
		t.Fatalf("the directory holds %+v %v", firms, err)
	}
	if f := firms[0]; f.Email != "tenders@catchmentworks.example" || f.Phone != "02 9555 0100" {
		t.Fatalf("email %q (want the proposal's), phone %q (want the directory's)", f.Email, f.Phone)
	}
}

// A builder the PM names on a row has no ABN in the directory, and its
// tender is placed on its own cell. The one ABN the tender prints becomes
// the firm's, with its contact details, so its progress claims are
// recognised later; an ABN another firm holds is not taken. Invented firms.
func TestTenderOnAFirmsCellFillsItsABN(t *testing.T) {
	ctx := context.Background()
	s, _, _ := workStore(t)
	row, _ := procurement.DisciplinePackage("trade.main_works", "Main Works")
	pkg, err := s.CreateDisciplinePackage(ctx, orgA, projectA, userA, row)
	if err != nil {
		t.Fatal(err)
	}
	docs := byte(0)
	tender := func(name, abn string) store.Firm {
		t.Helper()
		docs++
		firmID, err := s.CreateFirm(ctx, orgA, store.FirmFields{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.InviteFirm(ctx, orgA, projectA, pkg.ID, firmID, ""); err != nil {
			t.Fatal(err)
		}
		id, err := s.OpenSubmissionFor(ctx, orgA, projectA, proposalDoc(t, s, docs, ""), pkg.ID, firmID, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		readInto(t, s, id, pageText(
			[]string{name},
			[]string{"ABN " + abn},
			[]string{"Phone: 02 9555 0142"},
			[]string{"1. TENDER"},
			[]string{"Total (excl. GST)", "$912,000"},
		), answers{})
		firms, err := s.ReadFirms(ctx, orgA, name)
		if err != nil || len(firms) != 1 || firms[0].ID != firmID {
			t.Fatalf("the directory holds %+v %v", firms, err)
		}
		return firms[0]
	}
	if f := tender("Ironbark Building Group Pty Ltd", "71 629 418 053"); f.ABN != "71629418053" || f.Phone != "02 9555 0142" {
		t.Fatalf("abn %q, phone %q: want the tender's own", f.ABN, f.Phone)
	}
	// The same ABN printed on another firm's tender stays the first firm's.
	if f := tender("Redgum Constructions Pty Ltd", "71 629 418 053"); f.ABN != "" {
		t.Fatalf("a second firm took an ABN another holds: %q", f.ABN)
	}
}
