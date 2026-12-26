package vizpages

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"YourQL/pkg/engine"
)

func TestExtractBracePlaceholders(t *testing.T) {
	cases := []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM t WHERE a = {{a}} AND b = {{b}}", []string{"a", "b"}},
		{"SELECT * FROM t WHERE a = {{a}} AND b = {{a}}", []string{"a"}},
		{"SELECT 'literal {{nope}}' FROM t WHERE a = {{a}}", []string{"a"}},
		{"SELECT * FROM t -- {{nope}}\nWHERE a = {{a}}", []string{"a"}},
		{"SELECT * FROM t WHERE a = :a AND b = {{b}}", []string{"a", "b"}},
		{"SELECT * FROM t WHERE a = {{ a }}", []string{"a"}},
		{"SELECT a::text FROM t WHERE b = {{b}}", []string{"b"}},
	}
	for _, tc := range cases {
		got, err := ExtractPlaceholders(tc.sql)
		if err != nil {
			t.Fatalf("%q: %v", tc.sql, err)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%q: got %v want %v", tc.sql, got, tc.want)
		}
	}
}

func TestBindBracePlaceholders(t *testing.T) {
	declared := []ParameterSpec{{Name: "a", Type: "string", Required: true}, {Name: "b", Type: "number", Required: true}}
	values := map[string]string{"a": "hello", "b": "42"}
	q, args, err := Bind("SELECT * FROM t WHERE a = {{a}} AND b = {{b}}", StyleDollar, declared, values)
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t WHERE a = $1 AND b = $2" {
		t.Fatalf("brace style: %q", q)
	}
	if len(args) != 2 || args[0] != "hello" || args[1] != float64(42) {
		t.Fatalf("args: %#v", args)
	}
	// Mixing {{}} and :name in one statement binds in first-appearance order.
	q, _, err = Bind("SELECT * FROM t WHERE a = {{a}} AND b = :b", StyleQuestion, declared, values)
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t WHERE a = ? AND b = ?" {
		t.Fatalf("mixed style: %q", q)
	}
}

func TestBindBraceInjectionStaysValue(t *testing.T) {
	declared := []ParameterSpec{{Name: "a", Type: "string", Required: true}}
	q, args, err := Bind("SELECT * FROM t WHERE a = {{a}}", StyleQuestion, declared, map[string]string{"a": "x'; DROP TABLE t; --"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(q, "DROP") {
		t.Fatalf("injection leaked into SQL: %q", q)
	}
	if args[0] != "x'; DROP TABLE t; --" {
		t.Fatalf("value not preserved: %#v", args[0])
	}
}

func TestBindIdentifierAllowlist(t *testing.T) {
	declared := []ParameterSpec{{Name: "col", Type: "column", Options: []string{"region", "status"}}}
	q, args, err := Bind("SELECT * FROM t ORDER BY {{col}}", StyleQuestion, declared, map[string]string{"col": "region"})
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t ORDER BY `region`" {
		t.Fatalf("identifier not quoted: %q", q)
	}
	if len(args) != 0 {
		t.Fatalf("identifier must not bind an argument: %#v", args)
	}
	// A value outside the allowlist is rejected.
	if _, _, err := Bind("SELECT * FROM t ORDER BY {{col}}", StyleQuestion, declared, map[string]string{"col": "secret"}); err == nil {
		t.Fatal("expected allowlist error")
	}
}

func TestBindListExpansion(t *testing.T) {
	declared := []ParameterSpec{{Name: "s", Type: "list", ElemType: "string"}}
	q, args, err := Bind("SELECT * FROM t WHERE status IN ({{s}})", StyleQuestion, declared, map[string]string{"s": "a,b,c"})
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t WHERE status IN (?, ?, ?)" {
		t.Fatalf("list expansion: %q", q)
	}
	if len(args) != 3 {
		t.Fatalf("list args: %#v", args)
	}
	// An empty list matches zero rows without producing invalid SQL.
	q, _, err = Bind("SELECT * FROM t WHERE status IN ({{s}})", StyleQuestion, declared, map[string]string{"s": ""})
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t WHERE status IN (NULL)" {
		t.Fatalf("empty list: %q", q)
	}
}

func TestManifestHDVBFields(t *testing.T) {
	y := `hdvb: 1
name: Sales
connection: sales
dialect: postgres
entry: index.html
parameters:
  - name: org
    type: identifier
    immutable: true
    options: [acme, globex]
  - name: status_list
    type: list
    elem_type: string
queries:
  - name: q
`
	m, err := ParseManifest(y)
	if err != nil {
		t.Fatal(err)
	}
	if m.HDVB != 1 || m.Version != 1 {
		t.Fatalf("hdvb/version: %d/%d", m.HDVB, m.Version)
	}
	if m.EffectiveConnection() != "sales" || m.EffectiveDialect() != "postgres" {
		t.Fatalf("connection/dialect: %q/%q", m.EffectiveConnection(), m.EffectiveDialect())
	}
	if !m.Parameters[0].Immutable || m.Parameters[0].Type != "identifier" {
		t.Fatalf("immutable identifier not parsed: %#v", m.Parameters[0])
	}
	if m.Parameters[1].ElemType != "string" {
		t.Fatalf("elem_type not parsed: %#v", m.Parameters[1])
	}
}

func TestManifestDefaultsConnectionDialect(t *testing.T) {
	m, err := ParseManifest("version: 1\nname: X\nqueries:\n  - name: q\n")
	if err != nil {
		t.Fatal(err)
	}
	if m.EffectiveConnection() != DefaultConnection || m.EffectiveDialect() != DefaultDialect {
		t.Fatalf("defaults: %q/%q", m.EffectiveConnection(), m.EffectiveDialect())
	}
	if m.Entry != DefaultEntry {
		t.Fatalf("entry default: %q", m.Entry)
	}
}

func TestValidateIdentifierNeedsAllowlist(t *testing.T) {
	y := `hdvb: 1
name: X
parameters:
  - name: col
    type: column
queries:
  - name: q
`
	sql := "-- yourql:query q\nSELECT * FROM t ORDER BY {{col}}\n"
	html := "<!doctype html><html><body><script>window.DataVizBundle.ready.then(()=>{});</script></body></html>"
	b, err := ParseBundle(y, sql, html)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{})
	if !errs.HasErrors() {
		t.Fatal("expected identifier-without-allowlist validation error")
	}
	if !strings.Contains(errs.Error(), "allowlist") {
		t.Fatalf("unexpected error: %v", errs)
	}
}

func TestHDVBHashPrefix(t *testing.T) {
	b := &Bundle{YAMLText: "a\r\n", SQLText: "b", HTMLText: "c"}
	if !strings.HasPrefix(b.HDVBHash(), "hdvb1:") {
		t.Fatalf("hdvb hash prefix: %q", b.HDVBHash())
	}
	// CRLF and LF hash identically (text normalization).
	b2 := &Bundle{YAMLText: "a\n", SQLText: "b", HTMLText: "c"}
	if b.HDVBHash() != b2.HDVBHash() {
		t.Fatal("CRLF normalization changed the hdvb hash")
	}
}

func TestBundleHashFilesSpec(t *testing.T) {
	// §3.5: text files (by extension) are CRLF-normalized to LF.
	a := BundleHashFiles(map[string][]byte{"queries/q.sql": []byte("SELECT 1\r\n")})
	b := BundleHashFiles(map[string][]byte{"queries/q.sql": []byte("SELECT 1\n")})
	if a != b {
		t.Fatal("text file CRLF was not normalized")
	}
	// Binary files are hashed verbatim (unknown extension is binary).
	c := BundleHashFiles(map[string][]byte{"assets/x.bin": []byte("a\r\n")})
	d := BundleHashFiles(map[string][]byte{"assets/x.bin": []byte("a\n")})
	if c == d {
		t.Fatal("binary file bytes were normalized")
	}
	// The path participates in the hash.
	e := BundleHashFiles(map[string][]byte{"a.sql": []byte("x")})
	f := BundleHashFiles(map[string][]byte{"b.sql": []byte("x")})
	if e == f {
		t.Fatal("path is not part of the hash")
	}
	if !strings.HasPrefix(a, "hdvb1:") {
		t.Fatalf("missing hdvb1 namespace: %q", a)
	}
}

func TestHDVBFileSetIncludesQueriesAndAssets(t *testing.T) {
	b := &Bundle{
		Manifest: &Manifest{Name: "X"},
		HTMLText: "<html></html>",
		Queries:  []Query{{Name: "q", SQL: "SELECT 1"}},
	}
	fs := b.HDVBFileSet("hdvb: 1\nname: X\n", []ResolvedAsset{{Kind: "js", Content: "x"}}, []UserAsset{{Name: "world.geo.json", MediaType: "application/geo+json", Content: []byte(`{"type":"FeatureCollection"}`)}})
	if string(fs["manifest.yaml"]) != "hdvb: 1\nname: X\n" {
		t.Fatalf("manifest.yaml: %q", fs["manifest.yaml"])
	}
	if string(fs["index.html"]) != "<html></html>" {
		t.Fatalf("entry: %q", fs["index.html"])
	}
	if string(fs["queries/q.sql"]) != "SELECT 1\n" {
		t.Fatalf("query body: %q", fs["queries/q.sql"])
	}
	found := false
	for k := range fs {
		if strings.HasPrefix(k, "lib/") {
			found = true
		}
	}
	if !found {
		t.Fatal("resolved library not in lib/")
	}
	if string(fs["assets/world.geo.json"]) != `{"type":"FeatureCollection"}` {
		t.Fatalf("user asset not in assets/: %q", fs["assets/world.geo.json"])
	}
}

func TestPayloadSchema(t *testing.T) {
	p := BuildPayload(PageInfo{Name: "x"}, "sha256:legacy", "hdvb1:x", nil, nil, "light", RunInfo{}, nil, nil, nil)
	if p.Schema != "hdvb-payload/1" {
		t.Fatalf("payload schema: %q", p.Schema)
	}
	// HDVB/1 fields the standard requires are present and populated.
	if p.Bundle != "x" || p.Name != "x" || p.Hash != "hdvb1:x" {
		t.Fatalf("hdvb fields: bundle=%q name=%q hash=%q", p.Bundle, p.Name, p.Hash)
	}
}

func TestPayloadCarriesPerQueryError(t *testing.T) {
	good := &engine.QueryResult{Columns: []string{"a"}, Rows: [][]interface{}{{1}}, RowCount: 1}
	p := BuildPayload(PageInfo{Name: "x"}, "sha256:x", "hdvb1:x", nil, nil, "light", RunInfo{},
		map[string]*engine.QueryResult{"ok": good}, nil, map[string]string{"bad": "syntax error"})
	if p.Queries["ok"].Error != "" {
		t.Fatalf("successful query has error: %q", p.Queries["ok"].Error)
	}
	bad, ok := p.Queries["bad"]
	if !ok {
		t.Fatal("failed query absent from payload (HDVB §7 requires an entry)")
	}
	if bad.Error != "syntax error" {
		t.Fatalf("failed query error: %q", bad.Error)
	}
	if len(bad.Rows) != 0 {
		t.Fatalf("failed query should carry no rows: %v", bad.Rows)
	}
}

func TestBuilderSystemPromptIncludesHDVB(t *testing.T) {
	p := BuilderSystemPrompt(nil)
	for _, want := range []string{"HDVB/1", "{{name}}", "window.DataVizBundle", "immutable", "connection", "queries/<name>.sql"} {
		if !strings.Contains(p, want) {
			t.Errorf("builder system prompt is missing %q", want)
		}
	}
}

func TestBuildHDVBManifestYAML(t *testing.T) {
	m := &Manifest{
		Version:      1,
		Name:         "Sales",
		DataSourceID: 7,
		Parameters:   []ParameterSpec{{Name: "org", Type: "identifier", Immutable: true, Options: []string{"acme"}}},
		Queries:      []QuerySpec{{Name: "q"}},
	}
	out, err := BuildHDVBManifestYAML(m, "sales", "postgres")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hdvb: 1") || !strings.Contains(out, "connection: sales") || !strings.Contains(out, "dialect: postgres") {
		t.Fatalf("hdvb manifest missing fields:\n%s", out)
	}
	if strings.Contains(out, "\ndata_source_id:") {
		t.Fatalf("data_source_id must be nested under extensions:\n%s", out)
	}
	if !strings.Contains(out, "data_source_id: 7") {
		t.Fatalf("data_source_id not preserved under extensions:\n%s", out)
	}
}

// --- multi-connection routing (HDVB §8.9) ---

type recordingExecutor struct {
	tag   string
	calls *[]string
}

func (e *recordingExecutor) Execute(ctx context.Context, sql string, args []any, timeout time.Duration) (*engine.QueryResult, error) {
	*e.calls = append(*e.calls, e.tag)
	return &engine.QueryResult{}, nil
}

type staticResolver struct {
	byName map[string]Executor
	styles map[string]PlaceholderStyle
}

func (r *staticResolver) Resolve(name string) (Executor, PlaceholderStyle, error) {
	e, ok := r.byName[name]
	if !ok {
		return nil, StyleQuestion, fmt.Errorf("source_unavailable: %q", name)
	}
	return e, r.styles[name], nil
}

func TestRunnerRoutesQueriesToConnections(t *testing.T) {
	yaml := "hdvb: 1\nname: multi\nconnection: sales\ndialect: mysql\n" +
		"queries:\n  - name: q_default\n  - name: q_analytics\n    connection: analytics\n    dialect: postgres\n"
	sql := "-- yourql:query q_default\nSELECT 1\n-- yourql:query q_analytics\nSELECT 2\n"
	b, err := ParseBundle(yaml, sql, "<html><script></script></html>")
	if err != nil {
		t.Fatal(err)
	}

	var calls []string
	resolver := &staticResolver{
		byName: map[string]Executor{
			"sales":     &recordingExecutor{tag: "sales", calls: &calls},
			"analytics": &recordingExecutor{tag: "analytics", calls: &calls},
		},
		styles: map[string]PlaceholderStyle{"sales": StyleQuestion, "analytics": StyleDollar},
	}
	runner := &Runner{Executor: &recordingExecutor{tag: "fallback", calls: &calls}, Connections: resolver}
	if _, err := runner.Run(context.Background(), b, RunOptions{}, ValidateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(calls, ","); got != "sales,analytics" {
		t.Fatalf("routed to %q, want sales,analytics", got)
	}
}

func TestRunnerUnknownConnectionIsSourceUnavailable(t *testing.T) {
	yaml := "hdvb: 1\nname: multi\nconnection: sales\nqueries:\n  - name: q1\n    connection: missing\n"
	sql := "-- yourql:query q1\nSELECT 1\n"
	b, err := ParseBundle(yaml, sql, "<html><script></script></html>")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	resolver := &staticResolver{byName: map[string]Executor{"sales": &recordingExecutor{tag: "sales", calls: &calls}}}
	runner := &Runner{Executor: &recordingExecutor{tag: "fallback", calls: &calls}, Connections: resolver}
	res, err := runner.Run(context.Background(), b, RunOptions{}, ValidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Err == nil || res.Err.Category != "source_unavailable" {
		t.Fatalf("err = %#v, want source_unavailable", res.Err)
	}
	if len(calls) != 0 {
		t.Fatalf("executor must not run for a missing connection: %v", calls)
	}
}

func TestMarshalSQLRoundTrip(t *testing.T) {
	qs := []Query{
		{Name: "a", SQL: "SELECT 1"},
		{Name: "b", SQL: "SELECT 2\nFROM t"},
	}
	text := MarshalSQL(qs)
	got, err := ParseSQL(text, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d queries, want 2:\n%s", len(got), text)
	}
	if got[0].Name != "a" || got[0].SQL != "SELECT 1" {
		t.Fatalf("q0 = %#v", got[0])
	}
	if got[1].Name != "b" || got[1].SQL != "SELECT 2\nFROM t" {
		t.Fatalf("q1 = %#v", got[1])
	}
}
