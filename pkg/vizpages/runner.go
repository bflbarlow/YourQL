package vizpages

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"YourQL/pkg/engine"
)

// Executor runs a single read-only query with bound arguments. The data source
// is captured by the implementation; the runner never sees credentials and
// never opens a connection itself.
type Executor interface {
	Execute(ctx context.Context, sql string, args []any, timeout time.Duration) (*engine.QueryResult, error)
}

// ConnectionResolver resolves a logical connection name to the executor and
// driver placeholder style for that database (HDVB §8.9). It is the
// multi-connection seam: when set on a Runner, each query is routed to the
// executor of the connection it names, so one bundle may read from several
// databases. When nil, the Runner uses its single Executor for every query.
type ConnectionResolver interface {
	Resolve(connection string) (Executor, PlaceholderStyle, error)
}

// AssetResolver resolves declared library references to inlinable assets.
type AssetResolver interface {
	Resolve(libs []LibraryRef) ([]ResolvedAsset, error)
}

// Store persists run records. It is optional; a nil Store makes the runner
// stateless (used by builder previews).
type Store interface {
	CreateRun(ctx context.Context, rec *RunRecord) (int64, error)
	FinishRun(ctx context.Context, rec *RunRecord) error
}

// RunRecord is the persistable form of one run.
type RunRecord struct {
	ID                  int64
	VizPageID           int64
	Trigger             string
	Status              string
	BundleHash          string
	SQLText             string
	ParameterValuesJSON string
	ResultJSON          string
	ResultMetaJSON      string
	RowCount            int
	DurationMS          int
	ErrorMessage        string
	StartedAt           time.Time
	FinishedAt          time.Time
}

// QueryMeta records per-query execution metadata.
type QueryMeta struct {
	Name      string `json:"name"`
	RowCount  int    `json:"row_count"`
	Duration  int    `json:"duration_ms"`
	Truncated bool   `json:"truncated"`
	Error     string `json:"error,omitempty"`
}

// RunOptions parameterizes a run.
type RunOptions struct {
	PageID  int64
	Trigger string
	Params  map[string]string
	Theme   string // resolved light|dark
	Nonce   string
	Style   PlaceholderStyle // driver placeholder syntax
	// Connection and Dialect are the host-resolved logical connection name and
	// dialect for the bundle's default connection. They are stamped into the
	// HDVB/1 manifest used for the bundle hash (§3.5) so the run-time hash agrees
	// with the exported bundle. Empty means "use the manifest's effective
	// connection/dialect".
	Connection string
	Dialect    string
	// UserAssets are the page's authored assets (HDVB §6.4), loaded by the host
	// and inlined at assemble time. They are also inputs to the HDVB/1 hash.
	UserAssets []UserAsset
	// Datasources are the sanitized connection descriptors (§4.7) the host
	// auto-emits for the bound data source. They are stamped into the same
	// manifest the exporter writes so the run-time and export-time hashes agree.
	Datasources []DataSourceSpec
}

// RunError is a categorized run failure.
type RunError struct {
	Category string `json:"category"`
	Message  string `json:"message"`
}

func (e *RunError) Error() string { return e.Category + ": " + e.Message }

// Result is the outcome of a run. On a partial failure, Status is "error" but
// Payload and Document still carry the queries that succeeded.
type Result struct {
	RunID      int64
	Status     string
	BundleHash string
	Document   string
	Payload    *Payload
	QueryMeta  []QueryMeta
	RowCount   int
	DurationMS int
	Err        *RunError
}

// Runner orchestrates a viz page run over an Executor, an optional Store, and
// an optional AssetResolver. It contains no LLM call, no database connection,
// and no driver dispatch of its own.
type Runner struct {
	Executor Executor
	// Connections, when non-nil, routes each query to the executor of the
	// logical connection the query names (HDVB §8.9). When nil, Executor runs
	// every query.
	Connections ConnectionResolver
	Store       Store
	Assets      AssetResolver
	Now         func() time.Time
}

// Run validates the bundle, binds parameters, executes each query through the
// Executor, builds the payload, resolves assets, assembles the document, and
// (when a Store is set) persists the run. Validation failures are returned as
// an error before any query executes.
func (r *Runner) Run(ctx context.Context, b *Bundle, opts RunOptions, validateOpts ValidateOptions) (*Result, error) {
	if r.Executor == nil {
		return nil, errors.New("vizpages: runner has no executor")
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	start := r.Now()

	if errs := Validate(b, validateOpts); errs.HasErrors() {
		return &Result{
			Status: "error",
			Err:    &RunError{Category: "invalid_bundle", Message: errs.Error()},
		}, errs
	}

	bundleHash := b.Hash()

	// The UI sends one value map containing both query parameters and report
	// filters; split them by the manifest's declarations. Filters are delivered
	// to the page for client-side filtering and are never bound into SQL.
	sqlParams, filterValues := SplitValues(b.Manifest, opts.Params)

	results := map[string]*engine.QueryResult{}
	truncated := map[string]bool{}
	var metas []QueryMeta
	var firstErr *RunError

	for _, q := range b.Queries {
		// Resolve the query's connection (HDVB §8.9): a bundle may route each
		// query to a different database, so the executor and the driver's
		// placeholder style are chosen per query.
		exec := r.Executor
		style := opts.Style
		if r.Connections != nil {
			e, s, rerr := r.Connections.Resolve(b.Manifest.EffectiveQueryConnection(q.Name))
			if rerr != nil {
				if firstErr == nil {
					firstErr = &RunError{Category: "source_unavailable", Message: SanitizeError(rerr.Error())}
				}
				metas = append(metas, QueryMeta{Name: q.Name, Error: SanitizeError(rerr.Error())})
				continue
			}
			exec, style = e, s
		}

		declared := EffectiveQueryParams(b.Manifest, q.Name)
		boundSQL, args, err := Bind(q.SQL, style, declared, sqlParams)
		if err != nil {
			cat := "invalid_parameter"
			if strings.Contains(err.Error(), "missing required") {
				cat = "missing_parameter"
			}
			if firstErr == nil {
				firstErr = &RunError{Category: cat, Message: err.Error()}
			}
			metas = append(metas, QueryMeta{Name: q.Name, Error: err.Error()})
			continue
		}

		qStart := r.Now()
		qr, err := exec.Execute(ctx, boundSQL, args, time.Duration(q.TimeoutSeconds)*time.Second)
		qDur := int(r.Now().Sub(qStart).Milliseconds())
		if err != nil {
			if ctx.Err() != nil {
				return r.finishCancelled(b, opts, bundleHash, start, results, truncated, metas, q.Name)
			}
			cat := ClassifyRunError(err)
			if firstErr == nil {
				firstErr = &RunError{Category: cat, Message: SanitizeError(err.Error())}
			}
			metas = append(metas, QueryMeta{Name: q.Name, Duration: qDur, Error: SanitizeError(err.Error())})
			continue
		}

		trunc := false
		if qr.RowCount > q.MaxRows {
			qr.Rows = qr.Rows[:q.MaxRows]
			qr.RowCount = q.MaxRows
			trunc = true
		} else if qr.RowCount >= q.MaxRows && q.MaxRows > 0 {
			trunc = true
		}
		results[q.Name] = qr
		truncated[q.Name] = trunc
		metas = append(metas, QueryMeta{Name: q.Name, RowCount: qr.RowCount, Duration: qDur, Truncated: trunc})
	}

	// Build the payload even on partial failure so the Page view still renders.
	totalRows := 0
	for _, qr := range results {
		if qr != nil {
			totalRows += qr.RowCount
		}
	}
	durMS := int(r.Now().Sub(start).Milliseconds())
	runInfo := RunInfo{StartedAt: start.UTC().Format(time.RFC3339), DurationMS: durMS, RowCount: totalRows}

	// Resolve assets up front: they are content-addressed inputs to the HDVB/1
	// bundle hash (§3.5), and the same slice is reused for assembly. A failure
	// still degrades to the Page view (not a hard run error), as before.
	var assets []ResolvedAsset
	var assetErr error
	if r.Assets != nil {
		assets, assetErr = r.Assets.Resolve(b.Manifest.Libraries)
	}

	// HDVB/1 bundle hash over manifest + entry + query files + resolved assets.
	// The manifest is rendered with the host-resolved connection/dialect so this
	// hash equals the one the exporter records in the same bundle.
	if len(opts.Datasources) > 0 {
		b.Manifest.Datasources = opts.Datasources
	}
	hdvbManifest, _ := BuildHDVBManifestYAML(b.Manifest, opts.Connection, opts.Dialect)
	hdvbHash := BundleHashFiles(b.HDVBFileSet(hdvbManifest, assets, opts.UserAssets))

	page := PageInfo{ID: opts.PageID, Name: b.Manifest.Name, Description: b.Manifest.Description}
	// Collect per-query failures so the payload carries `error` for each failed
	// query (HDVB §7): a partial run must be representable to the page.
	errs := map[string]string{}
	for _, m := range metas {
		if m.Error != "" {
			errs[m.Name] = m.Error
		}
	}
	payload := BuildPayload(page, bundleHash, hdvbHash, sqlParams, filterValues, opts.Theme, runInfo, results, truncated, errs)

	res := &Result{
		Status:     "success",
		BundleHash: bundleHash,
		Payload:    payload,
		QueryMeta:  metas,
		RowCount:   totalRows,
		DurationMS: durMS,
	}

	// Assemble the document from the assets resolved above. An asset failure
	// degrades to the Page view; it is not a hard error for the run.
	if r.Assets != nil {
		if assetErr != nil {
			res.Err = &RunError{Category: "asset_unavailable", Message: SanitizeError(assetErr.Error())}
			res.Status = "error"
		} else {
			doc, err := Assemble(b, payload, assets, AssembleOptions{
				Nonce:      opts.Nonce,
				Theme:      opts.Theme,
				Height:     b.Manifest.Render.Height,
				UserAssets: opts.UserAssets,
			})
			if err != nil {
				res.Err = &RunError{Category: "asset_unavailable", Message: SanitizeError(err.Error())}
				res.Status = "error"
			} else {
				res.Document = doc
			}
		}
	} else {
		doc, err := Assemble(b, payload, nil, AssembleOptions{Nonce: opts.Nonce, Theme: opts.Theme, Height: b.Manifest.Render.Height, UserAssets: opts.UserAssets})
		if err == nil {
			res.Document = doc
		}
	}

	if firstErr != nil {
		res.Err = firstErr
		res.Status = "error"
	}

	// Persist the run.
	if r.Store != nil && opts.PageID > 0 {
		rec := r.buildRecord(b, opts, res, bundleHash, start)
		id, err := r.Store.CreateRun(ctx, rec)
		if err == nil {
			rec.ID = id
			res.RunID = id
			_ = r.Store.FinishRun(ctx, rec)
		}
	}

	return res, nil
}

func (r *Runner) finishCancelled(b *Bundle, opts RunOptions, hash string, start time.Time, results map[string]*engine.QueryResult, truncated map[string]bool, metas []QueryMeta, currentQuery string) (*Result, error) {
	res := &Result{
		Status:     "cancelled",
		BundleHash: hash,
		QueryMeta:  metas,
		Err:        &RunError{Category: "cancelled", Message: "run cancelled"},
	}
	if r.Store != nil && opts.PageID > 0 {
		rec := r.buildRecord(b, opts, res, hash, start)
		if id, err := r.Store.CreateRun(context.Background(), rec); err == nil {
			rec.ID = id
			res.RunID = id
			_ = r.Store.FinishRun(context.Background(), rec)
		}
	}
	return res, nil
}

func (r *Runner) buildRecord(b *Bundle, opts RunOptions, res *Result, hash string, start time.Time) *RunRecord {
	paramJSON, _ := json.Marshal(opts.Params)
	var resultJSON, metaJSON string
	if res.Payload != nil {
		if raw, err := json.Marshal(res.Payload); err == nil {
			resultJSON = string(raw)
		}
	}
	if raw, err := json.Marshal(res.QueryMeta); err == nil {
		metaJSON = string(raw)
	}
	errMsg := ""
	if res.Err != nil {
		errMsg = res.Err.Message
	}
	return &RunRecord{
		VizPageID:           opts.PageID,
		Trigger:             opts.Trigger,
		Status:              res.Status,
		BundleHash:          hash,
		SQLText:             b.SQLText,
		ParameterValuesJSON: string(paramJSON),
		ResultJSON:          resultJSON,
		ResultMetaJSON:      metaJSON,
		RowCount:            res.RowCount,
		DurationMS:          res.DurationMS,
		ErrorMessage:        errMsg,
		StartedAt:           start,
		FinishedAt:          r.Now(),
	}
}

// ClassifyRunError maps an execution error to the viz page error taxonomy.
func ClassifyRunError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "context deadline") || strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out"):
		return "timeout"
	case strings.Contains(msg, "only select statements") || strings.Contains(msg, "query blocked"):
		return "read_only_violation"
	case strings.Contains(msg, "connection") || strings.Contains(msg, "dial") || strings.Contains(msg, "no such host") || strings.Contains(msg, "refused"):
		return "source_unavailable"
	default:
		return "query_error"
	}
}

var credRe = regexp.MustCompile(`(://[^:@]+):[^@]+@`)
var credRe2 = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9]*):[^@\s]+@`)

// SanitizeError strips credentials from an error message before it is stored
// or shown. It mirrors the services-layer sanitizer but stays dependency-free.
func SanitizeError(msg string) string {
	if msg == "" {
		return ""
	}
	// user:password@host → user:***@host
	out := credRe.ReplaceAllString(msg, "$1:***@")
	out = credRe2.ReplaceAllString(out, "$1:***@")
	return out
}
