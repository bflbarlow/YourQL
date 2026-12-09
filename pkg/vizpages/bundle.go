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
	"strings"

	"gopkg.in/yaml.v3"
)

// ManifestVersion is the only supported manifest version.
const ManifestVersion = 1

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

// Manifest is the parsed form of vizpage.yaml.
type Manifest struct {
	Version      int             `yaml:"version" json:"version"`
	Name         string          `yaml:"name" json:"name"`
	Description  string          `yaml:"description,omitempty" json:"description"`
	Tags         []string        `yaml:"tags,omitempty" json:"tags"`
	DataSourceID int64           `yaml:"data_source_id,omitempty" json:"data_source_id"`
	Queries      []QuerySpec     `yaml:"queries" json:"queries"`
	Parameters   []ParameterSpec `yaml:"parameters,omitempty" json:"parameters"`
	Filters      []ParameterSpec `yaml:"filters,omitempty" json:"filters"`
	Libraries    []LibraryRef    `yaml:"libraries,omitempty" json:"libraries"`
	Render       RenderSpec      `yaml:"render" json:"render"`
	Refresh      RefreshSpec     `yaml:"refresh,omitempty" json:"refresh"`
	Publish      PublishSpec     `yaml:"publish,omitempty" json:"publish"`
}

// QuerySpec is one named query declaration.
type QuerySpec struct {
	Name           string          `yaml:"name" json:"name"`
	Description    string          `yaml:"description,omitempty" json:"description,omitempty"`
	Parameters     []ParameterSpec `yaml:"parameters,omitempty" json:"parameters"`
	MaxRows        int             `yaml:"max_rows,omitempty" json:"max_rows"`
	TimeoutSeconds int             `yaml:"timeout_seconds,omitempty" json:"timeout_seconds"`
}

// ParameterSpec describes a query parameter (bound into SQL as :name) or a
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
