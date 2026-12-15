package engine

import (
	"strings"
	"testing"
)

// These tests lock in the "response first, chrome one click away" layout of
// AssistantResponse.ToHTML(): the summary / prose the user actually asked for
// renders first, the results *table* stays visible (it is the data), and the
// chrome around it — the SQL/CSV toolbar and the intermediate exploration steps
// — is collapsed behind a single "View details" expander.

func toHTMLResult() *QueryResult {
	return &QueryResult{
		Columns:  []string{"name", "total"},
		Rows:     [][]interface{}{{"widgets", 3}},
		RowCount: 244,
	}
}

// tableOutsideDetails reports whether the results <table> renders outside the
// "View details" expander, i.e. is visible to the user. The expander always
// follows the table, so "outside" means "before it".
func tableOutsideDetails(out string) bool {
	table := strings.Index(out, "<table")
	if table < 0 {
		return true
	}
	details := strings.Index(out, `<details class="results-details"`)
	return details < 0 || table < details
}

func toHTMLStrPtr(s string) *string { return &s }

func TestToHTMLSummaryOnTopDetailsCollapsed(t *testing.T) {
	r := &AssistantResponse{
		Summary: toHTMLStrPtr("Revenue rose 12%."),
		SQL:     "SELECT 1",
		Result:  toHTMLResult(),
	}
	out := r.ToHTML()

	if !strings.HasPrefix(out, "<div class=\"markdown-content\">") {
		t.Fatalf("summary should render first, got:\n%s", out)
	}
	if !strings.Contains(out, "View details (244 rows)") {
		t.Fatalf("expected a collapsed details expander, got:\n%s", out)
	}
	details := strings.Index(out, "<details class=\"results-details\"")
	toolbar := strings.Index(out, "results-toolbar")
	if details < 0 || toolbar < details {
		t.Fatalf("the SQL/CSV toolbar must sit inside the expander, got:\n%s", out)
	}
	if !tableOutsideDetails(out) {
		t.Fatalf("the results table itself must stay visible, got:\n%s", out)
	}
}

func TestToHTMLExplanationOnTopWithNestedDetails(t *testing.T) {
	r := &AssistantResponse{
		Explanation:     "Here are the totals.",
		SQL:             "SELECT 1",
		Result:          toHTMLResult(),
		ExplorationHTML: `<details class="explore-block">steps</details>`,
	}
	out := r.ToHTML()

	details := strings.Index(out, "<details class=\"results-details\"")
	prose := strings.Index(out, "Here are the totals.")
	explore := strings.Index(out, "explore-block")

	if details < 0 {
		t.Fatalf("expected a details expander, got:\n%s", out)
	}
	if prose < 0 || prose > details {
		t.Fatalf("prose response must render above the expander, got:\n%s", out)
	}
	if explore < details {
		t.Fatalf("intermediate steps must be tucked inside the expander, got:\n%s", out)
	}
	if !tableOutsideDetails(out) {
		t.Fatalf("the results table must stay visible, got:\n%s", out)
	}
}

func TestToHTMLTableVisibleToolbarCollapsed(t *testing.T) {
	// Even when the table is all there is, the data stays visible and only the
	// chrome collapses — so every response reads the same way.
	r := &AssistantResponse{SQL: "SELECT 1", Result: toHTMLResult()}
	out := r.ToHTML()

	if !strings.Contains(out, "View details (244 rows)") {
		t.Fatalf("expected a collapsed chrome expander, got:\n%s", out)
	}
	details := strings.Index(out, "<details class=\"results-details\"")
	toolbar := strings.Index(out, "results-toolbar")
	if details < 0 || toolbar < details {
		t.Fatalf("toolbar must sit inside the expander, got:\n%s", out)
	}
	if !tableOutsideDetails(out) {
		t.Fatalf("the results table must stay visible, got:\n%s", out)
	}
}

func TestToHTMLChartMovesSummaryInside(t *testing.T) {
	r := &AssistantResponse{
		Summary:  toHTMLStrPtr("Chart summary."),
		SQL:      "SELECT 1",
		Result:   toHTMLResult(),
		HasChart: true,
	}
	out := r.ToHTML()

	if strings.HasPrefix(out, "<div class=\"markdown-content\">") {
		t.Fatalf("chart is the answer; summary must move inside the expander, got:\n%s", out)
	}
	details := strings.Index(out, "<details class=\"results-details\"")
	summary := strings.Index(out, "Chart summary.")
	if details < 0 || summary < details {
		t.Fatalf("summary should be inside the details for charts, got:\n%s", out)
	}
	if !tableOutsideDetails(out) {
		t.Fatalf("the results table must stay visible, got:\n%s", out)
	}
}

func TestToHTMLRespondPathExplorationCollapsed(t *testing.T) {
	// The respond path (prose, no table) must also tuck its intermediate steps
	// behind the expander rather than showing them below the answer.
	r := &AssistantResponse{
		Explanation:     "Here is a story.",
		ExplorationHTML: `<details class="explore-block">steps</details>`,
	}
	out := r.ToHTML()

	prose := strings.Index(out, "Here is a story.")
	details := strings.Index(out, "<details class=\"results-details\"")
	explore := strings.Index(out, "explore-block")
	if !strings.Contains(out, "View details") || details < 0 {
		t.Fatalf("intermediate steps should be behind a View details expander, got:\n%s", out)
	}
	if prose < 0 || prose > details || explore < details {
		t.Fatalf("expected prose, then steps inside the expander, got:\n%s", out)
	}
}
