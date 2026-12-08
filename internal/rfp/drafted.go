package rfp

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Drafted RFP settings (work runs plan, section 7; owner decision 2 of 8
// December 2026). A setting the model wrote, from chat or in a work run,
// carries its source in the setting's basis and shows orange until the PM
// keeps it or edits it, as a drafted figure on a register item does
// (docs/decisions.md 2026-12-06-drafting-with-the-model).
//
// The basis holds one of:
//
//	{"drafted":   {"source": "...", "run": "...", "doubt": "..."}}
//	{"confirmed": {"source": "...", "run": "...", "by": "<user id>"}}
//
// A setting with neither is the PM's own. "confirmed" keeps where the
// model's change came from once the PM kept it or edited over it, which is
// what makes the RFP tailored.

// MaxDraftSource bounds a drafted setting's source and a second reader's
// doubt: a few words saying where the change came from.
const MaxDraftSource = 200

// DraftMark is a drafted setting's mark: where it came from, the work run
// that wrote it ("" from chat), and the second reader's doubt, if any.
type DraftMark struct {
	Source string `json:"source"`
	Run    string `json:"run,omitempty"`
	Doubt  string `json:"doubt,omitempty"`
}

// confirmedMark is a drafted setting the PM kept or edited.
type confirmedMark struct {
	Source string `json:"source,omitempty"`
	Run    string `json:"run,omitempty"`
	By     string `json:"by"`
}

type settingBasis struct {
	Drafted   *DraftMark     `json:"drafted,omitempty"`
	Confirmed *confirmedMark `json:"confirmed,omitempty"`
}

func (s Setting) basis() settingBasis {
	var b settingBasis
	if len(s.Basis) > 0 {
		_ = json.Unmarshal(s.Basis, &b)
	}
	return b
}

// Drafted is the setting's mark while it is still the model's draft.
func (s Setting) Drafted() (DraftMark, bool) {
	b := s.basis()
	if b.Drafted == nil {
		return DraftMark{}, false
	}
	return *b.Drafted, true
}

// Tailored reports whether the model wrote this setting: drafted, or kept
// or edited since by the PM.
func (s Setting) Tailored() bool {
	b := s.basis()
	return b.Drafted != nil || b.Confirmed != nil
}

// DraftedBasis is the basis of a setting the model writes.
func DraftedBasis(m DraftMark) json.RawMessage {
	raw, _ := json.Marshal(settingBasis{Drafted: &m})
	return raw
}

// ConfirmedBasis is the basis a PM's keep or edit leaves on a setting the
// model wrote: its source stays, the PM is the one who vouches for it. A
// setting the model never wrote keeps the empty basis.
func ConfirmedBasis(prev Setting, by string) json.RawMessage {
	b := prev.basis()
	switch {
	case b.Drafted != nil:
		raw, _ := json.Marshal(settingBasis{Confirmed: &confirmedMark{Source: b.Drafted.Source, Run: b.Drafted.Run, By: by}})
		return raw
	case b.Confirmed != nil:
		raw, _ := json.Marshal(settingBasis{Confirmed: &confirmedMark{Source: b.Confirmed.Source, Run: b.Confirmed.Run, By: by}})
		return raw
	}
	return json.RawMessage(`{}`)
}

// WithDoubt is a drafted basis with the second reader's doubt beside it. A
// setting that is not drafted is returned as it is.
func WithDoubt(prev Setting, doubt string) (json.RawMessage, bool) {
	b := prev.basis()
	if b.Drafted == nil {
		return prev.Basis, false
	}
	b.Drafted.Doubt = doubt
	raw, _ := json.Marshal(settingBasis{Drafted: b.Drafted})
	return raw, true
}

// DraftMarks lists the settings still drafted, by key.
func (s Settings) DraftMarks() map[string]DraftMark {
	out := map[string]DraftMark{}
	for key, setting := range s {
		if m, ok := setting.Drafted(); ok {
			out[key] = m
		}
	}
	return out
}

// Tailoring says whether any setting was written by the model, and how many
// are still drafted.
func (s Settings) Tailoring() (tailored bool, drafted int) {
	for _, setting := range s {
		if setting.Tailored() {
			tailored = true
		}
		if _, ok := setting.Drafted(); ok {
			drafted++
		}
	}
	return tailored, drafted
}

// ValidSource checks a drafted change's source or a doubt: a few printable
// words on one line.
func ValidSource(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= MaxDraftSource && printable(s) && !strings.Contains(s, "\n")
}
