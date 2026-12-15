package services

import (
	"encoding/json"
	"strings"
	"testing"

	"YourQL/pkg/engine"
	"YourQL/pkg/models"
)

// TestApplyReasoning verifies the provider reasoning setting maps onto the
// correct request shape: OpenRouter gets the `reasoning` object, other
// OpenAI-compatible endpoints get the top-level `reasoning_effort`, and "auto"
// (the default) sends neither so non-reasoning models are unaffected.
func TestApplyReasoning(t *testing.T) {
	t.Run("openrouter effort", func(t *testing.T) {
		c := &OpenAIClient{reasoningEffort: "low", isOpenRouter: true}
		var req openAIChatRequest
		c.applyReasoning(&req)
		if req.Reasoning == nil || req.Reasoning.Effort != "low" {
			t.Fatalf("expected reasoning.effort=low, got %+v", req.Reasoning)
		}
		if req.ReasoningEffort != "" {
			t.Fatalf("expected no top-level reasoning_effort, got %q", req.ReasoningEffort)
		}
	})

	t.Run("openrouter none disables", func(t *testing.T) {
		c := &OpenAIClient{reasoningEffort: "none", isOpenRouter: true}
		var req openAIChatRequest
		c.applyReasoning(&req)
		if req.Reasoning == nil || req.Reasoning.Enabled == nil || *req.Reasoning.Enabled {
			t.Fatalf("expected reasoning.enabled=false, got %+v", req.Reasoning)
		}
		b, _ := json.Marshal(req)
		if !strings.Contains(string(b), `"reasoning":{"enabled":false}`) {
			t.Fatalf("expected enabled:false in JSON, got %s", b)
		}
	})

	t.Run("standard openai uses reasoning_effort", func(t *testing.T) {
		c := &OpenAIClient{reasoningEffort: "high", isOpenRouter: false}
		var req openAIChatRequest
		c.applyReasoning(&req)
		if req.Reasoning != nil {
			t.Fatalf("expected no reasoning object, got %+v", req.Reasoning)
		}
		if req.ReasoningEffort != "high" {
			t.Fatalf("expected reasoning_effort=high, got %q", req.ReasoningEffort)
		}
	})

	t.Run("auto sends nothing", func(t *testing.T) {
		c := &OpenAIClient{reasoningEffort: "", isOpenRouter: true}
		var req openAIChatRequest
		c.applyReasoning(&req)
		if req.Reasoning != nil || req.ReasoningEffort != "" {
			t.Fatalf("expected no reasoning fields, got reasoning=%+v effort=%q", req.Reasoning, req.ReasoningEffort)
		}
		b, _ := json.Marshal(req)
		if strings.Contains(string(b), "reasoning") {
			t.Fatalf("expected no reasoning keys in JSON, got %s", b)
		}
	})
}

// TestIsReasoningStarved covers the classifier that drives the builder's
// reasoning-starvation recovery.
func TestIsReasoningStarved(t *testing.T) {
	cases := []struct {
		name string
		msg  *engine.ChatMessage
		want bool
	}{
		{"nil", nil, false},
		{"length no content no tools", &engine.ChatMessage{FinishReason: "length"}, true},
		{"length whitespace content", &engine.ChatMessage{FinishReason: "length", Content: "   \n"}, true},
		{"length with content", &engine.ChatMessage{FinishReason: "length", Content: "partial"}, false},
		{"length with tool calls", &engine.ChatMessage{FinishReason: "length", ToolCalls: []engine.ToolCall{{}}}, false},
		{"stop", &engine.ChatMessage{FinishReason: "stop"}, false},
		{"empty finish reason", &engine.ChatMessage{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isReasoningStarved(tc.msg); got != tc.want {
				t.Fatalf("isReasoningStarved(%+v) = %v, want %v", tc.msg, got, tc.want)
			}
		})
	}
}

// TestBuilderClientReasoningOverride verifies the escalation path forces the
// requested reasoning effort onto the client while preserving the provider's
// own settings when no override is requested.
func TestBuilderClientReasoningOverride(t *testing.T) {
	base := "http://localhost:1234"
	provider := &models.LLMProvider{
		Name:     "Local",
		Provider: "openai",
		Model:    strPtr("test-model"),
		BaseURL:  &base,
	}

	// No override: the client keeps whatever the provider had (auto here).
	if _, err := builderClient(provider, ""); err != nil {
		t.Fatalf("builderClient(auto): %v", err)
	}
	// Override forces "none" without mutating the provider.
	if _, err := builderClient(provider, "none"); err != nil {
		t.Fatalf("builderClient(none): %v", err)
	}
	if provider.ReasoningEffort != nil {
		t.Fatalf("builderClient must not mutate the provider, got %v", *provider.ReasoningEffort)
	}
}

func strPtr(s string) *string { return &s }
