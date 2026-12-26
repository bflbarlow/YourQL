package vizpages

import (
	"context"
	"strings"
	"testing"
	"time"

	"YourQL/pkg/engine"
)

const exampleYAML = `version: 1
name: Monthly revenue
description: Revenue by region.
data_source_id: 1
queries:
  - name: revenue
    parameters:
      - { name: start_month, type: string, required: true }
libraries:
  - { id: chart.js, version: "4.5.1", global: Chart }
render:
  height: 480
  theme: auto
  entry: chart
`

const exampleSQL = `-- yourql:query revenue
SELECT region, month, SUM(amount) AS revenue
FROM orders
WHERE month >= :start_month
GROUP BY region, month
ORDER BY month
`

const exampleHTML = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>t</title>
<style>#chart{height:400px}</style></head>
<body><div id="chart"></div>
<script>window.YourQLVizPage.ready.then(function(p){document.title=p.page.name;});</script>
</body></html>`

func TestParseSQLMarkers(t *testing.T) {
	queries, err := ParseSQL(exampleSQL, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(queries) != 1 || queries[0].Name != "revenue" {
		t.Fatalf("expected one query named revenue, got %+v", queries)
	}
	if !strings.Contains(queries[0].SQL, "SELECT region") {
		t.Fatalf("query body lost: %q", queries[0].SQL)
	}
}

func TestParseSQLDefaultMain(t *testing.T) {
	queries, err := ParseSQL("SELECT 1 AS x", nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(queries) != 1 || queries[0].Name != "main" {
		t.Fatalf("expected main, got %+v", queries)
	}
}

func TestParseSQLMultiple(t *testing.T) {
	sql := `-- yourql:query a
SELECT 1
-- yourql:query b
SELECT 2
`
	queries, err := ParseSQL(sql, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(queries) != 2 || queries[0].Name != "a" || queries[1].Name != "b" {
		t.Fatalf("got %+v", queries)
	}
}

func TestParseSQLDuplicate(t *testing.T) {
	sql := "-- yourql:query a\nSELECT 1\n-- yourql:query a\nSELECT 2\n"
	if _, err := ParseSQL(sql, nil); err == nil {
		t.Fatal("expected duplicate error")
	}
}

func TestParseSQLEmpty(t *testing.T) {
	if _, err := ParseSQL("-- yourql:query a\n-- yourql:query b\nSELECT 1\n", nil); err == nil {
		t.Fatal("expected empty query error")
	}
}

// TestParseManifestToleratesNaturalFields pins the schema against the fields a
// model naturally emits (description on queries/parameters, enabled on publish)
// but that the Go structs originally omitted, which made write_yaml fail with
// "field not found" and left the manifest empty.
func TestParseManifestToleratesNaturalFields(t *testing.T) {
	const y = `version: 1
name: Revenue Overview
description: Revenue overview.
queries:
  - name: monthly
    description: Monthly revenue by order date.
  - name: totals
parameters:
  - name: start_date
    type: date
    control: date
    default: "2003-01-01"
    description: First order date to include.
libraries:
  - id: chart.js
    version: 4.5.1
render:
  entry: page
refresh:
  mode: manual
publish:
  enabled: true
`
	m, err := ParseManifest(y)
	if err != nil {
		t.Fatalf("ParseManifest rejected natural manifest: %v", err)
	}
	if m.Queries[0].Description == "" {
		t.Error("query description not parsed")
	}
	if m.Parameters[0].Description == "" {
		t.Error("parameter description not parsed")
	}
	if !m.Publish.Enabled {
		t.Error("publish.enabled not parsed")
	}
}

func TestExtractPlaceholders(t *testing.T) {
	cases := []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM t WHERE a = :a AND b = :b", []string{"a", "b"}},
		{"SELECT * FROM t WHERE a = :a AND b = :a", []string{"a"}},
		{"SELECT 'literal :nope' FROM t WHERE a = :a", []string{"a"}},
		{"SELECT * FROM t -- :nope\nWHERE a = :a", []string{"a"}},
		{"SELECT a::text FROM t WHERE b = :b", []string{"b"}},
		{"SELECT * FROM t WHERE a := :a", []string{"a"}},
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

func TestBindStyles(t *testing.T) {
	declared := []ParameterSpec{{Name: "a", Type: "string", Required: true}, {Name: "b", Type: "number", Required: true}}
	values := map[string]string{"a": "hello", "b": "42"}

	q, args, err := Bind("SELECT * FROM t WHERE a = :a AND b = :b", StyleQuestion, declared, values)
	if err != nil {
		t.Fatal(err)
	}
	if q != "SELECT * FROM t WHERE a = ? AND b = ?" {
		t.Fatalf("question style: %q", q)
	}
	if len(args) != 2 || args[0] != "hello" || args[1] != float64(42) {
		t.Fatalf("args: %#v", args)
	}

	q, _, _ = Bind("SELECT * FROM t WHERE a = :a AND b = :b", StyleDollar, declared, values)
	if q != "SELECT * FROM t WHERE a = $1 AND b = $2" {
		t.Fatalf("dollar style: %q", q)
	}

	q, _, _ = Bind("SELECT * FROM t WHERE a = :a AND b = :b", StyleAt, declared, values)
	if q != "SELECT * FROM t WHERE a = @p1 AND b = @p2" {
		t.Fatalf("at style: %q", q)
	}
}

func TestBindInjectionStaysValue(t *testing.T) {
	declared := []ParameterSpec{{Name: "a", Type: "string", Required: true}}
	q, args, err := Bind("SELECT * FROM t WHERE a = :a", StyleQuestion, declared, map[string]string{"a": "x'; DROP TABLE t; --"})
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

func TestBindMissingRequired(t *testing.T) {
	declared := []ParameterSpec{{Name: "a", Type: "string", Required: true}}
	if _, _, err := Bind("SELECT :a", StyleQuestion, declared, nil); err == nil {
		t.Fatal("expected missing required error")
	}
}

func TestBindTypeValidation(t *testing.T) {
	declared := []ParameterSpec{{Name: "n", Type: "number", Required: true}}
	if _, _, err := Bind("SELECT :n", StyleQuestion, declared, map[string]string{"n": "abc"}); err == nil {
		t.Fatal("expected number type error")
	}
	declared = []ParameterSpec{{Name: "e", Type: "enum", Options: []string{"a", "b"}}}
	if _, _, err := Bind("SELECT :e", StyleQuestion, declared, map[string]string{"e": "c"}); err == nil {
		t.Fatal("expected enum error")
	}
}

func TestValidateExample(t *testing.T) {
	b, err := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if errs.HasErrors() {
		t.Fatalf("expected valid, got %v", errs)
	}
}

func TestValidateUnknownLibrary(t *testing.T) {
	b, _ := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{}})
	if !errs.HasErrors() {
		t.Fatal("expected unknown library error")
	}
}

func TestValidateNonReadOnly(t *testing.T) {
	sql := "-- yourql:query q\nDELETE FROM t\n"
	yaml := strings.Replace(exampleYAML, "revenue", "q", 1)
	b, err := ParseBundle(yaml, sql, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if !errs.HasErrors() {
		t.Fatal("expected read-only violation")
	}
}

func TestValidateExternalURL(t *testing.T) {
	html := `<!DOCTYPE html><html><head><script src="https://cdn.example.com/x.js"></script></head><body><script>1</script></body></html>`
	b, _ := ParseBundle(exampleYAML, exampleSQL, html)
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if !errs.HasErrors() {
		t.Fatal("expected external URL error")
	}
}

func TestPayloadIndex(t *testing.T) {
	res := &engine.QueryResult{
		Columns:  []string{"region", "revenue"},
		Rows:     [][]interface{}{{"North", 10.0}},
		RowCount: 1,
	}
	p := BuildPayload(PageInfo{ID: 1, Name: "x"}, "sha256:abc", "hdvb1:abc", map[string]string{"m": "1"}, nil, "dark", RunInfo{}, map[string]*engine.QueryResult{"q": res}, nil, nil)
	q := p.Queries["q"]
	if q.Index["region"] != 0 || q.Index["revenue"] != 1 {
		t.Fatalf("bad index: %#v", q.Index)
	}
	if q.RowCount != 1 {
		t.Fatalf("bad row count")
	}
}

func TestAssembleInlines(t *testing.T) {
	b, _ := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	assets := []ResolvedAsset{{LibraryID: "chart.js", Version: "4.5.1", Kind: "js", Content: "window.Chart=function(){};"}}
	doc, err := Assemble(b, nil, assets, AssembleOptions{Nonce: "n1", Theme: "dark", Height: 480})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "window.Chart=function(){};") {
		t.Fatal("library not inlined")
	}
	if !strings.Contains(doc, `data-theme="dark"`) {
		t.Fatal("theme not applied")
	}
	if !strings.Contains(doc, "yourql:ready") {
		t.Fatal("bridge missing")
	}
	// The library script must appear before the page's own script.
	libIdx := strings.Index(doc, "window.Chart=function(){};")
	pageIdx := strings.Index(doc, "window.YourQLVizPage.ready.then")
	if libIdx < 0 || pageIdx < 0 || libIdx > pageIdx {
		t.Fatalf("library not before page script (lib=%d page=%d)", libIdx, pageIdx)
	}
}

// TestAssembleRuntimeEscapeHtml guards the runtime HTML-escape helper. Models
// repeatedly hand-roll an esc() whose entity values get written as the raw
// characters (e.g. "&" instead of "&amp;"), producing a JS syntax error; the
// helper must ship with the correct entity strings and keep the bridge valid.
func TestAssembleRuntimeEscapeHtml(t *testing.T) {
	b, _ := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	assets := []ResolvedAsset{{LibraryID: "chart.js", Version: "4.5.1", Kind: "js", Content: "window.Chart=function(){};"}}
	doc, err := Assemble(b, nil, assets, AssembleOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "escapeHtml: function") {
		t.Fatal("runtime must expose escapeHtml")
	}
	for _, want := range []string{`"&amp;"`, `"&lt;"`, `"&gt;"`, `"&quot;"`, `"&#39;"`} {
		if !strings.Contains(doc, want) {
			t.Fatalf("escapeHtml entity %s missing or mangled", want)
		}
	}
	if err := ValidateHTMLScripts(doc); err != nil {
		t.Fatalf("assembled document has an invalid script: %v", err)
	}
}

func TestAssembleMissingAsset(t *testing.T) {
	b, _ := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	if _, err := Assemble(b, nil, nil, AssembleOptions{}); err == nil {
		t.Fatal("expected asset_unavailable")
	}
}

func TestBundleHashStable(t *testing.T) {
	a := BundleHash("y", "s", "h")
	b := BundleHash("y", "s", "h")
	c := BundleHash("y", "s", "h2")
	if a != b || a == c {
		t.Fatal("hash not stable/unique")
	}
}

// TestBundleHashVector pins the shared bundle_hash test vector agreed with the
// YourQL Online team (YOURQL_ONLINE_RECEIVE_SPEC.md §5 step 5). Both sides must
// produce this exact value for these exact three artifacts. If this test fails,
// the canonical byte recipe has changed and the wire contract is broken:
// sha256("yourql-vizpage-v1\x00" || yaml || "\x00" || sql || "\x00" || html)
//
// Vector is published in documentation/BUNDLE_HASH_TEST_VECTOR.md.
func TestBundleHashVector(t *testing.T) {
	const (
		yaml = "version: 1\nname: Vector\nqueries:\n  - name: main\n    max_rows: 10\nrender:\n  height: 300\n  theme: light\n  entry: page\npublish:\n  visibility: private\n  mode: snapshot\n"
		sql  = "-- yourql:query main\nSELECT 1 AS n\n"
		html = "<div id=\"app\"></div>\n"
		want = "sha256:20ecdceb6c57db2f9a5dcad09f2dacc3609e55ea8e7d9b803576c2253941b818"
	)
	if got := BundleHash(yaml, sql, html); got != want {
		t.Fatalf("bundle_hash vector drift:\n got %s\nwant %s", got, want)
	}
}

// ---- runner ----

type fakeExecutor struct {
	result  *engine.QueryResult
	err     error
	lastSQL string
	lastArg []any
	calls   int
}

func (f *fakeExecutor) Execute(ctx context.Context, sql string, args []any, timeout time.Duration) (*engine.QueryResult, error) {
	f.calls++
	f.lastSQL = sql
	f.lastArg = args
	return f.result, f.err
}

type fakeResolver struct{}

func (fakeResolver) Resolve(libs []LibraryRef) ([]ResolvedAsset, error) {
	out := make([]ResolvedAsset, 0, len(libs))
	for _, l := range libs {
		out = append(out, ResolvedAsset{LibraryID: l.ID, Version: l.Version, Kind: "js", Content: "/* " + l.ID + " */"})
	}
	return out, nil
}

func TestRunnerSuccess(t *testing.T) {
	b, err := ParseBundle(exampleYAML, exampleSQL, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	fe := &fakeExecutor{result: &engine.QueryResult{Columns: []string{"region"}, Rows: [][]interface{}{{"North"}}, RowCount: 1}}
	r := &Runner{Executor: fe, Assets: fakeResolver{}}
	res, err := r.Run(context.Background(), b, RunOptions{PageID: 0, Params: map[string]string{"start_month": "2025-01"}, Theme: "light", Style: StyleQuestion}, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" {
		t.Fatalf("status=%s err=%v", res.Status, res.Err)
	}
	if fe.calls != 1 {
		t.Fatalf("expected 1 execution, got %d", fe.calls)
	}
	if !strings.Contains(fe.lastSQL, "?") {
		t.Fatalf("expected bound placeholder, got %q", fe.lastSQL)
	}
	if len(fe.lastArg) != 1 || fe.lastArg[0] != "2025-01" {
		t.Fatalf("args: %#v", fe.lastArg)
	}
	if !strings.Contains(res.Document, "/* chart.js */") {
		t.Fatal("document missing inlined asset")
	}
}

func TestRunnerPartialFailure(t *testing.T) {
	yaml := "version: 1\nname: two\ndata_source_id: 1\nqueries:\n  - name: a\n  - name: b\nlibraries: []\n"
	sql := "-- yourql:query a\nSELECT 1 AS x\n-- yourql:query b\nSELECT 2 AS y\n"
	html := "<!DOCTYPE html><html><body><script>1</script></body></html>"
	b, err := ParseBundle(yaml, sql, html)
	if err != nil {
		t.Fatal(err)
	}
	fe := &failSecondExecutor{}
	r := &Runner{Executor: fe}
	res, err := r.Run(context.Background(), b, RunOptions{Style: StyleQuestion}, ValidateOptions{AllowedLibraries: map[string]bool{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "error" {
		t.Fatalf("expected error status, got %s", res.Status)
	}
	if res.Payload == nil || len(res.Payload.Queries) == 0 {
		t.Fatal("expected partial payload")
	}
	if _, ok := res.Payload.Queries["a"]; !ok {
		t.Fatal("first query result should survive a second-query failure")
	}
}

type failSecondExecutor struct{ n int }

func (f *failSecondExecutor) Execute(ctx context.Context, sql string, args []any, timeout time.Duration) (*engine.QueryResult, error) {
	f.n++
	if f.n == 2 {
		return nil, context.DeadlineExceeded
	}
	return &engine.QueryResult{Columns: []string{"x"}, Rows: [][]interface{}{{1}}, RowCount: 1}, nil
}

func TestRepairInjectsAndPins(t *testing.T) {
	yamlText := `version: 1
name: Sales
render:
  entry: index.html
libraries:
  - id: chart.js
    version: "4.4.1"
queries:
  - name: sales
`
	html := `<!DOCTYPE html><html><body><canvas id="c"></canvas>
<script src="https://cdn.jsdelivr.net/npm/chart.js@4.4.1/dist/chart.umd.min.js"></script>
<script>window.YourQLVizPage.ready.then(function(){ new Chart(document.getElementById("c"), {}); });</script>
</body></html>`
	b, err := ParseBundle(yamlText, "-- yourql:query sales\nSELECT 1 AS x", html)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	notes := Repair(b, RepairOptions{
		DataSourceID:     7,
		AllowedLibraries: map[string]string{"chart.js": "4.5.1", "d3": "7.9.0"},
	})
	if b.Manifest.DataSourceID != 7 {
		t.Fatalf("data_source_id not injected: %d", b.Manifest.DataSourceID)
	}
	if b.Manifest.Render.Entry != "chart" {
		t.Fatalf("render.entry not coerced: %q", b.Manifest.Render.Entry)
	}
	if len(b.Manifest.Libraries) != 1 || b.Manifest.Libraries[0].Version != "4.5.1" {
		t.Fatalf("library not pinned: %+v", b.Manifest.Libraries)
	}
	if strings.Contains(b.HTMLText, "cdn.jsdelivr.net") {
		t.Fatalf("external URL not stripped:\n%s", b.HTMLText)
	}
	if len(notes) == 0 {
		t.Fatal("expected repair notes")
	}
	// The repaired bundle must now validate.
	if errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true, "d3": true}}); errs.HasErrors() {
		t.Fatalf("repaired bundle still invalid: %v", errs)
	}
	// And the re-marshalled YAML must round-trip.
	if _, err := ParseManifest(b.YAMLText); err != nil {
		t.Fatalf("re-marshalled YAML does not parse: %v\n%s", err, b.YAMLText)
	}
}

func TestRepairDeclaresMappedLibraryFromURL(t *testing.T) {
	yamlText := "version: 1\nname: T\nqueries:\n  - name: main\n"
	html := `<html><body><script src="https://unpkg.com/echarts@5.5.1/dist/echarts.min.js"></script><script>x()</script></body></html>`
	b, err := ParseBundle(yamlText, "-- yourql:query main\nSELECT 1", html)
	if err != nil {
		t.Fatal(err)
	}
	Repair(b, RepairOptions{DataSourceID: 3, AllowedLibraries: map[string]string{"echarts": "5.5.1"}})
	if len(b.Manifest.Libraries) != 1 || b.Manifest.Libraries[0].ID != "echarts" {
		t.Fatalf("echarts not declared from URL: %+v", b.Manifest.Libraries)
	}
	if strings.Contains(b.HTMLText, "unpkg.com") {
		t.Fatal("external URL not stripped")
	}
}

func TestExtractFencedArtifacts(t *testing.T) {
	content := "Here is the page.\n\n```html\n<!DOCTYPE html><html><body>hi</body></html>\n```\n\nAnd the manifest:\n```yaml\nversion: 1\nname: X\n```\n"
	sql, html, yaml := ExtractFencedArtifacts(content)
	if sql != "" {
		t.Errorf("unexpected sql: %q", sql)
	}
	if !strings.Contains(html, "<!DOCTYPE html>") {
		t.Errorf("html: %q", html)
	}
	if !strings.Contains(yaml, "version: 1") {
		t.Errorf("yaml: %q", yaml)
	}
}

func TestExtractFencedArtifactsUntaggedHTML(t *testing.T) {
	content := "Sure!\n<!DOCTYPE html>\n<html><body>x</body></html>\ntrailing prose"
	_, html, _ := ExtractFencedArtifacts(content)
	if !strings.HasSuffix(html, "</html>") || strings.Contains(html, "trailing") {
		t.Fatalf("html: %q", html)
	}
}

// TestValidatePageLevelParams verifies a parameter declared at the page level is
// usable by any query, and that only a query's OWN unused parameters are
// reported (a page-level parameter may legitimately be used by only some
// queries).
func TestValidatePageLevelParams(t *testing.T) {
	yaml := `version: 1
name: Customer profile
data_source_id: 1
queries:
  - name: profile
  - name: customers
parameters:
  - { name: customer, type: number, label: Customer, default: "141" }
libraries:
  - { id: chart.js, version: "4.5.1" }
render:
  height: 400
  theme: auto
  entry: page
`
	sql := `-- yourql:query profile
SELECT * FROM customers WHERE customerNumber = :customer

-- yourql:query customers
SELECT customerNumber FROM customers
`
	b, err := ParseBundle(yaml, sql, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if errs.HasErrors() {
		t.Fatalf("page-level param should be usable by queries, got %v", errs)
	}
}

// TestValidateQueryOwnUnusedParamStillReported guards that a query's OWN
// declared-but-unused parameter is still an error even though page-level
// parameters are exempt from the "must be used" rule.
func TestValidateQueryOwnUnusedParamStillReported(t *testing.T) {
	yaml := `version: 1
name: t
data_source_id: 1
queries:
  - name: q
    parameters:
      - { name: unused, type: string }
libraries:
  - { id: chart.js, version: "4.5.1" }
render: { height: 400, entry: chart }
`
	sql := "-- yourql:query q\nSELECT 1 AS x\n"
	b, err := ParseBundle(yaml, sql, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if !errs.HasErrors() {
		t.Fatal("a query's own declared-but-unused parameter should be an error")
	}
}

// TestEffectiveQueryParams verifies page-level and query-level params are
// merged, with the query-level spec overriding the page-level one by name.
func TestEffectiveQueryParams(t *testing.T) {
	m := &Manifest{
		Parameters: []ParameterSpec{
			{Name: "customer", Type: "number", Default: "141"},
			{Name: "region", Type: "string"},
		},
		Queries: []QuerySpec{
			{Name: "q", Parameters: []ParameterSpec{{Name: "customer", Type: "string"}}},
		},
	}
	got := EffectiveQueryParams(m, "q")
	if len(got) != 2 {
		t.Fatalf("expected 2 merged params, got %d: %+v", len(got), got)
	}
	byName := map[string]ParameterSpec{}
	for _, p := range got {
		byName[p.Name] = p
	}
	if byName["customer"].Type != "string" {
		t.Fatalf("query-level spec should override page-level: %+v", byName["customer"])
	}
	if byName["region"].Type != "string" {
		t.Fatalf("page-level param missing: %+v", byName["region"])
	}
}

// TestBindPageLevelParam verifies a page-level parameter (with its default) is
// bound into a query that uses it, without a query-level declaration.
func TestBindPageLevelParam(t *testing.T) {
	m := &Manifest{Parameters: []ParameterSpec{{Name: "customer", Type: "number", Default: "141"}}}
	declared := EffectiveQueryParams(m, "profile")
	sql, args, err := Bind("SELECT * FROM customers WHERE customerNumber = :customer", StyleQuestion, declared, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if sql != "SELECT * FROM customers WHERE customerNumber = ?" {
		t.Fatalf("unexpected bound sql: %q", sql)
	}
	if len(args) != 1 || args[0] != float64(141) {
		t.Fatalf("expected default 141 bound, got %#v", args)
	}
}

// TestValidateReportFilters verifies report filters are accepted without any
// SQL placeholder, and that controls are validated.
func TestValidateReportFilters(t *testing.T) {
	yaml := `version: 1
name: t
data_source_id: 1
queries:
  - name: q
parameters:
  - { name: customer, type: number, control: select, options: ["141", "142"] }
filters:
  - { name: productLine, type: enum, control: radio, options: ["Cars", "Bikes"], default: Cars }
  - { name: from, type: date, control: date }
libraries:
  - { id: chart.js, version: "4.5.1" }
render: { height: 400, entry: chart }
`
	sql := "-- yourql:query q\nSELECT * FROM orders WHERE customerNumber = :customer\n"
	b, err := ParseBundle(yaml, sql, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if errs.HasErrors() {
		t.Fatalf("report filters should validate, got %v", errs)
	}
}

// TestValidateFilterControlRules covers bad controls and select/radio without
// options.
func TestValidateFilterControlRules(t *testing.T) {
	yaml := `version: 1
name: t
data_source_id: 1
queries:
  - name: q
filters:
  - { name: a, type: string, control: dial }
  - { name: b, type: string, control: select }
libraries:
  - { id: chart.js, version: "4.5.1" }
render: { height: 400, entry: chart }
`
	sql := "-- yourql:query q\nSELECT 1 AS x\n"
	b, _ := ParseBundle(yaml, sql, exampleHTML)
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if !errs.HasErrors() {
		t.Fatal("expected control validation errors")
	}
	joined := errs.Error()
	if !strings.Contains(joined, "unknown control") || !strings.Contains(joined, "must declare options") {
		t.Fatalf("expected control errors, got %v", errs)
	}
}

// TestValidateFilterParamNameCollision verifies a name cannot be both a query
// parameter and a report filter.
func TestValidateFilterParamNameCollision(t *testing.T) {
	yaml := `version: 1
name: t
data_source_id: 1
queries:
  - name: q
parameters:
  - { name: customer, type: number }
filters:
  - { name: customer, type: string }
libraries:
  - { id: chart.js, version: "4.5.1" }
render: { height: 400, entry: chart }
`
	sql := "-- yourql:query q\nSELECT * FROM orders WHERE customerNumber = :customer\n"
	b, _ := ParseBundle(yaml, sql, exampleHTML)
	errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}})
	if !errs.HasErrors() {
		t.Fatal("expected a parameter/filter name collision error")
	}
}

// TestSplitValues verifies a merged value map is split into query parameters
// and report filters by the manifest's filter declarations.
func TestSplitValues(t *testing.T) {
	m := &Manifest{Filters: []ParameterSpec{{Name: "productLine"}, {Name: "from"}}}
	params, filters := SplitValues(m, map[string]string{
		"customer":    "141",
		"productLine": "Cars",
		"from":        "2025-01-01",
	})
	if len(params) != 1 || params["customer"] != "141" {
		t.Fatalf("unexpected params: %#v", params)
	}
	if len(filters) != 2 || filters["productLine"] != "Cars" || filters["from"] != "2025-01-01" {
		t.Fatalf("unexpected filters: %#v", filters)
	}
}

// TestBuildPayloadSeparatesParamsAndFilters verifies the payload carries query
// parameters and report filters in separate fields.
func TestBuildPayloadSeparatesParamsAndFilters(t *testing.T) {
	res := &engine.QueryResult{Columns: []string{"x"}, Rows: [][]interface{}{{1}}, RowCount: 1}
	p := BuildPayload(PageInfo{ID: 1, Name: "x"}, "sha256:abc", "hdvb1:abc",
		map[string]string{"customer": "141"}, map[string]string{"productLine": "Cars"},
		"dark", RunInfo{}, map[string]*engine.QueryResult{"q": res}, nil, nil)
	if p.Params["customer"] != "141" {
		t.Fatalf("params not carried: %#v", p.Params)
	}
	if p.Filters["productLine"] != "Cars" {
		t.Fatalf("filters not carried: %#v", p.Filters)
	}
	if _, ok := p.Params["productLine"]; ok {
		t.Fatal("filter leaked into params")
	}
}

// TestRepairSynthesizesQueries verifies that a manifest with an empty queries
// list but SQL query markers is repaired by declaring the missing queries.
func TestRepairSynthesizesQueries(t *testing.T) {
	yaml := `version: 1
name: t
queries: []
libraries:
  - { id: chart.js, version: "4.5.1" }
render: { height: 400, entry: chart }
`
	sql := "-- yourql:query a\nSELECT 1 AS x\n-- yourql:query b\nSELECT 2 AS y\n"
	b, err := ParseBundle(yaml, sql, exampleHTML)
	if err != nil {
		t.Fatal(err)
	}
	Repair(b, RepairOptions{DataSourceID: 7, AllowedLibraries: map[string]string{"chart.js": "4.5.1"}})
	if len(b.Manifest.Queries) != 2 {
		t.Fatalf("expected 2 synthesized queries, got %#v", b.Manifest.Queries)
	}
	if !strings.Contains(b.YAMLText, "name: a") || !strings.Contains(b.YAMLText, "name: b") {
		t.Fatalf("yaml not updated: %s", b.YAMLText)
	}
	// The repaired bundle must now validate.
	b2, _ := ParseBundle(b.YAMLText, b.SQLText, b.HTMLText)
	if errs := Validate(b2, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}}); errs.HasErrors() {
		t.Fatalf("repaired bundle should validate, got %v", errs)
	}
}

// TestRepairKeepsInlineBodyOfExternalScript verifies that stripping an external
// <script src> that also carries an inline body keeps the body as an inline
// script rather than deleting the code.
func TestRepairKeepsInlineBodyOfExternalScript(t *testing.T) {
	html := `<html><head><script src="https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js">
const c = new Chart();</script></head><body></body></html>`
	yaml := "version: 1\nname: t\nqueries:\n  - name: q\nrender: { height: 400, entry: chart }\n"
	b, err := ParseBundle(yaml, "-- yourql:query q\nSELECT 1 AS x\n", html)
	if err != nil {
		t.Fatal(err)
	}
	Repair(b, RepairOptions{AllowedLibraries: map[string]string{"chart.js": "4.5.1"}})
	if strings.Contains(b.HTMLText, "https://") {
		t.Fatalf("external url not stripped: %s", b.HTMLText)
	}
	if !strings.Contains(b.HTMLText, "new Chart()") {
		t.Fatalf("inline body lost: %s", b.HTMLText)
	}
	if !hasLibrary(b.Manifest, "chart.js") {
		t.Fatal("chart.js not declared")
	}
	if errs := Validate(b, ValidateOptions{AllowedLibraries: map[string]bool{"chart.js": true}}); errs.HasErrors() {
		t.Fatalf("should be valid, got %v", errs)
	}
}

// TestRepairMovesPlaceholderFilterToParams verifies that a control filed under
// filters but used as a :placeholder in SQL is moved to query parameters.
func TestRepairMovesPlaceholderFilterToParams(t *testing.T) {
	yaml := "version: 1\nname: t\nqueries:\n  - name: q\nfilters:\n  - { name: customer, type: string }\nrender: { height: 400, entry: chart }\n"
	sql := "-- yourql:query q\nSELECT * FROM orders WHERE customer = :customer\n"
	b, _ := ParseBundle(yaml, sql, exampleHTML)
	Repair(b, RepairOptions{})
	if len(b.Manifest.Filters) != 0 {
		t.Fatalf("filter not moved: %#v", b.Manifest.Filters)
	}
	found := false
	for _, p := range b.Manifest.Parameters {
		if p.Name == "customer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("not in parameters: %#v", b.Manifest.Parameters)
	}
	b2, _ := ParseBundle(b.YAMLText, b.SQLText, b.HTMLText)
	if errs := Validate(b2, ValidateOptions{}); errs.HasErrors() {
		t.Fatalf("expected valid bundle, got %v", errs)
	}
}

// TestRepairDropsReportFilters verifies that a report-filter block that is not
// used by the SQL is dropped: the top bar is for query parameters only, and
// client-side filters belong in the HTML.
func TestRepairDropsReportFilters(t *testing.T) {
	yaml := "version: 1\nname: t\nqueries:\n  - name: q\nfilters:\n  - { name: region, type: string, control: select, options: [a, b] }\nrender: { height: 400, entry: chart }\n"
	b, _ := ParseBundle(yaml, "-- yourql:query q\nSELECT * FROM t\n", exampleHTML)
	notes := Repair(b, RepairOptions{})
	if len(b.Manifest.Filters) != 0 {
		t.Fatalf("filters not dropped: %#v", b.Manifest.Filters)
	}
	found := false
	for _, n := range notes {
		if strings.Contains(n, "ignored") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a drop note, got %v", notes)
	}
}
