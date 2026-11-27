package proposals

import (
	"reflect"
	"testing"
)

func TestCitedAddenda(t *testing.T) {
	cases := []struct {
		text string
		want []int
	}{
		{"We acknowledge receipt of Addendum 2.", []int{2}},
		{"Our price includes Addenda 1 and 2.", []int{1, 2}},
		{"Add. No. 3 has been allowed for.", []int{3}},
		{"Addendum No.2 received", []int{2}},
		{"Addendum No 4", []int{4}},
		{"Addenda 1-3 are included", []int{1, 2, 3}},
		{"Addenda 1–3 are included", []int{1, 2, 3}},
		{"Addenda Nos. 1 to 3", []int{1, 2, 3}},
		{"Addenda 1, 2 & 4", []int{1, 2, 4}},
		{"ADDENDUM 01 and ADDENDUM 02", []int{1, 2}},
		{"Addendum #5", []int{5}},
		{"addendums 1 and 3 acknowledged", []int{1, 3}},
		{"Addendum 1 ... later Addendum 3", []int{1, 3}},
		{"Addenda 2 through 4", []int{2, 3, 4}},
		{"Addenda:\n1, 2", []int{1, 2}},
		// Only the plural or "Nos" takes a list; a date or a quantity ends it.
		{"Addendum 2 – 3 December 2026", []int{2}},
		{"Addendum 1 - 12 November", []int{1}},
		{"Addendum 1 and 2 storey", []int{1}},
		{"Addenda 1 - 12 November", []int{1}},
		{"Addenda 1 and 2 storey units", []int{1}},
		{"Addenda 1 and 2 are included in our price.", []int{1, 2}},
		{"Addendum Nos 1 and 2", []int{1, 2}},
		{"Addendum 3 December", nil},
		// "Add." only with "No." after it.
		{"Add. Nos. 1 & 2 received", []int{1, 2}},
		{"Add. 2 coats of paint", nil},
		{"we will add.\n1. Scaffold", nil},
		// A sentence that says they were not received names none.
		{"Addenda 1 and 2 not received.", nil},
		{"We have not received Addendum 3.", nil},
		{"There were no addenda; Addendum 1 is not known to us.", nil},
		{"We did not receive Addendum 2. We acknowledge Addendum 1.", []int{1}},
		{"Addenda: nil", nil},
		{"Addendum No. 2 received. Addendum 3 not received.", []int{2}},
	}
	for _, c := range cases {
		want := c.want
		if want == nil {
			want = []int{}
		}
		if got := CitedAddenda(c.text); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", c.text, got, c.want)
		}
	}
}

func TestCitedAddendaIgnoresUnnumberedProse(t *testing.T) {
	for _, text := range []string{
		"This tender includes the addendum issued last week.",
		"See the addenda attached.",
		"Addendum A to the subcontract.",
		"Addendum to clause 5 of the general conditions.",
		"Addendum 12/03/2026",
		"Addendum 2026 schedule of rates",
		"Addendum 3.5 hours of labour",
		"We added 3 lines; addition 4 is optional.",
		"Additional items 2 and 3.",
		"Addendum 0",
		"",
	} {
		if got := CitedAddenda(text); len(got) != 0 {
			t.Errorf("%q: got %v, want none", text, got)
		}
	}
}

func TestCitedAddendaRangeIsBounded(t *testing.T) {
	if got := CitedAddenda("Addenda 1-99"); len(got) != 2 {
		t.Errorf("a range over 20 counts its ends only: got %v", got)
	}
}
