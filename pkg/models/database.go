package models

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var DB *sql.DB

// HomeDir returns the current user's home directory, preferring $HOME over the
// password database. This is critical under the macOS App Sandbox: the sandbox
// interposes $HOME and redirects it into the app's container
// (~/Library/Containers/<bundle-id>/Data), but getpwuid (which os/user uses)
// still reports the real, sandbox-unwritable home. Using os/user here would
// point the database at a path the sandbox denies, yielding
// "unable to open database file (14)".
func HomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	if usr, err := user.Current(); err == nil && usr.HomeDir != "" {
		return usr.HomeDir
	}
	return ""
}

func getDBPath() string {
	home := HomeDir()
	if home == "" {
		return "yourql.db"
	}
	dir := filepath.Join(home, ".yourql")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("Warning: could not create .yourql directory: %v", err)
		return "yourql.db"
	}
	return filepath.Join(dir, "yourql.db")
}

// activeDBPointerPath returns the fixed location of the pointer file that
// records which SQLite file is currently active. This path itself is never
// user-configurable — only its *contents* (the path it points to) are.
// It lives next to (but outside of) the app database so it can be read
// before any database is opened, avoiding a chicken-and-egg dependency on
// app_settings (which lives inside the database being switched).
func activeDBPointerPath() string {
	home := HomeDir()
	if home == "" {
		return "" // caller falls back to getDBPath()
	}
	return filepath.Join(home, ".yourql", "active_db_path.json")
}

// ActiveDBPointerPath is the exported wrapper around activeDBPointerPath for
// use from the services layer (pkg/services/db_switcher.go).
func ActiveDBPointerPath() string {
	return activeDBPointerPath()
}

// DefaultDBPath returns the default SQLite database path (~/.yourql/yourql.db),
// the same value getDBPath() produces. Exported for the services layer to
// compute the "is this the default?" answer in GetActiveDatabaseInfo().
func DefaultDBPath() string {
	return getDBPath()
}

// ActiveDBPointer records which SQLite file YourQL should open on launch.
type ActiveDBPointer struct {
	Path      string    `json:"path"`
	UpdatedAt time.Time `json:"updated_at"`
}

// resolveDBPath returns the SQLite file YourQL should open: the pointer
// file's path if one is recorded, otherwise the original hardcoded default
// from getDBPath(). Any failure to read/parse the pointer file degrades
// silently to today's default behavior, so existing installs without a
// pointer file are completely unaffected.
func resolveDBPath() string {
	pointerPath := activeDBPointerPath()
	if pointerPath == "" {
		return getDBPath()
	}
	data, err := os.ReadFile(pointerPath)
	if err != nil {
		return getDBPath() // no pointer file yet — default behavior
	}
	var ptr ActiveDBPointer
	if err := json.Unmarshal(data, &ptr); err != nil || ptr.Path == "" {
		return getDBPath() // corrupt/empty pointer — default behavior
	}
	return ptr.Path
}

func ConnectDatabase() error {
	return connectDatabaseAt(resolveDBPath())
}

// ConnectDatabaseAt opens the given SQLite file, assigns it to the global
// models.DB, and runs migrations — without consulting resolveDBPath() or the
// pointer file. Used by headless mode's -db-path flag (see
// documentation/HEADLESS_YOURQL.md).
func ConnectDatabaseAt(path string) error {
	if path == "" {
		return fmt.Errorf("database path is empty")
	}
	return connectDatabaseAt(path)
}

func connectDatabaseAt(dbPath string) error {
	var err error
	DB, err = sql.Open("sqlite", dbPath+"?_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return fmt.Errorf("failed to open SQLite database: %w", err)
	}
	DB.SetMaxOpenConns(1)
	DB.SetMaxIdleConns(1)

	if err := DB.Ping(); err != nil {
		return fmt.Errorf("failed to ping SQLite database: %w", err)
	}

	fmt.Printf("Connected to SQLite database at: %s\n", dbPath)

	if err := migrate(); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}
	return nil
}

// CreateBlankDatabaseAt creates a fresh, empty SQLite file at path and runs
// the existing migration system against it, producing a database identical
// in shape to a first-ever YourQL launch (no conversations, providers, data
// sources, or skills).
//
// It does NOT touch the global models.DB or the currently active pointer —
// callers decide separately whether/when to switch to the new file (the
// switch always restarts the app rather than hot-swapping models.DB).
//
// SAFETY: refuses to write into any existing file with size > 0. This guards
// against a picker mistake (selecting a real yourql.db when intending to
// create a new file) silently destroying real data — see SQLITE_DB_SWITCHER.md
// §7.2.
func CreateBlankDatabaseAt(path string) error {
	if path == "" {
		return fmt.Errorf("path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create directory for new database: %w", err)
	}
	if info, err := os.Stat(path); err == nil {
		if info.Size() > 0 {
			return fmt.Errorf("refusing to overwrite existing non-empty file: %s", path)
		}
		// Zero-byte placeholder file is safe — sql.Open will populate it.
	}

	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return fmt.Errorf("failed to create new database: %w", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		return fmt.Errorf("failed to initialize new database: %w", err)
	}

	// migrate() operates on the package-level DB var. This function is
	// synchronous and short-lived, so briefly swap DB to the new handle,
	// run migrate(), and restore — the lower-risk alternative to refactoring
	// migrate() and all its helpers to accept a *sql.DB parameter.
	prevDB := DB
	DB = db
	err = migrate()
	DB = prevDB
	if err != nil {
		return fmt.Errorf("failed to initialize new database schema: %w", err)
	}
	return nil
}

func migrate() error {
	// =========================================================================
	// MIGRATION SAFETY RULES — DO NOT VIOLATE:
	//
	// 1. Only ADD COLUMN in auto-migrations. Never drop, rename, or alter
	//    existing columns in a way that can lose data.
	// 2. Never use CREATE TABLE … AS SELECT — it strips constraints.
	// 3. Never DROP TABLE and recreate — data loss is irreversible.
	// 4. Use runMigration() for any change beyond ensureColumn(), so it
	//    records success in schema_migrations and never re-runs.
	// 5. If a migration cannot be done safely, SKIP it with a warning.
	//    Do not fall back to a destructive workaround.
	// =========================================================================

	// Migrations tracking table — ensures each migration runs exactly once
	if _, err := DB.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("failed to create schema_migrations: %w", err)
	}

	tables := []string{
		// LLM Providers
		`CREATE TABLE IF NOT EXISTS llm_providers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			provider TEXT NOT NULL,
			model TEXT,
			base_url TEXT,
			api_key TEXT,
			is_default INTEGER DEFAULT 0,
			is_active INTEGER DEFAULT 1,
			archived INTEGER DEFAULT 0,
			config TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,

		// Data Sources
		`CREATE TABLE IF NOT EXISTS data_sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			host TEXT,
			port INTEGER,
			database_name TEXT,
			username TEXT,
			password TEXT,
			ssl_mode TEXT,
			is_default INTEGER DEFAULT 0,
			is_active INTEGER DEFAULT 1,
			archived INTEGER DEFAULT 0,
			config TEXT,
			extra TEXT,
			file_path TEXT DEFAULT '',
			file_type TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,

		// Conversations
		`CREATE TABLE IF NOT EXISTS conversations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			data_source_id INTEGER,
			llm_provider_id INTEGER,
			title TEXT,
			status TEXT DEFAULT 'active',
			max_messages INTEGER DEFAULT 0,
			max_context_messages INTEGER DEFAULT 10,
			pinned INTEGER DEFAULT 0,
			tech_details INTEGER DEFAULT 0,
		context_details INTEGER DEFAULT 0,
		summarize INTEGER DEFAULT 0,
			deleted_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (data_source_id) REFERENCES data_sources(id) ON DELETE SET NULL,
			FOREIGN KEY (llm_provider_id) REFERENCES llm_providers(id) ON DELETE SET NULL
		)`,

		// Conversation Messages
		`CREATE TABLE IF NOT EXISTS conversation_messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			conversation_id INTEGER NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL,
			llm_content TEXT,
			sql_results TEXT,
			metadata TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
		)`,

		// Queries (query tracking log)
		`CREATE TABLE IF NOT EXISTS queries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			conversation_id INTEGER,
			question TEXT NOT NULL,
			llm_provider_id INTEGER,
			data_source_id INTEGER,
			original_query TEXT,
			generated_sql TEXT,
			data_source_name TEXT,
			status TEXT DEFAULT 'pending',
			result_summary TEXT,
			error_message TEXT,
			execution_time_ms INTEGER,
			tokens_used INTEGER,
			cost_estimate TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
		)`,

		// Skills — user-defined markdown prompt fragments
		`CREATE TABLE IF NOT EXISTS skills (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			markdown_content TEXT NOT NULL DEFAULT '',
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,

		// Conversation-Skills join table
		`CREATE TABLE IF NOT EXISTS conversation_skills (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			conversation_id INTEGER NOT NULL,
			skill_id INTEGER NOT NULL,
			enabled INTEGER DEFAULT 1,
			FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
			FOREIGN KEY (skill_id) REFERENCES skills(id) ON DELETE CASCADE,
			UNIQUE(conversation_id, skill_id)
		)`,

		// Viz Pages (v0.6.0) — saved three-artifact bundles (YAML + SQL + HTML).
		// Additive and idempotent; existing tables are untouched.
		`CREATE TABLE IF NOT EXISTS viz_pages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			data_source_id INTEGER NOT NULL,
			yaml_text TEXT NOT NULL,
			sql_text TEXT NOT NULL,
			html_text TEXT NOT NULL,
			manifest_json TEXT NOT NULL DEFAULT '{}',
			bundle_hash TEXT NOT NULL DEFAULT '',
			query_count INTEGER NOT NULL DEFAULT 0,
			library_ids TEXT NOT NULL DEFAULT '',
			llm_provider_id INTEGER,
			refresh_mode TEXT NOT NULL DEFAULT 'manual',
			refresh_interval_seconds INTEGER NOT NULL DEFAULT 0,
			last_run_id INTEGER,
			last_run_at DATETIME,
			last_run_status TEXT NOT NULL DEFAULT 'never',
			last_run_error TEXT,
			last_run_duration_ms INTEGER NOT NULL DEFAULT 0,
			last_row_count INTEGER NOT NULL DEFAULT 0,
			pinned INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'active',
			version INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME,
			FOREIGN KEY (data_source_id) REFERENCES data_sources(id) ON DELETE RESTRICT,
			FOREIGN KEY (llm_provider_id) REFERENCES llm_providers(id) ON DELETE SET NULL,
			FOREIGN KEY (last_run_id) REFERENCES viz_page_runs(id) ON DELETE SET NULL
		)`,

		`CREATE TABLE IF NOT EXISTS viz_page_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			trigger TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			bundle_hash TEXT NOT NULL DEFAULT '',
			sql_text TEXT NOT NULL DEFAULT '',
			parameter_values_json TEXT NOT NULL DEFAULT '{}',
			result_json TEXT,
			result_meta_json TEXT,
			row_count INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			error_message TEXT,
			started_at DATETIME NOT NULL,
			finished_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
		)`,

		`CREATE TABLE IF NOT EXISTS viz_page_assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			library_id TEXT NOT NULL,
			version TEXT NOT NULL,
			kind TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			integrity TEXT NOT NULL DEFAULT '',
			license TEXT NOT NULL DEFAULT '',
			source_url TEXT NOT NULL DEFAULT '',
			content BLOB NOT NULL,
			fetched_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (library_id, version, kind)
		)`,

		`CREATE TABLE IF NOT EXISTS viz_page_user_assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			media_type TEXT NOT NULL DEFAULT '',
			sha256 TEXT NOT NULL,
			size_bytes INTEGER NOT NULL DEFAULT 0,
			content BLOB NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (viz_page_id, name),
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
		)`,

		`CREATE TABLE IF NOT EXISTS viz_page_publications (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			remote_url TEXT NOT NULL DEFAULT '',
			remote_id TEXT NOT NULL DEFAULT '',
			bundle_hash TEXT NOT NULL DEFAULT '',
			mode TEXT NOT NULL DEFAULT 'snapshot',
			visibility TEXT NOT NULL DEFAULT 'private',
			status TEXT NOT NULL DEFAULT 'pending',
			error_message TEXT,
			published_at DATETIME,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (viz_page_id, remote_id),
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
		)`,

		`CREATE TABLE IF NOT EXISTS viz_page_parameters (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			default_value TEXT,
			required INTEGER NOT NULL DEFAULT 0,
			options_json TEXT,
			sort_order INTEGER NOT NULL DEFAULT 0,
			UNIQUE (viz_page_id, name),
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
		)`,

		// Diagnostic log (detailed logging) — a forensic record of everything
		// sent and received: LLM requests/responses (raw JSON), data-source
		// queries and their result data, and Viz Page builder rounds. Only
		// written when "detailed logging" is enabled in Settings. Additive and
		// idempotent; existing tables are untouched.
		`CREATE TABLE IF NOT EXISTS diagnostic_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			direction TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			payload TEXT NOT NULL DEFAULT '',
			duration_ms INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			conversation_id INTEGER NOT NULL DEFAULT 0
		)`,
	}

	for _, ddl := range tables {
		if _, err := DB.Exec(ddl); err != nil {
			return fmt.Errorf("failed to create table: %w", err)
		}
	}

	// Ensure columns exist on older databases
	ensureColumn("conversations", "deleted_at", "DATETIME")
	ensureColumn("conversations", "tech_details", "INTEGER DEFAULT 0")
	ensureColumn("conversations", "context_details", "INTEGER DEFAULT 0")
	ensureColumn("conversations", "summarize", "INTEGER DEFAULT 0")
	ensureColumn("conversations", "viz_enabled", "INTEGER DEFAULT 1")
	ensureColumn("conversations", "max_messages", "INTEGER DEFAULT 0")
	ensureColumn("conversations", "max_context_messages", "INTEGER DEFAULT 10")
	// Migrate existing conversations: set default to 10 if still 0
	_, _ = DB.Exec("UPDATE conversations SET max_context_messages = 10 WHERE max_context_messages = 0")
	ensureColumn("conversations", "pinned", "INTEGER DEFAULT 0")
	ensureColumn("conversation_messages", "llm_content", "TEXT")
	ensureColumn("conversation_messages", "sql_results", "TEXT")
	ensureColumn("llm_providers", "max_tokens", "INTEGER DEFAULT 2000")
	ensureColumn("llm_providers", "model_max_tokens", "INTEGER")
	ensureColumn("llm_providers", "context_window", "INTEGER")
	ensureColumn("llm_providers", "reasoning_effort", "TEXT")
	// archived hides a provider/data source from the Settings lists and from
	// new-selection dropdowns without deleting it. It is purely a UI-organizing
	// flag: archived rows still resolve for existing conversations and for the
	// HDVB connection catalog, so archiving never breaks a running discussion or
	// a published dashboard. (Distinct from is_active, which gates machine use.)
	ensureColumn("llm_providers", "archived", "INTEGER DEFAULT 0")
	// viz_pages.prompt stores the natural-language brief used to author the
	// dashboard; the Details view shows it read-only.
	ensureColumn("viz_pages", "prompt", "TEXT")
	ensureColumn("conversation_messages", "metadata", "TEXT")
	ensureColumn("conversation_messages", "tool_transcript", "TEXT")
	ensureColumn("conversations", "streaming_enabled", "INTEGER DEFAULT 0")
	ensureColumn("queries", "error_category", "TEXT DEFAULT ''")

	// Migration: data sources rebrand (v0.3.1)
	_ = runMigration("migrate_db_to_data_sources", func() error {
		return migrateDbToDataSources()
	})
	ensureColumn("data_sources", "extra", "TEXT")
	ensureColumn("data_sources", "file_path", "TEXT DEFAULT ''")
	ensureColumn("data_sources", "file_type", "TEXT DEFAULT ''")
	// App-scoped security-scoped bookmark (Mac App Store sandbox) granting read
	// access to the chosen CSV/Excel file across launches.
	ensureColumn("data_sources", "file_bookmark", "BLOB")
	ensureColumn("data_sources", "auth_config", "TEXT")
	ensureColumn("data_sources", "archived", "INTEGER DEFAULT 0")

	// Remove legacy user_id column if it exists (from older schemas)
	dropColumnIfExists("conversations", "user_id")

	// App settings table (v0.3.1) — persists theme, accent, scale across refreshes
	_ = runMigration("create_app_settings", func() error {
		_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`)
		return err
	})

	// Agent loop config table (v0.5.0) — user-configurable prompts and tool descriptions
	_ = runMigration("create_agent_loop_config", func() error {
		_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS agent_loop_config (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`)
		return err
	})

	// Discussion defaults table (v0.4.0) — per-user defaults for new discussions
	_ = runMigration("create_discussion_defaults", func() error {
		_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS discussion_defaults (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`)
		return err
	})

	// Viz Page indexes (v0.6.0). The tables themselves are in the `tables`
	// slice above (created with CREATE TABLE IF NOT EXISTS on every launch);
	// this migration records the indexes so they are created exactly once.
	_ = runMigration("create_viz_pages", func() error {
		indexes := []string{
			`CREATE INDEX IF NOT EXISTS idx_viz_pages_data_source ON viz_pages(data_source_id)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_pages_status ON viz_pages(status)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_pages_pinned ON viz_pages(pinned)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_page_runs_viz_page_id ON viz_page_runs(viz_page_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_page_runs_status ON viz_page_runs(status)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_page_assets_lib ON viz_page_assets(library_id, version)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_page_publications_viz_page_id ON viz_page_publications(viz_page_id)`,
			`CREATE INDEX IF NOT EXISTS idx_viz_page_parameters_viz_page_id ON viz_page_parameters(viz_page_id, sort_order)`,
		}
		for _, idx := range indexes {
			if _, err := DB.Exec(idx); err != nil {
				return err
			}
		}
		return nil
	})

	// Index for per-dashboard authored assets (HDVB §6.4). The table itself is
	// created in the `tables` slice above (CREATE TABLE IF NOT EXISTS on every
	// launch); this migration records the index once.
	_ = runMigration("create_viz_page_user_assets", func() error {
		_, err := DB.Exec(`CREATE INDEX IF NOT EXISTS idx_viz_page_user_assets_page ON viz_page_user_assets(viz_page_id)`)
		return err
	})

	// Report-Bundle-Standard -> HDVB rename is a full wire break: the strict
	// manifest parser no longer accepts the legacy top-level `rbs:` key. Rewrite
	// stored dashboards' manifests so existing pages keep loading. One-time and
	// non-destructive (only the top-level key name is rewritten).
	_ = runMigration("migrate_viz_page_manifests_to_hdvb", migrateVizPageManifestsToHDVB)

	// Tags and conversation_tags tables — discussion search and organization
	_ = runMigration("create_tags", func() error {
		_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS tags (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`)
		if err != nil {
			return err
		}
		_, err = DB.Exec(`CREATE TABLE IF NOT EXISTS conversation_tags (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			conversation_id INTEGER NOT NULL,
			tag_id INTEGER NOT NULL,
			FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
			FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE,
			UNIQUE(conversation_id, tag_id)
		)`)
		return err
	})

	// Viz page tags — mirrors conversation_tags so viz pages can be organized
	// and searched the same way discussions are. Additive and idempotent.
	_ = runMigration("create_viz_page_tags", func() error {
		if _, err := DB.Exec(`CREATE TABLE IF NOT EXISTS viz_page_tags (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			tag_id INTEGER NOT NULL,
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE,
			FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE,
			UNIQUE(viz_page_id, tag_id)
		)`); err != nil {
			return err
		}
		_, err := DB.Exec(`CREATE INDEX IF NOT EXISTS idx_viz_page_tags_tag ON viz_page_tags(tag_id)`)
		return err
	})

	// Per-viz-page chat: a persistent discussion thread attached to a viz page,
	// used to talk about and change the report. Additive and idempotent.
	_ = runMigration("create_viz_page_chat", func() error {
		_, err := DB.Exec(`CREATE TABLE IF NOT EXISTS viz_page_chat_messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			viz_page_id INTEGER NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
		)`)
		if err != nil {
			return err
		}
		_, err = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_viz_page_chat_viz_page ON viz_page_chat_messages(viz_page_id, id)`)
		return err
	})

	// Diagnostic log indexes (detailed logging). The table itself is created in
	// the `tables` slice above (CREATE TABLE IF NOT EXISTS on every launch);
	// this migration records the indexes so they are created exactly once.
	_ = runMigration("create_diagnostic_log", func() error {
		indexes := []string{
			`CREATE INDEX IF NOT EXISTS idx_diagnostic_log_created ON diagnostic_log(created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_diagnostic_log_category ON diagnostic_log(category, direction)`,
		}
		for _, idx := range indexes {
			if _, err := DB.Exec(idx); err != nil {
				return err
			}
		}
		return nil
	})

	return nil
}

// runMigration executes fn exactly once. If the migration name already exists
// in schema_migrations, it is skipped. This prevents re-applying or retrying
// a migration that previously succeeded (or partially ran).
//
// IMPORTANT: fn must be non-destructive. The migration system guarantees
// at-most-once execution, but fn itself must not corrupt existing data.
func runMigration(name string, fn func() error) error {
	var existing string
	err := DB.QueryRow("SELECT name FROM schema_migrations WHERE name = ?", name).Scan(&existing)
	if err == nil {
		return nil // already applied
	}
	if err := fn(); err != nil {
		return fmt.Errorf("migration %s failed: %w", name, err)
	}
	_, err = DB.Exec("INSERT INTO schema_migrations (name) VALUES (?)", name)
	return err
}

// migrateVizPageManifestsToHDVB rewrites a legacy top-level `rbs:` manifest key
// to the HDVB `hdvb:` key in every stored dashboard. Part of the
// Report-Bundle-Standard -> HDVB rename (a full wire break: the strict parser
// no longer accepts `rbs`). Non-destructive: only the key on the top-level
// line is rewritten; every other byte of the stored YAML is preserved.
func migrateVizPageManifestsToHDVB() error {
	rows, err := DB.Query(`SELECT id, yaml_text FROM viz_pages WHERE yaml_text LIKE '%rbs:%'`)
	if err != nil {
		return err
	}
	type update struct {
		id   int64
		text string
	}
	var updates []update
	for rows.Next() {
		var id int64
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return err
		}
		if rewritten, ok := rewriteRBSKeyToHDVB(text); ok {
			updates = append(updates, update{id: id, text: rewritten})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, u := range updates {
		if _, err := DB.Exec(`UPDATE viz_pages SET yaml_text = ? WHERE id = ?`, u.text, u.id); err != nil {
			return err
		}
	}
	return nil
}

// rewriteRBSKeyToHDVB replaces an unindented top-level `rbs:` key with `hdvb:`
// in a YAML manifest, returning ok=false when no legacy key is present. It
// rewrites only the first top-level occurrence, leaving all other lines intact.
func rewriteRBSKeyToHDVB(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "rbs:") {
			lines[i] = "hdvb:" + strings.TrimPrefix(line, "rbs:")
			return strings.Join(lines, "\n"), true
		}
	}
	return text, false
}

// safeSQLIdentifier checks that a string is a valid SQL identifier to guard
// against injection in fmt.Sprintf-based ALTER TABLE and PRAGMA statements.
func safeSQLIdentifier(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '_' {
				return false
			}
		} else {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
				return false
			}
		}
	}
	return true
}

// ensureColumn adds a column if it doesn't already exist.
// NON-DESTRUCTIVE: Uses ALTER TABLE ADD COLUMN only — never touches existing data.
func ensureColumn(tableName, columnName, columnDef string) error {
	if !safeSQLIdentifier(tableName) || !safeSQLIdentifier(columnName) {
		return fmt.Errorf("invalid identifier in ensureColumn: table=%q column=%q", tableName, columnName)
	}
	exists, err := columnExists(tableName, columnName)
	if err != nil {
		return err
	}
	if !exists {
		_, err = DB.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tableName, columnName, columnDef))
		if err != nil {
			return fmt.Errorf("failed to add column %s.%s: %w", tableName, columnName, err)
		}
	}
	return nil
}

func columnExists(tableName, columnName string) (bool, error) {
	if !safeSQLIdentifier(tableName) || !safeSQLIdentifier(columnName) {
		return false, fmt.Errorf("invalid identifier in columnExists: table=%q column=%q", tableName, columnName)
	}
	rows, err := DB.Query(fmt.Sprintf("PRAGMA table_info(%s)", tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dfltValue sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, err
		}
		if name == columnName {
			return true, nil
		}
	}
	return false, nil
}

// dropColumnIfExists drops a column using SQLite's native ALTER TABLE DROP COLUMN.
//
// NON-DESTRUCTIVE: Uses only ALTER TABLE DROP COLUMN (safe since SQLite 3.35.0).
// If the SQLite engine is too old to support it, the migration is SKIPPED with
// a warning — no data is touched, no table is rebuilt, no columns are lost.
//
// Tracked via runMigration so it never attempts twice on the same column.
func dropColumnIfExists(tableName, columnName string) {
	if !safeSQLIdentifier(tableName) || !safeSQLIdentifier(columnName) {
		log.Printf("WARNING: Skipping dropColumnIfExists with invalid identifiers: table=%q column=%q", tableName, columnName)
		return
	}
	exists, err := columnExists(tableName, columnName)
	if err != nil || !exists {
		return // nothing to do
	}

	migrationName := fmt.Sprintf("drop_%s_%s", tableName, columnName)
	_ = runMigration(migrationName, func() error {
		_, err := DB.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", tableName, columnName))
		if err != nil {
			log.Printf("WARNING: Could not drop column %s.%s (likely SQLite version too old): %v", tableName, columnName, err)
			return fmt.Errorf("ALTER TABLE DROP COLUMN not supported: %w", err)
		}
		log.Printf("Dropped column %s from %s", columnName, tableName)
		return nil
	})
}
