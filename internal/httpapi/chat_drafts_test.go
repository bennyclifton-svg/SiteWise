package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"sitewise/internal/llm"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// Chat, drafts and the report (plan 2026-12-05-document-comments, section
// 9): one register item's words, the turn rules around them, a summary kept
// as a comment, the cover note from the PM's own comments, and the report's
// notes table.

// byRound plays one model reply per round of the current message: the
// first before any tool result, the next after each.
func byRound(turns ...llm.Turn) func(int, llm.Conversation) llm.Turn {
	return func(_ int, conv llm.Conversation) llm.Turn {
		round := 0
		for _, raw := range conv.History {
			s := string(raw)
			if strings.Contains(s, "<pm_message>") {
				round = 0
			}
			if strings.Contains(s, `"tool_result"`) {
				round++
			}
		}
		if round < len(turns) {
			return turns[round]
		}
		return llm.Turn{Text: "Done."}
	}
}

func toolTurn(name string, input map[string]any) llm.Turn {
	return llm.Turn{Calls: []llm.ToolCall{tool(name, input)}, StopReason: "tool_use"}
}

// registerItemID is a register row's id by its title.
func registerItemID(t *testing.T, m *member, project, title string) string {
	t.Helper()
	var reg struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/delivery", &reg)
	for _, it := range reg.Items {
		if it.Title == title {
			return it.ID
		}
	}
	t.Fatalf("no register row %q in %+v", title, reg.Items)
	return ""
}

func itemRead(m *member, t *testing.T, project, item string) (int, string) {
	t.Helper()
	return m.text(t, http.MethodGet, "/api/projects/"+project+"/chat/read?area=delivery&item="+item, nil)
}

// The item read: the question, who raised it, each response with who said
// it, and the documents by id; only this org's and this project's.
func TestRegisterItemRead(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	a, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	sheet := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	answer := m.upload(t, project, "docx-table.docx", http.StatusCreated).ID
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Footing depth", "question": "Confirm the footing depth to the rear wall.", "raised_by": "Greyhaven Builders", "raised_on": "2026-11-02", "owner_text": "Axis Engineering"}),
		op("delivery.add", map[string]any{"kind": "letter", "title": "Hoarding", "direction": "out", "body": "Please confirm the hoarding line.", "owner_text": "Council"}))
	m.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "RFI-001", "documents": []any{sheet}}))
	rfi := registerItemID(t, m, project, "Footing depth")
	m.call(t, http.MethodPost, "/api/projects/"+project+"/delivery/"+rfi+"/messages",
		jsonBody(map[string]any{"body": "The footing is 900 mm below natural ground.", "from": "Axis Engineering", "document_ids": []string{answer}}), http.StatusCreated, nil)

	code, read := itemRead(m, t, project, "RFI-001")
	if code != http.StatusOK {
		t.Fatalf("item read = %d %s", code, read)
	}
	for _, want := range []string{"RFI-001 Footing depth (RFI). Status ", "From: Greyhaven Builders.", "Raised on 2026-11-02.",
		"Question: Confirm the footing depth to the rear wall.", "Axis Engineering (recorded by", "another party",
		"The footing is 900 mm below natural ground.", "(attached)", "(with response 1)"} {
		if !strings.Contains(read, want) {
			t.Errorf("item read lacks %q:\n%s", want, read)
		}
	}

	// Another org: the project is not found. Another project of the same
	// org: the item is not on its register.
	if code, _ := itemRead(a.member(t, newUUID(t)), t, project, "RFI-001"); code != http.StatusNotFound {
		t.Fatalf("another org's item read = %d", code)
	}
	other := m.createProject(t, "Other")
	if code, words := itemRead(m, t, other, rfi); code != http.StatusBadRequest || strings.Contains(words, "Footing") {
		t.Fatalf("another project's item through this project = %d %s", code, words)
	}
	if code, _ := itemRead(m, t, other, "RFI-001"); code != http.StatusBadRequest {
		t.Fatalf("RFI-001 on a project with none = %d", code)
	}

	// Read in a turn, the item is outside text: a change after it waits for
	// the PM's click, and nothing is applied.
	play = byRound(
		toolTurn("read", map[string]any{"area": "delivery", "item": "RFI-001"}),
		applyCall("cost_plan", true, op("cost_plan.add_line", map[string]any{"label": "Deeper footings", "section": "construction", "system": "structure"})))
	card := cardOf(t, m.chat(t, project, "", "Read RFI-001 and add a line for deeper footings"), "prepared")
	if !strings.Contains(card.Card.Why, "register item") {
		t.Fatalf("the card does not say it used the item's words: %q", card.Card.Why)
	}
	if strings.Contains(m.plainRead(t, project, "cost_plan"), "Deeper footings") {
		t.Fatal("a change after reading another party's words was applied")
	}

	// A letter the PM raised, with no words from anyone else and no
	// documents, is the PM's own: the change after it applies at once.
	play = byRound(
		toolTurn("read", map[string]any{"area": "delivery", "item": "LTR-1"}),
		applyCall("cost_plan", true, op("cost_plan.add_line", map[string]any{"label": "Hoarding", "section": "construction", "system": "site"})))
	cardOf(t, m.chat(t, project, "", "Read LTR-1 and add a line for the hoarding"), "change")

	// item goes with the register alone.
	play = byRound(toolTurn("read", map[string]any{"area": "cost_plan", "item": "RFI-001"}), llm.Turn{Text: "ok"})
	m.chat(t, project, "", "What is RFI-001?")
}

// A drafted reply opens the item's sheet with the words in the reply box,
// never a result; a summary of a read document waits as a card; a cover
// note from the PM's own comments fills Send's note and nothing else, with
// no warning.
func TestChatDrafts(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	m.ops(t, project, "delivery", http.StatusOK,
		op("delivery.add", map[string]any{"kind": "rfi", "title": "Footing depth", "question": "Confirm the footing depth.", "owner_text": "Axis Engineering"}))

	// The reply: read the item, then view respond. An RFI has no result, so
	// the outcome the model sent is dropped; the form holds the words, marked
	// drafted.
	play = byRound(
		toolTurn("read", map[string]any{"area": "delivery", "item": "RFI-001"}),
		toolTurn("view", map[string]any{"do": "open", "dialog": "respond", "final": true, "fields": map[string]string{"item": "RFI-001", "body": "The documents do not give the footing depth.", "outcome": "answered"}}))
	events := m.chat(t, project, "", "Draft a reply to RFI-001 and put it in the reply box.")
	var opened bool
	for _, e := range events {
		if e.Type == "view" && e.View != nil && e.View.Dialog == "respond" {
			opened = true
			if e.View.Fields["body"] != "The documents do not give the footing depth." || e.View.Fields["outcome"] != "" || e.View.Fields["drafted"] == "" || len(e.View.Fields) != 3 {
				t.Fatalf("respond opened with %+v", e.View.Fields)
			}
		}
		if e.Card != nil {
			t.Fatalf("a drafted reply made a card %+v", e.Card)
		}
	}
	if !opened {
		t.Fatalf("no respond view in %s", eventKinds(events))
	}
	var reg struct {
		Items []struct {
			Messages []any `json:"messages"`
		} `json:"items"`
	}
	m.getJSON(t, "/api/projects/"+project+"/delivery", &reg)
	if len(reg.Items) != 1 || len(reg.Items[0].Messages) != 0 {
		t.Fatalf("drafting recorded a response: %+v", reg.Items)
	}

	// The summary: the turn read the document, so keeping it as a comment
	// is a card for the click; nothing is added until then.
	play = byRound(
		toolTurn("passages", map[string]any{"document": doc, "pages": "1"}),
		applyCall("documents", true, op("documents.comment", map[string]any{"document": doc, "body": "Summary: an identity page."})))
	card := cardOf(t, m.chat(t, project, "", "Summarise this document."), "prepared")
	if len(m.marks(t, project, doc)) != 0 {
		t.Fatal("the summary was kept before the click")
	}
	m.call(t, http.MethodPost, "/api/projects/"+project+"/chat/prepared/"+card.Card.Prepared+"/apply", []byte(`{}`), http.StatusOK, nil)
	if got := m.marks(t, project, doc); len(got) != 1 || got[0].Body != "Summary: an identity page." || got[0].Page != nil {
		t.Fatalf("the kept summary %+v", got)
	}

	// The cover note: comments are the PM's own words, so the turn is not
	// outside text. Send gets the note alone, with no warning, and a flag
	// asked in the same turn applies at once.
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Show the fall to the outlet"})
	play = byRound(
		toolTurn("read", map[string]any{"area": "comments"}),
		toolTurn("view", map[string]any{"do": "open", "dialog": "send", "fields": map[string]string{"note": "Please show the fall to the outlet on the sheet."}}),
		applyCall("documents", true, op("documents.comment_edit", map[string]any{"document": doc, "comment": 2, "report": true})))
	events = m.chat(t, project, "", "Draft the cover note for my comments on the identity page, and flag comment 2 for the report.")
	var send map[string]string
	for _, e := range events {
		if e.Type == "view" && e.View != nil && e.View.Dialog == "send" {
			send = e.View.Fields
			if !strings.HasPrefix(e.View.Line, "Wrote the note in Send.") {
				t.Fatalf("send line %q", e.View.Line)
			}
		}
	}
	if len(send) != 2 || send["note"] != "Please show the fall to the outlet on the sheet." || send["drafted"] == "" {
		t.Fatalf("Send opened with %+v (a warning or a field the PM did not ask for)", send)
	}
	cardOf(t, events, "change")
	if got := m.marks(t, project, doc); len(got) != 2 || got[1].ReportAt == nil {
		t.Fatalf("flag after reading comments %+v", got)
	}
}

// A To that Go fills in itself (where the documents came from) is marked a
// suggestion, which Send takes only while its To is empty; a To chat was
// given (the PM's own words) is not, and replaces what Send holds.
func TestSendFillMarksASuggestedTo(t *testing.T) {
	var play func(int, llm.Conversation) llm.Turn
	_, m, project, _ := chatApp(t, func(n int, conv llm.Conversation) llm.Turn { return play(n, conv) })
	// Send takes filed documents only: wait for the filing.
	stream := m.events(t, 0)
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	stream.next(t, "filing", doc)
	stream.close()
	// Drawn on the page: a comment with no place is not sent.
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Show the fall to the outlet",
		"shape": map[string]any{"tip": nil, "at": []float64{100, 100}, "lines": []string{"Show the fall to the outlet"}, "size": 12, "page_w": 595, "page_h": 842}})
	ctx := context.Background()
	in := newUUID(t)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO mail_messages(org_id,id,project_id,message_id,webhook_token,sender,status,direction,thread_id,received_at)
 VALUES ($1::uuid,$2::uuid,$3::uuid,'<origin@e2e>','tok-` + in + `','eng@consult.test','filed','in',$2::uuid,now())`, []any{m.orgID, in, project}},
		{`INSERT INTO mail_parts(org_id,message_id,n,filename,sha256,document_id) VALUES ($1::uuid,$2::uuid,0,'sheet.pdf',decode($3,'hex'),$4::uuid)`, []any{m.orgID, in, strings.Repeat("ab", 32), doc}},
	} {
		if _, err := testDB(t).Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	sendFields := func(text string, fields map[string]string) map[string]string {
		t.Helper()
		play = byRound(toolTurn("view", map[string]any{"do": "open", "dialog": "send", "final": true, "fields": fields}))
		for _, e := range m.chat(t, project, "", text) {
			if e.Type == "view" && e.View != nil && e.View.Dialog == "send" {
				return e.View.Fields
			}
		}
		t.Fatalf("%q opened no Send", text)
		return nil
	}
	got := sendFields("Send my comments on the sheet", map[string]string{"documents": doc, "comments": "marked"})
	if !strings.Contains(got["to"], "eng@consult.test") || got["to_suggested"] != "yes" {
		t.Fatalf("Go's own To was not marked a suggestion: %+v", got)
	}
	got = sendFields("Send my comments on the sheet to arch@studio.example", map[string]string{"documents": doc, "comments": "marked", "to": "arch@studio.example"})
	if got["to"] != "arch@studio.example" || got["to_suggested"] != "" {
		t.Fatalf("the PM's To was marked a suggestion: %+v", got)
	}
	// A note alone stays a note alone.
	got = sendFields("Draft the cover note", map[string]string{"note": "Please see my comments."})
	if len(got) != 2 || got["note"] != "Please see my comments." || got["drafted"] == "" {
		t.Fatalf("a drafted note opened Send with %+v", got)
	}
}

// findTable is a draft's table by id, or nil.
func findTable(d *store.ReportDraft, id string) *reports.Table {
	for _, s := range d.Sections {
		for _, b := range s.Blocks {
			if b.Table != nil && b.Table.ID == id {
				return b.Table
			}
		}
	}
	return nil
}

// designTables are section 06's table ids in order.
func designTables(d *store.ReportDraft) []string {
	var out []string
	for _, s := range d.Sections {
		if s.ID != "design" {
			continue
		}
		for _, b := range s.Blocks {
			if b.Table != nil {
				out = append(out, b.Table.ID)
			}
		}
	}
	return out
}

// The notes table: absent with nothing flagged; one row per flagged
// comment, keyed by the mark, the document named; the PM's typing and a
// hidden row survive Update; a comment that goes with its document leaves.
func TestReportNotesTable(t *testing.T) {
	_, m, project, _ := chatApp(t, func(int, llm.Conversation) llm.Turn { return llm.Turn{Text: "ok"} })
	doc := m.upload(t, project, "identity-page.pdf", http.StatusCreated).ID
	m.correct(t, doc, "title", "Ground floor plan", http.StatusOK)
	m.correct(t, doc, "number", "A-101", http.StatusOK)
	m.correct(t, doc, "revision", "C", http.StatusOK)
	m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Not flagged"})
	m.ops(t, project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	report := projectReportID(t, m, project)
	draft := func() *store.ReportDraft { return reportView(t, m, report).Draft }
	if got := strings.Join(designTables(draft()), " "); got != "design surveys" {
		t.Fatalf("with nothing flagged section 06 holds %q", got)
	}

	flagged := m.addMark(t, project, doc, map[string]any{"kind": "comment", "page": 1, "body": "Revise the stair to suit the survey.", "report": true})
	general := m.addMark(t, project, doc, map[string]any{"kind": "comment", "body": "Coordinate the set with the structure.", "report": true})
	m.ops(t, project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	if got := strings.Join(designTables(draft()), " "); got != "design notes surveys" {
		t.Fatalf("section 06 holds %q", got)
	}
	notes := findTable(draft(), "notes")
	if strings.Join(notes.Columns, "|") != "Document|Note" || len(notes.Rows) != 2 {
		t.Fatalf("notes %+v", notes)
	}
	byKey := map[string][]string{}
	for i, row := range notes.Rows {
		if notes.Meta[i].Kind != reports.RowRecord {
			t.Fatalf("row %d kind %q", i, notes.Meta[i].Kind)
		}
		byKey[notes.Meta[i].Key] = row
	}
	if got := strings.Join(byKey["note:"+flagged.ID], "|"); got != "A-101 Rev C Ground floor plan|Revise the stair to suit the survey." {
		t.Fatalf("flagged row %q", got)
	}
	if got := strings.Join(byKey["note:"+general.ID], "|"); got != "A-101 Rev C Ground floor plan|Coordinate the set with the structure." {
		t.Fatalf("general row %q", got)
	}

	// Typed over, and hidden: both survive Update.
	m.ops(t, project, "reports", http.StatusOK, op("reports.set_cell", map[string]any{"table": "notes", "row": "note:" + flagged.ID, "column": "Note", "text": "Revise the stair."}))
	m.ops(t, project, "reports", http.StatusOK, op("reports.remove_row", map[string]any{"table": "notes", "row": "note:" + general.ID}))
	m.ops(t, project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	notes = findTable(draft(), "notes")
	if notes == nil || len(notes.Rows) != 1 || notes.Rows[0][1] != "Revise the stair." || notes.Meta[0].Key != "note:"+flagged.ID {
		t.Fatalf("after Update the notes are %+v", notes)
	}

	// The document goes, and its comments with it: the table leaves.
	m.call(t, http.MethodPost, "/api/projects/"+project+"/documents/delete", jsonBody(map[string]any{"document_ids": []string{doc}}), http.StatusOK, nil)
	m.ops(t, project, "reports", http.StatusOK, op("reports.update", map[string]any{}))
	if got := strings.Join(designTables(draft()), " "); got != "design surveys" {
		t.Fatalf("after the document went section 06 holds %q", got)
	}
}
