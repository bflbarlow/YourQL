package services

import (
	"fmt"
	"sort"
	"strings"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// ConnectionEntry is one logical connection in the application's catalog
// (HDVB §8.9). It maps a bundle's `connection:` name to a real data source. It
// never carries a credential: credentials live with the data source record and
// are resolved only when a connection is opened.
type ConnectionEntry struct {
	Name           string `json:"name"`
	Driver         string `json:"driver"`
	Dialect        string `json:"dialect"`
	DataSourceID   int64  `json:"data_source_id"`
	ReadOnly       bool   `json:"read_only"`
	MaxRows        int    `json:"max_rows"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

// LoadConnectionCatalog builds the connection catalog from the configured,
// active data sources. The catalog is the application side of the
// bundle↔database binding: a bundle names a connection; this resolves it.
func LoadConnectionCatalog() (map[string]ConnectionEntry, error) {
	if models.DB == nil {
		return map[string]ConnectionEntry{}, nil
	}
	rows, err := models.DB.Query(`SELECT id, name, type, is_active FROM data_sources WHERE is_active = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	catalog := map[string]ConnectionEntry{}
	for rows.Next() {
		var (
			id     int64
			name   string
			typ    string
			active bool
		)
		if err := rows.Scan(&id, &name, &typ, &active); err != nil {
			return nil, err
		}
		key := connectionKey(name)
		if key == "" {
			continue
		}
		catalog[key] = ConnectionEntry{
			Name:           key,
			Driver:         strings.ToLower(strings.TrimSpace(typ)),
			Dialect:        vizpages.DialectForDataSource(typ),
			DataSourceID:   id,
			ReadOnly:       true,
			MaxRows:        vizpages.MaxQueryRows,
			TimeoutSeconds: vizpages.MaxTimeoutSeconds,
		}
	}
	return catalog, rows.Err()
}

// ResolveConnection returns the catalog entry for a logical name, or an error
// when the host has no such connection (`source_unavailable`, HDVB §8.9.3).
func ResolveConnection(name string) (ConnectionEntry, error) {
	catalog, err := LoadConnectionCatalog()
	if err != nil {
		return ConnectionEntry{}, err
	}
	key := connectionKey(name)
	if key == "" {
		key = vizpages.DefaultConnection
	}
	entry, ok := catalog[key]
	if !ok {
		return ConnectionEntry{}, fmt.Errorf("source_unavailable: connection %q is not configured", name)
	}
	return entry, nil
}

// connectionKey normalizes a data-source name to a logical connection name
// (letters, digits, underscore; no leading digit), so a bundle can name a data
// source like "Customer SQL" as `connection: customer_sql`.
func connectionKey(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var b strings.Builder
	prevUnderscore := false
	for i, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
			prevUnderscore = false
		case r >= '0' && r <= '9':
			if i == 0 || b.Len() == 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r)
			prevUnderscore = false
		default:
			if !prevUnderscore {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	return out
}

// ConnectionCatalogForDisplay returns the catalog for the discovery surface
// (§8.9.4): names and dialects only — never a host, database, user, or password.
func ConnectionCatalogForDisplay() ([]ConnectionEntry, error) {
	catalog, err := LoadConnectionCatalog()
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionEntry, 0, len(catalog))
	for _, e := range catalog {
		out = append(out, ConnectionEntry{Name: e.Name, Dialect: e.Dialect})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// vizPageConnectionResolver resolves a bundle's logical connection names to
// per-connection executors and placeholder styles (HDVB §8.9). The page's bound
// data source is the default connection; any other name resolves through the
// active data-source catalog, so one bundle may read from several databases.
type vizPageConnectionResolver struct {
	defaultConn *models.DataSource
	defaultName string
	byName      map[string]*models.DataSource
}

// newVizPageConnectionResolver builds a resolver whose default connection is
// defaultConn. Other connections are looked up by normalized name among the
// active data sources.
func newVizPageConnectionResolver(defaultConn *models.DataSource) (*vizPageConnectionResolver, error) {
	if defaultConn == nil {
		return nil, fmt.Errorf("no default data source")
	}
	r := &vizPageConnectionResolver{
		defaultConn: defaultConn,
		defaultName: connectionKey(defaultConn.Name),
		byName:      map[string]*models.DataSource{},
	}
	if r.defaultName != "" {
		r.byName[r.defaultName] = defaultConn
	}
	all, err := ListDataSourcesByWorkspace()
	if err != nil {
		return nil, err
	}
	for _, ds := range all {
		if ds == nil || !ds.IsActive {
			continue
		}
		k := connectionKey(ds.Name)
		if k == "" {
			continue
		}
		if _, ok := r.byName[k]; !ok {
			r.byName[k] = ds
		}
	}
	return r, nil
}

func (r *vizPageConnectionResolver) resolveDS(name string) (*models.DataSource, error) {
	if name == "" || name == vizpages.DefaultConnection || name == r.defaultName {
		return r.defaultConn, nil
	}
	if ds, ok := r.byName[name]; ok {
		return ds, nil
	}
	return nil, fmt.Errorf("source_unavailable: connection %q is not configured", name)
}

// Resolve implements vizpages.ConnectionResolver. It returns a fresh executor
// bound to the named connection's data source and the driver's placeholder
// style, so a query written for MySQL ("?") and one for Postgres ("$1") can run
// in the same bundle.
func (r *vizPageConnectionResolver) Resolve(name string) (vizpages.Executor, vizpages.PlaceholderStyle, error) {
	ds, err := r.resolveDS(name)
	if err != nil {
		return nil, vizpages.StyleQuestion, err
	}
	return &vizPageExecutor{conn: ds}, vizPagePlaceholderStyle(ds.Type), nil
}

// connectionPromptBlock tells the builder model which logical connections exist
// and how to route queries (HDVB §8.9), so it can name the right connection per
// query. defaultName is the page's default connection (its data source).
func connectionPromptBlock(defaultName, defaultDialect string) string {
	entries, _ := ConnectionCatalogForDisplay()
	var b strings.Builder
	fmt.Fprintf(&b, "\nHost connections: %s (dialect %s — the default for this page)", defaultName, defaultDialect)
	for _, e := range entries {
		if e.Name == defaultName {
			continue
		}
		fmt.Fprintf(&b, ", %s (dialect %s)", e.Name, e.Dialect)
	}
	fmt.Fprintf(&b, ".\nSet manifest `connection: %s` and `dialect: %s`. A query that must read a different database adds `connection: <name>` to its manifest entry; the host runs each query on its own connection and the page combines the result sets in JavaScript (never a cross-connection SQL join).\n", defaultName, defaultDialect)
	return b.String()
}
