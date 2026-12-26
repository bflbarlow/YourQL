package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"

	"YourQL/pkg/models"

	_ "github.com/databricks/databricks-sql-go"
)

func init() {
	RegisterDriver(&DatabricksDriver{})
}

// DatabricksDriver implements DBDriver for Databricks SQL Warehouses.
//
// Authentication is a personal access token (PAT), stored in the Password
// field. The workspace hostname is Host, the SQL warehouse HTTP path is
// Extra.HTTPPath, and the optional initial namespace is Extra.Catalog /
// Extra.Schema. See the databricks-sql-go DSN format:
//
//	https://token:<pat>@<host>:<port><http_path>?catalog=<c>&schema=<s>
//
// Like every driver, this one only ever runs read-only SELECT/WITH statements
// (enforced upstream in executeSQLWithMode); introspection issues SHOW/DESCRIBE
// only.
type DatabricksDriver struct{}

func (d *DatabricksDriver) TypeKey() string     { return "databricks" }
func (d *DatabricksDriver) OpenDriver() string  { return "databricks" }
func (d *DatabricksDriver) DisplayName() string { return "Databricks SQL Warehouse" }
func (d *DatabricksDriver) DefaultPort() int    { return 443 }
func (d *DatabricksDriver) SQLDialectHint() string {
	return "Databricks SQL (Spark SQL) — backtick `identifier` quoting, LIMIT, three-part catalog.schema.table names, no INFORMATION_SCHEMA writes"
}

// DatabricksExtra holds Databricks-specific connection parameters.
type DatabricksExtra struct {
	HTTPPath string `json:"http_path,omitempty"`
	Catalog  string `json:"catalog,omitempty"`
	Schema   string `json:"schema,omitempty"`
}

func parseDatabricksExtra(conn *models.DataSource) DatabricksExtra {
	if conn.Extra == nil || *conn.Extra == "" {
		return DatabricksExtra{}
	}
	var extra DatabricksExtra
	if err := json.Unmarshal([]byte(*conn.Extra), &extra); err != nil {
		return DatabricksExtra{}
	}
	return extra
}

func (d *DatabricksDriver) BuildDSN(conn *models.DataSource) (string, error) {
	host := ""
	if conn.Host != nil {
		host = strings.TrimSpace(*conn.Host)
	}
	if host == "" {
		return "", fmt.Errorf("Databricks workspace hostname is required")
	}
	// Accept a full URL pasted into the host field.
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")

	token := ""
	if conn.Password != nil {
		token = strings.TrimSpace(*conn.Password)
	}
	if token == "" {
		return "", fmt.Errorf("Databricks personal access token is required (password field)")
	}

	extra := parseDatabricksExtra(conn)
	httpPath := strings.TrimSpace(extra.HTTPPath)
	if httpPath == "" {
		return "", fmt.Errorf("Databricks SQL warehouse HTTP path is required (e.g. /sql/1.0/warehouses/<id>)")
	}
	if !strings.HasPrefix(httpPath, "/") {
		httpPath = "/" + httpPath
	}

	// Databricks SQL Warehouses are HTTPS-only and always served on 443; the
	// port is not user-meaningful, so we ignore any stored value (e.g. a stale
	// 3306 left in the field) and pin to 443.
	const databricksPort = 443
	u := url.URL{
		Scheme: "https",
		User:   url.UserPassword("token", token),
		Host:   fmt.Sprintf("%s:%d", host, databricksPort),
		Path:   httpPath,
	}
	q := u.Query()
	if c := strings.TrimSpace(extra.Catalog); c != "" {
		q.Set("catalog", c)
	}
	if s := strings.TrimSpace(extra.Schema); s != "" {
		q.Set("schema", s)
	}
	u.RawQuery = q.Encode()

	log.Printf("[databricks] Built DSN for host %s, http_path %s, catalog %q, schema %q", host, httpPath, extra.Catalog, extra.Schema)
	return u.String(), nil
}

func (d *DatabricksDriver) GetSchema(conn *models.DataSource) (*DataSchema, error) {
	dsn, err := d.BuildDSN(conn)
	if err != nil {
		return nil, fmt.Errorf("failed to build DSN: %w", err)
	}

	db, err := sql.Open("databricks", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to connect: %w", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping: %w", err)
	}

	extra := parseDatabricksExtra(conn)
	catalog := strings.TrimSpace(extra.Catalog)
	schema := strings.TrimSpace(extra.Schema)

	// Fall back to the connection's current namespace when not specified.
	if catalog == "" {
		_ = db.QueryRow("SELECT current_catalog()").Scan(&catalog)
	}
	if schema == "" {
		_ = db.QueryRow("SELECT current_schema()").Scan(&schema)
	}
	if schema == "" {
		schema = "default"
	}

	listQuery := fmt.Sprintf("SHOW TABLES IN `%s`", schema)
	if catalog != "" {
		listQuery = fmt.Sprintf("SHOW TABLES IN `%s`.`%s`", catalog, schema)
	}
	log.Printf("[databricks] Schema query: %s", listQuery)

	rows, err := db.Query(listQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to list tables: %w", err)
	}
	defer rows.Close()

	var tables []TableInfo
	for rows.Next() {
		// SHOW TABLES returns (database, tableName, isTemporary).
		var dbName, tableName, isTemp string
		if err := rows.Scan(&dbName, &tableName, &isTemp); err != nil {
			log.Printf("[databricks] Warning: failed to scan table row: %v", err)
			continue
		}
		if strings.EqualFold(strings.TrimSpace(isTemp), "true") {
			continue
		}
		table := TableInfo{
			Name:    qualifiedTableName(catalog, schema, tableName),
			Columns: databricksTableColumns(db, catalog, schema, tableName),
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed reading tables: %w", err)
	}

	log.Printf("[databricks] GetSchema found %d tables", len(tables))
	return &DataSchema{Tables: tables}, nil
}

// qualifiedTableName renders catalog.schema.table (dropping the catalog when
// the connection has no catalog context).
func qualifiedTableName(catalog, schema, table string) string {
	if catalog != "" {
		return catalog + "." + schema + "." + table
	}
	return schema + "." + table
}

// databricksTableColumns introspects one table's columns via DESCRIBE TABLE.
// DESCRIBE returns (col_name, data_type, comment); partition/info separator
// rows begin with "#" and are skipped. Row counts are intentionally omitted —
// COUNT(*) on large Delta tables is expensive.
func databricksTableColumns(db *sql.DB, catalog, schema, table string) []ColumnInfo {
	var describeQuery string
	if catalog != "" {
		describeQuery = fmt.Sprintf("DESCRIBE TABLE `%s`.`%s`.`%s`", catalog, schema, table)
	} else {
		describeQuery = fmt.Sprintf("DESCRIBE TABLE `%s`.`%s`", schema, table)
	}

	rows, err := db.Query(describeQuery)
	if err != nil {
		log.Printf("[databricks] Warning: DESCRIBE TABLE %s failed: %v", table, err)
		return nil
	}
	defer rows.Close()

	var columns []ColumnInfo
	for rows.Next() {
		var colName, dataType, comment string
		if err := rows.Scan(&colName, &dataType, &comment); err != nil {
			continue
		}
		name := strings.TrimSpace(colName)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		columns = append(columns, ColumnInfo{
			Name:       name,
			DataType:   strings.TrimSpace(dataType),
			IsNullable: true, // DESCRIBE TABLE does not report nullability.
		})
	}
	return columns
}
