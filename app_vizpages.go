package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"YourQL/pkg/models"
	"YourQL/pkg/services"
	"YourQL/pkg/vizpages"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---- Viz Pages: CRUD ----

func (a *App) ListVizPages(includeArchived bool) ([]*models.VizPage, error) {
	return services.ListVizPages(includeArchived)
}

func (a *App) GetVizPage(id int64) (*models.VizPage, error) {
	return services.GetVizPage(id)
}

func (a *App) GetVizPageParameters(id int64) ([]*models.VizPageParameter, error) {
	return services.GetVizPageParameters(id)
}

func (a *App) CreateVizPage(input services.VizPageInput) (*models.VizPage, error) {
	return services.CreateVizPage(input)
}

func (a *App) UpdateVizPage(id int64, input services.VizPageInput) (*models.VizPage, error) {
	return services.UpdateVizPage(id, input)
}

func (a *App) DeleteVizPage(id int64) error {
	return services.DeleteVizPage(id)
}

// DuplicateVizPage creates an independent copy of a dashboard (name, artifacts,
// data source, model, tags, parameters, and the last successful run). The
// original is left untouched so it can be preserved while the copy is taken in
// a new direction.
func (a *App) DuplicateVizPage(id int64) (*models.VizPage, error) {
	return services.DuplicateVizPage(id)
}

func (a *App) SetVizPagePinned(id int64, pinned bool) error {
	return services.SetVizPagePinned(id, pinned)
}

func (a *App) SetVizPageStatus(id int64, status string) error {
	return services.SetVizPageStatus(id, status)
}

func (a *App) UpdateVizPageSettings(id int64, input services.VizPageSettingsInput) (*models.VizPage, error) {
	return services.UpdateVizPageSettings(id, input)
}

// ---- Viz Pages: tags ----

func (a *App) AddTagToVizPage(id int64, tagName string) error {
	return services.AddTagToVizPage(id, tagName)
}

func (a *App) RemoveTagFromVizPage(id int64, tagName string) error {
	return services.RemoveTagFromVizPage(id, tagName)
}

func (a *App) GetTagsForVizPage(id int64) ([]string, error) {
	return services.GetTagsForVizPage(id)
}

// ---- Viz Pages: refresh ----

// resolveVizPageTheme maps the app theme setting to light/dark for the frame.
func (a *App) resolveVizPageTheme() string {
	if v, err := services.GetAppSetting("theme"); err == nil && v == "dark" {
		return "dark"
	}
	return "light"
}

// RefreshVizPage runs a saved viz page through the read-only pipeline and emits
// progress events. A second refresh for the same page cancels the first.
func (a *App) RefreshVizPage(id int64, params map[string]string, trigger string) (*services.VizPageRefreshResult, error) {
	if trigger == "" {
		trigger = "manual"
	}
	a.activeVizPageMu.Lock()
	if cancel, ok := a.activeVizPageCancels[id]; ok {
		cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.activeVizPageCancels[id] = cancel
	a.activeVizPageMu.Unlock()
	defer func() {
		a.activeVizPageMu.Lock()
		delete(a.activeVizPageCancels, id)
		a.activeVizPageMu.Unlock()
		cancel()
	}()

	runtime.EventsEmit(a.ctx, "vizpage:run:started", map[string]any{"viz_page_id": id, "trigger": trigger})
	res, err := services.RefreshVizPageContext(ctx, id, params, trigger, a.resolveVizPageTheme())
	if err != nil {
		runtime.EventsEmit(a.ctx, "vizpage:run:error", map[string]any{"viz_page_id": id, "message": err.Error()})
		return nil, err
	}
	if res.Error != nil {
		runtime.EventsEmit(a.ctx, "vizpage:run:error", map[string]any{"viz_page_id": id, "category": res.Error.Category, "message": res.Error.Message})
	} else {
		runtime.EventsEmit(a.ctx, "vizpage:run:completed", map[string]any{
			"viz_page_id": id, "run_id": res.RunID, "status": res.Status,
			"row_count": res.RowCount, "duration_ms": res.DurationMS,
		})
	}
	return res, nil
}

// CancelVizPageRun cancels an in-progress refresh for a viz page.
func (a *App) CancelVizPageRun(id int64) error {
	a.activeVizPageMu.Lock()
	cancel, ok := a.activeVizPageCancels[id]
	a.activeVizPageMu.Unlock()
	if !ok {
		return nil
	}
	cancel()
	return nil
}

// GetVizPageDocument re-assembles the chart document from the last run without
// re-running SQL.
func (a *App) GetVizPageDocument(id int64) (*services.VizPageRefreshResult, error) {
	return services.GetVizPageDocument(id, a.resolveVizPageTheme())
}

func (a *App) ListVizPageRuns(id int64, limit int) ([]*models.VizPageRun, error) {
	return services.ListVizPageRuns(id, limit)
}

// ListVizPageQueries returns a page's queries as individual files (HDVB
// queries/<name>.sql), for the per-query editor.
func (a *App) ListVizPageQueries(id int64) ([]services.VizPageQueryFile, error) {
	return services.ListVizPageQueries(id)
}

func (a *App) GetLastVizPageResult(id int64) (*vizpages.Payload, error) {
	return services.GetLastVizPageResult(id)
}

// ---- Viz Pages: assets ----

func (a *App) GetVizPageRegistry() []services.LibraryEntry {
	return services.VizPageRegistry()
}

// ListVizPageUserAssets returns a dashboard's authored assets (metadata only;
// content is never sent to the frontend).
func (a *App) ListVizPageUserAssets(id int64) ([]*models.VizPageUserAsset, error) {
	return services.ListVizPageUserAssets(id)
}

// AddVizPageAssets opens a native multi-file picker and stores the chosen files
// as assets of the dashboard, returning the resulting list and any per-file
// problems. Uploads go through Go because the WKWebView ignores a programmatic
// file input's blob download.
func (a *App) AddVizPageAssets(id int64) (services.VizPageAssetAddResult, error) {
	paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Add dashboard assets",
		Filters: []runtime.FileFilter{
			{DisplayName: "Assets (images, fonts, GeoJSON, JSON, CSS)", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.svg;*.ico;*.bmp;*.woff;*.woff2;*.ttf;*.otf;*.json;*.geojson;*.csv;*.txt;*.css;*.md"},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
	if err != nil {
		return services.VizPageAssetAddResult{}, err
	}
	if len(paths) == 0 {
		list, lerr := services.ListVizPageUserAssets(id)
		if lerr != nil {
			return services.VizPageAssetAddResult{}, lerr
		}
		return services.VizPageAssetAddResult{Assets: list}, nil
	}
	return services.AddVizPageUserAssetsFromPathsAndList(id, paths)
}

// DeleteVizPageUserAsset removes one authored asset from the dashboard.
func (a *App) DeleteVizPageUserAsset(id, assetID int64) error {
	return services.DeleteVizPageUserAsset(id, assetID)
}

// ---- Viz Pages: export ----

func (a *App) ExportVizPageHTML(id int64) (string, error) {
	return services.ExportVizPageHTML(id)
}

// SaveVizPageHTML opens a native save dialog and writes the self-contained
// single-file HTML export: the report plus its libraries and the last run's
// data inlined, so it opens offline in any browser. Returns "" on success or
// user-cancel, or an error message string.
//
// This exists because a programmatic blob download (an <a download> click) is
// ignored by the Wails WKWebView; saving through the Go side always works.
func (a *App) SaveVizPageHTML(id int64) string {
	doc, err := services.ExportVizPageHTML(id)
	if err != nil {
		return err.Error()
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: vizPageBaseName(id) + ".html",
		Title:           "Export Dashboard as single-file HTML",
		Filters: []runtime.FileFilter{
			{DisplayName: "HTML Files (*.html)", Pattern: "*.html"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}
	if err := writeFile(path, doc); err != nil {
		return err.Error()
	}
	return ""
}

// SaveVizPageBundle opens a native save dialog and writes the deterministic zip
// bundle: the three artifacts, the machine-readable manifest, the resolved
// library assets, and — when includeData is set — the last run's data and the
// pre-assembled document. Returns "" on success or user-cancel, or an error
// message string.
//
// Like SaveVizPageHTML, this goes through the Go side because a programmatic
// blob download (an <a download> click on a Blob URL) is ignored by the Wails
// WKWebView, so the file would otherwise never land on disk.
func (a *App) SaveVizPageBundle(id int64, includeData bool) string {
	raw, err := services.BuildVizPageBundle(id, includeData, false, false)
	if err != nil {
		return err.Error()
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: vizPageBaseName(id) + "-bundle.zip",
		Title:           "Export Dashboard bundle",
		Filters: []runtime.FileFilter{
			{DisplayName: "Zip Archive (*.zip)", Pattern: "*.zip"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}
	if err := writeFileBytes(path, raw); err != nil {
		return err.Error()
	}
	return ""
}

// vizPageBaseName returns a filesystem-safe base name for a page's exports.
func vizPageBaseName(id int64) string {
	name := "viz-page"
	if vp, err := services.GetVizPage(id); err == nil {
		if s := sanitizeFilename(vp.Name); s != "" {
			name = s
		}
	}
	return name
}

// SaveVizPageMarkdown opens a native save dialog and writes the Markdown export.
// Returns "" on success or user-cancel, or an error message string.
//
// Like SaveVizPageHTML, this goes through the Go side because a programmatic
// blob download (an <a download> click) is ignored by the Wails WKWebView.
func (a *App) SaveVizPageMarkdown(id int64) string {
	doc, err := services.ExportVizPageMarkdown(id)
	if err != nil {
		return err.Error()
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: vizPageBaseName(id) + ".md",
		Title:           "Export Dashboard as Markdown",
		Filters: []runtime.FileFilter{
			{DisplayName: "Markdown Files (*.md)", Pattern: "*.md"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}
	if err := writeFile(path, doc); err != nil {
		return err.Error()
	}
	return ""
}

// SaveVizPageCSV opens a native save dialog and writes the CSV export: a single
// <name>.csv when the page has one query, or a <name>-csv.zip of one .csv per
// query when it has several. Returns "" on success or user-cancel, or an error
// message string.
func (a *App) SaveVizPageCSV(id int64) string {
	csvs, err := services.ExportVizPageCSV(id)
	if err != nil {
		return err.Error()
	}
	if len(csvs) == 0 {
		return "no data to export — run the page first"
	}
	base := vizPageBaseName(id)
	if len(csvs) == 1 {
		var content string
		for _, c := range csvs {
			content = c
		}
		path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
			DefaultFilename: base + ".csv",
			Title:           "Export Dashboard as CSV",
			Filters: []runtime.FileFilter{
				{DisplayName: "CSV Files (*.csv)", Pattern: "*.csv"},
			},
		})
		if err != nil {
			return err.Error()
		}
		if path == "" {
			return "" // user cancelled
		}
		if err := writeFile(path, content); err != nil {
			return err.Error()
		}
		return ""
	}
	raw, err := services.BuildVizPageCSVZip(id)
	if err != nil {
		return err.Error()
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: base + "-csv.zip",
		Title:           "Export Dashboard CSVs",
		Filters: []runtime.FileFilter{
			{DisplayName: "Zip Archive (*.zip)", Pattern: "*.zip"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}
	if err := writeFileBytes(path, raw); err != nil {
		return err.Error()
	}
	return ""
}

// SaveVizPagePNG opens a native save dialog and writes a captured PNG (passed
// as a data URL from the frontend). Returns "" on success or user-cancel, or an
// error message string.
func (a *App) SaveVizPagePNG(id int64, dataURL string) string {
	raw, err := decodePNGDataURL(dataURL)
	if err != nil {
		return err.Error()
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: vizPageBaseName(id) + ".png",
		Title:           "Export Dashboard as PNG",
		Filters: []runtime.FileFilter{
			{DisplayName: "PNG Image (*.png)", Pattern: "*.png"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}
	if err := writeFileBytes(path, raw); err != nil {
		return err.Error()
	}
	return ""
}

// decodePNGDataURL decodes a "data:image/png;base64,..." URL to raw bytes.
func decodePNGDataURL(dataURL string) ([]byte, error) {
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		return nil, fmt.Errorf("unexpected image data (expected a PNG data URL)")
	}
	return base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, prefix))
}

func (a *App) ExportVizPageMarkdown(id int64) (string, error) {
	return services.ExportVizPageMarkdown(id)
}

func (a *App) ExportVizPageCSV(id int64) (map[string]string, error) {
	return services.ExportVizPageCSV(id)
}

// ExportVizPageBundle returns a base64-encoded deterministic zip bundle.
func (a *App) ExportVizPageBundle(id int64, includeData bool) (string, error) {
	raw, err := services.BuildVizPageBundle(id, includeData, false, false)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// PrintVizPage opens the native print dialog for the current Viz Page tab.
func (a *App) PrintVizPage() {
	runtime.WindowPrint(a.ctx)
}

// ---- Viz Pages: builder ----

var vizPageBuildMu sync.Mutex
var vizPageBuildCancel context.CancelFunc

// BuildVizPage runs the LLM-backed builder and streams progress events.
func (a *App) BuildVizPage(cfg services.VizPageBuilderConfig) (*services.VizPageBuilderResult, error) {
	vizPageBuildMu.Lock()
	if vizPageBuildCancel != nil {
		vizPageBuildCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	vizPageBuildCancel = cancel
	vizPageBuildMu.Unlock()
	defer func() {
		vizPageBuildMu.Lock()
		vizPageBuildCancel = nil
		vizPageBuildMu.Unlock()
		cancel()
	}()

	return services.BuildVizPage(ctx, cfg, func(ev services.VizPageBuilderEvent) {
		runtime.EventsEmit(a.ctx, "vizpage:builder:progress", ev)
	})
}

// CancelVizPageBuild cancels an in-progress build.
func (a *App) CancelVizPageBuild() error {
	vizPageBuildMu.Lock()
	defer vizPageBuildMu.Unlock()
	if vizPageBuildCancel != nil {
		vizPageBuildCancel()
		vizPageBuildCancel = nil
	}
	return nil
}

// ---- Viz Pages: chat (discuss and change a report) ----

func (a *App) ListVizPageChatMessages(id int64) ([]*models.VizPageChatMessage, error) {
	return services.ListVizPageChatMessages(id)
}

func (a *App) ClearVizPageChat(id int64) error {
	return services.ClearVizPageChat(id)
}

// VizPageChat runs one chat turn against a saved viz page, streaming progress on
// "vizpage:chat:progress". The builder edits the report; a valid result is saved.
func (a *App) VizPageChat(id int64, providerID int64, message string) (*services.VizPageChatResult, error) {
	vizPageBuildMu.Lock()
	if vizPageBuildCancel != nil {
		vizPageBuildCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	vizPageBuildCancel = cancel
	vizPageBuildMu.Unlock()
	defer func() {
		vizPageBuildMu.Lock()
		vizPageBuildCancel = nil
		vizPageBuildMu.Unlock()
		cancel()
	}()

	return services.VizPageChat(ctx, id, providerID, message, a.resolveVizPageTheme(), func(ev services.VizPageBuilderEvent) {
		runtime.EventsEmit(a.ctx, "vizpage:chat:progress", ev)
	})
}
