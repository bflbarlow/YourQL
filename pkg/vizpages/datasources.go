package vizpages

import "strings"

// DataSourceSpec is a sanitized connection descriptor (HDVB §4.7). It carries
// the non-secret shape of a connection and the credentials a viewer must
// collect. It MUST NOT contain a secret value: no password, token, private key,
// or a DSN that embeds one. A `secret` prompt declares a field, never its value.
type DataSourceSpec struct {
	Name        string            `yaml:"name" json:"name"`
	Driver      string            `yaml:"driver" json:"driver"`
	Dialect     string            `yaml:"dialect,omitempty" json:"dialect,omitempty"`
	Label       string            `yaml:"label,omitempty" json:"label,omitempty"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	Host        string            `yaml:"host,omitempty" json:"host,omitempty"`
	Port        int               `yaml:"port,omitempty" json:"port,omitempty"`
	Database    string            `yaml:"database,omitempty" json:"database,omitempty"`
	Schema      string            `yaml:"schema,omitempty" json:"schema,omitempty"`
	Options     map[string]string `yaml:"options,omitempty" json:"options,omitempty"`
	ReadOnly    *bool             `yaml:"read_only,omitempty" json:"read_only,omitempty"`
	Prompts     []PromptSpec      `yaml:"prompts,omitempty" json:"prompts,omitempty"`
}

// PromptSpec is a field a viewer must collect to bind a datasource (§4.7). A
// `secret` prompt MUST NOT carry a `default`.
type PromptSpec struct {
	Name        string   `yaml:"name" json:"name"`
	Type        string   `yaml:"type" json:"type"` // string | secret
	Label       string   `yaml:"label,omitempty" json:"label,omitempty"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Required    *bool    `yaml:"required,omitempty" json:"required,omitempty"`
	Default     string   `yaml:"default,omitempty" json:"default,omitempty"`
	Options     []string `yaml:"options,omitempty" json:"options,omitempty"`
}

// secretOptionKeys are option keys that would smuggle a credential into a
// bundle; a descriptor MUST NOT use them.
var secretOptionKeys = map[string]bool{
	"password": true, "passwd": true, "pwd": true, "token": true,
	"secret": true, "key": true, "credential": true, "apikey": true, "api_key": true,
}

// IsSecretOptionKey reports whether an option key names a secret (a descriptor
// MUST NOT carry such a key, §4.7).
func IsSecretOptionKey(k string) bool {
	return secretOptionKeys[strings.ToLower(strings.TrimSpace(k))]
}

// ReferencedConnectionNames returns the logical connection names a manifest
// references: the manifest default plus every per-query override, de-duplicated
// in order.
func ReferencedConnectionNames(m *Manifest) []string {
	if m == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
	}
	add(m.EffectiveConnection())
	for _, q := range m.Queries {
		add(q.Connection)
	}
	return out
}
