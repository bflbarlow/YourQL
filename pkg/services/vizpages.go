package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"YourQL/pkg/engine"
	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// VizPageInput carries the three canonical artifacts for create/update.
type VizPageInput struct {
	YAMLText      string `json:"yaml_text"`
	SQLText       string `json:"sql_text"`
	HTMLText      string `json:"html_text"`
	LLMProviderID *int64 `json:"llm_provider_id,omitempty"`
	// Prompt is the natural-language brief that authored the dashboard. It is
	// stored for display only. On update an empty string leaves the stored
	// prompt untouched (so chat edits never clobber the original brief).
	Prompt string `json:"prompt,omitempty"`
}

// VizPageRefreshResult is returned to the frontend after a refresh.
type VizPageRefreshResult struct {
	VizPageID  int64                `json:"viz_page_id"`
	RunID      int64                `json:"run_id"`
	Status     string               `json:"status"`
	BundleHash string               `json:"bundle_hash"`
	Document   string               `json:"document"`
	Nonce      string               `json:"nonce"`
	Payload    *vizpages.Payload    `json:"payload"`
	QueryMeta  []vizpages.QueryMeta `json:"query_meta"`
	RowCount   int                  `json:"row_count"`
	DurationMS int                  `json:"duration_ms"`
	Error      *vizpages.RunError   `json:"error,omitempty"`
}

// ---------------- Executor / Store adapters ----------------

// vizPageExecutor executes queries through the single read-only choke point.
type vizPageExecutor struct {
	conn *models.DataSource
}

func (e *vizPageExecutor) Execute(ctx context.Context, sqlQuery string, args []any, timeout time.Duration) (*engine.QueryResult, error) {
	type outcome struct {
		r   *engine.QueryResult
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		r, err := ExecuteSQLWithParams(e.conn, sqlQuery, args, false)
		ch <- outcome{r, err}
	}()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(timeout):
		return nil, fmt.Errorf("query timed out after %s", timeout)
	case out := <-ch:
		return out.r, out.err
	}
}

// vizPageStore persists run records.
type vizPageStore struct{}

func (s *vizPageStore) CreateRun(ctx context.Context, rec *vizpages.RunRecord) (int64, error) {
	var resultJSON, metaJSON any
	if rec.ResultJSON != "" {
		resultJSON = rec.ResultJSON
	}
	if rec.ResultMetaJSON != "" {
		metaJSON = rec.ResultMetaJSON
	}
	var errMsg any
	if rec.ErrorMessage != "" {
		errMsg = rec.ErrorMessage
	}
	res, err := models.DB.Exec(
		`INSERT INTO viz_page_runs
		 (viz_page_id, trigger, status, bundle_hash, sql_text, parameter_values_json, result_json, result_meta_json,
		  row_count, duration_ms, error_message, started_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.VizPageID, rec.Trigger, rec.Status, rec.BundleHash, rec.SQLText, rec.ParameterValuesJSON,
		resultJSON, metaJSON, rec.RowCount, rec.DurationMS, errMsg, rec.StartedAt, rec.FinishedAt,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *vizPageStore) FinishRun(ctx context.Context, rec *vizpages.RunRecord) error {
	if rec.ID == 0 {
		return nil
	}
	var resultJSON, metaJSON, errMsg any
	if rec.ResultJSON != "" {
		resultJSON = rec.ResultJSON
	}
	if rec.ResultMetaJSON != "" {
		metaJSON = rec.ResultMetaJSON
	}
	if rec.ErrorMessage != "" {
		errMsg = rec.ErrorMessage
	}
	_, err := models.DB.Exec(
		`UPDATE viz_page_runs SET status = ?, result_json = ?, result_meta_json = ?, row_count = ?,
		 duration_ms = ?, error_message = ?, finished_at = ? WHERE id = ?`,
		rec.Status, resultJSON, metaJSON, rec.RowCount, rec.DurationMS, errMsg, rec.FinishedAt, rec.ID,
	)
	return err
}

// vizPagePlaceholderStyle maps a data source type to the driver placeholder syntax.
func vizPagePlaceholderStyle(dbType string) vizpages.PlaceholderStyle {
	switch dbType {
	case "postgresql", "postgres", "pgx", "redshift":
		return vizpages.StyleDollar
	case "sqlserver", "mssql", "bigquery":
		return vizpages.StyleAt
	default:
		return vizpages.StyleQuestion
	}
}

// ---------------- CRUD ----------------

func vizPageValidateOptions() vizpages.ValidateOptions {
	return vizpages.ValidateOptions{
		AllowedLibraries: VizPageRegistryAllowlist(),
		DataSourceActive: func(id int64) (bool, bool) {
			var active bool
			err := models.DB.QueryRow("SELECT is_active FROM data_sources WHERE id = ?", id).Scan(&active)
			if err != nil {
				return false, false
			}
			return true, active
		},
		ConnectionExists: func(name string) bool {
			if models.DB == nil {
				return true
			}
			catalog, err := LoadConnectionCatalog()
			if err != nil {
				return true // fail open: never block a build on a catalog read error
			}
			_, ok := catalog[connectionKey(name)]
			return ok
		},
	}
}

// CreateVizPage parses, validates, and persists a new viz page.
func CreateVizPage(input VizPageInput) (*models.VizPage, error) {
	bundle, err := vizpages.ParseBundle(input.YAMLText, input.SQLText, input.HTMLText)
	if err != nil {
		return nil, err
	}
	if errs := vizpages.Validate(bundle, vizPageValidateOptions()); errs.HasErrors() {
		return nil, errs
	}
	m := bundle.Manifest
	manifestJSON, _ := json.Marshal(m)
	hash := bundle.Hash()

	var llm any
	if input.LLMProviderID != nil {
		llm = *input.LLMProviderID
	}

	res, err := models.DB.Exec(
		`INSERT INTO viz_pages
		 (name, description, prompt, data_source_id, yaml_text, sql_text, html_text, manifest_json, bundle_hash,
		  query_count, library_ids, llm_provider_id, refresh_mode, refresh_interval_seconds)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Name, m.Description, input.Prompt, m.DataSourceID, input.YAMLText, input.SQLText, input.HTMLText,
		string(manifestJSON), hash, len(bundle.Queries), bundle.LibraryIDs(), llm,
		m.Refresh.Mode, m.Refresh.IntervalSeconds,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create viz page: %w", err)
	}
	id, _ := res.LastInsertId()
	if err := rewriteVizPageParameters(id, m); err != nil {
		return nil, err
	}
	// Seed the operative tag set from the manifest. On later saves the UI's tag
	// set is authoritative, so an edit never silently wipes user-added tags.
	if err := SetVizPageTags(id, m.Tags); err != nil {
		return nil, err
	}
	return GetVizPage(id)
}

// UpdateVizPage parses, validates, and updates an existing viz page, bumping
// the optimistic-concurrency version.
func UpdateVizPage(id int64, input VizPageInput) (*models.VizPage, error) {
	bundle, err := vizpages.ParseBundle(input.YAMLText, input.SQLText, input.HTMLText)
	if err != nil {
		return nil, err
	}
	if errs := vizpages.Validate(bundle, vizPageValidateOptions()); errs.HasErrors() {
		return nil, errs
	}
	m := bundle.Manifest
	manifestJSON, _ := json.Marshal(m)
	hash := bundle.Hash()

	_, err = models.DB.Exec(
		`UPDATE viz_pages SET name = ?, description = ?, data_source_id = ?, yaml_text = ?, sql_text = ?, html_text = ?,
		 manifest_json = ?, bundle_hash = ?, query_count = ?, library_ids = ?, refresh_mode = ?,
		 refresh_interval_seconds = ?, prompt = COALESCE(NULLIF(?, ''), prompt), version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status != 'deleted'`,
		m.Name, m.Description, m.DataSourceID, input.YAMLText, input.SQLText, input.HTMLText,
		string(manifestJSON), hash, len(bundle.Queries), bundle.LibraryIDs(), m.Refresh.Mode,
		m.Refresh.IntervalSeconds, input.Prompt, id,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update viz page: %w", err)
	}
	if err := rewriteVizPageParameters(id, m); err != nil {
		return nil, err
	}
	return GetVizPage(id)
}

// DuplicateVizPage creates an independent copy of a dashboard: a new row with
// the same artifacts (YAML/SQL/HTML/manifest), the same data-source and model
// bindings, the same tags, and the same parameters. It is the "preserve and
// branch" operation — keep the working dashboard untouched and iterate on the
// copy.
//
// The copy starts as a clean, *unpinned* active dashboard at version 1 with a
// fresh chat thread: only the artifact bundle is carried over, never the
// authoring conversation, which belongs to the original. To make the copy
// render immediately, the most recent successful run is cloned too — but only
// when its bundle hash still matches the page (a stale payload would be
// rejected by GetVizPageDocument anyway).
func DuplicateVizPage(id int64) (*models.VizPage, error) {
	src, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}

	res, err := models.DB.Exec(
		`INSERT INTO viz_pages
		 (name, description, prompt, data_source_id, yaml_text, sql_text, html_text, manifest_json, bundle_hash,
		  query_count, library_ids, llm_provider_id, refresh_mode, refresh_interval_seconds)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uniqueCopyName(src.Name), src.Description, src.Prompt, src.DataSourceID,
		src.YAMLText, src.SQLText, src.HTMLText, src.ManifestJSON, src.BundleHash,
		src.QueryCount, src.LibraryIDs, src.LLMProviderID, src.RefreshMode, src.RefreshIntervalSeconds,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to duplicate viz page: %w", err)
	}
	newID, _ := res.LastInsertId()

	// Anything that fails from here leaves a half-built copy, so remove it
	// rather than returning a partially-populated dashboard. (The child deletes
	// are explicit because FK enforcement depends on the connection pragma.)
	cleanup := func() {
		_, _ = models.DB.Exec("DELETE FROM viz_page_parameters WHERE viz_page_id = ?", newID)
		_, _ = models.DB.Exec("DELETE FROM viz_page_tags WHERE viz_page_id = ?", newID)
		_, _ = models.DB.Exec("DELETE FROM viz_page_runs WHERE viz_page_id = ?", newID)
		_, _ = models.DB.Exec("DELETE FROM viz_pages WHERE id = ?", newID)
	}

	// Parameters are derived from the manifest; rebuild the index for the copy
	// from the copied manifest rather than trusting the source's index rows.
	var m vizpages.Manifest
	if err := json.Unmarshal([]byte(src.ManifestJSON), &m); err == nil {
		if err := rewriteVizPageParameters(newID, &m); err != nil {
			cleanup()
			return nil, err
		}
	}
	if err := SetVizPageTags(newID, src.Tags); err != nil {
		cleanup()
		return nil, err
	}

	cloneLastSuccessfulRun(newID, id, src.BundleHash)

	return GetVizPage(newID)
}

// copySuffixRE matches the " (copy)" / " (copy 2)" suffix added by
// DuplicateVizPage, so duplicating a copy names it after the original root
// instead of producing "X (copy) (copy)".
var copySuffixRE = regexp.MustCompile(` \(copy(?: \d+)?\)$`)

// uniqueCopyName derives a free "<name> (copy)" / "<name> (copy N)" for a
// duplicated dashboard.
func uniqueCopyName(name string) string {
	root := strings.TrimSpace(copySuffixRE.ReplaceAllString(strings.TrimSpace(name), ""))
	if root == "" {
		root = "Dashboard"
	}
	candidate := root + " (copy)"
	for n := 2; vizPageNameExists(candidate); n++ {
		candidate = fmt.Sprintf("%s (copy %d)", root, n)
	}
	return candidate
}

func vizPageNameExists(name string) bool {
	var n int
	if err := models.DB.QueryRow(
		"SELECT COUNT(*) FROM viz_pages WHERE name = ? AND status != 'deleted'", name).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// cloneLastSuccessfulRun copies a page's most recent successful run (including
// its payload) onto a duplicate so the copy renders without a re-run, and
// mirrors the last-run metadata. It is a no-op when the page has no successful
// run, or when that run's bundle hash no longer matches (a stale result the
// document assembler would refuse anyway).
func cloneLastSuccessfulRun(dstID, srcID int64, bundleHash string) {
	if bundleHash == "" {
		return
	}
	var runID int64
	if err := models.DB.QueryRow(
		`SELECT id FROM viz_page_runs
		 WHERE viz_page_id = ? AND status = 'success' AND result_json IS NOT NULL AND bundle_hash = ?
		 ORDER BY created_at DESC, id DESC LIMIT 1`, srcID, bundleHash).Scan(&runID); err != nil {
		return // no matching successful run — the copy simply starts unrun
	}
	res, err := models.DB.Exec(
		`INSERT INTO viz_page_runs
		 (viz_page_id, trigger, status, bundle_hash, sql_text, parameter_values_json, result_json, result_meta_json,
		  row_count, duration_ms, error_message, started_at, finished_at)
		 SELECT ?, 'builder', status, bundle_hash, sql_text, parameter_values_json, result_json, result_meta_json,
		  row_count, duration_ms, error_message, started_at, finished_at
		 FROM viz_page_runs WHERE id = ?`, dstID, runID)
	if err != nil {
		return
	}
	newRunID, _ := res.LastInsertId()
	_, _ = models.DB.Exec(
		`UPDATE viz_pages SET last_run_id = ?, last_run_at = CURRENT_TIMESTAMP, last_run_status = 'success',
		 last_run_error = NULL,
		 last_run_duration_ms = (SELECT duration_ms FROM viz_page_runs WHERE id = ?),
		 last_row_count = (SELECT row_count FROM viz_page_runs WHERE id = ?)
		 WHERE id = ?`, newRunID, newRunID, newRunID, dstID)
}

func rewriteVizPageParameters(vizPageID int64, m *vizpages.Manifest) error {
	if _, err := models.DB.Exec("DELETE FROM viz_page_parameters WHERE viz_page_id = ?", vizPageID); err != nil {
		return err
	}
	seen := map[string]bool{}
	order := 0
	insert := func(p vizpages.ParameterSpec) error {
		if p.Name == "" || seen[p.Name] {
			return nil
		}
		seen[p.Name] = true
		var optionsJSON any
		if len(p.Options) > 0 {
			raw, _ := json.Marshal(p.Options)
			optionsJSON = string(raw)
		}
		var def any
		if p.Default != "" {
			def = p.Default
		}
		_, err := models.DB.Exec(
			`INSERT INTO viz_page_parameters (viz_page_id, name, type, label, default_value, required, options_json, sort_order)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			vizPageID, p.Name, p.Type, p.Label, def, boolToInt(p.Required), optionsJSON, order,
		)
		order++
		return err
	}
	for _, p := range m.Parameters {
		if err := insert(p); err != nil {
			return err
		}
	}
	for _, q := range m.Queries {
		for _, p := range q.Parameters {
			if err := insert(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// GetVizPage loads a viz page row by id.
func GetVizPage(id int64) (*models.VizPage, error) {
	vp, err := scanVizPage(models.DB.QueryRow(
		`SELECT id, name, description, prompt, data_source_id, yaml_text, sql_text, html_text, manifest_json, bundle_hash,
		 query_count, library_ids, llm_provider_id, refresh_mode, refresh_interval_seconds,
		 last_run_id, last_run_at, last_run_status, last_run_error, last_run_duration_ms, last_row_count,
		 pinned, status, version, created_at, updated_at, deleted_at
		 FROM viz_pages WHERE id = ? AND status != 'deleted' LIMIT 1`, id))
	if err != nil {
		return nil, err
	}
	if vp.Tags, err = GetTagsForVizPage(id); err != nil {
		return nil, err
	}
	return vp, nil
}

// ListVizPages returns active/archived viz pages, newest first.
func ListVizPages(includeArchived bool) ([]*models.VizPage, error) {
	// The list intentionally omits the large artifact texts (yaml/sql/html) so
	// the query stays light; the detail view loads them via GetVizPage.
	const listCols = `id, name, description, prompt, data_source_id, '' AS yaml_text, '' AS sql_text, '' AS html_text, manifest_json, bundle_hash,
		 query_count, library_ids, llm_provider_id, refresh_mode, refresh_interval_seconds,
		 last_run_id, last_run_at, last_run_status, last_run_error, last_run_duration_ms, last_row_count,
		 pinned, status, version, created_at, updated_at, deleted_at`
	q := "SELECT " + listCols + " FROM viz_pages WHERE status = 'active'"
	if includeArchived {
		q = "SELECT " + listCols + " FROM viz_pages WHERE status != 'deleted'"
	}
	q += " ORDER BY pinned DESC, updated_at DESC"
	rows, err := models.DB.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*models.VizPage
	for rows.Next() {
		vp, err := scanVizPageRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, vp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if tags, err := vizPageTagsByID(); err == nil {
		for _, vp := range out {
			if t, ok := tags[vp.ID]; ok {
				vp.Tags = t
			}
		}
	}
	return out, nil
}

// DeleteVizPage soft-deletes a viz page.
func DeleteVizPage(id int64) error {
	_, err := models.DB.Exec("UPDATE viz_pages SET status = 'deleted', deleted_at = CURRENT_TIMESTAMP WHERE id = ?", id)
	return err
}

// SetVizPagePinned toggles the pinned flag.
func SetVizPagePinned(id int64, pinned bool) error {
	_, err := models.DB.Exec("UPDATE viz_pages SET pinned = ? WHERE id = ?", boolToInt(pinned), id)
	return err
}

// SetVizPageStatus sets a viz page's status (active or archived).
func SetVizPageStatus(id int64, status string) error {
	switch status {
	case "active", "archived":
	default:
		return fmt.Errorf("invalid viz page status: %s", status)
	}
	_, err := models.DB.Exec(
		"UPDATE viz_pages SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", status, id)
	return err
}

// VizPageSettingsInput holds the editable, non-artifact settings of a viz page.
type VizPageSettingsInput struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	DataSourceID           int64  `json:"data_source_id"`
	LLMProviderID          *int64 `json:"llm_provider_id,omitempty"`
	RefreshMode            string `json:"refresh_mode"`
	RefreshIntervalSeconds int    `json:"refresh_interval_seconds"`
	Status                 string `json:"status"`
}

// UpdateVizPageSettings updates the metadata/settings of a viz page. Name,
// description, data source, and refresh policy are part of the YAML manifest, so
// they are rewritten there (re-using UpdateVizPage's validation and derived
// columns); the LLM provider and status are stored directly on the row.
func UpdateVizPageSettings(id int64, in VizPageSettingsInput) (*models.VizPage, error) {
	page, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}
	bundle, err := vizpages.ParseBundle(page.YAMLText, page.SQLText, page.HTMLText)
	if err != nil {
		return nil, err
	}
	m := bundle.Manifest
	if strings.TrimSpace(in.Name) != "" {
		m.Name = strings.TrimSpace(in.Name)
	}
	m.Description = in.Description
	if in.DataSourceID > 0 {
		m.DataSourceID = in.DataSourceID
	}
	switch in.RefreshMode {
	case "manual", "on_open", "interval":
		m.Refresh.Mode = in.RefreshMode
	}
	if in.RefreshIntervalSeconds > 0 || in.RefreshMode == "manual" || in.RefreshMode == "on_open" {
		m.Refresh.IntervalSeconds = in.RefreshIntervalSeconds
	}
	yamlText, err := vizpages.MarshalManifest(m)
	if err != nil {
		return nil, err
	}
	if _, err := UpdateVizPage(id, VizPageInput{
		YAMLText:      yamlText,
		SQLText:       page.SQLText,
		HTMLText:      page.HTMLText,
		LLMProviderID: in.LLMProviderID,
	}); err != nil {
		return nil, err
	}
	var llm any
	if in.LLMProviderID != nil {
		llm = *in.LLMProviderID
	}
	if _, err := models.DB.Exec("UPDATE viz_pages SET llm_provider_id = ? WHERE id = ?", llm, id); err != nil {
		return nil, err
	}
	if in.Status != "" {
		if err := SetVizPageStatus(id, in.Status); err != nil {
			return nil, err
		}
	}
	return GetVizPage(id)
}

// GetVizPageParameters returns the derived parameter index for the parameter bar.
func GetVizPageParameters(id int64) ([]*models.VizPageParameter, error) {
	rows, err := models.DB.Query(
		`SELECT id, viz_page_id, name, type, label, COALESCE(default_value,''), required, COALESCE(options_json,''), sort_order
		 FROM viz_page_parameters WHERE viz_page_id = ? ORDER BY sort_order`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*models.VizPageParameter
	for rows.Next() {
		var p models.VizPageParameter
		if err := rows.Scan(&p.ID, &p.VizPageID, &p.Name, &p.Type, &p.Label, &p.DefaultValue, &p.Required, &p.OptionsJSON, &p.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// ---------------- Refresh ----------------

// RefreshVizPage loads a saved viz page, runs it through the read-only pipeline,
// persists the run, and updates the last-run columns.
func RefreshVizPage(id int64, params map[string]string, trigger, theme string) (*VizPageRefreshResult, error) {
	return RefreshVizPageContext(context.Background(), id, params, trigger, theme)
}

// RefreshVizPageContext is RefreshVizPage with a caller-provided context so a
// refresh can be cancelled (the executor stops dispatching and the run is
// marked cancelled).
func RefreshVizPageContext(ctx context.Context, id int64, params map[string]string, trigger, theme string) (*VizPageRefreshResult, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}
	conn, err := GetDataSourceByID(uint(vp.DataSourceID))
	if err != nil {
		return nil, fmt.Errorf("data source unavailable: %w", err)
	}
	bundle, err := vizpages.ParseBundle(vp.YAMLText, vp.SQLText, vp.HTMLText)
	if err != nil {
		return nil, err
	}
	return runVizPageBundleContext(ctx, bundle, conn, vp.ID, params, trigger, theme)
}

// PreviewVizPage runs three artifacts without saving them (trigger = builder).
func PreviewVizPage(dataSourceID int64, yamlText, sqlText, htmlText string, params map[string]string, theme string) (*VizPageRefreshResult, error) {
	conn, err := GetDataSourceByID(uint(dataSourceID))
	if err != nil {
		return nil, fmt.Errorf("data source unavailable: %w", err)
	}
	bundle, err := vizpages.ParseBundle(yamlText, sqlText, htmlText)
	if err != nil {
		return nil, err
	}
	return runVizPageBundleContext(context.Background(), bundle, conn, 0, params, "builder", theme)
}

// runVizPageBundleContext loads the page's authored assets and runs the bundle.
func runVizPageBundleContext(ctx context.Context, bundle *vizpages.Bundle, conn *models.DataSource, pageID int64, params map[string]string, trigger, theme string) (*VizPageRefreshResult, error) {
	userAssets, err := LoadVizPageUserAssets(pageID)
	if err != nil {
		return nil, err
	}
	return runVizPageBundleWithAssets(ctx, bundle, conn, pageID, params, trigger, theme, userAssets)
}

// runVizPageBundleWithAssets is runVizPageBundleContext with the assets supplied
// by the caller — the builder preview has no saved page, so it passes the assets
// it loaded for the page being edited.
func runVizPageBundleWithAssets(ctx context.Context, bundle *vizpages.Bundle, conn *models.DataSource, pageID int64, params map[string]string, trigger, theme string, userAssets []vizpages.UserAsset) (*VizPageRefreshResult, error) {
	if theme == "" {
		theme = "light"
	}
	resolver, err := newVizPageConnectionResolver(conn)
	if err != nil {
		return nil, err
	}
	runner := &vizpages.Runner{
		Executor:    &vizPageExecutor{conn: conn},
		Connections: resolver,
		Store:       &vizPageStore{},
		Assets:      NewVizPageAssetResolver(),
		Now:         time.Now,
	}
	nonce := newNonce()
	// Auto-emit the sanitized datasource descriptor (§4.7) for the bound source,
	// identically to the exporter, so the run-time hdvb_hash matches the export.
	var descriptors []vizpages.DataSourceSpec
	if conn != nil {
		descriptors = vizPageDataSourceDescriptors(bundle.Manifest, conn, connectionKey(conn.Name), false)
	}
	opts := vizpages.RunOptions{
		PageID:      pageID,
		Trigger:     trigger,
		Params:      params,
		Theme:       theme,
		Nonce:       nonce,
		Style:       vizPagePlaceholderStyle(conn.Type),
		Connection:  connectionKey(conn.Name),
		Dialect:     vizpages.DialectForDataSource(conn.Type),
		UserAssets:  userAssets,
		Datasources: descriptors,
	}
	res, err := runner.Run(ctx, bundle, opts, vizPageValidateOptions())
	if err != nil {
		return nil, err
	}

	if pageID > 0 {
		updateLastRun(pageID, res)
	}

	return &VizPageRefreshResult{
		VizPageID:  pageID,
		RunID:      res.RunID,
		Status:     res.Status,
		BundleHash: res.BundleHash,
		Document:   res.Document,
		Nonce:      nonce,
		Payload:    res.Payload,
		QueryMeta:  res.QueryMeta,
		RowCount:   res.RowCount,
		DurationMS: res.DurationMS,
		Error:      res.Err,
	}, nil
}

func updateLastRun(pageID int64, res *vizpages.Result) {
	status := res.Status
	errMsg := ""
	if res.Err != nil {
		errMsg = res.Err.Message
	}
	var runID any
	if res.RunID > 0 {
		runID = res.RunID
	}
	var errVal any
	if errMsg != "" {
		errVal = errMsg
	}
	_, _ = models.DB.Exec(
		`UPDATE viz_pages SET last_run_id = ?, last_run_at = CURRENT_TIMESTAMP, last_run_status = ?,
		 last_run_error = ?, last_run_duration_ms = ?, last_row_count = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		runID, status, errVal, res.DurationMS, res.RowCount, pageID,
	)
}

// GetVizPageDocument re-assembles the sandboxed document from the stored
// artifacts and the last successful payload, WITHOUT re-running SQL. It is used
// when the Viz Page tab opens so the chart renders from the last run. A fresh
// nonce is minted for the new frame.
func GetVizPageDocument(id int64, theme string) (*VizPageRefreshResult, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}
	payload, err := GetLastVizPageResult(id)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, fmt.Errorf("no successful run")
	}
	// If the report has been edited since the last run, the stored result is
	// stale: its query set may not match the current bundle (e.g. a query was
	// added or renamed). Rendering it would leave the page blank (the HTML asks
	// for a query that is not in the payload), so make the caller re-run the
	// queries instead of assembling from stale data.
	if payload.BundleHash != "" && vp.BundleHash != "" && payload.BundleHash != vp.BundleHash {
		return nil, fmt.Errorf("the report changed since it last ran — refresh to run the current queries")
	}
	bundle, err := vizpages.ParseBundle(vp.YAMLText, vp.SQLText, vp.HTMLText)
	if err != nil {
		return nil, err
	}
	assets, err := NewVizPageAssetResolver().Resolve(bundle.Manifest.Libraries)
	if err != nil {
		return nil, err
	}
	userAssets, err := LoadVizPageUserAssets(id)
	if err != nil {
		return nil, err
	}
	nonce := newNonce()
	doc, err := vizpages.Assemble(bundle, payload, assets, vizpages.AssembleOptions{
		Nonce:      nonce,
		Theme:      theme,
		Height:     bundle.Manifest.Render.Height,
		UserAssets: userAssets,
	})
	if err != nil {
		return nil, err
	}
	return &VizPageRefreshResult{
		VizPageID:  id,
		Status:     "success",
		BundleHash: vp.BundleHash,
		Document:   doc,
		Nonce:      nonce,
		Payload:    payload,
		RowCount:   payload.Run.RowCount,
	}, nil
}

// GetVizPageRun loads a single run.
func GetVizPageRun(id int64) (*models.VizPageRun, error) {
	row := models.DB.QueryRow(
		`SELECT id, viz_page_id, trigger, status, bundle_hash, sql_text, parameter_values_json,
		 result_json, result_meta_json, row_count, duration_ms, error_message, started_at, finished_at, created_at
		 FROM viz_page_runs WHERE id = ? LIMIT 1`, id)
	return scanVizPageRun(row)
}

// ListVizPageRuns returns the most recent runs for a viz page.
func ListVizPageRuns(vizPageID int64, limit int) ([]*models.VizPageRun, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := models.DB.Query(
		`SELECT id, viz_page_id, trigger, status, bundle_hash, sql_text, parameter_values_json,
		 result_json, result_meta_json, row_count, duration_ms, error_message, started_at, finished_at, created_at
		 FROM viz_page_runs WHERE viz_page_id = ? ORDER BY created_at DESC LIMIT ?`, vizPageID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*models.VizPageRun
	for rows.Next() {
		r, err := scanVizPageRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetLastVizPageResult returns the payload of the most recent successful run.
func GetLastVizPageResult(vizPageID int64) (*vizpages.Payload, error) {
	var raw sql.NullString
	err := models.DB.QueryRow(
		`SELECT result_json FROM viz_page_runs WHERE viz_page_id = ? AND status = 'success' AND result_json IS NOT NULL
		 ORDER BY created_at DESC LIMIT 1`, vizPageID).Scan(&raw)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	var p vizpages.Payload
	if err := json.Unmarshal([]byte(raw.String), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// getCurrentVizPageResult returns the most recent successful run's payload only
// if it matches the page's current artifacts. A run whose bundle_hash differs
// from the page's means the report was edited after that run; it is treated as
// "no current data" so exports and bundles never bake or ship a payload that no
// longer matches the report (mirrors the staleness guard in GetVizPageDocument).
// A snapshot publish of a stale page then produces a data-less bundle, which
// Online rejects (receive spec §5 step 8) rather than serving stale rows.
func getCurrentVizPageResult(vp *models.VizPage) (*vizpages.Payload, error) {
	payload, err := GetLastVizPageResult(vp.ID)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, nil
	}
	if payload.BundleHash != "" && vp.BundleHash != "" && payload.BundleHash != vp.BundleHash {
		return nil, nil
	}
	return payload, nil
}

// VizPageHasCurrentRun reports whether the page's most recent successful run
// matches its current artifacts, i.e. it can be published as a snapshot. A
// false result means the caller should re-run before publishing.
func VizPageHasCurrentRun(vp *models.VizPage) bool {
	payload, _ := getCurrentVizPageResult(vp)
	return payload != nil
}

// ---------------- scanning helpers ----------------

type rowScanner interface {
	Scan(dest ...any) error
}

func scanVizPage(row *sql.Row) (*models.VizPage, error) {
	vp, err := scanVizPageRows(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("viz page not found")
	}
	return vp, err
}

func scanVizPageRows(row rowScanner) (*models.VizPage, error) {
	var vp models.VizPage
	var llmID sql.NullInt64
	var lastRunID sql.NullInt64
	var lastRunAt sql.NullTime
	var lastRunErr sql.NullString
	var deletedAt sql.NullTime
	var prompt sql.NullString
	err := row.Scan(
		&vp.ID, &vp.Name, &vp.Description, &prompt, &vp.DataSourceID, &vp.YAMLText, &vp.SQLText, &vp.HTMLText,
		&vp.ManifestJSON, &vp.BundleHash, &vp.QueryCount, &vp.LibraryIDs, &llmID, &vp.RefreshMode,
		&vp.RefreshIntervalSeconds, &lastRunID, &lastRunAt, &vp.LastRunStatus, &lastRunErr,
		&vp.LastRunDurationMS, &vp.LastRowCount, &vp.Pinned, &vp.Status, &vp.Version,
		&vp.CreatedAt, &vp.UpdatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	if llmID.Valid {
		vp.LLMProviderID = &llmID.Int64
	}
	if lastRunID.Valid {
		vp.LastRunID = &lastRunID.Int64
	}
	if lastRunAt.Valid {
		vp.LastRunAt = &lastRunAt.Time
	}
	if lastRunErr.Valid {
		vp.LastRunError = lastRunErr.String
	}
	if deletedAt.Valid {
		vp.DeletedAt = &deletedAt.Time
	}
	if prompt.Valid {
		vp.Prompt = prompt.String
	}
	return &vp, nil
}

func scanVizPageRun(row rowScanner) (*models.VizPageRun, error) {
	var r models.VizPageRun
	var resultJSON, metaJSON, errMsg sql.NullString
	var finishedAt sql.NullTime
	err := row.Scan(
		&r.ID, &r.VizPageID, &r.Trigger, &r.Status, &r.BundleHash, &r.SQLText, &r.ParameterValuesJSON,
		&resultJSON, &metaJSON, &r.RowCount, &r.DurationMS, &errMsg, &r.StartedAt, &finishedAt, &r.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if resultJSON.Valid {
		r.ResultJSON = &resultJSON.String
	}
	if metaJSON.Valid {
		r.ResultMetaJSON = &metaJSON.String
	}
	if errMsg.Valid {
		r.ErrorMessage = &errMsg.String
	}
	if finishedAt.Valid {
		r.FinishedAt = &finishedAt.Time
	}
	return &r, nil
}

func newNonce() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), time.Now().Unix())
}

// normalizeParamValues trims parameter keys/values and drops empty ones.
func normalizeParamValues(params map[string]string) map[string]string {
	if params == nil {
		return nil
	}
	out := make(map[string]string, len(params))
	for k, v := range params {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}
