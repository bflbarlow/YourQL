<script>
  import { ArrowLeft, Wand2, BarChart3, FileSpreadsheet, RefreshCw, Settings, Upload } from 'lucide-svelte'
  import { requestVizPagePNG } from './lib/vizpageBridge.js'
  import { ONLINE_AVAILABLE } from './lib/features.js'
  import {
    GetVizPage, GetVizPageParameters, ListVizPageRuns, GetVizPageDocument,
    RefreshVizPage, GetVizPageRegistry,
    SaveVizPageHTML, SaveVizPageMarkdown, SaveVizPageCSV, SaveVizPagePNG, SaveVizPageBundle,
    PrintVizPage,
    ListDataSources, ListLLMProviders,
    PublishVizPage, GetOnlineAccount,
  } from '../wailsjs/go/main/App.js'
  import { EventsOn, BrowserOpenURL } from '../wailsjs/runtime/runtime.js'
  import VizPageChart from './components/vizpages/VizPageChart.svelte'
  import VizPageDocument from './components/vizpages/VizPageDocument.svelte'
  import VizPageChat from './components/vizpages/VizPageChat.svelte'
  import VizPageSettingsDialog from './components/vizpages/VizPageSettingsDialog.svelte'
  import Modal from './components/ui/Modal.svelte'

  let { pageId = null, onBack = null, onOpen = null } = $props()

  let page = $state(null)
  let parameters = $state([])
  let runs = $state([])
  let registry = $state([])
  let result = $state(null)
  let loading = $state(false)
  let error = $state('')
  let activeComponent = $state('chart')
  let values = $state({})
  let showChat = $state(false)
  let frameEl = $state(null)
  let showSettings = $state(false)
  let dataSources = $state([])
  let llmProviders = $state([])

  // Publish-to-YourQL-Online state.
  let showPublish = $state(false)
  let onlineAccount = $state({ connected: false })
  let publishVisibility = $state('private')
  let publishOrgId = $state('')
  let publishConsent = $state(false)
  let publishPhase = $state('')
  let publishError = $state('')
  let publishResult = $state(null)
  const publishBusy = $derived(['preparing', 'running', 'uploading'].includes(publishPhase))

  // Organizations the user may publish into (R12, agreement §2.10). Newer
  // servers return organizations[] with a `publisher` flag; when the flag is
  // absent (pre-R12) nothing is filtered. Falls back to the single active org
  // if no list is present.
  function publisherOrgs(account) {
    const list = Array.isArray(account?.organizations) && account.organizations.length
      ? account.organizations
      : (account?.organization ? [account.organization] : [])
    const anyPublisherField = list.some((o) => typeof o?.publisher === 'boolean')
    return anyPublisherField ? list.filter((o) => o.publisher) : list
  }
  const publishOrgs = $derived(publisherOrgs(onlineAccount))

  EventsOn('onlinePublishProgress', (p) => {
    if (p?.viz_page_id !== pageId) return
    publishPhase = p.phase
    if (p.phase === 'error' && p.message) publishError = p.message
  })

  const manifest = $derived.by(() => {
    try {
      return JSON.parse(page?.manifest_json || '{}')
    } catch {
      return {}
    }
  })

  function statusLabel() {
    if (loading) return 'Running…'
    const s = page?.last_run_status || 'never'
    return s.charAt(0).toUpperCase() + s.slice(1)
  }

  function statusClass() {
    const s = page?.last_run_status || 'never'
    return `status-badge status-${s}`
  }

  // The top parameter bar is for Query Parameters only. If a report needs
  // client-side filtering, the model builds those controls INSIDE the page HTML.

  // control/options live in the manifest for page-level and query-level params
  // (the DB parameter index stores neither), so map them by name.
  const controlByName = $derived.by(() => {
    const map = {}
    const add = (list) => {
      for (const p of list || []) if (p?.name && p.control) map[p.name] = p.control
    }
    add(manifest?.parameters)
    for (const q of manifest?.queries || []) add(q.parameters)
    return map
  })

  async function load() {
    if (!pageId) return
    error = ''
    try {
      page = await GetVizPage(pageId)
      parameters = (await GetVizPageParameters(pageId)) || []
      registry = (await GetVizPageRegistry()) || []
      runs = (await ListVizPageRuns(pageId, 10)) || []
      if (!dataSources.length) dataSources = (await ListDataSources()) || []
      if (!llmProviders.length) llmProviders = (await ListLLMProviders()) || []
      values = {}
      for (const p of parameters) values[p.name] = initValue(p)
      // A viz page always opens on the "Viz Page" view; the Details view is opt-in.
      activeComponent = 'chart'

      // Render from the last run without re-running SQL, unless the page is
      // configured to refresh on open or has never run successfully.
      const mode = manifest?.refresh?.mode
      const hasRun = page?.last_run_status && page.last_run_status !== 'never'
      if (mode === 'on_open' || !hasRun) {
        await refresh('on_open')
      } else {
        try {
          result = await GetVizPageDocument(pageId)
        } catch {
          await refresh('on_open')
        }
      }
    } catch (e) {
      error = String(e)
    }
  }

  // The backend binding takes map[string]string, but number/checkbox inputs
  // bind to JS numbers/booleans. Normalise to strings before sending.
  function stringMap(obj) {
    const out = {}
    for (const [k, v] of Object.entries(obj)) {
      out[k] = v === null || v === undefined ? '' : String(v)
    }
    return out
  }

  function controlOf(p) {
    if (p.control) return p.control
    if (controlByName[p.name]) return controlByName[p.name]
    if (p.type === 'boolean') return 'checkbox'
    if (p.type === 'enum') return 'select'
    if (p.type === 'date') return 'date'
    if (p.type === 'number') return 'number'
    return 'text'
  }

  function optsOf(p) {
    if (Array.isArray(p.options)) return p.options
    if (p.options_json) {
      try {
        return JSON.parse(p.options_json)
      } catch {
        return []
      }
    }
    return []
  }

  function initValue(p) {
    const d = p.default ?? p.default_value ?? ''
    return controlOf(p) === 'checkbox' ? String(d) === 'true' : d
  }

  // Report filters, when a report needs them, are built into the page HTML
  // itself; the app only ever supplies Query Parameters (bound into SQL).

  async function refresh(trigger = 'manual') {
    if (!pageId) return
    loading = true
    error = ''
    try {
      result = await RefreshVizPage(pageId, stringMap(values), trigger)
      if (result?.error) error = result.error.message
      runs = (await ListVizPageRuns(pageId, 10)) || []
      page = await GetVizPage(pageId)
    } catch (e) {
      error = String(e)
    } finally {
      loading = false
    }
  }

  // Every export goes through the Go side (a native save dialog): a programmatic
  // blob/<a download> is ignored by the Wails WKWebView, so the file would
  // otherwise never land on disk. Each returns "" on success or user-cancel, or
  // an error message string.
  async function handleExport(kind) {
    try {
      if (kind === 'html') {
        const msg = await SaveVizPageHTML(pageId)
        if (msg) error = msg
      } else if (kind === 'markdown') {
        const msg = await SaveVizPageMarkdown(pageId)
        if (msg) error = msg
      } else if (kind === 'csv') {
        const msg = await SaveVizPageCSV(pageId)
        if (msg) error = msg
      } else if (kind === 'bundle') {
        const msg = await SaveVizPageBundle(pageId, true)
        if (msg) error = msg
      } else if (kind === 'png') {
        const dataUrl = await requestVizPagePNG(frameEl, result?.nonce)
        const msg = await SaveVizPagePNG(pageId, dataUrl)
        if (msg) error = msg
      }
    } catch (e) {
      error = String(e)
    }
  }

  // After a chat edit, the SQL/manifest may have changed (e.g. a query or a
  // Query Parameter added/removed). Re-read the page AND its parameter index so
  // any new parameters show up in the top bar without leaving the tab — the bar
  // is otherwise only rebuilt by load() when the page is reopened. Keep the
  // values the user already set; seed the default for parameters that are new.
  // Then re-run the queries so the payload matches the new bundle (reloading the
  // old result would leave the page blank).
  async function reloadDocument() {
    const prev = { ...values }
    page = await GetVizPage(pageId)
    parameters = (await GetVizPageParameters(pageId)) || []
    const next = {}
    for (const p of parameters) next[p.name] = p.name in prev ? prev[p.name] : initValue(p)
    values = next
    await refresh('manual')
  }

  async function openPublish() {
    error = ''
    try {
      onlineAccount = (await GetOnlineAccount()) || { connected: false }
    } catch {
      onlineAccount = { connected: false }
    }
    if (!onlineAccount.connected) {
      error = 'Connect to YourQL Online in Settings → Account to publish.'
      return
    }
    publishVisibility = manifest?.publish?.visibility || 'private'
    const orgs = publisherOrgs(onlineAccount)
    const activeId = onlineAccount?.organization?.id != null ? String(onlineAccount.organization.id) : ''
    publishOrgId = orgs.some((o) => String(o.id) === activeId) ? activeId : String(orgs[0]?.id ?? '')
    publishConsent = false
    publishError = ''
    publishResult = null
    publishPhase = ''
    showPublish = true
  }

  async function doPublish() {
    publishError = ''
    publishResult = null
    publishPhase = 'preparing'
    try {
      publishResult = await PublishVizPage(pageId, publishVisibility, publishConsent, publishOrgId)
      publishPhase = 'done'
    } catch (e) {
      publishError = String(e)
      publishPhase = 'error'
    }
  }

  $effect(() => {
    // Reload when the selected page changes.
    if (pageId) load()
  })

  $effect(() => {
    // Interval refresh is active only while the tab is open.
    const mode = manifest?.refresh?.mode
    const secs = manifest?.refresh?.interval_seconds || 0
    if (mode !== 'interval' || secs <= 0) return
    const t = setInterval(() => refresh('interval'), secs * 1000)
    return () => clearInterval(t)
  })
</script>

<div class="viz-tab">
  <header class="viz-tab-header">
    <button class="btn-icon" title="Back" onclick={() => onBack?.()}><ArrowLeft size={16} /></button>
    <h2>{page?.name || 'Dashboard'}</h2>
    <span class={statusClass()} title="Last run status">{statusLabel()}</span>
    {#if page?.last_run_at}
      <span class="header-meta">last run {new Date(page.last_run_at).toLocaleString()}</span>
    {/if}
    <div class="segmented">
      <button class:active={activeComponent === 'chart'} onclick={() => (activeComponent = 'chart')}>
        <BarChart3 size={14} /> Dashboard
      </button>
      <button class:active={activeComponent === 'page'} onclick={() => (activeComponent = 'page')}>
        <FileSpreadsheet size={14} /> Details
      </button>
    </div>
    <div class="spacer"></div>
    <button class="btn" onclick={() => refresh('manual')} disabled={loading}>
      <RefreshCw size={14} class={loading ? 'spin' : ''} /> Refresh
    </button>
    <button class="btn" class:active={showChat} onclick={() => (showChat = !showChat)}>
      <Wand2 size={14} /> Edit with AI
    </button>
    <button class="btn-icon" title="Viz page settings" aria-label="Viz page settings" onclick={() => (showSettings = true)}>
      <Settings size={16} />
    </button>
    <button
      class="btn"
      onclick={openPublish}
      disabled={!ONLINE_AVAILABLE}
      title={ONLINE_AVAILABLE ? 'Publish to YourQL Online' : 'Publishing to YourQL Online is coming soon'}
    >
      <Upload size={14} /> Publish
    </button>
  </header>

  <Modal
    open={showPublish}
    title={page?.name ? `Publish “${page.name}”` : 'Publish to YourQL Online'}
    width="md"
    onclose={() => (showPublish = false)}
  >
    <div class="publish-form">
      {#if publishOrgs.length}
        <section>
          <label class="field-label" for="publish-org">Organization</label>
          <select id="publish-org" bind:value={publishOrgId}>
            {#each publishOrgs as o (o.id)}
              <option value={String(o.id)}>{o.name}{o.is_personal ? ' (Personal)' : ''}</option>
            {/each}
          </select>
        </section>
      {/if}
      <section>
        <label class="field-label" for="publish-visibility">Visibility</label>
        <select id="publish-visibility" bind:value={publishVisibility}>
          <option value="private">Private (only you)</option>
          <option value="unlisted">Unlisted (anyone with the link)</option>
          <option value="public">Public (discoverable)</option>
        </select>
      </section>
      <p class="publish-consent">
        Publishing uploads this report's data ({page?.last_row_count ?? 0} rows) to YourQL Online.
        <label class="consent-check"><input type="checkbox" bind:checked={publishConsent} /> I understand</label>
      </p>
      {#if !publishOrgs.length}
        <p class="publish-err">You don't have publish rights in any organization.</p>
      {/if}
      {#if publishError}<p class="publish-err">{publishError}</p>{/if}
      {#if publishResult?.remote_url}
        <p class="publish-ok">Published: <a href={publishResult.remote_url} onclick={(e) => { e.preventDefault(); BrowserOpenURL(publishResult.remote_url) }}>{publishResult.remote_url}</a></p>
      {/if}
    </div>
    {#snippet footer()}
      {#if publishResult?.remote_url}
        <!-- Published: Cancel/Publish no longer apply; offer a single exit. -->
        <button class="publish-action primary" onclick={() => (showPublish = false)}>Done</button>
      {:else}
        <button class="publish-action" onclick={() => (showPublish = false)} disabled={publishBusy}>Cancel</button>
        <button class="publish-action primary" onclick={doPublish} disabled={!publishConsent || publishBusy || !publishOrgs.length}>
          {publishBusy ? publishPhase : 'Publish'}
        </button>
      {/if}
    {/snippet}
  </Modal>

  {#if parameters.length}
    <div class="param-bar">
      <span class="param-group" title="Bound into SQL — the query is re-run">Query Parameters</span>
      {#each parameters as p (p.name)}
        <label class="param">
          <span>{p.label || p.name}</span>
          {@render control(p, null)}
        </label>
      {/each}
      <button class="btn" onclick={() => refresh('manual')} disabled={loading}>Apply</button>
    </div>
  {/if}

  {#snippet control(p, onchange)}
    {@const ctrl = controlOf(p)}
    {#if ctrl === 'select'}
      <select bind:value={values[p.name]} oninput={onchange}>
        {#each optsOf(p) as opt}<option value={opt}>{opt}</option>{/each}
      </select>
    {:else if ctrl === 'radio'}
      <span class="radios">
        {#each optsOf(p) as opt}
          <label class="radio">
            <input type="radio" bind:group={values[p.name]} value={opt} onchange={onchange} /> {opt}
          </label>
        {/each}
      </span>
    {:else if ctrl === 'checkbox'}
      <input type="checkbox" bind:checked={values[p.name]} onchange={onchange} />
    {:else if ctrl === 'date'}
      <input type="date" bind:value={values[p.name]} oninput={onchange} />
    {:else if ctrl === 'number'}
      <input type="number" bind:value={values[p.name]} oninput={onchange} />
    {:else if ctrl === 'daterange'}
      <input type="text" placeholder="YYYY-MM-DD..YYYY-MM-DD" bind:value={values[p.name]} oninput={onchange} />
    {:else}
      <input type="text" bind:value={values[p.name]} oninput={onchange} />
    {/if}
  {/snippet}

  {#if error}
    <div class="viz-tab-error">{error}</div>
  {/if}

  <div class="viz-tab-body">
    <div class="viz-tab-main">
      <!-- Both panes stay mounted so the sandbox frame survives view switches
           (needed for PNG capture and printing). -->
      <div class="pane" style="display:{activeComponent === 'chart' ? 'block' : 'none'};">
        <VizPageChart
          {page}
          {result}
          {loading}
          onFrame={(el) => (frameEl = el)}
        />
      </div>
      <div class="pane" style="display:{activeComponent === 'page' ? 'block' : 'none'};">
        <VizPageDocument
          {page}
          {result}
          {runs}
          {registry}
          onExport={handleExport}
          onPrint={() => PrintVizPage()}
          onAssetsChanged={() => refresh('manual')}
        />
      </div>
    </div>
    {#if showChat}
      <div class="viz-tab-chat">
        <VizPageChat
          {pageId}
          providerID={page?.llm_provider_id}
          onupdated={reloadDocument}
          onclose={() => (showChat = false)}
        />
      </div>
    {/if}
  </div>
</div>

<VizPageSettingsDialog
  page={page}
  {dataSources}
  {llmProviders}
  open={showSettings}
  ondeleted={() => onBack?.()}
  onclose={(changed, duplicated) => {
    showSettings = false
    // Duplicating hands back the copy, which is opened in place.
    if (duplicated) onOpen?.(duplicated.id)
    // The dialog auto-saves on blur, so reload on any other close to reflect a
    // rename, data-source change, etc.
    else load()
  }}
/>

<style>
  .viz-tab { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .viz-tab-header {
    display: flex; align-items: center; gap: 10px; padding: 8px 12px;
    border-bottom: 1px solid var(--border-primary);
  }
  .viz-tab-header h2 { font-size: 1rem; margin: 0; }
  .header-meta { color: var(--text-tertiary); font-size: 0.78rem; }
  .status-badge {
    font-size: 0.72rem; padding: 2px 8px; border-radius: 999px;
    background: var(--bg-secondary); color: var(--text-secondary);
  }
  .status-success { background: var(--color-success, #1b7f3b); color: #fff; }
  .status-error { background: #b00020; color: #fff; }
  .spacer { flex: 1; }
  .btn-icon {
    display: inline-flex; align-items: center; justify-content: center; padding: 6px;
    border: 1px solid var(--border-primary); border-radius: 6px; background: var(--bg-primary);
    color: var(--text-secondary); cursor: pointer;
  }
  .btn {
    display: inline-flex; align-items: center; gap: 5px; font-size: 0.8rem;
    padding: 5px 10px; border: 1px solid var(--border-primary); border-radius: 6px;
    background: var(--bg-primary); color: var(--text-secondary); cursor: pointer;
  }
  .btn:hover:not(:disabled) { background: var(--bg-secondary); }
  .btn:disabled { opacity: 0.45; cursor: not-allowed; }
  .segmented { display: inline-flex; border: 1px solid var(--border-primary); border-radius: 6px; overflow: hidden; }
  .segmented button {
    display: inline-flex; align-items: center; gap: 5px; padding: 5px 10px; font-size: 0.8rem;
    background: var(--bg-primary); color: var(--text-secondary); border: none; cursor: pointer;
  }
  .segmented button.active { background: var(--accent-fill); color: var(--on-accent); }
  .param-bar {
    display: flex; gap: 12px; flex-wrap: wrap; align-items: flex-end;
    padding: 8px 12px; border-bottom: 1px solid var(--border-primary);
  }
  .param { display: flex; flex-direction: column; gap: 3px; font-size: 0.78rem; color: var(--text-secondary); }
  .param input, .param select {
    padding: 4px 6px; border: 1px solid var(--border-primary); border-radius: 4px;
    background: var(--bg-primary); color: var(--text-primary);
  }
  .param-group {
    font-size: 0.68rem; text-transform: uppercase; letter-spacing: 0.05em;
    color: var(--text-tertiary); align-self: center;
  }
  .radios { display: flex; gap: 10px; flex-wrap: wrap; }
  .radio { display: inline-flex; align-items: center; gap: 4px; font-size: 0.8rem; color: var(--text-secondary); }
  .viz-tab-error { padding: 6px 12px; color: #b00020; background: rgba(176,0,32,0.08); font-size: 0.82rem; }
  .viz-tab-body { flex: 1; min-height: 0; display: flex; min-width: 0; }
  .viz-tab-main { flex: 1; min-width: 0; min-height: 0; overflow: auto; }
  .viz-tab-chat { width: 420px; flex: 0 0 auto; border-left: 1px solid var(--border-primary); min-height: 0; }
  .pane { height: 100%; }
  .btn.active { background: var(--accent-fill); color: var(--on-accent); border-color: transparent; }
  .publish-form { display: flex; flex-direction: column; gap: var(--space-xl); }
  .field-label {
    display: block; font-size: var(--font-xs); font-weight: 600;
    color: var(--text-secondary); text-transform: uppercase; letter-spacing: 0.5px;
    margin-bottom: var(--space-xs);
  }
  .publish-form select {
    width: 100%; padding: var(--space-md) var(--space-xl);
    border: 1px solid var(--border-primary); border-radius: var(--radius-md);
    font-size: var(--font-md); color: var(--text-primary); background: var(--bg-input);
    box-sizing: border-box;
  }
  .publish-form select:focus { outline: none; border-color: var(--color-accent); }
  .publish-consent { margin: 0; color: var(--text-secondary); font-size: var(--font-base); line-height: 1.5; }
  .consent-check { display: inline-flex; align-items: center; gap: var(--space-xs); margin-top: var(--space-xs); }
  .publish-err { color: var(--color-danger, #b00020); margin: 0; font-size: var(--font-base); }
  .publish-ok { color: var(--color-success, #1b7f3b); margin: 0; font-size: var(--font-base); word-break: break-all; }
  .publish-action {
    padding: var(--space-lg) var(--space-4xl); border-radius: var(--radius-md);
    font-size: var(--font-md); font-weight: 500; cursor: pointer;
    border: 1px solid var(--border-primary); background: var(--bg-secondary); color: var(--text-secondary);
  }
  .publish-action:hover:not(:disabled) { background: var(--border-primary); }
  .publish-action.primary { background: var(--accent-fill); color: var(--on-accent); border-color: transparent; }
  .publish-action.primary:hover:not(:disabled) { background: var(--accent-fill-hover); }
  .publish-action:disabled { opacity: 0.6; cursor: not-allowed; }
  :global(.spin) { animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
</style>
