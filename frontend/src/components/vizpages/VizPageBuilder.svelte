<script>
  import { onMount, onDestroy } from 'svelte'
  import { EventsOn } from '../../../wailsjs/runtime/runtime.js'
  import { Wand2, X, Save, Square } from 'lucide-svelte'
  import {
    ListDataSources, ListConnections, ListLLMProviders, BuildVizPage, CancelVizPageBuild,
    CreateVizPage, UpdateVizPage, GetVizPage,
  } from '../../../wailsjs/go/main/App.js'

  let { editPageID = null, dataSourceID = null, onClose = null, onSaved = null } = $props()

  let sources = $state([])
  let connections = $state([])
  let providers = $state([])
  let selectedSource = $state(null)
  let selectedProvider = $state(null)
  let prompt = $state('')
  let description = $state('')
  let building = $state(false)
  let log = $state([])
  let result = $state(null)
  let error = $state('')
  let unsub = null

  // The logical connection name the host will stamp onto this page: the
  // selected data source's name normalized the same way the host does.
  let selectedSourceName = $derived(sources.find((s) => s.id === selectedSource)?.name || '')
  function connKey(name) {
    return String(name || '').toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '')
  }

  onMount(async () => {
    try {
      sources = (await ListDataSources()) || []
      connections = (await ListConnections()) || []
      providers = (await ListLLMProviders()) || []
      const defProvider = providers.find((p) => p.is_default)
      if (defProvider) selectedProvider = defProvider.id
      if (!selectedSource) {
        const byID = dataSourceID ? sources.find((s) => s.id === dataSourceID) : null
        const def = byID || sources.find((s) => s.is_default) || sources[0]
        if (def) selectedSource = def.id
      }
    } catch (e) {
      error = String(e)
    }
    unsub = EventsOn('vizpage:builder:progress', (ev) => {
      // Collapse consecutive heartbeats into a single live line so a slow model
      // shows ongoing progress without flooding the log.
      if (ev.type === 'waiting' && log.length && log[log.length - 1].type === 'waiting') {
        log = [...log.slice(0, -1), ev]
      } else {
        log = [...log, ev]
      }
    })
  })

  onDestroy(() => {
    if (typeof unsub === 'function') unsub()
  })

  async function build() {
    if (!selectedSource || !prompt.trim()) return
    building = true
    error = ''
    log = []
    result = null
    try {
      let current = null
      if (editPageID) {
        const vp = await GetVizPage(editPageID)
        current = { yaml_text: vp.yaml_text, sql_text: vp.sql_text, html_text: vp.html_text }
      }
      result = await BuildVizPage({
        data_source_id: selectedSource,
        provider_id: selectedProvider,
        prompt,
        description,
        current,
        theme: 'light',
      })
      if (result?.validation?.length) {
        error =
          'Validation issues: ' +
          result.validation
            .map((v) => `${v.artifact}${v.field ? '.' + v.field : ''}: ${v.message}`)
            .join('; ')
      }
    } catch (e) {
      error = String(e)
    } finally {
      building = false
    }
  }

  async function save() {
    if (!result) return
    if (result.validation?.length) {
      error = 'Cannot save: the build has validation errors. Fix them and rebuild.'
      return
    }
    try {
      // The model may already have persisted the page via the save_vizpage tool.
      if (result.viz_page_id) {
        onSaved?.()
        return
      }
      const input = {
        yaml_text: result.yaml_text,
        sql_text: result.sql_text,
        html_text: result.html_text,
        llm_provider_id: result.llm_provider_id ?? null,
        // Preserved for display on the Details tab; an empty value leaves any
        // previously stored prompt untouched.
        prompt: prompt.trim(),
      }
      if (editPageID) {
        await UpdateVizPage(editPageID, input)
      } else {
        await CreateVizPage(input)
      }
      onSaved?.()
    } catch (e) {
      error = String(e)
    }
  }
</script>

<div class="builder-overlay" role="dialog" aria-modal="true">
  <div class="builder">
    <header class="builder-header">
      <h3><Wand2 size={16} /> {editPageID ? 'Edit Dashboard with AI' : 'New Dashboard'}</h3>
      <button class="btn-icon" onclick={() => onClose?.()}><X size={16} /></button>
    </header>

    <div class="builder-form">
      <label>
        Data source
        <select bind:value={selectedSource}>
          {#each sources as s}<option value={s.id}>{s.name}</option>{/each}
        </select>
      </label>
      <label>
        LLM provider
        <select bind:value={selectedProvider}>
          {#each providers as p}<option value={p.id}>{p.name}</option>{/each}
        </select>
      </label>
    </div>

    {#if connections.length}
      <div class="builder-conns">
        <span class="conns-label">Connections</span>
        {#each connections as c}
          <span
            class="conn-chip"
            class:active={selectedSourceName && connKey(selectedSourceName) === c.name}
            title={`dialect: ${c.dialect}`}
          >{c.name}<em>{c.dialect}</em></span>
        {/each}
      </div>
    {/if}

    <textarea
      class="builder-prompt"
      placeholder="Describe the dashboard you want (e.g. 'Monthly revenue by region as a stacked bar chart, with a month filter')."
      bind:value={prompt}
      rows="4"
    ></textarea>

    {#if error}<div class="builder-error">{error}</div>{/if}

    <div class="builder-log">
      {#each log as ev}
        <div class="log-line">
          <span class="log-type">{ev.type}</span>
          <span>{ev.message || ev.artifact || ev.phase || ''}</span>
        </div>
      {/each}
    </div>

    {#if result}
      <div class="builder-result">
        <p>
          {#if result.summary}
            {result.summary}
          {:else if result.validation?.length}
            Build finished with validation issues (see above) — nothing was saved.
          {:else}
            Build complete.
          {/if}
        </p>
        <details open={!result.sql_text}>
          <summary>SQL{result.sql_text ? '' : ' (empty)'}</summary>
          <pre><code>{result.sql_text}</code></pre>
        </details>
        <details open={!result.yaml_text}>
          <summary>YAML{result.yaml_text ? '' : ' (empty)'}</summary>
          <pre><code>{result.yaml_text}</code></pre>
        </details>
        <details open={!result.html_text}>
          <summary>HTML{result.html_text ? '' : ' (empty)'}</summary>
          <pre><code>{result.html_text}</code></pre>
        </details>
      </div>
    {/if}

    <footer class="builder-footer">
      {#if building}
        <button class="btn" onclick={() => CancelVizPageBuild()}><Square size={14} /> Stop</button>
      {:else}
        <button class="btn primary" onclick={build}><Wand2 size={14} /> Build</button>
      {/if}
      <div class="spacer"></div>
      <button class="btn" onclick={() => onClose?.()}>Close</button>
      <button class="btn primary" onclick={save} disabled={!result || (result.validation?.length ?? 0) > 0}><Save size={14} /> Save</button>
    </footer>
  </div>
</div>

<style>
  .builder-overlay {
    position: fixed; inset: 0; background: rgba(0,0,0,0.4);
    display: flex; align-items: center; justify-content: center; z-index: 100;
  }
  .builder {
    background: var(--bg-primary); border-radius: 10px; width: min(760px, 92vw);
    max-height: 88vh; display: flex; flex-direction: column; overflow: hidden;
    border: 1px solid var(--border-primary);
  }
  .builder-header {
    display: flex; align-items: center; justify-content: space-between;
    padding: 12px 16px; border-bottom: 1px solid var(--border-primary);
  }
  .builder-header h3 { margin: 0; font-size: 1rem; display: flex; align-items: center; gap: 8px; }
  .btn-icon { background: none; border: none; cursor: pointer; color: var(--text-secondary); }
  .builder-form { display: flex; gap: 12px; padding: 12px 16px 0; flex-wrap: wrap; }
  .builder-form label { display: flex; flex-direction: column; gap: 4px; font-size: 0.8rem; color: var(--text-secondary); flex: 1; min-width: 180px; }
  .builder-form select { padding: 6px; border: 1px solid var(--border-primary); border-radius: 6px; background: var(--bg-primary); color: var(--text-primary); }
  .builder-conns { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; padding: 8px 16px 0; font-size: 0.78rem; }
  .conns-label { color: var(--text-tertiary); margin-right: 2px; }
  .conn-chip { display: inline-flex; align-items: center; gap: 5px; padding: 2px 8px; border: 1px solid var(--border-primary); border-radius: 999px; color: var(--text-secondary); }
  .conn-chip em { font-style: normal; color: var(--text-tertiary); font-size: 0.7rem; }
  .conn-chip.active { border-color: var(--color-accent); color: var(--text-primary); }
  .builder-prompt { margin: 12px 16px 0; padding: 10px; border: 1px solid var(--border-primary); border-radius: 6px; background: var(--bg-primary); color: var(--text-primary); resize: vertical; font-family: inherit; }
  .builder-error { margin: 10px 16px 0; padding: 8px 10px; background: rgba(176,0,32,0.08); color: #b00020; border-radius: 6px; font-size: 0.82rem; }
  .builder-log { margin: 12px 16px; padding: 8px; background: var(--bg-secondary); border-radius: 6px; max-height: 160px; overflow: auto; font-size: 0.78rem; }
  .log-line { display: flex; gap: 8px; padding: 1px 0; }
  .log-type { color: var(--text-tertiary); min-width: 60px; }
  .builder-result { margin: 0 16px 12px; font-size: 0.82rem; }
  .builder-result pre { background: var(--bg-secondary); padding: 8px; border-radius: 6px; overflow: auto; max-height: 200px; }
  .builder-footer { display: flex; gap: 8px; padding: 12px 16px; border-top: 1px solid var(--border-primary); }
  .spacer { flex: 1; }
  .btn {
    display: inline-flex; align-items: center; gap: 5px; font-size: 0.82rem;
    padding: 6px 12px; border: 1px solid var(--border-primary); border-radius: 6px;
    background: var(--bg-primary); color: var(--text-secondary); cursor: pointer;
  }
  .btn:hover { background: var(--bg-secondary); }
  .btn.primary { background: var(--accent-fill); color: var(--on-accent); border-color: transparent; }
  .btn:disabled { opacity: 0.5; cursor: default; }
</style>
