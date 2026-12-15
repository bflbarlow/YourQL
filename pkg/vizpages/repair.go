package vizpages

import (
	"fmt"
	"regexp"
	"strings"
)

// RepairOptions carries the context repair needs: the bound data source id and
// the allowed libraries (registry id -> pinned version).
type RepairOptions struct {
	DataSourceID int64
	// ConnectionName is the host-resolved logical connection name (the selected
	// data source's name). It is injected when the manifest does not name one.
	ConnectionName string
	// Dialect is the host-resolved SQL dialect token for that data source.
	Dialect          string
	AllowedLibraries map[string]string
}

var (
	// A <script ... src="...">...</script> element.
	scriptTagRe = regexp.MustCompile(`(?is)<script\b[^>]*\bsrc\s*=\s*["'][^"']*["'][^>]*>.*?</script\s*>`)
	// A <link ... href="..."> element.
	linkTagRe = regexp.MustCompile(`(?is)<link\b[^>]*\bhref\s*=\s*["'][^"']*["'][^>]*/?>`)
	// The URL inside src/href.
	assetURLRe = regexp.MustCompile(`(?is)\b(?:src|href)\s*=\s*["']([^"']*)["']`)
)

// isExternalURL reports whether a URL points off-origin. Mirrors the validator.
func isExternalURL(u string) bool {
	u = strings.TrimSpace(strings.ToLower(u))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "//")
}

// libraryIDForURL maps a CDN URL to a registry library id, if recognisable.
// It matches on well-known package substrings rather than parsing npm URLs, so
// it is resilient to jsdelivr/unpkg/cdnjs path differences.
func libraryIDForURL(rawURL string, allowed map[string]string) (string, bool) {
	u := strings.ToLower(rawURL)
	type rule struct{ token, id string }
	rules := []rule{
		{"observablehq/plot", "observable-plot"},
		{"observable-plot", "observable-plot"},
		{"plot.umd", "observable-plot"},
		{"chart.js", "chart.js"},
		{"chart.umd", "chart.js"},
		{"vega-lite", "vega-lite"},
		{"vega", "vega"},
		{"echarts", "echarts"},
		{"plotly", "plotly"},
		{"apexcharts", "apexcharts"},
		{"chartist", "chartist"},
		{"/d3@", "d3"},
		{"d3.min", "d3"},
		{"/d3/", "d3"},
	}
	for _, r := range rules {
		if strings.Contains(u, r.token) {
			if _, ok := allowed[r.id]; ok {
				return r.id, true
			}
		}
	}
	return "", false
}

// Repair normalizes a bundle in place so that common, non-semantic authoring
// mistakes do not block a build:
//
//   - injects the bound data_source_id when the model omitted it,
//   - coerces an invalid render.entry to "chart",
//   - pins declared library versions to the registry version,
//   - strips external <script src>/<link href> tags and declares the matching
//     library in the manifest instead.
//
// It returns human-readable notes describing what changed (for the build log),
// and rewrites b.YAMLText / b.HTMLText to the normalized canonical form.
func Repair(b *Bundle, opts RepairOptions) []string {
	if b == nil || b.Manifest == nil {
		return nil
	}
	var notes []string
	m := b.Manifest

	if opts.DataSourceID > 0 && m.DataSourceID == 0 {
		m.DataSourceID = opts.DataSourceID
		notes = append(notes, fmt.Sprintf("bound data_source_id %d", opts.DataSourceID))
	}
	// Bind the manifest's DEFAULT connection + dialect to the selected data
	// source, so the exported bundle names its default connection instead of an
	// integer id. Per-query `connection` overrides are left untouched: a page may
	// route individual queries to other databases (§8.9). The default is
	// overwritten because the host owns which data source is bound to the page.
	if opts.ConnectionName != "" && m.Connection != opts.ConnectionName {
		m.Connection = opts.ConnectionName
		notes = append(notes, fmt.Sprintf("bound connection %q", opts.ConnectionName))
	}
	if opts.Dialect != "" && m.Dialect != opts.Dialect {
		m.Dialect = opts.Dialect
	}

	// Ensure every SQL query marker is declared in the manifest. The SQL is the
	// source of truth for query names; the manifest `queries` list carries
	// per-query overrides (max_rows, timeout_seconds, own parameters). A model
	// that writes the queries in SQL but leaves `queries: []` in the YAML is a
	// common, non-semantic mistake — synthesize the missing entries.
	if len(b.Queries) > 0 {
		have := map[string]bool{}
		for _, q := range m.Queries {
			have[q.Name] = true
		}
		var added []string
		for _, q := range b.Queries {
			if q.Name == "" || have[q.Name] {
				continue
			}
			m.Queries = append(m.Queries, QuerySpec{Name: q.Name})
			have[q.Name] = true
			added = append(added, q.Name)
		}
		if len(added) > 0 {
			applyManifestDefaults(m)
			notes = append(notes, fmt.Sprintf("declared %d queries from SQL markers: %s", len(added), strings.Join(added, ", ")))
		}
	}

	// A control declared as a report filter but used as a :placeholder in SQL is
	// really a query parameter — move it so the placeholder binds. This is the
	// common reverse mistake (the model filtered SQL but filed the control under
	// `filters:`).
	if len(m.Filters) > 0 && len(b.Queries) > 0 {
		placeholders := map[string]bool{}
		for _, q := range b.Queries {
			if ph, err := ExtractPlaceholders(q.SQL); err == nil {
				for _, p := range ph {
					placeholders[p] = true
				}
			}
		}
		if len(placeholders) > 0 {
			var kept []ParameterSpec
			for _, f := range m.Filters {
				if f.Name != "" && placeholders[f.Name] {
					m.Parameters = append(m.Parameters, f)
					notes = append(notes, fmt.Sprintf("moved %q from filters to query parameters (used as :%s in SQL)", f.Name, f.Name))
					continue
				}
				kept = append(kept, f)
			}
			m.Filters = kept
		}
	}

	// The top parameter bar is for query parameters only; client-side filters
	// belong in the page HTML. Any remaining `filters:` block is dropped so it
	// never reaches a saved page.
	if len(m.Filters) > 0 {
		notes = append(notes, fmt.Sprintf("ignored %d report filter(s): filters are not declared in the manifest — build client-side filter controls inside the HTML (or, if a control selects which entity to load, make it a query parameter)", len(m.Filters)))
		m.Filters = nil
	}

	if m.Render.Entry == "" {
		m.Render.Entry = "chart"
	} else if !renderEntries[m.Render.Entry] {
		notes = append(notes, fmt.Sprintf("render.entry %q is not valid; using \"chart\"", m.Render.Entry))
		m.Render.Entry = "chart"
	}

	// Pin known library versions to the registry. Unknown ids are left in place
	// so validation reports them precisely for the model to fix.
	if len(opts.AllowedLibraries) > 0 {
		for i := range m.Libraries {
			lib := &m.Libraries[i]
			want, ok := opts.AllowedLibraries[lib.ID]
			if !ok {
				continue
			}
			if lib.Version != want {
				if lib.Version != "" {
					notes = append(notes, fmt.Sprintf("pinned %s to %s (was %s)", lib.ID, want, lib.Version))
				}
				lib.Version = want
			}
		}
	}

	// Strip external asset tags; declare the matching library.
	if html, added := stripExternalAssets(b.HTMLText, opts.AllowedLibraries); html != b.HTMLText {
		b.HTMLText = html
		for _, id := range added {
			if !hasLibrary(m, id) {
				m.Libraries = append(m.Libraries, LibraryRef{ID: id, Version: opts.AllowedLibraries[id]})
				notes = append(notes, fmt.Sprintf("declared library %q (was referenced via external URL)", id))
			}
		}
	}

	if yamlText, err := MarshalManifest(m); err == nil {
		b.YAMLText = yamlText
	}
	return notes
}

func hasLibrary(m *Manifest, id string) bool {
	for _, l := range m.Libraries {
		if l.ID == id {
			return true
		}
	}
	return false
}

// stripExternalAssets removes external <script src>/<link href> elements and
// returns the rewritten HTML plus the list of mapped library ids (in order,
// de-duplicated). Unmappable external URLs are still removed — the frame has no
// network, so keeping them would only break rendering.
func stripExternalAssets(html string, allowed map[string]string) (string, []string) {
	if html == "" {
		return html, nil
	}
	var added []string
	seen := map[string]bool{}
	record := func(url string) {
		if id, ok := libraryIDForURL(url, allowed); ok && !seen[id] {
			seen[id] = true
			added = append(added, id)
		}
	}
	// Script elements: drop an external src, but keep any inline body. A model
	// sometimes writes <script src="cdn...">CODE</script> in one tag; deleting
	// the whole element would throw the CODE away. The referenced library is
	// declared and inlined by the engine, so its browser global is still
	// available to the surviving inline code.
	html = scriptTagRe.ReplaceAllStringFunc(html, func(tag string) string {
		match := assetURLRe.FindStringSubmatch(tag)
		if match == nil || !isExternalURL(match[1]) {
			return tag
		}
		record(match[1])
		body := scriptInlineBody(tag)
		if strings.TrimSpace(body) == "" {
			return ""
		}
		return "<script>" + body + "</script>"
	})
	// Link elements have no inline body.
	html = linkTagRe.ReplaceAllStringFunc(html, func(tag string) string {
		match := assetURLRe.FindStringSubmatch(tag)
		if match == nil || !isExternalURL(match[1]) {
			return tag
		}
		record(match[1])
		return ""
	})
	return html, added
}

// scriptInlineBody returns the text between an opening <script ...> tag and its
// closing </script>, or "" when there is none.
func scriptInlineBody(tag string) string {
	open := strings.Index(tag, ">")
	if open < 0 {
		return ""
	}
	close := strings.LastIndex(strings.ToLower(tag), "</script")
	if close < 0 || close < open {
		return ""
	}
	return tag[open+1 : close]
}
