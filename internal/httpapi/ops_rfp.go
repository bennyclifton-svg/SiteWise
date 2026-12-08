package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"sitewise/internal/rfp"
	"sitewise/internal/store"
)

// Tailoring an RFP or RFT (docs/plans/2026-12-08-work-runs.md, section 7).
// The model sets an RFP's settings by the keys read rfp prints; every
// change it writes is drafted with its source, orange until the PM keeps
// it or edits it, refused over a setting the PM set, and refused whole when
// it takes the RFP past its page limit. Keeping is the PM's click. None of
// it calls Jev or the model: the store writes the settings as the screen's
// own write does, with the RFP's own rules.

func rfpOperations() []operation {
	drafted := `report (the RFP's or RFT's report id, from read rfp); keys (the settings keys, exactly as read rfp prints them) or all (true for every orange change)`
	clear := forward{Name: "reports.rfp_clear", Undo: true,
		About:  "Take SiteWise's tailored changes off an RFP or RFT, so those settings go back to SiteWise's standard. Only orange changes are taken off; a setting the PM set is never touched.",
		Fields: drafted,
		Route:  "POST /reports/{r}/settings/clear", Also: []string{"DELETE /reports/{r}/settings/{key}"},
		Send: draftedSend,
		Done: func(f map[string]any) string {
			return "Took off " + draftedWhat(f) + "; " + map[bool]string{true: "they are", false: "it is"}[draftedMany(f)] + " SiteWise's standard again."
		},
	}
	keep := forward{Name: "reports.rfp_keep", Click: true,
		About:  "Keep SiteWise's tailored changes on an RFP or RFT: the PM confirms them, and they stop being orange.",
		Fields: drafted,
		Route:  "POST /reports/{r}/settings/keep",
		Send:   draftedSend,
		Done: func(f map[string]any) string {
			return "Kept " + draftedWhat(f) + "."
		},
	}
	return []operation{{
		Name: "reports.rfp_set",
		About: "Tailor an RFP or RFT to this project by its settings: a stage, line, term, allowance, field or position, by the exact key read rfp prints. " +
			"Each change is recorded as SiteWise's draft with its source and shows orange until the PM keeps or edits it. " +
			"A setting the PM set is refused, and a change set that takes the RFP past its page limit is refused whole; SiteWise answers with the page count.",
		Fields:   `report (the report id from read rfp); changes (a list, each {key, value, source}: key exactly as read rfp prints it; value as read rfp shows that key's values: a state such as include, option, exclude or done for a stage, I, X or D for a line, I, O or X for a position, a count as text for an allowance, the words for a wording or field key, a list of {id (u and a few letters or digits, new for a new line), text, value I or X} for custom:<stage>; source in a few words, what you read and where, e.g. "Geotechnical report p.4: rock at 2.1 m")`,
		Figures:  map[string]string{"changes.value": "value"},
		RunDraft: true,
		Routes:   []string{"PUT /reports/{r}/settings/{key}", "POST /reports/{r}/settings"},
		Run:      runRFPSet,
	}, clear.operation(), keep.operation()}
}

// rfpReport finds an RFP or RFT among this project's reports.
func rfpReport(ctx context.Context, d Deps, who opActor, project, ref string) (store.Report, error) {
	if strings.TrimSpace(ref) == "" {
		return store.Report{}, refuse("report", "report is needed: the RFP's report id from read rfp.")
	}
	r, err := projectReport(ctx, d, who, project, ref)
	if err != nil {
		return r, err
	}
	if r.Kind != "rfp" && r.Kind != "rft" {
		return r, refuse("report", "%s is not an RFP or RFT.", r.Title)
	}
	return r, nil
}

func runRFPSet(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
	var in struct {
		Report  string `json:"report"`
		Changes []struct {
			Key    string          `json:"key"`
			Value  json.RawMessage `json:"value"`
			Source string          `json:"source"`
		} `json:"changes"`
	}
	if err := decodeFields(raw, &in); err != nil {
		return "", err
	}
	// Only the model's changes are drafted: the screen edits an RFP on the
	// screen, where its write is the PM's own.
	if c, ok := store.ChangeOf(ctx); !ok || c.Via == "screen" {
		return "", refuse("", "SiteWise tailors an RFP from chat or a work run; edit it on its screen.")
	}
	r, err := rfpReport(ctx, d, who, project, in.Report)
	if err != nil {
		return "", err
	}
	if len(in.Changes) == 0 || len(in.Changes) > store.MaxSettingChanges {
		return "", refuse("changes", "Send between 1 and %d changes.", store.MaxSettingChanges)
	}
	changes := make([]store.SettingChange, 0, len(in.Changes))
	for i, c := range in.Changes {
		key := strings.TrimSpace(c.Key)
		if !settingKeyPattern.MatchString(key) || rfp.MovedToTender(key) || rfp.DocumentListSetting(key) {
			return "", refuse("changes", "Change %d: %q is not a key read rfp prints.", i+1, c.Key)
		}
		if len(c.Value) == 0 || string(c.Value) == "null" {
			return "", refuse("changes", "Change %d (%s) needs a value. To take one of SiteWise's changes off, use reports.rfp_clear.", i+1, key)
		}
		if !rfp.ValidSource(strings.TrimSpace(c.Source)) {
			return "", refuse("changes", "Change %d (%s): say where it came from in a few words (at most %d characters): what you read and where.", i+1, key, rfp.MaxDraftSource)
		}
		value := settingValue(key, c.Value)
		if key != "custom:terms" && storedLen(value) > maxSettingStored {
			what := "This value"
			if strings.HasPrefix(key, "custom:") {
				what = "A stage's own lines"
			}
			return "", refuse("changes", "Change %d (%s): %s can hold about %d characters in all, and this is longer. Send fewer or shorter lines.", i+1, key, what, maxSettingStored)
		}
		changes = append(changes, store.SettingChange{Key: key, Value: value, Source: strings.TrimSpace(c.Source)})
	}
	// A work run names itself on each drafted mark (work_actor.go).
	w, err := d.Store.DraftRFPSettings(store.WithDraftRun(ctx, workRunOf(ctx)), who.OrgID, r.ID, who.UserID, changes)
	if err != nil {
		return "", rfpSetRefusal(err)
	}
	pages := ""
	if w.Fit != nil && w.Fit.Pages > 0 {
		pages = fmt.Sprintf(" It is now %d of %d pages.", w.Fit.Pages, w.Fit.Limit)
	}
	n := len(changes)
	what := "1 change"
	if n != 1 {
		what = fmt.Sprintf("%d changes", n)
	}
	return fmt.Sprintf("Tailored %s: %s, orange until the PM keeps or edits each.%s", r.Title, what, pages), nil
}

// maxSettingStored is the database's own cap on one setting's value as it
// stores it (report_settings, migrations 049 and 051: 2,000 bytes for every
// key but the long lists). The RFP's rules allow a stage's own lines up to
// 20,000, so a long list passed them and failed at the insert as "could not
// be made". Refused here, the model is told why in plain words.
const maxSettingStored = 2000

// storedLen is a JSON value's length as PostgreSQL prints jsonb: a space
// after each colon and comma, and no escaping of <, > or &.
func storedLen(raw json.RawMessage) int {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return len(raw)
	}
	var n func(v any) int
	n = func(v any) int {
		switch x := v.(type) {
		case map[string]any:
			total := 2
			for k, item := range x {
				total += n(k) + 2 + n(item) + 2
			}
			if len(x) > 0 {
				total -= 2
			}
			return total
		case []any:
			total := 2
			for _, item := range x {
				total += n(item) + 2
			}
			if len(x) > 0 {
				total -= 2
			}
			return total
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		return b.Len() - 1
	}
	return n(v)
}

// settingValue takes the model's number as the RFP stores it: an
// allowance's count is text, a weight is a whole number.
func settingValue(key string, raw json.RawMessage) json.RawMessage {
	switch {
	case strings.HasPrefix(key, "allowance:"):
		var n json.Number
		if json.Unmarshal(raw, &n) == nil {
			out, _ := json.Marshal(n.String())
			return out
		}
	case strings.HasPrefix(key, "weight:"):
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				out, _ := json.Marshal(n)
				return out
			}
		}
	}
	return raw
}

// rfpSetRefusal says in plain words why the store refused the change set,
// naming the setting where it can.
func rfpSetRefusal(err error) error {
	var taken store.RFPSettingTakenError
	var over store.RFPPageLimitError
	var bad store.SettingError
	switch {
	case errors.As(err, &taken):
		return refuse("changes", "%s was set by the PM, so it stays as they set it. Leave it out, or tell the PM what you would change and why.", taken.Key)
	case errors.As(err, &over):
		return refuse("changes", "Nothing was changed: this would make the RFP %d pages and its limit is %d. Never shorten text or drop scope to fit; leave out the changes that matter least, or tell the PM.", over.Pages, over.Limit)
	case errors.As(err, &bad):
		return refuse("changes", "%s does not take that value. Read rfp shows the values each key takes.", bad.Key)
	case errors.Is(err, store.ErrInvalidSetting):
		return refuse("changes", "A change is not allowed by this RFP's rules. Read rfp shows the keys and the values each takes.")
	case errors.Is(err, store.ErrInvalidReport):
		return refuse("report", "This RFP has no draft SiteWise can change: it is issued, or not yet drafted. Update it on its screen first.")
	}
	return err
}

// draftedSend checks the report and sends keys or all to the screen's own
// keep or clear route. The draft version is left out: the route then works
// on the current draft, which is safe because only drafted settings move.
func draftedSend(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	r, err := rfpReport(ctx, d, who, project, fieldText(f, "report"))
	if err != nil {
		return sent{}, err
	}
	body := map[string]any{}
	if all, _ := f["all"].(bool); all {
		body["all"] = true
	} else {
		keys, _ := f["keys"].([]any)
		if len(keys) == 0 {
			return sent{}, refuse("keys", "Name the keys, or send all true.")
		}
		body["keys"] = keys
	}
	return sent{Path: map[string]string{"r": r.ID}, Body: body}, nil
}

func draftedMany(f map[string]any) bool {
	keys, _ := f["keys"].([]any)
	all, _ := f["all"].(bool)
	return all || len(keys) != 1
}

func draftedWhat(f map[string]any) string {
	if all, _ := f["all"].(bool); all {
		return "every tailored change on the RFP"
	}
	keys, _ := f["keys"].([]any)
	if len(keys) == 1 {
		return fmt.Sprintf("the tailored change to %v", keys[0])
	}
	return fmt.Sprintf("%d tailored changes", len(keys))
}
