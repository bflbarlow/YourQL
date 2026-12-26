package services

import (
	"net/url"
	"testing"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

func databricksBase() *models.DataSource {
	return &models.DataSource{
		Type:     "databricks",
		Host:     strPtr("adb-123.azuredatabricks.net"),
		Port:     intPtr(443),
		Password: strPtr("dapi-token"),
		Extra:    strPtr(`{"http_path":"/sql/1.0/warehouses/abc","catalog":"main","schema":"sales"}`),
	}
}

func TestDatabricksBuildDSN(t *testing.T) {
	dsn, err := (&DatabricksDriver{}).BuildDSN(databricksBase())
	if err != nil {
		t.Fatalf("BuildDSN: %v", err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("DSN is not a parseable URL: %v (%q)", err, dsn)
	}
	if u.Host != "adb-123.azuredatabricks.net:443" {
		t.Fatalf("host = %q", u.Host)
	}
	if u.Path != "/sql/1.0/warehouses/abc" {
		t.Fatalf("http path = %q", u.Path)
	}
	if u.User.Username() != "token" {
		t.Fatalf("userinfo name = %q, want token", u.User.Username())
	}
	if pw, _ := u.User.Password(); pw != "dapi-token" {
		t.Fatalf("token not preserved: %q", pw)
	}
	if u.Query().Get("catalog") != "main" || u.Query().Get("schema") != "sales" {
		t.Fatalf("namespace params missing: %q", u.RawQuery)
	}
}

func TestDatabricksBuildDSNNormalizesHTTPPath(t *testing.T) {
	ds := databricksBase()
	ds.Extra = strPtr(`{"http_path":"sql/1.0/warehouses/abc"}`) // no leading slash
	dsn, err := (&DatabricksDriver{}).BuildDSN(ds)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(dsn)
	if u.Path != "/sql/1.0/warehouses/abc" {
		t.Fatalf("http path = %q", u.Path)
	}
}

func TestDatabricksIgnoresStoredPort(t *testing.T) {
	// A stale 3306 (the form's MySQL default) left in the field must not be
	// used: Databricks SQL is HTTPS-only on 443.
	ds := databricksBase()
	ds.Port = intPtr(3306)
	dsn, err := (&DatabricksDriver{}).BuildDSN(ds)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(dsn)
	if u.Host != "adb-123.azuredatabricks.net:443" {
		t.Fatalf("host = %q, want :443", u.Host)
	}
	if u.Scheme != "https" {
		t.Fatalf("scheme = %q, want https", u.Scheme)
	}
}

func TestDatabricksBuildDSNValidation(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*models.DataSource)
	}{
		{"missing host", func(d *models.DataSource) { d.Host = strPtr("") }},
		{"missing token", func(d *models.DataSource) { d.Password = strPtr("") }},
		{"missing http path", func(d *models.DataSource) { d.Extra = strPtr("{}") }},
	}
	for _, c := range cases {
		ds := databricksBase()
		c.mut(ds)
		if _, err := (&DatabricksDriver{}).BuildDSN(ds); err == nil {
			t.Fatalf("%s: expected an error", c.name)
		}
	}
}

func TestDatabricksDriverMetadata(t *testing.T) {
	d := &DatabricksDriver{}
	if d.TypeKey() != "databricks" {
		t.Fatalf("TypeKey = %q", d.TypeKey())
	}
	if d.OpenDriver() != "databricks" {
		t.Fatalf("OpenDriver = %q", d.OpenDriver())
	}
	if d.DefaultPort() != 443 {
		t.Fatalf("DefaultPort = %d", d.DefaultPort())
	}
	if _, err := GetDriver("databricks"); err != nil {
		t.Fatalf("driver not registered: %v", err)
	}
}

func TestDatabricksMappings(t *testing.T) {
	if got := driverForDataSource("databricks"); got != "databricks" {
		t.Fatalf("driverForDataSource = %q", got)
	}
	if got := vizpages.DialectForDataSource("databricks"); got != "ansi" {
		t.Fatalf("DialectForDataSource = %q", got)
	}
	if isFileDataSource("databricks") {
		t.Fatal("databricks must not be treated as a file source")
	}
}

func TestDatabricksDescriptorUsesToken(t *testing.T) {
	ds := databricksBase()
	ds.Name = "Warehouse"
	spec := DataSourceDescriptor(ds, "main", false)
	if spec.Driver != "databricks" {
		t.Fatalf("driver = %q", spec.Driver)
	}
	if spec.Host != "adb-123.azuredatabricks.net" || spec.Port != 443 {
		t.Fatalf("host/port missing: %+v", spec)
	}
	if len(spec.Prompts) != 1 || spec.Prompts[0].Name != "token" || spec.Prompts[0].Type != "secret" {
		t.Fatalf("prompts = %+v, want a single secret token prompt", spec.Prompts)
	}
	if spec.Prompts[0].Default != "" {
		t.Fatalf("secret prompt must not carry a default")
	}

	red := DataSourceDescriptor(ds, "main", true)
	if red.Host != "" || red.Port != 0 {
		t.Fatalf("redacted descriptor leaked host/port: %+v", red)
	}
	if len(red.Prompts) != 1 || red.Prompts[0].Type != "secret" {
		t.Fatalf("redacted descriptor must keep the token prompt: %+v", red.Prompts)
	}
}
