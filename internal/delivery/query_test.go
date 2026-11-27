package delivery

import (
	"encoding/json"
	"testing"

	"sitewise/internal/program"
)

func TestQueryDue(t *testing.T) {
	monday := "2026-11-30"
	cases := []struct {
		name           string
		asked          *string
		days           int
		questionsClose string
		want, basis    string
	}{
		{"the period, with no questions close", &monday, 5, "", "2026-12-07", DueByPeriod},
		{"questions close later than the period", &monday, 5, "2026-12-10", "2026-12-07", DueByPeriod},
		{"questions close on the period's day", &monday, 5, "2026-12-07", "2026-12-07", DueByPeriod},
		{"questions close earlier", &monday, 5, "2026-12-02", "2026-12-02", DueByQuestionsClose},
		{"questions close the day it was asked", &monday, 5, "2026-11-30", "2026-11-30", DueByQuestionsClose},
		{"questions closed before it was asked", &monday, 5, "2026-11-27", "2026-12-07", DueByPeriod},
		{"the project's own period", &monday, 2, "2026-12-10", "2026-12-02", DueByPeriod},
		{"no day asked", nil, 5, "2026-12-02", "", ""},
	}
	for _, c := range cases {
		got, basis := QueryDue(program.Calendar{}, c.asked, c.days, c.questionsClose)
		switch {
		case c.want == "" && (got != nil || basis != ""):
			t.Errorf("%s: due %v %q, want none", c.name, got, basis)
		case c.want != "" && (got == nil || *got != c.want || basis != c.basis):
			t.Errorf("%s: due %v %q, want %s %s", c.name, got, basis, c.want, c.basis)
		}
	}
}

func TestTenderQueryRules(t *testing.T) {
	day := "2026-11-30"
	pkg := "11111111-1111-4111-8111-111111111111"
	query := func(status string, d TenderQueryDetails) error {
		if d.Question == "" {
			d.Question = "Is scaffold by others?"
		}
		if d.AskedVia == "" {
			d.AskedVia = AskedViaTyped
		}
		d.AskedOn = &day
		raw, _ := json.Marshal(d)
		return Validate(Content{Kind: KindTenderQuery, Title: "Is scaffold by others?", Status: status, PackageID: pkg, Details: raw})
	}
	if Prefix(KindTenderQuery) != "TQ" || Label(KindTenderQuery, 3) != "TQ-3" || !Numbered(KindTenderQuery) {
		t.Fatal("a tender query is numbered TQ-n")
	}
	ok := []struct {
		status string
		d      TenderQueryDetails
	}{
		{"open", TenderQueryDetails{}},
		{"withdrawn", TenderQueryDetails{}},
		{"open", TenderQueryDetails{Private: true, PrivateReason: "Its own product"}},
		{"answered", TenderQueryDetails{Private: true, PrivateReason: "Its own product"}},
		{"answered", TenderQueryDetails{AnsweredIn: pkg}},
	}
	for _, c := range ok {
		if err := query(c.status, c.d); err != nil {
			t.Errorf("%s %+v refused: %v", c.status, c.d, err)
		}
	}
	bad := []struct {
		status string
		d      TenderQueryDetails
	}{
		{"answered", TenderQueryDetails{}},                                                   // answered by nothing
		{"closed", TenderQueryDetails{}},                                                     // not a query's status
		{"open", TenderQueryDetails{Private: true}},                                          // private with no reason
		{"open", TenderQueryDetails{PrivateReason: "A reason alone"}},                        // a reason, not private
		{"answered", TenderQueryDetails{Private: true, PrivateReason: "x", AnsweredIn: pkg}}, // private and in an addendum
		{"open", TenderQueryDetails{AskedVia: "email"}},                                      // not a way it comes yet
		{"open", TenderQueryDetails{FirmID: "not-a-uuid"}},
	}
	for _, c := range bad {
		if err := query(c.status, c.d); err == nil {
			t.Errorf("%s %+v accepted", c.status, c.d)
		}
	}
	long := make([]rune, QueryQuestionMax+1)
	for i := range long {
		long[i] = 'x'
	}
	if query("open", TenderQueryDetails{Question: string(long)}) == nil {
		t.Error("a question over the limit accepted")
	}
	raw, _ := json.Marshal(TenderQueryDetails{Question: "Q", AskedVia: AskedViaTyped})
	if Validate(Content{Kind: KindTenderQuery, Title: "Q", Status: "open", Details: raw}) == nil {
		t.Error("a query with no package accepted")
	}
	open := Content{Kind: KindTenderQuery, Status: "open"}
	if With(open) != "You" || !Open(KindTenderQuery, "open") || Open(KindTenderQuery, "answered") || Open(KindTenderQuery, "withdrawn") {
		t.Error("an open query is with the PM; answered and withdrawn are closed")
	}
	if got := QueryTitle("  Is the scaffold\tby   others?\nSee A-401."); got != "Is the scaffold by others?" {
		t.Errorf("title %q", got)
	}
	if got := []rune(QueryTitle(string(long))); len(got) > 120 {
		t.Errorf("title of %d characters", len(got))
	}
}
