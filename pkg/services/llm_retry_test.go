package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"YourQL/pkg/engine"
)

func TestRetryableLLMError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"cancelled", context.Canceled, false},
		{"deadline", context.DeadlineExceeded, true},
		{"status429", fmt.Errorf("OpenAI API returned status 429: rate limit exceeded"), true},
		{"status503", fmt.Errorf("Anthropic API returned status 503: service unavailable"), true},
		{
			// The exact error the user hit: a gateway 400 wrapping an upstream 503.
			"gateway400_wrapping503",
			fmt.Errorf(`OpenAI API returned status 400: {"error":"Engine protocol predict stream returned an error: {\"code\":503,\"message\":\"server is shutting down\",\"type\":\"unavailable_error\"}"}`),
			true,
		},
		{"badRequestMaxTokens", fmt.Errorf("OpenAI API returned status 400: max_tokens is too large"), false},
		{"auth401", fmt.Errorf("OpenAI API returned status 401: invalid api key"), false},
		{"plain", errors.New("some unrelated failure"), false},
	}
	for _, tc := range cases {
		if got := retryableLLMError(tc.err); got != tc.want {
			t.Errorf("%s: retryableLLMError=%v want %v", tc.name, got, tc.want)
		}
	}
}

// flakyClient fails the first failures calls then succeeds.
type flakyClient struct {
	failures   int
	seen       int
	failWith   error
	streamEmit bool
}

func (f *flakyClient) ChatCompletion(ctx context.Context, messages []engine.ChatMessage) (string, error) {
	f.seen++
	if f.seen <= f.failures {
		return "", f.failWith
	}
	return "ok", nil
}

func (f *flakyClient) ChatCompletionWithPayload(ctx context.Context, messages []engine.ChatMessage) (string, string, string, error) {
	f.seen++
	if f.seen <= f.failures {
		return "", "", "", f.failWith
	}
	return "ok", "req", "resp", nil
}

func (f *flakyClient) ChatCompletionWithTools(ctx context.Context, messages []engine.ChatMessage, tools []engine.Tool) (*engine.ChatMessage, string, string, error) {
	f.seen++
	if f.seen <= f.failures {
		return nil, "", "", f.failWith
	}
	return &engine.ChatMessage{Role: "assistant", Content: "done"}, "req", "resp", nil
}

func (f *flakyClient) ChatCompletionWithToolsStreaming(ctx context.Context, messages []engine.ChatMessage, tools []engine.Tool, onEvent func(engine.StreamEvent)) (*engine.ChatMessage, string, string, error) {
	f.seen++
	if f.streamEmit && onEvent != nil {
		onEvent(engine.StreamEvent{Type: engine.StreamContentDelta, Content: "partial"})
	}
	if f.seen <= f.failures {
		return nil, "", "", f.failWith
	}
	return &engine.ChatMessage{Role: "assistant", Content: "done"}, "req", "resp", nil
}

func withFastBackoff(t *testing.T) {
	t.Helper()
	oldBase, oldMax := llmBaseBackoff, llmMaxBackoff
	llmBaseBackoff, llmMaxBackoff = time.Millisecond, 2*time.Millisecond
	t.Cleanup(func() { llmBaseBackoff, llmMaxBackoff = oldBase, oldMax })
}

func TestRetryingClientRetriesTransient(t *testing.T) {
	withFastBackoff(t)
	inner := &flakyClient{failures: 2, failWith: fmt.Errorf("status 503: server is shutting down")}
	c := &retryingClient{inner: inner}

	msg, _, _, err := c.ChatCompletionWithTools(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if msg == nil || msg.Content != "done" {
		t.Fatalf("unexpected message: %+v", msg)
	}
	if inner.seen != 3 {
		t.Fatalf("expected 3 attempts, got %d", inner.seen)
	}
}

func TestRetryingClientDoesNotRetryPermanent(t *testing.T) {
	withFastBackoff(t)
	inner := &flakyClient{failures: 3, failWith: fmt.Errorf("status 401: invalid api key")}
	c := &retryingClient{inner: inner}

	if _, _, _, err := c.ChatCompletionWithTools(context.Background(), nil, nil); err == nil {
		t.Fatal("expected the permanent error to surface")
	}
	if inner.seen != 1 {
		t.Fatalf("expected 1 attempt for a permanent error, got %d", inner.seen)
	}
}

func TestRetryingClientStreamingStopsAfterEmit(t *testing.T) {
	withFastBackoff(t)
	inner := &flakyClient{failures: 3, streamEmit: true, failWith: fmt.Errorf("status 503: unavailable")}
	c := &retryingClient{inner: inner}

	events := 0
	_, _, _, err := c.ChatCompletionWithToolsStreaming(context.Background(), nil, nil, func(engine.StreamEvent) { events++ })
	if err == nil {
		t.Fatal("expected the stream error to surface")
	}
	if inner.seen != 1 {
		t.Fatalf("must not retry after output was emitted; attempts=%d", inner.seen)
	}
	if events != 1 {
		t.Fatalf("expected exactly one emitted event, got %d", events)
	}
}
