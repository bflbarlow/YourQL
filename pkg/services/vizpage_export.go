package services

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// buildVizPageDocument assembles the single-file HTML document from
// already-resolved inputs. ExportVizPageHTML and BuildVizPageBundle both go
// through this one function so a bundle's document.html is byte-identical to
// the standalone single-file export.
func buildVizPageDocument(bundle *vizpages.Bundle, payload *vizpages.Payload, assets []vizpages.ResolvedAsset, userAssets []vizpages.UserAsset) (string, error) {
	return vizpages.Assemble(bundle, payload, assets, vizpages.AssembleOptions{
		Theme:      "light",
		Height:     bundle.Manifest.Render.Height,
		InlineData: true,
		Payload:    payload,
		ShowSQL:    true,
		SQLText:    bundle.SQLText,
		Footer:     true,
		UserAssets: userAssets,
	})
}

// buildVizPageShell assembles the DATA-FREE shell: the bundle's HTML plus the
// inlined libraries and the runtime bridge, but no run data. It is a pure
// function of the bundle (so it never changes across refreshes) and carries no
// nonce — a hosted shell trusts only the parent frame as a message source and
// receives its payload as an injected <script id="hdvb-payload"> element
// (HDVB §6.2 fallback).
func buildVizPageShell(bundle *vizpages.Bundle, assets []vizpages.ResolvedAsset, userAssets []vizpages.UserAsset) (string, error) {
	return vizpages.Assemble(bundle, nil, assets, vizpages.AssembleOptions{
		Theme:      "light",
		Height:     bundle.Manifest.Render.Height,
		InlineData: false,
		ShowSQL:    true,
		SQLText:    bundle.SQLText,
		Footer:     true,
		UserAssets: userAssets,
	})
}

// ExportVizPageHTML returns one self-contained HTML file with libraries and the
// last run's data inlined. It opens offline in any browser.
func ExportVizPageHTML(id int64) (string, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return "", err
	}
	bundle, err := vizpages.ParseBundle(vp.YAMLText, vp.SQLText, vp.HTMLText)
	if err != nil {
		return "", err
	}
	payload, err := getCurrentVizPageResult(vp)
	if err != nil {
		return "", err
	}
	assets, err := NewVizPageAssetResolver().Resolve(bundle.Manifest.Libraries)
	if err != nil {
		return "", err
	}
	userAssets, err := LoadVizPageUserAssets(id)
	if err != nil {
		return "", err
	}
	if payload == nil {
		hdvbHash := vizpages.BundleHashFiles(bundle.HDVBFileSet("", assets, userAssets))
		payload = vizpages.BuildPayload(vizpages.PageInfo{ID: vp.ID, Name: vp.Name, Description: vp.Description}, vp.BundleHash, hdvbHash, nil, nil, "light", vizpages.RunInfo{}, nil, nil, nil)
	}
	return buildVizPageDocument(bundle, payload, assets, userAssets)
}

// ExportVizPageMarkdown returns a Markdown document with metadata, data tables,
// SQL, and the library list.
func ExportVizPageMarkdown(id int64) (string, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return "", err
	}
	bundle, err := vizpages.ParseBundle(vp.YAMLText, vp.SQLText, vp.HTMLText)
	if err != nil {
		return "", err
	}
	payload, _ := GetLastVizPageResult(id)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n", vp.Name)
	if vp.Description != "" {
		fmt.Fprintf(&sb, "%s\n\n", vp.Description)
	}
	fmt.Fprintf(&sb, "- **Data source ID:** %d\n", vp.DataSourceID)
	fmt.Fprintf(&sb, "- **Bundle hash:** `%s`\n", vp.BundleHash)
	fmt.Fprintf(&sb, "- **Queries:** %d\n", vp.QueryCount)
	fmt.Fprintf(&sb, "- **Last run:** %s (%s)\n\n", vp.LastRunStatus, vp.LastRunAt.Format(time.RFC3339))

	if payload != nil && len(payload.Queries) > 0 {
		names := sortedKeys(payload.Queries)
		for _, name := range names {
			q := payload.Queries[name]
			fmt.Fprintf(&sb, "## Query: %s\n\n", name)
			fmt.Fprintf(&sb, "_%d row(s)_\n\n", q.RowCount)
			if q.Error != "" {
				fmt.Fprintf(&sb, "**Error:** %s\n\n", q.Error)
			}
			writeVizPageMarkdownTable(&sb, q)
			sb.WriteString("\n")
		}
	}

	if len(bundle.Manifest.Libraries) > 0 {
		sb.WriteString("## Libraries\n\n")
		for _, l := range bundle.Manifest.Libraries {
			entry, _ := lookupLibrary(l.ID)
			fmt.Fprintf(&sb, "- `%s` %s (%s)\n", l.ID, l.Version, entry.License)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## SQL\n\n```sql\n")
	sb.WriteString(vp.SQLText)
	sb.WriteString("\n```\n")
	return sb.String(), nil
}

func writeVizPageMarkdownTable(sb *strings.Builder, q vizpages.QueryResultData) {
	if len(q.Columns) == 0 {
		sb.WriteString("_(no columns)_\n")
		return
	}
	sb.WriteString("| " + strings.Join(q.Columns, " | ") + " |\n")
	sep := make([]string, len(q.Columns))
	for i := range sep {
		sep[i] = "---"
	}
	sb.WriteString("| " + strings.Join(sep, " | ") + " |\n")
	for _, row := range q.Rows {
		cells := make([]string, len(row))
		for i, v := range row {
			cells[i] = fmt.Sprintf("%v", v)
			cells[i] = strings.ReplaceAll(cells[i], "|", "\\|")
		}
		sb.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
}

// ExportVizPageCSV returns one CSV file per named query (keyed by query name).
func ExportVizPageCSV(id int64) (map[string]string, error) {
	payload, err := GetLastVizPageResult(id)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if payload == nil {
		return out, nil
	}
	for name, q := range payload.Queries {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		if len(q.Columns) > 0 {
			_ = w.Write(q.Columns)
		}
		for _, row := range q.Rows {
			rec := make([]string, len(row))
			for i, v := range row {
				if v == nil {
					rec[i] = ""
				} else {
					rec[i] = fmt.Sprintf("%v", v)
				}
			}
			_ = w.Write(rec)
		}
		w.Flush()
		out[name] = buf.String()
	}
	return out, nil
}

// BuildVizPageCSVZip zips the per-query CSVs (one <name>.csv per query) so a
// multi-query page can be saved through a single native dialog.
func BuildVizPageCSVZip(id int64) ([]byte, error) {
	csvs, err := ExportVizPageCSV(id)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(csvs))
	for name := range csvs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hdr := &zip.FileHeader{Name: name + ".csv", Method: zip.Deflate}
		hdr.SetModTime(time.Unix(0, 0)) // deterministic
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(csvs[name])); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildVizPageBundle produces a deterministic zip of the three artifacts, a
// machine-readable manifest, resolved library assets, and (optionally) the last
// run's data. It contains no credentials and no token.
func BuildVizPageBundle(id int64, includeData bool, hostShell bool, redactDataSources bool) ([]byte, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}
	bundle, err := vizpages.ParseBundle(vp.YAMLText, vp.SQLText, vp.HTMLText)
	if err != nil {
		return nil, err
	}
	assets, err := NewVizPageAssetResolver().Resolve(bundle.Manifest.Libraries)
	if err != nil {
		return nil, err
	}
	userAssets, err := LoadVizPageUserAssets(id)
	if err != nil {
		return nil, err
	}

	// Resolve the HDVB logical connection + dialect for this page's data source so
	// the exported bundle names its connection (never an integer id).
	connName, dialect := "", ""
	var boundDS *models.DataSource
	if ds, derr := GetDataSourceByID(uint(vp.DataSourceID)); derr == nil && ds != nil {
		boundDS = ds
		connName = connectionKey(ds.Name)
		dialect = vizpages.DialectForDataSource(ds.Type)
	}
	// Auto-emit a sanitized datasource descriptor (§4.7) for the bound source so a
	// catalog-less viewer can read the bundle and prompt for the connection.
	// Redacted on publish (§8.9.9); author-declared descriptors win.
	bundle.Manifest.Datasources = vizPageDataSourceDescriptors(bundle.Manifest, boundDS, connName, redactDataSources)
	hdvbManifest, err := vizpages.BuildHDVBManifestYAML(bundle.Manifest, connName, dialect)
	if err != nil {
		return nil, err
	}

	slug := bundle.Manifest.Publish.Slug
	if slug == "" {
		slug = slugify(vp.Name)
	}

	assetManifest := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		sum := sha256.Sum256([]byte(a.Content))
		assetManifest = append(assetManifest, map[string]any{
			"id":        a.LibraryID,
			"version":   a.Version,
			"kind":      a.Kind,
			"global":    a.Global,
			"integrity": a.Integrity,
			"license":   a.License,
			"sha256":    fmt.Sprintf("%x", sum[:]),
			"file":      fmt.Sprintf("lib/%x.%s", sum[:], a.Kind),
		})
	}
	userAssetManifest := make([]map[string]any, 0, len(userAssets))
	for _, ua := range userAssets {
		sum := sha256.Sum256(ua.Content)
		userAssetManifest = append(userAssetManifest, map[string]any{
			"name":       ua.Name,
			"media_type": ua.MediaType,
			"sha256":     fmt.Sprintf("%x", sum[:]),
			"size":       len(ua.Content),
			"file":       "assets/" + ua.Name,
		})
	}

	queryNames := make([]string, 0, len(bundle.Queries))
	for _, q := range bundle.Queries {
		queryNames = append(queryNames, q.Name)
	}
	manifest := map[string]any{
		"schema":      "yourql.vizpage.bundle/1",
		"bundle_hash": vp.BundleHash,
		// hdvb_hash is the HDVB/1 bundle hash (§3.5) over exactly the files written
		// to the portable bundle (manifest.yaml, entry, queries/*.sql, assets/*),
		// so it matches the hash carried in the payload of a run.
		"hdvb_hash":      vizpages.BundleHashFiles(bundle.HDVBFileSet(hdvbManifest, assets, userAssets)),
		"name":           vp.Name,
		"description":    vp.Description,
		"data_source_id": vp.DataSourceID,
		"query_names":    queryNames,
		"libraries":      assetManifest,
		"assets":         userAssetManifest,
		"datasources":    bundle.Manifest.Datasources,
		"parameters":     bundle.Manifest.Parameters,
		"render":         bundle.Manifest.Render,
		"refresh":        bundle.Manifest.Refresh,
		"engine":         "YourQL",
		// Derived from the viz page's own updated_at so identical bundle
		// inputs produce byte-identical zip output (idempotent republish).
		"created_at": vp.UpdatedAt.UTC().Format(time.RFC3339),
	}
	manifestJSON, _ := json.MarshalIndent(manifest, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) error {
		hdr := &zip.FileHeader{Name: slug + "/" + name, Method: zip.Deflate}
		hdr.SetModTime(time.Unix(0, 0)) // deterministic
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	if err := write("vizpage.yaml", vp.YAMLText); err != nil {
		return nil, err
	}
	if err := write("vizpage.sql", vp.SQLText); err != nil {
		return nil, err
	}
	if err := write("vizpage.html", vp.HTMLText); err != nil {
		return nil, err
	}
	if err := write("manifest.json", string(manifestJSON)); err != nil {
		return nil, err
	}

	// --- HDVB/1 bundle (portable): a clean manifest + one file per query + the
	// entry document. The legacy vizpage.* / manifest.json members above remain
	// for the YourQL Online snapshot contract; an HDVB host ignores them. ---
	if err := write("manifest.yaml", hdvbManifest); err != nil {
		return nil, err
	}
	for _, q := range bundle.Queries {
		if err := write("queries/"+q.Name+".sql", vizpages.QueryFileBody(q.SQL)); err != nil {
			return nil, err
		}
	}
	if err := write(bundle.Manifest.EffectiveEntry(), vp.HTMLText); err != nil {
		return nil, err
	}
	for _, a := range assets {
		sum := sha256.Sum256([]byte(a.Content))
		if err := write(fmt.Sprintf("lib/%x.%s", sum[:], a.Kind), a.Content); err != nil {
			return nil, err
		}
	}
	for _, ua := range userAssets {
		if err := write("assets/"+ua.Name, string(ua.Content)); err != nil {
			return nil, err
		}
	}
	var payload *vizpages.Payload
	if includeData {
		payload, _ = getCurrentVizPageResult(vp)
		if payload != nil {
			if raw, err := json.Marshal(payload); err == nil {
				if err := write("data.json", string(raw)); err != nil {
					return nil, err
				}
			}
		}
	}

	// document.html is the serving artifact. document.html is NOT an input to
	// BundleHash, so its presence cannot move bundle_hash or the idempotency key.
	//
	//  - hostShell (Online publish): a DATA-FREE shell, a pure function of the
	//    bundle. The host injects the payload as a <script id="hdvb-payload">
	//    element at serve time (HDVB §6.2 fallback), so a refresh replaces
	//    data.json only and never rewrites this file. A self-contained baked
	//    document is never shipped on this path — that would bake stale rows and
	//    defeat refresh.
	//  - local export: the baked single-file document (InlineData:true), so an
	//    unzipped bundle stays directly runnable offline. Emitted only when a
	//    real run exists.
	if hostShell {
		doc, err := buildVizPageShell(bundle, assets, userAssets)
		if err != nil {
			return nil, err
		}
		if err := write("document.html", doc); err != nil {
			return nil, err
		}
	} else if payload != nil {
		doc, err := buildVizPageDocument(bundle, payload, assets, userAssets)
		if err != nil {
			return nil, err
		}
		if err := write("document.html", doc); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "viz-page"
	}
	return out
}

func sortedKeys(m map[string]vizpages.QueryResultData) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
