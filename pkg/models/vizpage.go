package models

import "time"

// VizPage is a saved, named, deterministic bundle of three artifacts
// (vizpage.yaml + vizpage.sql + vizpage.html) plus last-run metadata.
// The three *Text fields are canonical; the derived columns are rebuilt
// from them on every save.
type VizPage struct {
	ID                     int64      `json:"id"`
	Name                   string     `json:"name"`
	Description            string     `json:"description"`
	Prompt                 string     `json:"prompt,omitempty"`
	DataSourceID           int64      `json:"data_source_id"`
	YAMLText               string     `json:"yaml_text"`
	SQLText                string     `json:"sql_text"`
	HTMLText               string     `json:"html_text"`
	ManifestJSON           string     `json:"manifest_json"`
	BundleHash             string     `json:"bundle_hash"`
	QueryCount             int        `json:"query_count"`
	LibraryIDs             string     `json:"library_ids"`
	LLMProviderID          *int64     `json:"llm_provider_id,omitempty"`
	RefreshMode            string     `json:"refresh_mode"`
	RefreshIntervalSeconds int        `json:"refresh_interval_seconds"`
	LastRunID              *int64     `json:"last_run_id,omitempty"`
	LastRunAt              *time.Time `json:"last_run_at,omitempty"`
	LastRunStatus          string     `json:"last_run_status"`
	LastRunError           string     `json:"last_run_error,omitempty"`
	LastRunDurationMS      int        `json:"last_run_duration_ms"`
	LastRowCount           int        `json:"last_row_count"`
	Pinned                 bool       `json:"pinned"`
	Status                 string     `json:"status"` // active, archived, deleted
	Version                int        `json:"version"`
	Tags                   []string   `json:"tags,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
	DeletedAt              *time.Time `json:"deleted_at,omitempty"`
}

// VizPageChatMessage is one turn in a viz page's discussion thread. The thread
// is used to talk about and change the report; it is independent of the
// bundle's artifacts (which are updated by the builder as a result of chat).
type VizPageChatMessage struct {
	ID        int64     `json:"id"`
	VizPageID int64     `json:"viz_page_id"`
	Role      string    `json:"role"` // user | assistant | system
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// VizPageRun is one execution of a viz page bundle.
type VizPageRun struct {
	ID                  int64      `json:"id"`
	VizPageID           int64      `json:"viz_page_id"`
	Trigger             string     `json:"trigger"` // manual, on_open, interval, api, builder
	Status              string     `json:"status"`  // pending, running, success, error, cancelled
	BundleHash          string     `json:"bundle_hash"`
	SQLText             string     `json:"sql_text"`
	ParameterValuesJSON string     `json:"parameter_values_json"`
	ResultJSON          *string    `json:"result_json,omitempty"`
	ResultMetaJSON      *string    `json:"result_meta_json,omitempty"`
	RowCount            int        `json:"row_count"`
	DurationMS          int        `json:"duration_ms"`
	ErrorMessage        *string    `json:"error_message,omitempty"`
	StartedAt           time.Time  `json:"started_at"`
	FinishedAt          *time.Time `json:"finished_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// VizPageAsset is a cached library file (JS or CSS) resolved from the registry.
type VizPageAsset struct {
	ID        int64     `json:"id"`
	LibraryID string    `json:"library_id"`
	Version   string    `json:"version"`
	Kind      string    `json:"kind"` // js | css
	SHA256    string    `json:"sha256"`
	Integrity string    `json:"integrity"`
	License   string    `json:"license"`
	SourceURL string    `json:"source_url"`
	Content   []byte    `json:"-"`
	FetchedAt time.Time `json:"fetched_at"`
}

// VizPageUserAsset is an author-uploaded asset (HDVB §6.4) — an image, font,
// GeoJSON, or any other file — stored per dashboard under assets/<Name> and
// inlined into the assembled document. The bytes are never serialized to the
// frontend; only this metadata is.
type VizPageUserAsset struct {
	ID        int64     `json:"id"`
	VizPageID int64     `json:"viz_page_id"`
	Name      string    `json:"name"`
	MediaType string    `json:"media_type"`
	SHA256    string    `json:"sha256"`
	SizeBytes int       `json:"size_bytes"`
	Content   []byte    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

// VizPagePublication records a publish attempt to the YourQL online service.
// Publishing is not implemented in this phase; the type exists so the schema
// and future bindings are stable.
type VizPagePublication struct {
	ID           int64      `json:"id"`
	VizPageID    int64      `json:"viz_page_id"`
	RemoteURL    string     `json:"remote_url"`
	RemoteID     string     `json:"remote_id"`
	BundleHash   string     `json:"bundle_hash"`
	Mode         string     `json:"mode"`       // snapshot | live
	Visibility   string     `json:"visibility"` // private | unlisted | public
	Status       string     `json:"status"`     // pending | published | failed | unpublished
	ErrorMessage *string    `json:"error_message,omitempty"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// VizPageParameter is a derived index of the manifest's viz-page-level
// parameters, for the parameter bar.
type VizPageParameter struct {
	ID           int64  `json:"id"`
	VizPageID    int64  `json:"viz_page_id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Label        string `json:"label"`
	DefaultValue string `json:"default_value"`
	Required     bool   `json:"required"`
	OptionsJSON  string `json:"options_json"`
	SortOrder    int    `json:"sort_order"`
}
