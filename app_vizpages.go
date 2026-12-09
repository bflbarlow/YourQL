package main

import (
	"context"
	"encoding/base64"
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

func (a *App) GetLastVizPageResult(id int64) (*vizpages.Payload, error) {
	return services.GetLastVizPageResult(id)
}

// ---- Viz Pages: assets ----

func (a *App) GetVizPageRegistry() []services.LibraryEntry {
	return services.VizPageRegistry()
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
	name := "viz-page"
	if vp, err := services.GetVizPage(id); err == nil {
		if s := sanitizeFilename(vp.Name); s != "" {
			name = s
		}
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: name + ".html",
		Title:           "Export Viz Page as single-file HTML",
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

func (a *App) ExportVizPageMarkdown(id int64) (string, error) {
	return services.ExportVizPageMarkdown(id)
}

func (a *App) ExportVizPageCSV(id int64) (map[string]string, error) {
	return services.ExportVizPageCSV(id)
}

// ExportVizPageBundle returns a base64-encoded deterministic zip bundle.
func (a *App) ExportVizPageBundle(id int64, includeData bool) (string, error) {
	raw, err := services.BuildVizPageBundle(id, includeData)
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
