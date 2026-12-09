package services

import (
	"context"
	"errors"
	"testing"

	"YourQL/pkg/engine"
)

// streamUnsupportedClient fails streaming (as an endpoint that rejects
// stream:true would) but succeeds on the blocking call.
type streamUnsupportedClient struct {
	blockingCalls int
}

func (c *streamUnsupportedClient) ChatCompletion(context.Context, []engine.ChatMessage) (string, error) {
	return "", errors.New("not implemented")
}

func (c *streamUnsupportedClient) ChatCompletionWithPayload(context.Context, []engine.ChatMessage) (string, string, string, error) {
	return "", "", "", errors.New("not implemented")
}

func (c *streamUnsupportedClient) ChatCompletionWithTools(context.Context, []engine.ChatMessage, []engine.Tool) (*engine.ChatMessage, string, string, error) {
	c.blockingCalls++
	return &engine.ChatMessage{Role: "assistant", Content: "ok"}, "req", "resp", nil
}

func (c *streamUnsupportedClient) ChatCompletionWithToolsStreaming(context.Context, []engine.ChatMessage, []engine.Tool, func(engine.StreamEvent)) (*engine.ChatMessage, string, string, error) {
	return nil, "", "", errors.New("OpenAI API returned status 400: streaming is not supported")
}

func TestCallBuilderLLMFallsBackToBlocking(t *testing.T) {
	inner := &streamUnsupportedClient{}
	var events []VizPageBuilderEvent
	emit := func(e VizPageBuilderEvent) { events = append(events, e) }

	msg, _, _, err := callBuilderLLM(context.Background(), inner, nil, nil, emit)
	if err != nil {
		t.Fatalf("expected fallback to succeed, got %v", err)
	}
	if msg == nil || msg.Content != "ok" {
		t.Fatalf("unexpected message: %+v", msg)
	}
	if inner.blockingCalls != 1 {
		t.Fatalf("expected 1 blocking fallback call, got %d", inner.blockingCalls)
	}
}
