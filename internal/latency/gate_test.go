package latency

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestPercentileNearestRank(t *testing.T) {
	samples := []int64{50, 10, 40, 20, 30}
	original := append([]int64(nil), samples...)

	cases := []struct {
		p    float64
		want int64
	}{
		{p: 0.5, want: 30}, // ceil(2.5)-1 = 2
		{p: 0.9, want: 50}, // ceil(4.5)-1 = 4
		{p: 1, want: 50},   // ceil(5)-1 = 4
	}
	for _, tc := range cases {
		got, err := Percentile(samples, tc.p)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("p=%v got %d want %d", tc.p, got, tc.want)
		}
	}
	for i := range samples {
		if samples[i] != original[i] {
			t.Fatal("percentile sorted the caller slice")
		}
	}
}

func TestPercentileEmpty(t *testing.T) {
	if _, err := Percentile(nil, 0.9); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Percentile([]int64{}, 0.5); err == nil {
		t.Fatal("expected error")
	}
}

func TestGateGoodMedianFailingP90(t *testing.T) {
	budgets := Budgets{
		MinSamples: 20,
		Paths: []PathBudget{{
			Name:  "whole_intake",
			P50US: 1_000,
			P90US: 2_000,
		}},
	}
	// 17 fast samples and 3 slow ones. p50 index is 9 (fast); p90 index is 17 (slow).
	samples := map[string][]int64{
		"whole_intake": append(repeat(100, 17), 50_000, 50_000, 50_000),
	}
	code, report := Gate(budgets, samples, true)
	if code == 0 {
		t.Fatalf("expected nonzero exit, report: %s", report)
	}
	if !bytes.Contains([]byte(report), []byte("p90")) {
		t.Fatalf("report should name the failing percentile: %s", report)
	}
}

func TestGateInsufficientSamples(t *testing.T) {
	budgets := Budgets{
		MinSamples: 20,
		Paths: []PathBudget{{
			Name:  "whole_intake",
			P50US: 1_000_000,
			P90US: 2_000_000,
		}},
	}
	code, _ := Gate(budgets, map[string][]int64{
		"whole_intake": repeat(100, 19),
	}, true)
	if code == 0 {
		t.Fatal("expected nonzero exit for insufficient samples")
	}
}

func TestGatePass(t *testing.T) {
	budgets := Budgets{
		MinSamples: 20,
		Paths: []PathBudget{{
			Name:  "whole_intake",
			P50US: 1_000,
			P90US: 2_000,
		}},
	}
	code, report := Gate(budgets, map[string][]int64{
		"whole_intake": repeat(100, 20),
	}, true)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, report)
	}
}

// D-37: a component budget is judged on the target VPS. Elsewhere an
// overrun is reported, never hidden, and does not fail; a user path still does.
func TestReleaseBudgetsReportOffTarget(t *testing.T) {
	budgets := Budgets{MinSamples: 20, Paths: []PathBudget{
		{Name: "deterministic_field_rules", P50US: 1_000, P90US: 1_000, Where: WhereRelease},
		{Name: "whole_intake", P50US: 1_000_000, P90US: 2_000_000},
	}}
	samples := map[string][]int64{"deterministic_field_rules": repeat(3_000, 20), "whole_intake": repeat(100, 20)}
	code, report := Gate(budgets, samples, false)
	if code != 0 || !strings.Contains(report, "deterministic_field_rules") || !strings.Contains(report, "judged on the target VPS") {
		t.Fatalf("off target: code %d report %q", code, report)
	}
	if code, _ := Gate(budgets, samples, true); code == 0 {
		t.Fatal("on the target VPS the component budget must gate")
	}
	samples["whole_intake"] = repeat(3_000_000, 20)
	if code, _ := Gate(budgets, samples, false); code == 0 {
		t.Fatal("a user path must gate on every host")
	}
}

func TestCommittedBudgets(t *testing.T) {
	path := filepath.Join("..", "..", "bench", "budgets.json")
	budgets, err := LoadBudgets(path)
	if err != nil {
		t.Fatal(err)
	}
	if budgets.MinSamples < 20 {
		t.Fatalf("min_samples = %d", budgets.MinSamples)
	}
	want := map[string][2]int64{
		"specification_read":        {100_000, 250_000},
		"specification_write":       {100_000, 250_000},
		"specification_issue":       {100_000, 250_000},
		"specification_export":      {100_000, 250_000},
		"invoice_intake":            {1_000_000, 2_000_000},
		"invoice_batch":             {2_500_000, 4_000_000},
		"invoices_read":             {150_000, 300_000},
		"invoice_write":             {50_000, 100_000},
		"invoice_export":            {1_000_000, 2_000_000},
		"proposal_read":             {3_000_000, 6_000_000},
		"price_table":               {150_000, 300_000},
		"submission_write":          {100_000, 250_000},
		"award_write":               {200_000, 500_000},
		"procurement_report":        {150_000, 300_000},
		"works_read":                {100_000, 250_000},
		"packages_read":             {100_000, 250_000},
		"package_scope_read":        {100_000, 250_000},
		"gap_check":                 {50_000, 150_000},
		"delivery_read":             {100_000, 250_000},
		"report_read":               {100_000, 250_000},
		"report_write":              {100_000, 250_000},
		"report_assemble":           {300_000, 1_000_000},
		"report_assemble_monthly":   {300_000, 1_000_000},
		"report_setting":            {100_000, 250_000},
		"report_fact":               {150_000, 400_000},
		"delivery_write":            {100_000, 250_000},
		"delivery_system_read":      {150_000, 300_000},
		"register_match":            {2_000_000, 4_000_000},
		"delivery_import":           {300_000, 1_000_000},
		"consent_read":              {5_000_000, 10_000_000},
		"package_scope_write":       {100_000, 250_000},
		"packages_write":            {100_000, 250_000},
		"packages_combine":          {100_000, 250_000},
		"works_write":               {100_000, 250_000},
		"proposals_read":            {100_000, 250_000},
		"proposals_accept":          {100_000, 250_000},
		"proposals_dismiss":         {100_000, 250_000},
		"proposals_undo":            {100_000, 250_000},
		"proposals_accept_delivery": {100_000, 250_000},
		"proposals_undo_delivery":   {100_000, 250_000},
		"costs_read":                {100_000, 250_000},
		"costs_contract_edit":       {100_000, 250_000},
		"costs_package_assign":      {100_000, 250_000},
		"costs_prepare":             {250_000, 500_000},
		"costs_prepare_noop":        {100_000, 250_000},
		"costs_delete":              {100_000, 250_000},
		"costs_bulk":                {100_000, 250_000},
		"costs_freeze":              {250_000, 500_000},
		"costs_accept_all":          {250_000, 500_000},
		"costs_write":               {100_000, 250_000},
		"works_split":               {100_000, 250_000},
		"works_retire":              {100_000, 250_000},
		"report_issue":              {100_000, 250_000},
		"report_export":             {100_000, 250_000},
		"identity_text_extraction":  {80_000, 250_000},
		"candidate_harvesting":      {5_000, 10_000},
		"deterministic_field_rules": {1_000, 1_000},
		"jev_admission_request":     {350_000, 800_000},
		"commit_sse_enqueue":        {5_000, 15_000},
		"whole_intake":              {1_000_000, 2_000_000},
		"visual_identity":           {10_000_000, 20_000_000},
		"project_document_list":     {50_000, 150_000},
		"field_correction":          {50_000, 150_000},
		"document_marks_read":       {50_000, 150_000},
		"document_marks_write":      {50_000, 150_000},
		"comments_copy":             {500_000, 1_000_000},
		"comments_send":             {2_000_000, 4_000_000},
		"project_invite_auth":       {100_000, 250_000},
		"account_auth":              {500_000, 1_000_000},
		"account_oauth_callback":    {1_000_000, 2_000_000},
		"health_speed":              {25_000, 100_000},
		"sse_reconnect":             {100_000, 250_000},
		"project_profile_read":      {50_000, 150_000},
		"profile_rebuild":           {100_000, 300_000},
		"profile_edit":              {50_000, 150_000},
		"accommodation_edit":        {50_000, 150_000},
		"spec_home_profile_edit":    {50_000, 150_000},
		"document_delete":           {500_000, 1_000_000},
		"project_delete":            {500_000, 1_000_000},
		"program_read":              {100_000, 250_000},
		"program_write":             {100_000, 250_000},
		"program_generate":          {300_000, 800_000},
		"program_export":            {1_000_000, 2_000_000},
		"program_import":            {3_000_000, 6_000_000},
		"stage_sync_write":          {100_000, 250_000},
		"tender_reconcile":          {100_000, 250_000},
		"change_undo":               {100_000, 250_000},
		"ops_apply":                 {100_000, 250_000},
		"chat_first_response":       {1_500_000, 3_000_000},
		"chat_simple_command":       {1_500_000, 3_000_000},
		"chat_screen_command":       {1_500_000, 3_000_000},
		"chat_document_answer":      {8_000_000, 20_000_000},
		"chat_tool_read":            {100_000, 250_000},
		"chat_pick":                 {350_000, 500_000},
		"chat_press_words":          {100_000, 250_000},
		"chat_brief":                {100_000, 250_000},
		"chat_brief_all":            {250_000, 600_000},
		"price_table_tender":        {150_000, 300_000},
		"tender_edit":               {100_000, 250_000},
		"procurement_invite":        {100000, 250000},
		"procurement_board":         {150000, 300000},
		"report_assemble_group":     {300000, 1000000},
		"price_table_group":         {150000, 300000},
		"stage_sync_write_group":    {100000, 250000},
		"award_write_group":         {200000, 500000},
		"billing_read":              {100000, 250000},
		"billing_session":           {800000, 1500000},
		"stripe_webhook":            {100000, 250000},
		"team":                      {100000, 250000},
		"guest_open":                {100000, 250000},
		"guest_question":            {100000, 250000},
		"mail_inbound_accept":       {300000, 1000000},
		"mail_read":                 {100000, 250000},
		"mail_decide":               {100000, 250000},
		"transmittal_send":          {100000, 250000},
		"tender_sheet":              {100000, 250000},
		"tender_release":            {200000, 500000},
		// Work runs (docs/plans/2026-12-08-work-runs.md).
		"work_run_queue":         {100000, 250000},
		"work_runs_read":         {100000, 250000},
		"work_pick":              {1000000, 2000000},
		"work_project_file":      {300000, 1000000},
		"work_run_rfp_tailor":    {180000000, 480000000},
		"work_run_respond":       {180000000, 480000000},
		"tender_edit_record":     {100000, 250000},
		"tender_addendum":        {200000, 500000},
		"tender_close_out":       {200000, 500000},
		"tender_record":          {100000, 250000},
		"mail_send":              {3000000, 10000000},
		"claim_intake":           {1_000_000, 2_000_000},
		"variations_read":        {100_000, 250_000},
		"schedule_read":          {100_000, 250_000},
		"breakdown_write":        {100_000, 250_000},
		"variation_write":        {100_000, 250_000},
		"claim_assess":           {100_000, 250_000},
		"payment_schedule_issue": {100_000, 250_000},
	}
	if len(budgets.Paths) != len(want) {
		t.Fatalf("paths = %d", len(budgets.Paths))
	}
	for _, pathBudget := range budgets.Paths {
		limits, ok := want[pathBudget.Name]
		if !ok {
			t.Fatalf("unexpected path %s", pathBudget.Name)
		}
		component := map[string]bool{"identity_text_extraction": true, "candidate_harvesting": true,
			"deterministic_field_rules": true, "jev_admission_request": true, "commit_sse_enqueue": true,
			// The one Jev call inside a chat question turn: a component of
			// chat_first_response, as jev_admission_request is of filing.
			"chat_pick": true}
		if (pathBudget.Where == WhereRelease) != component[pathBudget.Name] {
			t.Fatalf("%s where=%q: only component budgets are release-only (D-37)", pathBudget.Name, pathBudget.Where)
		}
		if pathBudget.P50US != limits[0] || pathBudget.P90US != limits[1] {
			t.Fatalf("%s = %d/%d", pathBudget.Name, pathBudget.P50US, pathBudget.P90US)
		}
	}
}

func TestSpecHomeEditsCannotHideBehindFasterAggregate(t *testing.T) {
	budgets, err := LoadBudgets(filepath.Join("..", "..", "bench", "budgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	samples := map[string][]int64{}
	for _, path := range budgets.Paths {
		for range budgets.MinSamples {
			samples[path.Name] = append(samples[path.Name], 1_000)
		}
	}
	// The pooled edit path is fast, while the complete saved workload is slow.
	samples["spec_home_profile_edit"] = make([]int64, budgets.MinSamples)
	for i := range samples["spec_home_profile_edit"] {
		samples["spec_home_profile_edit"][i] = 88_000
	}
	code, report := Gate(budgets, samples, false)
	if code != 1 || !strings.Contains(report, "spec_home_profile_edit: p50 88000us exceeds 50000us") {
		t.Fatalf("large workload escaped gate: code=%d %s", code, report)
	}
}

func TestRunGateMissingSamples(t *testing.T) {
	var stderr bytes.Buffer
	code := RunGate([]string{"-budgets", filepath.Join("..", "..", "bench", "budgets.json"), "-samples", filepath.Join(t.TempDir(), "missing.json")}, &stderr)
	if code == 0 {
		t.Fatal("missing samples must not exit 0")
	}
}

func repeat(v int64, n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = v
	}
	return out
}
