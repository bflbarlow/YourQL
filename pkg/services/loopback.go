package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// LoopbackCallback is one captured OAuth redirect (RFC 8252). The raw query is
// left intact; the caller applies its own validation (state, error, code).
type LoopbackCallback struct {
	Query url.Values
}

// LoopbackServer is a one-shot 127.0.0.1 listener that captures a single OAuth
// redirect at /callback and then closes. It is the transport for the desktop
// interactive sign-in flow (PKCE) and has no provider-specific knowledge.
//
// Kept separate from the Google flow in google_auth.go on purpose: the two
// account systems must not share storage, events, or config
// (YOURQL_ONLINE_LOCAL_LOGIN.md §7.1).
type LoopbackServer struct {
	redirectURI string
	ln          net.Listener
	srv         *http.Server
	ch          chan LoopbackCallback
	closeOnce   sync.Once
}

// StartLoopback binds 127.0.0.1:0 and serves GET /callback exactly once. The
// listener is closed when the callback arrives, when ctx is cancelled, or via
// Close. The returned RedirectURI is http://127.0.0.1:<port>/callback.
func StartLoopback(ctx context.Context) (*LoopbackServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start sign-in server: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ls := &LoopbackServer{
		redirectURI: fmt.Sprintf("http://127.0.0.1:%d/callback", port),
		ln:          ln,
		ch:          make(chan LoopbackCallback, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", ls.handle)
	ls.srv = &http.Server{Handler: mux}
	go func() { _ = ls.srv.Serve(ln) }()
	go func() {
		<-ctx.Done()
		ls.Close()
	}()
	return ls, nil
}

// RedirectURI is the exact loopback redirect to register with the provider.
func (ls *LoopbackServer) RedirectURI() string { return ls.redirectURI }

// Wait blocks until the callback arrives, the timeout elapses, or ctx is done.
// Cancelling ctx (e.g. an aborted sign-in via CancelOnlineSignIn) unblocks Wait
// so the caller returns promptly instead of parking until the timeout — which
// previously left the sign-in guard set and made retries report "a sign-in is
// already in progress".
func (ls *LoopbackServer) Wait(ctx context.Context, timeout time.Duration) (LoopbackCallback, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case cb := <-ls.ch:
		return cb, nil
	case <-timer.C:
		return LoopbackCallback{}, fmt.Errorf("sign-in timed out")
	case <-ctx.Done():
		return LoopbackCallback{}, ctx.Err()
	}
}

// Close shuts the listener down. Safe to call more than once.
func (ls *LoopbackServer) Close() {
	ls.closeOnce.Do(func() { _ = ls.srv.Close() })
}

func (ls *LoopbackServer) handle(w http.ResponseWriter, r *http.Request) {
	// DNS-rebinding defense: only accept a loopback Host.
	if !isLoopbackHost(r.Host) {
		http.Error(w, "invalid host", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	writeLoopbackPage(w, q.Get("error") == "" && q.Get("code") != "")
	select {
	case ls.ch <- LoopbackCallback{Query: q}:
	default:
	}
	go ls.Close()
}

func isLoopbackHost(host string) bool {
	if host == "" {
		return true
	}
	h := host
	if hostOnly, _, err := net.SplitHostPort(host); err == nil {
		h = hostOnly
	}
	return h == "127.0.0.1" || h == "::1" || h == "localhost"
}

// writeLoopbackPage renders the browser-facing result page shown after the
// provider redirects back.
func writeLoopbackPage(w http.ResponseWriter, ok bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	title, msg, status := "✓ Connected", "You can close this tab and return to YourQL.", http.StatusOK
	if !ok {
		title, msg, status = "Sign-in failed", "You can close this tab and try again in YourQL.", http.StatusBadRequest
	}
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>YourQL</title><style>body{font-family:-apple-system,BlinkMacSystemFont,sans-serif;display:flex;justify-content:center;align-items:center;min-height:100vh;margin:0;background:#fff;color:#222}div{text-align:center;max-width:24rem}h1{font-size:1.5rem;color:#333}p{color:#666}</style></head><body><div><h1>%s</h1><p>%s</p></div></body></html>`, title, msg)
}
