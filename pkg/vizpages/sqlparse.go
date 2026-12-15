package vizpages

import (
	"fmt"
	"regexp"
	"strings"
)

// queryMarkerRe matches a "-- yourql:query <name>" marker line.
var queryMarkerRe = regexp.MustCompile(`^\s*--\s*yourql:query\s+([A-Za-z_][A-Za-z0-9_]*)\s*$`)

// queryNameRe validates a query name.
var queryNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// IsValidQueryName reports whether name is a valid query/parameter identifier.
func IsValidQueryName(name string) bool {
	return queryNameRe.MatchString(name)
}

// ParseSQL splits the SQL artifact into named queries using the
// "-- yourql:query <name>" markers. A single query with no markers is named
// "main". Per-query max_rows/timeout_seconds come from the matching manifest
// query declaration (when present).
func ParseSQL(sqlText string, m *Manifest) ([]Query, error) {
	lines := strings.Split(sqlText, "\n")

	type raw struct {
		name string
		body []string
	}
	var raws []raw
	sawMarker := false
	current := raw{name: "main"}
	var preamble []string

	for _, line := range lines {
		if match := queryMarkerRe.FindStringSubmatch(line); match != nil {
			sawMarker = true
			if len(current.body) > 0 || current.name != "main" {
				raws = append(raws, current)
			}
			current = raw{name: match[1]}
			continue
		}
		if sawMarker {
			current.body = append(current.body, line)
		} else {
			preamble = append(preamble, line)
		}
	}

	if sawMarker {
		// Anything before the first marker must be whitespace or comments.
		if !onlyWhitespaceOrComments(strings.Join(preamble, "\n")) {
			return nil, fmt.Errorf("unexpected content before the first -- yourql:query marker")
		}
		raws = append(raws, current)
	} else {
		raws = []raw{{name: "main", body: lines}}
	}

	var queries []Query
	seen := map[string]bool{}
	for _, r := range raws {
		body := strings.TrimSpace(strings.Join(r.body, "\n"))
		body = strings.TrimRight(body, "; \t\r\n")
		if body == "" {
			return nil, fmt.Errorf("query %q is empty", r.name)
		}
		if !IsValidQueryName(r.name) {
			return nil, fmt.Errorf("invalid query name %q", r.name)
		}
		if seen[r.name] {
			return nil, fmt.Errorf("duplicate query name %q", r.name)
		}
		seen[r.name] = true

		q := Query{Name: r.name, SQL: body, MaxRows: DefaultMaxRows, TimeoutSeconds: DefaultTimeout}
		if m != nil {
			for i := range m.Queries {
				if m.Queries[i].Name == r.name {
					q.MaxRows = m.Queries[i].MaxRows
					q.TimeoutSeconds = m.Queries[i].TimeoutSeconds
					break
				}
			}
		}
		queries = append(queries, q)
	}

	return queries, nil
}

// MarshalSQL renders a query list back to the canonical marker form. It is the
// inverse of ParseSQL and keeps the derived sql_text cache identical to the
// per-query files a bundle exports (queries/<name>.sql). Order is preserved.
func MarshalSQL(queries []Query) string {
	var sb strings.Builder
	for i, q := range queries {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("-- yourql:query ")
		sb.WriteString(q.Name)
		sb.WriteByte('\n')
		sb.WriteString(strings.TrimRight(q.SQL, "; \t\r\n"))
		sb.WriteByte('\n')
	}
	return sb.String()
}

// onlyWhitespaceOrComments reports whether s contains nothing but whitespace,
// line comments, and block comments.
func onlyWhitespaceOrComments(s string) bool {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if s == "" {
			return true
		}
		if strings.HasPrefix(s, "--") {
			if idx := strings.IndexByte(s, '\n'); idx >= 0 {
				s = s[idx+1:]
				continue
			}
			return true
		}
		if strings.HasPrefix(s, "/*") {
			idx := strings.Index(s, "*/")
			if idx < 0 {
				return true
			}
			s = s[idx+2:]
			continue
		}
		return false
	}
}
