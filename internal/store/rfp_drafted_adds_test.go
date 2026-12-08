package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"sitewise/internal/delivery"
	"sitewise/internal/store"
)

// "Add to RFP" on a consent condition appends one line to a stage's list.
// The PM vouches for that line only: when the model drafted the stage's
// lines, the list stays drafted (orange, with its source) and is not
// turned into the PM's confirmed setting by the one click.
func TestAddingAConditionLineKeepsADraftedStageDrafted(t *testing.T) {
	ctx := context.Background()
	s, b, part := workStore(t)
	r, _ := rfpProject(t, s, b, part)
	read, err := s.ReadRFP(ctx, orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The model drafts a line on every stage, so whichever stage the
	// condition goes to holds drafted lines.
	var changes []store.SettingChange
	for i, st := range read.Resolved.Stages {
		lines, _ := json.Marshal([]map[string]string{{"id": fmt.Sprintf("uc%012x", i+1), "text": "Attend the arborist's site inspection", "value": "I"}})
		changes = append(changes, store.SettingChange{Key: "custom:" + st.Key, Value: lines, Source: "Arborist report p.3"})
	}
	if len(changes) == 0 {
		t.Fatal("the RFP has no stages")
	}
	if _, err := s.DraftRFPSettings(ctx, orgA, r.ID, userA, changes); err != nil {
		t.Fatal(err)
	}
	it, err := s.CreateDelivery(ctx, orgA, projectA, userA, store.DeliveryInput{Content: delivery.Content{Kind: "condition", Title: "Condition 12 · Tree protection", PackageID: r.PackageID,
		Details: json.RawMessage(`{"consent_ref":"DA/2025/0733","number":"12","heading":"Tree protection","text":"Tree protection installed.","stage":"before_work"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	line, err := s.AddConditionScopeLine(ctx, orgA, projectA, userA, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	read, err = s.ReadRFP(ctx, orgA, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	set := read.Settings["custom:"+line.Stage]
	var lines []map[string]string
	_ = json.Unmarshal(set.Value, &lines)
	if len(lines) != 2 || lines[1]["id"] != line.LineID {
		t.Fatalf("the condition's line was not added after the drafted one: %s", set.Value)
	}
	if m, ok := set.Drafted(); !ok || m.Source != "Arborist report p.3" {
		t.Fatalf("one click confirmed the model's lines: basis %s", set.Basis)
	}
	if read.Drafted != len(changes) {
		t.Fatalf("%d settings still to check, want %d", read.Drafted, len(changes))
	}
}
