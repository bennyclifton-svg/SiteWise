package knowledge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Correspondence types (knowledge/correspondence/types.yaml): each type's
// words. Go keeps the kinds and every rule (internal/delivery); this file
// holds the guidance a person reads in each field and the standard wording
// of each result, to keep or type over.

// CorrespondenceType is one type's words as the file records them.
type CorrespondenceType struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Plural string `json:"plural"`
	// Period says the default response period in words. It is SiteWise's
	// own, never a contract's.
	Period   string                 `json:"period"`
	Guidance map[string]string      `json:"guidance"`
	Results  []CorrespondenceResult `json:"results"`
}

// CorrespondenceResult is one result a formal response may decide, with its
// standard wording.
type CorrespondenceResult struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Words string `json:"words"`
}

// CorrespondenceTypes are every type in file order.
func (c *Catalog) CorrespondenceTypes() []CorrespondenceType {
	return append([]CorrespondenceType(nil), c.correspondence...)
}

// correspondenceResults are the results Go's rules know for each kind
// (internal/delivery). The file may word them; it may not add one.
var correspondenceResults = map[string][]string{
	"rfi":             {"answered", "more_information"},
	"letter":          {"answered"},
	"eot_claim":       {"granted", "granted_in_part", "rejected", "more_information"},
	"variation_claim": {"approved", "rejected", "more_information"},
	"delay_notice":    {},
	"instruction":     {},
}

// loadCorrespondence reads the file when it exists. Like the contracts
// file it is not hashed into the catalogue's version: no profile, report
// or Program reads it.
func (c *Catalog) loadCorrespondence(root string) error {
	path := filepath.Join(root, "correspondence", "types.yaml")
	if ok, err := exists(path); !ok {
		return err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	types, err := parseCorrespondenceTypes(body)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	c.correspondence = types
	return nil
}

func parseCorrespondenceTypes(body []byte) ([]CorrespondenceType, error) {
	var file struct {
		Version int    `yaml:"version"`
		Status  string `yaml:"status"`
		Types   []struct {
			Kind     string            `yaml:"kind"`
			Label    string            `yaml:"label"`
			Plural   string            `yaml:"plural"`
			Period   string            `yaml:"period"`
			Guidance map[string]string `yaml:"guidance"`
			Results  []struct {
				ID    string `yaml:"id"`
				Label string `yaml:"label"`
				Words string `yaml:"words"`
			} `yaml:"results"`
		} `yaml:"types"`
	}
	if err := yaml.Unmarshal(body, &file); err != nil {
		return nil, err
	}
	if file.Version != 1 || (file.Status != "draft" && file.Status != "reviewed") {
		return nil, fmt.Errorf("needs version 1 and status draft or reviewed")
	}
	seen := map[string]bool{}
	var out []CorrespondenceType
	for _, t := range file.Types {
		allowed, known := correspondenceResults[t.Kind]
		if !known || seen[t.Kind] {
			return nil, fmt.Errorf("type %q is unknown or listed twice", t.Kind)
		}
		seen[t.Kind] = true
		if strings.TrimSpace(t.Label) == "" || strings.TrimSpace(t.Plural) == "" || strings.TrimSpace(t.Period) == "" {
			return nil, fmt.Errorf("type %q needs a label, a plural and its period in words", t.Kind)
		}
		ct := CorrespondenceType{Kind: t.Kind, Label: t.Label, Plural: t.Plural, Period: t.Period, Guidance: map[string]string{}, Results: []CorrespondenceResult{}}
		for field, line := range t.Guidance {
			if strings.TrimSpace(line) == "" || len(line) > 200 {
				return nil, fmt.Errorf("type %q: guidance for %q is one line of at most 200 characters", t.Kind, field)
			}
			ct.Guidance[field] = line
		}
		results := map[string]bool{}
		for _, r := range t.Results {
			ok := false
			for _, id := range allowed {
				ok = ok || id == r.ID
			}
			if !ok || results[r.ID] || strings.TrimSpace(r.Label) == "" {
				return nil, fmt.Errorf("type %q: result %q is not one Go's rules know, is listed twice, or has no label", t.Kind, r.ID)
			}
			results[r.ID] = true
			ct.Results = append(ct.Results, CorrespondenceResult{ID: r.ID, Label: r.Label, Words: r.Words})
		}
		if len(results) != len(allowed) {
			return nil, fmt.Errorf("type %q lists %d results; Go's rules know %d", t.Kind, len(results), len(allowed))
		}
		out = append(out, ct)
	}
	if len(seen) != len(correspondenceResults) {
		return nil, fmt.Errorf("every correspondence type needs a row")
	}
	return out, nil
}
