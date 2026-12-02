package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"sitewise/internal/agent"
	"sitewise/internal/store"
)

// The press in words (owner, 2 December 2026). When the latest turn left
// exactly one press card waiting and the PM's whole message is a
// confirmation ("send it", "go ahead"), Go presses that card with the PM's
// session and no model call, through the same code as the card's button.
// "Cancel" dismisses it. Two cards waiting: Go asks which. A card older than
// the latest turn is never pressed by words. When the latest turn made a plan
// (chat_plan.go), "send it" presses the whole plan and "cancel" dismisses
// what of it still waits. A message with anything
// more than the confirmation goes to the model as usual. Only the PM's own
// message is read here: nothing in a document, an email or a tool result
// can be a confirmation.

var (
	pressPhrases = map[string]bool{"send it": true, "send": true, "send that": true, "issue it": true, "issue": true, "release it": true, "release": true,
		"respond": true, "lodge it": true, "lodge": true, "go ahead": true, "do it": true, "apply": true, "apply it": true, "confirm": true, "confirm it": true,
		"do all": true, "do them": true, "do them all": true, "do all of them": true, "do all of it": true}
	cancelPhrases = map[string]bool{"cancel": true, "cancel it": true, "cancel that": true, "don't send": true, "don't send it": true, "do not send": true,
		"do not send it": true, "dismiss": true, "dismiss it": true}
)

// confirmation reads the PM's whole message: "press" for a confirmation,
// "cancel" for a cancel, "" for anything else. A leading "yes", "ok" or
// "no" and a trailing "please" or "thanks" are allowed; a "no" never
// presses.
func confirmation(text string) string {
	s := strings.ToLower(strings.ReplaceAll(text, "’", "'"))
	s = strings.NewReplacer(",", " ", ".", " ", "!", " ", "?", " ").Replace(s)
	words := strings.Fields(s)
	no := false
	if len(words) > 0 {
		switch words[0] {
		case "yes", "yep", "ok", "okay":
			words = words[1:]
		case "no", "nope":
			words, no = words[1:], true
		}
	}
	if n := len(words); n > 0 && (words[n-1] == "please" || words[n-1] == "thanks") {
		words = words[:n-1]
	}
	said := strings.Join(words, " ")
	switch {
	case cancelPhrases[said]:
		return "cancel"
	case pressPhrases[said] && !no:
		return "press"
	}
	return ""
}

// pressByWords answers a confirmation, or reports false when the latest
// turn left no press card waiting, so the message goes to the model.
func pressByWords(ctx context.Context, r *http.Request, d Deps, who opActor, project string, earlier []store.ChatTurn, apply bool, emit func(agent.Event)) bool {
	if len(earlier) == 0 {
		return false
	}
	answer := func(text string) { emit(agent.Event{Type: "answer", Answer: &agent.Answer{Text: text}}) }
	// A plan card is pressed, or dismissed, whole (chat_plan.go).
	if plan := turnPlan(earlier[len(earlier)-1]); plan != nil && len(planWaiting(ctx, d, who, project, *plan)) > 0 {
		if !apply {
			dismissPlan(ctx, r, d, who, project, *plan, emit)
			answer("Dismissed. Nothing went.")
			return true
		}
		answer(runPlan(ctx, r, d, who, project, *plan, emit))
		return true
	}
	waiting := waitingPresses(ctx, d, who, project, earlier[len(earlier)-1])
	switch len(waiting) {
	case 0:
		return false
	case 1:
	default:
		names := make([]string, len(waiting))
		for i, c := range waiting {
			names[i] = c.Head
			if len(c.Lines) > 0 {
				names[i] += " (" + c.Lines[0] + ")"
			}
		}
		answer(fmt.Sprintf("%d cards are waiting: %s. Press the button on the one you mean.", len(waiting), strings.Join(names, "; ")))
		return true
	}
	c := waiting[0]
	done, bad := decidePrepared(ctx, r, d, who, project, c.Prepared, apply)
	if bad != nil {
		if p, err := d.Store.ChatPreparedOf(ctx, who.OrgID, project, who.UserID, c.Prepared); err == nil && p.State == "dismissed" {
			emit(agent.Event{Type: "dismissed", Text: c.Prepared})
		}
		answer(bad.Message)
		return true
	}
	if !apply {
		emit(agent.Event{Type: "dismissed", Text: c.Prepared})
		answer("Dismissed. Nothing went.")
		return true
	}
	emit(agent.Event{Type: "pressed", Text: c.Prepared})
	emit(agent.Event{Type: "change", Card: &done})
	return true
}

// waitingPresses are the press cards of one turn that still wait.
func waitingPresses(ctx context.Context, d Deps, who opActor, project string, t store.ChatTurn) []agent.Card {
	var stored struct {
		Events []agent.Event `json:"events"`
	}
	_ = json.Unmarshal(t.Answer, &stored)
	var out []agent.Card
	for _, e := range stored.Events {
		if e.Type != "prepared" || e.Card == nil || e.Card.Act == "" || e.Card.Prepared == "" {
			continue
		}
		if p, err := d.Store.ChatPreparedOf(ctx, who.OrgID, project, who.UserID, e.Card.Prepared); err == nil && p.State == "waiting" {
			out = append(out, *e.Card)
		}
	}
	return out
}

// decidePrepared applies or dismisses one prepared change with the PM's
// session. The card's button and the PM's "send it" both come here. A press
// is worked out again first; a card that no longer says what the records
// say is dismissed and nothing goes.
func decidePrepared(ctx context.Context, r *http.Request, d Deps, who opActor, project, id string, apply bool) (agent.Card, *opError) {
	state := "dismissed"
	if apply {
		state = "applied"
		why, err := pressChanged(withOpRequest(ctx, r), d, who, project, id)
		if err != nil {
			d.Log.Printf("chat: checking a press again failed: %v", err)
			return agent.Card{}, &opError{Message: "That didn't go through. Try again.", status: http.StatusInternalServerError}
		}
		if why != "" {
			if _, err := d.Store.TakeChatPrepared(ctx, who.OrgID, project, who.UserID, id, "dismissed"); err != nil && !errors.Is(err, store.ErrConflict) {
				d.Log.Printf("chat: dismissing a stale press failed: %v", err)
			}
			keepResult(ctx, d, who, id, nil, why)
			return agent.Card{}, &opError{Message: why, status: http.StatusConflict}
		}
	}
	p, err := d.Store.TakeChatPrepared(ctx, who.OrgID, project, who.UserID, id, state)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return agent.Card{}, &opError{Message: "That is not in this project.", status: http.StatusNotFound}
	case errors.Is(err, store.ErrConflict):
		return agent.Card{}, &opError{Message: "This was already " + p.State + ".", status: http.StatusConflict}
	case err != nil:
		return agent.Card{}, &opError{Message: "That didn't go through. Try again.", status: http.StatusInternalServerError}
	}
	if !apply {
		return agent.Card{}, nil
	}
	batch := opBatch{Area: p.Area, TurnID: p.TurnID, Via: "chat", Clicked: true}
	if err := json.Unmarshal(p.Ops, &batch.Calls); err != nil {
		return agent.Card{}, &opError{Message: "That didn't go through.", status: http.StatusInternalServerError}
	}
	// The operations read the current values now, not those of the turn
	// that prepared them.
	done, bad := applyOps(withOpRequest(ctx, r), d, who, project, batch)
	if bad != nil {
		if err := d.Store.ReopenChatPrepared(ctx, who.OrgID, id); err != nil {
			d.Log.Printf("chat: reopening a prepared change failed: %v", err)
		}
		keepResult(ctx, d, who, id, nil, bad.Message)
		return agent.Card{}, bad
	}
	if d.Broker != nil {
		d.Broker.Wake(who.OrgID)
	}
	card := agent.Card{Kind: "change", Area: p.Area, ChangeID: done.ChangeID, Undo: done.Undo.Kind}
	for _, res := range done.Results {
		card.Lines = append(card.Lines, res.Summary)
	}
	if op, ok := pressOf(batch.Calls); ok {
		card.Act, card.Head, card.Final = op.Press, pressHead(op.Press, true), op.NoUndo
	}
	keepResult(ctx, d, who, id, &card, "")
	return card, nil
}

// pressChanged says why a waiting press card no longer stands, or "".
// Anything that is not a waiting press is left to TakeChatPrepared.
func pressChanged(ctx context.Context, d Deps, who opActor, project, id string) (string, error) {
	p, err := d.Store.ChatPreparedOf(ctx, who.OrgID, project, who.UserID, id)
	if err != nil || p.State != "waiting" {
		return "", nil
	}
	var calls []opCall
	if err := json.Unmarshal(p.Ops, &calls); err != nil {
		return "", err
	}
	op, ok := pressOf(calls)
	if !ok {
		return "", nil
	}
	return pressStale(ctx, d, who, project, op, calls[0].Fields, p.Summary)
}

// pressOf is the press a batch is, when it is one (a press is alone in
// its batch).
func pressOf(calls []opCall) (operation, bool) {
	if len(calls) != 1 {
		return operation{}, false
	}
	op, ok := operationNamed(calls[0].Op)
	return op, ok && op.Press != ""
}
