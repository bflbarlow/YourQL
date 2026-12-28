package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"YourQL/pkg/models"
	"YourQL/pkg/services"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App struct
type App struct {
	ctx                  context.Context
	activeCancels        map[uint]context.CancelFunc
	activeCancelsMu      sync.Mutex
	activeVizPageCancels map[int64]context.CancelFunc
	activeVizPageMu      sync.Mutex
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{
		activeCancels:        make(map[uint]context.CancelFunc),
		activeVizPageCancels: make(map[int64]context.CancelFunc),
	}
}

// startup is called when the app starts.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if err := models.ConnectDatabase(); err != nil {
		slog.Error("database error", "error", err)
	}
	// Configure diagnostic file logging (reads logging_enabled from app_settings).
	setupLogging()
	// Configure detailed (forensic) logging: raw LLM traffic, data-source
	// queries + data, and Viz Page builder rounds → diagnostic_log table.
	services.InitDiagnosticLogging()
	// Wire the build-time-injected version into services so export metadata
	// can include the real app version (ldflags, or "dev" fallback).
	services.SetAppVersionGetter(func() string { return appVersion })
	// Pin the hosted YourQL Online endpoint when a build sets it.
	services.SetDefaultOnlineBaseURL(onlineBaseURL)
}

// registerCancel stores a cancel function for a conversation.
func (a *App) registerCancel(conversationID uint, cancel context.CancelFunc) {
	a.activeCancelsMu.Lock()
	if _, exists := a.activeCancels[conversationID]; exists {
		slog.Warn("overwriting active cancel for conversation", "id", conversationID)
	}
	a.activeCancels[conversationID] = cancel
	a.activeCancelsMu.Unlock()
}

// unregisterCancel removes a cancel function after processing completes.
func (a *App) unregisterCancel(conversationID uint) {
	a.activeCancelsMu.Lock()
	delete(a.activeCancels, conversationID)
	a.activeCancelsMu.Unlock()
}

// CancelProcessing cancels an in-progress message for the given conversation.
func (a *App) CancelProcessing(conversationID uint) error {
	a.activeCancelsMu.Lock()
	cancel, ok := a.activeCancels[conversationID]
	a.activeCancelsMu.Unlock()
	if !ok {
		return fmt.Errorf("no active processing for conversation %d", conversationID)
	}
	slog.Info("user cancelled processing", "conversation_id", conversationID)
	cancel()
	return nil
}

// shutdown is called when the app is about to quit.
func (a *App) shutdown(ctx context.Context) {
	slog.Info("shutting down")
	logFileMu.Lock()
	if logFile != nil {
		logFile.Close()
		logFile = nil
	}
	logFileMu.Unlock()
	if models.DB != nil {
		models.DB.Close()
	}
}

// ==================== Discussions ====================

func (a *App) ListDiscussions() ([]string, error) {
	discussions, err := services.ListConversationsByUser()
	if err != nil {
		return nil, err
	}

	titles := make([]string, 0, len(discussions))
	for _, d := range discussions {
		if d.Title != nil {
			titles = append(titles, *d.Title)
		} else {
			titles = append(titles, "Untitled")
		}
	}
	return titles, nil
}

func (a *App) ListConversations() ([]*models.Conversation, error) {
	return services.ListConversationsWithTags()
}

// Tags
func (a *App) AddTagToConversation(conversationID uint, tagName string) error {
	return services.AddTagToConversation(conversationID, tagName)
}

func (a *App) RemoveTagFromConversation(conversationID uint, tagName string) error {
	return services.RemoveTagFromConversation(conversationID, tagName)
}

func (a *App) GetTagsForConversation(conversationID uint) ([]string, error) {
	return services.GetTagsForConversation(conversationID)
}

func (a *App) ListAllTags() ([]string, error) {
	return services.ListAllTags()
}

func (a *App) CreateConversation(title string, llmProviderID, dbConnectionID *uint) (*models.Conversation, error) {
	return services.CreateConversationWithDefaults(title, llmProviderID, dbConnectionID)
}

func (a *App) GetConversationMessages(conversationID uint) ([]*models.ConversationMessage, error) {
	return services.GetConversationMessages(conversationID)
}

func (a *App) ProcessUserMessage(conversationID uint, userMessage string) error {
	// Create a cancellable context so the user can interrupt processing.
	ctx, cancel := context.WithCancel(context.Background())
	a.registerCancel(conversationID, cancel)
	defer a.unregisterCancel(conversationID)

	onStream := func(ev services.StreamEvent) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "llm:stream", map[string]interface{}{
				"conversation_id": conversationID,
				"event":           ev,
			})
		}
	}
	err := services.ProcessUserMessageWithContext(ctx, conversationID, userMessage, func(phase string) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "processingPhase", phase)
		}
	}, onStream)
	if a.ctx != nil {
		if errors.Is(err, context.Canceled) {
			runtime.EventsEmit(a.ctx, "processingCancelled", map[string]interface{}{
				"conversation_id": conversationID,
			})
			// Don't propagate cancellation as an error to the frontend.
			// The processingCancelled event handles all cleanup.
			return nil
		} else {
			runtime.EventsEmit(a.ctx, "processingComplete")
		}
	}
	return err
}

func (a *App) DeleteConversation(id uint) error {
	return services.SoftDeleteConversation(id)
}

func (a *App) UpdateConversationTechDetails(id uint, showTechDetails bool) error {
	return services.UpdateConversationTechDetails(id, showTechDetails)
}

func (a *App) UpdateConversationContextDetails(id uint, showContextDetails bool) error {
	return services.UpdateConversationContextDetails(id, showContextDetails)
}

func (a *App) UpdateConversationSettings(id uint, llmProviderID *uint, dbConnectionID *uint) error {
	_, err := services.UpdateConversation(id, nil, nil, llmProviderID, dbConnectionID)
	return err
}

func (a *App) UpdateConversationTitle(id uint, title string) (*models.Conversation, error) {
	return services.UpdateConversationTitle(id, title)
}

func (a *App) UpdateConversationMaxMessages(id uint, maxMessages int) error {
	return services.UpdateConversationMaxMessages(id, maxMessages)
}

func (a *App) UpdateConversationMaxContextMessages(id uint, maxContextMessages int) error {
	return services.UpdateConversationMaxContextMessages(id, maxContextMessages)
}

func (a *App) UpdateConversationPinned(id uint, pinned bool) error {
	return services.UpdateConversationPinned(id, pinned)
}

func (a *App) UpdateConversationSummarize(id uint, summarize bool) error {
	return services.UpdateConversationSummarize(id, summarize)
}

func (a *App) UpdateConversationVizEnabled(id uint, vizEnabled bool) error {
	return services.UpdateConversationVizEnabled(id, vizEnabled)
}

func (a *App) UpdateConversationStreamingEnabled(id uint, enabled bool) error {
	return services.UpdateConversationStreamingEnabled(id, enabled)
}

func (a *App) DuplicateConversation(id uint) (*models.Conversation, error) {
	return services.DuplicateConversation(id)
}

func (a *App) ClearConversationMessages(id uint) error {
	return services.DeleteConversationMessages(id)
}

func (a *App) ArchiveConversation(id uint) error {
	return services.ArchiveConversation(id)
}

func (a *App) RestoreConversation(id uint) error {
	return services.RestoreConversation(id)
}

// ==================== Skills ====================

func (a *App) ListSkills() ([]models.Skill, error) {
	return services.ListSkills()
}

func (a *App) CreateSkill(name, markdownContent string) (*models.Skill, error) {
	return services.CreateSkill(name, markdownContent)
}

func (a *App) UpdateSkill(id uint, name, markdownContent string) (*models.Skill, error) {
	return services.UpdateSkill(id, name, markdownContent)
}

func (a *App) DeleteSkill(id uint) error {
	return services.DeleteSkill(id)
}

func (a *App) SetSkillActive(id uint, active bool) error {
	return services.SetSkillActive(id, active)
}

func (a *App) GetConversationSkillIDs(conversationID uint) ([]uint, error) {
	return services.GetConversationSkillIDs(conversationID)
}

func (a *App) SetConversationSkill(conversationID uint, skillID uint, enabled bool) error {
	return services.SetConversationSkill(conversationID, skillID, enabled)
}

// ==================== LLM Provider Settings ====================

// LLMProviderSetting represents an LLM provider configuration for the frontend
type LLMProviderSetting struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	Provider        string `json:"provider"`
	Model           string `json:"model,omitempty"`
	BaseURL         string `json:"baseURL,omitempty"`
	IsDefault       bool   `json:"is_default"`
	IsActive        bool   `json:"is_active"`
	Archived        bool   `json:"archived"`
	MaxTokens       int    `json:"maxTokens"`
	ModelMaxTokens  int    `json:"modelMaxTokens"`
	ContextWindow   int    `json:"contextWindow"`
	ReasoningEffort string `json:"reasoningEffort"`
}

func (a *App) ListLLMProviders() ([]LLMProviderSetting, error) {
	providers, err := services.ListLLMProvidersByWorkspace()
	if err != nil {
		return nil, err
	}

	settings := make([]LLMProviderSetting, 0, len(providers))
	for _, p := range providers {
		model := ""
		if p.Model != nil {
			model = *p.Model
		}
		baseURL := ""
		if p.BaseURL != nil {
			baseURL = *p.BaseURL
		}
		maxTokens := 0
		if p.MaxTokens != nil {
			maxTokens = *p.MaxTokens
		}
		modelMaxTokens := 0
		if p.ModelMaxTokens != nil {
			modelMaxTokens = *p.ModelMaxTokens
		}
		contextWindow := 0
		if p.ContextWindow != nil {
			contextWindow = *p.ContextWindow
		}
		reasoningEffort := ""
		if p.ReasoningEffort != nil {
			reasoningEffort = *p.ReasoningEffort
		}
		settings = append(settings, LLMProviderSetting{
			ID:              p.ID,
			Name:            p.Name,
			Provider:        p.Provider,
			Model:           model,
			BaseURL:         baseURL,
			IsDefault:       p.IsDefault,
			IsActive:        p.IsActive,
			Archived:        p.Archived,
			MaxTokens:       maxTokens,
			ModelMaxTokens:  modelMaxTokens,
			ContextWindow:   contextWindow,
			ReasoningEffort: reasoningEffort,
		})
	}
	return settings, nil
}

func (a *App) CreateLLMProvider(name, provider, model, baseURL, apiKey string, maxTokens int, reasoningEffort string) error {
	var mt *int
	if maxTokens > 0 {
		mt = &maxTokens
	}
	re := normalizeReasoningEffort(reasoningEffort)
	_, err := services.CreateLLMProvider(name, provider, model, baseURL, apiKey, true, "", mt, re)
	return err
}

func (a *App) UpdateLLMProvider(id uint, name, model, baseURL, apiKey string, maxTokens int, reasoningEffort string) error {
	var mt *int
	if maxTokens > 0 {
		mt = &maxTokens
	}
	var ak *string
	if apiKey != "" {
		ak = &apiKey
	}
	re := normalizeReasoningEffort(reasoningEffort)
	_, err := services.UpdateLLMProvider(id, &name, &model, &baseURL, ak, nil, mt, re)
	return err
}

// normalizeReasoningEffort returns a pointer to the trimmed effort value, or a
// pointer to an empty string when unset (which the CRUD layer persists as NULL).
// It never returns nil so UpdateLLMProvider always writes the field.
func normalizeReasoningEffort(v string) *string {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "none", "minimal", "low", "medium", "high":
		return &v
	default:
		empty := ""
		return &empty
	}
}

func (a *App) DeleteLLMProvider(id uint) error {
	return services.DeleteLLMProvider(id)
}

// ArchiveLLMProvider hides (archived=true) or restores (archived=false) a model
// configuration without deleting it. The current default cannot be archived.
func (a *App) ArchiveLLMProvider(id uint, archived bool) error {
	return services.SetLLMProviderArchived(id, archived)
}

// DetectModelMaxTokens attempts to detect the model's maximum output tokens.
// Returns 0 if detection failed or is not supported.
func (a *App) DetectModelMaxTokens(id uint) (int, error) {
	provider, err := services.GetLLMProviderByID(id)
	if err != nil {
		return 0, err
	}
	detected, err := services.DetectModelMaxTokens(provider)
	if err != nil || detected == nil {
		return 0, nil
	}
	// Persist the detected value
	_ = services.UpdateModelMaxTokens(id, detected)
	return *detected, nil
}

func (a *App) SetDefaultLLMProvider(id uint) error {
	return services.SetDefaultLLMProvider(id)
}

func (a *App) TestLLMProviderConnection(id uint) (string, error) {
	provider, err := services.GetLLMProviderByID(id)
	if err != nil {
		return "", err
	}
	result, err := services.TestLLMProvider(provider)
	if err != nil {
		return result, err
	}
	// Also attempt model max token detection as a side effect
	if detected, _ := services.DetectModelMaxTokens(provider); detected != nil {
		_ = services.UpdateModelMaxTokens(id, detected)
		result += fmt.Sprintf("\nModel max output: %d tokens.", *detected)
	}
	return result, err
}

// ==================== Database Connection Settings ====================

// DataSourceSetting represents a database connection configuration for the frontend
type DataSourceSetting struct {
	ID                   uint   `json:"id"`
	Name                 string `json:"name"`
	Type                 string `json:"type"`
	Host                 string `json:"host,omitempty"`
	Port                 int    `json:"port,omitempty"`
	Database             string `json:"database,omitempty"`
	Username             string `json:"username,omitempty"`
	SSLMode              string `json:"sslMode,omitempty"`
	IsDefault            bool   `json:"is_default"`
	IsActive             bool   `json:"is_active"`
	Archived             bool   `json:"archived"`
	ExplorationAllowed   bool   `json:"exploration_allowed"`
	MaxExplorationRounds int    `json:"max_exploration_rounds"`
	ExplorationSafety    string `json:"exploration_safety"`
	Config               string `json:"config,omitempty"`
	Extra                string `json:"extra,omitempty"`
	FilePath             string `json:"file_path,omitempty"`
	FileType             string `json:"file_type,omitempty"`
}

// ConnectionInfo is the HDVB §8.9.4 discovery surface: a logical connection name
// and its SQL dialect. It deliberately omits host, port, database, username,
// password, DSN, and the backing data-source id.
type ConnectionInfo struct {
	Name    string `json:"name"`
	Dialect string `json:"dialect"`
}

// filePathStr returns the file path string for a data source.
func filePathStr(c *models.DataSource) string {
	if c.FilePath != nil {
		return *c.FilePath
	}
	return ""
}

// fileTypeStr returns the file type string for a data source.
func fileTypeStr(c *models.DataSource) string {
	if c.FileType != nil {
		return *c.FileType
	}
	return ""
}

func (a *App) ListDataSources() ([]DataSourceSetting, error) {
	connections, err := services.ListDataSourcesByWorkspace()
	if err != nil {
		return nil, err
	}

	settings := make([]DataSourceSetting, 0, len(connections))
	for _, c := range connections {
		host := ""
		if c.Host != nil {
			host = *c.Host
		}
		port := 0
		if c.Port != nil {
			port = *c.Port
		}
		database := ""
		if c.Database != nil {
			database = *c.Database
		}
		username := ""
		if c.Username != nil {
			username = *c.Username
		}
		sslMode := ""
		if c.SSLMode != nil {
			sslMode = *c.SSLMode
		}

		explorationAllowed := true
		maxExplorationRounds := 2
		explorationSafety := "strict"
		var configStr string
		if c.Config != nil && *c.Config != "" {
			configStr = *c.Config
			var config models.DataSourceConfig
			if err := json.Unmarshal([]byte(*c.Config), &config); err == nil {
				explorationAllowed = config.ExplorationAllowed
				if config.MaxExplorationRounds > 0 {
					maxExplorationRounds = config.MaxExplorationRounds
				}
				if config.ExplorationSafety != "" {
					explorationSafety = config.ExplorationSafety
				}
			}
		}

		var extraStr string
		if c.Extra != nil {
			extraStr = *c.Extra
		}

		settings = append(settings, DataSourceSetting{
			ID:                   c.ID,
			Name:                 c.Name,
			Type:                 c.Type,
			Host:                 host,
			Port:                 port,
			Database:             database,
			Username:             username,
			SSLMode:              sslMode,
			IsDefault:            c.IsDefault,
			IsActive:             c.IsActive,
			Archived:             c.Archived,
			ExplorationAllowed:   explorationAllowed,
			MaxExplorationRounds: maxExplorationRounds,
			ExplorationSafety:    explorationSafety,
			Config:               configStr,
			Extra:                extraStr,
			FilePath:             filePathStr(c),
			FileType:             fileTypeStr(c),
		})
	}
	return settings, nil
}

// ListConnections returns the logical connections a bundle may name (HDVB
// §8.9.4). Names + dialects only; never a host, port, database, credential, or
// DSN.
func (a *App) ListConnections() ([]ConnectionInfo, error) {
	entries, err := services.ConnectionCatalogForDisplay()
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, ConnectionInfo{Name: e.Name, Dialect: e.Dialect})
	}
	return out, nil
}

func (a *App) CreateDataSource(name, dbType, host string, port int, database, username, password, sslMode, config, extra, filePath, fileType string) error {
	conn, err := services.CreateDataSource(name, dbType, host, port, database, username, password, sslMode, config, extra, filePath, fileType)
	if err != nil {
		return err
	}
	// Sandboxed builds: persist the security-scoped bookmark captured when the
	// file was chosen, so the data source keeps working across launches.
	return services.AttachFileAccess(conn.ID, filePath)
}

func (a *App) UpdateDataSource(id uint, name, host, database, username, password, sslMode, filePath, fileType string, port int, config, extra string) error {
	if _, err := services.UpdateDataSource(id, &name, &host, &port, &database, &username, &password, &sslMode, &config, &extra, &filePath, &fileType); err != nil {
		return err
	}
	return services.AttachFileAccess(id, filePath)
}

// PickDataFile opens a native open panel for a CSV/Excel file and, on a
// sandboxed build, captures a security-scoped bookmark so the resulting data
// source keeps read access after this launch. Returns "" if cancelled.
func (a *App) PickDataFile() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose a Data File",
		Filters: []runtime.FileFilter{
			{DisplayName: "Data files", Pattern: "*.csv;*.xlsx;*.xls"},
		},
	})
	if err != nil || path == "" {
		return path, err
	}
	if services.IsSandboxed() {
		bm, berr := services.CreateFileBookmark(path)
		if berr != nil {
			return path, fmt.Errorf("could not retain access to the file: %w", berr)
		}
		services.RememberPickedFileBookmark(path, bm)
	}
	return path, nil
}

// GetSupportedDBTypes returns metadata about all registered database types.
func (a *App) GetSupportedDBTypes() []services.DBTypeInfo {
	return services.GetSupportedDBTypes()
}

func (a *App) DeleteDataSource(id uint) error {
	return services.DeleteDataSource(id)
}

// ArchiveDataSource hides (archived=true) or restores (archived=false) a data
// source without deleting it. The current default cannot be archived.
func (a *App) ArchiveDataSource(id uint, archived bool) error {
	return services.SetDataSourceArchived(id, archived)
}

func (a *App) SetDefaultDataSource(id uint) error {
	return services.SetDefaultDataSource(id)
}

func (a *App) TestDataSource(id uint) (string, error) {
	conn, err := services.GetDataSourceByID(id)
	if err != nil {
		return "", err
	}

	if err := services.TestDataSource(conn); err != nil {
		return fmt.Sprintf("Connection failed: %v", err), nil
	}

	return "Connection successful.", nil
}

// TestNewDataSource tests a new connection using form fields without saving first.
func (a *App) TestNewDataSource(name, dbType, host string, port int, database, username, password, sslMode, extra, filePath, fileType string) (string, error) {
	conn := &models.DataSource{
		Name:     name,
		Type:     dbType,
		Host:     &host,
		Port:     &port,
		Database: &database,
		Username: &username,
		Password: &password,
		SSLMode:  &sslMode,
		FilePath: &filePath,
		FileType: &fileType,
		Extra:    &extra,
	}
	if err := services.TestDataSource(conn); err != nil {
		return fmt.Sprintf("Connection failed: %v", err), nil
	}
	return "Connection successful.", nil
}

// SchemaPreview represents a preview of a database schema for the Settings UI.
type SchemaPreview struct {
	ConnectionName string               `json:"connection_name"`
	TotalTables    int                  `json:"total_tables"`
	Tables         []SchemaTablePreview `json:"tables"`
}

type SchemaTablePreview struct {
	Name        string                `json:"name"`
	RowCount    int64                 `json:"row_count"`
	Columns     []SchemaColumnPreview `json:"columns"`
	Indexes     int                   `json:"indexes"`
	ForeignKeys int                   `json:"foreign_keys"`
}

type SchemaColumnPreview struct {
	Name         string `json:"name"`
	DataType     string `json:"data_type"`
	IsPrimaryKey bool   `json:"is_primary_key"`
	IsNullable   bool   `json:"is_nullable"`
}

func (a *App) GetSchemaPreview(id uint) (*SchemaPreview, error) {
	conn, err := services.GetDataSourceByID(id)
	if err != nil {
		return nil, err
	}

	schema, err := services.GetDataSchema(conn)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch schema: %w", err)
	}

	preview := &SchemaPreview{
		ConnectionName: conn.Name,
		TotalTables:    len(schema.Tables),
		Tables:         make([]SchemaTablePreview, 0),
	}

	for _, t := range schema.Tables {
		cols := make([]SchemaColumnPreview, 0)
		for _, c := range t.Columns {
			cols = append(cols, SchemaColumnPreview{
				Name:         c.Name,
				DataType:     c.DataType,
				IsPrimaryKey: c.IsPrimaryKey,
				IsNullable:   c.IsNullable,
			})
		}
		preview.Tables = append(preview.Tables, SchemaTablePreview{
			Name:        t.Name,
			RowCount:    t.RowCount,
			Columns:     cols,
			Indexes:     len(t.Indexes),
			ForeignKeys: len(t.ForeignKeys),
		})
	}

	return preview, nil
}

// ==================== Google Sheets OAuth ====================
//
// NOTE: There is deliberately no raw "ExecuteQuery" binding here. Every path
// that executes SQL against a configured data source must funnel through
// services.ExecuteSQLWithMode, which enforces the Data Source Read-Only
// Invariant via engine.ValidateReadOnlySQL (AGENT_READ_FIRST.md §0). Do not
// reintroduce a direct sql.Open/db.Query binding — it bypasses the single
// read-only choke point. (Removed 2026-08-24 — see TECH_REVIEW_20260824.md F-1.)

// StartGoogleSheetsAuth begins the OAuth2 loopback flow for a saved data source.
// Opens the default browser to Google's consent screen; Google redirects to
// localhost and we catch the token. Returns the auth URL for the browser.
func (a *App) StartGoogleSheetsAuth(dataSourceID uint) (map[string]interface{}, error) {
	authURL, resultCh, err := services.StartLoopbackServer(a.ctx)
	if err != nil {
		return nil, err
	}

	go func() {
		result := <-resultCh
		if result.Error != nil {
			runtime.EventsEmit(a.ctx, "googleAuthError", map[string]interface{}{
				"dataSourceID": dataSourceID,
				"error":        result.Error.Error(),
			})
			return
		}
		if err := services.StoreAuthConfig(dataSourceID, result.Token); err != nil {
			runtime.EventsEmit(a.ctx, "googleAuthError", map[string]interface{}{
				"dataSourceID": dataSourceID,
				"error":        fmt.Sprintf("failed to store token: %v", err),
			})
			return
		}
		runtime.EventsEmit(a.ctx, "googleAuthComplete", map[string]interface{}{
			"dataSourceID": dataSourceID,
		})
	}()

	return map[string]interface{}{
		"auth_url": authURL,
	}, nil
}

// CancelGoogleSheetsAuth cancels an in-flight auth flow.
// The loopback server self-terminates when the callback arrives or the app exits.
func (a *App) CancelGoogleSheetsAuth(dataSourceID uint) error {
	return nil
}

// RevokeGoogleSheetsAuth removes OAuth tokens for a data source and revokes
// them with Google (best-effort).
func (a *App) RevokeGoogleSheetsAuth(dataSourceID uint) error {
	tok, _ := services.LoadAuthConfig(dataSourceID)
	if tok != nil {
		_ = services.RevokeToken(tok) // best-effort; ignore errors
	}
	return services.ClearAuthConfig(dataSourceID)
}

// StartGoogleSheetsAuthTemp is like StartGoogleSheetsAuth but for unsaved
// connections. Uses a string sessionID for in-memory storage.
func (a *App) StartGoogleSheetsAuthTemp(sessionID string) (map[string]interface{}, error) {
	authURL, resultCh, err := services.StartLoopbackServer(a.ctx)
	if err != nil {
		return nil, err
	}

	go func() {
		result := <-resultCh
		if result.Error != nil {
			runtime.EventsEmit(a.ctx, "googleAuthError", map[string]interface{}{
				"sessionID": sessionID,
				"error":     result.Error.Error(),
			})
			return
		}
		services.StoreTempAuthConfig(sessionID, result.Token)
		runtime.EventsEmit(a.ctx, "googleAuthComplete", map[string]interface{}{
			"sessionID": sessionID,
		})
	}()

	return map[string]interface{}{
		"auth_url": authURL,
	}, nil
}

// MigrateGoogleAuthConfig moves a temp session's OAuth token into the real
// data source DB record. Call this after saving a new Google Sheets connection.
func (a *App) MigrateGoogleAuthConfig(sessionID string, dataSourceID uint) error {
	return services.MigrateTempAuthToDB(sessionID, dataSourceID)
}

// CancelGoogleSheetsAuthTemp cancels an in-flight temp-session auth flow.
func (a *App) CancelGoogleSheetsAuthTemp(sessionID string) error {
	return nil
}

// ==================== General Settings ====================

// ExportConversationPDF triggers the native print dialog for PDF export.
func (a *App) ExportConversationPDF() {
	runtime.WindowPrint(a.ctx)
}

// ExportConversationHTML generates a standalone HTML file for the conversation
// and opens a save dialog. Returns an error string if something goes wrong, or
// empty string on success / user cancel.
func (a *App) ExportConversationHTML(conversationID uint) string {
	conv, err := services.GetConversationByID(conversationID)
	if err != nil {
		return err.Error()
	}
	messages, err := services.GetConversationMessages(conversationID)
	if err != nil {
		return err.Error()
	}

	// Resolve provider and data source display names
	providerName, dataSourceName := resolveExportNames(conv)

	htmlContent := services.BuildConversationHTML(conv, messages, providerName, dataSourceName)

	// Suggest a filename based on the conversation title
	title := "Untitled"
	if conv.Title != nil && *conv.Title != "" {
		title = *conv.Title
	}
	sanitized := sanitizeFilename(title)

	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: sanitized + ".html",
		Title:           "Export as HTML",
		Filters: []runtime.FileFilter{
			{DisplayName: "HTML Files (*.html)", Pattern: "*.html"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		// User cancelled — not an error
		return ""
	}

	if err := writeFile(path, htmlContent); err != nil {
		return err.Error()
	}
	return ""
}

// ExportConversationMarkdown generates a Markdown file for the conversation
// and opens a save dialog. Returns an error string if something goes wrong, or
// empty string on success / user cancel.
func (a *App) ExportConversationMarkdown(conversationID uint) string {
	conv, err := services.GetConversationByID(conversationID)
	if err != nil {
		return err.Error()
	}
	messages, err := services.GetConversationMessages(conversationID)
	if err != nil {
		return err.Error()
	}

	providerName, dataSourceName := resolveExportNames(conv)

	mdContent := services.BuildConversationMarkdown(conv, messages, providerName, dataSourceName)

	title := "Untitled"
	if conv.Title != nil && *conv.Title != "" {
		title = *conv.Title
	}
	sanitized := sanitizeFilename(title)

	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: sanitized + ".md",
		Title:           "Export as Markdown",
		Filters: []runtime.FileFilter{
			{DisplayName: "Markdown Files (*.md)", Pattern: "*.md"},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return ""
	}

	if err := writeFile(path, mdContent); err != nil {
		return err.Error()
	}
	return ""
}

// GetConversationMarkdown renders the conversation as Markdown and returns it
// without touching the filesystem. "Send to Benjamin" (ExportMenu.svelte) uses
// it to build the body of the outgoing mail, so the text matches Export as
// Markdown exactly.
func (a *App) GetConversationMarkdown(conversationID uint) (string, error) {
	conv, err := services.GetConversationByID(conversationID)
	if err != nil {
		return "", err
	}
	messages, err := services.GetConversationMessages(conversationID)
	if err != nil {
		return "", err
	}

	providerName, dataSourceName := resolveExportNames(conv)

	return services.BuildConversationMarkdown(conv, messages, providerName, dataSourceName), nil
}

// resolveExportNames looks up the display names for the conversation's LLM
// provider and data source. Both fields are optional; returns empty strings
// for nil IDs.
func resolveExportNames(conv *models.Conversation) (string, string) {
	var providerName, dataSourceName string
	if conv.LLMProviderID != nil {
		if p, err := services.GetLLMProviderByID(*conv.LLMProviderID); err == nil && p != nil {
			providerName = p.Name
		}
	}
	if conv.DataSourceID != nil {
		if ds, err := services.GetDataSourceByID(*conv.DataSourceID); err == nil && ds != nil {
			dataSourceName = ds.Name
		}
	}
	return providerName, dataSourceName
}

// sanitizeFilename replaces characters unsafe for filenames with a safe
// alternative, keeping the result readable.
func sanitizeFilename(name string) string {
	re := strings.NewReplacer(
		"/", "-", "\\", "-", ":", "-", "*", "-", "?", "-",
		"\"", "", "<", "-", ">", "-", "|", "-",
	)
	return strings.TrimSpace(re.Replace(name))
}

// writeFile is a small helper to write string content to a file path.
func writeFile(path, content string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

// writeFileBytes writes raw binary content to a file path. Used by the Viz
// Page bundle export, whose output is a zip archive rather than text.
func writeFileBytes(path string, content []byte) error {
	return os.WriteFile(path, content, 0o644)
}

// GetAppSetting returns the value for a single app setting key.
func (a *App) GetAppSetting(key string) (string, error) {
	return services.GetAppSetting(key)
}

// SetAppSetting upserts a single app setting key.
func (a *App) SetAppSetting(key, value string) error {
	return services.SetAppSetting(key, value)
}

// ==================== Agent Loop Config ====================

// AgentLoopConfigField is metadata for one configurable field.
type AgentLoopConfigField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Section     string `json:"section"`
}

// AgentLoopConfigJSON holds the merged config plus field metadata for the frontend.
type AgentLoopConfigJSON struct {
	Config *models.AgentLoopConfig `json:"config"`
	Fields []AgentLoopConfigField  `json:"fields"`
}

// GetAgentLoopConfig returns the merged config (defaults + user overrides)
// plus field metadata so the frontend can render labels and tooltips.
func (a *App) GetAgentLoopConfig() (*AgentLoopConfigJSON, error) {
	cfg, err := services.GetAgentLoopConfig()
	if err != nil {
		return nil, err
	}
	svcFields := services.AgentLoopConfigFields()
	fields := make([]AgentLoopConfigField, len(svcFields))
	for i, f := range svcFields {
		fields[i] = AgentLoopConfigField{
			Key:         f.Key,
			Label:       f.Label,
			Description: f.Description,
			Section:     f.Section,
		}
	}
	return &AgentLoopConfigJSON{
		Config: cfg,
		Fields: fields,
	}, nil
}

// SetAgentLoopConfigKey upserts a single agent loop config key.
func (a *App) SetAgentLoopConfigKey(key, value string) error {
	return services.SetAgentLoopConfigKey(key, value)
}

// ResetAgentLoopConfigKey resets a single field to its hardcoded default.
func (a *App) ResetAgentLoopConfigKey(key string) error {
	return services.SetAgentLoopConfigKey(key, "") // empty value triggers default revert
}

// ResetAllAgentLoopConfig deletes all user overrides.
func (a *App) ResetAllAgentLoopConfig() error {
	return services.ResetAgentLoopConfig()
}

type GeneralSettings struct {
	AppName            string `json:"app_name"`
	AppVersion         string `json:"app_version"`
	DefaultLLMProvider string `json:"default_llm_provider"`
	Theme              string `json:"theme"`
	Accent             string `json:"accent"`
	Scale              string `json:"scale"`
	Language           string `json:"language"`
}

// GetAppVersion returns the running app version, injected at build time via ldflags.
func (a *App) GetAppVersion() string {
	return appVersion
}

// ShouldShowGettingStarted reports whether the Getting Started landing page must
// be shown on *every* launch. It is driven by the YOURQL_SHOW_GETTING_STARTED
// environment variable (loaded from .env), so it can be toggled for testing
// without touching persisted settings.
//
// When this is false, the page is shown only on the very first launch; the
// frontend tracks that with the app_settings key "getting_started_seen".
func (a *App) ShouldShowGettingStarted() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("YOURQL_SHOW_GETTING_STARTED"))) {
	case "1", "true", "yes", "on", "always":
		return true
	default:
		return false
	}
}

// GetGeneralSettings returns persisted settings from the local database.
func (a *App) GetGeneralSettings() GeneralSettings {
	settings := GeneralSettings{
		AppName:            "YourQL",
		AppVersion:         appVersion,
		DefaultLLMProvider: "openai",
		Theme:              "light",
		Accent:             "#0288d1",
		Scale:              "medium",
		Language:           "en",
	}
	if v, err := services.GetAppSetting("theme"); err == nil && v != "" {
		settings.Theme = v
	}
	if v, err := services.GetAppSetting("accent"); err == nil && v != "" {
		settings.Accent = v
	}
	if v, err := services.GetAppSetting("scale"); err == nil && v != "" {
		settings.Scale = v
	}
	return settings
}

// UpdateGeneralSettings persists the provided settings to the local database.
func (a *App) UpdateGeneralSettings(settings GeneralSettings) error {
	if settings.Theme != "" {
		if err := services.SetAppSetting("theme", settings.Theme); err != nil {
			return err
		}
	}
	if settings.Accent != "" {
		if err := services.SetAppSetting("accent", settings.Accent); err != nil {
			return err
		}
	}
	if settings.Scale != "" {
		if err := services.SetAppSetting("scale", settings.Scale); err != nil {
			return err
		}
	}
	return nil
}

// GetDiscussionDefaults returns the user's configured defaults for new discussions.
func (a *App) GetDiscussionDefaults() (*models.DiscussionDefaults, error) {
	return services.GetDiscussionDefaults()
}

// UpdateDiscussionDefaults persists a batch of default discussion settings.
// Only non-nil fields are updated; pass nil to leave a field unchanged.
func (a *App) UpdateDiscussionDefaults(defaults models.DiscussionDefaults) error {
	if defaults.LLMProviderID != nil {
		if err := services.SetDiscussionDefault("llm_provider_id",
			fmt.Sprintf("%d", *defaults.LLMProviderID)); err != nil {
			return err
		}
	}
	if defaults.DataSourceID != nil {
		if err := services.SetDiscussionDefault("data_source_id",
			fmt.Sprintf("%d", *defaults.DataSourceID)); err != nil {
			return err
		}
	}
	if defaults.MaxContextMessages != nil {
		if err := services.SetDiscussionDefault("max_context_messages",
			fmt.Sprintf("%d", *defaults.MaxContextMessages)); err != nil {
			return err
		}
	}
	if defaults.MaxMessages != nil {
		if err := services.SetDiscussionDefault("max_messages",
			fmt.Sprintf("%d", *defaults.MaxMessages)); err != nil {
			return err
		}
	}
	if defaults.Summarize != nil {
		if err := services.SetDiscussionDefault("summarize",
			fmt.Sprintf("%t", *defaults.Summarize)); err != nil {
			return err
		}
	}
	if defaults.VizEnabled != nil {
		if err := services.SetDiscussionDefault("viz_enabled",
			fmt.Sprintf("%t", *defaults.VizEnabled)); err != nil {
			return err
		}
	}
	if defaults.TechDetails != nil {
		if err := services.SetDiscussionDefault("tech_details",
			fmt.Sprintf("%t", *defaults.TechDetails)); err != nil {
			return err
		}
	}
	if defaults.ContextDetails != nil {
		if err := services.SetDiscussionDefault("context_details",
			fmt.Sprintf("%t", *defaults.ContextDetails)); err != nil {
			return err
		}
	}
	if defaults.StreamingEnabled != nil {
		if err := services.SetDiscussionDefault("streaming_enabled",
			fmt.Sprintf("%t", *defaults.StreamingEnabled)); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Auto-updater
// ---------------------------------------------------------------------------

// CheckForUpdate queries the GitHub Releases API for a newer version. It is
// unavailable in Mac App Store builds, where Apple delivers updates.
func (a *App) CheckForUpdate() (*services.UpdateInfo, error) {
	if services.IsAppStoreBuild {
		return nil, fmt.Errorf("updates are delivered by the App Store")
	}
	return services.CheckForUpdate(appVersion)
}

// DownloadUpdate downloads and verifies the new release asset. It is
// unavailable in Mac App Store builds, which must not install code from
// outside the store.
func (a *App) DownloadUpdate(downloadURL, expectedSHA256 string) error {
	if services.IsAppStoreBuild {
		return fmt.Errorf("updates are delivered by the App Store")
	}
	return services.DownloadUpdate(downloadURL, expectedSHA256)
}

// PerformUpgradeRestart runs the OS-specific upgrade script and exits the app.
// It is unavailable in Mac App Store builds.
func (a *App) PerformUpgradeRestart() error {
	if services.IsAppStoreBuild {
		return fmt.Errorf("updates are delivered by the App Store")
	}
	return services.PerformUpgradeRestart()
}

// IsAppStoreBuild reports whether this build is distributed through the Mac
// App Store. The UI hides the self-updater when true.
func (a *App) IsAppStoreBuild() bool {
	return services.IsAppStoreBuild
}

// IsHomebrewManaged reports whether this copy was installed by Homebrew as a
// cask. When true the UI keeps the update *check* but replaces the
// download-and-install action with `brew upgrade --cask yourql`, so the app and
// Homebrew never fight over the same bundle.
func (a *App) IsHomebrewManaged() bool {
	if services.IsAppStoreBuild {
		return false
	}
	return services.IsHomebrewManaged()
}

// ---------------------------------------------------------------------------
// Diagnostic Logging
// ---------------------------------------------------------------------------

// GetLoggingEnabled returns whether diagnostic file logging is enabled.
func (a *App) GetLoggingEnabled() (bool, error) {
	val, err := services.GetAppSetting("logging_enabled")
	if err != nil {
		return false, err
	}
	return val == "true", nil
}

// SetLoggingEnabled toggles diagnostic file logging. Changes take effect
// after the app is restarted.
func (a *App) SetLoggingEnabled(enabled bool) error {
	val := "false"
	if enabled {
		val = "true"
	}
	return services.SetAppSetting("logging_enabled", val)
}

// ExportLog opens a native save dialog and writes the diagnostic log
// file to the user-chosen path.
// Returns:
//
//	""         — success (file was saved)
//	"empty"    — log file doesn't exist or has no content
//	any other  — error message for the frontend to display
func (a *App) ExportLog() string {
	logPath := filepath.Join(os.Getenv("HOME"), ".yourql", "yourql.log")

	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "empty"
		}
		return fmt.Sprintf("Failed to read log file: %v", err)
	}

	if len(data) == 0 {
		return "empty"
	}

	now := time.Now().Format("2006-01-02")
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: "yourql-log-" + now + ".log",
		Title:           "Export Diagnostic Log",
		Filters: []runtime.FileFilter{
			{DisplayName: "Log Files (*.log)", Pattern: "*.log"},
		},
	})
	if err != nil {
		return fmt.Sprintf("Failed to open save dialog: %v", err)
	}
	if path == "" {
		return ""
	}

	if err := writeFile(path, string(data)); err != nil {
		return fmt.Sprintf("Failed to write log file: %v", err)
	}

	return ""
}

// ClearLog truncates the diagnostic log file. If the file is currently
// open for writing (logging enabled), the handle is used for safe
// truncation. Otherwise the file is truncated via os.WriteFile.
func (a *App) ClearLog() error {
	logPath := filepath.Join(os.Getenv("HOME"), ".yourql", "yourql.log")

	logFileMu.Lock()
	defer logFileMu.Unlock()

	if logFile != nil {
		if _, err := logFile.Seek(0, 0); err != nil {
			return fmt.Errorf("failed to seek log file for truncation: %w", err)
		}
		if err := logFile.Truncate(0); err != nil {
			return fmt.Errorf("failed to truncate log file: %w", err)
		}
		if _, err := logFile.Seek(0, 0); err != nil {
			return fmt.Errorf("failed to reset log file position: %w", err)
		}
	} else {
		if err := os.WriteFile(logPath, nil, 0600); err != nil {
			// File doesn't exist — not an error
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("failed to clear log file: %w", err)
		}
	}

	slog.Info("log file cleared", "path", logPath)
	return nil
}

// GetDetailedLoggingEnabled reports whether detailed (forensic) logging is on.
// Detailed logging records every LLM request/response (raw JSON), every
// data-source query and its result data, and every Viz Page builder round to
// the diagnostic_log table.
func (a *App) GetDetailedLoggingEnabled() (bool, error) {
	val, err := services.GetAppSetting("detailed_logging_enabled")
	if err != nil {
		return false, err
	}
	return val == "true", nil
}

// SetDetailedLoggingEnabled turns detailed logging on/off. Takes effect
// immediately (no restart required).
func (a *App) SetDetailedLoggingEnabled(enabled bool) error {
	return services.SetDiagnosticLoggingEnabled(enabled)
}

// GetDetailedLogCount returns how many records are stored in the detailed log.
func (a *App) GetDetailedLogCount() (int64, error) {
	return services.DiagnosticLogCount()
}

// ClearDetailedLog deletes every record from the detailed log.
func (a *App) ClearDetailedLog() error {
	return services.ClearDiagnosticLog()
}

// ExportDetailedLog opens a native save dialog and writes the full detailed log
// as newline-delimited JSON (one complete record per line).
// Returns "" on success or user-cancel, "empty" when there is nothing to
// export, or an error message string.
func (a *App) ExportDetailedLog() string {
	dump, n, err := services.DiagnosticLogDump()
	if err != nil {
		return fmt.Sprintf("Failed to read detailed log: %v", err)
	}
	if n == 0 {
		return "empty"
	}

	now := time.Now().Format("2006-01-02-150405")
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: "yourql-detailed-log-" + now + ".jsonl",
		Title:           "Export Detailed Diagnostic Log",
		Filters: []runtime.FileFilter{
			{DisplayName: "JSON Lines (*.jsonl)", Pattern: "*.jsonl"},
			{DisplayName: "Text Files (*.txt)", Pattern: "*.txt"},
		},
	})
	if err != nil {
		return fmt.Sprintf("Failed to open save dialog: %v", err)
	}
	if path == "" {
		return ""
	}
	if err := writeFile(path, dump); err != nil {
		return fmt.Sprintf("Failed to write detailed log: %v", err)
	}
	return ""
}

// ==================== Full Database Export ====================

// ExportDatabase exports the full YourQL database to an Excel workbook (.xlsx)
// or a zipped set of CSVs. Returns an empty string on success or user-cancel,
// or an error message string on failure.
//
// format is "xlsx" or "csv". tables is the list of table names to include —
// relevant for CSV only (Excel always includes every table); pass nil/empty
// to export everything. includeCredentials controls whether sensitive columns
// (api_key, password, auth_config, extra) and secret-shaped JSON keys are
// stripped from the output.
func (a *App) ExportDatabase(format string, tables []string, includeCredentials bool) string {
	var defaultExt, title, filterName, filterPattern string

	switch format {
	case "xlsx":
		defaultExt = ".xlsx"
		title = "Export as Excel"
		filterName = "Excel Files (*.xlsx)"
		filterPattern = "*.xlsx"
	case "csv":
		defaultExt = ".zip"
		title = "Export as CSV (ZIP)"
		filterName = "ZIP Files (*.zip)"
		filterPattern = "*.zip"
	default:
		return "unsupported format: " + format
	}

	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: "YourQL-export" + defaultExt,
		Title:           title,
		Filters: []runtime.FileFilter{
			{DisplayName: filterName, Pattern: filterPattern},
		},
	})
	if err != nil {
		return err.Error()
	}
	if path == "" {
		return "" // user cancelled
	}

	switch format {
	case "xlsx":
		if err := services.ExportDatabaseXLSX(path, includeCredentials); err != nil {
			return err.Error()
		}
	case "csv":
		if err := services.ExportDatabaseCSV(path, tables, includeCredentials); err != nil {
			return err.Error()
		}
	}

	return ""
}

// ==================== Application Database Switching ====================

// GetActiveDatabaseInfo returns the path of the currently active app
// database and whether it's the default (unmodified) location.
func (a *App) GetActiveDatabaseInfo() (*services.ActiveDatabaseInfo, error) {
	return services.GetActiveDatabaseInfo()
}

// PickNewDatabaseLocation opens a native "Save File" dialog so the user can
// choose where a new blank database should live. The file need not exist
// yet. Returns the chosen path, or "" if cancelled.
func (a *App) PickNewDatabaseLocation() (string, error) {
	return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Create New YourQL Database",
		DefaultFilename: "yourql.db",
		Filters: []runtime.FileFilter{
			{DisplayName: "SQLite Database (*.db)", Pattern: "*.db"},
		},
	})
}

// PickExistingDatabaseFile opens a native "Open File" dialog for selecting
// an existing yourql.db to switch to. Returns the chosen path, or "" if
// cancelled.
func (a *App) PickExistingDatabaseFile() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose YourQL Database",
		Filters: []runtime.FileFilter{
			{DisplayName: "SQLite Database (*.db)", Pattern: "*.db"},
		},
	})
}

// NeedsDatabaseImport reports whether the first-launch "import an existing
// database" prompt should be shown. True only on a sandboxed Mac App Store
// build, and only until the user has resolved it once (see
// SkipDatabaseImport / PickAndImportDatabase).
func (a *App) NeedsDatabaseImport() bool {
	return services.NeedsDatabaseImport()
}

// PickAndImportDatabase opens a native "Open File" dialog for an existing
// YourQL database, copies it into the sandbox container, and restarts the app
// to open it. Returns the imported path, or "" if the user cancelled (in which
// case the prompt is NOT marked as resolved and can be shown again).
func (a *App) PickAndImportDatabase() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose YourQL Database to Import",
		Filters: []runtime.FileFilter{
			{DisplayName: "SQLite Database (*.db)", Pattern: "*.db"},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // cancelled — leave the prompt unresolved
	}
	if err := services.ImportDatabaseFrom(path); err != nil {
		return "", err
	}
	// The running process still holds the previous database open; relaunch so
	// the imported one is loaded. In wails dev this returns a manual-restart
	// message, which the caller can surface.
	if err := services.RestartApp(); err != nil {
		return path, err
	}
	return path, nil
}

// SkipDatabaseImport records that the user chose to start with a fresh
// database, so the first-launch import prompt is not shown again.
func (a *App) SkipDatabaseImport() error {
	return services.SkipDatabaseImport()
}

// CreateAndSwitchToNewDatabase creates a blank, fully-migrated database at
// path (refusing to overwrite a non-empty existing file), points YourQL at
// it via the pointer file, and restarts the app.
func (a *App) CreateAndSwitchToNewDatabase(path string) error {
	if err := models.CreateBlankDatabaseAt(path); err != nil {
		return err
	}
	return services.SwitchActiveDatabase(path)
}

// SwitchToExistingDatabase points YourQL at an existing SQLite file and
// restarts. Does not validate the file is a YourQL database — migrate()
// will run against whatever file it points at on the next launch, and
// migrate() is always additive/idempotent.
func (a *App) SwitchToExistingDatabase(path string) error {
	return services.SwitchActiveDatabase(path)
}

// ResetToDefaultDatabase clears the pointer file, returning YourQL to its
// default ~/.yourql/yourql.db on next launch, and restarts.
func (a *App) ResetToDefaultDatabase() error {
	return services.ResetToDefaultDatabase()
}
