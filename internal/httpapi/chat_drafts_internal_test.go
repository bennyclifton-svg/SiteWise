package httpapi

import (
	"slices"
	"testing"
)

// Every dialog chat may open is in the view tool's dialog enum, respond
// included, and the enum names no dialog chat cannot open.
func TestViewDialogEnum(t *testing.T) {
	var enum []string
	for _, tool := range chatTools() {
		if tool.Name != "view" {
			continue
		}
		props := tool.Schema["properties"].(map[string]any)
		dialog := props["dialog"].(map[string]any)
		enum = dialog["enum"].([]string)
	}
	if !slices.Contains(enum, "respond") {
		t.Fatalf("view dialog enum lacks respond: %v", enum)
	}
	for name := range viewDialogs {
		if !slices.Contains(enum, name) {
			t.Errorf("viewDialogs has %q, the enum does not", name)
		}
	}
	for _, name := range enum {
		if _, ok := viewDialogs[name]; !ok {
			t.Errorf("the enum has %q, viewDialogs does not", name)
		}
	}
}
