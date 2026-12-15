package services

import (
	"strings"
	"testing"

	"YourQL/pkg/engine"
)

// TestBuilderWriteQueryAssemblesFiles covers the multi-file authoring path: each
// write_query call adds/replaces one named query, and the canonical sql_text
// (marker form) is rendered from the per-query files in call order.
func TestBuilderWriteQueryAssemblesFiles(t *testing.T) {
	s := &builderState{}
	emit := func(VizPageBuilderEvent) {}
	call := func(name, args string) engine.ToolCall {
		return engine.ToolCall{Function: engine.ToolCallFunction{Name: name, Arguments: args}}
	}

	if msg, _ := s.handleToolCall(call("write_query", `{"name":"q_a","sql":"SELECT 1"}`), nil, emit); !strings.HasPrefix(msg, "ok") {
		t.Fatalf("write q_a: %s", msg)
	}
	if msg, _ := s.handleToolCall(call("write_query", `{"name":"q_b","sql":"SELECT 2"}`), nil, emit); !strings.HasPrefix(msg, "ok") {
		t.Fatalf("write q_b: %s", msg)
	}
	if !s.wroteSQL {
		t.Fatal("write_query must mark the SQL artifact as written")
	}
	want := "-- yourql:query q_a\nSELECT 1\n\n-- yourql:query q_b\nSELECT 2\n"
	if s.sqlText != want {
		t.Fatalf("sqlText = %q, want %q", s.sqlText, want)
	}

	// Replacing an existing query keeps its position and never duplicates it.
	if msg, _ := s.handleToolCall(call("write_query", `{"name":"q_a","sql":"SELECT 10"}`), nil, emit); !strings.HasPrefix(msg, "ok") {
		t.Fatalf("rewrite q_a: %s", msg)
	}
	if !strings.Contains(s.sqlText, "-- yourql:query q_a\nSELECT 10\n") {
		t.Fatalf("rewrite not applied: %q", s.sqlText)
	}
	if n := strings.Count(s.sqlText, "-- yourql:query q_a"); n != 1 {
		t.Fatalf("q_a appears %d times, want 1:\n%s", n, s.sqlText)
	}
	if strings.Index(s.sqlText, "q_a") > strings.Index(s.sqlText, "q_b") {
		t.Fatalf("query order not preserved:\n%s", s.sqlText)
	}
}

// TestBuilderWriteQueryRejectsNonReadOnly covers the read-only guard: a write
// statement is rejected and nothing is stored.
func TestBuilderWriteQueryRejectsNonReadOnly(t *testing.T) {
	s := &builderState{}
	emit := func(VizPageBuilderEvent) {}
	call := engine.ToolCall{Function: engine.ToolCallFunction{
		Name: "write_query", Arguments: `{"name":"bad","sql":"DELETE FROM t"}`,
	}}
	msg, _ := s.handleToolCall(call, nil, emit)
	if !strings.HasPrefix(msg, "rejected") {
		t.Fatalf("expected rejection, got %q", msg)
	}
	if s.wroteSQL || s.sqlText != "" {
		t.Fatalf("nothing must be stored on rejection: wroteSQL=%v sql=%q", s.wroteSQL, s.sqlText)
	}
}
