package services

import (
	"bytes"
	"io"
	"net/http"
	"time"
)

// diagTransport is an http.RoundTripper that records every LLM HTTP request and
// response (raw bytes) into the diagnostic log while detailed logging is on.
//
// It is installed on every provider client's *http.Client so that ALL traffic
// to/from an LLM provider is captured — chat completions, tool calls, streaming
// SSE responses, model listing, and connectivity tests — with no per-call code.
//
// When detailed logging is off, RoundTrip is a single atomic load plus a direct
// pass-through, so there is effectively zero overhead.
type diagTransport struct {
	base http.RoundTripper
}

// newDiagTransport wraps base (http.DefaultTransport when nil).
func newDiagTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &diagTransport{base: base}
}

func (t *diagTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !DiagnosticLoggingEnabled() {
		return t.base.RoundTrip(req)
	}

	line := req.Method + " " + req.URL.String()
	reqBody := captureRequestBody(req)
	start := time.Now()

	resp, err := t.base.RoundTrip(req)
	if err != nil {
		DiagnosticLog(DiagCategoryLLM, "request", line, reqBody, time.Since(start).Milliseconds(), err.Error(), 0)
		return resp, err
	}

	// Record the request immediately (so it exists even if the body below is
	// never fully read).
	DiagnosticLog(DiagCategoryLLM, "request", line, reqBody, 0, "", 0)

	// Tee the response body so we can record it when the caller finishes.
	resp.Body = &diagRespBody{rc: resp.Body, line: line, started: start}
	return resp, nil
}

// captureRequestBody reads a copy of the request body without consuming it, by
// using the GetBody function that net/http populates for byte-backed bodies.
func captureRequestBody(req *http.Request) string {
	if req.Body == nil {
		return ""
	}
	if req.GetBody == nil {
		return "(request body not re-readable)"
	}
	rc, err := req.GetBody()
	if err != nil {
		return "(request body unavailable: " + err.Error() + ")"
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, diagMaxPayload+1))
	if err != nil {
		return "(request body read error: " + err.Error() + ")"
	}
	if len(b) > diagMaxPayload {
		return string(b[:diagMaxPayload]) + "\n…[truncated]"
	}
	return string(b)
}

// diagRespBody buffers the response body as it is read and logs it once the body
// is fully drained or closed (streaming responses are logged when the client is
// done with them).
type diagRespBody struct {
	rc      io.ReadCloser
	buf     bytes.Buffer
	line    string
	started time.Time
	done    bool
}

func (d *diagRespBody) Read(p []byte) (int, error) {
	n, err := d.rc.Read(p)
	if n > 0 && d.buf.Len() < diagMaxPayload {
		_, _ = d.buf.Write(p[:n])
	}
	if err == io.EOF {
		d.flush()
	}
	return n, err
}

func (d *diagRespBody) Close() error {
	d.flush()
	return d.rc.Close()
}

func (d *diagRespBody) flush() {
	if d.done {
		return
	}
	d.done = true
	DiagnosticLog(DiagCategoryLLM, "response", d.line, d.buf.String(), time.Since(d.started).Milliseconds(), "", 0)
}
