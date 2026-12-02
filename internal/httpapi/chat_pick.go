package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"sitewise/internal/chatpick"
	"sitewise/internal/jev"
	"sitewise/internal/store"
)

// The one Jev call a chat turn may make (AGENTS.md rule 1, owner decision
// 29 November 2026; docs/plans/2026-11-29-chat-jev-picker.md). It runs
// before the model is asked, sees the PM's message, the screen's name and
// the question before, and nothing from a document or a message. It picks
// the places Go reads ahead. Its pick is never shown, is never a record and
// changes nothing. TestChatPick* hold each of those.

// chatPickWait is the longest a turn waits for the pick, queueing included.
// Past it the turn goes on with the keyword list, so a slow or stopped Jev
// costs half a second once and never an answer (the chat_pick budget row).
const chatPickWait = 500 * time.Millisecond

// maxPickQuestion bounds the PM's words sent to Jev. A longer message is a
// paste or a list of commands, and "accuracy falls as the state grows"
// (https://docs.typesafe.ai/model-jaggedness/jev-1.13).
const maxPickQuestion = 600

// chatAsker is the Jev client as the picker uses it.
type chatAsker interface {
	Ask(context.Context, jev.Call) (jev.Result, error)
}

// ChatPick switches the picker on. Nil, or thresholds with no cut-off,
// leaves chat on its keyword list.
type ChatPick struct {
	Ask        chatAsker
	Thresholds chatpick.Thresholds
	// Orgs are the organisations it runs for; nil is every org. The key
	// it was fitted on is draft, so the server names the orgs
	// (SITEWISE_CHAT_PICK_ORGS) until the owner has read the key.
	Orgs map[string]bool
	// Wait replaces chatPickWait; tests shorten it.
	Wait time.Duration
}

// picked is how one turn's read-ahead was chosen, for the turn's record and
// its log line. It holds place ids and a time, never the PM's words.
type picked struct {
	// How is "jev" (Jev's pick was used), "keywords" (the keyword list was
	// used because Jev picked nothing, failed or is off), "fill" (a request
	// to fill a table read that table, by rule) or "" (nothing was read
	// ahead: a command, or a question that names no place).
	How string `json:"how,omitempty"`
	// Jev is what the Jev call came to: "picked", "none", "late", "failed"
	// or "" when it was not made.
	Jev    string   `json:"jev,omitempty"`
	Places []string `json:"places,omitempty"`
	MS     int64    `json:"ms,omitempty"`
}

// pick asks Jev where the answer to a question is held. It returns within
// the wait whatever the client does.
func (p *ChatPick) pick(ctx context.Context, org, text, view string, earlier []store.ChatTurn) picked {
	if p == nil || p.Ask == nil || !p.Thresholds.On() || (p.Orgs != nil && !p.Orgs[org]) {
		return picked{}
	}
	wait := p.Wait
	if wait <= 0 {
		wait = chatPickWait
	}
	st := ChatPickState(text, view, previousTurn(earlier))
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	type answer struct {
		res jev.Result
		err error
	}
	// The channel is buffered so a client that answers late is not left
	// blocked on a turn that has gone on.
	done := make(chan answer, 1)
	go func() {
		res, err := p.Ask.Ask(ctx, chatpick.Call(st, wait))
		done <- answer{res, err}
	}()
	out := picked{}
	select {
	case a := <-done:
		switch {
		case errors.Is(a.err, context.DeadlineExceeded):
			out.Jev = "late"
		case a.err != nil:
			out.Jev = "failed"
		default:
			if out.Places = p.Thresholds.Pick(a.res); len(out.Places) > 0 {
				out.Jev = "picked"
			} else {
				out.Jev = "none"
			}
		}
	case <-ctx.Done():
		out.Jev = "late"
	}
	out.MS = time.Since(began).Milliseconds()
	return out
}

// ChatPickState is the state Jev is sent for a question: the PM's words,
// clipped, Go's name for the view the strip says is on screen (an unknown
// view is left out, so nothing the browser sent is passed on as it came),
// and the turn before. cmd/chatpick-eval builds its cases with it, so the
// key is scored on the state the server sends.
func ChatPickState(text, view string, previous *chatpick.Last) chatpick.State {
	if previous != nil {
		previous.Question = clip(previous.Question, maxPickQuestion)
	}
	return chatpick.State{Question: clip(text, maxPickQuestion), OnScreen: viewNames[view], Previous: previous}
}

// clip is s cut to at most n runes.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// turnExtras is what a stored turn carries beside its events.
type turnExtras struct {
	// Read is the places the turn read, ahead or by the model's own calls.
	Read []string `json:"read,omitempty"`
	Pick *picked  `json:"pick,omitempty"`
}

// previousTurn is the last finished turn as the picker sees it: the PM's
// own question and the names of the places it was answered from.
func previousTurn(earlier []store.ChatTurn) *chatpick.Last {
	for i := len(earlier) - 1; i >= 0; i-- {
		t := earlier[i]
		if t.Status != "done" && t.Status != "stopped" {
			continue
		}
		var stored turnExtras
		_ = json.Unmarshal(t.Answer, &stored)
		last := &chatpick.Last{Question: clip(t.Text, maxPickQuestion)}
		for _, id := range stored.Read {
			if name := chatpick.Name(id); name != "" {
				last.AnsweredFrom = append(last.AnsweredFrom, name)
			}
		}
		return last
	}
	return nil
}
