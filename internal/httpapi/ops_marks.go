package httpapi

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"sitewise/internal/store"
)

// Comments on documents from chat (docs/plans/2026-12-05-document-comments.md,
// section 6). Chat cannot draw: it reads comments, adds words (a general
// comment, or one on a page with no place), changes words, flags one for the
// report, and removes one. Each runs the screen's own route and applies at
// once with Undo, unless the turn read outside text, when the existing rule
// makes it a card. A comment's words are the PM's own record.
var markForwards = []forward{
	{
		Name:   "documents.comment",
		About:  "add a comment to a document: a general comment on the whole document, or one on a page with no place on it (only the screen draws). It stays in the comments column: it is not drawn on the copy and Send does not carry it, so words for the other party go in the cover note. It applies at once and Undo removes it.",
		Fields: `document (id from documents); body (the words); page (optional: the page it is about); report (optional: true flags it for the project report)`,
		Route:  "POST /projects/{id}/documents/{doc}/marks",
		Undo:   true,
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			v, name, err := projectDocument(ctx, d, who, project, fieldText(f, "document"))
			if err != nil {
				return sent{}, err
			}
			body := fieldText(f, "body")
			if body == "" {
				return sent{}, refuse("body", "body is needed: the words of the comment.")
			}
			body2 := map[string]any{"kind": "comment", "body": body, "shape": map[string]any{}}
			where := "a general comment"
			if raw, ok := f["page"]; ok && raw != nil && raw != "" {
				page, ok := pageNumber(raw)
				if !ok || page < 1 {
					return sent{}, refuse("page", "page is a page number, 1 or more.")
				}
				body2["page"] = page
				where = fmt.Sprintf("a comment on page %d", page)
			}
			if report, _ := f["report"].(bool); report {
				body2["report"] = true
				where += ", flagged for the report,"
			}
			f["_done"] = fmt.Sprintf("Added %s to %s.", where, markDocName(v, name))
			return sent{Path: map[string]string{"doc": v.ID}, Body: body2}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") },
	},
	{
		Name:   "documents.comment_edit",
		About:  "change a comment's words, or flag it for the project report or take the flag off; it applies at once and Undo puts it back. A sent comment takes only the flag.",
		Fields: `document (id from documents); comment (its number, as read comments shows it, or its id); body (the new words; leave out to keep them); report (true flags it for the report, false takes the flag off; leave out to keep it)`,
		Route:  "PATCH /projects/{id}/documents/{doc}/marks/{mark}",
		Undo:   true,
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			v, name, m, err := commentRef(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			body := map[string]any{"version": m.Version}
			which := commentName(m) + " on " + markDocName(v, name)
			done := ""
			if raw, ok := f["body"]; ok && raw != nil {
				words := fieldText(f, "body")
				if words == "" {
					return sent{}, refuse("body", "A comment needs words. To take it away, use documents.comment_remove.")
				}
				body["body"] = words
				done = "Changed the words of " + which
			}
			if raw, ok := f["report"]; ok && raw != nil {
				on, isBool := raw.(bool)
				if !isBool {
					return sent{}, refuse("report", "report is true or false.")
				}
				body["report"] = on
				switch {
				case done != "" && on:
					done += " and flagged it for the report"
				case done != "":
					done += " and took its report flag off"
				case on:
					done = "Flagged " + which + " for the report"
				default:
					done = "Took the report flag off " + which
				}
			}
			if done == "" {
				return sent{}, refuse("body", "Give body, report, or both.")
			}
			f["_done"] = done + "."
			return sent{Path: map[string]string{"doc": v.ID, "mark": m.ID}, Body: body}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") },
	},
	{
		Name:   "documents.comment_remove",
		About:  "remove a comment that has not been sent; it applies at once and Undo puts it back. A sent comment is part of the record and is never removed.",
		Fields: `document (id from documents); comment (its number, as read comments shows it, or its id)`,
		Route:  "DELETE /projects/{id}/documents/{doc}/marks/{mark}",
		Undo:   true,
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			v, name, m, err := commentRef(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = fmt.Sprintf("Removed %s on %s.", commentName(m), markDocName(v, name))
			return sent{Path: map[string]string{"doc": v.ID, "mark": m.ID}, Query: url.Values{"version": {strconv.FormatInt(m.Version, 10)}}}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") },
	},
	{
		Name:   "documents.comment_close",
		About:  "close a sent comment that a later revision answers, or reopen one (closed false); it applies at once and Undo puts it back. Only a sent comment is closed; its words never change.",
		Fields: `document (id of the document the comment was made on: the earlier revision, as read comments names it under From); comment (its number, as read comments shows it, or its id); closed (true closes it, the default; false reopens it)`,
		Route:  "PATCH /projects/{id}/documents/{doc}/marks/{mark}",
		Undo:   true,
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			v, name, m, err := commentRef(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			closed := true
			if raw, ok := f["closed"]; ok && raw != nil {
				on, isBool := raw.(bool)
				if !isBool {
					return sent{}, refuse("closed", "closed is true or false.")
				}
				closed = on
			}
			which := commentName(m) + " on " + markDocName(v, name)
			if !m.Sent() || m.Body == "" {
				return sent{}, refuse("comment", "%s has not been sent. Only a sent comment is closed.", capitalise(which))
			}
			switch {
			case closed && m.ClosedAt != nil:
				return sent{}, refuse("comment", "%s is already closed.", capitalise(which))
			case !closed && m.ClosedAt == nil:
				return sent{}, refuse("comment", "%s is open.", capitalise(which))
			}
			if closed {
				f["_done"] = "Closed " + which + "."
			} else {
				f["_done"] = "Reopened " + which + "."
			}
			return sent{Path: map[string]string{"doc": v.ID, "mark": m.ID}, Body: map[string]any{"version": m.Version, "closed": closed}}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") },
	},
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// markDocName is a document as a comment's line names it: its number and
// title, and its revision.
func markDocName(v store.DocumentView, name string) string {
	if v.Revision != "" && !strings.Contains(strings.ToLower(name), "rev") {
		name += " Rev " + v.Revision
	}
	return name
}

func commentName(m store.DocumentMark) string {
	if m.Number != nil {
		return fmt.Sprintf("comment %d", *m.Number)
	}
	return "the mark"
}

// pageNumber reads a page number chat sent as a number or as text.
func pageNumber(raw any) (int, bool) {
	switch x := raw.(type) {
	case float64:
		if x != float64(int(x)) {
			return 0, false
		}
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

var commentNumber = regexp.MustCompile(`(?i)^\s*(?:comment\s*|no\.?\s*|#)?(\d+)\s*$`)

// commentRef finds one mark of a document of this project by its number
// ("2", "comment 2") or its id.
func commentRef(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.DocumentView, string, store.DocumentMark, error) {
	v, name, err := projectDocument(ctx, d, who, project, fieldText(f, "document"))
	if err != nil {
		return v, name, store.DocumentMark{}, err
	}
	marks, err := d.Store.DocumentMarks(ctx, who.OrgID, project, v.ID)
	if err != nil {
		return v, name, store.DocumentMark{}, err
	}
	ref := fieldText(f, "comment")
	if n, ok := f["comment"].(float64); ok {
		ref = strconv.Itoa(int(n))
	}
	if ref == "" {
		return v, name, store.DocumentMark{}, refuse("comment", "comment is needed: its number or its id.")
	}
	if g := commentNumber.FindStringSubmatch(ref); g != nil {
		n, _ := strconv.Atoi(g[1])
		for _, m := range marks {
			if m.Number != nil && *m.Number == n {
				return v, name, m, nil
			}
		}
		return v, name, store.DocumentMark{}, refuse("comment", "%s has no comment %d. Read comments lists its comments.", markDocName(v, name), n)
	}
	m, err := byRef(marks, func(m store.DocumentMark) string { return m.ID }, ref, "comment")
	if err != nil {
		return v, name, m, refuse("comment", "%s has no comment %q. Read comments lists its comments.", markDocName(v, name), ref)
	}
	return v, name, m, nil
}

// readComments is the read area comments: one document's comments (part
// is its id), with the sent comments of the revision it supersedes, each
// open or closed; or with no document every comment on the project that is
// unsent or flagged for the report, and how many sent comments are still
// open on each document. The words are the PM's own record.
func readComments(ctx context.Context, d Deps, who opActor, project, part string, r *reader) error {
	views, err := chatDocumentViews(ctx, d, who.OrgID, project)
	if err != nil {
		return err
	}
	byID := map[string]store.DocumentView{}
	for _, v := range views {
		byID[v.ID] = v
	}
	if part != "" {
		v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, part, "document")
		if err != nil {
			return err
		}
		marks, err := d.Store.DocumentMarks(ctx, who.OrgID, project, v.ID)
		if err != nil {
			return err
		}
		words, drawn := 0, 0
		for _, m := range marks {
			if m.Body == "" {
				drawn++
			} else {
				words++
			}
		}
		head := fmt.Sprintf("Comments on %s%s: %s", r.id(v.ID), markDocName(v, documentName(v)), countOf(words, "comment"))
		if drawn > 0 {
			head += fmt.Sprintf(", and %s with no words", countOf(drawn, "drawn mark"))
		}
		r.line("%s.", head)
		for _, m := range marks {
			if m.Body != "" {
				r.line("%s", commentLine(r, m))
			}
		}
		// The revision it supersedes: its sent comments, each open or
		// closed, which documents.comment_close ticks on that document.
		if prior, ok := byID[v.SupersedesID]; ok && v.SupersedesID != "" {
			earlier, err := d.Store.DocumentMarks(ctx, who.OrgID, project, prior.ID)
			if err != nil {
				return err
			}
			var sent []store.DocumentMark
			open := 0
			for _, m := range earlier {
				if m.Sent() && m.Body != "" {
					sent = append(sent, m)
					if m.ClosedAt == nil {
						open++
					}
				}
			}
			if len(sent) > 0 {
				r.line("From %s%s, the revision this one supersedes: %s sent, %d still open.", r.id(prior.ID), markDocName(prior, documentName(prior)), countOf(len(sent), "comment"), open)
				for _, m := range sent {
					r.line("  %s", commentLine(r, m))
				}
			}
		}
		return nil
	}
	marks, err := d.Store.ProjectComments(ctx, who.OrgID, project)
	if err != nil {
		return err
	}
	open, err := d.Store.OpenSentComments(ctx, who.OrgID, project)
	if err != nil {
		return err
	}
	if len(marks) == 0 {
		r.line("No comment on any document is unsent or flagged for the report.")
	} else {
		r.line("Comments that are unsent or flagged for the report, by document.")
	}
	last := ""
	for _, m := range marks {
		v, ok := byID[m.DocumentID]
		if !ok {
			continue // a sealed tender is not listed
		}
		if m.DocumentID != last {
			last = m.DocumentID
			r.line("%s%s:", r.id(v.ID), markDocName(v, documentName(v)))
		}
		r.line("  %s", commentLine(r, m))
	}
	// Sent and not yet closed, per document, in the documents' order: read
	// one document for its lines.
	var still []string
	for _, v := range views {
		if n := open[v.ID]; n > 0 {
			still = append(still, fmt.Sprintf("%s%s %d", r.id(v.ID), markDocName(v, documentName(v)), n))
		}
	}
	if len(still) > 0 {
		r.line("Sent comments still open, by document: %s.", strings.Join(still, "; "))
	}
	return nil
}

// commentLine is one comment: its number, its page, its words, and
// whether it was sent and is flagged.
func commentLine(r *reader, m store.DocumentMark) string {
	var b strings.Builder
	if m.Number != nil {
		fmt.Fprintf(&b, "%d. ", *m.Number)
	}
	b.WriteString(r.id(m.ID))
	if m.Page != nil {
		fmt.Fprintf(&b, "p. %d: ", *m.Page)
	} else {
		b.WriteString("general: ")
	}
	b.WriteString(strings.Join(strings.Fields(m.Body), " "))
	if m.Sent() {
		fmt.Fprintf(&b, " (sent %s", m.SentAt.In(sydneyLocation()).Format("2 Jan 2006"))
		if m.ClosedAt != nil {
			fmt.Fprintf(&b, "; closed %s", m.ClosedAt.In(sydneyLocation()).Format("2 Jan 2006"))
		} else {
			b.WriteString("; open")
		}
	} else if !m.Drawn() {
		// Send carries only what is drawn on a page: its words go only in
		// the PM's note.
		b.WriteString(" (not drawn, so not sent")
	} else {
		b.WriteString(" (not sent")
	}
	if m.ReportAt != nil {
		b.WriteString("; flagged for the report")
	}
	b.WriteString(")")
	return b.String()
}
