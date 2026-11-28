package rfp

import (
	"encoding/json"
	"testing"

	"sitewise/internal/knowledge"
	"sitewise/internal/reports"
)

// F56 (testing/synthetic/FINDINGS.md): the default transmittal listed every
// filed document, other consultants' fee proposals with their prices too.
// It is the drawings and reports only; the register count still sees all.
func TestDefaultTransmittalLeavesOutCommercialDocuments(t *testing.T) {
	row := func(id, name string, commercial bool) reports.BriefValue {
		src := map[string]any{"document_id": id, "filename": name, "document_number": id, "revision": "A", "kind": "drawing"}
		if commercial {
			src["kind"], src["commercial"] = "commercial", true
		}
		basis, _ := json.Marshal(map[string]any{"sources": []any{src}})
		return reports.BriefValue{ID: id, Label: "Document revision", Basis: basis}
	}
	s := arthurSnapshot()
	s.Documents = []reports.BriefValue{row("A-101", "Site plan.pdf", false), row("FP-1", "Geotech fee proposal.pdf", true), row("S-001", "Structure.pdf", false)}
	d := Drivers(s, knowledge.RFPSkeleton{})
	if len(d.DocumentSchedule) != 2 || d.DocumentSchedule[0].ID != "A-101" || d.DocumentSchedule[1].ID != "S-001" || d.Documents != 3 {
		t.Fatalf("schedule %+v, %d documents", d.DocumentSchedule, d.Documents)
	}
}
