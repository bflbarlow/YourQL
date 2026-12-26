package services

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// TestBuildVizPageBundleEmitsHDVB verifies the exported zip is also a portable
// HDVB/1 bundle: a clean manifest.yaml, one file per query under queries/, and
// the entry document. The legacy vizpage.* / manifest.json members remain for
// the Online snapshot contract.
func TestBuildVizPageBundleEmitsHDVB(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	data, err := BuildVizPageBundle(vp.ID, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	members := bundleMembers(t, data)

	man, ok := findMember(members, "/manifest.yaml")
	if !ok {
		t.Fatal("HDVB bundle is missing manifest.yaml")
	}
	if _, ok := findMember(members, "/queries/revenue.sql"); !ok {
		t.Fatal("HDVB bundle is missing queries/revenue.sql")
	}
	if _, ok := findMember(members, "/index.html"); !ok {
		t.Fatal("HDVB bundle is missing index.html")
	}

	m, err := vizpages.ParseManifest(man)
	if err != nil {
		t.Fatalf("HDVB manifest did not parse: %v", err)
	}
	if m.HDVB != 1 {
		t.Fatalf("hdvb = %d, want 1", m.HDVB)
	}
	if m.Connection != "src" {
		t.Fatalf("connection = %q, want src", m.Connection)
	}
	if m.EffectiveDialect() != "sqlite" {
		t.Fatalf("dialect = %q, want sqlite", m.EffectiveDialect())
	}
	if m.Entry != "index.html" {
		t.Fatalf("entry = %q, want index.html", m.Entry)
	}
	if _, ok := m.Extensions["x-yourql"]; !ok {
		t.Fatal("HDVB manifest is missing extensions.x-yourql")
	}
	// A strict HDVB validator rejects unknown top-level keys, so the YourQL id
	// must be nested (indented), never a top-level `data_source_id:`.
	if strings.Contains(man, "\ndata_source_id:") {
		t.Fatalf("data_source_id leaked to the HDVB manifest top level:\n%s", man)
	}

	// Independently recompute the HDVB/1 bundle hash (§3.5) from exactly the files
	// the exporter wrote, and confirm it matches manifest.json.hdvb_hash. This
	// locks in the run-time/export-time agreement and the §3.5 algorithm.
	prefix := ""
	for name := range members {
		if strings.HasSuffix(name, "/manifest.yaml") {
			prefix = name[:len(name)-len("manifest.yaml")]
			break
		}
	}
	if prefix == "" {
		t.Fatal("could not determine bundle root")
	}
	rel := map[string][]byte{}
	for name, content := range members {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		p := strings.TrimPrefix(name, prefix)
		if p == "manifest.json" || p == "data.json" || p == "document.html" || strings.HasPrefix(p, "vizpage.") {
			continue // host-written or legacy members are not HDVB bundle content
		}
		rel[p] = []byte(content)
	}
	wantHash := vizpages.BundleHashFiles(rel)
	mj, ok := findMember(members, "/manifest.json")
	if !ok {
		t.Fatal("bundle is missing manifest.json")
	}
	var mf map[string]any
	if err := json.Unmarshal([]byte(mj), &mf); err != nil {
		t.Fatalf("manifest.json did not parse: %v", err)
	}
	gotHash, _ := mf["hdvb_hash"].(string)
	if !strings.HasPrefix(gotHash, "hdvb1:") {
		t.Fatalf("manifest.json.hdvb_hash prefix: %q", gotHash)
	}
	if gotHash != wantHash {
		t.Fatalf("hdvb_hash drift:\n recorded=%s\nrecomputed=%s\nfiles=%v", gotHash, wantHash, keysOf(rel))
	}
}

// TestBuildVizPageHostShellIsDataFreeAndStable covers the publish serving
// contract: a host-shell bundle (hostShell=true) carries a DATA-FREE
// document.html that is a pure function of the bundle — identical with or
// without a run, and across builds — while the payload ships separately in
// data.json. This is what lets a refresh rewrite data.json only.
func TestBuildVizPageHostShellIsDataFreeAndStable(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshVizPage(vp.ID, nil, "manual", "light"); err != nil {
		t.Fatal(err)
	}

	withData, err := BuildVizPageBundle(vp.ID, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	noData, err := BuildVizPageBundle(vp.ID, false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	again, err := BuildVizPageBundle(vp.ID, true, true, false)
	if err != nil {
		t.Fatal(err)
	}

	wm := bundleMembers(t, withData)
	nm := bundleMembers(t, noData)
	am := bundleMembers(t, again)

	doc, ok := findMember(wm, "/document.html")
	if !ok {
		t.Fatal("host-shell bundle is missing document.html")
	}
	if strings.Contains(doc, "__yourqlApply({") {
		t.Fatal("host shell must be data-free (baked payload found)")
	}
	if !strings.Contains(doc, `getElementById("hdvb-payload")`) {
		t.Fatal("host shell must include the #hdvb-payload read path")
	}
	if !strings.Contains(doc, "data-yourql-bridge") {
		t.Fatal("host shell must include the runtime bridge")
	}

	// The shell carries no run data: identical with and without a payload.
	docNo, _ := findMember(nm, "/document.html")
	if doc != docNo {
		t.Fatal("host shell changed with the presence of run data")
	}
	// ...and deterministic across builds.
	docAgain, _ := findMember(am, "/document.html")
	if doc != docAgain {
		t.Fatal("host shell is not deterministic")
	}

	// The payload ships separately.
	if _, ok := findMember(wm, "/data.json"); !ok {
		t.Fatal("host-shell bundle with data is missing data.json")
	}
	if _, ok := findMember(nm, "/data.json"); ok {
		t.Fatal("data-less host-shell bundle must not carry data.json")
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestConnectionCatalogResolvesDataSource(t *testing.T) {
	dsID := setupVizPageTestDB(t)

	entry, err := ResolveConnection("src")
	if err != nil {
		t.Fatalf("resolve src: %v", err)
	}
	if entry.DataSourceID != dsID {
		t.Fatalf("data_source_id = %d, want %d", entry.DataSourceID, dsID)
	}
	if entry.Dialect != "sqlite" {
		t.Fatalf("dialect = %q, want sqlite", entry.Dialect)
	}

	if _, err := ResolveConnection("does_not_exist"); err == nil {
		t.Fatal("expected source_unavailable for an unknown connection")
	}

	display, err := ConnectionCatalogForDisplay()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range display {
		if e.DataSourceID != 0 || e.Driver != "" {
			t.Fatalf("discovery must expose name+dialect only: %#v", e)
		}
	}
}

func TestConnectionCatalogForDisplayIsMinimalAndSorted(t *testing.T) {
	setupVizPageTestDB(t)
	for _, name := range []string{"zeta", "alpha"} {
		if _, err := models.DB.Exec(
			`INSERT INTO data_sources (name, type, database_name, is_default, is_active) VALUES (?, ?, ?, 0, 1)`,
			name, "sqlite", name+".db"); err != nil {
			t.Fatalf("insert %s: %v", name, err)
		}
	}

	got, err := ConnectionCatalogForDisplay()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(got))
	for i, e := range got {
		names[i] = e.Name
	}
	if want := "alpha,src,zeta"; strings.Join(names, ",") != want {
		t.Fatalf("names = %v, want %s", names, want)
	}
	for _, e := range got {
		if e.DataSourceID != 0 || e.Driver != "" || e.ReadOnly || e.MaxRows != 0 || e.TimeoutSeconds != 0 {
			t.Fatalf("discovery leaked fields: %#v", e)
		}
	}
}

// TestRefreshVizPageRoutesQueriesToMultipleConnections proves a single page can
// read from two databases: the default connection is the page's data source,
// and a per-query `connection:` override resolves through the catalog (HDVB
// §8.9).
func TestRefreshVizPageRoutesQueriesToMultipleConnections(t *testing.T) {
	dsID := setupVizPageTestDB(t) // "src" sqlite with an orders table (3 rows)

	dir := t.TempDir()
	secondPath := filepath.Join(dir, "second.db")
	db, err := sql.Open("sqlite", secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE other (region TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO other VALUES ('East'),('West')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := models.DB.Exec(
		`INSERT INTO data_sources (name, type, database_name, is_default, is_active) VALUES (?, ?, ?, 0, 1)`,
		"second", "sqlite", secondPath); err != nil {
		t.Fatal(err)
	}

	yaml := "hdvb: 1\nname: Multi\nconnection: src\ndialect: sqlite\ndata_source_id: " + itoa(dsID) + "\n" +
		"queries:\n  - name: from_src\n  - name: from_second\n    connection: second\n    dialect: sqlite\n"
	sqlText := "-- yourql:query from_src\nSELECT region FROM orders\n-- yourql:query from_second\nSELECT region FROM other\n"
	vp, err := CreateVizPage(VizPageInput{YAMLText: yaml, SQLText: sqlText, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}

	res, err := RefreshVizPage(vp.ID, nil, "manual", "light")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" {
		t.Fatalf("status = %s (err=%v)", res.Status, res.Error)
	}
	if res.Payload == nil {
		t.Fatal("no payload")
	}
	if q := res.Payload.Queries["from_src"]; q.RowCount != 3 {
		t.Fatalf("from_src rows = %d, want 3", q.RowCount)
	}
	if q := res.Payload.Queries["from_second"]; q.RowCount != 2 {
		t.Fatalf("from_second rows = %d, want 2", q.RowCount)
	}
}

func TestListVizPageQueriesSplitsFiles(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	qs, err := ListVizPageQueries(vp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 1 || qs[0].Name != "revenue" {
		t.Fatalf("queries = %#v, want one named revenue", qs)
	}
	if !strings.Contains(qs[0].SQL, "FROM orders") {
		t.Fatalf("query SQL = %q", qs[0].SQL)
	}
	if qs[0].SortOrder != 0 {
		t.Fatalf("sort order = %d, want 0", qs[0].SortOrder)
	}
}

// TestRunAndExportHDVBHashesAgree locks the §3.5 invariant that the HDVB/1
// bundle hash carried in a run payload equals the one the exporter records —
// now including the auto-emitted datasource descriptor (§4.7).
func TestRunAndExportHDVBHashesAgree(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatal(err)
	}
	res, err := RefreshVizPage(vp.ID, map[string]string{"start_month": "2025-01"}, "manual", "light")
	if err != nil {
		t.Fatal(err)
	}
	if res.Payload == nil || res.Payload.Hash == "" {
		t.Fatal("run produced no payload hash")
	}
	data, err := BuildVizPageBundle(vp.ID, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	members := bundleMembers(t, data)
	mj, ok := findMember(members, "/manifest.json")
	if !ok {
		t.Fatal("missing manifest.json")
	}
	var mf map[string]any
	if err := json.Unmarshal([]byte(mj), &mf); err != nil {
		t.Fatal(err)
	}
	if got, _ := mf["hdvb_hash"].(string); got != res.Payload.Hash {
		t.Fatalf("run/export hdvb_hash drift:\n run=%s\n export=%s", res.Payload.Hash, got)
	}
	man, _ := findMember(members, "/manifest.yaml")
	if !strings.Contains(man, "datasources:") {
		t.Fatalf("export manifest is missing the auto-emitted datasource:\n%s", man)
	}
	if !strings.Contains(man, "driver: sqlite") {
		t.Fatalf("datasource driver not emitted:\n%s", man)
	}
}
