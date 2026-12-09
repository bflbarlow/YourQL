package services

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"YourQL/pkg/models"
)

// Detailed (forensic) logging. When enabled via Settings → Diagnostic Logging,
// every LLM request/response (raw JSON), every data-source query and its result
// data, and every Viz Page builder round are written to the diagnostic_log
// table in the app's SQLite database.
//
// Design notes:
//   - Writing is ASYNC. DiagLog only enqueues onto a buffered channel; a single
//     background goroutine drains it into models.DB. This guarantees logging can
//     never block (or deadlock) a caller that holds the DB's single connection.
//   - The enabled flag is an atomic bool so the hot path (every HTTP request and
//     every query) is a single lock-free load when logging is off.
//   - Payloads are capped so a giant response can't balloon the database.

const (
	// DiagCategoryLLM is raw HTTP traffic to/from an LLM provider.
	DiagCategoryLLM = "llm"
	// DiagCategoryDataSource is a query sent to (and data returned from) a
	// user's external data source.
	DiagCategoryDataSource = "datasource"
	// DiagCategoryVizPage is Viz Page builder activity.
	DiagCategoryVizPage = "vizpage"
	// DiagCategoryApp is general application-level events.
	DiagCategoryApp = "app"
)

const (
	diagQueueSize  = 8192
	diagMaxPayload = 4 << 20 // 4 MiB per record
)

var (
	diagEnabled atomic.Bool
	diagDropped atomic.Int64
	diagQueue   chan diagRecord
	diagOnce    sync.Once
)

type diagRecord struct {
	CreatedAt      time.Time
	Category       string
	Direction      string
	Summary        string
	Payload        string
	DurationMs     int64
	Error          string
	ConversationID uint
}

const diagSettingKey = "detailed_logging_enabled"

// DiagnosticLoggingEnabled reports whether detailed logging is currently on.
// Safe and cheap to call on hot paths.
func DiagnosticLoggingEnabled() bool { return diagEnabled.Load() }

// InitDiagnosticLogging loads the persisted flag at startup and starts the
// background writer when enabled.
func InitDiagnosticLogging() {
	if v, err := GetAppSetting(diagSettingKey); err == nil {
		diagEnabled.Store(v == "true")
	}
	if diagEnabled.Load() {
		ensureDiagWriter()
	}
}

// SetDiagnosticLoggingEnabled turns detailed logging on/off and persists the
// choice. Takes effect immediately (no restart required).
func SetDiagnosticLoggingEnabled(enabled bool) error {
	diagEnabled.Store(enabled)
	if enabled {
		ensureDiagWriter()
	}
	v := "false"
	if enabled {
		v = "true"
	}
	return SetAppSetting(diagSettingKey, v)
}

func ensureDiagWriter() {
	diagOnce.Do(func() {
		diagQueue = make(chan diagRecord, diagQueueSize)
		go diagWriter()
	})
}

// DiagnosticLog enqueues a single record. It never blocks: if the queue is full
// the record is dropped and counted. No-op when logging is disabled.
func DiagnosticLog(category, direction, summary, payload string, durationMs int64, errMsg string, conversationID uint) {
	if !diagEnabled.Load() {
		return
	}
	ensureDiagWriter()
	rec := diagRecord{
		CreatedAt:      time.Now(),
		Category:       category,
		Direction:      direction,
		Summary:        truncateForDiag(redactCredentialsForDiag(summary), 4000),
		Payload:        truncateForDiag(redactCredentialsForDiag(payload), diagMaxPayload),
		DurationMs:     durationMs,
		Error:          truncateForDiag(redactCredentialsForDiag(errMsg), 8000),
		ConversationID: conversationID,
	}
	select {
	case diagQueue <- rec:
	default:
		diagDropped.Add(1)
	}
}

func truncateForDiag(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + fmt.Sprintf("\n…[truncated: %d of %d bytes]", max, len(s))
}

// credentialRedactors are applied, in order, to every diagnostic-log field
// before it is stored. They match high-confidence secret *shapes* only — never
// bare words like "key" (which appear in ordinary column names such as
// "monkey" or "token_count") — so forensic data is preserved while API keys,
// bearer tokens, and passwords are never written to diagnostic_log
// (AGENT_READ_FIRST.md §3.5; see also YOURQL_ONLINE_LOCAL_LOGIN.md §9).
type credentialRedactor struct {
	re   *regexp.Regexp
	repl string
}

var credentialRedactors = []credentialRedactor{
	// Authorization: Bearer <token>, and bare "Bearer <token>".
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-]{8,}`), "[REDACTED]"},
	// JSON string values under credential-ish keys (exact key names only).
	{regexp.MustCompile(`(?i)("(?:api[_-]?key|apikey|x-api-key|access[_-]?token|refresh[_-]?token|client[_-]?secret|secret|password|authorization|auth[_-]?token|token)"\s*:\s*")[^"]*(")`), "$1[REDACTED]$2"},
	// URL query parameters that carry secrets.
	{regexp.MustCompile(`(?i)([?&](?:key|api[_-]?key|apikey|access[_-]?token|refresh[_-]?token|token|secret|password)=)[^&\s"\\]+`), "$1[REDACTED]"},
	// OAuth form-encoded grant secrets (application/x-www-form-urlencoded):
	// code=, code_verifier=, code_challenge=. The bare values have no known
	// prefix, so match the parameter name at the start or after &/? only.
	{regexp.MustCompile(`(?i)((?:^|[&?])(?:code|code_verifier|code_challenge)=)[A-Za-z0-9._~\-]{16,}`), "$1[REDACTED]"},
	// A raw Authorization header line.
	{regexp.MustCompile(`(?i)(authorization\s*[:=]\s*)(?:bearer\s+)?\S+`), "$1[REDACTED]"},
	// Known token prefixes.
	{regexp.MustCompile(`sk-[A-Za-z0-9_\-]{16,}`), "[REDACTED]"},
	{regexp.MustCompile(`yql_[A-Za-z0-9_]+`), "[REDACTED]"},
	{regexp.MustCompile(`yqr_[A-Za-z0-9_]+`), "[REDACTED]"},
	{regexp.MustCompile(`AIza[0-9A-Za-z_\-]{30,}`), "[REDACTED]"},
	{regexp.MustCompile(`ghp_[A-Za-z0-9]{30,}`), "[REDACTED]"},
	{regexp.MustCompile(`github_pat_[A-Za-z0-9_]{30,}`), "[REDACTED]"},
	{regexp.MustCompile(`AKIA[0-9A-Z]{16}`), "[REDACTED]"},
	{regexp.MustCompile(`xox[baprs]-[A-Za-z0-9\-]{10,}`), "[REDACTED]"},
}

// redactCredentialsForDiag scrubs high-confidence credential shapes from a
// string before it is stored in the diagnostic log. Ordinary data is
// preserved; only secrets are removed.
func redactCredentialsForDiag(s string) string {
	if s == "" {
		return s
	}
	for _, r := range credentialRedactors {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// diagWriter drains the queue into SQLite. Runs for the life of the process.
func diagWriter() {
	for rec := range diagQueue {
		if models.DB == nil {
			continue
		}
		_, err := models.DB.Exec(
			`INSERT INTO diagnostic_log
				(created_at, category, direction, summary, payload, duration_ms, error, conversation_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.CreatedAt.UTC().Format(time.RFC3339Nano),
			rec.Category, rec.Direction, rec.Summary, rec.Payload,
			rec.DurationMs, rec.Error, rec.ConversationID,
		)
		if err != nil {
			// Never recurse into the diagnostic logger here (that could loop),
			// and never block the writer on a bad DB state.
			continue
		}
	}
}

// ClearDiagnosticLog deletes all diagnostic log rows.
func ClearDiagnosticLog() error {
	if models.DB == nil {
		return nil
	}
	_, err := models.DB.Exec("DELETE FROM diagnostic_log")
	return err
}

// DiagnosticLogCount returns the number of rows currently stored.
func DiagnosticLogCount() (int64, error) {
	if models.DB == nil {
		return 0, nil
	}
	var n int64
	err := models.DB.QueryRow("SELECT COUNT(*) FROM diagnostic_log").Scan(&n)
	return n, err
}

// DiagnosticLogDump returns every stored record as newline-delimited JSON
// (one object per line), newest row ordering by insertion id. The int is the
// number of records. Complete and machine-readable — nothing is summarised.
func DiagnosticLogDump() (string, int, error) {
	if models.DB == nil {
		return "", 0, nil
	}
	rows, err := models.DB.Query(
		`SELECT id, created_at, category, direction, summary, payload, duration_ms, error, conversation_id
		 FROM diagnostic_log ORDER BY id`)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()

	var sb strings.Builder
	n := 0
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	for rows.Next() {
		var (
			id           int64
			createdAt    string
			category     string
			direction    string
			summary      string
			payload      string
			durationMs   int64
			errMsg       string
			conversation uint
		)
		if err := rows.Scan(&id, &createdAt, &category, &direction, &summary, &payload, &durationMs, &errMsg, &conversation); err != nil {
			return "", n, err
		}
		rec := map[string]any{
			"id":              id,
			"created_at":      createdAt,
			"category":        category,
			"direction":       direction,
			"summary":         summary,
			"payload":         payload,
			"duration_ms":     durationMs,
			"error":           errMsg,
			"conversation_id": conversation,
		}
		if err := enc.Encode(rec); err != nil {
			return "", n, err
		}
		n++
	}
	return sb.String(), n, rows.Err()
}
