package services

import (
	"fmt"

	"YourQL/pkg/vizpages"
)

// VizPageQueryFile is one query file of a viz page (HDVB queries/<name>.sql).
type VizPageQueryFile struct {
	Name      string `json:"name"`
	SQL       string `json:"sql"`
	SortOrder int    `json:"sort_order"`
}

// ListVizPageQueries returns a viz page's queries as individual files, parsed
// from the canonical sql_text. This is the per-query view the editor shows; the
// exported HDVB bundle writes the same set as queries/<name>.sql, so what you
// see here is exactly what ships.
func ListVizPageQueries(vizPageID int64) ([]VizPageQueryFile, error) {
	vp, err := GetVizPage(vizPageID)
	if err != nil {
		return nil, err
	}
	var manifest *vizpages.Manifest
	if m, perr := vizpages.ParseManifest(vp.YAMLText); perr == nil {
		manifest = m
	}
	queries, err := vizpages.ParseSQL(vp.SQLText, manifest)
	if err != nil {
		return nil, fmt.Errorf("parse queries: %w", err)
	}
	out := make([]VizPageQueryFile, 0, len(queries))
	for i, q := range queries {
		out = append(out, VizPageQueryFile{Name: q.Name, SQL: q.SQL, SortOrder: i})
	}
	return out, nil
}
