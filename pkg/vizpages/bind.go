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
	// StyleAt uses "@p1", "@p2", … (SQL Server; also BigQuery native @pN).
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

// ExtractPlaceholders returns the :name placeholders in sql, in first-appearance
// order, skipping SQL comments, string literals, and PostgreSQL casts (::).
func ExtractPlaceholders(sql string) ([]string, error) {
	var names []string
	seen := map[string]bool{}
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
				name := sql[i+1 : k]
				if !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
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

// Bind rewrites :name placeholders in sql to the driver placeholder syntax and
// returns the ordered argument values. Values are validated against the
// declared parameter specs; defaults are applied for missing values; required
// parameters must be present. Placeholders never become part of the SQL text.
func Bind(sql string, style PlaceholderStyle, declared []ParameterSpec, values map[string]string) (string, []any, error) {
	specs := map[string]ParameterSpec{}
	for _, p := range declared {
		specs[p.Name] = p
	}

	// Resolve effective values for the declared parameters.
	effective := map[string]any{}
	for _, p := range declared {
		raw, ok := values[p.Name]
		if (!ok || raw == "") && p.Default != "" {
			raw, ok = p.Default, true
		}
		if !ok || raw == "" {
			if p.Required {
				return "", nil, fmt.Errorf("missing required parameter %q", p.Name)
			}
			effective[p.Name] = nil
			continue
		}
		v, err := ValidateParamValue(p, raw)
		if err != nil {
			return "", nil, err
		}
		effective[p.Name] = v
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
				_ = spec
				pos++
				out.WriteString(Placeholder(style, pos))
				args = append(args, effective[name])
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

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// ValidateParamValue converts a raw string parameter value to the Go value
// passed to the driver, enforcing the declared type.
func ValidateParamValue(p ParameterSpec, raw string) (any, error) {
	switch p.Type {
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
		if !dateRe.MatchString(raw) {
			return nil, fmt.Errorf("parameter %q must be an ISO date (YYYY-MM-DD)", p.Name)
		}
		return raw, nil
	case "date_range":
		return raw, nil
	case "enum":
		if len(p.Options) > 0 && !contains(p.Options, raw) {
			return nil, fmt.Errorf("parameter %q must be one of the configured options", p.Name)
		}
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
