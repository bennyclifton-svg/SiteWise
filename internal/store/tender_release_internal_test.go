package store

import (
	"errors"
	"testing"
)

// Release trusts nothing the handler built: each message must be this
// project's and this package's, To its own firm alone, naming no other.
func TestCheckReleaseSet(t *testing.T) {
	const project, pkg = "p", "k"
	emails := map[string]string{"a": "a@firm.example", "b": "b@firm.example"}
	hash := make([]byte, 32)
	good := func() ReleaseInput {
		return ReleaseInput{
			Firms: []ReleaseFirm{{FirmID: "a", TokenHash: hash}, {FirmID: "b", TokenHash: hash}},
			Messages: []Outbound{
				{ProjectID: project, PackageID: pkg, FirmID: "a", To: []string{"a@firm.example"}, Cc: []string{"pm@host.example"}, Body: "Dear A"},
				{ProjectID: project, PackageID: pkg, FirmID: "b", To: []string{"B@Firm.example"}, Body: "Dear B"},
			}}
	}
	if err := checkReleaseSet(project, pkg, emails, good()); err != nil {
		t.Fatalf("a good set: %v", err)
	}
	for name, change := range map[string]func(*ReleaseInput){
		"another package":     func(in *ReleaseInput) { in.Messages[0].PackageID = "other" },
		"another project":     func(in *ReleaseInput) { in.Messages[1].ProjectID = "other" },
		"another firm's To":   func(in *ReleaseInput) { in.Messages[0].To = []string{"b@firm.example"} },
		"two addresses in To": func(in *ReleaseInput) { in.Messages[0].To = append(in.Messages[0].To, "x@y.example") },
		"Cc another firm":     func(in *ReleaseInput) { in.Messages[0].Cc = []string{"b@firm.example"} },
		"body names another":  func(in *ReleaseInput) { in.Messages[1].Body = "Copy to a@firm.example" },
		"a firm left out":     func(in *ReleaseInput) { in.Messages = in.Messages[:1] },
		"a short hash":        func(in *ReleaseInput) { in.Firms[0].TokenHash = []byte{1} },
	} {
		in := good()
		change(&in)
		if err := checkReleaseSet(project, pkg, emails, in); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
