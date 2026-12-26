package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"YourQL/pkg/engine"
	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// VizPageBuilderConfig parameterizes a builder run.
type VizPageBuilderConfig struct {
	DataSourceID  int64         `json:"data_source_id"`
	ProviderID    *int64        `json:"provider_id"`
	Prompt        string        `json:"prompt"`
	Description   string        `json:"description"`
	Current       *VizPageInput `json:"current"` // edit mode when non-nil
	Theme         string        `json:"theme"`
	MaxIterations int           `json:"max_iterations"`

	// VizPageID, when > 0, makes the builder update that existing page instead
	// of creating a new one (used by the per-page chat).
	VizPageID int64 `json:"viz_page_id,omitempty"`

	// History is the prior chat thread, replayed before the new prompt so the
	// model can discuss and revise the report across turns. Chat mode only.
	History []VizPageBuilderTurn `json:"history,omitempty"`
}

// VizPageBuilderTurn is one prior message replayed into a chat turn's context.
type VizPageBuilderTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// VizPageBuilderEvent is a progress event emitted during a build.
type VizPageBuilderEvent struct {
	Type     string `json:"type"` // phase | artifact | tool | error | done
	Phase    string `json:"phase,omitempty"`
	Message  string `json:"message,omitempty"`
	Artifact string `json:"artifact,omitempty"`
}

// VizPageBuilderResult is the outcome of a builder run.
type VizPageBuilderResult struct {
	YAMLText   string                     `json:"yaml_text"`
	SQLText    string                     `json:"sql_text"`
	HTMLText   string                     `json:"html_text"`
	Summary    string                     `json:"summary"`
	VizPageID  int64                      `json:"viz_page_id,omitempty"`
	Preview    *VizPageRefreshResult      `json:"preview,omitempty"`
	Validation []vizpages.ValidationError `json:"validation,omitempty"`
	ProviderID *int64                     `json:"llm_provider_id,omitempty"`
}

// BuildVizPage runs the LLM-backed builder over the three artifacts. It never
// executes the HTML (only preview does, inside the sandbox) and never executes
// a write statement.
func BuildVizPage(ctx context.Context, cfg VizPageBuilderConfig, onEvent func(VizPageBuilderEvent)) (*VizPageBuilderResult, error) {
	emit := func(e VizPageBuilderEvent) {
		if onEvent != nil {
			onEvent(e)
		}
	}

	if cfg.DataSourceID == 0 {
		return nil, fmt.Errorf("no data source selected")
	}
	conn, err := GetDataSourceByID(uint(cfg.DataSourceID))
	if err != nil {
		return nil, fmt.Errorf("data source unavailable: %w", err)
	}

	var provider *models.LLMProvider
	if cfg.ProviderID != nil {
		provider, err = GetLLMProviderByID(uint(*cfg.ProviderID))
	} else {
		provider, err = GetDefaultLLMProvider()
	}
	if err != nil {
		return nil, fmt.Errorf("no LLM provider available: %w", err)
	}
	if provider == nil {
		return nil, fmt.Errorf("no LLM provider configured")
	}
	client, err := builderClient(provider, "")
	if err != nil {
		return nil, err
	}

	emit(VizPageBuilderEvent{Type: "phase", Phase: "schema", Message: "Introspecting schema"})
	schema, _ := GetDataSchema(conn)
	schemaText := formatSchemaCompact(schema, conn)

	state := &builderState{
		cfg:            cfg,
		connectionName: connectionKey(conn.Name),
		dialect:        vizpages.DialectForDataSource(conn.Type),
	}
	if cfg.VizPageID > 0 {
		// Chat/edit target: save_vizpage updates this page rather than creating
		// a new one.
		state.savedID = cfg.VizPageID
	}
	if cfg.Current != nil {
		state.yamlText = cfg.Current.YAMLText
		state.sqlText = cfg.Current.SQLText
		state.htmlText = cfg.Current.HTMLText
	}

	// Tell the model which author-uploaded assets this dashboard already has, so
	// it can reference them by relative path instead of inventing names.
	var assetNames []string
	if cfg.VizPageID > 0 {
		if assets, aerr := ListVizPageUserAssets(cfg.VizPageID); aerr == nil {
			for _, a := range assets {
				assetNames = append(assetNames, a.Name)
			}
		}
		if ua, uerr := LoadVizPageUserAssets(cfg.VizPageID); uerr == nil {
			state.userAssets = ua
		}
	}

	refs := VizPageRegistryRefs()
	tools := vizpages.BuilderTools(refs)

	// In edit mode the seeded page may already be invalid (e.g. a JavaScript
	// syntax error). Normalize/repair it, then tell the model up front so it fixes
	// the problem instead of assuming the existing artifacts are fine.
	var currentErrs vizpages.ValidationErrors
	if cfg.Current != nil {
		_, currentErrs = state.parseAndValidate(emit)
	}

	system := vizpages.BuilderSystemPrompt(refs) + "\n\n" + schemaText
	user := vizpages.BuilderUserPrompt(cfg.Prompt, cfg.Description, conn.Name, schemaText, state.currentBundle())
	if len(assetNames) > 0 {
		user += "\nThis dashboard has author-uploaded assets. You may reference them by these exact bundle-relative paths: " + strings.Join(assetNames, ", ") + ". For images/fonts/CSS use the relative path (e.g. <img src=\"assets/" + assetNames[0] + "\">); for GeoJSON/JSON/CSV/text read them with window.DataVizBundle.asset(\"<name>\") or assetText(\"<name>\") rather than fetch().\n"
	}
	user += connectionPromptBlock(state.connectionName, state.dialect)
	if currentErrs.HasErrors() {
		user += "\n\nIMPORTANT — the page you are editing currently FAILS validation. You MUST fix every problem below by calling the matching write_* tool with a corrected full artifact (do not paste artifacts in your reply):\n" + vizpages.FormatValidationErrors(currentErrs)
	}

	messages := []engine.ChatMessage{
		{Role: "system", Content: system},
	}
	// Replay the prior chat thread so the model can discuss and revise across
	// turns instead of starting fresh each message.
	for _, turn := range cfg.History {
		role := turn.Role
		if role != "user" && role != "assistant" {
			continue
		}
		if strings.TrimSpace(turn.Content) == "" {
			continue
		}
		messages = append(messages, engine.ChatMessage{Role: role, Content: turn.Content})
	}
	messages = append(messages, engine.ChatMessage{Role: "user", Content: user})

	maxIter := cfg.MaxIterations
	if maxIter <= 0 {
		maxIter = 16
	}

	// Split the round budget: maxIter authoring rounds, then a short
	// finalization window. A model that keeps calling tools — most often
	// extending a large HTML document with edit_artifact — can otherwise spend
	// every round and stop with an artifact still unwritten (usually the YAML
	// manifest), failing the build with "the YAML manifest has not been
	// written". In the window we inject a budget warning before each round so
	// the model writes what is missing instead of polishing what already exists.
	const finalizeRounds = 4
	totalRounds := maxIter + finalizeRounds

	// A stalled stream (the provider stopped sending bytes for the idle
	// timeout) is retryable: the round committed no output, so it can be
	// re-run. Bound the retries so a permanently-silent provider still fails
	// with a clear message instead of looping forever.
	const maxStalledRounds = 2

	result := &VizPageBuilderResult{}

	// Reasoning-starvation guard: some reasoning models (e.g. GLM via
	// OpenRouter) count hidden reasoning tokens against max_tokens and can
	// spend the entire budget on thinking, returning finish_reason=length with
	// no content and no tool call. After the first such round we retry once with
	// reasoning disabled; if it happens again we fail fast instead of burning
	// every round (and many minutes) on identical failures.
	starvedRounds := 0
	reasoningEscalated := false
	stalledRounds := 0

	for i := 0; i < totalRounds; i++ {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if i >= maxIter {
			if n := state.finalizeNudge(totalRounds - i); n != "" && (len(messages) == 0 || messages[len(messages)-1].Content != n) {
				messages = append(messages, engine.ChatMessage{Role: "user", Content: n})
				emit(VizPageBuilderEvent{Type: "phase", Phase: "nudge", Message: state.statusSummary()})
			}
		}
		emit(VizPageBuilderEvent{Type: "phase", Phase: "thinking", Message: fmt.Sprintf("Round %d", i+1)})
		msg, reqJSON, respJSON, err := callBuilderLLM(ctx, client, messages, tools, emit)
		if err != nil {
			DiagnosticLog(DiagCategoryVizPage, "llm_error", fmt.Sprintf("Round %d", i+1), reqJSON+"\n\n"+respJSON, 0, err.Error(), 0)
			// A stalled stream is retryable: the round produced no committed
			// output. On the first stall we also disable hidden reasoning
			// (copy-on-write) if it was on, since an unbounded reasoning pause
			// is one cause of the silence. This replaces the old behaviour of
			// aborting the entire build on the client's absolute timeout.
			if errors.Is(err, ErrStreamStalled) && ctx.Err() == nil && stalledRounds < maxStalledRounds {
				stalledRounds++
				if !reasoningEscalated {
					reasoningEscalated = true
					if nc, cerr := builderClient(provider, "none"); cerr == nil {
						client = nc
					}
					emit(VizPageBuilderEvent{Type: "phase", Phase: "reasoning", Message: "Model stream stalled — retrying with reasoning disabled"})
				} else {
					emit(VizPageBuilderEvent{Type: "phase", Phase: "retry", Message: "Model stream stalled — retrying the round"})
				}
				DiagnosticLog(DiagCategoryVizPage, "stream_stalled", fmt.Sprintf("Round %d", i+1), "", 0, "retrying stalled round", 0)
				i-- // redo this round
				continue
			}
			emit(VizPageBuilderEvent{Type: "error", Message: err.Error()})
			return result, err
		}
		if msg != nil {
			logBuilderAssistant(i+1, msg)
		}
		if msg == nil || len(msg.ToolCalls) == 0 {
			if msg != nil && msg.Content != "" {
				result.Summary = msg.Content
			}
			truncated := msg != nil && msg.FinishReason == "length"
			reasoningStarved := isReasoningStarved(msg)
			if reasoningStarved {
				starvedRounds++
				if !reasoningEscalated && starvedRounds == 1 {
					reasoningEscalated = true
					if nc, cerr := builderClient(provider, "none"); cerr == nil {
						client = nc
					}
					emit(VizPageBuilderEvent{Type: "phase", Phase: "reasoning", Message: "Model spent its output on hidden reasoning — retrying with reasoning disabled"})
					DiagnosticLog(DiagCategoryVizPage, "reasoning_starved", fmt.Sprintf("Round %d", i+1), "", 0, "escalating: reasoning disabled for retry", 0)
				} else if starvedRounds >= 2 {
					serr := fmt.Errorf("model %q is spending its entire output budget on hidden reasoning and produced no tool call across %d consecutive rounds. Lower its Reasoning effort in Settings → Model Configurations, raise Max Tokens, or choose a different model", providerModelName(provider), starvedRounds)
					DiagnosticLog(DiagCategoryVizPage, "reasoning_starved", fmt.Sprintf("Round %d", i+1), "", 0, serr.Error(), 0)
					emit(VizPageBuilderEvent{Type: "error", Message: serr.Error()})
					return result, serr
				}
			} else {
				starvedRounds = 0
			}
			// Some models print the artifact in their reply text instead of passing
			// it as a tool argument. Recover any fenced blocks so the build can move
			// forward rather than looping forever on the same missing artifact.
			recovered := false
			if msg != nil && msg.Content != "" && !state.hasAllArtifacts() {
				for _, n := range state.ingestFromContent(msg.Content) {
					emit(VizPageBuilderEvent{Type: "repair", Message: n})
					recovered = true
				}
			}
			// Do not accept a stop as a finished build unless every artifact exists
			// AND the bundle validates. In edit mode the artifacts are seeded from the
			// existing page, so hasAllArtifacts() is true from the start — without the
			// validation gate an empty or no-op reply would "succeed" and return the
			// unchanged (possibly broken) page.
			ok, nudgeMsg := state.readyToFinish(emit)
			// A no-op edit (the model changed nothing) must not be reported as a
			// success either: that is exactly what let the builder save an unchanged
			// page and tell the user "Updated the report."
			noop := !state.mutated && !recovered
			if recovered || !ok || truncated || noop {
				if msg != nil && !truncated {
					messages = append(messages, *msg)
				}
				if strings.TrimSpace(nudgeMsg) == "" {
					switch {
					case reasoningStarved:
						nudgeMsg = "You produced no tool call and no visible text — your entire output budget was consumed by hidden reasoning. Stop deliberating and call the next tool now (for example query_database or write_html) with a short, direct call."
					case truncated:
						nudgeMsg = "Your reply was cut off because it hit the model's maximum output tokens (finish_reason=length), so no tool call was made and nothing was saved. Do NOT paste the HTML or any artifact into your reply text — it is too large for one message and it will not be saved. Instead call the write_* tool: first write_html with append=false for the first ~3000 characters, then write_html with append=true for each following ~3000-character chunk until the whole document is written (do the same for sql/yaml if needed), then call preview_vizpage."
					case noop:
						nudgeMsg = "You did not change any artifact, so nothing would be saved. Make the requested change by calling a write_* tool (the full artifact, or ~3000-character chunks with append=true if it is large) or edit_artifact, then call preview_vizpage and finish_vizpage."
					default:
						nudgeMsg = state.nudge()
					}
				}
				messages = append(messages, engine.ChatMessage{Role: "user", Content: nudgeMsg})
				emit(VizPageBuilderEvent{Type: "phase", Phase: "nudge", Message: state.statusSummary()})
				continue
			}
			break
		}

		messages = append(messages, *msg)
		done := false
		for _, call := range msg.ToolCalls {
			output, finish := state.handleToolCall(call, conn, emit)
			DiagnosticLog(DiagCategoryVizPage, "tool_result", call.Function.Name,
				"ARGS:\n"+call.Function.Arguments+"\n\nRESULT:\n"+output, 0, "", 0)
			messages = append(messages, engine.ChatMessage{
				Role:       "tool",
				ToolCallID: call.ID,
				Name:       call.Function.Name,
				Content:    engine.ToolResultText(output),
			})
			if finish {
				done = true
			}
		}
		if done {
			// The model tried to finish. Only accept that once every artifact exists
			// AND the bundle validates; otherwise ask it to keep going.
			if ok, nudgeMsg := state.readyToFinish(emit); !ok {
				messages = append(messages, engine.ChatMessage{Role: "user", Content: nudgeMsg})
				emit(VizPageBuilderEvent{Type: "phase", Phase: "nudge", Message: state.statusSummary()})
				continue
			}
			break
		}
	}

	state.normalize(emit)
	// If the model never ran a preview (common when artifacts were recovered from
	// its reply), run one now so the user still sees the rendered page.
	if state.hasAllArtifacts() && state.lastPreview == nil {
		if b, errs := state.parseAndValidate(emit); !errs.HasErrors() {
			if preview, err := runVizPageBundleWithAssets(context.Background(), b, conn, 0, map[string]string{}, "builder", state.cfg.Theme, state.userAssets); err == nil {
				state.lastPreview = preview
			}
		}
	}
	result.YAMLText = state.yamlText
	result.SQLText = state.sqlText
	result.HTMLText = state.htmlText
	if state.summary != "" {
		result.Summary = state.summary
	}
	result.VizPageID = state.savedID
	result.Preview = state.lastPreview
	// Always report the freshly-computed validation: empty means valid. Using
	// state.lastValidation in the success case could surface a stale error from
	// an earlier failed attempt, which would make callers (e.g. the per-page
	// chat) wrongly treat a valid bundle as invalid and refuse to save.
	_, finalErrs := state.parseAndValidate(emit)
	result.Validation = finalErrs
	state.lastValidation = finalErrs
	pid := int64(provider.ID)
	result.ProviderID = &pid
	DiagnosticLog(DiagCategoryVizPage, "build_result", fmt.Sprintf("provider=%d model=%s", provider.ID, providerModelName(provider)),
		fmt.Sprintf("yaml=%d bytes, sql=%d bytes, html=%d bytes, saved_id=%d, validation_errors=%d",
			len(state.yamlText), len(state.sqlText), len(state.htmlText), state.savedID, len(result.Validation)), 0, "", 0)
	emit(VizPageBuilderEvent{Type: "done", Message: "Build complete"})
	return result, nil
}

// callBuilderLLM performs one model round for the builder. It streams the
// response so a slow model (common for local runtimes) shows live progress, and
// emits a "waiting" heartbeat every few seconds so the UI never looks frozen.
// If the endpoint rejects streaming before producing any output, it transparently
// falls back to the blocking call so such providers still work.
func callBuilderLLM(ctx context.Context, client LLMClient, messages []engine.ChatMessage, tools []engine.Tool, emit func(VizPageBuilderEvent)) (*engine.ChatMessage, string, string, error) {
	start := time.Now()
	var textChars, toolChars int64
	var anyEvent atomic.Bool
	var mu sync.Mutex
	var tail []byte

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				mu.Lock()
				snippet := strings.TrimSpace(string(tail))
				mu.Unlock()
				if len(snippet) > 80 {
					snippet = snippet[len(snippet)-80:]
				}
				msg := fmt.Sprintf("Waiting for model — %ds (%s text, %s tool args)",
					int(time.Since(start).Seconds()),
					humanCount(atomic.LoadInt64(&textChars)),
					humanCount(atomic.LoadInt64(&toolChars)))
				if snippet != "" {
					msg += " · " + strconv.Quote(snippet)
				}
				emit(VizPageBuilderEvent{Type: "waiting", Message: msg})
			}
		}
	}()

	onStream := func(ev engine.StreamEvent) {
		anyEvent.Store(true)
		switch ev.Type {
		case engine.StreamContentDelta:
			atomic.AddInt64(&textChars, int64(len(ev.Content)))
			mu.Lock()
			tail = append(tail, ev.Content...)
			if len(tail) > 400 {
				tail = append([]byte(nil), tail[len(tail)-200:]...)
			}
			mu.Unlock()
		case engine.StreamToolCallDelta:
			atomic.AddInt64(&toolChars, int64(len(ev.Arguments)))
		}
	}

	msg, reqJSON, respJSON, err := client.ChatCompletionWithToolsStreaming(ctx, messages, tools, onStream)
	close(stop)
	<-done

	// Streaming may be unsupported by this endpoint. Only fall back when the
	// attempt failed cleanly (no output streamed, context still live); a stream
	// that failed mid-way must not be replayed.
	if err != nil && !anyEvent.Load() && ctx.Err() == nil {
		emit(VizPageBuilderEvent{Type: "phase", Phase: "thinking", Message: "Streaming unavailable — retrying without streaming"})
		msg, reqJSON, respJSON, err = client.ChatCompletionWithTools(ctx, messages, tools)
	}
	return msg, reqJSON, respJSON, err
}

// humanCount renders a byte count compactly for progress messages.
func humanCount(n int64) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1f KB", float64(n)/1000)
	}
	return fmt.Sprintf("%d B", n)
}

// logBuilderAssistant records one model turn (its text and any tool calls) in
// the diagnostic log. This is the record that shows WHY a build stalled — e.g.
// a model that narrates the HTML instead of calling write_html.
func logBuilderAssistant(round int, msg *engine.ChatMessage) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "finish_reason=%q prompt_tokens=%d completion_tokens=%d\n",
		msg.FinishReason, msg.PromptTokens, msg.CompletionTokens)
	if msg.Content != "" {
		sb.WriteString("\nCONTENT:\n")
		sb.WriteString(msg.Content)
	}
	if len(msg.ToolCalls) > 0 {
		sb.WriteString("\n\nTOOL CALLS:\n")
		for _, tc := range msg.ToolCalls {
			flag := ""
			raw := strings.TrimSpace(tc.Function.Arguments)
			if raw != "" && !json.Valid([]byte(raw)) {
				flag = "   <-- INVALID/TRUNCATED JSON ARGUMENTS"
			}
			fmt.Fprintf(&sb, "- %s(%s)%s\n", tc.Function.Name, tc.Function.Arguments, flag)
		}
	}
	if w := builderWaitReason(msg); w != "" {
		sb.WriteString("\n\nWAIT: ")
		sb.WriteString(w)
	}
	DiagnosticLog(DiagCategoryVizPage, "assistant", fmt.Sprintf("Round %d", round), sb.String(), 0, "", 0)
}

// builderWaitReason describes why a model turn produced no tool calls.
func builderWaitReason(msg *engine.ChatMessage) string {
	if len(msg.ToolCalls) > 0 {
		return ""
	}
	if msg.FinishReason != "" {
		return "no tool calls; finish_reason=" + msg.FinishReason
	}
	return "no tool calls"
}

// providerModelName returns the configured model for logging.
func providerModelName(provider *models.LLMProvider) string {
	if provider == nil || provider.Model == nil || *provider.Model == "" {
		return "(default)"
	}
	return *provider.Model
}

type builderState struct {
	cfg            VizPageBuilderConfig
	yamlText       string
	sqlText        string
	htmlText       string
	summary        string
	savedID        int64
	lastPreview    *VizPageRefreshResult
	lastValidation []vizpages.ValidationError

	// userAssets are the edited page's authored assets, loaded once so the builder
	// preview renders them (the preview itself runs with pageID 0).
	userAssets []vizpages.UserAsset

	// wrote* track whether an artifact has been written during this build. They
	// gate chunked (append) writes: an append with no prior write replaces
	// instead, so a stray first append can never corrupt an existing artifact.
	wroteSQL  bool
	wroteHTML bool
	wroteYAML bool

	// mutated records that the model actually changed an artifact this build.
	// It distinguishes a real edit from a no-op reply (e.g. a truncated turn
	// that produced no tool calls), so a no-op is never reported as a success.
	mutated bool

	// validationNudges counts how many times the loop has re-asked the model to
	// fix validation errors. It is bounded so a slow/uncooperative model cannot
	// burn every round on an unfixable bundle.
	validationNudges int

	// classificationNudged records that the loop has already asked the model to
	// re-check whether client-side filters should instead be SQL-bound query
	// parameters. It fires at most once.
	classificationNudged bool

	// declaredFilters records that a round declared a `filters:` block. Filters
	// are not supported in the manifest (they belong in the HTML), so the loop
	// nudges the model once to remove it.
	declaredFilters bool

	// connectionName and dialect are the host-resolved logical connection and
	// SQL dialect for the selected data source (HDVB §8.9). Repair injects them
	// so the exported bundle names its connection instead of an integer id.
	connectionName string
	dialect        string

	// queryFiles holds the per-query files authored with write_query (name →
	// SQL), in call order. When non-empty, sqlText is rendered from it. A
	// write_sql or edit_artifact on the SQL resets it so the two authoring
	// paths never disagree.
	queryFiles map[string]string
	queryOrder []string
}

// renderQueryFiles rebuilds the canonical sql_text (marker form) from the
// per-query files authored with write_query.
func (s *builderState) renderQueryFiles() string {
	qs := make([]vizpages.Query, 0, len(s.queryOrder))
	for _, name := range s.queryOrder {
		qs = append(qs, vizpages.Query{Name: name, SQL: s.queryFiles[name]})
	}
	return vizpages.MarshalSQL(qs)
}

// seedQueryFiles lazily loads the current sql_text into the per-query map so a
// write_query after a write_sql preserves the queries already written.
func (s *builderState) seedQueryFiles() {
	if s.queryFiles != nil {
		return
	}
	s.queryFiles = map[string]string{}
	s.queryOrder = nil
	if parsed, err := vizpages.ParseSQL(s.sqlText, nil); err == nil {
		for _, q := range parsed {
			if _, ok := s.queryFiles[q.Name]; !ok {
				s.queryOrder = append(s.queryOrder, q.Name)
			}
			s.queryFiles[q.Name] = q.SQL
		}
	}
}

func (s *builderState) currentBundle() *vizpages.Bundle {
	if s.yamlText == "" && s.sqlText == "" && s.htmlText == "" {
		return nil
	}
	b, err := vizpages.ParseBundle(s.yamlText, s.sqlText, s.htmlText)
	if err != nil {
		return nil
	}
	return b
}

// vizPageBuilderMinTokens is the output-token budget the builder requests.
// Authoring a complete, self-contained HTML dashboard produces a far larger
// tool-call payload than a normal chat reply, so a provider's general
// max_tokens (often the 2000 default) truncates the model's tool-call JSON
// mid-string, leaving invalid arguments and no artifact stored. We raise the
// budget for the builder only; the user's provider setting is left untouched.
const vizPageBuilderMinTokens = 8192

// withBuilderTokenBudget returns a copy of provider with max_tokens raised to
// at least vizPageBuilderMinTokens. The original provider is never mutated.
func withBuilderTokenBudget(provider *models.LLMProvider) *models.LLMProvider {
	cp := *provider
	cur := 0
	if cp.MaxTokens != nil {
		cur = *cp.MaxTokens
	}
	if cur < vizPageBuilderMinTokens {
		budget := vizPageBuilderMinTokens
		cp.MaxTokens = &budget
	}
	return &cp
}

// isReasoningStarved reports whether a builder round was killed by the output
// limit before it could emit any content or tool call — the signature of a
// reasoning model spending its whole budget on hidden thinking. The check is
// shared with the discussion loop (see engine.IsReasoningStarved).
func isReasoningStarved(msg *engine.ChatMessage) bool {
	return engine.IsReasoningStarved(msg)
}

// builderClient builds the builder's LLM client. It raises the output-token
// budget (vizPageBuilderMinTokens) and, when reasoningOverride is non-empty,
// forces that reasoning effort regardless of the provider's own setting. The
// provider is never mutated. reasoningOverride is used by the builder's
// reasoning-starvation recovery (see BuildVizPage).
func builderClient(provider *models.LLMProvider, reasoningOverride string) (LLMClient, error) {
	cp := withBuilderTokenBudget(provider)
	if reasoningOverride != "" {
		r := reasoningOverride
		cp.ReasoningEffort = &r
	}
	return NewLLMClient(cp)
}

func (s *builderState) handleToolCall(call engine.ToolCall, conn *models.DataSource, emit func(VizPageBuilderEvent)) (string, bool) {
	name := call.Function.Name
	args := map[string]any{}
	rawArgs := strings.TrimSpace(call.Function.Arguments)
	if rawArgs != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			// A response cut off by the model's output-token limit leaves the
			// arguments as invalid, unterminated JSON, so no field is present and
			// the tool would otherwise report a misleading "X is required". Tell
			// the model exactly what happened so it can retry with complete JSON.
			emit(VizPageBuilderEvent{Type: "error", Message: fmt.Sprintf("%s: arguments were not valid JSON (the response was cut off mid-call)", name)})
			if name == vizpages.ToolWriteSQL || name == vizpages.ToolWriteHTML || name == vizpages.ToolWriteYAML {
				return "rejected: the arguments were not valid JSON — the call was cut off because it exceeded the model's maximum output tokens (the content is too large for a single call). Do NOT resend the whole artifact. Write it in chunks instead: call " + name + " with append=false for the first ~3000 characters, then call " + name + " with append=true for each following ~3000-character piece, until the artifact is complete. Then call preview_vizpage.", false
			}
			return "rejected: the arguments were not valid JSON — the response was cut off before the call finished, most likely because the model reached its max output tokens. Re-send " + name + " with the full arguments as complete, valid JSON.", false
		}
	}
	getStr := func(k string) string {
		if v, ok := args[k].(string); ok {
			return v
		}
		return ""
	}
	getBool := func(k string) bool {
		if v, ok := args[k].(bool); ok {
			return v
		}
		return false
	}

	emit(VizPageBuilderEvent{Type: "tool", Message: name})

	switch name {
	case vizpages.ToolIntrospectSchema:
		schema, err := GetDataSchema(conn)
		if err != nil {
			return "schema error: " + err.Error(), false
		}
		return formatSchemaCompact(schema, conn), false

	case vizpages.ToolQueryDatabase:
		sql := getStr("sql")
		if err := engine.ValidateReadOnlySQL(sql); err != nil {
			return "rejected: " + err.Error(), false
		}
		res, err := ExecuteSQLWithParams(conn, sql, nil, true)
		if err != nil {
			return "query error: " + vizpages.SanitizeError(err.Error()), false
		}
		return engine.FormatToolResult(res), false

	case vizpages.ToolWriteQuery:
		name := strings.TrimSpace(getStr("name"))
		sql := strings.TrimSpace(getStr("sql"))
		if name == "" || sql == "" {
			return "rejected: name and sql are required", false
		}
		if !vizpages.IsValidQueryName(name) {
			return "rejected: invalid query name " + name + " (letters, digits, underscore; not starting with a digit)", false
		}
		if err := engine.ValidateReadOnlySQL(sql); err != nil {
			return "rejected: query " + name + ": " + err.Error(), false
		}
		s.seedQueryFiles()
		if _, exists := s.queryFiles[name]; !exists {
			s.queryOrder = append(s.queryOrder, name)
		}
		s.queryFiles[name] = sql
		s.sqlText = s.renderQueryFiles()
		s.wroteSQL = true
		s.mutated = true
		emit(VizPageBuilderEvent{Type: "artifact", Artifact: "sql"})
		return fmt.Sprintf("ok: wrote query %q (%d queries so far)", name, len(s.queryOrder)), false

	case vizpages.ToolWriteSQL:
		// write_sql replaces the whole SQL artifact; drop any per-query files so
		// the two authoring paths never disagree.
		s.queryFiles = nil
		s.queryOrder = nil
		sql := getStr("sql")
		if sql == "" {
			return "rejected: sql is required", false
		}
		if getBool("append") && s.wroteSQL {
			s.sqlText += sql
			s.mutated = true
			emit(VizPageBuilderEvent{Type: "artifact", Artifact: "sql"})
			return fmt.Sprintf("ok: appended to SQL artifact (%d bytes total)", len(s.sqlText)), false
		}
		queries, err := vizpages.ParseSQL(sql, nil)
		if err != nil {
			return "rejected: " + err.Error(), false
		}
		for _, q := range queries {
			if err := engine.ValidateReadOnlySQL(q.SQL); err != nil {
				return "rejected: query " + q.Name + ": " + err.Error(), false
			}
		}
		s.sqlText = sql
		s.wroteSQL = true
		s.mutated = true
		emit(VizPageBuilderEvent{Type: "artifact", Artifact: "sql"})
		return fmt.Sprintf("ok: stored SQL artifact with %d query(ies)", len(queries)), false

	case vizpages.ToolWriteHTML:
		html := getStr("html")
		if html == "" {
			return "rejected: html is required", false
		}
		if getBool("append") && s.wroteHTML {
			s.htmlText += html
			s.mutated = true
			emit(VizPageBuilderEvent{Type: "artifact", Artifact: "html"})
			return fmt.Sprintf("ok: appended to HTML artifact (%d bytes total)", len(s.htmlText)), false
		}
		// Validate only a complete single-shot document. A chunked write may
		// legitimately end mid-tag, so chunks are validated once fully assembled
		// (preview_vizpage / validate_bundle / the final gate).
		if htmlComplete(html) {
			if err := vizpages.ValidateHTMLScripts(html); err != nil {
				return "rejected: " + err.Error() + " — fix the JavaScript in the <script> block, then call write_html again (or use edit_artifact for a one-line fix). If the document is too large to send in one call, write it in chunks: write_html(append=false) first, then write_html(append=true) for each continuation.", false
			}
		}
		s.htmlText = html
		s.wroteHTML = true
		s.mutated = true
		emit(VizPageBuilderEvent{Type: "artifact", Artifact: "html"})
		return fmt.Sprintf("ok: stored HTML artifact (%d bytes)", len(html)), false

	case vizpages.ToolWriteYAML:
		yamlText := getStr("yaml")
		if yamlText == "" {
			return "rejected: yaml is required", false
		}
		if getBool("append") && s.wroteYAML {
			s.yamlText += yamlText
			s.mutated = true
			emit(VizPageBuilderEvent{Type: "artifact", Artifact: "yaml"})
			return fmt.Sprintf("ok: appended to YAML artifact (%d bytes total)", len(s.yamlText)), false
		}
		m, err := vizpages.ParseManifest(yamlText)
		if err != nil {
			return "rejected: " + err.Error(), false
		}
		allow := VizPageRegistryAllowlist()
		for _, l := range m.Libraries {
			if !allow[l.ID] {
				return fmt.Sprintf("rejected: unknown library id %q", l.ID), false
			}
		}
		s.yamlText = yamlText
		s.wroteYAML = true
		s.mutated = true
		emit(VizPageBuilderEvent{Type: "artifact", Artifact: "yaml"})
		return "ok: stored YAML manifest", false

	case vizpages.ToolEditArtifact:
		return s.handleEditArtifact(getStr, emit)

	case vizpages.ToolValidateBundle:
		b, errs := s.parseAndValidate(emit)
		s.lastValidation = errs
		if errs.HasErrors() {
			return vizpages.FormatValidationErrors(errs), false
		}
		_ = b
		return "valid: the three artifacts form a valid bundle", false

	case vizpages.ToolPreviewVizPage:
		params := map[string]string{}
		if p, ok := args["parameters"].(map[string]any); ok {
			for k, v := range p {
				params[k] = fmt.Sprintf("%v", v)
			}
		}
		b, errs := s.parseAndValidate(emit)
		s.lastValidation = errs
		if errs.HasErrors() {
			return vizpages.FormatValidationErrors(errs), false
		}
		preview, err := runVizPageBundleWithAssets(context.Background(), b, conn, 0, params, "builder", s.cfg.Theme, s.userAssets)
		if err != nil {
			return "preview error: " + err.Error(), false
		}
		s.lastPreview = preview
		return formatPreview(preview), false

	case vizpages.ToolSaveVizPage:
		b, errs := s.parseAndValidate(emit)
		s.lastValidation = errs
		if errs.HasErrors() {
			return vizpages.FormatValidationErrors(errs), false
		}
		_ = b
		name := getStr("name")
		input := VizPageInput{YAMLText: s.yamlText, SQLText: s.sqlText, HTMLText: s.htmlText, LLMProviderID: s.cfg.ProviderID}
		var vp *models.VizPage
		var err error
		if s.savedID > 0 {
			// Editing an existing page (e.g. via chat): keep the original
			// authoring brief; the chat message is not the page's prompt.
			vp, err = UpdateVizPage(s.savedID, input)
		} else {
			input.Prompt = s.cfg.Prompt
			vp, err = CreateVizPage(input)
		}
		if err != nil {
			return "save error: " + err.Error(), false
		}
		s.savedID = vp.ID
		if name != "" {
			_, _ = models.DB.Exec("UPDATE viz_pages SET name = ? WHERE id = ?", name, vp.ID)
		}
		return fmt.Sprintf("saved: dashboard id %d", vp.ID), false

	case vizpages.ToolFinishVizPage:
		s.summary = getStr("summary")
		return "done", true

	default:
		return "unknown tool: " + name, false
	}
}

// htmlComplete reports whether an HTML string looks like a finished document
// (ends with </html>). We only run the JS syntax check on a full document, not
// on an intermediate chunk of a chunked write.
func htmlComplete(html string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(html)), "</html>")
}

// handleEditArtifact applies a unique find/replace to one artifact. It is the
// cheap, reliable path for a small fix (a brace, a column name) on a large
// document, where re-sending the whole artifact would exceed the output budget.
func (s *builderState) handleEditArtifact(getStr func(string) string, emit func(VizPageBuilderEvent)) (string, bool) {
	artifact := getStr("artifact")
	find := getStr("find")
	replace := getStr("replace")
	if find == "" {
		return "rejected: find is required", false
	}
	var target *string
	switch artifact {
	case "sql":
		target = &s.sqlText
	case "html":
		target = &s.htmlText
	case "yaml":
		target = &s.yamlText
	default:
		return `rejected: artifact must be "sql", "html", or "yaml"`, false
	}
	if strings.TrimSpace(*target) == "" {
		return "rejected: the " + artifact + " artifact has not been written yet — use write_" + artifact + " first", false
	}
	switch n := strings.Count(*target, find); {
	case n == 0:
		return "rejected: that text was not found in the " + artifact + " artifact. Copy the exact text (including whitespace) from the current artifact.", false
	case n > 1:
		return fmt.Sprintf("rejected: that text appears %d times in the %s artifact; include more surrounding context so it is unique.", n, artifact), false
	}
	updated := strings.Replace(*target, find, replace, 1)
	switch artifact {
	case "sql":
		queries, err := vizpages.ParseSQL(updated, nil)
		if err != nil {
			return "rejected: the edit produced invalid SQL: " + err.Error(), false
		}
		for _, q := range queries {
			if err := engine.ValidateReadOnlySQL(q.SQL); err != nil {
				return "rejected: query " + q.Name + ": " + err.Error(), false
			}
		}
		s.sqlText = updated
		s.queryFiles = nil
		s.queryOrder = nil
	case "html":
		if htmlComplete(updated) {
			if err := vizpages.ValidateHTMLScripts(updated); err != nil {
				return "rejected: the edit did not fix the problem — " + err.Error(), false
			}
		}
		s.htmlText = updated
	case "yaml":
		if _, err := vizpages.ParseManifest(updated); err != nil {
			return "rejected: the edit produced invalid YAML: " + err.Error(), false
		}
		s.yamlText = updated
	}
	s.mutated = true
	emit(VizPageBuilderEvent{Type: "artifact", Artifact: artifact})
	return fmt.Sprintf("ok: edited %s artifact", artifact), false
}

// hasAllArtifacts reports whether all three artifacts have been written.
func (s *builderState) hasAllArtifacts() bool {
	return strings.TrimSpace(s.yamlText) != "" && strings.TrimSpace(s.sqlText) != "" && strings.TrimSpace(s.htmlText) != ""
}

// maxValidationNudges bounds how many times the loop will re-ask the model to
// fix validation errors before accepting the build as-is (the post-loop
// validation still surfaces the remaining errors to the UI).
const maxValidationNudges = 3

// readyToFinish reports whether the build may be accepted: every artifact must
// exist and the assembled bundle must validate cleanly. When it is not ready it
// returns a follow-up user message telling the model exactly what to fix.
func (s *builderState) readyToFinish(emit func(VizPageBuilderEvent)) (bool, string) {
	if !s.hasAllArtifacts() {
		return false, s.nudge()
	}
	_, errs := s.parseAndValidate(emit)
	if errs.HasErrors() {
		if s.validationNudges >= maxValidationNudges {
			// Give up nudging; accept and let the result carry the errors.
			return true, ""
		}
		s.validationNudges++
		return false, vizpages.FormatValidationErrors(errs)
	}
	// The bundle is valid, but if it declared a `filters:` block, ask the model
	// once to move those controls into the HTML (or make them query parameters).
	if !s.classificationNudged && s.declaredFilters {
		s.classificationNudged = true
		return false, "You declared one or more report filters (`filters:`). Filters are NOT declared in the YAML manifest — the top parameter bar shows Query Parameters only, and any `filters:` block is dropped. Remove the `filters:` block: if a control selects which entity to load (customer/account/product/region/salesperson) or a date range, make it a query parameter bound into SQL; otherwise build the filter control INSIDE the HTML (filter the rows the page already has)."
	}
	return true, ""
}

// statusSummary is a short label for the build log describing why a round was
// nudged.
func (s *builderState) statusSummary() string {
	if !s.hasAllArtifacts() {
		return s.missingSummary()
	}
	return "validation problems remain"
}

// missingSummary lists the artifacts not yet written, for the build log.
func (s *builderState) missingSummary() string {
	var missing []string
	if strings.TrimSpace(s.yamlText) == "" {
		missing = append(missing, "yaml")
	}
	if strings.TrimSpace(s.sqlText) == "" {
		missing = append(missing, "sql")
	}
	if strings.TrimSpace(s.htmlText) == "" {
		missing = append(missing, "html")
	}
	return "waiting for artifacts: " + strings.Join(missing, ", ")
}

// nudge returns a follow-up user message telling the model what is still
// missing so it keeps authoring instead of stopping early.
func (s *builderState) nudge() string {
	var missing []string
	if strings.TrimSpace(s.yamlText) == "" {
		missing = append(missing, "write_yaml (the YAML manifest)")
	}
	if strings.TrimSpace(s.sqlText) == "" {
		missing = append(missing, "write_sql (the read-only SQL)")
	}
	if strings.TrimSpace(s.htmlText) == "" {
		missing = append(missing, "write_html (the single HTML file)")
	}
	if len(missing) == 0 {
		return "Now call preview_vizpage to validate and run a preview, fix any errors, then call save_vizpage and finish_vizpage."
	}
	return "STOP. Do not paste the artifact contents into your reply and do not describe them — that does not save anything. You must call the tool with the artifact as an argument. Still missing: " + strings.Join(missing, ", ") +
		". Call each missing tool now (for example write_html with the full HTML in the `html` argument), then call preview_vizpage, then finish_vizpage."
}

// finalizeNudge returns the budget warning injected before each round of the
// finalization window while an artifact is still missing or the HTML is only
// part-written. Unlike nudge(), it is framed as a warning about the shrinking
// budget rather than a hard stop, so a model that is mid-way through a large
// document finishes it and then writes whatever else is outstanding. It
// returns "" once the bundle is ready to finalize.
func (s *builderState) finalizeNudge(remaining int) string {
	var missing []string
	if strings.TrimSpace(s.yamlText) == "" {
		missing = append(missing, "write_yaml (the YAML manifest)")
	}
	if strings.TrimSpace(s.sqlText) == "" {
		missing = append(missing, "write_sql (the read-only SQL)")
	}
	switch {
	case strings.TrimSpace(s.htmlText) == "":
		missing = append(missing, "write_html (the single HTML file)")
	case !htmlComplete(s.htmlText):
		missing = append(missing, "finish the HTML document — it does not end with </html> yet (continue it with write_html append=true)")
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("You have %d model round(s) left before the build budget runs out. Stop exploring and make sure every artifact is written before then; still outstanding: %s. If a large document is only part-written, continue it with append=true. The build cannot be saved until all three artifacts exist and validate.", remaining, strings.Join(missing, "; "))
}

// ingestFromContent recovers artifacts the model printed in its reply instead
// of passing them as tool arguments. It only fills artifacts that are still
// empty, so a real tool call always wins.
func (s *builderState) ingestFromContent(content string) []string {
	sql, html, yaml := vizpages.ExtractFencedArtifacts(content)
	var notes []string
	if strings.TrimSpace(s.sqlText) == "" && sql != "" {
		s.sqlText = sql
		notes = append(notes, "recovered the SQL artifact from the model's message text")
	}
	if strings.TrimSpace(s.htmlText) == "" && html != "" {
		s.htmlText = html
		notes = append(notes, "recovered the HTML artifact from the model's message text")
	}
	if strings.TrimSpace(s.yamlText) == "" && yaml != "" {
		s.yamlText = yaml
		notes = append(notes, "recovered the YAML artifact from the model's message text")
	}
	return notes
}

// normalize applies non-semantic repairs (data_source_id injection, library
// pinning, external-URL stripping) to the current artifacts before validation.
func (s *builderState) normalize(emit func(VizPageBuilderEvent)) {
	if s.yamlText == "" && s.htmlText == "" {
		return
	}
	b, err := vizpages.ParseBundle(s.yamlText, s.sqlText, s.htmlText)
	if err != nil {
		return
	}
	if b.Manifest != nil && len(b.Manifest.Filters) > 0 {
		s.declaredFilters = true
	}
	notes := vizpages.Repair(b, vizpages.RepairOptions{
		DataSourceID:     s.cfg.DataSourceID,
		ConnectionName:   s.connectionName,
		Dialect:          s.dialect,
		AllowedLibraries: VizPageRegistryVersions(),
	})
	s.yamlText = b.YAMLText
	s.htmlText = b.HTMLText
	for _, n := range notes {
		emit(VizPageBuilderEvent{Type: "repair", Message: n})
	}
}

func (s *builderState) parseAndValidate(emit func(VizPageBuilderEvent)) (*vizpages.Bundle, vizpages.ValidationErrors) {
	s.normalize(emit)
	// Report missing artifacts clearly instead of a bare parse error like
	// "invalid YAML manifest: EOF".
	var missing vizpages.ValidationErrors
	if strings.TrimSpace(s.yamlText) == "" {
		missing = append(missing, vizpages.ValidationError{Artifact: "yaml", Message: "the YAML manifest has not been written; call write_yaml"})
	}
	if strings.TrimSpace(s.sqlText) == "" {
		missing = append(missing, vizpages.ValidationError{Artifact: "sql", Message: "the SQL artifact has not been written; call write_sql"})
	}
	if strings.TrimSpace(s.htmlText) == "" {
		missing = append(missing, vizpages.ValidationError{Artifact: "html", Message: "the HTML artifact has not been written; call write_html"})
	}
	if missing.HasErrors() {
		return nil, missing
	}
	b, err := vizpages.ParseBundle(s.yamlText, s.sqlText, s.htmlText)
	if err != nil {
		return nil, vizpages.ValidationErrors{{Artifact: "bundle", Message: err.Error()}}
	}
	return b, vizpages.Validate(b, vizPageValidateOptions())
}

func formatPreview(p *VizPageRefreshResult) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "preview status: %s (run %d, %d rows, %d ms)\n", p.Status, p.RunID, p.RowCount, p.DurationMS)
	for _, q := range p.QueryMeta {
		if q.Error != "" {
			fmt.Fprintf(&sb, "- %s: ERROR %s\n", q.Name, q.Error)
		} else {
			fmt.Fprintf(&sb, "- %s: %d row(s)%s\n", q.Name, q.RowCount, truncNote(q.Truncated))
		}
	}
	if p.Error != nil {
		fmt.Fprintf(&sb, "run error: [%s] %s\n", p.Error.Category, p.Error.Message)
	}
	return sb.String()
}

func truncNote(t bool) string {
	if t {
		return " (truncated)"
	}
	return ""
}

// formatSchemaCompact renders a compact schema for the builder prompt.
func formatSchemaCompact(schema *engine.DataSchema, conn *models.DataSource) string {
	var sb strings.Builder
	sb.WriteString("Data source: " + conn.Name + " (" + conn.Type + ")\n")
	if schema == nil || len(schema.Tables) == 0 {
		sb.WriteString("(schema unavailable)\n")
		return sb.String()
	}
	sb.WriteString("Tables:\n")
	for _, t := range schema.Tables {
		fmt.Fprintf(&sb, "- %s (%d rows)\n", t.Name, t.RowCount)
		for _, c := range t.Columns {
			marker := ""
			if c.IsPrimaryKey {
				marker = " PK"
			}
			fmt.Fprintf(&sb, "    - %s: %s%s\n", c.Name, c.DataType, marker)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}
