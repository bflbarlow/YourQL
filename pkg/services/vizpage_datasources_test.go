package services

import (
	"encoding/json"
	"strings"
	"testing"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

func intPtr(i int) *int { return &i }

func TestDataSourceDescriptorFull(t *testing.T) {
	ds := &models.DataSource{
		Name:     "Analytics",
		Type:     "postgres",
		Host:     strPtr("db.example.com"),
		Port:     intPtr(5432),
		Database: strPtr("analytics"),
		Username: strPtr("analytics_ro"),
		SSLMode:  strPtr("require"),
		Password: strPtr("hunter2"), // MUST never appear in the descriptor
	}
	d := DataSourceDescriptor(ds, "analytics", false)
	if d.Name != "analytics" || d.Driver != "postgres" || d.Dialect != "postgres" {
		t.Fatalf("identity: %+v", d)
	}
	if d.Host != "db.example.com" || d.Port != 5432 || d.Database != "analytics" {
		t.Fatalf("shape: %+v", d)
	}
	if d.Options["sslmode"] != "require" {
		t.Fatalf("options: %+v", d.Options)
	}
	if d.Prompts[0].Name != "username" || d.Prompts[0].Default != "analytics_ro" || d.Prompts[0].Type != "string" {
		t.Fatalf("username prompt: %+v", d.Prompts[0])
	}
	if got := d.Prompts[1]; got.Name != "password" || got.Type != "secret" || got.Default != "" {
		t.Fatalf("password prompt: %+v", got)
	}
	// Guard: the password literal must not appear anywhere in the descriptor.
	if strings.Contains(descriptorBlob(t, d), "hunter2") {
		t.Fatal("descriptor leaked the password value")
	}
}

func TestDataSourceDescriptorRedacted(t *testing.T) {
	ds := &models.DataSource{
		Name:     "Analytics",
		Type:     "postgres",
		Host:     strPtr("db.example.com"),
		Port:     intPtr(5432),
		Database: strPtr("analytics"),
		Username: strPtr("analytics_ro"),
		SSLMode:  strPtr("require"),
	}
	d := DataSourceDescriptor(ds, "analytics", true)
	if d.Host != "" || d.Port != 0 || d.Database != "" || len(d.Options) != 0 {
		t.Fatalf("redacted descriptor still carries topology: %+v", d)
	}
	if d.Driver != "postgres" || d.Dialect != "postgres" {
		t.Fatalf("redaction dropped driver/dialect: %+v", d)
	}
	if len(d.Prompts) != 2 || d.Prompts[0].Default != "" {
		t.Fatalf("redacted username default should be empty: %+v", d.Prompts)
	}
	if d.Prompts[1].Type != "secret" {
		t.Fatalf("password prompt must survive redaction: %+v", d.Prompts[1])
	}
}

func TestDataSourceDescriptorFileSource(t *testing.T) {
	ds := &models.DataSource{Name: "Local", Type: "sqlite", FilePath: strPtr("/data/app.db")}
	d := DataSourceDescriptor(ds, "local", false)
	if d.Driver != "sqlite" || d.Database != "/data/app.db" {
		t.Fatalf("file source: %+v", d)
	}
	if len(d.Prompts) != 1 || d.Prompts[0].Name != "database" || d.Prompts[0].Type != "string" {
		t.Fatalf("file source prompts: %+v", d.Prompts)
	}
	red := DataSourceDescriptor(ds, "local", true)
	if red.Database != "" {
		t.Fatalf("redacted file source leaked path: %+v", red)
	}
}

func TestVizPageDataSourceDescriptorsAuthorWins(t *testing.T) {
	ds := &models.DataSource{Name: "Analytics", Type: "postgres", Host: strPtr("db.example.com")}
	m := &vizpages.Manifest{
		Datasources: []vizpages.DataSourceSpec{{Name: "analytics", Driver: "postgres"}},
	}
	out := vizPageDataSourceDescriptors(m, ds, "analytics", false)
	if len(out) != 1 {
		t.Fatalf("author descriptor should suppress auto-emit, got %d", len(out))
	}
	if out[0].Host != "" {
		t.Fatalf("author descriptor was overwritten: %+v", out[0])
	}

	// A different bound name adds one auto descriptor alongside the author's.
	out = vizPageDataSourceDescriptors(m, ds, "warehouse", false)
	if len(out) != 2 || out[1].Name != "warehouse" || out[1].Host != "db.example.com" {
		t.Fatalf("auto-emit alongside author descriptor: %+v", out)
	}
}

func TestVizPageDataSourceDescriptorsNilSource(t *testing.T) {
	out := vizPageDataSourceDescriptors(&vizpages.Manifest{}, nil, "", false)
	if len(out) != 0 {
		t.Fatalf("nil source should emit nothing, got %+v", out)
	}
}

// descriptorBlob renders a descriptor to JSON for a whole-value leak check.
func descriptorBlob(t *testing.T, d vizpages.DataSourceSpec) string {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal descriptor: %v", err)
	}
	return string(raw)
}
