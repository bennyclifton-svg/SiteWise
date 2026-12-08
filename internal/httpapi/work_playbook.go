package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Playbooks (docs/plans/2026-12-08-work-runs.md, section 5): one file per
// kind of run, knowledge/playbooks/<kind>.md, and discipline notes for an
// RFP or RFT, knowledge/playbooks/rfp/<name>.md, each naming the
// disciplines it is for. Each starts with front matter (status: draft
// until the owner reviews it, and kind). They are read once at start, and
// a file that breaks the rules stops the server from starting runs, as
// tools/check_knowledge.py fails the build.

// workKinds are the kinds of run, each with its playbook.
var workKinds = []string{"rfp_tailor", "respond", "cost_tailor", "program_tailor", "review"}

// maxPlaybook bounds one playbook's words.
const maxPlaybook = 20000

// playbooks are the loaded files: one per kind, and the discipline notes
// by discipline id.
type playbooks struct {
	kinds       map[string]string
	disciplines map[string]string
}

type playbookFront struct {
	Status      string   `yaml:"status"`
	Kind        string   `yaml:"kind"`
	Disciplines []string `yaml:"discipline_ids"`
}

// loadPlaybooks reads dir. Every kind must have its file.
func loadPlaybooks(dir string) (playbooks, error) {
	p := playbooks{kinds: map[string]string{}, disciplines: map[string]string{}}
	for _, kind := range workKinds {
		front, body, err := readPlaybook(filepath.Join(dir, kind+".md"))
		if err != nil {
			return playbooks{}, err
		}
		if front.Kind != kind {
			return playbooks{}, fmt.Errorf("playbook %s.md: kind is %q", kind, front.Kind)
		}
		p.kinds[kind] = body
	}
	notes, err := filepath.Glob(filepath.Join(dir, "rfp", "*.md"))
	if err != nil {
		return playbooks{}, err
	}
	sort.Strings(notes)
	for _, path := range notes {
		front, body, err := readPlaybook(path)
		if err != nil {
			return playbooks{}, err
		}
		if front.Kind != "rfp_discipline" || len(front.Disciplines) == 0 {
			return playbooks{}, fmt.Errorf("playbook %s: kind rfp_discipline with discipline_ids", filepath.Base(path))
		}
		for _, id := range front.Disciplines {
			if _, dup := p.disciplines[id]; dup {
				return playbooks{}, fmt.Errorf("playbook %s: discipline %s has two notes", filepath.Base(path), id)
			}
			p.disciplines[id] = body
		}
	}
	return p, nil
}

// readPlaybook splits a file into its front matter and its words.
func readPlaybook(path string) (playbookFront, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return playbookFront{}, "", err
	}
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(raw, []byte("---\n"))
	if !ok {
		return playbookFront{}, "", fmt.Errorf("playbook %s: no front matter", filepath.Base(path))
	}
	head, body, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return playbookFront{}, "", fmt.Errorf("playbook %s: front matter not closed", filepath.Base(path))
	}
	var front playbookFront
	if err := yaml.Unmarshal(head, &front); err != nil {
		return playbookFront{}, "", fmt.Errorf("playbook %s: %v", filepath.Base(path), err)
	}
	if !slices.Contains([]string{"draft", "reviewed"}, front.Status) {
		return playbookFront{}, "", fmt.Errorf("playbook %s: status is draft or reviewed", filepath.Base(path))
	}
	text := strings.TrimSpace(string(body))
	if text == "" || len(text) > maxPlaybook {
		return playbookFront{}, "", fmt.Errorf("playbook %s: words of 1 to %d characters", filepath.Base(path), maxPlaybook)
	}
	return front, text, nil
}

var errNoPlaybook = errors.New("no playbook for this kind of run")

// forRun is the system text a run adds after chat's prompt: its kind's
// playbook, the discipline's notes for an RFP, and the org's standing
// notes, marked as the PM's own words.
func (p playbooks) forRun(kind, discipline, notes string) (string, error) {
	body, ok := p.kinds[kind]
	if !ok {
		return "", errNoPlaybook
	}
	var b strings.Builder
	b.WriteString("\n\n# This work\n\nYou are working ahead for the project manager, in the background: no one is watching this turn. Do the whole task, then stop. The rules above still hold in full.\n\n")
	b.WriteString(body)
	if d := p.disciplines[discipline]; d != "" && kind == "rfp_tailor" {
		b.WriteString("\n\n# Notes for this discipline\n\n" + d)
	}
	if notes = strings.TrimSpace(notes); notes != "" {
		b.WriteString("\n\n# The organisation's standing notes\n\nThese are the project manager's own words for every piece of work. Follow them where they do not break the rules above.\n\n<standing_notes>\n" + notes + "\n</standing_notes>")
	}
	return b.String(), nil
}
