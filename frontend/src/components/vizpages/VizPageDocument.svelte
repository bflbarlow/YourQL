<script>
  import { Download, FileText, Printer, Database, ChevronDown, ChevronRight, Image, Upload, Trash2 } from 'lucide-svelte'
  import { ListVizPageQueries, ListVizPageUserAssets, AddVizPageAssets, DeleteVizPageUserAsset } from '../../../wailsjs/go/main/App.js'

  let {
    page = null,
    result = null,
    runs = [],
    registry = [],
    onExport = null,
    onPrint = null,
    onAssetsChanged = null,
  } = $props()

  let showSQL = $state(true)
  let queryFiles = $state([])
  let assets = $state([])
  let assetError = $state('')
  let assetsBusy = $state(false)

  // The page's queries as individual files (HDVB queries/<name>.sql) and its
  // author-uploaded assets. Fetched from the canonical sql_text so the view
  // shows exactly what the bundle ships.
  $effect(() => {
    const id = page?.id
    if (!id) {
      queryFiles = []
      assets = []
      return
    }
    ListVizPageQueries(id)
      .then((qs) => (queryFiles = qs || []))
      .catch(() => (queryFiles = []))
    ListVizPageUserAssets(id)
      .then((as) => (assets = as || []))
      .catch(() => (assets = []))
  })

  async function addAssets() {
    if (!page?.id) return
    assetsBusy = true
    assetError = ''
    try {
      const res = await AddVizPageAssets(page.id)
      assets = res?.assets || (await ListVizPageUserAssets(page.id)) || []
      const problems = res?.problems || []
      if (problems.length) assetError = problems.join('; ')
      if ((res?.added || []).length) onAssetsChanged?.()
    } catch (e) {
      assetError = String(e)
    } finally {
      assetsBusy = false
    }
  }

  async function removeAsset(a) {
    if (!page?.id) return
    assetError = ''
    try {
      await DeleteVizPageUserAsset(page.id, a.id)
      assets = assets.filter((x) => x.id !== a.id)
      onAssetsChanged?.()
    } catch (e) {
      assetError = String(e)
    }
  }

  function fmtSize(n) {
    if (n === null || n === undefined) return ''
    if (n < 1024) return `${n} B`
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
    return `${(n / (1024 * 1024)).toFixed(1)} MB`
  }
  const manifest = $derived.by(() => {
    try {
      return JSON.parse(page?.manifest_json || '{}')
    } catch {
      return {}
    }
  })

  const queries = $derived(result?.payload?.queries || {})
  const queryNames = $derived(Object.keys(queries))
  const params = $derived(result?.payload?.params || {})
  const libs = $derived(manifest?.libraries || [])

  function licenseFor(id) {
    return registry.find((r) => r.id === id)?.license || ''
  }

  function shortHash(h) {
    if (!h) return ''
    return h.length > 18 ? h.slice(0, 18) + '…' : h
  }

  function cell(v) {
    if (v === null || v === undefined) return ''
    if (typeof v === 'object') return JSON.stringify(v)
    return String(v)
  }
</script>

<div class="viz-doc">
  <header class="viz-doc-header">
    <div>
      <h2>{page?.name || 'Dashboard'}</h2>
      {#if page?.description}<p class="desc">{page.description}</p>{/if}
      <div class="meta">
        <span><Database size={13} /> data source {page?.data_source_id}</span>
        <span>queries: {page?.query_count ?? queryNames.length}</span>
        {#if page?.bundle_hash}<span title={page.bundle_hash}>bundle {shortHash(page.bundle_hash)}</span>{/if}
      </div>
      {#if manifest?.tags?.length}
        <div class="tags">
          {#each manifest.tags as t}<span class="tag">{t}</span>{/each}
        </div>
      {/if}
    </div>
    <div class="viz-doc-actions">
      <button class="btn" onclick={() => onExport?.('html')} title="Save one self-contained .html with the report, libraries, and data built in — opens offline in any browser"><FileText size={14} /> Single-file HTML</button>
      <button class="btn" onclick={() => onExport?.('markdown')}><Download size={14} /> Markdown</button>
      <button class="btn" onclick={() => onExport?.('csv')}><Download size={14} /> CSV</button>
      <button class="btn" onclick={() => onExport?.('png')}><Image size={14} /> PNG</button>
      <button class="btn" onclick={() => onExport?.('bundle')}><Download size={14} /> Bundle</button>
      <button class="btn" onclick={() => onPrint?.()}><Printer size={14} /> Print</button>
    </div>
  </header>

  {#if Object.keys(params).length}
    <section class="viz-doc-section">
      <h3>Query parameters</h3>
      <div class="params">
        {#each Object.entries(params) as [k, v]}
          <span class="param"><em>{k}</em>: {v}</span>
        {/each}
      </div>
    </section>
  {/if}

  <section class="viz-doc-section">
    <button class="disclosure" onclick={() => (showSQL = !showSQL)}>
      {#if showSQL}<ChevronDown size={14} />{:else}<ChevronRight size={14} />{/if} Queries ({queryFiles.length || page?.query_count || 0})
    </button>
    {#if showSQL}
      {#if queryFiles.length}
        {#each queryFiles as q}
          <details class="query-file" open={queryFiles.length === 1}>
            <summary><code>queries/{q.name}.sql</code></summary>
            <pre class="sql"><code>{q.sql}</code></pre>
          </details>
        {/each}
      {:else}
        <pre class="sql"><code>{page?.sql_text || ''}</code></pre>
      {/if}
    {/if}
  </section>

  {#if result?.query_meta?.length}
    <section class="viz-doc-section">
      <h3>Queries</h3>
      <ul class="query-meta">
        {#each result.query_meta as q}
          <li>
            <code>{q.name}</code>
            {#if q.error}<span class="err">error: {q.error}</span>
            {:else}<span>{q.row_count} row(s) · {q.duration_ms} ms{#if q.truncated} · truncated{/if}</span>{/if}
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#each queryNames as name}
    <section class="viz-doc-section">
      <h3><code>{name}</code> <span class="rowcount">{queries[name].row_count} row(s)</span></h3>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>{#each queries[name].columns as c}<th>{c}</th>{/each}</tr>
          </thead>
          <tbody>
            {#each queries[name].rows as row}
              <tr>{#each row as v}<td>{cell(v)}</td>{/each}</tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/each}

  {#if libs.length}
    <section class="viz-doc-section">
      <h3>Libraries</h3>
      <ul class="libs">
        {#each libs as l}
          <li><code>{l.id}</code> {l.version} {#if licenseFor(l.id)}<span class="lic">{licenseFor(l.id)}</span>{/if}</li>
        {/each}
      </ul>
    </section>
  {/if}

  <section class="viz-doc-section">
    <h3 class="asset-head">
      <span>Assets {#if assets.length}<span class="rowcount">{assets.length}</span>{/if}</span>
      <button class="btn" onclick={addAssets} disabled={assetsBusy}>
        <Upload size={14} /> {assetsBusy ? 'Adding…' : 'Add files'}
      </button>
    </h3>
    <p class="asset-hint">Images, fonts, GeoJSON, or JSON in the bundle under <code>assets/</code>. Reference one by its relative path (e.g. <code>&lt;img src="assets/logo.svg"&gt;</code>); the engine inlines it so the page renders offline.</p>
    {#if assetError}<p class="asset-err">{assetError}</p>{/if}
    {#if assets.length}
      <ul class="assets">
        {#each assets as a (a.id)}
          <li>
            <code>assets/{a.name}</code>
            <span class="asset-meta">{a.media_type || 'file'} · {fmtSize(a.size_bytes)}</span>
            <button class="asset-del" title="Remove" aria-label="Remove {a.name}" onclick={() => removeAsset(a)}>
              <Trash2 size={13} />
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  {#if runs.length}
    <section class="viz-doc-section">
      <h3>Run history</h3>
      <ul class="runs">
        {#each runs as r}
          <li>
            <span class="status-badge status-{r.status}">{r.status}</span>
            <span>{new Date(r.created_at).toLocaleString()}</span>
            <span>{r.trigger}</span>
            <span>{r.row_count} row(s)</span>
            <span>{r.duration_ms} ms</span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if page?.prompt}
    <section class="viz-doc-section">
      <h3>Prompt</h3>
      <pre class="prompt">{page.prompt}</pre>
    </section>
  {/if}
</div>

<style>
  .viz-doc { padding: 16px; overflow: auto; height: 100%; }
  .viz-doc-header { display: flex; justify-content: space-between; gap: 16px; flex-wrap: wrap; margin-bottom: 16px; }
  .viz-doc-header h2 { margin: 0 0 4px; }
  .desc { color: var(--text-secondary); margin: 0 0 8px; }
  .meta { display: flex; gap: 14px; flex-wrap: wrap; color: var(--text-tertiary); font-size: 0.82rem; }
  .meta span { display: inline-flex; align-items: center; gap: 4px; }
  .tags { margin-top: 6px; display: flex; gap: 6px; flex-wrap: wrap; }
  .tag { background: var(--bg-secondary); padding: 1px 8px; border-radius: 999px; font-size: 0.75rem; }
  .viz-doc-actions { display: flex; gap: 6px; flex-wrap: wrap; align-items: flex-start; }
  .btn {
    display: inline-flex; align-items: center; gap: 5px; font-size: 0.8rem;
    padding: 5px 10px; border: 1px solid var(--border-primary); border-radius: 6px;
    background: var(--bg-primary); color: var(--text-secondary); cursor: pointer;
  }
  .btn:hover { background: var(--bg-secondary); }
  .viz-doc-section { margin-bottom: 18px; }
  .viz-doc-section h3 { font-size: 0.9rem; margin: 0 0 8px; display: flex; gap: 8px; align-items: baseline; }
  .rowcount { color: var(--text-tertiary); font-size: 0.78rem; font-weight: normal; }
  .table-wrap { overflow: auto; border: 1px solid var(--border-primary); border-radius: 6px; max-height: 360px; }
  table { border-collapse: collapse; width: 100%; font-size: 0.82rem; }
  th, td { text-align: left; padding: 6px 10px; border-bottom: 1px solid var(--border-primary); white-space: nowrap; }
  th { position: sticky; top: 0; background: var(--bg-secondary); }
  .params { display: flex; gap: 12px; flex-wrap: wrap; font-size: 0.85rem; }
  .param em { color: var(--text-tertiary); font-style: normal; }
  .query-meta, .libs, .runs { list-style: none; margin: 0; padding: 0; font-size: 0.82rem; }
  .query-meta li, .libs li, .runs li { display: flex; gap: 10px; align-items: center; padding: 4px 0; flex-wrap: wrap; }
  .err { color: #b00020; }
  .lic { color: var(--text-tertiary); font-size: 0.75rem; }
  .asset-head { display: flex; justify-content: space-between; align-items: center; }
  .asset-hint { color: var(--text-tertiary); font-size: 0.8rem; margin: 0 0 8px; }
  .asset-err { color: #b00020; margin: 0 0 6px; font-size: 0.8rem; }
  .assets { list-style: none; margin: 0; padding: 0; font-size: 0.82rem; }
  .assets li { display: flex; gap: 10px; align-items: center; padding: 4px 0; }
  .asset-meta { color: var(--text-tertiary); font-size: 0.75rem; }
  .asset-del {
    margin-left: auto; display: inline-flex; align-items: center; padding: 3px 6px;
    border: 1px solid var(--border-primary); border-radius: 4px; background: var(--bg-primary);
    color: var(--text-secondary); cursor: pointer;
  }
  .asset-del:hover { color: #b00020; border-color: #b00020; }
  .disclosure { background: none; border: none; cursor: pointer; color: var(--text-secondary); display: inline-flex; align-items: center; gap: 4px; font-size: 0.85rem; padding: 0; }
  .sql { background: var(--bg-secondary); padding: 12px; border-radius: 6px; overflow: auto; font-size: 0.8rem; }
  .prompt { background: var(--bg-secondary); padding: 12px; border-radius: 6px; overflow: auto; font-size: 0.82rem; white-space: pre-wrap; word-break: break-word; margin: 0; color: var(--text-secondary); }
  .query-file { margin-bottom: 6px; }
  .query-file summary { cursor: pointer; font-size: 0.82rem; padding: 2px 0; }
  .query-file .sql { margin-top: 4px; }
  .status-badge { font-size: 0.72rem; padding: 1px 8px; border-radius: 999px; background: var(--bg-secondary); }
  .status-success { background: var(--color-success, #1b7f3b); color: #fff; }
  .status-error { background: #b00020; color: #fff; }
</style>
