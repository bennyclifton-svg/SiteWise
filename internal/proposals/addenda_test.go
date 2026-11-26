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
	}
	for _, c := range cases {
		if got := CitedAddenda(c.text); !reflect.DeepEqual(got, c.want) {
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
