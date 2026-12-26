package vizpages

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// HDVBSpecGuide returns a compact, authoritative reference for the Data
// Visualization in HTML Bundle Spec (HDVB/1) — the exact details a model must
// produce when it authors a Viz Page. It is injected into the builder system
// prompt so every model builds bundles that conform to the standard and run on
// any HDVB host.
//
// The full standard is documentation/HDVB_TECHNICAL_SPEC_STANDARD.md. This
// guide is the authoring subset; when the two disagree, the standard wins.
func HDVBSpecGuide() string {
	var sb strings.Builder
	sb.WriteString("DATA VISUALIZATION IN HTML BUNDLE SPEC (HDVB/1) — the standard your dashboard must conform to.\n")
	sb.WriteString("A dashboard IS an HDVB bundle. YourQL stores its three authored artifacts and exports them\n")
	sb.WriteString("as a portable bundle (manifest + one file per query + entry document + libraries).\n\n")

	sb.WriteString("The bundle is: a manifest, an entry document, and one query per file.\n")
	sb.WriteString("  manifest.yaml   identity + connections + queries + parameters + libraries (the only required file)\n")
	sb.WriteString("  queries/<name>.sql   one read-only query per file; the file name IS the query name\n")
	sb.WriteString("  index.html      the entry document (a complete, self-contained HTML+CSS+JS page)\n")
	sb.WriteString("  lib/            resolved library assets (the host inlines them; never reference a URL)\n")
	sb.WriteString("  assets/<name>   author-uploaded assets (images, fonts, GeoJSON, JSON, CSS) the host inlines\n\n")

	sb.WriteString("MANIFEST FIELDS (YAML). Only hdvb and name are required.\n")
	sb.WriteString("  hdvb: 1                     format version (HDVB/1). `version: 1` is an accepted alias.\n")
	sb.WriteString("  name: <string>             required; the page name.\n")
	sb.WriteString("  description: <string>      optional.\n")
	sb.WriteString("  connection: main           the LOGICAL connection name; the host maps it to a real database.\n")
	sb.WriteString("                             Default `main`. NEVER put a host, database, user, or password here.\n")
	sb.WriteString("  dialect: ansi              the SQL dialect your queries are written in (ansi|postgres|mysql|sqlite|…).\n")
	sb.WriteString("                             Default `ansi`. A host refuses a query whose dialect does not match.\n")
	sb.WriteString("  entry: index.html          the entry document name. Default `index.html`.\n")
	sb.WriteString("  queries:                   one entry per query file; `- name: <name>` is enough. Add per-query\n")
	sb.WriteString("                             `connection`, `dialect`, `parameters`, `max_rows`, `timeout_seconds`.\n")
	sb.WriteString("  parameters:                page-level parameters available to every query (see below).\n")
	sb.WriteString("  libraries:                 every external library the page uses, by registry id + pinned version.\n")
	sb.WriteString("  render: {height, theme, entry}   YourQL presentation hints (entry: chart|page).\n")
	sb.WriteString("  datasources:               optional; the host auto-fills a sanitized connection descriptor.\n")
	sb.WriteString("                             Omit it — do NOT author host names, credentials, or prompts.\n")
	sb.WriteString("  meta, extensions:          optional; extension keys MUST start with `x-`.\n\n")

	sb.WriteString("PARAMETERS & PLACEHOLDERS.\n")
	sb.WriteString("  * Canonical placeholder token: {{name}}. `:name` is an accepted alias; prefer {{name}}.\n")
	sb.WriteString("  * A value parameter is BOUND as a driver argument — it is NEVER interpolated into SQL text.\n")
	sb.WriteString("    Write `WHERE region = {{region}}`, never string-concatenate the value into the SQL.\n")
	sb.WriteString("  * Types: string | integer | number | boolean | date | datetime | time |\n")
	sb.WriteString("           date_range ({{x_start}}/{{x_end}}) | datetime_range | enum | list\n")
	sb.WriteString("           identifier | column | table   (structural — see below)\n")
	sb.WriteString("  * enum uses `options:`; select/radio controls need `options:` too.\n")
	sb.WriteString("  * list binds many values: `WHERE status IN ({{status_list}})`. An empty list matches zero rows.\n")
	sb.WriteString("  * identifier/column/table are STRUCTURAL: they substitute a quoted identifier, so they are\n")
	sb.WriteString("    NOT bound. They MUST declare an `options:` allowlist and MUST be used only for a table,\n")
	sb.WriteString("    column, or ORDER BY selector chosen from that allowlist (e.g. ORDER BY {{sort_col}}).\n")
	sb.WriteString("  * immutable: true marks a parameter as part of the signed access grant: a viewer may not\n")
	sb.WriteString("    change it in a shared link. Use it for organization_id / tenant / account scope. Everything\n")
	sb.WriteString("    else is mutable (a view control). The bundle declares this; the host holds the signing key.\n\n")

	sb.WriteString("CONNECTIONS. A bundle names connections; the host owns the databases and their credentials.\n")
	sb.WriteString("  * `connection:` is the DEFAULT for every query. A query entry may override it with its own\n")
	sb.WriteString("    `connection: <name>` to read from a different database — one bundle, many databases.\n")
	sb.WriteString("  * Use only connection names the host told you are available. Do NOT invent a connection.\n")
	sb.WriteString("  * Each query runs on its own connection; the host NEVER joins across connections. If a page\n")
	sb.WriteString("    needs data from two databases, run two queries and combine them in the page's JavaScript.\n")
	sb.WriteString("  * The SQL runs READ-ONLY, in a read-only role/transaction. SELECT/WITH only.\n\n")

	sb.WriteString("DATA CONTRACT (how the entry document reads its rows).\n")
	sb.WriteString("  await window.DataVizBundle.ready;                 // window.YourQLVizPage is the same object (alias)\n")
	sb.WriteString("  const q = window.DataVizBundle.queries[\"<name>\"]; // { columns, rows, index, row_count, truncated }\n")
	sb.WriteString("  const i = q.index[\"<column>\"]; for (const row of q.rows) { const v = row[i]; }\n")
	sb.WriteString("  window.DataVizBundle.params   // { name: value } — the bound query parameters\n")
	sb.WriteString("  Helpers: window.DataVizBundle.rows(name) / .column(name, col).\n")
	sb.WriteString("  HTML ESCAPING: use window.DataVizBundle.escapeHtml(v) when you build HTML strings for\n")
	sb.WriteString("  innerHTML. NEVER hand-write an esc()/entity map — it is a top cause of JS syntax errors.\n")
	sb.WriteString("  The payload is schema `hdvb-payload/1`. Numbers: integers beyond ±2^53 and all DECIMAL/\n")
	sb.WriteString("  NUMERIC are delivered as STRINGS (do not trust them as Number without parsing). Timestamps are\n")
	sb.WriteString("  UTC ISO-8601 with `Z`.\n\n")

	sb.WriteString("ASSETS (author-uploaded files under assets/).\n")
	sb.WriteString("  * Reference an asset by its relative path exactly as uploaded: <img src=\"assets/logo.svg\">,\n")
	sb.WriteString("    <link rel=\"stylesheet\" href=\"assets/theme.css\">, url(assets/bg.png). The host inlines it.\n")
	sb.WriteString("  * Read a data asset in JS (there is no network; never fetch()):\n")
	sb.WriteString("      window.DataVizBundle.asset(\"world.geo.json\")   // parsed JSON (or undefined)\n")
	sb.WriteString("      window.DataVizBundle.assetText(\"data.csv\")      // raw text\n")
	sb.WriteString("      window.DataVizBundle.assetDataURL(\"logo.svg\")   // data: URL\n")
	sb.WriteString("      window.DataVizBundle.assets()                     // [{name, media_type, size}]\n\n")

	sb.WriteString("LIBRARIES & OFFLINE RENDERING.\n")
	sb.WriteString("  * NEVER write a CDN <script src> or <link href> (http(s)://… or a file path) — there is no\n")
	sb.WriteString("    network in the frame. (A relative <link href=\"assets/<name>\"> for an uploaded asset is\n")
	sb.WriteString("    allowed; see ASSETS.)\n")
	sb.WriteString("  * Declare every library in `libraries:` by its exact registry id and pinned version; the host\n")
	sb.WriteString("    inlines it and its browser global becomes available (Chart, d3, echarts, Plotly, …).\n\n")

	sb.WriteString("INTEGRITY. Every authored file is covered by the bundle hash (hdvb1:<sha256>); editable text is\n")
	sb.WriteString("CRLF-normalized before hashing. A query is never omitted on error: a failing query keeps its\n")
	sb.WriteString("entry with an `error` string and empty rows, so the page can show what went wrong.\n")
	return sb.String()
}

// DialectForDataSource maps a YourQL data-source type to an HDVB dialect token.
func DialectForDataSource(sourceType string) string {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "postgres", "postgresql", "redshift":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite":
		return "sqlite"
	case "sqlserver", "mssql":
		return "sqlserver"
	case "bigquery":
		return "bigquery"
	case "snowflake":
		return "snowflake"
	case "duckdb":
		return "duckdb"
	case "csv", "xlsx":
		return "ansi"
	case "databricks":
		// Databricks SQL (Spark SQL) is largely ANSI; the spec has no
		// dedicated dialect token, so query authors use ansi.
		return "ansi"
	default:
		return DefaultDialect
	}
}

// ImmutableParamNames returns the names of page-level parameters declared
// immutable, in declaration order. A host signs exactly these when it mints a
// shared link (HDVB §10.1).
func ImmutableParamNames(m *Manifest) []string {
	if m == nil {
		return nil
	}
	var out []string
	for _, p := range m.Parameters {
		if p.Immutable && p.Name != "" {
			out = append(out, p.Name)
		}
	}
	return out
}

// HDVBManifest is the clean, portable manifest an HDVB host consumes. It contains
// only standard fields — never a host id, credential, render hint, or filter
// block. Host-specific facts travel under `extensions`.
type HDVBManifest struct {
	HDVB        int              `yaml:"hdvb"`
	Name        string           `yaml:"name"`
	Description string           `yaml:"description,omitempty"`
	Connection  string           `yaml:"connection,omitempty"`
	Dialect     string           `yaml:"dialect,omitempty"`
	Entry       string           `yaml:"entry,omitempty"`
	Queries     []HDVBQuery      `yaml:"queries,omitempty"`
	Parameters  []ParameterSpec  `yaml:"parameters,omitempty"`
	Libraries   []LibraryRef     `yaml:"libraries,omitempty"`
	Datasources []DataSourceSpec `yaml:"datasources,omitempty"`
	Meta        map[string]any   `yaml:"meta,omitempty"`
	Extensions  map[string]any   `yaml:"extensions,omitempty"`
}

// HDVBQuery is the HDVB form of one query declaration.
type HDVBQuery struct {
	Name           string            `yaml:"name"`
	Description    string            `yaml:"description,omitempty"`
	Connection     string            `yaml:"connection,omitempty"`
	Dialect        string            `yaml:"dialect,omitempty"`
	Parameters     []ParameterSpec   `yaml:"parameters,omitempty"`
	Types          map[string]string `yaml:"types,omitempty"`
	MaxRows        int               `yaml:"max_rows,omitempty"`
	TimeoutSeconds int               `yaml:"timeout_seconds,omitempty"`
}

// BuildHDVBManifestYAML renders a clean HDVB/1 manifest for export. connection
// and dialect are the host-resolved values (a data-source name and its
// dialect). When the source manifest carries a YourQL data_source_id it is
// preserved under extensions.x-yourql, never as a top-level key, so a strict
// HDVB validator never rejects it.
func BuildHDVBManifestYAML(m *Manifest, connection, dialect string) (string, error) {
	if m == nil {
		return "", nil
	}
	if connection == "" {
		connection = m.EffectiveConnection()
	}
	if dialect == "" {
		dialect = m.EffectiveDialect()
	}
	out := &HDVBManifest{
		HDVB:        HDVBVersion,
		Name:        m.Name,
		Description: m.Description,
		Connection:  connection,
		Dialect:     dialect,
		Entry:       m.EffectiveEntry(),
		Parameters:  m.Parameters,
		Libraries:   m.Libraries,
		Datasources: m.Datasources,
		Meta:        m.Meta,
	}
	for _, q := range m.Queries {
		out.Queries = append(out.Queries, HDVBQuery{
			Name:           q.Name,
			Description:    q.Description,
			Connection:     q.Connection,
			Dialect:        q.Dialect,
			Parameters:     q.Parameters,
			Types:          q.Types,
			MaxRows:        q.MaxRows,
			TimeoutSeconds: q.TimeoutSeconds,
		})
	}
	// Host-specific extensions: keep the YourQL data-source id, but only under
	// the x-yourql namespace.
	ext := map[string]any{}
	for k, v := range m.Extensions {
		ext[k] = v
	}
	if m.DataSourceID > 0 {
		y := map[string]any{}
		if existing, ok := ext["x-yourql"].(map[string]any); ok {
			for k, v := range existing {
				y[k] = v
			}
		}
		y["data_source_id"] = m.DataSourceID
		ext["x-yourql"] = y
	}
	if len(ext) > 0 {
		out.Extensions = ext
	}
	raw, err := yaml.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
