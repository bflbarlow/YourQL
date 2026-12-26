package engine

import "testing"

func TestToolResultTextFillsEmpty(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", EmptyToolResult},
		{"   \n\t", EmptyToolResult},
		{"Query returned 1 row(s).", "Query returned 1 row(s)."},
	}
	for _, c := range cases {
		if got := ToolResultText(c.in); got != c.want {
			t.Errorf("ToolResultText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A tool message with no text (e.g. render_chart) must still carry a non-empty
// string "content" when the transcript is replayed, otherwise the request is
// rejected by providers that validate content parts.
func TestBuildToolMessagesNeverAllowsEmptyToolContent(t *testing.T) {
	tr := ToolTranscript{Version: 1, Actions: []TranscriptAction{
		{Tool: "query_database", Arguments: `{"sql":"select 1"}`, ResultPreview: "Query returned 1 row(s)."},
		{Tool: "render_chart", Arguments: `{"chart_config":"{}"}`, ResultPreview: ""},
		{Tool: "respond_to_user", Arguments: `{"text":"done"}`},
	}}

	msgs := BuildToolMessages(tr)
	if len(msgs) == 0 {
		t.Fatal("BuildToolMessages returned no messages")
	}

	sawChart := false
	for i, m := range msgs {
		if m.Role == "tool" && m.Content == "" {
			t.Errorf("message %d (tool %q) has empty content", i, m.Name)
		}
		if m.Name == "render_chart" {
			sawChart = true
			if m.Content != EmptyToolResult {
				t.Errorf("render_chart content = %q, want %q", m.Content, EmptyToolResult)
			}
		}
	}
	if !sawChart {
		t.Error("render_chart tool message missing from replay")
	}
}
