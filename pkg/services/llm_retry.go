package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"YourQL/pkg/engine"
)

// Transient LLM failures (rate limits, gateway 5xx, upstream restarts such as
// "server is shutting down") must not abort a build or a chat turn outright.
// NewLLMClient wraps every provider client in retryingClient, which retries
// these errors with exponential backoff. Streaming calls are only retried when
// no event has been emitted yet, so a partially-rendered stream is never
// duplicated.
const llmMaxAttempts = 4

// Backoff is a var (not a const) so tests can shrink it without real delays.
var (
	llmBaseBackoff = 700 * time.Millisecond
	llmMaxBackoff  = 8 * time.Second
)

type retryingClient struct {
	inner LLMClient
}

// retryableLLMError reports whether err is a transient failure worth retrying:
// network failures, the standard retryable HTTP statuses, and the transient
// phrases some gateways put in an otherwise-unhelpful body (a 503 upstream
// failure is frequently wrapped in a 400 by an OpenAI-compatible proxy).
func retryableLLMError(err error) bool {
	if err == nil {
		return false
	}
	// Never retry caller cancellation.
	if errors.Is(err, context.Canceled) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, code := range []string{
		"status 408", "status 425", "status 429",
		"status 500", "status 502", "status 503", "status 504", "status 529",
	} {
		if strings.Contains(msg, code) {
			return true
		}
	}
	for _, phrase := range []string{
		"server is shutting down", "overloaded", "rate limit", "too many requests",
		"unavailable", "temporarily", "try again", "please retry", "timed out",
		"timeout", "connection reset", "connection refused", "eof",
	} {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	return false
}

func nextBackoff(prev time.Duration) time.Duration {
	next := prev * 2
	if next > llmMaxBackoff {
		next = llmMaxBackoff
	}
	return next
}

// sleepCtx sleeps for d, returning false if ctx is cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func logLLMRetry(op string, attempt int, err error, backoff time.Duration) {
	log.Printf("[LLM] %s attempt %d/%d failed (%v); retrying in %s", op, attempt, llmMaxAttempts, err, backoff)
	DiagnosticLog(DiagCategoryLLM, "retry", fmt.Sprintf("%s attempt %d/%d", op, attempt, llmMaxAttempts), err.Error(), 0, "", 0)
}

func (r *retryingClient) ChatCompletion(ctx context.Context, messages []engine.ChatMessage) (string, error) {
	var lastErr error
	backoff := llmBaseBackoff
	for attempt := 1; attempt <= llmMaxAttempts; attempt++ {
		out, err := r.inner.ChatCompletion(ctx, messages)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if ctx.Err() != nil || !retryableLLMError(err) || attempt == llmMaxAttempts {
			return out, err
		}
		logLLMRetry("ChatCompletion", attempt, err, backoff)
		if !sleepCtx(ctx, backoff) {
			return out, ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
	return "", lastErr
}

func (r *retryingClient) ChatCompletionWithPayload(ctx context.Context, messages []engine.ChatMessage) (string, string, string, error) {
	var lastErr error
	backoff := llmBaseBackoff
	for attempt := 1; attempt <= llmMaxAttempts; attempt++ {
		content, reqJSON, respJSON, err := r.inner.ChatCompletionWithPayload(ctx, messages)
		if err == nil {
			return content, reqJSON, respJSON, nil
		}
		lastErr = err
		if ctx.Err() != nil || !retryableLLMError(err) || attempt == llmMaxAttempts {
			return content, reqJSON, respJSON, err
		}
		logLLMRetry("ChatCompletionWithPayload", attempt, err, backoff)
		if !sleepCtx(ctx, backoff) {
			return content, reqJSON, respJSON, ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
	return "", "", "", lastErr
}

func (r *retryingClient) ChatCompletionWithTools(ctx context.Context, messages []engine.ChatMessage, tools []engine.Tool) (*engine.ChatMessage, string, string, error) {
	var (
		msg      *engine.ChatMessage
		reqJSON  string
		respJSON string
		lastErr  error
	)
	backoff := llmBaseBackoff
	for attempt := 1; attempt <= llmMaxAttempts; attempt++ {
		msg, reqJSON, respJSON, lastErr = r.inner.ChatCompletionWithTools(ctx, messages, tools)
		if lastErr == nil {
			return msg, reqJSON, respJSON, nil
		}
		if ctx.Err() != nil || !retryableLLMError(lastErr) || attempt == llmMaxAttempts {
			return msg, reqJSON, respJSON, lastErr
		}
		logLLMRetry("ChatCompletionWithTools", attempt, lastErr, backoff)
		if !sleepCtx(ctx, backoff) {
			return msg, reqJSON, respJSON, ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
	return msg, reqJSON, respJSON, lastErr
}

func (r *retryingClient) ChatCompletionWithToolsStreaming(ctx context.Context, messages []engine.ChatMessage, tools []engine.Tool, onEvent func(engine.StreamEvent)) (*engine.ChatMessage, string, string, error) {
	var (
		msg      *engine.ChatMessage
		reqJSON  string
		respJSON string
		lastErr  error
	)
	backoff := llmBaseBackoff
	for attempt := 1; attempt <= llmMaxAttempts; attempt++ {
		// Track whether the frame produced any output. If it did, a retry would
		// duplicate already-rendered content, so we never retry past the first
		// emitted event.
		emitted := false
		wrapped := func(ev engine.StreamEvent) {
			emitted = true
			if onEvent != nil {
				onEvent(ev)
			}
		}
		msg, reqJSON, respJSON, lastErr = r.inner.ChatCompletionWithToolsStreaming(ctx, messages, tools, wrapped)
		if lastErr == nil {
			return msg, reqJSON, respJSON, nil
		}
		if ctx.Err() != nil || emitted || !retryableLLMError(lastErr) || attempt == llmMaxAttempts {
			return msg, reqJSON, respJSON, lastErr
		}
		logLLMRetry("ChatCompletionWithToolsStreaming", attempt, lastErr, backoff)
		if !sleepCtx(ctx, backoff) {
			return msg, reqJSON, respJSON, ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
	return msg, reqJSON, respJSON, lastErr
}
