package vizpages

import (
	"fmt"
	"regexp"
	"strings"

	"YourQL/pkg/engine"
)

// ValidationError is a single structured validation failure, attributed to an
// artifact and (where possible) a field, so the builder can return a targeted
// repair prompt to the model.
type ValidationError struct {
	Artifact string `json:"artifact"` // yaml | sql | html | bundle
	Field    string `json:"field,omitempty"`
	Message  string `json:"message"`
}

func (e ValidationError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("%s: %s: %s", e.Artifact, e.Field, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Artifact, e.Message)
}

// ValidationErrors is a list of validation failures.
type ValidationErrors []ValidationError

func (es ValidationErrors) Error() string {
	if len(es) == 0 {
		return ""
	}
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Error()
	}
	return strings.Join(parts, "; ")
}

// HasErrors reports whether any validation failures are present.
func (es ValidationErrors) HasErrors() bool { return len(es) > 0 }

// ValidateOptions carries the external context the pure validator needs but
// cannot derive on its own.
type ValidateOptions struct {
	// AllowedLibraries is the set of registry ids the manifest may reference.
	// A nil map disables the library allowlist check (used by tests).
	AllowedLibraries map[string]bool
	// DataSourceActive, when non-nil, is consulted to confirm the manifest's
	// data_source_id exists and is active.
	DataSourceActive func(id int64) (exists bool, active bool)
	// ConnectionExists, when non-nil, reports whether a logical connection name
	// resolves in the host's catalog (§8.9). A nil map disables the check.
	ConnectionExists func(name string) bool
}

var paramTypes = map[string]bool{
	"string": true, "integer": true, "number": true, "boolean": true,
	"date": true, "datetime": true, "time": true,
	"date_range": true, "datetime_range": true,
	"enum": true, "list": true,
	"identifier": true, "column": true, "table": true,
}

// dialectRe matches a plausible dialect token (ansi, postgres, mysql, …).
var dialectRe = regexp.MustCompile(`^[a-z0-9_]+$`)

// driverRe matches a lower-case engine token (postgres, mysql, sqlite, …).
var driverRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// paramControls are the UI widgets a parameter or filter may request. When
// empty the control is inferred from the value type.
var paramControls = map[string]bool{
	"select": true, "radio": true, "text": true, "number": true,
	"date": true, "checkbox": true, "daterange": true,
}

var renderThemes = map[string]bool{"auto": true, "light": true, "dark": true}
var renderEntries = map[string]bool{"chart": true, "page": true, "viz page": true}
var refreshModes = map[string]bool{"manual": true, "on_open": true, "interval": true}
var publishModes = map[string]bool{"snapshot": true, "live": true}
var visibilities = map[string]bool{"private": true, "unlisted": true, "public": true}

var externalAssetRe = regexp.MustCompile(`(?i)(?:src|href)\s*=\s*["'](\s*(?:https?:)?//[^"']*)["']`)

// Validate checks a parsed bundle against the manifest schema and the
// cross-artifact rules. It returns all failures, not just the first.
func Validate(b *Bundle, opts ValidateOptions) ValidationErrors {
	var errs ValidationErrors
	add := func(artifact, field, msg string) {
		errs = append(errs, ValidationError{Artifact: artifact, Field: field, Message: msg})
	}

	if b.Manifest == nil {
		add("yaml", "", "manifest is missing")
		return errs
	}
	m := b.Manifest

	// ---- YAML manifest shape ----
	if m.Version != ManifestVersion {
		add("yaml", "version", fmt.Sprintf("must be %d", ManifestVersion))
	}
	if strings.TrimSpace(m.Name) == "" {
		add("yaml", "name", "is required")
	} else if len(m.Name) > MaxNameLength {
		add("yaml", "name", fmt.Sprintf("must be at most %d characters", MaxNameLength))
	}
	if len(m.Description) > MaxDescriptionLength {
		add("yaml", "description", fmt.Sprintf("must be at most %d characters", MaxDescriptionLength))
	}
	// HDVB fields: connection, dialect, entry, extensions.
	if m.Connection != "" && !IsValidQueryName(m.Connection) {
		add("yaml", "connection", "must be a valid logical connection name (letters, digits, underscore; not starting with a digit)")
	}
	if m.Dialect != "" && !dialectRe.MatchString(m.Dialect) {
		add("yaml", "dialect", "must be a dialect token such as ansi, postgres, mysql, or sqlite")
	}
	if m.Entry != "" && (strings.HasPrefix(m.Entry, "/") || strings.Contains(m.Entry, "..")) {
		add("yaml", "entry", "must be a relative path inside the bundle")
	}
	// Only an explicitly declared connection is checked; an absent one falls
	// back to the host default (`main`) and is resolved at run time.
	if opts.ConnectionExists != nil && m.Connection != "" && !opts.ConnectionExists(m.Connection) {
		add("yaml", "connection", fmt.Sprintf("connection %q is not configured on this host", m.Connection))
	}
	for i, q := range m.Queries {
		if q.Connection != "" && opts.ConnectionExists != nil && !opts.ConnectionExists(q.Connection) {
			add("yaml", fmt.Sprintf("queries[%d].connection", i), fmt.Sprintf("connection %q is not configured on this host", q.Connection))
		}
	}
	for key := range m.Extensions {
		if !strings.HasPrefix(key, "x-") {
			add("yaml", fmt.Sprintf("extensions.%s", key), "extension keys must start with x-")
		}
	}
	if len(m.Tags) > MaxTags {
		add("yaml", "tags", fmt.Sprintf("must have at most %d items", MaxTags))
	}
	for i, t := range m.Tags {
		if len(t) > MaxTagLength {
			add("yaml", fmt.Sprintf("tags[%d]", i), fmt.Sprintf("must be at most %d characters", MaxTagLength))
		}
	}
	// data_source_id is optional: the engine binds it from the viz page row and
	// the builder injects it. Validate only when the manifest supplies one.
	if m.DataSourceID > 0 && opts.DataSourceActive != nil {
		exists, active := opts.DataSourceActive(m.DataSourceID)
		if !exists {
			add("yaml", "data_source_id", fmt.Sprintf("data source %d not found", m.DataSourceID))
		} else if !active {
			add("yaml", "data_source_id", fmt.Sprintf("data source %d is not active", m.DataSourceID))
		}
	}
	if len(m.Queries) == 0 {
		add("yaml", "queries", "must declare at least one query")
	}

	// Render / refresh / publish bounds.
	if m.Render.Height < MinRenderHeight || m.Render.Height > MaxRenderHeight {
		add("yaml", "render.height", fmt.Sprintf("must be between %d and %d", MinRenderHeight, MaxRenderHeight))
	}
	if !renderThemes[m.Render.Theme] {
		add("yaml", "render.theme", "must be auto, light, or dark")
	}
	if !renderEntries[m.Render.Entry] {
		add("yaml", "render.entry", "must be chart or page")
	}
	if !refreshModes[m.Refresh.Mode] {
		add("yaml", "refresh.mode", "must be manual, on_open, or interval")
	}
	if m.Refresh.Mode == "interval" {
		if m.Refresh.IntervalSeconds < 60 || m.Refresh.IntervalSeconds > MaxIntervalSeconds {
			add("yaml", "refresh.interval_seconds", fmt.Sprintf("must be between 60 and %d for interval mode", MaxIntervalSeconds))
		}
	} else if m.Refresh.IntervalSeconds != 0 {
		add("yaml", "refresh.interval_seconds", "must be 0 unless refresh.mode is interval")
	}
	if m.Publish.Mode != "" && !publishModes[m.Publish.Mode] {
		add("yaml", "publish.mode", "must be snapshot or live")
	}
	if m.Publish.Visibility != "" && !visibilities[m.Publish.Visibility] {
		add("yaml", "publish.visibility", "must be private, unlisted, or public")
	}
	if m.Publish.Slug != "" && !regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(m.Publish.Slug) {
		add("yaml", "publish.slug", "must contain only lowercase letters, digits, and hyphens")
	}

	// Library allowlist.
	libSeen := map[string]bool{}
	for i, lib := range m.Libraries {
		if strings.TrimSpace(lib.ID) == "" {
			add("yaml", fmt.Sprintf("libraries[%d].id", i), "is required")
			continue
		}
		if strings.TrimSpace(lib.Version) == "" {
			add("yaml", fmt.Sprintf("libraries[%d].version", i), "is required")
		}
		if libSeen[lib.ID] {
			add("yaml", fmt.Sprintf("libraries[%d].id", i), fmt.Sprintf("duplicate library id %q", lib.ID))
		}
		libSeen[lib.ID] = true
		if opts.AllowedLibraries != nil && !opts.AllowedLibraries[lib.ID] {
			add("yaml", fmt.Sprintf("libraries[%d].id", i), fmt.Sprintf("unknown library id %q", lib.ID))
		}
	}

	// Sanitized datasource descriptors (§4.7). They must never carry a secret
	// value, and each declared name must be referenced by a connection.
	referencedConns := map[string]bool{}
	for _, n := range ReferencedConnectionNames(m) {
		referencedConns[n] = true
	}
	dsSeen := map[string]bool{}
	for i, d := range m.Datasources {
		field := fmt.Sprintf("datasources[%d]", i)
		if !IsValidQueryName(d.Name) {
			add("yaml", field+".name", "must be a valid logical connection name")
		} else {
			if dsSeen[d.Name] {
				add("yaml", field+".name", fmt.Sprintf("duplicate datasource %q", d.Name))
			}
			if !referencedConns[d.Name] {
				add("yaml", field+".name", fmt.Sprintf("datasource %q is not referenced by any connection", d.Name))
			}
		}
		dsSeen[d.Name] = true
		if strings.TrimSpace(d.Driver) == "" {
			add("yaml", field+".driver", "is required")
		} else if !driverRe.MatchString(d.Driver) {
			add("yaml", field+".driver", "must be a lower-case engine token such as postgres or mysql")
		}
		if d.Dialect != "" && !dialectRe.MatchString(d.Dialect) {
			add("yaml", field+".dialect", "must be a dialect token")
		}
		if d.Port < 0 || d.Port > 65535 {
			add("yaml", field+".port", "must be between 0 and 65535")
		}
		for k := range d.Options {
			if IsSecretOptionKey(k) {
				add("yaml", field+".options."+k, "must not name a secret; secrets are collected via prompts and never stored")
			}
		}
		promptSeen := map[string]bool{}
		for j, p := range d.Prompts {
			pf := fmt.Sprintf("%s.prompts[%d]", field, j)
			if !IsValidQueryName(p.Name) {
				add("yaml", pf+".name", "must be a valid field name")
			}
			if promptSeen[p.Name] {
				add("yaml", pf+".name", fmt.Sprintf("duplicate prompt %q", p.Name))
			}
			promptSeen[p.Name] = true
			if p.Type != "string" && p.Type != "secret" {
				add("yaml", pf+".type", "must be string or secret")
			}
			if p.Type == "secret" && p.Default != "" {
				add("yaml", pf+".default", "a secret prompt must not carry a default value")
			}
		}
	}

	// Declared parameters (page-level).
	pageParams := map[string]bool{}
	for i, p := range m.Parameters {
		validateParam(&errs, "yaml", fmt.Sprintf("parameters[%d]", i), p)
		if p.Name != "" {
			if pageParams[p.Name] {
				add("yaml", fmt.Sprintf("parameters[%d].name", i), fmt.Sprintf("duplicate parameter %q", p.Name))
			}
			pageParams[p.Name] = true
		}
	}

	// Report filters (client-side; delivered to the HTML, never bound into SQL).
	filterNames := map[string]bool{}
	for i, f := range m.Filters {
		validateParam(&errs, "yaml", fmt.Sprintf("filters[%d]", i), f)
		if f.Name == "" {
			continue
		}
		if filterNames[f.Name] {
			add("yaml", fmt.Sprintf("filters[%d].name", i), fmt.Sprintf("duplicate filter %q", f.Name))
		}
		if pageParams[f.Name] {
			add("yaml", fmt.Sprintf("filters[%d].name", i), fmt.Sprintf("%q is already a query parameter; a name cannot be both a parameter and a filter", f.Name))
		}
		filterNames[f.Name] = true
	}

	// ---- SQL artifact ----
	if len(b.Queries) == 0 {
		add("sql", "", "no queries found")
	}
	declaredQueries := map[string]bool{}
	for i, q := range m.Queries {
		if !IsValidQueryName(q.Name) {
			add("yaml", fmt.Sprintf("queries[%d].name", i), "must be a valid identifier")
			continue
		}
		declaredQueries[q.Name] = true
		if q.MaxRows < 1 || q.MaxRows > MaxQueryRows {
			add("yaml", fmt.Sprintf("queries[%d].max_rows", i), fmt.Sprintf("must be between 1 and %d", MaxQueryRows))
		}
		if q.TimeoutSeconds < 1 || q.TimeoutSeconds > MaxTimeoutSeconds {
			add("yaml", fmt.Sprintf("queries[%d].timeout_seconds", i), fmt.Sprintf("must be between 1 and %d", MaxTimeoutSeconds))
		}
		if q.Connection != "" && !IsValidQueryName(q.Connection) {
			add("yaml", fmt.Sprintf("queries[%d].connection", i), "must be a valid logical connection name")
		}
		if q.Dialect != "" && !dialectRe.MatchString(q.Dialect) {
			add("yaml", fmt.Sprintf("queries[%d].dialect", i), "must be a dialect token")
		}
	}
	parsedNames := map[string]bool{}
	for _, q := range b.Queries {
		parsedNames[q.Name] = true
		if !declaredQueries[q.Name] {
			add("sql", fmt.Sprintf("query %q", q.Name), "is not declared in the manifest queries list")
		}
		if err := engine.ValidateReadOnlySQL(q.SQL); err != nil {
			add("sql", fmt.Sprintf("query %q", q.Name), err.Error())
		}
		// Placeholders must match the query's declared parameters.
		placeholders, err := ExtractPlaceholders(q.SQL)
		if err != nil {
			add("sql", fmt.Sprintf("query %q", q.Name), err.Error())
			continue
		}
		declared := map[string]bool{}
		queryOwn := map[string]bool{}
		for j, p := range queryDeclaredParams(m, q.Name) {
			validateParam(&errs, "yaml", fmt.Sprintf("queries[%s].parameters[%d]", q.Name, j), p)
			declared[p.Name] = true
			queryOwn[p.Name] = true
		}
		// Page-level parameters are usable by every query.
		for name := range pageParams {
			declared[name] = true
		}
		for _, ph := range placeholders {
			if !declared[ph] {
				add("sql", fmt.Sprintf("query %q", q.Name), fmt.Sprintf("placeholder {{%s}} / :%s is not declared in the page or query parameters", ph, ph))
			}
		}
		// Only a query's own declared parameters must actually be used by it;
		// page-level parameters may legitimately be used by only some queries.
		for name := range queryOwn {
			if !contains(placeholders, name) {
				add("yaml", fmt.Sprintf("queries[%s].parameters", q.Name), fmt.Sprintf("declared parameter %q has no {{%s}} placeholder", name, name))
			}
		}
	}
	for name := range declaredQueries {
		if !parsedNames[name] {
			add("yaml", fmt.Sprintf("queries %q", name), "is declared but has no -- yourql:query marker in the SQL artifact")
		}
	}

	// ---- HTML artifact ----
	validateHTML(&errs, b.HTMLText)

	return errs
}

func queryDeclaredParams(m *Manifest, name string) []ParameterSpec {
	for i := range m.Queries {
		if m.Queries[i].Name == name {
			return m.Queries[i].Parameters
		}
	}
	return nil
}

// EffectiveQueryParams returns every parameter spec a query may bind: the
// manifest's page-level parameters plus the query's own parameters. A
// query-level parameter of the same name overrides the page-level one.
func EffectiveQueryParams(m *Manifest, name string) []ParameterSpec {
	byName := map[string]int{}
	var out []ParameterSpec
	add := func(p ParameterSpec) {
		if i, ok := byName[p.Name]; ok {
			out[i] = p
			return
		}
		byName[p.Name] = len(out)
		out = append(out, p)
	}
	for _, p := range m.Parameters {
		add(p)
	}
	for _, p := range queryDeclaredParams(m, name) {
		add(p)
	}
	return out
}

func validateParam(errs *ValidationErrors, artifact, field string, p ParameterSpec) {
	if !IsValidQueryName(p.Name) {
		*errs = append(*errs, ValidationError{artifact, field + ".name", "must be a valid identifier"})
	}
	if !paramTypes[p.Type] {
		*errs = append(*errs, ValidationError{artifact, field + ".type", fmt.Sprintf("unknown parameter type %q", p.Type)})
	}
	// Structural parameters (identifier|column|table) are substituted, not
	// bound, so an explicit allowlist is mandatory (security boundary, §5.4).
	if (p.Type == "identifier" || p.Type == "column" || p.Type == "table") && len(p.Options) == 0 {
		*errs = append(*errs, ValidationError{artifact, field + ".options", p.Type + " parameters must declare an allowlist of options"})
	}
	if p.ElemType != "" && !paramTypes[p.ElemType] {
		*errs = append(*errs, ValidationError{artifact, field + ".elem_type", fmt.Sprintf("unknown element type %q", p.ElemType)})
	}
	if p.Control != "" && !paramControls[p.Control] {
		*errs = append(*errs, ValidationError{artifact, field + ".control", fmt.Sprintf("unknown control %q", p.Control)})
	}
	if p.Type == "enum" && len(p.Options) == 0 {
		*errs = append(*errs, ValidationError{artifact, field + ".options", "enum parameters must declare options"})
	}
	if (p.Control == "select" || p.Control == "radio") && len(p.Options) == 0 {
		*errs = append(*errs, ValidationError{artifact, field + ".options", "select and radio controls must declare options"})
	}
}

// FilterNames returns the set of report filter names declared by the manifest.
func FilterNames(m *Manifest) map[string]bool {
	out := map[string]bool{}
	if m == nil {
		return out
	}
	for _, f := range m.Filters {
		if f.Name != "" {
			out[f.Name] = true
		}
	}
	return out
}

// SplitValues separates a merged value map into query-parameter values and
// report-filter values, using the manifest's filter declarations. Names not
// declared as filters are treated as query parameters.
func SplitValues(m *Manifest, values map[string]string) (params, filters map[string]string) {
	params = map[string]string{}
	filters = map[string]string{}
	fnames := FilterNames(m)
	for k, v := range values {
		if fnames[k] {
			filters[k] = v
		} else {
			params[k] = v
		}
	}
	return params, filters
}

func validateHTML(errs *ValidationErrors, htmlText string) {
	if strings.TrimSpace(htmlText) == "" {
		*errs = append(*errs, ValidationError{"html", "", "is required"})
		return
	}
	if len(htmlText) > MaxHTMLBytes {
		*errs = append(*errs, ValidationError{"html", "", fmt.Sprintf("exceeds the maximum size of %d bytes", MaxHTMLBytes)})
	}
	lower := strings.ToLower(htmlText)
	if !strings.Contains(lower, "<html") {
		*errs = append(*errs, ValidationError{"html", "", "must be a complete document containing an <html> element"})
	}
	if !strings.Contains(lower, "<script") {
		*errs = append(*errs, ValidationError{"html", "", "must contain at least one <script> block"})
	}
	if match := externalAssetRe.FindStringSubmatch(htmlText); match != nil {
		*errs = append(*errs, ValidationError{"html", "", fmt.Sprintf("must not reference external URLs directly (%s); declare libraries in the YAML manifest instead", strings.TrimSpace(match[1]))})
	}
	if err := ValidateHTMLScripts(htmlText); err != nil {
		*errs = append(*errs, ValidationError{"html", "", err.Error()})
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
