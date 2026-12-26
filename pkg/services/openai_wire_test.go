package services

import (
	"encoding/json"
	"strings"
	"testing"

	"YourQL/pkg/engine"
)

// A tool-role message whose content is empty must still be serialised with a
// string "content" — some OpenAI-compatible providers reject the request
// otherwise ("text content parts must carry a string \"text\"").
func TestOpenAIWireToolMessageAlwaysHasContent(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "system", Content: "sys"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c1", Function: ToolCallFunction{Name: "render_chart", Arguments: "{}"}}}},
		{Role: "tool", ToolCallID: "c1", Name: "render_chart", Content: ""},
		{Role: "user", Content: "hi"},
	}

	wire := toOpenAIWireMessages(msgs)
	if len(wire) != len(msgs) {
		t.Fatalf("got %d wire messages, want %d", len(wire), len(msgs))
	}
	if wire[2].Content != engine.EmptyToolResult {
		t.Fatalf("tool content = %q, want %q", wire[2].Content, engine.EmptyToolResult)
	}

	b, err := json.Marshal(wire[2])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(b), `"content":"`) {
		t.Fatalf("tool message serialised without a content string: %s", b)
	}
}

// The local/OpenAI-map transport must apply the same guarantee.
func TestToOpenAIMessagesToolContentNonEmpty(t *testing.T) {
	out := toOpenAIMessages([]ChatMessage{
		{Role: "tool", ToolCallID: "c1", Name: "render_chart", Content: ""},
		{Role: "assistant", Content: ""},
	})
	if out[0]["content"] != engine.EmptyToolResult {
		t.Fatalf("tool content = %q, want %q", out[0]["content"], engine.EmptyToolResult)
	}
	// Non-tool roles are untouched.
	if out[1]["content"] != "" {
		t.Fatalf("assistant content = %q, want empty", out[1]["content"])
	}
}
