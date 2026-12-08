package httpapi

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"sitewise/internal/chatpick"
)

// notPlaces are read areas held out of Jev's pick, each with why. Adding a
// place changes Jev's request (chatpick.Version) and voids its fitted
// cut-off, so it waits for a measured run rather than riding in with a
// feature.
var notPlaces = map[string]string{
	"comments": "comments on documents (5 December 2026): read when a document is named or open; a place for it needs a new chatpick version and a re-fitted cut-off",
	"rfp":      "an RFP's settings (8 December 2026): read when the PM or a work run tailors one; a place for it needs a new chatpick version and a re-fitted cut-off",
}

// Every read area is a place Jev can pick, or is held out by name with a
// reason, and every place is a read area or one of the three stores, so a
// new area cannot be left out of the pick by accident.
func TestPlacesAreTheReadAreas(t *testing.T) {
	places := map[string]bool{}
	for _, p := range chatpick.Places {
		if places[p.ID] {
			t.Errorf("place %q is listed twice", p.ID)
		}
		places[p.ID] = true
	}
	for _, a := range readAreas {
		if why := notPlaces[a]; why != "" {
			if places[a] {
				t.Errorf("read area %q is a place and is also held out of the pick", a)
			}
			continue
		}
		if !places[a] {
			t.Errorf("read area %q is not a place the pick can choose", a)
		}
		delete(places, a)
	}
	for _, store := range []string{chatpick.Documents, chatpick.Passages, chatpick.Messages} {
		if !places[store] {
			t.Errorf("store %q is not a place", store)
		}
		delete(places, store)
	}
	for id := range places {
		t.Errorf("place %q is neither a read area nor a store", id)
	}
}

// Every picked place becomes a call of a read tool, never a write.
func TestPrefetchPlacesAreReads(t *testing.T) {
	var all []string
	for _, p := range chatpick.Places {
		all = append(all, p.ID)
	}
	box := &chatBox{}
	reads := prefetchPlaces(all, "What does the geotechnical report say about rock?")
	if len(reads) != len(all) {
		t.Fatalf("%d reads for %d places", len(reads), len(all))
	}
	for _, r := range reads {
		if box.Writes(r.Call.Name) {
			t.Errorf("place %s is read with %s, which writes", r.Area, r.Call.Name)
		}
		var in map[string]string
		if err := json.Unmarshal(r.Call.Input, &in); err != nil {
			t.Fatal(err)
		}
		switch r.Area {
		case chatpick.Documents:
			if r.Call.Name != "documents" || in["about"] != "geotechnical, report, rock" {
				t.Errorf("documents: %s %v", r.Call.Name, in)
			}
		case chatpick.Passages:
			if r.Call.Name != "passages" || in["words"] != "geotechnical, report, rock" {
				t.Errorf("passages: %s %v", r.Call.Name, in)
			}
		case chatpick.Messages:
			if r.Call.Name != "messages" || len(in) != 0 {
				t.Errorf("messages: %s %v", r.Call.Name, in)
			}
		default:
			if r.Call.Name != "read" || in["area"] != r.Area {
				t.Errorf("%s: %s %v", r.Area, r.Call.Name, in)
			}
		}
	}
	// With no word to search for, the two searches are left to the model.
	if got := prefetchPlaces([]string{chatpick.Documents, chatpick.Passages, "program"}, "What is it?"); len(got) != 1 || got[0].Area != "program" {
		t.Fatalf("a question with no subject searched anyway: %+v", got)
	}
}

// A request put as a question is a request; a question that opens the same
// way is still a question.
func TestIsRequest(t *testing.T) {
	for text, want := range map[string]bool{
		"Can you add a joinery line to Fitout for $45,000?": true,
		"Could you please set the budget to $1?":            true,
		"Would you rename the Planning stage?":              true,
		"Please open the award dialog":                      true,
		"Can you tell me the budget?":                       false,
		"Can you show me what is overdue?":                  false,
		"Can we afford the stone?":                          false,
		"What can you add?":                                 false,
		"Add a line":                                        false, // not a question at all; isQuestion already stops it
		"can you":                                           false,
		"":                                                  false,
	} {
		if got := isRequest(text); got != want {
			t.Errorf("%q: got %t, want %t", text, got, want)
		}
	}
}

func TestSubjectWords(t *testing.T) {
	for text, want := range map[string]string{
		"Are trees involved in this project?":              "trees",
		"What does the spec say about fire door hardware?": "spec, fire, door, hardware",
		"Is there anything about stormwater detention?":    "stormwater, detention",
		"What is it?": "",
		"Who's the arborist and what did the arborist's report find": "arborist, report",
	} {
		if got := subjectWords(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// Only chat_pick.go, among the chat files, reaches Jev, and the server
// names the orgs it runs for: AGENTS.md rule 1's one call per turn.
func TestOnlyThePickReachesJevFromChat(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		// A work run's one Jev call is its pick in work_pick.go (plan
		// 2026-12-08-work-runs, section 3); no other work file reaches Jev.
		chat, work := strings.HasPrefix(name, "chat"), strings.HasPrefix(name, "work_")
		if (!chat && !work) || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "chat_pick.go" || name == "work_pick.go" {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"sitewise/internal/jev"`) {
			t.Errorf("%s imports the Jev client; a chat turn's one Jev call is the pick in chat_pick.go", name)
		}
	}
}
