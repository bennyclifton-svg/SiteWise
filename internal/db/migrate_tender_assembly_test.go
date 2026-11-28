package db

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"sitewise/internal/reports"
)

// 095 moves the transmittal and the dates from the RFP to the tender row
// (docs/plans/2026-11-29-tender-assembly.md, section 3). Its backfill runs
// here over rows seeded in the pre-095 shapes, in a schema of its own. A
// released tender keeps exactly the documents its firms could download
// before: the transmittals of the issues at or before its Release.
func TestTenderAssemblyBackfill(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("SITEWISE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated test database required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || cfg.Database != "sitewise_test" {
		t.Fatal("dedicated test database required")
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
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	schema := pgx.Identifier{fmt.Sprintf("assembly_%d", time.Now().UnixNano())}.Sanitize()
	run("CREATE SCHEMA " + schema)
	run("SET LOCAL search_path TO " + schema + ",public")
	names, _ := fs.Glob(migrationFiles, "migrations/*.sql")
	sort.Strings(names)
	var assembly string
	for _, name := range names {
		body, _ := migrationFiles.ReadFile(name)
		if strings.HasSuffix(name, "/095_tender_assembly.sql") {
			assembly = string(body)
			continue
		}
		if strings.Compare(name, "migrations/095") > 0 {
			t.Fatalf("%s comes after 095; seed this test in the shape before it", name)
		}
		run(string(body))
	}
	if assembly == "" {
		t.Fatal("095 not found")
	}
	id := func(n int) string { return fmt.Sprintf("95000000-0000-4000-8000-%012d", n) }
	org, user, site, project := id(1), id(2), id(3), id(4)
	run(`INSERT INTO orgs(id,name) VALUES($1,'Assembly')`, org)
	run(`INSERT INTO users(org_id,id,email) VALUES($1,$2,'pm@example.com')`, org, user)
	run(`INSERT INTO sites(org_id,id,label) VALUES($1,$2,'Site')`, org, site)
	run(`INSERT INTO projects(org_id,id,site_id,name) VALUES($1,$2,$3,'Project')`, org, project, site)
	doc := func(n int) string {
		d, f := id(100+n), id(200+n)
		run(`INSERT INTO files(org_id,id,project_id,sha256,byte_size,media_type) VALUES($1,$2,$3,decode(lpad(to_hex($4::int),64,'0'),'hex'),10,'application/pdf')`, org, f, project, n)
		run(`INSERT INTO documents(org_id,id,project_id,file_id,filename,status) VALUES($1,$2,$3,$4,$5,'filed')`, org, d, project, f, fmt.Sprintf("D%d.pdf", n))
		return d
	}
	d1, d2, d3, d4 := doc(1), doc(2), doc(3), doc(4)
	pkg := func(n int, retired bool) string {
		p := id(300 + n)
		run(`INSERT INTO packages(org_id,id,project_id,kind,works_scope,title,lifecycle_status,origin,review_status,retired_at)
VALUES($1,$2,$3,'works','trade',$4,'planned','user','accepted_for_planning',CASE WHEN $5 THEN now() END)`, org, p, project, fmt.Sprintf("Package %d", n), retired)
		run(`INSERT INTO reports(org_id,id,project_id,kind,package_id,title) VALUES($1,$2,$3,'rft',$4,$5)`, org, id(400+n), project, p, fmt.Sprintf("RFT %d", n))
		return p
	}
	versionOf := func(report, v string, number int, ids []string, settings map[string]string, issuedAt string) {
		sections := `[{"id":"project","title":"Project","blocks":[{"id":"rfp:project:information","text":"","basis":{"document_ids":["` + strings.Join(ids, `","`) + `"]}}]}]`
		if len(ids) == 0 {
			sections = `[]`
		}
		run(`INSERT INTO report_versions(org_id,id,report_id,project_id,number,status,reporting_date,source_revisions,template_id,template_version,sections)
VALUES($1,$2,$3,$4,$5,'draft','2026-11-24','{}'::jsonb,'rft',1,$6::jsonb)`, org, v, report, project, number, sections)
		for key, value := range settings {
			run(`INSERT INTO report_settings(org_id,report_version_id,key,value,user_id) VALUES($1,$2,$3,$4::jsonb,$5)`, org, v, key, value, user)
		}
		if issuedAt != "" {
			run(`UPDATE report_versions SET status='issued', snapshot='{}'::jsonb, snapshot_sha256=repeat('a',64), export_file_sha256=decode(repeat('b',64),'hex'), issued_at=$3::timestamptz, issued_by=$4 WHERE org_id=$1 AND id=$2`, org, v, issuedAt, user)
		}
	}
	version := func(n, number int, ids []string, settings map[string]string, issuedAt string) {
		versionOf(id(400+n), id(500+n*10+number), number, ids, settings, issuedAt)
	}
	// The transmittal setting as the app saved it: json.Marshal of
	// []reports.BriefValue, whose fields carry no JSON tags ("ID").
	row := func(ids ...string) string {
		out := []reports.BriefValue{}
		for _, d := range ids {
			out = append(out, reports.BriefValue{ID: d, Label: "Drawing"})
		}
		b, err := json.Marshal(out)
		if err != nil || len(ids) > 0 && !strings.Contains(string(b), `"ID":`) {
			t.Fatalf("setting shape %s %v", b, err)
		}
		return string(b)
	}

	// P1: issued on [d3], then a draft whose transmittal is [d1, d2]: the
	// draft's choice is the tender's list. No tender row yet.
	p1 := pkg(1, false)
	version(1, 1, []string{d3}, nil, "2026-11-20T00:00:00Z")
	version(1, 2, nil, map[string]string{"transmittal": row(d1, d2)}, "")
	// P2: released on issue 1 [d3, d4]; issue 2 [d1] came after Release.
	p2 := pkg(2, false)
	version(2, 1, []string{d3, d4}, nil, "2026-11-20T00:00:00Z")
	version(2, 2, []string{d1}, nil, "2026-11-25T00:00:00Z")
	run(`INSERT INTO package_tenders(org_id,project_id,package_id,closes_at,released_at,closes_set) VALUES($1,$2,$3,'2099-01-01T06:00:00Z','2026-11-22T00:00:00Z',true)`, org, project, p2)
	// P3: a draft with the PM's questions close and closing, no tender row.
	p3 := pkg(3, false)
	version(3, 1, nil, map[string]string{"field:questions_close": `"2099-01-05"`, "field:closes": `"2099-01-12"`}, "")
	// P4: the PM cleared the closing on purpose: the RFT's date stays off.
	p4 := pkg(4, false)
	version(4, 1, nil, map[string]string{"field:closes": `"2099-02-01"`}, "")
	run(`INSERT INTO package_tenders(org_id,project_id,package_id,closes_set) VALUES($1,$2,$3,true)`, org, project, p4)
	// P5: retired: no tender row is made for it.
	p5 := pkg(5, true)
	version(5, 1, []string{d1}, nil, "2026-11-20T00:00:00Z")
	// P6: only an issue, with its closing in the issue's settings; a
	// closing already past is not carried (Release would refuse it).
	p6 := pkg(6, false)
	version(6, 1, []string{d2}, map[string]string{"field:closes": `"2099-03-03"`, "field:questions_close": `"2099-02-20"`}, "2026-11-20T00:00:00Z")
	p7 := pkg(7, false)
	version(7, 1, nil, map[string]string{"field:closes": `"2020-03-03"`}, "")

	// P8: a draft whose saved transmittal names no document falls back to
	// the newest issue's printed list.
	p8 := pkg(8, false)
	version(8, 1, []string{d4}, nil, "2026-11-20T00:00:00Z")
	version(8, 2, nil, map[string]string{"transmittal": row()}, "")
	// P9: released after two issues [d1] and [d2, d3], and an issue [d4]
	// after Release: the firms could reach the first two transmittals.
	p9 := pkg(9, false)
	version(9, 1, []string{d1}, nil, "2026-11-18T00:00:00Z")
	version(9, 2, []string{d2, d3}, nil, "2026-11-20T00:00:00Z")
	version(9, 3, []string{d4}, nil, "2026-11-26T00:00:00Z")
	run(`INSERT INTO package_tenders(org_id,project_id,package_id,released_at,closes_set) VALUES($1,$2,$3,'2026-11-22T00:00:00Z',true)`, org, project, p9)
	// P10: released with no issue at or before Release: nothing was
	// downloadable, so the frozen list stays NULL.
	p10 := pkg(10, false)
	version(10, 1, []string{d1}, nil, "2026-11-26T00:00:00Z")
	run(`INSERT INTO package_tenders(org_id,project_id,package_id,released_at,closes_set) VALUES($1,$2,$3,'2026-11-22T00:00:00Z',true)`, org, project, p10)
	// P11: two RFTs on one package: the first created was never issued (its
	// draft lists [d4]); the second was issued on [d2]. The tender reads the
	// issued one, as the store does.
	p11 := pkg(11, false)
	versionOf(id(400+11), id(611), 1, nil, map[string]string{"transmittal": row(d4)}, "")
	second := id(4111)
	run(`INSERT INTO reports(org_id,id,project_id,kind,package_id,title,created_at) VALUES($1,$2,$3,'rft',$4,'RFT 11b',now()+interval '1 minute')`, org, second, project, p11)
	versionOf(second, id(612), 1, []string{d2}, nil, "2026-11-20T00:00:00Z")
	// P12: a combined member: its group holds the tender, so it gets no row.
	group := id(712)
	run(`INSERT INTO packages(org_id,id,project_id,kind,title,lifecycle_status,origin,review_status,role)
VALUES($1,$2,$3,'services','Design team','planned','user','accepted_for_planning','group')`, org, group, project)
	p12 := pkg(12, false)
	run(`UPDATE packages SET kind='services', works_scope=NULL, group_id=$3 WHERE org_id=$1 AND id=$2`, org, p12, group)

	run(assembly)

	type tender struct {
		docs, released []string
		questions      *string
		closes         *time.Time
		closesSet      bool
	}
	read := func(p string) (tender, bool) {
		t.Helper()
		var out tender
		err := tx.QueryRow(ctx, `SELECT document_ids::text[], released_document_ids::text[], questions_close::text, closes_at, closes_set FROM package_tenders WHERE org_id=$1 AND package_id=$2`, org, p).
			Scan(&out.docs, &out.released, &out.questions, &out.closes, &out.closesSet)
		if err == pgx.ErrNoRows {
			return out, false
		}
		if err != nil {
			t.Fatal(err)
		}
		return out, true
	}
	same := func(got []string, want ...string) bool {
		if len(got) != len(want) {
			return false
		}
		seen := map[string]bool{}
		for _, g := range got {
			seen[g] = true
		}
		for _, w := range want {
			if !seen[w] {
				return false
			}
		}
		return true
	}
	if got, ok := read(p1); !ok || !same(got.docs, d1, d2) || got.released != nil || got.closes != nil {
		t.Errorf("P1 %+v %v: want the draft's list [d1 d2], not released", got, ok)
	}
	if got, ok := read(p2); !ok || !same(got.released, d3, d4) {
		t.Errorf("P2 released %v: want exactly issue 1's [d3 d4]", got.released)
	}
	if got, _ := read(p2); !same(got.docs, d1) {
		t.Errorf("P2 list %v: want the newest issue's [d1]", got.docs)
	}
	syd, _ := time.LoadLocation("Australia/Sydney")
	if got, ok := read(p3); !ok || got.questions == nil || *got.questions != "2099-01-05" || got.closes == nil ||
		got.closes.In(syd).Format("2006-01-02 15:04") != "2099-01-12 17:00" || !got.closesSet || len(got.docs) != 0 {
		t.Errorf("P3 %+v %v", got, ok)
	}
	if got, _ := read(p4); got.closes != nil || !got.closesSet {
		t.Errorf("P4 %+v: a cleared closing stays cleared", got)
	}
	if _, ok := read(p5); ok {
		t.Error("P5 is retired and has a tender row")
	}
	if got, ok := read(p6); !ok || !same(got.docs, d2) || got.closes == nil || got.closes.In(syd).Format("2006-01-02") != "2099-03-03" || got.questions == nil || *got.questions != "2099-02-20" {
		t.Errorf("P6 %+v %v: want the issue's list and closing", got, ok)
	}
	if got, ok := read(p7); !ok || got.closes != nil || got.closesSet {
		t.Errorf("P7 %+v %v: a past closing is not carried", got, ok)
	}
	if got, ok := read(p8); !ok || !same(got.docs, d4) {
		t.Errorf("P8 %+v %v: an empty saved transmittal falls back to the issue's [d4]", got.docs, ok)
	}
	if got, ok := read(p9); !ok || !same(got.released, d1, d2, d3) {
		t.Errorf("P9 released %v: want the union of the issues before Release [d1 d2 d3]", got.released)
	}
	if got, ok := read(p10); !ok || got.released != nil {
		t.Errorf("P10 released %v: no issue before Release leaves it NULL", got.released)
	}
	if got, ok := read(p11); !ok || !same(got.docs, d2) {
		t.Errorf("P11 %v: want the issued RFT's [d2], not the unissued draft's", got.docs)
	}
	if _, ok := read(p12); ok {
		t.Error("P12 is a combined member and has a tender row")
	}
	// Running it again changes nothing.
	run(assembly[strings.Index(assembly, "-- 1."):])
	if got, _ := read(p2); !same(got.released, d3, d4) {
		t.Errorf("P2 after a second run %v", got.released)
	}
}
