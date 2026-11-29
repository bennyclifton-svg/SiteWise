package store

import (
	"context"
	"encoding/json"
	"time"
)

// The decline measure (owner decision): turns chat declined, over all turns, week by week. Counts
// are read for every org; a message's words are read for one org only, the
// one the caller names.

// ChatDeclineWeek is one week's finished chat turns and how many of them
// chat declined. Week is the Monday the week starts, in Sydney.
type ChatDeclineWeek struct {
	Week     time.Time
	Turns    int
	Declined int
}

// ChatDeclineWeeks counts finished turns (done or stopped) and declined
// ones per week since the given time, across every org. It reads counts
// only: no message, no org and no project leaves the query.
func (s *Store) ChatDeclineWeeks(ctx context.Context, since time.Time) ([]ChatDeclineWeek, error) {
	rows, err := s.pool.Query(ctx, `SELECT date_trunc('week', at AT TIME ZONE 'Australia/Sydney')::date, count(*), count(*) FILTER (WHERE declined)
FROM chat_turns WHERE status IN ('done','stopped') AND at >= $1 GROUP BY 1 ORDER BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatDeclineWeek
	for rows.Next() {
		var w ChatDeclineWeek
		if err := rows.Scan(&w.Week, &w.Turns, &w.Declined); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ChatDeclined is one declined message of one org.
type ChatDeclined struct {
	At   time.Time
	Text string
}

// ChatDeclinedTexts is one org's declined messages since the given time,
// newest first, at most limit. Every row read is that org's.
func (s *Store) ChatDeclinedTexts(ctx context.Context, org string, since time.Time, limit int) ([]ChatDeclined, error) {
	rows, err := s.pool.Query(ctx, `SELECT at, text FROM chat_turns
WHERE org_id=$1::uuid AND declined AND status IN ('done','stopped') AND at >= $2 ORDER BY at DESC LIMIT $3`, org, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatDeclined
	for rows.Next() {
		var d ChatDeclined
		if err := rows.Scan(&d.At, &d.Text); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ChatAsked is one finished turn of one org: what the PM typed and the
// provider's messages of the turn, which hold what was read to answer it.
type ChatAsked struct {
	ConversationID string
	Text           string
	Rounds         int
	Blocks         []json.RawMessage
}

// ChatAskedTurns lists one org's finished, undeclined turns since a date,
// conversation by conversation in the order asked. It is for the owner's
// own org only (cmd/chatpick-eval -mine), as ChatDeclinedTexts is: the
// words of another org's messages are never listed.
func (s *Store) ChatAskedTurns(ctx context.Context, org string, since time.Time, limit int) ([]ChatAsked, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.conversation_id::text, t.text, t.rounds,
COALESCE((SELECT jsonb_agg(b.block ORDER BY b.ordinal) FROM chat_blocks b WHERE b.org_id=t.org_id AND b.turn_id=t.id), '[]'::jsonb)
FROM chat_turns t WHERE t.org_id=$1::uuid AND t.status='done' AND NOT t.declined AND t.rounds > 0 AND t.at >= $2
ORDER BY t.conversation_id, t.n LIMIT $3`, org, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatAsked
	for rows.Next() {
		var a ChatAsked
		var blocks []byte
		if err := rows.Scan(&a.ConversationID, &a.Text, &a.Rounds, &blocks); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(blocks, &a.Blocks); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
