package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"sitewise/internal/store"
)

// The left nav lists a user's chats on a project, newest first, each named
// by its first message; nobody else's chats appear, and a bad id reads
// nothing rather than failing.
func TestChatConversationsListsTheUsersOwnNewestFirst(t *testing.T) {
	ctx := context.Background()
	s := profileStore(t)
	first, err := s.StartChatTurn(ctx, orgA, projectA, userA, "", "Summarise the acoustic requirements")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartChatTurn(ctx, orgA, projectA, userA, first.ConversationID, "And the glazing"); err != nil {
		t.Fatal(err)
	}
	second, err := s.StartChatTurn(ctx, orgA, projectA, userA, "", "What is critical")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChatPrepared(ctx, orgA, store.ChatPrepared{TurnID: second.ID, Area: "cost_plan", Ops: json.RawMessage(`[]`), Summary: "s", Why: "w"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartChatTurn(ctx, orgA, projectA, userA2, "", "Someone else's"); err != nil {
		t.Fatal(err)
	}
	got, err := s.ChatConversations(ctx, orgA, projectA, userA, 50)
	if err != nil || len(got) != 2 {
		t.Fatalf("conversations %+v err %v", got, err)
	}
	if got[0].ID != second.ConversationID || got[0].Topic != "What is critical" || got[0].Turns != 1 || got[0].Waiting != 1 {
		t.Errorf("newest %+v", got[0])
	}
	if got[1].ID != first.ConversationID || got[1].Topic != "Summarise the acoustic requirements" || got[1].Turns != 2 || got[1].Waiting != 0 {
		t.Errorf("older %+v", got[1])
	}
	for name, who := range map[string][3]string{"another org": {orgB, projectB, userB}, "another user": {orgA, projectA, userB}} {
		if other, err := s.ChatConversations(ctx, who[0], who[1], who[2], 50); err != nil || len(other) != 0 {
			t.Errorf("%s lists %d (err %v)", name, len(other), err)
		}
	}
	// A given conversation reads only its own turns; a malformed id reads none.
	turns, err := s.ChatTurns(ctx, orgA, projectA, userA, first.ConversationID, 20)
	if err != nil || len(turns) != 2 {
		t.Fatalf("turns %d err %v", len(turns), err)
	}
	if turns, err := s.ChatTurns(ctx, orgA, projectA, userA, "not-a-uuid", 20); err != nil || len(turns) != 0 {
		t.Fatalf("bad id: %d turns err %v", len(turns), err)
	}

	// Renamed, the chat shows its name; cleared, its first message again.
	// Only its own user renames or deletes it.
	if err := s.RenameChat(ctx, orgA, projectA, userA2, first.ConversationID, "Theirs"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user renamed it: %v", err)
	}
	if err := s.RenameChat(ctx, orgA, projectA, userA, first.ConversationID, "Acoustics"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ChatConversations(ctx, orgA, projectA, userA, 50); got[1].Topic != "Acoustics" {
		t.Errorf("renamed topic %q", got[1].Topic)
	}
	if err := s.RenameChat(ctx, orgA, projectA, userA, first.ConversationID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ChatConversations(ctx, orgA, projectA, userA, 50); got[1].Topic != "Summarise the acoustic requirements" {
		t.Errorf("cleared topic %q", got[1].Topic)
	}
	if err := s.DeleteChat(ctx, orgB, projectB, userB, second.ConversationID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another org deleted it: %v", err)
	}
	if err := s.DeleteChat(ctx, orgA, projectA, userA, second.ConversationID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ChatConversations(ctx, orgA, projectA, userA, 50); len(got) != 1 || got[0].ID != first.ConversationID {
		t.Errorf("after delete %+v", got)
	}
	if turns, _ := s.ChatTurns(ctx, orgA, projectA, userA, second.ConversationID, 20); len(turns) != 0 {
		t.Errorf("deleted chat still reads %d turns", len(turns))
	}
}
