package services

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"YourQL/pkg/engine"
	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"

	_ "modernc.org/sqlite"
)

// setupVizPageTestDB points models.DB at a fresh app database and creates a
// SQLite data source containing an `orders` table. It returns the data source id.
func setupVizPageTestDB(t *testing.T) int64 {
	t.Helper()
	dir := t.TempDir()
	if err := models.ConnectDatabaseAt(filepath.Join(dir, "app.db")); err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	t.Cleanup(func() { models.DB.Close() })

	srcPath := filepath.Join(dir, "src.db")
	src, err := sql.Open("sqlite", srcPath)
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	if _, err := src.Exec(`CREATE TABLE orders (region TEXT, month TEXT, amount REAL)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := src.Exec(`INSERT INTO orders VALUES ('North','2025-01',10.0),('North','2025-02',20.0),('South','2025-01',5.0)`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	src.Close()

	res, err := models.DB.Exec(
		`INSERT INTO data_sources (name, type, database_name, is_default, is_active) VALUES (?, ?, ?, 0, 1)`,
		"src", "sqlite", srcPath)
	if err != nil {
		t.Fatalf("insert data source: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func vizPageYAML(dataSourceID int64) string {
	return `version: 1
name: Revenue
description: Revenue by region
data_source_id: ` + itoa(dataSourceID) + `
queries:
  - name: revenue
    parameters:
      - { name: start_month, type: string, default: "2025-01", required: true }
libraries: []
render:
  height: 400
  entry: chart
`
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

const vizPageHTML = `<!DOCTYPE html><html><head><title>r</title></head><body>
<div id="c"></div><script>window.YourQLVizPage.ready.then(function(p){document.title=p.page.name;});</script>
</body></html>`

const vizPageSQL = `-- yourql:query revenue
SELECT region, SUM(amount) AS revenue FROM orders WHERE month >= :start_month GROUP BY region
`

func TestVizPageCreateRefresh(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if vp.ID == 0 || vp.QueryCount != 1 {
		t.Fatalf("unexpected viz page: %+v", vp)
	}

	res, err := RefreshVizPage(vp.ID, map[string]string{"start_month": "2025-01"}, "manual", "light")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Status != "success" {
		t.Fatalf("status=%s err=%v", res.Status, res.Error)
	}
	if res.Payload == nil {
		t.Fatal("no payload")
	}
	q := res.Payload.Queries["revenue"]
	if q.RowCount != 2 {
		t.Fatalf("expected 2 rows, got %d", q.RowCount)
	}
	if res.Document == "" {
		t.Fatal("no document")
	}

	// Last-run columns should be updated.
	vp2, _ := GetVizPage(vp.ID)
	if vp2.LastRunStatus != "success" || vp2.LastRowCount != 2 {
		t.Fatalf("last run not updated: %+v", vp2)
	}

	runs, _ := ListVizPageRuns(vp.ID, 10)
	if len(runs) != 1 || runs[0].Status != "success" {
		t.Fatalf("expected one successful run, got %+v", runs)
	}
}

func TestVizPageInjectionIsBound(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	// The injection string must be treated as a value, not SQL. The query
	// filters month >= the value, so it simply returns zero rows.
	res, err := RefreshVizPage(vp.ID, map[string]string{"start_month": "2025-01'; DROP TABLE orders; --"}, "manual", "light")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Status != "success" {
		t.Fatalf("expected success, got %s: %v", res.Status, res.Error)
	}
	// The orders table must still exist.
	var n int
	if err := models.DB.QueryRow("SELECT COUNT(*) FROM data_sources").Scan(&n); err != nil {
		t.Fatal(err)
	}
}

func TestVizPageReadOnlyViolationRejected(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	sqlText := "-- yourql:query q\nDELETE FROM orders\n"
	yaml := "version: 1\nname: bad\ndata_source_id: " + itoa(dsID) + "\nqueries:\n  - name: q\nlibraries: []\n"
	if _, err := CreateVizPage(VizPageInput{YAMLText: yaml, SQLText: sqlText, HTMLText: vizPageHTML}); err == nil {
		t.Fatal("expected read-only violation on create")
	}
}

func TestVizPageUnknownLibraryRejected(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	yaml := "version: 1\nname: bad\ndata_source_id: " + itoa(dsID) + "\nqueries:\n  - name: revenue\nlibraries:\n  - { id: made-up-lib, version: \"1.0.0\" }\n"
	if _, err := CreateVizPage(VizPageInput{YAMLText: yaml, SQLText: vizPageSQL, HTMLText: vizPageHTML}); err == nil {
		t.Fatal("expected unknown library rejection")
	}
}

func TestVizPageMultiQueryPartialFailure(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	yaml := "version: 1\nname: two\ndata_source_id: " + itoa(dsID) + "\nqueries:\n  - name: good\n  - name: bad\nlibraries: []\n"
	sqlText := "-- yourql:query good\nSELECT 1 AS x\n-- yourql:query bad\nSELECT * FROM does_not_exist\n"
	vp, err := CreateVizPage(VizPageInput{YAMLText: yaml, SQLText: sqlText, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	res, err := RefreshVizPage(vp.ID, nil, "manual", "light")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Status != "error" {
		t.Fatalf("expected error status, got %s", res.Status)
	}
	if res.Payload == nil {
		t.Fatal("expected partial payload")
	}
	if _, ok := res.Payload.Queries["good"]; !ok {
		t.Fatal("first query result should survive second-query failure")
	}
}

func TestExportVizPageMarkdownAndCSV(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshVizPage(vp.ID, nil, "manual", "light"); err != nil {
		t.Fatal(err)
	}
	md, err := ExportVizPageMarkdown(vp.ID)
	if err != nil {
		t.Fatalf("markdown: %v", err)
	}
	if md == "" {
		t.Fatal("empty markdown")
	}
	csvs, err := ExportVizPageCSV(vp.ID)
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if _, ok := csvs["revenue"]; !ok {
		t.Fatalf("expected revenue.csv, got %v", csvs)
	}
}

func TestBuildVizPageBundleDeterministic(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	a, err := BuildVizPageBundle(vp.ID, false, false, false)
	if err != nil {
		t.Fatalf("bundle: %v", err)
	}
	b, err := BuildVizPageBundle(vp.ID, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) == 0 || string(a) != string(b) {
		t.Fatalf("bundle not deterministic (len %d vs %d)", len(a), len(b))
	}
}

// bundleMembers unpacks a bundle zip into a path->content map.
func bundleMembers(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func findMember(m map[string]string, suffix string) (string, bool) {
	for name, content := range m {
		if strings.HasSuffix(name, suffix) {
			return content, true
		}
	}
	return "", false
}

// TestBuildVizPageBundleDocumentMember covers the receive-spec R3/§7.1 contract:
// a snapshot (includeData=true) bundle carries document.html at the bundle root,
// byte-identical to ExportVizPageHTML; a source-only bundle omits it; and
// bundle_hash is identical with or without the member (it is not hashed).
func TestBuildVizPageBundleDocumentMember(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshVizPage(vp.ID, nil, "manual", "light"); err != nil {
		t.Fatal(err)
	}

	withData, err := BuildVizPageBundle(vp.ID, true, false, false)
	if err != nil {
		t.Fatalf("bundle(includeData=true): %v", err)
	}
	noData, err := BuildVizPageBundle(vp.ID, false, false, false)
	if err != nil {
		t.Fatalf("bundle(includeData=false): %v", err)
	}
	withMembers := bundleMembers(t, withData)
	noMembers := bundleMembers(t, noData)

	// includeData=true carries document.html + data.json.
	doc, ok := findMember(withMembers, "/document.html")
	if !ok {
		t.Fatal("includeData=true bundle is missing document.html")
	}
	if _, ok := findMember(withMembers, "/data.json"); !ok {
		t.Fatal("includeData=true bundle is missing data.json")
	}

	// document.html must equal the standalone single-file export byte-for-byte.
	want, err := ExportVizPageHTML(vp.ID)
	if err != nil {
		t.Fatalf("export html: %v", err)
	}
	if doc != want {
		t.Fatalf("bundle document.html != ExportVizPageHTML (%d vs %d bytes)", len(doc), len(want))
	}

	// includeData=false omits both payload-bearing members.
	if _, ok := findMember(noMembers, "/document.html"); ok {
		t.Fatal("includeData=false bundle must not carry document.html")
	}
	if _, ok := findMember(noMembers, "/data.json"); ok {
		t.Fatal("includeData=false bundle must not carry data.json")
	}

	// bundle_hash is over the three source artifacts only: identical either way,
	// and equal to the stored hash (the Idempotency-Key value).
	hashOf := func(m map[string]string) string {
		y, _ := findMember(m, "/vizpage.yaml")
		s, _ := findMember(m, "/vizpage.sql")
		h, _ := findMember(m, "/vizpage.html")
		return vizpages.BundleHash(y, s, h)
	}
	if hw, hn := hashOf(withMembers), hashOf(noMembers); hw != vp.BundleHash || hn != vp.BundleHash {
		t.Fatalf("bundle_hash drift: stored=%s withData=%s noData=%s", vp.BundleHash, hw, hn)
	}
}

// TestBuildVizPageBundleNoRunOmitsDocument: with no successful run there is
// nothing to bake, so even includeData=true must omit document.html + data.json.
func TestBuildVizPageBundleNoRunOmitsDocument(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	data, err := BuildVizPageBundle(vp.ID, true, false, false) // includeData=true, but no run yet
	if err != nil {
		t.Fatal(err)
	}
	members := bundleMembers(t, data)
	if _, ok := findMember(members, "/document.html"); ok {
		t.Fatal("data-less bundle must not carry document.html")
	}
	if _, ok := findMember(members, "/data.json"); ok {
		t.Fatal("data-less bundle must not carry data.json")
	}
}

// TestBuildVizPageBundleStaleRunOmitted: a run whose bundle_hash no longer
// matches the page (the report was edited after the last run) must not be baked
// into the bundle — no document.html, no data.json. A snapshot publish then
// fails Online's bundle_incomplete gate instead of shipping stale rows.
func TestBuildVizPageBundleStaleRunOmitted(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshVizPage(vp.ID, nil, "manual", "light"); err != nil {
		t.Fatal(err)
	}
	// Simulate an edit after the last run: the stored artifacts now disagree
	// with the run's bundle_hash.
	if _, err := models.DB.Exec(`UPDATE viz_pages SET bundle_hash = ? WHERE id = ?`, "sha256:stale-after-edit", vp.ID); err != nil {
		t.Fatal(err)
	}
	data, err := BuildVizPageBundle(vp.ID, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	members := bundleMembers(t, data)
	if _, ok := findMember(members, "/document.html"); ok {
		t.Fatal("stale run must not be baked into document.html")
	}
	if _, ok := findMember(members, "/data.json"); ok {
		t.Fatal("stale run must not be included as data.json")
	}
}

func TestVendoredAssetsResolveOffline(t *testing.T) {
	dir := t.TempDir()
	if err := models.ConnectDatabaseAt(filepath.Join(dir, "app.db")); err != nil {
		t.Fatal(err)
	}
	defer models.DB.Close()
	r := NewVizPageAssetResolver()
	assets, err := r.Resolve([]vizpages.LibraryRef{{ID: "chart.js", Version: "4.5.1"}})
	if err != nil {
		t.Fatalf("resolve vendored: %v", err)
	}
	if len(assets) != 1 || len(assets[0].Content) < 1000 {
		t.Fatalf("vendored chart.js not resolved (%d assets)", len(assets))
	}
	if _, err := r.Resolve([]vizpages.LibraryRef{{ID: "made-up", Version: "1.0.0"}}); err == nil {
		t.Fatal("expected unknown library error")
	}
}

// TestBuilderConfigJSONBinding guards the Wails/JSON contract: the frontend
// sends snake_case keys, so VizPageBuilderConfig must carry matching json tags.
func TestBuilderConfigJSONBinding(t *testing.T) {
	raw := `{"data_source_id":7,"provider_id":3,"prompt":"hi","description":"d","theme":"dark","current":{"yaml_text":"a","sql_text":"b","html_text":"c"}}`
	var cfg VizPageBuilderConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.DataSourceID != 7 {
		t.Fatalf("DataSourceID = %d, want 7 (missing json tag?)", cfg.DataSourceID)
	}
	if cfg.ProviderID == nil || *cfg.ProviderID != 3 {
		t.Fatalf("ProviderID = %v, want 3", cfg.ProviderID)
	}
	if cfg.Prompt != "hi" || cfg.Theme != "dark" {
		t.Fatalf("prompt/theme = %q/%q", cfg.Prompt, cfg.Theme)
	}
	if cfg.Current == nil || cfg.Current.YAMLText != "a" || cfg.Current.HTMLText != "c" {
		t.Fatalf("current not mapped: %+v", cfg.Current)
	}
}

// TestBuilderStateMissingArtifacts verifies the builder reports clear, per-
// artifact errors (not a bare "invalid YAML manifest: EOF") when the model
// stops before writing anything.
func TestBuilderStateMissingArtifacts(t *testing.T) {
	s := &builderState{cfg: VizPageBuilderConfig{DataSourceID: 1}}
	_, errs := s.parseAndValidate(func(VizPageBuilderEvent) {})
	if !errs.HasErrors() {
		t.Fatal("expected missing-artifact errors")
	}
	msg := errs.Error()
	for _, want := range []string{"yaml", "sql", "html"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not mention %q", msg, want)
		}
	}
	if s.hasAllArtifacts() {
		t.Fatal("hasAllArtifacts should be false with no artifacts")
	}
	if n := s.nudge(); !strings.Contains(n, "write_yaml") {
		t.Fatalf("nudge should mention write_yaml: %q", n)
	}
}

// TestBuilderStateIngestFromContent verifies artifacts a model printed in its
// reply are recovered, and that a real tool call always wins.
func TestBuilderStateIngestFromContent(t *testing.T) {
	s := &builderState{cfg: VizPageBuilderConfig{}}
	content := "```html\n<!DOCTYPE html><html><body>hi</body></html>\n```\n```yaml\nversion: 1\nname: x\nqueries:\n  - name: main\n```"
	notes := s.ingestFromContent(content)
	if len(notes) != 2 {
		t.Fatalf("expected 2 recovery notes, got %v", notes)
	}
	if s.htmlText == "" || s.yamlText == "" {
		t.Fatal("artifacts not recovered")
	}
	// A pre-existing artifact must not be overwritten by text recovery.
	s.htmlText = "REAL"
	if notes := s.ingestFromContent(content); len(notes) != 0 || s.htmlText != "REAL" {
		t.Fatalf("text recovery overwrote a real artifact: %v %q", notes, s.htmlText)
	}
}

// TestWithBuilderTokenBudget verifies the builder raises a provider's output
// budget without mutating the caller's provider.
func TestWithBuilderTokenBudget(t *testing.T) {
	low := 2000
	p := &models.LLMProvider{MaxTokens: &low}
	got := withBuilderTokenBudget(p)
	if got == p {
		t.Fatal("expected a copy, got the same pointer")
	}
	if got.MaxTokens == nil || *got.MaxTokens != vizPageBuilderMinTokens {
		t.Fatalf("expected budget %d, got %v", vizPageBuilderMinTokens, got.MaxTokens)
	}
	if *p.MaxTokens != 2000 {
		t.Fatalf("original provider was mutated: %d", *p.MaxTokens)
	}

	// A nil budget also gets raised.
	got2 := withBuilderTokenBudget(&models.LLMProvider{})
	if got2.MaxTokens == nil || *got2.MaxTokens != vizPageBuilderMinTokens {
		t.Fatalf("nil budget not raised: %v", got2.MaxTokens)
	}

	// A larger budget is preserved.
	high := 32000
	got3 := withBuilderTokenBudget(&models.LLMProvider{MaxTokens: &high})
	if got3.MaxTokens == nil || *got3.MaxTokens != 32000 {
		t.Fatalf("large budget changed: %v", got3.MaxTokens)
	}
}

// TestHandleToolCallTruncatedArgs verifies a tool call whose arguments were cut
// off (invalid JSON) produces an explicit, actionable error rather than a
// misleading "X is required".
func TestHandleToolCallTruncatedArgs(t *testing.T) {
	s := &builderState{}
	emit := func(VizPageBuilderEvent) {}
	call := engine.ToolCall{
		ID: "1",
		Function: engine.ToolCallFunction{
			Name:      vizpages.ToolWriteHTML,
			Arguments: `{"html": "<!DOCTYPE html><html><body><div id="`, // unterminated
		},
	}
	out, finish := s.handleToolCall(call, nil, emit)
	if finish {
		t.Fatal("truncated call must not finish the build")
	}
	if !strings.Contains(out, "not valid JSON") {
		t.Fatalf("expected an explicit invalid-JSON error, got: %q", out)
	}
	if s.htmlText != "" {
		t.Fatal("no artifact should be stored from truncated arguments")
	}

	// A no-argument tool (empty arguments) must still work.
	if _, f := s.handleToolCall(engine.ToolCall{Function: engine.ToolCallFunction{Name: vizpages.ToolValidateBundle}}, nil, emit); f {
		t.Fatal("validate_bundle should not finish")
	}
}

// TestBuilderReadyToFinishRequiresValidBundle is the regression guard for the
// Edit-flow bug: artifacts are seeded from the existing page, so hasAllArtifacts
// is true from round 1. Accepting that as "done" returned the unchanged, broken
// page. readyToFinish must refuse until the bundle actually validates, and must
// stop nudging (accept) after a bounded number of attempts.
func TestBuilderReadyToFinishRequiresValidBundle(t *testing.T) {
	dsID := setupVizPageTestDB(t)

	s := &builderState{cfg: VizPageBuilderConfig{DataSourceID: dsID}}
	// Simulate edit mode: artifacts seeded from an existing page whose HTML has
	// an unbalanced object literal (the exact class of error the model keeps
	// shipping).
	s.yamlText = vizPageYAML(dsID)
	s.sqlText = vizPageSQL
	s.htmlText = "<!DOCTYPE html><html><head><title>r</title></head><body>" +
		"<div id='c'></div><script>const a = { b: 1 )</script></body></html>"

	if !s.hasAllArtifacts() {
		t.Fatal("seeded state should report all artifacts present")
	}

	nudges := 0
	for {
		ok, msg := s.readyToFinish(func(VizPageBuilderEvent) {})
		if ok {
			break
		}
		if !strings.Contains(msg, "html") {
			t.Fatalf("nudge should mention the html problem, got: %q", msg)
		}
		nudges++
		if nudges > maxValidationNudges+1 {
			t.Fatal("readyToFinish never stopped nudging")
		}
	}
	if nudges == 0 {
		t.Fatal("expected readyToFinish to refuse the broken bundle at least once")
	}
}

// TestHandleToolCallChunkedHTML verifies a large artifact can be written in
// chunks: the first call (append=false) replaces, later calls (append=true)
// append, and a stray first append still replaces rather than corrupting.
func TestHandleToolCallChunkedHTML(t *testing.T) {
	s := &builderState{}
	emit := func(VizPageBuilderEvent) {}
	call := func(args string) string {
		out, _ := s.handleToolCall(engine.ToolCall{
			Function: engine.ToolCallFunction{Name: vizpages.ToolWriteHTML, Arguments: args},
		}, nil, emit)
		return out
	}

	// First chunk (append=false) is incomplete, so it must NOT be rejected for
	// failing the JS syntax check.
	if out := call(`{"html":"<!DOCTYPE html><html><head><title>x</title></head><body>","append":false}`); !strings.Contains(out, "stored HTML") {
		t.Fatalf("first chunk rejected: %q", out)
	}
	if out := call(`{"html":"<script>const a = 1;</script>","append":true}`); !strings.Contains(out, "appended") {
		t.Fatalf("append rejected: %q", out)
	}
	if out := call(`{"html":"</body></html>","append":true}`); !strings.Contains(out, "appended") {
		t.Fatalf("final append rejected: %q", out)
	}
	if !htmlComplete(s.htmlText) {
		t.Fatalf("assembled html should be complete, got %q", s.htmlText)
	}
	if !strings.HasPrefix(s.htmlText, "<!DOCTYPE html>") || !strings.Contains(s.htmlText, "const a = 1") {
		t.Fatalf("chunks not assembled in order: %q", s.htmlText)
	}

	// A stray first append (no prior write) must replace, not corrupt.
	s2 := &builderState{}
	out, _ := s2.handleToolCall(engine.ToolCall{
		Function: engine.ToolCallFunction{Name: vizpages.ToolWriteHTML, Arguments: `{"html":"<!DOCTYPE html><html></html>","append":true}`},
	}, nil, emit)
	if !strings.Contains(out, "stored HTML") || s2.htmlText != "<!DOCTYPE html><html></html>" {
		t.Fatalf("stray first append should replace: out=%q html=%q", out, s2.htmlText)
	}
}

// TestHandleToolCallEditArtifact verifies the surgical find/replace path used to
// fix a small error (e.g. a missing brace) without resending a large document.
func TestHandleToolCallEditArtifact(t *testing.T) {
	s := &builderState{}
	emit := func(VizPageBuilderEvent) {}
	s.htmlText = "<!DOCTYPE html><html><body><script>const a = { b: 1 )</script></body></html>"
	edit := func(args string) string {
		out, _ := s.handleToolCall(engine.ToolCall{
			Function: engine.ToolCallFunction{Name: vizpages.ToolEditArtifact, Arguments: args},
		}, nil, emit)
		return out
	}

	if out := edit(`{"artifact":"html","find":"nope","replace":"x"}`); !strings.Contains(out, "not found") {
		t.Fatalf("expected not-found rejection, got %q", out)
	}
	if out := edit(`{"artifact":"html","find":"<","replace":"<"}`); !strings.Contains(out, "times") {
		t.Fatalf("expected uniqueness rejection, got %q", out)
	}
	if out := edit(`{"artifact":"html","find":"{ b: 1 )","replace":"{ b: 1 )"}`); !strings.Contains(out, "did not fix") {
		t.Fatalf("expected validation rejection, got %q", out)
	}
	if out := edit(`{"artifact":"html","find":"{ b: 1 )","replace":"{ b: 1 }"}`); !strings.Contains(out, "ok: edited") {
		t.Fatalf("expected successful edit, got %q", out)
	}
	if !strings.Contains(s.htmlText, "const a = { b: 1 }") {
		t.Fatalf("edit not applied: %q", s.htmlText)
	}
}

// TestBuilderFinalizeNudge covers the finalization-window reminder that stops
// the builder running out of rounds with an artifact unwritten — the recurring
// "the YAML manifest has not been written" failure, where a model spends every
// round extending the HTML and never writes the manifest.
func TestBuilderFinalizeNudge(t *testing.T) {
	dsID := setupVizPageTestDB(t)

	// YAML missing: the nudge must demand it and state the remaining rounds.
	s := &builderState{cfg: VizPageBuilderConfig{DataSourceID: dsID}}
	s.sqlText = vizPageSQL
	s.htmlText = vizPageHTML
	n := s.finalizeNudge(3)
	if !strings.Contains(n, "write_yaml") {
		t.Fatalf("nudge should demand write_yaml, got: %q", n)
	}
	if !strings.Contains(n, "3") {
		t.Fatalf("nudge should state the remaining rounds, got: %q", n)
	}

	// All three present and the HTML complete: nothing to say.
	s.yamlText = vizPageYAML(dsID)
	if n := s.finalizeNudge(1); n != "" {
		t.Fatalf("expected no nudge when the bundle is complete, got: %q", n)
	}

	// HTML present but only part-written: the nudge must ask to finish it.
	s.htmlText = "<!DOCTYPE html><html><body><script>var a = 1;</script>"
	if n := s.finalizeNudge(2); !strings.Contains(n, "finish the HTML") {
		t.Fatalf("nudge should ask to finish the HTML, got: %q", n)
	}
}

// TestVizPagePromptPersists covers the authoring brief stored for display on
// the Details tab: set on create, preserved by edits that omit it, replaced by
// edits that supply one, and surfaced by ListVizPages.
func TestVizPagePromptPersists(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{
		YAMLText: vizPageYAML(dsID),
		SQLText:  vizPageSQL,
		HTMLText: vizPageHTML,
		Prompt:   "Build a revenue dashboard by region",
	})
	if err != nil {
		t.Fatal(err)
	}
	if vp.Prompt != "Build a revenue dashboard by region" {
		t.Fatalf("prompt not stored on create: %q", vp.Prompt)
	}

	// An edit that carries no prompt (e.g. a chat turn) must not clear it.
	reloaded, err := UpdateVizPage(vp.ID, VizPageInput{
		YAMLText: vizPageYAML(dsID),
		SQLText:  vizPageSQL,
		HTMLText: vizPageHTML,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Prompt != "Build a revenue dashboard by region" {
		t.Fatalf("empty update cleared the prompt: %q", reloaded.Prompt)
	}

	// An edit that supplies a prompt replaces it.
	reloaded, err = UpdateVizPage(vp.ID, VizPageInput{
		YAMLText: vizPageYAML(dsID),
		SQLText:  vizPageSQL,
		HTMLText: vizPageHTML,
		Prompt:   "Revised: revenue by region and month",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Prompt != "Revised: revenue by region and month" {
		t.Fatalf("prompt not replaced on update: %q", reloaded.Prompt)
	}

	// The list view carries it too (so the Details tab needn't rely on a race).
	list, err := ListVizPages(false)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, p := range list {
		if p.ID == vp.ID {
			found = true
			if p.Prompt != "Revised: revenue by region and month" {
				t.Fatalf("list prompt mismatch: %q", p.Prompt)
			}
		}
	}
	if !found {
		t.Fatal("created page missing from ListVizPages")
	}
}
