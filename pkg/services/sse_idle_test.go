package services

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"YourQL/pkg/models"
)

// fakeCloser records that it was closed exactly once.
type fakeCloser struct {
	closed atomic.Bool
	fired  chan struct{}
}

func newFakeCloser() *fakeCloser { return &fakeCloser{fired: make(chan struct{})} }

func (f *fakeCloser) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		close(f.fired)
	}
	return nil
}

func TestIdleWatchdogFires(t *testing.T) {
	fc := newFakeCloser()
	wd := newIdleWatchdog(fc, 30*time.Millisecond)
	defer wd.Stop()

	select {
	case <-fc.fired:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not fire on an idle stream")
	}
	if !wd.Stalled() {
		t.Fatal("Stalled() must be true after the watchdog fires")
	}
}

func TestIdleWatchdogTouchResets(t *testing.T) {
	fc := newFakeCloser()
	wd := newIdleWatchdog(fc, 60*time.Millisecond)
	defer wd.Stop()

	// Touch every 30ms for 150ms: longer than the idle window in total, but no
	// single gap exceeds it, so the watchdog must never fire.
	for i := 0; i < 5; i++ {
		time.Sleep(30 * time.Millisecond)
		wd.Touch()
	}
	select {
	case <-fc.fired:
		t.Fatal("watchdog fired even though the stream was active")
	default:
	}
	if wd.Stalled() {
		t.Fatal("Stalled() must be false while the stream is active")
	}
}

func TestIdleWatchdogStop(t *testing.T) {
	fc := newFakeCloser()
	wd := newIdleWatchdog(fc, 20*time.Millisecond)
	wd.Stop()
	time.Sleep(80 * time.Millisecond)
	if wd.Stalled() {
		t.Fatal("a stopped watchdog must not fire")
	}
}

func TestScanResult(t *testing.T) {
	// Stalled watchdog => the sentinel error, regardless of the raw error.
	fc := newFakeCloser()
	wd := newIdleWatchdog(fc, 10*time.Millisecond)
	defer wd.Stop()
	<-fc.fired
	if !errors.Is(scanResult(wd, io.EOF), ErrStreamStalled) {
		t.Fatal("a stalled stream must map to ErrStreamStalled")
	}

	// Healthy watchdog => pass the original error through untouched.
	wd2 := newIdleWatchdog(newFakeCloser(), time.Hour)
	defer wd2.Stop()
	if err := scanResult(wd2, io.EOF); err != io.EOF {
		t.Fatalf("scanResult must pass a non-stalled error through, got %v", err)
	}
}

// TestOpenAIStreamingStallReturnsErrStreamStalled proves the streaming path no
// longer relies on an absolute http.Client timeout: a server that opens the SSE
// stream and then goes silent is detected by the idle watchdog, and the caller
// gets ErrStreamStalled (which the dashboard builder retries) instead of a hard
// "context deadline exceeded".
func TestOpenAIStreamingStallReturnsErrStreamStalled(t *testing.T) {
	t.Setenv("YOURQL_SSE_IDLE_SECONDS", "1")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// Send no body bytes; hold the connection until the client gives up.
		<-r.Context().Done()
	}))
	defer srv.Close()

	base := srv.URL
	key := ""
	modelName := "test-model"
	p := &models.LLMProvider{Provider: "openai", BaseURL: &base, APIKey: &key, Model: &modelName}
	raw, err := NewOpenAIClient(p)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := raw.(*OpenAIClient)
	if !ok {
		t.Fatalf("unexpected client type %T", raw)
	}
	if c.streamClient == nil || c.streamClient.Timeout != 0 {
		t.Fatalf("streamClient must exist and have no total timeout, got %+v", c.streamClient)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	_, _, _, err = c.ChatCompletionWithToolsStreaming(ctx, []ChatMessage{{Role: "user", Content: "hi"}}, nil, nil)
	if !errors.Is(err, ErrStreamStalled) {
		t.Fatalf("want ErrStreamStalled, got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("idle timeout did not fire promptly (took %v)", d)
	}
}
