package vizpages

import (
	"encoding/base64"
	"time"

	"YourQL/pkg/engine"
)

// Payload is the JSON data contract delivered to the sandboxed frame and
// exposed as window.YourQLVizPage. It is JSON only — no functions, no HTML,
// no code cross the boundary.
type Payload struct {
	Schema  string `json:"schema"`
	Version int    `json:"version"`
	// Bundle and Name are the HDVB/1 fields (§7): the bundle id and its display
	// name. For YourQL both are the viz page name.
	Bundle string `json:"bundle"`
	Name   string `json:"name"`
	// Hash is the HDVB/1 bundle hash (§3.5) the data was produced from.
	Hash       string                     `json:"hash"`
	Page       PageInfo                   `json:"page"`
	BundleHash string                     `json:"bundle_hash"`
	Params     map[string]string          `json:"params"`
	Filters    map[string]string          `json:"filters"`
	Theme      string                     `json:"theme"`
	Run        RunInfo                    `json:"run"`
	Queries    map[string]QueryResultData `json:"queries"`
}

// PageInfo identifies the viz page in the payload.
type PageInfo struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// RunInfo summarizes the run in the payload.
type RunInfo struct {
	ID         int64  `json:"id"`
	StartedAt  string `json:"started_at"`
	DurationMS int    `json:"duration_ms"`
	RowCount   int    `json:"row_count"`
}

// QueryResultData is one named query's result set.
type QueryResultData struct {
	Columns   []string       `json:"columns"`
	Rows      [][]any        `json:"rows"`
	Index     map[string]int `json:"index"`
	RowCount  int            `json:"row_count"`
	Truncated bool           `json:"truncated"`
	// Error is the per-query error (HDVB §7, Appendix B: `error` is a string or
	// null). A failed query still appears in `queries`, with an empty result
	// set and this set, so a partial run is representable and a page can render
	// the queries that did succeed. Omitted when empty.
	Error string `json:"error,omitempty"`
}

// BuildPayload constructs the data payload from executed query results.
// params are the query parameters bound into SQL; filters are the report
// filter values delivered to the HTML for client-side filtering. results maps
// query name → QueryResult; truncated marks queries that hit the row cap;
// errors maps query name → error message for queries that failed (these get a
// payload entry with an empty result set and `error` set, HDVB §7).
func BuildPayload(page PageInfo, bundleHash, hdvbHash string, params, filters map[string]string, theme string, run RunInfo, results map[string]*engine.QueryResult, truncated map[string]bool, errors map[string]string) *Payload {
	queries := make(map[string]QueryResultData, len(results)+len(errors))
	total := 0
	for name, r := range results {
		if r == nil {
			queries[name] = QueryResultData{Columns: []string{}, Rows: [][]any{}, Index: map[string]int{}, RowCount: 0}
			continue
		}
		idx := make(map[string]int, len(r.Columns))
		for i, c := range r.Columns {
			idx[c] = i
		}
		rows := make([][]any, 0, len(r.Rows))
		for _, row := range r.Rows {
			out := make([]any, len(row))
			for i, v := range row {
				out[i] = coerceValue(v)
			}
			rows = append(rows, out)
		}
		queries[name] = QueryResultData{
			Columns:   r.Columns,
			Rows:      rows,
			Index:     idx,
			RowCount:  r.RowCount,
			Truncated: truncated[name],
		}
		total += r.RowCount
	}
	// A failed query (no result) still gets an entry, so the page can show what
	// failed alongside the queries that succeeded.
	for name, msg := range errors {
		if _, ok := queries[name]; ok {
			continue
		}
		queries[name] = QueryResultData{Columns: []string{}, Rows: [][]any{}, Index: map[string]int{}, RowCount: 0, Error: msg}
	}
	if run.RowCount == 0 {
		run.RowCount = total
	}
	if params == nil {
		params = map[string]string{}
	}
	if filters == nil {
		filters = map[string]string{}
	}
	return &Payload{
		Schema:     "hdvb-payload/1",
		Version:    1,
		Bundle:     page.Name,
		Name:       page.Name,
		Hash:       hdvbHash,
		Page:       page,
		BundleHash: bundleHash,
		Params:     params,
		Filters:    filters,
		Theme:      theme,
		Run:        run,
		Queries:    queries,
	}
}

// coerceValue converts a database value to a JSON scalar. Dates become
// ISO-8601 strings; byte blobs become base64 strings.
func coerceValue(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case time.Time:
		return t.Format(time.RFC3339)
	case []byte:
		return base64.StdEncoding.EncodeToString(t)
	case string, bool, float64, float32,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64:
		return v
	default:
		return v
	}
}
