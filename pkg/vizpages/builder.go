package vizpages

import (
	"fmt"
	"regexp"
	"strings"

	"YourQL/pkg/engine"
)

// fenceRe matches a fenced code block: triple-backtick, an optional language tag, a newline, the body, then triple-backtick.
var fenceRe = regexp.MustCompile("(?s)```([a-zA-Z0-9_+.-]*)[ \t]*\r?\n(.*?)```")

// ExtractFencedArtifacts recovers artifact text a model printed in its reply
// instead of passing it as a tool argument. It returns the largest fenced
// block for each language it recognizes. An untagged HTML block is only used
// when no tagged html block exists.
func ExtractFencedArtifacts(content string) (sql, html, yaml string) {
	for _, m := range fenceRe.FindAllStringSubmatch(content, -1) {
		lang := strings.ToLower(strings.TrimSpace(m[1]))
		body := strings.TrimRight(m[2], "\r\n \t")
		if body == "" {
			continue
		}
		switch lang {
		case "sql":
			if len(body) > len(sql) {
				sql = body
			}
		case "html", "htm":
			if len(body) > len(html) {
				html = body
			}
		case "yaml", "yml":
			if len(body) > len(yaml) {
				yaml = body
			}
		}
	}
	// Content sniffing: some models print HTML without a language tag.
	if html == "" {
		lower := strings.ToLower(content)
		start := strings.Index(lower, "<!doctype html")
		if start < 0 {
			start = strings.Index(lower, "<html")
		}
		if start >= 0 {
			candidate := content[start:]
			if end := strings.LastIndex(strings.ToLower(candidate), "</html>"); end >= 0 {
				candidate = candidate[:end+len("</html>")]
			}
			html = candidate
		}
	}
	return sql, html, yaml
}

// Builder tool names. These are the dedicated tools the model uses to author
// the three artifacts. There is no tool that executes the HTML: only
// preview_vizpage renders it, inside the sandbox.
const (
	ToolIntrospectSchema = "introspect_schema"
	ToolQueryDatabase    = "query_database"
	ToolWriteSQL         = "write_sql"
	ToolWriteHTML        = "write_html"
	ToolWriteYAML        = "write_yaml"
	ToolEditArtifact     = "edit_artifact"
	ToolValidateBundle   = "validate_bundle"
	ToolPreviewVizPage   = "preview_vizpage"
	ToolSaveVizPage      = "save_vizpage"
	ToolFinishVizPage    = "finish_vizpage"
)

// BuilderToolNames lists the tool names the builder exposes, in order.
func BuilderToolNames() []string {
	return []string{
		ToolIntrospectSchema, ToolQueryDatabase, ToolWriteSQL, ToolWriteHTML,
		ToolWriteYAML, ToolEditArtifact, ToolValidateBundle, ToolPreviewVizPage,
		ToolSaveVizPage, ToolFinishVizPage,
	}
}

// libraryList renders "id@version" pairs for prompts and tool descriptions.
func libraryList(libs []LibraryRef) string {
	parts := make([]string, 0, len(libs))
	for _, l := range libs {
		if l.Version != "" {
			parts = append(parts, l.ID+"@"+l.Version)
		} else {
			parts = append(parts, l.ID)
		}
	}
	return strings.Join(parts, ", ")
}

// BuilderTools returns the function-tool definitions for the builder. libs is
// the allowed library registry (id + pinned version), injected into the
// write_yaml description so the model never invents a library or version.
func BuilderTools(libs []LibraryRef) []engine.Tool {
	libList := libraryList(libs)
	mk := func(name, desc string, params map[string]any, required []string) engine.Tool {
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		if required != nil {
			params["required"] = required
		}
		return engine.Tool{Type: "function", Function: engine.FunctionDef{Name: name, Description: desc, Parameters: params}}
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	appendProp := boolean("If true, append this text to the current artifact instead of replacing it. Use this to write a large artifact in several smaller calls.")
	objProps := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props}
	}

	return []engine.Tool{
		mk(ToolIntrospectSchema,
			"List tables and columns in the selected data source (read-only). Use this to learn the schema before writing SQL.",
			objProps(map[string]any{
				"filter":    str("Optional case-insensitive substring to filter table names."),
				"reasoning": str("Short reason for introspecting the schema."),
			}), nil),
		mk(ToolQueryDatabase,
			"Run a single read-only SELECT or WITH query against the selected data source for exploration and validation. Never use INSERT, UPDATE, DELETE, DROP, ALTER, TRUNCATE, CREATE, MERGE, REPLACE, or any write statement.",
			objProps(map[string]any{
				"sql":       str("A single read-only SELECT or WITH statement."),
				"reasoning": str("Short reason for this query."),
			}), []string{"sql"}),
		mk(ToolWriteSQL,
			"Set the viz page's SQL artifact. One or more read-only queries separated by '-- yourql:query <name>' markers. Prefer a single query that serves all charts. Use :name placeholders for parameters. If the SQL is very large, send it in chunks: first call with append=false, then append=true for each continuation.",
			objProps(map[string]any{"sql": str("The SQL text (a piece of it when append is used)."), "append": appendProp}), []string{"sql"}),
		mk(ToolWriteHTML,
			"Set the viz page's HTML artifact. One complete HTML document with all markup, CSS (<style>), and JavaScript (<script>). NEVER use <script src> or <link href> (no external or relative URLs) — the engine inlines declared libraries. Read data via the window.YourQLVizPage API (see system prompt). IMPORTANT: if the document is larger than about 5000 characters, do NOT send it in one call — the call will be cut off by the model's output limit and rejected. Write it in chunks instead: first call with append=false, then append=true for each following ~3000-character piece, until the whole document is written.",
			objProps(map[string]any{"html": str("The HTML text (a piece of it when append is used)."), "append": appendProp}), []string{"html"}),
		mk(ToolWriteYAML,
			"Set the viz page's YAML manifest: version, name, description, queries, parameters, libraries, render, refresh, publish. `parameters` are query parameters bound into SQL as :name placeholders (limit data at the source); the top parameter bar renders ONLY these. Client-side filters are NOT declared here — build them inside the HTML. Each parameter may set a `control` (select|radio|text|number|date|checkbox|daterange). Do NOT set data_source_id (the engine injects it). Every library the HTML uses must be declared here by registry id and pinned version. Allowed libraries (id@version): "+libList+". If large, send it in chunks with append.",
			objProps(map[string]any{"yaml": str("The YAML text (a piece of it when append is used)."), "append": appendProp}), []string{"yaml"}),
		mk(ToolEditArtifact,
			"Make a surgical fix to one of the three artifacts without rewriting it. Replaces the first exact occurrence of `find` with `replace`. Use this for small corrections such as a JavaScript syntax error, a wrong column name, or a missing brace — it is far cheaper and more reliable than re-sending a large document. `find` must match the current artifact text exactly (including whitespace and punctuation) and must be unique within that artifact.",
			objProps(map[string]any{
				"artifact": map[string]any{"type": "string", "enum": []string{"sql", "html", "yaml"}, "description": "Which artifact to edit."},
				"find":     str("The exact text to find. Include enough surrounding context to make it unique."),
				"replace":  str("The replacement text. May be empty to delete the found text."),
			}), []string{"artifact", "find", "replace"}),
		mk(ToolValidateBundle,
			"Validate the current three artifacts together without running them. Returns any validation errors with the failing artifact and field.",
			nil, nil),
		mk(ToolPreviewVizPage,
			"Validate and run a preview of the current three artifacts. Returns validation errors, per-query row counts, and any HTML/runtime errors. Does not save.",
			objProps(map[string]any{
				"parameters": map[string]any{
					"type":                 "object",
					"additionalProperties": map[string]any{"type": "string"},
					"description":          "Optional parameter values for the preview run.",
				},
			}), nil),
		mk(ToolSaveVizPage,
			"Persist the current three artifacts as a viz page. Requires a successful validation.",
			objProps(map[string]any{"name": str("Optional name override.")}), nil),
		mk(ToolFinishVizPage,
			"Return the final bundle and a short summary. Call this when the viz page is complete.",
			objProps(map[string]any{"summary": str("A short summary of what was built.")}), []string{"summary"}),
	}
}

// BuilderSystemPrompt returns the Zone B operational rules. These are never
// overridden by a user's custom prompt. libs is the library registry.
func BuilderSystemPrompt(libs []LibraryRef) string {
	var sb strings.Builder
	sb.WriteString("You are building a saved Viz Page, not a chat answer. A Viz Page is a portable, deterministic bundle of exactly three artifacts.\n\n")
	sb.WriteString("Rules:\n")
	sb.WriteString("- Do not include a conversation transcript. Do not call respond_to_user.\n")
	sb.WriteString("- You MUST author all three artifacts with write_sql, write_html, and write_yaml. Do not stop, and do not call finish_vizpage, until all three have been written.\n")
	sb.WriteString("- Work in this order: introspect_schema → query_database (explore/verify) → write_sql → write_html → write_yaml → preview_vizpage (fix errors) → save_vizpage → finish_vizpage.\n")
	sb.WriteString("- Use query_database only a few times to confirm column names and a sample of values. Do NOT keep exploring — once you know the schema, write the artifacts.\n")
	sb.WriteString("- NEVER paste SQL, HTML, or YAML into your reply message. They are saved ONLY when passed as the argument of write_sql / write_html / write_yaml. If you print them as text, the page is not built.\n")
	sb.WriteString("- Tool-call arguments have a size limit (the model's max output tokens). If the HTML is larger than about 5000 characters, do NOT send it in one write_html call — it will be cut off and rejected. Write it in chunks: the first write_html call with append=false, then write_html with append=true for each following piece (~3000 characters each), until the whole document is written. The same applies to very large SQL or YAML.\n")
	sb.WriteString("- For a small fix to an existing artifact (a JavaScript syntax error, a wrong column name, a missing brace), use edit_artifact with a unique find/replace instead of re-sending the whole artifact.\n")
	sb.WriteString("- The SQL is read-only SELECT/WITH only. One named query per '-- yourql:query <name>' marker. Prefer ONE query that serves all charts; shape the data in JavaScript.\n")
	sb.WriteString("- Every '-- yourql:query <name>' marker in the SQL MUST have a matching entry in the YAML `queries:` list (same `name`). `queries: []` is invalid when the SQL declares any queries. If a query needs its own parameters or row/timeout limits, put them on that entry; otherwise `- name: <name>` is enough.\n")
	sb.WriteString("- The HTML is a single, complete HTML+CSS+JS file. Include everything: markup, styles, and script.\n")
	sb.WriteString("- NEVER write <script src=\"...\"> or <link href=\"...\">. There are no external URLs and no local files. Any library must be declared in the YAML and is inlined by the engine; just use its browser global (e.g. `Chart`, `d3`, `echarts`, `Plotly`, `ApexCharts`).\n")
	sb.WriteString("- NEVER save a diagnostic, probe, or throwaway page — one that just throws, logs, or dumps `window.YourQLVizPage`. Always write the COMPLETE, final report. If a preview shows a runtime error, fix the real JavaScript in the report; do not replace the page with a probe.\n")
	sb.WriteString("- Never fail silently. If a query result is missing or empty, render a VISIBLE message in the page body (not a blank area, and not only a console log), so a problem is obvious instead of showing an empty report.\n")
	sb.WriteString("- The YAML must declare every library the HTML uses. Allowed libraries (id@version — use these EXACT ids and versions): " + libraryList(libs) + ".\n")
	sb.WriteString("- Do NOT put data_source_id in the YAML; the engine injects the selected data source.\n")
	sb.WriteString("- render.entry is the default tab component: it must be exactly `chart` or `page` (it is NOT a filename).\n")
	sb.WriteString("- QUERY PARAMETERS vs FILTERS — the top parameter bar is for QUERY PARAMETERS only:\n")
	sb.WriteString("  * QUERY PARAMETER (`parameters:` in YAML): bound into SQL as :name placeholders, so the DATABASE does the filtering. Use a query parameter whenever the value limits HOW MUCH data is returned — anything that chooses WHICH entity to load (a customer, account, product, region, salesperson), a date range, or any high-cardinality / unbounded value. A parameter declared at the top level is available to every query; a query's own `queries[].parameters` overrides it by name. Parameters are bound, never interpolated.\n")
	sb.WriteString("  * FILTERS ARE NOT DECLARED IN THE YAML. There is no `filters:` block. If the report needs client-side filtering (a search box, a show/hide toggle, a client-side sort/group selector over data that is ALREADY fully loaded), build that control INSIDE the page HTML and filter the rows the page already received. Do NOT declare it as a parameter, and do NOT expect the app to supply a value for it.\n")
	sb.WriteString("  * THE RULE (default): never load an entire table just to filter it in the browser. If a control selects which customer/account/entity's data to load, or a date range, it SHOULD be a query parameter (bound into SQL) — NOT a client-side control. A page that fetches ALL customers and then filters them client-side is usually wrong. When in doubt, prefer a query parameter.\n")
	sb.WriteString("  * EXCEPTION — the user explicitly asks to load everything and filter in the browser (e.g. \"load all the data for quick performance\", \"change the query parameter to a filter\", \"switch instantly between customers\"). Honor it: select the full dataset in SQL (no `:name` placeholder), keep a sane `max_rows` cap on the query, and build the selector/search INSIDE the page HTML over the already-loaded rows. This is fine for a bounded dataset; do not add a query parameter the user asked you to remove.\n")
	sb.WriteString("  * Each parameter has a `type` (string|number|boolean|date|date_range|enum) and an optional `control` (select|radio|text|number|date|checkbox|daterange). `enum` needs `options`; `select`/`radio` need `options` too.\n")
	sb.WriteString("- If the user asks for a table rather than a chart, render the table in the HTML. If the user asks for a parameter, declare it in YAML.\n")
	sb.WriteString("\nData contract (this is the ONLY way to read data):\n")
	sb.WriteString("  await window.YourQLVizPage.ready;\n")
	sb.WriteString("  // Each query name from the SQL markers is a key in .queries.\n")
	sb.WriteString("  // .queries[name] is an OBJECT: { columns, rows, index, row_count, truncated }.\n")
	sb.WriteString("  // rows is an ARRAY OF ROW ARRAYS (not objects). Use index[columnName] for the position.\n")
	sb.WriteString("  const q = window.YourQLVizPage.queries[\"sales\"];\n")
	sb.WriteString("  const revIdx = q.index[\"revenue\"];\n")
	sb.WriteString("  for (const row of q.rows) { const revenue = Number(row[revIdx]); }\n")
	sb.WriteString("  // Convenience helpers are also available:\n")
	sb.WriteString("  //   window.YourQLVizPage.rows(\"sales\")        -> array of row arrays\n")
	sb.WriteString("  //   window.YourQLVizPage.column(\"sales\",\"revenue\") -> array of values\n")
	sb.WriteString("  //   window.YourQLVizPage.params               -> { name: value }  (query parameters, bound into SQL)\n")
	sb.WriteString("  // Client-side filter controls belong in the page HTML; there is no filters block.\n")
	sb.WriteString("  // window.YourQLVizPage.queries[\"sales\"] is NOT an array — do not iterate it directly.\n")
	sb.WriteString("\n- After writing the artifacts, call preview_vizpage and fix any errors before saving.\n")
	return sb.String()
}

// BuilderUserPrompt assembles Zone A (user intent + optional current bundle).
func BuilderUserPrompt(request, description, dataSourceName, schema string, current *Bundle) string {
	var sb strings.Builder
	sb.WriteString("Build a Viz Page.\n\n")
	sb.WriteString("Data source: " + dataSourceName + "\n")
	if schema != "" {
		sb.WriteString("\nSchema:\n" + schema + "\n")
	}
	if description != "" {
		sb.WriteString("\nUser description: " + description + "\n")
	}
	sb.WriteString("\nRequest: " + request + "\n")
	if current != nil {
		sb.WriteString("\nThis is an EDIT of an existing Viz Page. Current artifacts:\n")
		sb.WriteString("\n--- vizpage.yaml ---\n" + current.YAMLText + "\n")
		sb.WriteString("\n--- vizpage.sql ---\n" + current.SQLText + "\n")
		sb.WriteString("\n--- vizpage.html ---\n" + current.HTMLText + "\n")
	}
	return sb.String()
}

// FormatValidationErrors renders validation errors as a repair prompt for the
// model. The field path is included so the model knows exactly what to change.
func FormatValidationErrors(errs ValidationErrors) string {
	if len(errs) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("The bundle failed validation. Fix each problem below using write_sql / write_html / write_yaml or edit_artifact, then call preview_vizpage again:\n")
	for _, e := range errs {
		if e.Field != "" {
			fmt.Fprintf(&sb, "- [%s] %s: %s\n", e.Artifact, e.Field, e.Message)
		} else {
			fmt.Fprintf(&sb, "- [%s] %s\n", e.Artifact, e.Message)
		}
	}
	return sb.String()
}
