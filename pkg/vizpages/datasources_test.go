package vizpages

import (
	"strings"
	"testing"
)

const dsValidYAML = `hdvb: 1
name: X
connection: main
dialect: postgres
queries:
  - name: q
datasources:
  - name: main
    driver: postgres
    dialect: postgres
    host: db.example.com
    port: 5432
    database: analytics
    options:
      sslmode: require
    prompts:
      - name: username
        type: string
        default: analytics_ro
      - name: password
        type: secret
`

const dsSQL = "-- yourql:query q\nSELECT 1\n"
const dsHTML = "<!doctype html><html><body><script>window.DataVizBundle.ready.then(()=>{});</script></body></html>"

func TestManifestDatasourcesRoundTrip(t *testing.T) {
	b, err := ParseBundle(dsValidYAML, dsSQL, dsHTML)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(b.Manifest.Datasources) != 1 {
		t.Fatalf("datasources = %d, want 1", len(b.Manifest.Datasources))
	}
	d := b.Manifest.Datasources[0]
	if d.Name != "main" || d.Driver != "postgres" || d.Host != "db.example.com" || d.Port != 5432 {
		t.Fatalf("descriptor not populated: %+v", d)
	}
	if len(d.Prompts) != 2 || d.Prompts[1].Type != "secret" {
		t.Fatalf("prompts not populated: %+v", d.Prompts)
	}
	out, err := MarshalManifest(b.Manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(out, "datasources:") || !strings.Contains(out, "driver: postgres") {
		t.Fatalf("round-trip dropped datasources:\n%s", out)
	}
}

func TestValidateDatasourcesOK(t *testing.T) {
	b, err := ParseBundle(dsValidYAML, dsSQL, dsHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{})
	for _, e := range errs {
		if strings.HasPrefix(e.Field, "datasources") {
			t.Fatalf("unexpected datasource error: %v", e)
		}
	}
}

func TestValidateDatasourceSecretDefaultRejected(t *testing.T) {
	y := strings.Replace(dsValidYAML,
		"      - name: password\n        type: secret\n",
		"      - name: password\n        type: secret\n        default: hunter2\n", 1)
	b, err := ParseBundle(y, dsSQL, dsHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{})
	if !strings.Contains(errs.Error(), "secret prompt must not carry a default") {
		t.Fatalf("expected secret-default error, got: %v", errs)
	}
}

func TestValidateDatasourceSecretOptionKeyRejected(t *testing.T) {
	y := strings.Replace(dsValidYAML, "sslmode: require", "password: hunter2", 1)
	b, err := ParseBundle(y, dsSQL, dsHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{})
	if !strings.Contains(errs.Error(), "must not name a secret") {
		t.Fatalf("expected secret-option-key error, got: %v", errs)
	}
}

func TestValidateDatasourceOrphanNameRejected(t *testing.T) {
	y := strings.Replace(dsValidYAML, "  - name: main\n", "  - name: stray\n", 1)
	b, err := ParseBundle(y, dsSQL, dsHTML)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(b, ValidateOptions{})
	if !strings.Contains(errs.Error(), "not referenced by any connection") {
		t.Fatalf("expected orphan-name error, got: %v", errs)
	}
}

func TestBuildHDVBManifestYAMLCarriesDatasources(t *testing.T) {
	b, err := ParseBundle(dsValidYAML, dsSQL, dsHTML)
	if err != nil {
		t.Fatal(err)
	}
	out, err := BuildHDVBManifestYAML(b.Manifest, "main", "postgres")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "datasources:") || !strings.Contains(out, "host: db.example.com") {
		t.Fatalf("HDVB manifest dropped datasources:\n%s", out)
	}
}

func TestReferencedConnectionNames(t *testing.T) {
	m := &Manifest{
		Connection: "main",
		Queries: []QuerySpec{
			{Name: "a"},
			{Name: "b", Connection: "planning"},
			{Name: "c", Connection: "main"},
		},
	}
	got := ReferencedConnectionNames(m)
	if strings.Join(got, ",") != "main,planning" {
		t.Fatalf("referenced = %v", got)
	}
}
