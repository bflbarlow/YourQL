package vizpages

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PlaceholderStyle is the driver placeholder syntax a bound query targets.
type PlaceholderStyle int

const (
	// StyleQuestion uses "?" (MySQL, MariaDB, SQLite, Snowflake).
	StyleQuestion PlaceholderStyle = iota
	// StyleDollar uses "$1", "$2", … (PostgreSQL, Redshift).
	StyleDollar
	// StyleAt uses "@p1", "@p2", … (SQL Server, BigQuery native @pN).
	StyleAt
)

// Placeholder returns the driver placeholder for the 1-based positional index.
func Placeholder(style PlaceholderStyle, index int) string {
	switch style {
	case StyleDollar:
		return fmt.Sprintf("$%d", index)
	case StyleAt:
		return fmt.Sprintf("@p%d", index)
	default:
		return "?"
	}
}

// PlaceholderForStyle returns the recommended placeholder style for a data
// source type string (mysql, postgres, sqlite, …). Unknown types default to
// the positional-question style.
func PlaceholderForStyle(sourceType string) PlaceholderStyle {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "postgres", "postgresql", "redshift":
		return StyleDollar
	case "sqlserver", "mssql", "bigquery", "snowflake":
		return StyleAt
	default:
		return StyleQuestion
	}
}

// quoteChar returns the identifier quote character pairs for a driver style.
func quoteIdent(style PlaceholderStyle, v string) string {
	open, close := `"`, `"`
	switch style {
	case StyleQuestion:
		open, close = "`", "`"
	case StyleAt:
		open, close = "[", "]"
	}
	// Doubling the quote char is the standard escape for `"`/`` ` ``; `]` is
	// escaped by doubling it as well for the bracket style.
	esc := strings.ReplaceAll(v, close, close+close)
	if close == "]" {
		esc = strings.ReplaceAll(v, "]", "]]")
	}
	return open + esc + close
}

// ExtractPlaceholders returns the {{name}} / :name placeholders in sql, in
// first-appearance order, skipping SQL comments, string literals, PostgreSQL
// casts (::), and the := operator.
func ExtractPlaceholders(sql string) ([]string, error) {
	var names []string
	seen := map[string]bool{}
	record := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	i, n := 0, len(sql)
	for i < n {
		c := sql[i]
		switch {
		case c == '-' && i+1 < n && sql[i+1] == '-':
			for i < n && sql[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && sql[i+1] == '*':
			i += 2
			for i+1 < n && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			i += 2
		case c == '\'':
			i++
			for i < n {
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case c == '{' && i+1 < n && sql[i+1] == '{':
			name, next := scanBracePlaceholder(sql, i)
			record(name)
			i = next
		case c == ':':
			if i+1 < n && (sql[i+1] == ':' || sql[i+1] == '=') {
				i += 2
				continue
			}
			if i+1 < n && isIdentStart(sql[i+1]) {
				k := i + 1
				for k < n && isIdentChar(sql[k]) {
					k++
				}
				record(sql[i+1 : k])
				i = k
				continue
			}
			i++
		default:
			i++
		}
	}
	return names, nil
}

// scanBracePlaceholder reads a {{name}} token starting at index i (which is the
// first '{'). It returns the trimmed name (empty if the token is malformed) and
// the index to continue from.
func scanBracePlaceholder(sql string, i int) (string, int) {
	n := len(sql)
	k := i + 2
	for k+1 < n && !(sql[k] == '}' && sql[k+1] == '}') {
		k++
	}
	if k+1 >= n {
		return "", i + 1 // no closing }} — treat '{' as a literal
	}
	inner := strings.TrimSpace(sql[i+2 : k])
	if !IsValidQueryName(inner) {
		return "", k + 2
	}
	return inner, k + 2
}

// Bind rewrites {{name}} / :name placeholders in sql to the driver placeholder
// syntax and returns the ordered argument values. Values are validated against
// the declared parameter specs; defaults are applied for missing values;
// required parameters must be present.
//
// Value parameters are always bound (never interpolated). Structural parameters
// (identifier|column|table) are resolved against their declared allowlist and
// substituted as a quoted identifier. A list parameter expands to one
// placeholder per value; an empty list becomes a literal NULL that matches no
// rows.
func Bind(sql string, style PlaceholderStyle, declared []ParameterSpec, values map[string]string) (string, []any, error) {
	specs := map[string]ParameterSpec{}
	for _, p := range declared {
		specs[p.Name] = p
	}

	// Validate every declared parameter up front, including those with no
	// placeholder (a bad default should still be reported). Binding itself
	// happens per placeholder in emitParam.
	for _, p := range declared {
		raw, ok := values[p.Name]
		if (!ok || raw == "") && p.Default != "" {
			raw, ok = p.Default, true
		}
		if !ok || raw == "" {
			if p.Required {
				return "", nil, fmt.Errorf("missing required parameter %q", p.Name)
			}
			continue
		}
		if _, err := ValidateParamValue(p, raw); err != nil {
			return "", nil, err
		}
	}

	var out strings.Builder
	out.Grow(len(sql) + 16)
	var args []any
	pos := 0
	i, n := 0, len(sql)
	for i < n {
		c := sql[i]
		switch {
		case c == '-' && i+1 < n && sql[i+1] == '-':
			j := i
			for j < n && sql[j] != '\n' {
				j++
			}
			out.WriteString(sql[i:j])
			i = j
		case c == '/' && i+1 < n && sql[i+1] == '*':
			j := i + 2
			for j+1 < n && !(sql[j] == '*' && sql[j+1] == '/') {
				j++
			}
			j += 2
			if j > n {
				j = n
			}
			out.WriteString(sql[i:j])
			i = j
		case c == '\'':
			j := i + 1
			for j < n {
				if sql[j] == '\'' {
					if j+1 < n && sql[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			out.WriteString(sql[i:j])
			i = j
		case c == '{' && i+1 < n && sql[i+1] == '{':
			// Find the token verbatim so we can emit either a positional
			// placeholder or a quoted identifier.
			name, next := scanBraceName(sql, i)
			if name == "" {
				out.WriteByte(c)
				i++
				continue
			}
			spec, ok := specs[name]
			if !ok {
				return "", nil, fmt.Errorf("placeholder {{%s}} is not a declared parameter", name)
			}
			written, err := emitParam(&out, &args, &pos, style, spec, values[name], name)
			if err != nil {
				return "", nil, err
			}
			_ = written
			i = next
		case c == ':':
			if i+1 < n && (sql[i+1] == ':' || sql[i+1] == '=') {
				out.WriteString(sql[i : i+2])
				i += 2
				continue
			}
			if i+1 < n && isIdentStart(sql[i+1]) {
				k := i + 1
				for k < n && isIdentChar(sql[k]) {
					k++
				}
				name := sql[i+1 : k]
				spec, ok := specs[name]
				if !ok {
					return "", nil, fmt.Errorf("placeholder :%s is not a declared parameter", name)
				}
				if _, err := emitParam(&out, &args, &pos, style, spec, values[name], name); err != nil {
					return "", nil, err
				}
				i = k
				continue
			}
			out.WriteByte(c)
			i++
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String(), args, nil
}

// scanBraceName reads a {{name}} token, returning the trimmed name and the
// index after the closing braces. A malformed token returns an empty name.
func scanBraceName(sql string, i int) (string, int) {
	n := len(sql)
	k := i + 2
	for k+1 < n && !(sql[k] == '}' && sql[k+1] == '}') {
		k++
	}
	if k+1 >= n {
		return "", i
	}
	inner := strings.TrimSpace(sql[i+2 : k])
	if !IsValidQueryName(inner) {
		return "", k + 2
	}
	return inner, k + 2
}

// emitParam writes the SQL fragment for one parameter occurrence. Structural
// (identifier) parameters are quoted; list parameters expand to one placeholder
// per value (empty → NULL); value parameters are bound positionally.
func emitParam(out *strings.Builder, args *[]any, pos *int, style PlaceholderStyle, spec ParameterSpec, raw, name string) (bool, error) {
	switch spec.Type {
	case "identifier", "column", "table":
		if len(spec.Options) == 0 || !contains(spec.Options, raw) {
			return false, fmt.Errorf("parameter %q must be one of the declared allowlist values", name)
		}
		out.WriteString(quoteIdent(style, raw))
		return true, nil
	case "list":
		vals := splitList(raw)
		if raw == "" || len(vals) == 0 {
			out.WriteString("NULL")
			return true, nil
		}
		for idx, v := range vals {
			if idx > 0 {
				out.WriteString(", ")
			}
			*pos++
			out.WriteString(Placeholder(style, *pos))
			v2, err := ValidateParamValue(listElemSpec(spec), v)
			if err != nil {
				return false, err
			}
			*args = append(*args, v2)
		}
		return true, nil
	default:
		ok := raw != ""
		var v any
		if !ok && spec.Default != "" {
			raw, ok = spec.Default, true
		}
		if !ok {
			if spec.Required {
				return false, fmt.Errorf("missing required parameter %q", name)
			}
			v = nil
		} else {
			converted, err := ValidateParamValue(spec, raw)
			if err != nil {
				return false, err
			}
			v = converted
		}
		*pos++
		out.WriteString(Placeholder(style, *pos))
		*args = append(*args, v)
		return true, nil
	}
}

// listElemSpec returns a scalar spec for the elements of a list parameter.
func listElemSpec(spec ParameterSpec) ParameterSpec {
	if spec.ElemType == "" {
		s := spec
		s.Type = "string"
		return s
	}
	s := spec
	s.Type = spec.ElemType
	return s
}

// splitList splits a comma-separated list value, honoring a backslash escape
// for a literal comma (\,).
func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) && raw[i+1] == ',' {
			cur.WriteByte(',')
			i++
			continue
		}
		if c == ',' {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	out = append(out, strings.TrimSpace(cur.String()))
	// Drop a single empty element produced by an all-whitespace value.
	if len(out) == 1 && out[0] == "" {
		return nil
	}
	return out
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
var datetimeRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?$`)
var timeRe = regexp.MustCompile(`^\d{2}:\d{2}(:\d{2}(\.\d+)?)?$`)

// ValidateParamValue converts a raw string parameter value to the Go value
// passed to the driver, enforcing the declared type.
func ValidateParamValue(p ParameterSpec, raw string) (any, error) {
	switch p.Type {
	case "integer":
		v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parameter %q must be an integer", p.Name)
		}
		return v, nil
	case "number":
		f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("parameter %q must be a number", p.Name)
		}
		return f, nil
	case "boolean":
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("parameter %q must be true or false", p.Name)
		}
		return b, nil
	case "date":
		if !dateRe.MatchString(strings.TrimSpace(raw)) {
			return nil, fmt.Errorf("parameter %q must be an ISO date (YYYY-MM-DD)", p.Name)
		}
		return strings.TrimSpace(raw), nil
	case "datetime":
		if !datetimeRe.MatchString(strings.TrimSpace(raw)) {
			return nil, fmt.Errorf("parameter %q must be an ISO-8601 date-time", p.Name)
		}
		return strings.TrimSpace(raw), nil
	case "time":
		if !timeRe.MatchString(strings.TrimSpace(raw)) {
			return nil, fmt.Errorf("parameter %q must be a time (HH:MM[:SS])", p.Name)
		}
		return strings.TrimSpace(raw), nil
	case "date_range", "datetime_range":
		return raw, nil
	case "enum":
		if len(p.Options) > 0 && !contains(p.Options, raw) {
			return nil, fmt.Errorf("parameter %q must be one of the configured options", p.Name)
		}
		return raw, nil
	case "identifier", "column", "table":
		if len(p.Options) == 0 || !contains(p.Options, raw) {
			return nil, fmt.Errorf("parameter %q must be one of the declared allowlist values", p.Name)
		}
		return raw, nil
	case "list":
		return raw, nil
	default: // string
		return raw, nil
	}
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
