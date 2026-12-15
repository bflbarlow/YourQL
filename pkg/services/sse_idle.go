package services

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// ErrStreamStalled is returned by a streaming LLM read when the provider stops
// sending bytes for the idle timeout. It is distinct from a transport error (a
// real network failure) and from context cancellation: callers can detect it
// with errors.Is and retry the round instead of aborting the whole request.
//
// This is what makes a long, healthy generation safe. The previous code used
// http.Client.Timeout — an ABSOLUTE deadline for the entire request including
// the streamed body — so any single round that streamed for longer than the
// timeout (e.g. a large dashboard HTML written across many chunks) was killed
// mid-flight with "SSE stream error: context deadline exceeded". A stream needs
// an IDLE timeout, not a total one.
var ErrStreamStalled = errors.New("stream stalled: no data received within idle timeout")

// defaultSSEIdleTimeout is how long a streaming response may go without a single
// byte before it is treated as stalled. Every read resets it, so a model that is
// actively streaming (or that emits SSE keepalive/comment frames) is never cut
// off — only a genuinely silent connection is. It is deliberately generous so a
// reasoning model that pauses to "think" between deltas is not misclassified.
const defaultSSEIdleTimeout = 180 * time.Second

// sseIdleTimeout returns the idle timeout, allowing an override for testing or
// for unusual providers (YOURQL_SSE_IDLE_SECONDS, in whole seconds).
func sseIdleTimeout() time.Duration {
	if v := os.Getenv("YOURQL_SSE_IDLE_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return defaultSSEIdleTimeout
}

// newStreamHTTPClient builds an *http.Client for long-lived streaming responses.
//
// It has NO total timeout (http.Client.Timeout stays zero): a healthy stream may
// legitimately run longer than any fixed deadline. Instead:
//   - ResponseHeaderTimeout bounds the pre-stream phase, so a server that
//     accepts the connection but never sends headers cannot hang forever;
//   - an idleWatchdog (armed per stream) bounds a stall in the body.
//
// The diagnostic transport is preserved so detailed logging still captures the
// raw SSE traffic.
func newStreamHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 60 * time.Second
	return &http.Client{Transport: newDiagTransport(transport)}
}

// idleWatchdog aborts a streaming HTTP body if no read completes within idle.
// It is armed on creation and reset by Touch after each successfully-read line;
// when it fires it closes the body, which unblocks the in-flight Read with an
// error. The owner distinguishes a watchdog-induced error from a genuine
// transport error with Stalled.
type idleWatchdog struct {
	mu    sync.Mutex
	idle  time.Duration
	timer *time.Timer
	body  io.Closer
	fired bool
}

// newIdleWatchdog arms a watchdog over body. An idle <= 0 uses the default.
func newIdleWatchdog(body io.Closer, idle time.Duration) *idleWatchdog {
	if idle <= 0 {
		idle = defaultSSEIdleTimeout
	}
	w := &idleWatchdog{idle: idle, body: body}
	w.timer = time.AfterFunc(idle, w.fire)
	return w
}

func (w *idleWatchdog) fire() {
	w.mu.Lock()
	w.fired = true
	w.mu.Unlock()
	// Closing the body unblocks whatever Read is in flight.
	_ = w.body.Close()
}

// Touch resets the idle timer. Call it after each line is read from the stream.
func (w *idleWatchdog) Touch() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.fired {
		w.timer.Reset(w.idle)
	}
}

// Stop disarms the watchdog. Always call it when the stream ends.
func (w *idleWatchdog) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer.Stop()
}

// Stalled reports whether the watchdog fired (the body was closed because the
// stream went silent).
func (w *idleWatchdog) Stalled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fired
}

// scanResult converts a scanner error from a watchdog-guarded stream into a
// caller-friendly error: ErrStreamStalled when the watchdog fired, else the
// original error unchanged.
func scanResult(w *idleWatchdog, err error) error {
	if w != nil && w.Stalled() {
		return ErrStreamStalled
	}
	return err
}
