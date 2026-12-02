package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"sitewise/internal/correspondence"
	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
)

// Responses on register items
// (docs/plans/2026-12-02-correspondence-remaining-slices.md, step A). A
// response is a message on the item, frozen once written. A formal one
// carries a result: Go writes the message and the item's standing result in
// one transaction, and marks earlier formal responses superseded. Nothing
// here calls Jev or the model.

// MessageBodyMax is a response's longest body.
const MessageBodyMax = 20000

// Author is who wrote a response. Party is false for a member of the host
// organisation; a party's name is kept as their account gives it.
type Author struct {
	OrgID, UserID, Name string
	Party               bool
}

// ItemResponse is a reply to an item. Result makes it formal: the kind's
// own result, as the sheet's Result form sends it.
type ItemResponse struct {
	// Version is the item's version, needed for a formal response (it
	// changes the item).
	Version int64  `json:"version"`
	Body    string `json:"body"`
	// From is who said it, when the host records another party's reply as
	// it came back.
	From        string          `json:"from"`
	To          []string        `json:"to"`
	Cc          []string        `json:"cc"`
	DocumentIDs []string        `json:"document_ids"`
	Result      json.RawMessage `json:"result"`
	// Approved is a variation claim's approved amount in dollars as the
	// person typed it; Go turns it into cents, so no screen does the sum.
	Approved *string `json:"approved"`
}

// respondable are the kinds that hold responses. A tender query is
// answered by addendum or privately, on its own path.
func respondable(kind string) bool {
	switch kind {
	case "rfi", delivery.KindLetter, delivery.KindEOTClaim, delivery.KindDelayNotice, delivery.KindInstruction, delivery.KindVariationClaim:
		return true
	}
	return false
}

// cleanAddresses checks each entry is one address, as the send route does,
// and keeps it lower-cased.
func cleanAddresses(values []string) ([]string, error) {
	out := []string{}
	for _, v := range values {
		if len(v) > 320 {
			return nil, fmt.Errorf("%w: an address is too long", ErrInvalidDelivery)
		}
		list, err := correspondence.ParseRecipients([]string{v})
		if err != nil || len(list) != 1 {
			return nil, fmt.Errorf("%w: %q is not one email address", ErrInvalidDelivery, v)
		}
		addr := strings.ToLower(list[0].Address)
		if !slices.Contains(out, addr) {
			out = append(out, addr)
		}
	}
	return out, nil
}

// Respond writes a response on an item. A formal response also sets the
// item's result and status, under the item's version.
func (s *Store) Respond(ctx context.Context, org, project, id string, author Author, in ItemResponse) (delivery.Item, error) {
	var item delivery.Item
	in.Body, in.From = strings.TrimSpace(in.Body), strings.TrimSpace(in.From)
	formal := len(bytes.TrimSpace(in.Result)) > 0 && !bytes.Equal(bytes.TrimSpace(in.Result), []byte("null"))
	if !utf8.ValidString(in.Body) || utf8.RuneCountInString(in.Body) > MessageBodyMax || utf8.RuneCountInString(in.From) > 200 {
		return item, fmt.Errorf("%w: the response is too long", ErrInvalidDelivery)
	}
	if in.Body == "" && !formal {
		return item, fmt.Errorf("%w: write the response first", ErrInvalidDelivery)
	}
	if len(in.To)+len(in.Cc) > delivery.MaxRecipients || len(in.DocumentIDs) > 20 {
		return item, fmt.Errorf("%w: too many addresses or documents", ErrInvalidDelivery)
	}
	to, err := cleanAddresses(in.To)
	if err != nil {
		return item, err
	}
	cc, err := cleanAddresses(in.Cc)
	if err != nil {
		return item, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return item, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return item, err
	}
	actor := author.UserID
	if !author.Party {
		if err := packageActor(ctx, tx, org, author.UserID); err != nil {
			return item, err
		}
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE org_id=$1::uuid AND id=$2::uuid`, org, author.UserID).Scan(&author.Name); err != nil {
			return item, err
		}
		author.OrgID = org
	}
	if strings.TrimSpace(author.Name) == "" {
		return item, ErrInvalidDelivery
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT to_jsonb(i) FROM project_delivery_items i WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND retired_at IS NULL`, org, project, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	if !respondable(item.Kind) {
		return item, fmt.Errorf("%w: this kind of record takes no response", ErrInvalidDelivery)
	}
	if item.Status == "withdrawn" {
		return item, fmt.Errorf("%w: a withdrawn item takes no response", ErrInvalidDelivery)
	}
	docs := []string{}
	for _, d := range in.DocumentIDs {
		if err := projectDocument(ctx, tx, org, project, d); err != nil {
			return item, err
		}
		if !slices.Contains(docs, d) {
			docs = append(docs, d)
		}
	}
	if !author.Party && len(to) == 0 && len(cc) == 0 {
		// A reply with nobody named goes to whoever raised the item, when
		// that was another party (direction, section 18, answer 6).
		rows, err := tx.Query(ctx, `SELECT email FROM item_addressees WHERE org_id=$1::uuid AND item_id=$2::uuid AND role='raiser' ORDER BY email`, org, id)
		if err != nil {
			return item, err
		}
		for rows.Next() {
			var email string
			if err := rows.Scan(&email); err != nil {
				rows.Close()
				return item, err
			}
			to = append(to, email)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return item, err
		}
	}
	var result []byte
	if formal {
		patch, err := formalPatch(item, in, docs)
		if err != nil {
			return item, err
		}
		if author.Party {
			// A party is not a user of the host organisation, so the edit is
			// recorded against whoever in the host named them; the message
			// keeps the party as its author.
			if err := tx.QueryRow(ctx, `SELECT created_by::text FROM project_grants WHERE org_id=$1::uuid AND project_id=$2::uuid AND grantee_org_id=$3::uuid`, org, project, author.OrgID).Scan(&actor); err != nil {
				return item, ErrNotFound
			}
		}
		if item, err = s.patchDeliveryTx(ctx, tx, org, project, id, actor, patch); err != nil {
			return item, err
		}
		if result, err = standingResult(item); err != nil {
			return item, err
		}
	}
	msg := newID()
	var authorUser any
	if author.UserID != "" {
		authorUser = author.UserID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_messages(org_id,id,project_id,item_id,author_org_id,author_user_id,author_name,recorded_for,body,formal,result,to_addrs,cc_addrs,document_ids)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6::uuid,$7,$8,$9,$10,$11::jsonb,$12,$13,$14::uuid[])`,
		org, msg, project, id, author.OrgID, authorUser, author.Name, in.From, in.Body, formal, result, to, cc, docs); err != nil {
		return item, err
	}
	if formal {
		if _, err := tx.Exec(ctx, `UPDATE item_messages SET superseded_by=$4::uuid WHERE org_id=$1::uuid AND project_id=$2::uuid AND item_id=$3::uuid AND formal AND superseded_by IS NULL AND id<>$4::uuid`, org, project, id, msg); err != nil {
			return item, err
		}
	}
	return item, s.finishDeliveryWrite(ctx, tx, org, project)
}

// formalPatch is the edit a formal response makes to its item: the result
// into the item's details, and the status the result gives it. The rules a
// result must meet are the kind's own (delivery.Validate), applied by the
// edit.
func formalPatch(item delivery.Item, in ItemResponse, docs []string) (DeliveryPatch, error) {
	var p DeliveryPatch
	if in.Version < 1 {
		return p, fmt.Errorf("%w: a formal response needs the item's version", ErrInvalidDelivery)
	}
	p.Version = in.Version
	strict := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(in.Result))
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			return fmt.Errorf("%w: invalid result", ErrInvalidDelivery)
		}
		return nil
	}
	set := func(status string, details any) error {
		raw, err := json.Marshal(details)
		p.Status, p.Details = &status, raw
		return err
	}
	today := sydneyToday()
	switch item.Kind {
	case "rfi", delivery.KindLetter:
		var r struct {
			Outcome string `json:"outcome"`
		}
		if err := strict(&r); err != nil {
			return p, err
		}
		if r.Outcome == delivery.OutcomeMoreInfo {
			return p, nil // a formal reply that keeps the item open
		}
		if r.Outcome != "answered" {
			return p, fmt.Errorf("%w: the result is answered, or more information needed", ErrInvalidDelivery)
		}
		if in.Body == "" {
			return p, fmt.Errorf("%w: an answer needs its words", ErrInvalidDelivery)
		}
		if utf8.RuneCountInString(in.Body) > 8000 {
			return p, fmt.Errorf("%w: an answer is at most 8,000 characters", ErrInvalidDelivery)
		}
		if item.ActualDate == nil {
			p.ActualDate = delivery.DateChange{Present: true, Value: &today}
		}
		if item.Kind == delivery.KindLetter {
			d := delivery.Letter(item.Content)
			d.Answer = in.Body
			return p, set("answered", d)
		}
		d := delivery.RFI(item.Content)
		d.Answer = in.Body
		for _, doc := range docs {
			if !slices.Contains(d.AnswerDocuments, doc) {
				d.AnswerDocuments = append(d.AnswerDocuments, doc)
			}
		}
		return p, set("answered", d)
	case delivery.KindEOTClaim:
		var r delivery.EOTResult
		if err := strict(&r); err != nil {
			return p, err
		}
		if strings.TrimSpace(r.Reasons) == "" {
			r.Reasons = in.Body
		}
		d := delivery.EOT(item.Content)
		d.Result = &r
		status := "open"
		if r.Decided() {
			status = "assessed"
		}
		return p, set(status, d)
	case delivery.KindVariationClaim:
		var r delivery.VariationResult
		if err := strict(&r); err != nil {
			return p, err
		}
		if in.Approved != nil {
			c, found, err := invoices.ParseCents(*in.Approved)
			if err != nil || !found {
				return p, fmt.Errorf("%w: the amount approved is an amount in dollars", ErrInvalidDelivery)
			}
			r.ApprovedCents = &c
		}
		if strings.TrimSpace(r.Reasons) == "" {
			r.Reasons = in.Body
		}
		d := delivery.VariationClaim(item.Content)
		d.Result = &r
		status := "open"
		if r.Outcome == delivery.OutcomeApproved || r.Outcome == delivery.OutcomeRejected {
			status = "assessed" // the fill holds it open when it is above the limit
		}
		return p, set(status, d)
	}
	return p, fmt.Errorf("%w: this kind of item takes replies, not a result", ErrInvalidDelivery)
}

// standingResult is the result as the item now holds it, kept on the
// message so the thread shows what each formal response decided.
func standingResult(item delivery.Item) ([]byte, error) {
	switch item.Kind {
	case delivery.KindEOTClaim:
		return json.Marshal(delivery.EOT(item.Content).Result)
	case delivery.KindVariationClaim:
		return json.Marshal(delivery.VariationClaim(item.Content).Result)
	}
	outcome := delivery.OutcomeMoreInfo
	if item.Status == "answered" {
		outcome = "answered"
	}
	return json.Marshal(map[string]string{"outcome": outcome})
}

// ApproveHeld records the principal's approval of a variation claim's
// result that the approval limit held: the result then stands and the
// claim is assessed. Who may record it is the route's check.
func (s *Store) ApproveHeld(ctx context.Context, org, project, id string, author Author, version int64) (delivery.Item, error) {
	var item delivery.Item
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return item, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return item, err
	}
	actor := author.UserID
	if !author.Party {
		if err := packageActor(ctx, tx, org, author.UserID); err != nil {
			return item, err
		}
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE org_id=$1::uuid AND id=$2::uuid`, org, author.UserID).Scan(&author.Name); err != nil {
			return item, err
		}
		author.OrgID = org
	} else if err := tx.QueryRow(ctx, `SELECT created_by::text FROM project_grants WHERE org_id=$1::uuid AND project_id=$2::uuid AND grantee_org_id=$3::uuid`, org, project, author.OrgID).Scan(&actor); err != nil {
		return item, ErrNotFound
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT to_jsonb(i) FROM project_delivery_items i WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND retired_at IS NULL`, org, project, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	if item.Version != version {
		return item, ErrVersionConflict
	}
	d := delivery.VariationClaim(item.Content)
	if item.Kind != delivery.KindVariationClaim || d.Result == nil || !d.Result.Held {
		return item, fmt.Errorf("%w: nothing on this item is waiting for approval", ErrInvalidDelivery)
	}
	today := sydneyToday()
	d.Result.Held, d.Result.ApprovedBy, d.Result.ApprovedOn = false, author.Name, &today
	if d.Result.AssessedOn == nil {
		d.Result.AssessedOn = &today
	}
	details, err := json.Marshal(d)
	if err != nil {
		return item, err
	}
	err = tx.QueryRow(ctx, `UPDATE project_delivery_items SET details=$4::jsonb, status='assessed', version=version+1,
 provenance=provenance||jsonb_build_object('last_edited_by',$5::text,'last_edited_at',now(),'status_history',COALESCE(provenance->'status_history','[]'::jsonb)||jsonb_build_array(jsonb_build_object('from_kind',kind,'from',status,'kind',kind,'status','assessed','actor',$5::text,'at',now())))
 WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid RETURNING to_jsonb(project_delivery_items)`, org, project, id, details, actor).Scan(&raw)
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	var authorUser any
	if author.UserID != "" {
		authorUser = author.UserID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_messages(org_id,id,project_id,item_id,author_org_id,author_user_id,author_name,body)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6::uuid,$7,'The principal''s approval of the amount is recorded.')`, org, newID(), project, id, author.OrgID, authorUser, author.Name); err != nil {
		return item, err
	}
	return item, s.finishDeliveryWrite(ctx, tx, org, project)
}

// itemMessages reads the project's responses by item, oldest first, with
// each attached document's title.
func itemMessages(ctx context.Context, tx pgx.Tx, org, project string) (map[string][]delivery.Message, error) {
	rows, err := tx.Query(ctx, `SELECT m.item_id::text, m.id::text, m.created_at, m.author_org_id::text, m.author_name, m.recorded_for, m.body, m.formal, m.result, m.superseded_by IS NOT NULL, m.to_addrs, m.cc_addrs,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.id::text, 'title', COALESCE((SELECT t.value FROM decisions t WHERE t.org_id=d.org_id AND t.document_id=d.id AND t.field='title' LIMIT 1), d.filename)) ORDER BY x.ord)
  FROM unnest(m.document_ids) WITH ORDINALITY x(id, ord) JOIN documents d ON d.org_id=m.org_id AND d.project_id=m.project_id AND d.id=x.id), '[]')
 FROM item_messages m WHERE m.org_id=$1::uuid AND m.project_id=$2::uuid ORDER BY m.created_at, m.id`, org, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]delivery.Message{}
	for rows.Next() {
		var item, authorOrg string
		var at time.Time
		var m delivery.Message
		var result, docs []byte
		if err := rows.Scan(&item, &m.ID, &at, &authorOrg, &m.Author, &m.RecordedFor, &m.Body, &m.Formal, &result, &m.Superseded, &m.To, &m.Cc, &docs); err != nil {
			return nil, err
		}
		m.At, m.Result, m.Side = at.UTC().Format(time.RFC3339), result, "host"
		if authorOrg != org {
			m.Side = "party"
		}
		if err := json.Unmarshal(docs, &m.Documents); err != nil {
			return nil, err
		}
		out[item] = append(out[item], m)
	}
	return out, rows.Err()
}

// lastActivity is when an item last moved: its latest response, else its
// last edit, else when it was added.
func lastActivity(it delivery.Item) string {
	var p struct {
		At     string `json:"at"`
		Edited string `json:"last_edited_at"`
	}
	_ = json.Unmarshal(it.Provenance, &p)
	latest := time.Time{}
	for _, v := range []string{p.At, p.Edited} {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil && t.After(latest) {
			latest = t
		}
	}
	if n := len(it.Messages); n > 0 {
		if t, err := time.Parse(time.RFC3339, it.Messages[n-1].At); err == nil && t.After(latest) {
			latest = t
		}
	}
	if latest.IsZero() {
		return ""
	}
	return latest.UTC().Format(time.RFC3339)
}

// AddClaimToCostPlan makes the Cost Plan's variation from a variation
// claim on the register: the variation add the Cost Plan's own screen runs,
// with the claim's title, description, amount, days and received date, on
// the package's live contract. The claim then points at the variation, and
// the money is the Cost Plan's from there. Nothing is copied back.
func (s *Store) AddClaimToCostPlan(ctx context.Context, org, project, actor, id string, version int64, pkg string, line *string, now time.Time) (delivery.Item, error) {
	var item delivery.Item
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT to_jsonb(i) FROM project_delivery_items i WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND retired_at IS NULL`, org, project, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	if item.Version != version {
		return item, ErrVersionConflict
	}
	d := delivery.VariationClaim(item.Content)
	if item.Kind != delivery.KindVariationClaim {
		return item, fmt.Errorf("%w: only a variation claim goes to the Cost Plan", ErrInvalidDelivery)
	}
	if d.VariationID != "" {
		return item, fmt.Errorf("%w: this claim is already on the Cost Plan", ErrInvalidDelivery)
	}
	if item.Status == "withdrawn" {
		return item, fmt.Errorf("%w: a withdrawn claim does not go to the Cost Plan", ErrInvalidDelivery)
	}
	in := VariationInput{Package: pkg, Line: line, Title: &item.Title}
	if text := []rune(d.Description); len(text) > 0 {
		if len(text) > 4000 {
			text = text[:4000] // the variation's details hold 4,000; the claim keeps the rest
		}
		details := string(text)
		in.Details = &details
	}
	if d.ClaimedCents != nil {
		claimed := invoices.FormatCents(*d.ClaimedCents)
		in.Claimed = &claimed
	}
	if d.DaysClaimed != nil {
		days := fmt.Sprint(*d.DaysClaimed)
		in.TimeDays = &days
	}
	in.SubmittedOn = d.ReceivedOn
	v, err := s.AddVariation(ctx, org, project, actor, in, now)
	if err != nil {
		return item, err
	}
	// The link is a second write: the variation add commits on its own. A
	// claim that changed in between keeps its variation and reports the
	// conflict, so the PM sees both and nothing is lost.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return item, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return item, err
	}
	err = tx.QueryRow(ctx, `UPDATE project_delivery_items SET details=details||jsonb_build_object('variation_id',$4::text), version=version+1,
 provenance=provenance||jsonb_build_object('last_edited_by',$5::text,'last_edited_at',now())
 WHERE org_id=$1::uuid AND project_id=$2::uuid AND id=$3::uuid AND version=$6 RETURNING to_jsonb(project_delivery_items)`, org, project, id, v.ID, actor, version).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, ErrVersionConflict
	}
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	return item, s.finishDeliveryWrite(ctx, tx, org, project)
}
