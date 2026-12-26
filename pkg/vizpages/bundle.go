// Package vizpages implements the pure, LLM-free and database-free core of the
// Viz Page subsystem: parsing the three artifacts (YAML manifest, SQL queries,
// HTML document), validating them, binding parameters, building the data
// payload, assembling the sandboxed document, and orchestrating a run over
// injected Executor/Store interfaces.
//
// It imports pkg/engine for value types and the read-only validator, but it
// never opens a database connection, never calls a driver, and never invokes a
// model. See documentation/enhancements/VIZ_PAGES.md.
package vizpages

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ManifestVersion is the only supported manifest version. HDVBVersion is the
// HDVB/1 format version; a manifest may declare either `version: 1` (legacy) or
// `hdvb: 1` (HDVB). They are the same number and interchangeable on read.
const (
	ManifestVersion = 1
	HDVBVersion     = 1

	// DefaultConnection is the HDVB logical connection name a bundle uses when
	// it does not name one. The host maps it to a real database (§8.9).
	DefaultConnection = "main"
	// DefaultDialect is the HDVB SQL dialect assumed when a bundle does not
	// declare one.
	DefaultDialect = "ansi"
	// DefaultEntry is the HDVB entry document name.
	DefaultEntry = "index.html"
)

// Limits enforced by validation.
const (
	MaxNameLength        = 200
	MaxDescriptionLength = 2000
	MaxTags              = 20
	MaxTagLength         = 40
	MinRenderHeight      = 120
	MaxRenderHeight      = 2000
	DefaultRenderHeight  = 400
	MaxHTMLBytes         = 512 * 1024 // hard limit
	WarnHTMLBytes        = 256 * 1024 // warning threshold
	MaxQueryRows         = 10000
	DefaultMaxRows       = 1000
	MaxTimeoutSeconds    = 300
	DefaultTimeout       = 30
	MaxIntervalSeconds   = 86400
)

// Manifest is the parsed form of vizpage.yaml / manifest.yaml. HDVB fields
// (`hdvb`, `connection`, `dialect`, `entry`, `meta`, `extensions`) travel
// alongside the earlier YourQL fields so one manifest satisfies both.
type Manifest struct {
	HDVB         int              `yaml:"hdvb,omitempty" json:"hdvb,omitempty"`
	Version      int              `yaml:"version,omitempty" json:"version"`
	Name         string           `yaml:"name" json:"name"`
	Description  string           `yaml:"description,omitempty" json:"description"`
	Tags         []string         `yaml:"tags,omitempty" json:"tags"`
	Connection   string           `yaml:"connection,omitempty" json:"connection,omitempty"`
	Dialect      string           `yaml:"dialect,omitempty" json:"dialect,omitempty"`
	Entry        string           `yaml:"entry,omitempty" json:"entry,omitempty"`
	DataSourceID int64            `yaml:"data_source_id,omitempty" json:"data_source_id"`
	Queries      []QuerySpec      `yaml:"queries" json:"queries"`
	Parameters   []ParameterSpec  `yaml:"parameters,omitempty" json:"parameters"`
	Filters      []ParameterSpec  `yaml:"filters,omitempty" json:"filters"`
	Libraries    []LibraryRef     `yaml:"libraries,omitempty" json:"libraries"`
	Datasources  []DataSourceSpec `yaml:"datasources,omitempty" json:"datasources,omitempty"`
	Render       RenderSpec       `yaml:"render" json:"render"`
	Refresh      RefreshSpec      `yaml:"refresh,omitempty" json:"refresh"`
	Publish      PublishSpec      `yaml:"publish,omitempty" json:"publish"`
	Meta         map[string]any   `yaml:"meta,omitempty" json:"meta,omitempty"`
	Extensions   map[string]any   `yaml:"extensions,omitempty" json:"extensions,omitempty"`
}

// EffectiveConnection returns the logical connection name, defaulting to
// DefaultConnection.
func (m *Manifest) EffectiveConnection() string {
	if m == nil || m.Connection == "" {
		return DefaultConnection
	}
	return m.Connection
}

// EffectiveDialect returns the declared SQL dialect, defaulting to
// DefaultDialect.
func (m *Manifest) EffectiveDialect() string {
	if m == nil || m.Dialect == "" {
		return DefaultDialect
	}
	return m.Dialect
}

// EffectiveEntry returns the entry document name, defaulting to DefaultEntry.
func (m *Manifest) EffectiveEntry() string {
	if m == nil || m.Entry == "" {
		return DefaultEntry
	}
	return m.Entry
}

// QuerySpecByName returns the manifest query declaration with the given name.
func (m *Manifest) QuerySpecByName(name string) *QuerySpec {
	if m == nil {
		return nil
	}
	for i := range m.Queries {
		if m.Queries[i].Name == name {
			return &m.Queries[i]
		}
	}
	return nil
}

// EffectiveQueryConnection returns the logical connection a named query runs on
// (HDVB §8.9): the query's own `connection` override, else the manifest default.
// A bundle may route different queries to different databases; the host
// resolves each name through its catalog.
func (m *Manifest) EffectiveQueryConnection(name string) string {
	if qs := m.QuerySpecByName(name); qs != nil && qs.Connection != "" {
		return qs.Connection
	}
	return m.EffectiveConnection()
}

// QuerySpec is one named query declaration.
type QuerySpec struct {
	Name           string            `yaml:"name" json:"name"`
	Description    string            `yaml:"description,omitempty" json:"description,omitempty"`
	Connection     string            `yaml:"connection,omitempty" json:"connection,omitempty"`
	Dialect        string            `yaml:"dialect,omitempty" json:"dialect,omitempty"`
	Parameters     []ParameterSpec   `yaml:"parameters,omitempty" json:"parameters"`
	Types          map[string]string `yaml:"types,omitempty" json:"types,omitempty"`
	MaxRows        int               `yaml:"max_rows,omitempty" json:"max_rows"`
	TimeoutSeconds int               `yaml:"timeout_seconds,omitempty" json:"timeout_seconds"`
}

// ParameterSpec describes a query parameter (bound into SQL as {{name}}) or a
// report filter (delivered to the HTML for client-side filtering).
//
// Type is the value type (string|number|boolean|date|date_range|enum) used for
// validation. Control is the UI widget the parameter bar renders
// (select|radio|text|number|date|checkbox|daterange); when empty it is inferred
// from Type.
type ParameterSpec struct {
	Name     string   `yaml:"name" json:"name"`
	Type     string   `yaml:"type" json:"type"`
	Control  string   `yaml:"control,omitempty" json:"control,omitempty"`
	Label    string   `yaml:"label,omitempty" json:"label"`
	Default  string   `yaml:"default,omitempty" json:"default"`
	Required bool     `yaml:"required,omitempty" json:"required"`
	Options  []string `yaml:"options,omitempty" json:"options"`
	// Description is accepted for documentation only; it is not rendered by the
	// parameter bar but is common in model-authored manifests.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	// HDVB additions. Immutable marks a parameter as part of the signed access
	// grant (§10): a viewer may not change it in a signed link. Multiple marks
	// a parameter that carries several values (an IN-list); ElemType is the
	// scalar type of those values when Type is "list".
	Immutable bool   `yaml:"immutable,omitempty" json:"immutable,omitempty"`
	Multiple  bool   `yaml:"multiple,omitempty" json:"multiple,omitempty"`
	ElemType  string `yaml:"elem_type,omitempty" json:"elem_type,omitempty"`
}

// LibraryRef declares an external JS/CSS library dependency by registry id.
type LibraryRef struct {
	ID        string `yaml:"id" json:"id"`
	Version   string `yaml:"version" json:"version"`
	Global    string `yaml:"global,omitempty" json:"global"`
	URL       string `yaml:"url,omitempty" json:"url"`
	Integrity string `yaml:"integrity,omitempty" json:"integrity"`
}

// RenderSpec controls how the assembled document is displayed.
type RenderSpec struct {
	Height int    `yaml:"height" json:"height"`
	Theme  string `yaml:"theme" json:"theme"` // auto | light | dark
	Entry  string `yaml:"entry" json:"entry"` // chart | page
}

// RefreshSpec controls automatic refresh.
type RefreshSpec struct {
	Mode            string `yaml:"mode" json:"mode"` // manual | on_open | interval
	IntervalSeconds int    `yaml:"interval_seconds,omitempty" json:"interval_seconds"`
}

// PublishSpec controls publishing to the YourQL online service.
type PublishSpec struct {
	Slug       string `yaml:"slug,omitempty" json:"slug"`
	Visibility string `yaml:"visibility,omitempty" json:"visibility"` // private | unlisted | public
	Mode       string `yaml:"mode,omitempty" json:"mode"`             // snapshot | live
	// Enabled is accepted (models frequently emit `publish: {enabled: true}`).
	// Absent/false both mean "not published"; publishing is driven by the export
	// action, not by this flag.
	Enabled bool `yaml:"enabled,omitempty" json:"enabled,omitempty"`
}

// Bundle is the three-artifact unit: canonical text plus the parsed manifest
// and named queries.
type Bundle struct {
	YAMLText string
	SQLText  string
	HTMLText string

	Manifest *Manifest
	Queries  []Query // parsed from SQLText
}

// ParseBundle parses the three artifacts into a Bundle. It parses the YAML
// manifest and splits the SQL into named queries. It does not validate — call
// Validate separately.
func ParseBundle(yamlText, sqlText, htmlText string) (*Bundle, error) {
	m, err := ParseManifest(yamlText)
	if err != nil {
		return nil, err
	}
	queries, err := ParseSQL(sqlText, m)
	if err != nil {
		return nil, err
	}
	return &Bundle{
		YAMLText: yamlText,
		SQLText:  sqlText,
		HTMLText: htmlText,
		Manifest: m,
		Queries:  queries,
	}, nil
}

// ParseManifest unmarshals and applies defaults to vizpage.yaml.
func ParseManifest(yamlText string) (*Manifest, error) {
	var m Manifest
	dec := yaml.NewDecoder(strings.NewReader(yamlText))
	dec.KnownFields(true) // reject unknown fields (additionalProperties: false)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("invalid YAML manifest: %w", err)
	}
	applyManifestDefaults(&m)
	return &m, nil
}

func applyManifestDefaults(m *Manifest) {
	// HDVB `hdvb` and legacy `version` are the same value; accept either and
	// normalize so both are populated.
	if m.Version == 0 {
		m.Version = m.HDVB
	}
	if m.Version == 0 {
		m.Version = ManifestVersion
	}
	if m.HDVB == 0 {
		m.HDVB = m.Version
	}
	// Connection and dialect are intentionally NOT defaulted into the struct:
	// they are host facts (Repair fills them from the selected data source), and
	// the Effective* accessors supply `main`/`ansi` when unset. Entry is a
	// bundle fact with a fixed default.
	if m.Entry == "" {
		m.Entry = DefaultEntry
	}
	if m.Render.Height == 0 {
		m.Render.Height = DefaultRenderHeight
	}
	if m.Render.Theme == "" {
		m.Render.Theme = "auto"
	}
	if m.Render.Entry == "" {
		m.Render.Entry = "chart"
	}
	if m.Refresh.Mode == "" {
		m.Refresh.Mode = "manual"
	}
	if m.Publish.Visibility == "" {
		m.Publish.Visibility = "private"
	}
	if m.Publish.Mode == "" {
		m.Publish.Mode = "snapshot"
	}
	for i := range m.Queries {
		if m.Queries[i].MaxRows == 0 {
			m.Queries[i].MaxRows = DefaultMaxRows
		}
		if m.Queries[i].TimeoutSeconds == 0 {
			m.Queries[i].TimeoutSeconds = DefaultTimeout
		}
	}
}

// Query is a named, parsed SQL query.
type Query struct {
	Name           string
	SQL            string // the single statement, verbatim (no marker)
	MaxRows        int
	TimeoutSeconds int
}

// BundleHash returns the canonical SHA-256 over the three artifacts in the
// fixed order yaml, sql, html. The hash is stable for identical inputs.
func BundleHash(yamlText, sqlText, htmlText string) string {
	h := sha256.New()
	h.Write([]byte("yourql-vizpage-v1\x00"))
	h.Write([]byte(yamlText))
	h.Write([]byte("\x00"))
	h.Write([]byte(sqlText))
	h.Write([]byte("\x00"))
	h.Write([]byte(htmlText))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Hash returns the bundle's canonical hash.
func (b *Bundle) Hash() string {
	return BundleHash(b.YAMLText, b.SQLText, b.HTMLText)
}

// normalizeText converts CRLF to LF so a bundle hashes identically on any
// platform (HDVB §3.5): text files are normalized, binary files are not.
func normalizeText(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// hdvbTextExts are the extensions the HDVB/1 bundle hash treats as text (§3.5):
// their CRLF is normalized to LF before hashing. Every other file is hashed
// byte-for-byte.
var hdvbTextExts = map[string]bool{
	".html": true, ".css": true, ".js": true, ".sql": true, ".yaml": true,
	".yml": true, ".json": true, ".svg": true, ".txt": true, ".md": true,
}

// BundleHashFiles computes the HDVB/1 bundle hash (§3.5): SHA-256 over every
// bundled file, sorted by its bundle-relative UTF-8 path, each file
// contributing `path + 0x00 + bytes + 0x00`. Text files are CRLF-normalized to
// LF first; all other files are hashed verbatim. The digest is namespaced with
// the `hdvb1:` prefix so a future change to canonicalization cannot collide.
// Host-written files (manifest.json, data.json) MUST NOT be passed in.
func BundleHashFiles(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths) // Go compares strings by UTF-8 byte order, per §3.5
	h := sha256.New()
	for _, p := range paths {
		body := files[p]
		if hdvbTextExts[path.Ext(p)] {
			body = []byte(normalizeText(string(body)))
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(body)
		h.Write([]byte{0})
	}
	return "hdvb1:" + hex.EncodeToString(h.Sum(nil))
}

// HDVBFileSet returns the bundle-author-controlled files of the HDVB/1 bundle
// (§3.5), keyed by bundle-relative path with `/` separators: the manifest
// (`manifest.yaml`), the entry document, one file per query
// (`queries/<name>.sql`), every resolved library (`lib/<sha256>.<kind>`), and
// every author asset (`assets/<name>`). When manifestText is empty the canonical
// HDVB manifest is rendered with the bundle's effective connection and dialect.
//
// Callers pass the *same* values the exporter writes, so the run-time and
// export-time hashes agree on any host.
func (b *Bundle) HDVBFileSet(manifestText string, assets []ResolvedAsset, userAssets []UserAsset) map[string][]byte {
	if manifestText == "" {
		if m, err := BuildHDVBManifestYAML(b.Manifest, "", ""); err == nil && m != "" {
			manifestText = m
		} else {
			manifestText = b.YAMLText
		}
	}
	files := map[string][]byte{
		"manifest.yaml":             []byte(manifestText),
		b.Manifest.EffectiveEntry(): []byte(b.HTMLText),
	}
	for _, q := range b.Queries {
		files["queries/"+q.Name+".sql"] = []byte(QueryFileBody(q.SQL))
	}
	for _, a := range assets {
		sum := sha256.Sum256([]byte(a.Content))
		files[fmt.Sprintf("lib/%x.%s", sum[:], a.Kind)] = []byte(a.Content)
	}
	for _, ua := range userAssets {
		files["assets/"+ua.Name] = ua.Content
	}
	return files
}

// QueryFileBody is the exact byte content of a query's `queries/<name>.sql`
// file: the statement, with a trailing newline guaranteed. The bundle hash
// covers these bytes, so the exporter and the hasher MUST share this function.
func QueryFileBody(sql string) string {
	if !strings.HasSuffix(sql, "\n") {
		return sql + "\n"
	}
	return sql
}

// HDVBHash returns the HDVB/1 hash (§3.5) of the bundle's manifest, entry, and
// query files, using the bundle's effective connection and dialect. Resolved
// library assets are not available here; pass them to HDVBFileSet at the call
// sites that have them so the hash matches the exported bundle.
func (b *Bundle) HDVBHash() string {
	return BundleHashFiles(b.HDVBFileSet("", nil, nil))
}

// MarshalManifest renders a manifest back to canonical YAML. It is used after
// repair/normalization so the stored YAML always reflects the effective
// configuration (e.g. the injected data_source_id).
func MarshalManifest(m *Manifest) (string, error) {
	out, err := yaml.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// QueryByName returns the named query, or nil.
func (b *Bundle) QueryByName(name string) *Query {
	for i := range b.Queries {
		if b.Queries[i].Name == name {
			return &b.Queries[i]
		}
	}
	return nil
}

// LibraryIDs returns the declared library ids, comma-joined for indexing.
func (b *Bundle) LibraryIDs() string {
	ids := make([]string, 0, len(b.Manifest.Libraries))
	for _, l := range b.Manifest.Libraries {
		ids = append(ids, l.ID)
	}
	return strings.Join(ids, ",")
}
