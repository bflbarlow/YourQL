package services

import (
	"strings"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// driverForDataSource maps a YourQL data-source type to an HDVB driver token
// (the engine family; §8.9.2). It mirrors DialectForDataSource.
func driverForDataSource(sourceType string) string {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "postgres", "postgresql", "redshift":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite", "sqlite3":
		return "sqlite"
	case "sqlserver", "mssql":
		return "sqlserver"
	case "bigquery":
		return "bigquery"
	case "snowflake":
		return "snowflake"
	case "duckdb":
		return "duckdb"
	case "databricks":
		return "databricks"
	case "csv":
		return "csv"
	case "xlsx", "excel":
		return "xlsx"
	default:
		if t := strings.ToLower(strings.TrimSpace(sourceType)); t != "" {
			return t
		}
		return "unknown"
	}
}

// isFileDataSource reports whether a data source is file-based (no host/port).
func isFileDataSource(sourceType string) bool {
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "csv", "xlsx", "excel", "sqlite", "sqlite3":
		return true
	}
	return false
}

func boolPtr(b bool) *bool { return &b }

// DataSourceDescriptor builds a sanitized descriptor (§4.7) for a data source.
// When redact is true it drops host/port/database/sslmode and the username
// default, leaving driver/dialect + prompts, so the descriptor is safe to
// publish or share (§8.9.9). It never copies Password or AuthConfig.
func DataSourceDescriptor(ds *models.DataSource, name string, redact bool) vizpages.DataSourceSpec {
	spec := vizpages.DataSourceSpec{
		Name:     name,
		Driver:   driverForDataSource(ds.Type),
		Dialect:  vizpages.DialectForDataSource(ds.Type),
		Label:    strings.TrimSpace(ds.Name),
		ReadOnly: boolPtr(true),
	}

	if isFileDataSource(ds.Type) {
		// File sources have no host/credentials; the binding asks for the file.
		if !redact && ds.FilePath != nil {
			spec.Database = *ds.FilePath
		}
		spec.Prompts = []vizpages.PromptSpec{
			{Name: "database", Type: "string", Label: "Database file", Required: boolPtr(true)},
		}
		return spec
	}

	if !redact {
		if ds.Host != nil {
			spec.Host = *ds.Host
		}
		if ds.Port != nil {
			spec.Port = *ds.Port
		}
		if ds.Database != nil {
			spec.Database = *ds.Database
		}
		if ds.SSLMode != nil && *ds.SSLMode != "" {
			spec.Options = map[string]string{"sslmode": *ds.SSLMode}
		}
	}

	if strings.EqualFold(spec.Driver, "databricks") {
		// Databricks authenticates with a personal access token; there is no
		// separate username. The SQL warehouse HTTP path is host-specific and
		// carried only in the (non-secret) descriptor when not redacted.
		spec.Prompts = []vizpages.PromptSpec{
			{Name: "token", Type: "secret", Label: "Personal access token", Required: boolPtr(true)},
		}
		return spec
	}

	username := vizpages.PromptSpec{Name: "username", Type: "string", Label: "Username", Required: boolPtr(true)}
	if !redact && ds.Username != nil && *ds.Username != "" {
		username.Default = *ds.Username
	}
	spec.Prompts = []vizpages.PromptSpec{
		username,
		{Name: "password", Type: "secret", Label: "Password", Required: boolPtr(true)},
	}
	return spec
}

// vizPageDataSourceDescriptors returns the descriptor list to emit for a bundle:
// the author's declared descriptors plus one auto-generated for the bound data
// source. An author-declared descriptor for the same name wins (the author may
// have a different host, or may deliberately omit it).
func vizPageDataSourceDescriptors(m *vizpages.Manifest, ds *models.DataSource, connectionName string, redact bool) []vizpages.DataSourceSpec {
	var out []vizpages.DataSourceSpec
	if m != nil {
		out = append(out, m.Datasources...)
	}
	if ds == nil || connectionName == "" {
		return out
	}
	for _, d := range out {
		if d.Name == connectionName {
			return out
		}
	}
	return append(out, DataSourceDescriptor(ds, connectionName, redact))
}
