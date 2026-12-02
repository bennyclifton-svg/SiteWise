package httpapi

import "testing"

// Only a whole message that is a confirmation presses; anything more goes
// to the model.
func TestConfirmationWords(t *testing.T) {
	for text, want := range map[string]string{
		"send it": "press", "Yes, send it.": "press", "go ahead": "press", "OK do it please": "press", "Release it!": "press", "confirm": "press",
		"cancel": "cancel", "Don’t send it": "cancel", "no, don't send": "cancel", "dismiss": "cancel",
		"no send it": "", "yes": "", "send it to Axis": "", "send it and remind me": "", "what would it send?": "", "": "",
	} {
		if got := confirmation(text); got != want {
			t.Errorf("confirmation(%q) = %q, want %q", text, got, want)
		}
	}
}
