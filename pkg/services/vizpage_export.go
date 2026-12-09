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

	"YourQL/pkg/vizpages"
)

// buildVizPageDocument assembles the single-file HTML document from
// already-resolved inputs. ExportVizPageHTML and BuildVizPageBundle both go
// through this one function so a bundle's document.html is byte-identical to
// the standalone single-file export.
func buildVizPageDocument(bundle *vizpages.Bundle, payload *vizpages.Payload, assets []vizpages.ResolvedAsset) (string, error) {
	return vizpages.Assemble(bundle, payload, assets, vizpages.AssembleOptions{
		Theme:      "light",
		Height:     bundle.Manifest.Render.Height,
		InlineData: true,
		Payload:    payload,
		ShowSQL:    true,
		SQLText:    bundle.SQLText,
		Footer:     true,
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
	if payload == nil {
		payload = vizpages.BuildPayload(vizpages.PageInfo{ID: vp.ID, Name: vp.Name, Description: vp.Description}, vp.BundleHash, nil, nil, "light", vizpages.RunInfo{}, nil, nil)
	}
	assets, err := NewVizPageAssetResolver().Resolve(bundle.Manifest.Libraries)
	if err != nil {
		return "", err
	}
	return buildVizPageDocument(bundle, payload, assets)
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

// BuildVizPageBundle produces a deterministic zip of the three artifacts, a
// machine-readable manifest, resolved library assets, and (optionally) the last
// run's data. It contains no credentials and no token.
func BuildVizPageBundle(id int64, includeData bool) ([]byte, error) {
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
			"file":      fmt.Sprintf("assets/%x.%s", sum[:], a.Kind),
		})
	}

	queryNames := make([]string, 0, len(bundle.Queries))
	for _, q := range bundle.Queries {
		queryNames = append(queryNames, q.Name)
	}
	manifest := map[string]any{
		"schema":         "yourql.vizpage.bundle/1",
		"bundle_hash":    vp.BundleHash,
		"name":           vp.Name,
		"description":    vp.Description,
		"data_source_id": vp.DataSourceID,
		"query_names":    queryNames,
		"libraries":      assetManifest,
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
	for _, a := range assets {
		sum := sha256.Sum256([]byte(a.Content))
		if err := write(fmt.Sprintf("assets/%x.%s", sum[:], a.Kind), a.Content); err != nil {
			return nil, err
		}
	}
	if includeData {
		if payload, _ := getCurrentVizPageResult(vp); payload != nil {
			if raw, err := json.Marshal(payload); err == nil {
				if err := write("data.json", string(raw)); err != nil {
					return nil, err
				}
			}
			// The pre-assembled single-file document — the snapshot serving
			// artifact Online stores verbatim (receive spec R3/§7.1). It is
			// byte-identical to ExportVizPageHTML via buildVizPageDocument.
			// Emitted only when a real run exists: a data-less bundle must never
			// carry a baked document. document.html is NOT an input to
			// BundleHash, so adding it cannot move bundle_hash or leak into the
			// idempotency key.
			doc, err := buildVizPageDocument(bundle, payload, assets)
			if err != nil {
				return nil, err
			}
			if err := write("document.html", doc); err != nil {
				return nil, err
			}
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
