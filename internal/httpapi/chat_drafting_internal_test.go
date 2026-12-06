package httpapi

import "testing"

// Go, not the model, decides whether the PM asked for a draft.
func TestDraftAsked(t *testing.T) {
	for _, s := range []string{
		"Draft EOT-2: the storm on 3 November",
		"Draft my reply to \"Re: footing\": say we agree",
		"please write it up from the diary",
		"write the letter to council about the hoarding",
		"fill in the claim from the programme",
		"complete the EOT claim",
		"redraft it shorter",
	} {
		if !draftAsked(s) {
			t.Errorf("%q should ask for a draft", s)
		}
	}
	for _, s := range []string{
		"the storm held us up",
		"what does the contract say about extensions?",
		"send it",
		"fill the cost plan",
		"write",
	} {
		if draftAsked(s) {
			t.Errorf("%q should not ask for a draft", s)
		}
	}
}
