package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The repository's playbooks load, and a run's system text carries its
// kind's playbook, the discipline's notes only on an RFP, and the
// organisation's notes marked as the PM's own words.
func TestPlaybooksLoadAndCompose(t *testing.T) {
	books, err := loadPlaybooks(filepath.Join("..", "..", "knowledge", "playbooks"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"consultant.architect", "consultant.structural", "trade.main_works"} {
		if books.disciplines[d] == "" {
			t.Fatalf("no notes for %s", d)
		}
	}
	text, err := books.forRun("rfp_tailor", "consultant.structural", "Always say G'day.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, books.kinds["rfp_tailor"]) || !strings.Contains(text, books.disciplines["consultant.structural"]) ||
		!strings.Contains(text, "<standing_notes>\nAlways say G'day.\n</standing_notes>") {
		t.Fatalf("rfp text missing a part:\n%s", text)
	}
	text, _ = books.forRun("review", "consultant.structural", "")
	if strings.Contains(text, books.disciplines["consultant.structural"]) || strings.Contains(text, "standing_notes") {
		t.Fatal("a review carries no discipline notes and blank notes add nothing")
	}
	if _, err := books.forRun("unknown", "", ""); err != errNoPlaybook {
		t.Fatalf("unknown kind: %v", err)
	}
}

// A directory that breaks the rules does not load, so the server leaves runs
// off rather than running with half a playbook.
func TestPlaybookLoaderRefuses(t *testing.T) {
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	good := func(dir string) {
		for _, k := range workKinds {
			write(dir, k+".md", "---\r\nstatus: draft\r\nkind: "+k+"\r\n---\r\nWords.\r\n")
		}
	}
	cases := map[string]func(dir string){
		"missing kind": func(dir string) { good(dir); os.Remove(filepath.Join(dir, "review.md")) },
		"wrong kind": func(dir string) {
			good(dir)
			write(dir, "respond.md", "---\nstatus: draft\nkind: review\n---\nWords.\n")
		},
		"bad status": func(dir string) {
			good(dir)
			write(dir, "respond.md", "---\nstatus: final\nkind: respond\n---\nWords.\n")
		},
		"no words": func(dir string) { good(dir); write(dir, "respond.md", "---\nstatus: draft\nkind: respond\n---\n  \n") },
		"too long": func(dir string) {
			good(dir)
			write(dir, "respond.md", "---\nstatus: draft\nkind: respond\n---\n"+strings.Repeat("x", maxPlaybook+1))
		},
		"notes with no discipline": func(dir string) {
			good(dir)
			write(dir, "rfp/x.md", "---\nstatus: draft\nkind: rfp_discipline\n---\nWords.\n")
		},
		"two notes for one discipline": func(dir string) {
			good(dir)
			write(dir, "rfp/a.md", "---\nstatus: draft\nkind: rfp_discipline\ndiscipline_ids: [consultant.x]\n---\nA.\n")
			write(dir, "rfp/b.md", "---\nstatus: draft\nkind: rfp_discipline\ndiscipline_ids: [consultant.x]\n---\nB.\n")
		},
	}
	dir := t.TempDir()
	good(dir)
	if _, err := loadPlaybooks(dir); err != nil {
		t.Fatalf("a good directory with CRLF endings: %v", err)
	}
	for name, setup := range cases {
		dir := t.TempDir()
		setup(dir)
		if _, err := loadPlaybooks(dir); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}
