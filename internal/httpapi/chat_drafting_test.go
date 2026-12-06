package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
)

// Drafting with the model (docs/decisions.md, 2026-12-06-drafting-with-the-
// model): asked for a draft, chat fills an item's words and its figures,
// each named with its source and shown as to check until the PM edits or
// confirms it. A drafting apply runs at once with Undo, even after a read
// of a document; a draft nobody asked for is refused, and a result is
// proposed only on a claim received.

// itemDetails is a register row's details by its title.
func itemDetails(t *testing.T, m *member, project, title string) map[string]any {
	t.Helper()
	var reg struct {
		Items []struct {
			Title   string         `json:"title"`
			Details map[string]any `json:"details"`
		} `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/delivery", &reg)
	for _, it := range reg.Items {
		if it.Title == title {
			return it.Details
		}
	}
	t.Fatalf("no register row %q", title)
	return nil
}

func draftedOf(d map[string]any) map[string]any {
	m, _ := d["drafted"].(map[string]any)
	return m
}

func TestChatDraftsAnItemWithItsFigures(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Storm", "direction": "out", "owner_text": "Principal"}))

	fill := op("delivery.edit", map[string]any{"item": "EOT-1", "cause": "Rain stopped the slab pour under cl 34.3.",
		"delay_from": "2026-11-03", "delay_to": "2026-11-14", "days_claimed": 12,
		"drafted": map[string]any{"cause": "standard form, not checked against your contract", "delay_from": "site diary, 3 November",
			"delay_to": "site diary, 14 November", "days_claimed": "Agent's estimate"}})

	// Not asked for a draft: the marks and the figures nobody gave are refused.
	play = byRound(applyCall("delivery", true, fill))
	if events := m.chat(t, project, "", "the storm held us up"); hasCard(events, "change") || hasCard(events, "prepared") {
		t.Fatalf("a draft nobody asked for was applied: %s", eventKinds(events))
	}
	if draftedOf(itemDetails(t, m, project, "Storm")) != nil {
		t.Fatal("marks were laid without an ask")
	}

	// Asked, after reading a document: applied at once with Undo, every
	// figure marked with its source.
	play = byRound(toolTurn("passages", map[string]any{"document": doc, "pages": "1"}), applyCall("delivery", true, fill))
	card := cardOf(t, m.chat(t, project, "", "Draft EOT-1: the storm from 3 to 14 November"), "change")
	d := itemDetails(t, m, project, "Storm")
	marks := draftedOf(d)
	if d["delay_from"] != "2026-11-03" || d["days_claimed"] != float64(12) || len(marks) != 4 || marks["days_claimed"] != "Agent's estimate" {
		t.Fatalf("drafted details %+v", d)
	}

	// Undo takes the whole draft back in one step.
	m.undo(t, project, card.Card.ChangeID, http.StatusOK)
	if d := itemDetails(t, m, project, "Storm"); d["delay_from"] != nil || draftedOf(d) != nil {
		t.Fatalf("after undo %+v", d)
	}

	// A figure of the model's own, not named in drafted, is refused even in
	// a draft; so is a result.
	play = byRound(applyCall("delivery", true, op("delivery.edit", map[string]any{"item": "EOT-1", "days_claimed": 9})))
	if events := m.chat(t, project, "", "Draft EOT-1 please"); hasCard(events, "change") {
		t.Fatalf("an unnamed figure was applied in a draft: %s", eventKinds(events))
	}
	play = byRound(applyCall("delivery", true, op("delivery.edit", map[string]any{"item": "EOT-1", "days_granted": 9, "drafted": map[string]any{"days_granted": "Agent's estimate"}})))
	if events := m.chat(t, project, "", "Draft EOT-1 please"); hasCard(events, "change") {
		t.Fatalf("a drafted result was applied: %s", eventKinds(events))
	}

	// The PM's edit of one field clears its mark; Confirm clears the rest.
	play = byRound(applyCall("delivery", true, fill))
	cardOf(t, m.chat(t, project, "", "Draft EOT-1: the storm"), "change")
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "EOT-1", "days_claimed": 10}))
	if marks := draftedOf(itemDetails(t, m, project, "Storm")); len(marks) != 3 || marks["days_claimed"] != nil {
		t.Fatalf("after the PM's edit the marks are %+v", marks)
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "EOT-1", "confirm_drafted": []any{"cause"}}))
	if marks := draftedOf(itemDetails(t, m, project, "Storm")); len(marks) != 2 || marks["cause"] != nil {
		t.Fatalf("after confirming the cause the marks are %+v", marks)
	}
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "EOT-1", "confirm_drafted": true}))
	if d := itemDetails(t, m, project, "Storm"); draftedOf(d) != nil || d["delay_to"] != "2026-11-14" {
		t.Fatalf("after Confirm all %+v", d)
	}

	// Only chat lays a mark: the screen's own edit cannot.
	m.ops(t, project, "delivery", http.StatusUnprocessableEntity,
		op("delivery.edit", map[string]any{"item": "EOT-1", "days_claimed": 11, "drafted": map[string]any{"days_claimed": "me"}}))
}

// A reply drafted on a claim received may propose the result, unrecorded;
// on one the host raised, the other party's result is never filled.
func TestChatDraftProposesAResultOnlyOnAClaimReceived(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Theirs", "raised_by": "Builder", "days_claimed": 10}),
		op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Ours", "direction": "out", "owner_text": "Principal"}))
	respond := func(item string) map[string]string {
		t.Helper()
		play = byRound(toolTurn("view", map[string]any{"do": "open", "dialog": "respond", "final": true, "fields": map[string]string{
			"item": item, "body": "We grant six days.", "outcome": "granted_in_part", "days_granted": "6", "reasons": "Two days were weekends.", "sources": "programme rev C"}}))
		for _, e := range m.chat(t, project, "", "Draft a reply to "+item+" and recommend the result") {
			if e.Type == "view" && e.View != nil && e.View.Dialog == "respond" {
				return e.View.Fields
			}
		}
		t.Fatalf("no respond view for %s", item)
		return nil
	}
	got := respond("EOT-1")
	if got["outcome"] != "granted_in_part" || got["days_granted"] != "6" || got["result_drafted"] != "programme rev C" || got["drafted"] != "programme rev C" {
		t.Fatalf("the received claim's proposal %+v", got)
	}
	got = respond("EOT-2")
	if got["outcome"] != "" || got["days_granted"] != "" || got["body"] != "We grant six days." {
		t.Fatalf("the raised claim was given their result %+v", got)
	}
	if strings.Contains(strings.ToLower(got["result_drafted"]), "programme") {
		t.Fatal("a result source on a raised claim")
	}
}
