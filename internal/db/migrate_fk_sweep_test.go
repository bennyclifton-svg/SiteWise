package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type sweepFK struct {
	table, name, parent, definition string
	columns, parentColumns          []string
}

// Inventory migrations rather than a hand-maintained list: a new composite
// reference must acquire a fixture and an exact-constraint rejection here.
func TestNextWaveCompositeForeignKeys(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(os.Getenv("SITEWISE_TEST_DATABASE_URL"))
	if err != nil || cfg.Database != "sitewise_test" {
		t.Fatal("dedicated sitewise_test database required")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	schema := fmt.Sprintf("fk_sweep_%d", time.Now().UnixNano())
	run("CREATE SCHEMA " + pgx.Identifier{schema}.Sanitize())
	run("SET LOCAL search_path TO " + pgx.Identifier{schema}.Sanitize() + ",public")
	inventory := func() map[string]sweepFK {
		rows, err := tx.Query(ctx, `SELECT child.relname,c.conname,parent.relname,pg_get_constraintdef(c.oid),
 ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(num,ord) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.num ORDER BY k.ord),
 ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(num,ord) JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.num ORDER BY k.ord)
 FROM pg_constraint c JOIN pg_class child ON child.oid=c.conrelid JOIN pg_class parent ON parent.oid=c.confrelid
 WHERE c.contype='f' AND cardinality(c.conkey)>1 AND c.connamespace=$1::regnamespace`, schema)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]sweepFK{}
		for rows.Next() {
			var f sweepFK
			if err := rows.Scan(&f.table, &f.name, &f.parent, &f.definition, &f.columns, &f.parentColumns); err != nil {
				t.Fatal(err)
			}
			out[f.name] = f
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var before map[string]sweepFK
	for _, name := range names {
		if before == nil && name >= "migrations/011_sites.sql" {
			before = inventory()
		}
		body, err := migrationFiles.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		run(string(body))
	}
	after := inventory()
	id := func(n int) string { return fmt.Sprintf("91000000-0000-4000-8000-%012d", n) }
	type row = map[string]any
	insert := func(q pgx.Tx, table string, data row) error {
		keys := make([]string, 0, len(data))
		for key := range data {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		columns, values := []string{}, []string{}
		for _, key := range keys {
			name := pgx.Identifier{key}.Sanitize()
			columns = append(columns, name)
			values = append(values, "r."+name)
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, "INSERT INTO "+pgx.Identifier{table}.Sanitize()+" ("+strings.Join(columns, ",")+") SELECT "+strings.Join(values, ",")+" FROM jsonb_populate_record(NULL::"+pgx.Identifier{table}.Sanitize()+",$1::jsonb) r", raw)
		return err
	}
	fixtures := []map[string]row{}
	for n := 1; n <= 3; n++ {
		org := id(1)
		if n == 3 {
			org = id(2)
		}
		if n != 2 {
			run(`INSERT INTO orgs(id,name) VALUES($1,'FK sweep')`, org)
		}
		p, s, u, part, w, pkg, stage, scope, d, report, version, planning := id(100+n), id(200+n), id(300+n), id(400+n), id(500+n), id(600+n), id(700+n), id(800+n), id(900+n), id(1000+n), id(1100+n), id(1200+n)
		recordID := fmt.Sprintf("ic.seed%d", n)
		proposalKey := recordID + "||||0"
		f := map[string]row{
			"users":                   {"org_id": org, "id": u, "email": fmt.Sprintf("fk%d@example.test", n)},
			"password_resets":         {"org_id": org, "id": id(3950 + n), "user_id": u, "token_hash": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 40+n), 32), "expires_at": "2026-12-01T00:00:00Z"},
			"email_verifications":     {"org_id": org, "id": id(3960 + n), "user_id": u, "token_hash": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 60+n), 32), "expires_at": "2026-12-01T00:00:00Z"},
			"sites":                   {"org_id": org, "id": s, "label": "Site"},
			"projects":                {"org_id": org, "id": p, "site_id": s, "name": "Project"},
			"files":                   {"org_id": org, "id": id(1800 + n), "project_id": p, "sha256": "\\x" + strings.Repeat("01", 32), "byte_size": 1, "media_type": "text/plain"},
			"documents":               {"org_id": org, "id": id(1900 + n), "project_id": p, "file_id": id(1800 + n), "filename": "source.txt", "status": "filed"},
			"profile_facts":           {"org_id": org, "id": id(2000 + n), "project_id": p, "document_id": id(1900 + n), "question_id": "hdr.work_type", "value": "new", "decided_by": "rule", "question_version": "scope-test"},
			"project_parts":           {"org_id": org, "id": part, "site_id": s, "created_by_project_id": p, "label": "Part", "kind": "part"},
			"work_items":              {"org_id": org, "id": w, "project_id": p, "site_id": s, "part_id": part, "system_id": "sys.fire", "action": "new", "inclusion": "included", "title": "Work", "origin": "user", "review_status": "accepted_for_planning"},
			"packages":                {"org_id": org, "id": pkg, "project_id": p, "kind": "services", "title": "Package", "lifecycle_status": "planned", "origin": "user", "review_status": "accepted_for_planning"},
			"package_stages":          {"org_id": org, "id": stage, "project_id": p, "package_id": pkg, "stage_id": "design", "label": "Design", "ordinal": 0, "origin": "user"},
			"package_scope_items":     {"org_id": org, "id": scope, "project_id": p, "package_id": pkg, "item_kind": "obligation", "user_text": "Scope", "inclusion": "included", "origin": "user", "review_status": "accepted_for_planning"},
			"project_delivery_items":  {"org_id": org, "id": d, "project_id": p, "kind": "milestone", "title": "Milestone", "status": "planned", "origin": "user", "review_status": "accepted_for_planning"},
			"reports":                 {"org_id": org, "id": report, "project_id": p, "package_id": pkg, "kind": "rfp", "title": "Report"},
			"report_versions":         {"org_id": org, "id": version, "project_id": p, "report_id": report, "number": 1, "status": "draft", "source_revisions": row{}, "reporting_date": "2026-10-06", "template_id": "rfp", "template_version": 1, "sections": []any{}},
			"profile_planning_values": {"org_id": org, "id": planning, "project_id": p, "site_id": s, "part_id": part, "key": "seed", "scope": "project", "value_state": "unknown", "origin": "user", "review_status": "accepted_for_planning", "meaning": "stated", "version": 1},
			"proposals":               {"org_id": org, "project_id": p, "site_id": s, "key": proposalKey, "record_kind": "ic", "record_id": recordID, "proposal_index": 0, "kind": "obligation", "label": "Proposal", "reason": row{}, "specificity": 0, "draft": true, "unaccepted_triggers": false, "inputs_fingerprint": strings.Repeat("a", 64), "knowledge_version": "seed", "state": "open"},
			"proposal_decisions":      {"org_id": org, "id": id(1400 + n), "project_id": p, "proposal_key": proposalKey, "record_id": recordID, "decision": "dismissed", "inputs_fingerprint": strings.Repeat("a", 64), "actor": u},
			"profile_user_values":     {"org_id": org, "id": id(1500 + n), "project_id": p, "site_id": s, "part_id": part, "key": "seed", "value": "yes", "user_id": u},
			"profile_rows":            {"org_id": org, "project_id": p, "site_id": s, "part_id": part, "key": "seed", "band": "blank"},
			"project_revisions":       {"org_id": org, "project_id": p},
			"proposal_triggers":       {"org_id": org, "project_id": p, "proposal_key": proposalKey, "work_item_id": w},
			"delivery_dependencies":   {"org_id": org, "project_id": p, "predecessor_id": d, "successor_id": id(950 + n)},
			"report_edits":            {"org_id": org, "report_version_id": version, "target_id": "seed", "text": "Edit", "base_content_sha256": strings.Repeat("a", 64), "user_id": u},
			"report_settings":         {"org_id": org, "report_version_id": version, "key": "scale", "value": "simple", "user_id": u},
			"report_references":       {"org_id": org, "report_version_id": version, "citation_id": "U1", "label": "U", "anchor_id": "seed", "basis": row{}},
		}
		f["passages"] = row{"org_id": org, "id": id(2400 + n), "document_id": id(1900 + n), "ordinal": 0, "body": "Source"}
		specType, specApp := id(2500+n), id(2600+n)
		f["specification_types"] = row{"org_id": org, "project_id": p, "id": specType, "content": row{}, "created_by": u}
		f["specification_applications"] = row{"org_id": org, "project_id": p, "id": specApp, "type_id": specType, "part_id": part, "work_item_id": w, "content": row{}}
		f["specification_assertions"] = row{"org_id": org, "project_id": p, "id": id(2700 + n), "type_id": specType, "application_id": specApp, "attribute_key": "notes", "meaning": "selection", "value": row{"state": "unknown"}, "origin": "user", "status": "proposed", "actor": u}
		f["specification_relationships"] = row{"org_id": org, "project_id": p, "id": id(2800 + n), "from_id": specType, "to_id": id(2550 + n), "kind": "component_of", "content": row{}}
		f["specification_history"] = row{"org_id": org, "project_id": p, "entity_id": specType, "entity_kind": "type", "actor": u, "content": row{}}
		f["specification_issues"] = row{"org_id": org, "project_id": p, "id": id(2900 + n), "number": 1, "title": "Schedule", "purpose": "preliminary", "snapshot": row{}, "created_by": u}
		f["specification_imports"] = row{"org_id": org, "project_id": p, "document_id": id(1900 + n), "requested_by": u, "target_type_id": specType, "version": "fixture"}
		f["specification_import_readings"] = row{"org_id": org, "document_id": id(1900 + n), "candidate_key": "fixture", "fingerprint": "fixture", "result": row{}}
		f["specification_coverage"] = row{"org_id": org, "project_id": p, "id": id(3000 + n), "system_id": "interiors", "type_id": specType, "content": row{}, "updated_by": u}
		f["passage_sources"] = row{"org_id": org, "passage_id": id(2400 + n), "document_id": id(1900 + n)}
		f["passage_calls"] = row{"org_id": org, "passage_id": id(2400 + n), "document_id": id(1900 + n), "stage": "evidence", "fingerprint": "fixture", "result": map[string]any{}}
		costVersion, costID, unusedCostID := id(2100+n), id(2200+n), id(2300+n)
		f["cost_plan_versions"] = row{"org_id": org, "project_id": p, "id": costVersion, "revision": 1, "status": "draft", "currency": "AUD", "tax_basis": "ex_tax"}
		f["cost_plans"] = row{"org_id": org, "project_id": p, "draft_version_id": costVersion}
		f["cost_items"] = row{"org_id": org, "project_id": p, "id": costID, "created_in_version_id": costVersion}
		f["cost_item_revisions"] = row{"org_id": org, "project_id": p, "plan_version_id": costVersion, "cost_item_id": costID, "label": "Line", "line_kind": "works", "work_item_id": w, "posting": true, "origin": "user", "meaning": "allowance"}
		f["cost_suggestion_dismissals"] = row{"org_id": org, "project_id": p, "source_key": "pw:escalation", "actor": u}
		f["cost_values"] = row{"org_id": org, "project_id": p, "plan_version_id": costVersion, "cost_item_id": costID, "metric": "estimate", "value_state": "unknown", "origin": "user", "meaning": "allowance"}
		f["scope_cost_links"] = row{"org_id": org, "project_id": p, "plan_version_id": costVersion, "cost_item_id": costID, "package_scope_item_id": scope}
		invoice := id(3100 + n)
		f["invoices"] = row{"org_id": org, "id": invoice, "project_id": p, "file_id": id(1800 + n), "filename": "invoice.pdf", "status": "filed", "period": "2026-10-01", "package_id": pkg}
		f["invoice_allocations"] = row{"org_id": org, "id": id(3200 + n), "project_id": p, "invoice_id": invoice, "cost_item_id": costID, "decided_by": "rule", "band": "green", "ordinal": 0}
		f["invoice_decisions"] = row{"org_id": org, "project_id": p, "invoice_id": invoice, "field": "kind", "band": "green", "decided_by": "rule"}
		firm, submission, award := id(3300+n), id(3400+n), id(3500+n)
		f["firms"] = row{"org_id": org, "id": firm, "name": "Firm", "name_key": "firm", "status": "draft"}
		f["package_invitations"] = row{"org_id": org, "project_id": p, "package_id": pkg, "firm_id": firm}
		// A package's tender row; not inserted, so the control is the first.
		f["package_tenders"] = row{"org_id": org, "project_id": p, "package_id": pkg}
		// An addendum acknowledged on a tender; the report key's control is the RFP.
		f["tender_acknowledgements"] = row{"org_id": org, "project_id": p, "submission_id": submission, "report_id": report, "source": "pm", "decided_by": u}
		// The register's number counter (086).
		f["delivery_numbers"] = row{"org_id": org, "project_id": p, "kind": "rfi", "last": 1}
		// A close-out letter (087): its message, firm, package and award.
		f["tender_letters"] = row{"org_id": org, "project_id": p, "package_id": pkg, "firm_id": firm, "message_id": id(5300 + n), "kind": "award", "award_id": award, "sent_at": "2026-11-28T00:00:00Z", "sent_by": u}
		f["accommodation_lines"] = row{"org_id": org, "project_id": p, "id": id(3600 + n), "line_key": "offices#1", "name": "Office 1"}
		f["schedule_items"] = row{"org_id": org, "project_id": p, "package_id": pkg, "key": "stage:design", "kind": "stage", "label": "Design", "base": true, "ordinal": 0, "source": "rfp"}
		f["submissions"] = row{"org_id": org, "id": submission, "project_id": p, "package_id": pkg, "firm_id": firm, "filename": "proposal.pdf", "status": "received", "received_on": "2026-10-16"}
		f["submission_decisions"] = row{"org_id": org, "project_id": p, "submission_id": submission, "field": "firm", "band": "green", "decided_by": "rule"}
		f["submission_passages"] = row{"org_id": org, "project_id": p, "submission_id": submission, "ordinal": 0, "body": "Fee"}
		f["submission_prices"] = row{"org_id": org, "id": id(3600 + n), "project_id": p, "submission_id": submission, "item_key": "stage:design", "state": "not_priced", "band": "green", "decided_by": "rule"}
		f["tender_lines"] = row{"org_id": org, "id": id(4400 + n), "project_id": p, "submission_id": submission, "ordinal": 0, "label": "Fee", "state": "included", "kind": "base", "placed": "sum", "decided_by": "model"}
		f["tender_adjustments"] = row{"org_id": org, "id": id(4500 + n), "project_id": p, "package_id": pkg, "ordinal": 0, "label": "Add", "origin": "user", "reason": "other"}
		f["tender_adjustment_amounts"] = row{"org_id": org, "adjustment_id": id(4500 + n), "submission_id": submission, "project_id": p, "amount_cents": 100, "state": "applied", "source": "typed"}
		f["project_changes"] = row{"org_id": org, "project_id": p, "id": id(4600 + n), "actor": u, "via": "screen", "area": "procurement"}
		f["project_change_rows"] = row{"org_id": org, "change_id": id(4600 + n), "tbl": "tender_lines", "op": "INSERT", "new": row{}}
		f["chat_conversations"] = row{"org_id": org, "id": id(4700 + n), "project_id": p, "user_id": u}
		f["chat_turns"] = row{"org_id": org, "id": id(4800 + n), "conversation_id": id(4700 + n), "text": "Add a line"}
		f["chat_blocks"] = row{"org_id": org, "turn_id": id(4800 + n), "ordinal": 0, "block": row{}}
		f["chat_prepared"] = row{"org_id": org, "id": id(4900 + n), "turn_id": id(4800 + n), "area": "cost_plan", "ops": []any{}}
		f["submission_responses"] = row{"org_id": org, "project_id": p, "submission_id": submission, "item_key": "criterion:r2", "rating": "strong", "rated_by": u}
		f["comparison_reports"] = row{"org_id": org, "project_id": p, "package_id": pkg, "recommendation_by": u, "signed_off_by": u, "signed_off_at": "2026-10-16T00:00:00Z"}
		f["awards"] = row{"org_id": org, "id": award, "project_id": p, "package_id": pkg, "submission_id": submission, "parent_item_id": costID, "parent_created": false, "created_by": u}
		f["cost_line_sources"] = row{"org_id": org, "id": id(3700 + n), "project_id": p, "award_id": award, "cost_item_id": costID, "item_key": "stage:design"}
		program, programStage := id(3800+n), id(3900+n)
		f["programs"] = row{"org_id": org, "id": program, "project_id": p, "library_version": "fixture", "created_by_surface": "program"}
		f["program_stage"] = row{"org_id": org, "id": programStage, "program_id": program, "ordinal": 0, "kind": "stage", "label": "Design", "catalogue_stage_id": "design", "review_status": "proposed", "origin": "library"}
		f["program_activities"] = row{"org_id": org, "id": id(4000 + n), "program_id": program, "parent_id": programStage, "ordinal": 0, "kind": "activity", "label": "Concept", "review_status": "proposed", "origin": "library"}
		f["program_links"] = row{"org_id": org, "id": id(4100 + n), "program_id": program, "pred_id": programStage, "succ_id": id(4000 + n), "type": "SS", "origin": "user"}
		f["program_calendar_days"] = row{"org_id": org, "program_id": program, "day": "2027-01-01", "kind": "public_holiday", "label": "New Year", "origin": "library"}
		f["program_ops"] = row{"org_id": org, "program_id": program, "seq": 1, "actor": u, "ops": []any{}, "inverse": []any{}}
		f["program_changes"] = row{"org_id": org, "id": id(4200 + n), "program_id": program, "source": "profile", "kind": "add", "source_key": "fixture", "proposal": row{}, "summary": "Add", "default_choice": "adopt"}
		f["program_readings"] = row{"org_id": org, "id": id(4300 + n), "program_id": program, "source": "program_file", "field": "start", "band": "blank", "decided_by": "rule"}
		f["program_imports"] = row{"org_id": org, "id": id(4400 + n), "program_id": program, "document_id": id(1900 + n), "filename": "program.xlsx"}
		f["comparison_alignment"] = row{"org_id": org, "submission_id": submission, "prices": []any{}, "decisions": row{}, "version": 1}
		f["visual_identity"] = row{"org_id": org, "document_id": id(1900 + n)}
		// A firm's link on its invited cell; the report key's control is a report link.
		f["guest_grants"] = row{"org_id": org, "id": id(5000 + n), "project_id": p, "token_hash": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 70+n), 32), "kind": "package", "shared_with": "firm@example.test", "package_id": pkg, "firm_id": firm, "created_by": u, "expires_at": "2026-12-01T00:00:00Z"}
		f["delivery_readings"] = row{"org_id": org, "id": id(5000 + n), "project_id": p, "item_id": d, "document_id": id(1900 + n), "field": "answers", "decided_by": "rule", "band": "amber"}
		f["delivery_settings"] = row{"org_id": org, "project_id": p, "rfi_response_days": 5}
		// Email intake: the project's address, a filed message and its part.
		f["project_mail_addresses"] = row{"org_id": org, "project_id": p, "local_part": "p-" + strings.Repeat(fmt.Sprintf("%02d", 80+n), 16)}
		f["mail_messages"] = row{"org_id": org, "id": id(5300 + n), "project_id": p, "message_id": fmt.Sprintf("<fk%d@example.test>", n), "webhook_token": fmt.Sprintf("fk-token-%d", n), "sender": "x@example.test", "status": "filed", "decided_by": u, "thread_id": id(5300 + n), "firm_id": firm, "package_id": pkg}
		f["mail_parts"] = row{"org_id": org, "message_id": id(5300 + n), "n": 0, "filename": "a.pdf", "sha256": "\\x" + strings.Repeat("01", 32), "byte_size": 1, "document_id": id(1900 + n)}
		variation := id(5100 + n)
		f["variations"] = row{"org_id": org, "id": variation, "project_id": p, "package_id": pkg, "award_id": award, "cost_item_id": costID, "number": "V01", "title": "Rock", "status": "submitted", "created_by": u}
		f["variation_documents"] = row{"org_id": org, "project_id": p, "variation_id": variation, "document_id": id(1900 + n)}
		f["contract_breakdown_lines"] = row{"org_id": org, "id": id(5400 + n), "project_id": p, "award_id": award, "cost_item_id": costID, "section": "works", "ordinal": 0, "label": "Substructure", "source": "award"}
		f["report_rows"] = row{"org_id": org, "id": id(5500 + n), "project_id": p, "report_id": f["reports"]["id"], "table_id": "approvals", "cells": row{}, "created_by": u}
		f["report_images"] = row{"org_id": org, "project_id": p, "report_id": f["reports"]["id"], "sha256": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 90+n), 32), "media_type": "image/png", "byte_size": 1, "created_by": u}
		// A response on a register item (098).
		f["item_messages"] = row{"org_id": org, "id": id(5600 + n), "project_id": p, "item_id": d, "author_org_id": org, "author_name": "fk@example.test", "body": "Reply"}
		// A comment on a document, sent on the project's message, and the
		// document's number counter (104). Neither is inserted: each
		// control is the first.
		f["document_marks"] = row{"org_id": org, "id": id(5900 + n), "project_id": p, "document_id": id(1900 + n), "kind": "comment", "shape": row{}, "body": "Check the fall",
			"created_by": u, "sent_message_id": id(5300 + n), "sent_at": "2026-12-05T00:00:00Z"}
		f["document_mark_numbers"] = row{"org_id": org, "project_id": p, "document_id": id(1900 + n), "last": 1}
		// Outside parties (099): who an item is addressed to, a grant, an
		// emailed link and its sign-in token.
		grantee := id(2)
		if org == id(2) {
			grantee = id(1)
		}
		f["item_addressees"] = row{"org_id": org, "project_id": p, "item_id": d, "email": fmt.Sprintf("party%d@example.test", n), "role": "to", "created_by": u}
		f["project_grants"] = row{"org_id": org, "project_id": p, "grantee_org_id": grantee, "level": "party", "created_by": u}
		f["party_links"] = row{"org_id": org, "id": id(5700 + n), "project_id": p, "item_id": d, "email": fmt.Sprintf("party%d@example.test", n), "token_hash": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 30+n), 32), "created_by": u, "expires_at": "2027-12-01T00:00:00Z"}
		f["party_signins"] = row{"id": id(5800 + n), "link_org_id": org, "link_id": id(5700 + n), "token_hash": "\\x" + strings.Repeat(fmt.Sprintf("%02d", 20+n), 32), "expires_at": "2027-12-01T00:00:00Z"}
		// A Google or Microsoft sign-in linked to the user (105).
		f["user_logins"] = row{"provider": "google", "subject": fmt.Sprintf("fk-subject-%d", n), "org_id": org, "user_id": u, "email": fmt.Sprintf("login%d@example.test", n)}
		// A work run (106); not inserted, so the control is the first.
		f["work_runs"] = row{"org_id": org, "id": id(6000 + n), "project_id": p, "kind": "review", "subject_key": "review", "actor_id": u, "conversation_id": id(4700 + n)}
		f["progress_claim_lines"] = row{"org_id": org, "id": id(5200 + n), "project_id": p, "invoice_id": invoice, "ordinal": 0, "kind": "contract", "cost_item_id": costID, "mapped_by": "rule", "band": "green"}
		for _, table := range []string{"users", "sites", "projects", "files", "documents", "passages", "project_parts", "work_items", "packages", "package_stages", "package_scope_items", "project_delivery_items", "reports", "report_versions", "profile_planning_values", "proposals", "cost_plan_versions", "cost_items", "cost_item_revisions", "specification_types", "specification_applications", "specification_imports", "invoices", "invoice_allocations", "invoice_decisions", "firms", "package_invitations", "submissions", "awards", "variations", "variation_documents", "contract_breakdown_lines", "progress_claim_lines", "report_rows", "report_images", "tender_adjustments", "project_changes", "chat_conversations", "chat_turns", "mail_messages", "party_links"} {
			if err := insert(tx, table, f[table]); err != nil {
				t.Fatal(table, err)
			}
		}
		for _, key := range []string{"programs", "program_stage", "program_activities"} {
			table := key
			if key == "program_stage" {
				table = "program_activities"
			}
			if err := insert(tx, table, f[key]); err != nil {
				t.Fatal(key, err)
			}
		}
		// The invitation's control names a second firm: the first is invited.
		spareFirm := maps.Clone(f["firms"])
		spareFirm["id"], spareFirm["name"], spareFirm["name_key"] = id(3350+n), "Spare firm", "spare firm"
		if err := insert(tx, "firms", spareFirm); err != nil {
			t.Fatal(err)
		}
		unusedCost := maps.Clone(f["cost_items"])
		secondType := maps.Clone(f["specification_types"])
		secondType["id"] = id(2550 + n)
		if err := insert(tx, "specification_types", secondType); err != nil {
			t.Fatal(err)
		}
		unusedDocument := maps.Clone(f["documents"])
		unusedFile := maps.Clone(f["files"])
		unusedFile["id"] = id(1850 + n)
		unusedFile["sha256"] = "\\x" + strings.Repeat("02", 32)
		if err := insert(tx, "files", unusedFile); err != nil {
			t.Fatal(err)
		}
		unusedDocument["id"] = id(1950 + n)
		unusedDocument["file_id"] = id(1850 + n)
		if err := insert(tx, "documents", unusedDocument); err != nil {
			t.Fatal(err)
		}
		f["specification_source_documents"] = unusedDocument
		unusedCost["id"] = unusedCostID
		if err := insert(tx, "cost_items", unusedCost); err != nil {
			t.Fatal(err)
		}
		second := maps.Clone(f["project_delivery_items"])
		second["id"] = id(950 + n)
		if err := insert(tx, "project_delivery_items", second); err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, f)
	}
	// A new project needs an unused site for its positive-control insertion.
	run(`INSERT INTO sites(org_id,id,label) VALUES($1,$2,'Unused')`, id(1), id(9900))
	// One program per project: the program control needs a project without one.
	run(`INSERT INTO sites(org_id,id,label) VALUES($1,$2,'Spare')`, id(1), id(9902))
	run(`INSERT INTO projects(org_id,id,site_id,name) VALUES($1,$2,$3,'Spare')`, id(1), id(9901), id(9902))
	keys := []string{}
	for name, f := range after {
		if old, ok := before[name]; !ok || old.definition != f.definition {
			keys = append(keys, name)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		t.Fatal("no next-wave foreign keys discovered")
	}
	// Pin the reviewed inventory too: discovery alone would silently stop
	// testing a constraint removed or weakened by a later migration.
	rawInventory, err := os.ReadFile("testdata/next_wave_foreign_keys.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]string
	if err := json.Unmarshal(rawInventory, &expected); err != nil {
		t.Fatal(err)
	}
	actual := map[string]string{}
	for _, name := range keys {
		actual[name] = after[name].definition
	}
	if !maps.Equal(expected, actual) {
		for name, def := range actual {
			if expected[name] != def {
				t.Logf("not in the inventory: %q: %q", name, def)
			}
		}
		for name := range expected {
			if _, ok := actual[name]; !ok {
				t.Logf("in the inventory, not in the schema: %q", name)
			}
		}
		t.Fatal("next-wave foreign-key contract changed; review the migration and update its coverage inventory explicitly")
	}
	for _, name := range keys {
		f := after[name]
		t.Run(f.name, func(t *testing.T) {
			base, ok := fixtures[0][f.table]
			if !ok {
				t.Fatalf("missing fixture for %s", f.table)
			}
			base = maps.Clone(base)
			if _, ok := base["id"]; ok {
				base["id"] = id(9999)
			}
			switch f.table {
			case "specification_imports":
				base["document_id"] = id(1951)
			case "cost_plan_versions":
				base["revision"] = 2
				base["status"] = "baseline"
				base["frozen_at"] = "2026-10-07T00:00:00Z"
			case "cost_item_revisions":
				base["cost_item_id"] = id(2301)
				if strings.Contains(f.definition, "package_stage_id") {
					base["line_kind"] = "fee"
					base["work_item_id"] = nil
					base["package_id"] = fixtures[0]["packages"]["id"]
					base["package_stage_id"] = fixtures[0]["package_stages"]["id"]
				}
			case "invoices":
				// One invoice per file per project: the control uses the spare file.
				base["file_id"] = id(1851)
				if strings.Contains(f.definition, "superseded_by") {
					base["superseded_by"] = fixtures[0]["invoices"]["id"]
					base["status"] = "superseded"
				}
				if strings.Contains(f.definition, "settles_claim_id") {
					base["settles_claim_id"] = fixtures[0]["invoices"]["id"]
				}
			case "reports":
				if strings.Contains(f.definition, "invoice_id") {
					base["kind"], base["invoice_id"] = "payment_schedule", fixtures[0]["invoices"]["id"]
				}
			case "variations":
				base["number"] = "V02"
			case "variation_documents":
				base["document_id"] = id(1951)
			case "progress_claim_lines":
				base["ordinal"] = 1
				if strings.Contains(f.definition, "variation_id") {
					base["kind"], base["cost_item_id"], base["variation_id"] = "variation", nil, fixtures[0]["variations"]["id"]
				}
				if strings.Contains(f.definition, "breakdown_line_id") {
					base["breakdown_line_id"] = fixtures[0]["contract_breakdown_lines"]["id"]
				}
			case "contract_breakdown_lines":
				base["ordinal"] = 1
			case "report_rows":
				base["table_id"] = "change"
			case "report_images":
				base["sha256"] = "\\x" + strings.Repeat("ed", 32)
			case "invoice_allocations":
				base["ordinal"] = 1
			case "invoice_decisions":
				base["field"] = "number"
			case "password_resets":
				// The token hash is unique: the control needs its own.
				base["token_hash"] = "\\x" + strings.Repeat("ee", 32)
			case "email_verifications":
				base["token_hash"] = "\\x" + strings.Repeat("ef", 32)
			case "submissions":
				// One submission per document: the control uses the spare document.
				base["document_id"] = id(1951)
				if strings.Contains(f.definition, "superseded_by") {
					base["superseded_by"] = fixtures[0]["submissions"]["id"]
					base["status"] = "superseded"
				}
			case "package_invitations":
				base["firm_id"] = id(3351)
			case "awards":
				// One live award per package: the control is an undone award.
				base["undone_at"] = "2026-10-16T00:00:00Z"
			case "projects":
				base["site_id"] = id(9900)
			case "project_parts":
				base["label"] = "New part"
			case "package_stages":
				base["label"] = "New stage"
			case "profile_planning_values", "profile_user_values", "profile_rows":
				base["key"] = "sweep"
			case "report_versions":
				base["number"] = 2
			case "programs":
				base["project_id"] = id(9901)
			case "program_links":
				// One live link per pair: the control runs the other way.
				base["pred_id"], base["succ_id"] = base["succ_id"], base["pred_id"]
			case "program_calendar_days":
				base["day"] = "2027-01-02"
			case "program_ops":
				base["seq"] = 2
			case "program_changes":
				base["source_key"] = "sweep"
			case "program_imports":
				// One import per document: the control uses the spare document.
				base["document_id"] = id(1951)
			case "proposals":
				base["record_id"] = "ic.sweep"
				base["key"] = "ic.sweep||||0"
			case "project_mail_addresses":
				// One address per project: the control is the spare project's.
				base["project_id"], base["local_part"] = id(9901), "p-"+strings.Repeat("ee", 16)
			case "mail_messages":
				base["message_id"], base["webhook_token"] = "<sweep@example.test>", "sweep-token"
			case "mail_parts":
				base["n"] = 1
			case "party_links":
				// The id and the token hash are unique: the control needs its own.
				base["id"], base["token_hash"] = id(5799), "\\x"+strings.Repeat("ec", 32)
			case "guest_grants":
				base["token_hash"] = "\\x" + strings.Repeat("ed", 32)
				if strings.Contains(f.definition, "report_id") {
					base["kind"], base["report_id"], base["package_id"], base["firm_id"] = "report", fixtures[0]["reports"]["id"], nil, nil
				}
			}
			if f.name == "project_parts_org_id_site_id_fkey" {
				base["created_by_project_id"] = nil
			}
			// Every invalid attempt must start from an insertion known to be valid.
			check := func(data row) error {
				save, err := tx.Begin(ctx)
				if err != nil {
					return err
				}
				defer save.Rollback(ctx)
				err = insert(save, f.table, data)
				if err == nil {
					_, err = save.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
				}
				return err
			}
			if err := check(base); err != nil {
				t.Fatalf("invalid positive control: %v", err)
			}
			var lastErr error
			// Try each non-org component, then combinations, using existing records
			// from a different project or tenant. Never count an unrelated FK failure.
			targets := fixtures[2:]
			if len(f.columns) > 2 {
				targets = fixtures[1:]
			}
			for _, foreign := range targets {
				matched := false
				parent, ok := foreign[f.parent]
				if f.table == "specification_imports" && f.parent == "documents" {
					parent, ok = foreign["specification_source_documents"]
				}
				if !ok {
					t.Fatalf("missing parent fixture %s", f.parent)
				}
				for mask := 1; mask < (1 << len(f.columns)); mask++ {
					data := maps.Clone(base)
					changed := false
					for i, col := range f.columns {
						if mask&(1<<i) == 0 || col == "org_id" {
							continue
						}
						value, ok := parent[f.parentColumns[i]]
						if !ok {
							t.Fatalf("missing parent column %s.%s", f.parent, f.parentColumns[i])
						}
						if strings.HasPrefix(col, "created_") && f.table == "proposal_decisions" {
							kind := map[string]string{"created_work_item_id": "work_item", "created_package_id": "package", "created_scope_item_id": "package_scope_item", "created_delivery_item_id": "delivery_item"}[col]
							data["created_record_type"] = kind
							data["created_record_id"] = value
							data["decision"] = "accepted"
						} else {
							data[col] = value
						}
						changed = true
					}
					if !changed {
						continue
					}
					if f.table == "proposals" {
						part := ""
						if v, ok := data["target_part_id"]; ok {
							part = v.(string)
						}
						data["key"] = "ic.sweep|||" + part + "|0"
					}
					if (f.table == "package_scope_items" || f.table == "project_delivery_items") && data["stage_id"] != nil && data["package_id"] == nil {
						data["package_id"] = fixtures[0]["packages"]["id"]
					}
					lastErr = check(data)
					var pgErr *pgconn.PgError
					if errors.As(lastErr, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == f.name {
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("no rejection by %s itself for parent org %v project %v; last result: %v", f.name, parent["org_id"], parent["project_id"], lastErr)
				}
			}
		})
	}
	if !t.Failed() {
		t.Logf("verified %d new or changed composite foreign keys", len(keys))
	}
}
