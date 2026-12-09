<script>
  import { onMount } from 'svelte'
  import {
    Plus, Pin, PinOff, Trash2, BarChart3, FileSpreadsheet, Search, X, Settings, Tag,
  } from 'lucide-svelte'
  import {
    ListVizPages, DeleteVizPage, SetVizPagePinned, ListDataSources, ListLLMProviders,
    RemoveTagFromVizPage,
  } from '../wailsjs/go/main/App.js'
  import VizPageBuilder from './components/vizpages/VizPageBuilder.svelte'
  import VizPageSettingsDialog from './components/vizpages/VizPageSettingsDialog.svelte'
  import VizPageTagPopover from './components/vizpages/VizPageTagPopover.svelte'
  import IconBtn from './components/ui/IconBtn.svelte'
  import EmptyState from './components/ui/EmptyState.svelte'
  import { confirm } from './lib/confirm.svelte.js'

  let { onOpen = null } = $props()

  let pages = $state([])
  let dataSources = $state([])
  let providers = $state([])
  let loading = $state(true)
  let error = $state('')
  let showBuilder = $state(false)
  let showArchived = $state(false)
  let searchQuery = $state('')
  let filterTag = $state('')
  let settingsPage = $state(null)
  let rowTagPopoverForId = $state(null)

  let dataSourceNameByID = $derived(Object.fromEntries((dataSources || []).map((d) => [d.id, d.name])))
  let providerNameByID = $derived(Object.fromEntries((providers || []).map((p) => [p.id, p.name])))
  let allTags = $derived([...new Set((pages || []).flatMap((p) => p.tags || []))].sort())

  let filtered = $derived(
    (pages || []).filter((p) => {
      if (filterTag && !(p.tags || []).includes(filterTag)) return false
      if (searchQuery) {
        const q = searchQuery.toLowerCase()
        const hay = [
          p.name, p.description, (p.tags || []).join(' '),
          dataSourceNameByID[p.data_source_id], providerNameByID[p.llm_provider_id],
        ].join(' ').toLowerCase()
        if (!hay.includes(q)) return false
      }
      return true
    })
  )

  async function load() {
    loading = true
    error = ''
    try {
      pages = (await ListVizPages(showArchived)) || []
      if (!dataSources.length) dataSources = (await ListDataSources()) || []
      if (!providers.length) providers = (await ListLLMProviders()) || []
    } catch (e) {
      error = String(e)
    } finally {
      loading = false
    }
  }

  async function remove(p) {
    const ok = await confirm({
      title: 'Delete viz page?',
      body: `Delete "${p.name}"? This cannot be undone.`,
      confirmLabel: 'Delete',
      danger: true
    })
    if (!ok) return
    try {
      await DeleteVizPage(p.id)
      await load()
    } catch (e) { error = String(e) }
  }

  async function togglePin(p, e) {
    e?.stopPropagation?.()
    try {
      await SetVizPagePinned(p.id, !p.pinned)
      p.pinned = !p.pinned
    } catch (e) { error = String(e) }
  }

  async function handleRowRemoveTag(p, tag, e) {
    e?.stopPropagation?.()
    try {
      await RemoveTagFromVizPage(p.id, tag)
      await load()
    } catch (e) { error = String(e) }
  }

  function openSettings(p, e) {
    e?.stopPropagation?.()
    settingsPage = p
  }

  function toggleRowTagPopover(p, e) {
    e?.stopPropagation?.()
    rowTagPopoverForId = rowTagPopoverForId === p.id ? null : p.id
  }

  function clearFilters() {
    searchQuery = ''
    filterTag = ''
  }

  function statusBadge(p) {
    return `status-badge status-${p.last_run_status || 'never'}`
  }

  onMount(load)
</script>

<div class="viz-list">
  <header class="viz-list-header">
    <h2>Viz Pages</h2>
    <div class="spacer"></div>
    <label class="archived-toggle">
      <input type="checkbox" bind:checked={showArchived} onchange={load} />
      Show archived
    </label>
    <button class="btn primary" onclick={() => (showBuilder = true)}><Plus size={15} /> New Viz Page</button>
  </header>

  {#if error}<div class="viz-list-error">{error}</div>{/if}

  <div class="viz-filters">
    <div class="search-input-wrapper">
      <Search size={15} class="search-icon" />
      <input
        type="text"
        class="search-input"
        placeholder="Search by name, tag, data source, or model…"
        bind:value={searchQuery}
      />
      {#if searchQuery}
        <button class="search-clear-btn" onclick={() => (searchQuery = '')} title="Clear search" type="button">
          <X size={13} />
        </button>
      {/if}
    </div>
    <select class="filter-select" bind:value={filterTag}>
      <option value="">All tags</option>
      {#each allTags as tag}
        <option value={tag}>{tag}</option>
      {/each}
    </select>
  </div>

  <div class="viz-content">
    {#if loading}
      <div class="viz-list-empty">Loading…</div>
    {:else if pages.length === 0}
      <EmptyState
        title="No Viz Pages yet"
        hint="A Viz Page is a saved, refreshable page built from SQL, one HTML+CSS+JS file, and a YAML manifest. Create one with the AI builder, then discuss changes in its chat."
      />
    {:else if filtered.length === 0}
      <EmptyState
        title="No Viz Pages match your filters."
        hint="Try broadening your search or clearing the tag filter."
        actionLabel="Clear filters"
        onaction={clearFilters}
      />
    {:else}
      <div class="viz-rows">
        {#each filtered as p (p.id)}
          <div class="viz-row" class:archived={p.status === 'archived'} class:pinned={p.pinned}>
            <div
              class="viz-row-main"
              role="button"
              tabindex="0"
              onclick={() => onOpen?.(p.id)}
              onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen?.(p.id) } }}
            >
              <div class="viz-row-title">
                {#if p.pinned}<Pin size={13} class="pin-indicator" />{/if}
                {#if p.query_count > 1}<FileSpreadsheet size={15} />{:else}<BarChart3 size={15} />{/if}
                <strong>{p.name}</strong>
                {#if p.status === 'archived'}<span class="archived-badge">archived</span>{/if}
              </div>
              {#if p.description}<p class="viz-row-desc">{p.description}</p>{/if}
              <div class="viz-row-meta">
                <span class={statusBadge(p)}>{p.last_run_status || 'never'}</span>
                <span class="viz-row-date">{new Date(p.updated_at).toLocaleDateString()}</span>
                {#each p.tags || [] as tag}
                  <span class="tag-chip">
                    {tag}
                    <button class="tag-chip-remove" onclick={(e) => handleRowRemoveTag(p, tag, e)} title="Remove tag">
                      <X size={9} />
                    </button>
                  </span>
                {/each}
                {#if p.data_source_id}
                  <span class="viz-row-db">{dataSourceNameByID[p.data_source_id] || 'DB'}</span>
                {/if}
                {#if p.llm_provider_id}
                  <span class="viz-row-model">{providerNameByID[p.llm_provider_id] || 'LLM'}</span>
                {/if}
              </div>
            </div>
            <div class="viz-row-actions">
              <IconBtn size="sm" label={p.pinned ? 'Unpin' : 'Pin to top'} active={p.pinned} onclick={(e) => togglePin(p, e)}>
                {#if p.pinned}<PinOff size={14} />{:else}<Pin size={14} />{/if}
              </IconBtn>
              <div class="row-tag-popover-wrapper">
                <IconBtn size="sm" label="Add or remove tags" onclick={(e) => toggleRowTagPopover(p, e)}>
                  <Tag size={14} />
                </IconBtn>
                <VizPageTagPopover
                  page={p}
                  open={rowTagPopoverForId === p.id}
                  onchange={load}
                  onclose={() => (rowTagPopoverForId = null)}
                />
              </div>
              <IconBtn size="sm" label="Settings" onclick={(e) => openSettings(p, e)}>
                <Settings size={14} />
              </IconBtn>
              <IconBtn size="sm" label="Delete" onclick={(e) => { e?.stopPropagation?.(); remove(p) }}>
                <Trash2 size={14} />
              </IconBtn>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>

{#if showBuilder}
  <VizPageBuilder
    onClose={() => (showBuilder = false)}
    onSaved={() => { showBuilder = false; load() }}
  />
{/if}

<VizPageSettingsDialog
  page={settingsPage}
  open={!!settingsPage}
  {dataSources}
  llmProviders={providers}
  onclose={(changed) => { settingsPage = null; if (changed) load() }}
/>

<style>
  .viz-list { padding: 20px; height: 100%; overflow: auto; display: flex; flex-direction: column; min-height: 0; }
  .viz-list-header { display: flex; align-items: center; gap: 10px; margin-bottom: 14px; }
  .viz-list-header h2 { margin: 0; }
  .spacer { flex: 1; }
  .archived-toggle { display: flex; align-items: center; gap: 6px; font-size: 0.8rem; color: var(--text-secondary); }
  .viz-list-error { padding: 8px 12px; background: rgba(176,0,32,0.08); color: #b00020; border-radius: 6px; margin-bottom: 12px; font-size: 0.85rem; }
  .viz-list-empty { color: var(--text-tertiary); padding: 40px; text-align: center; }
  .viz-filters { display: flex; gap: 10px; margin-bottom: 14px; flex-wrap: wrap; }
  .search-input-wrapper { position: relative; flex: 1; min-width: 240px; display: flex; align-items: center; }
  .search-icon { position: absolute; left: 10px; color: var(--text-tertiary); pointer-events: none; }
  .search-input {
    width: 100%; padding: 7px 30px 7px 32px; border: 1px solid var(--border-primary);
    border-radius: 8px; background: var(--bg-input); color: var(--text-primary); font-size: 0.85rem;
  }
  .search-input:focus { outline: none; border-color: var(--color-accent); }
  .search-clear-btn { position: absolute; right: 8px; background: none; border: none; color: var(--text-tertiary); cursor: pointer; display: flex; }
  .filter-select { padding: 7px 10px; border: 1px solid var(--border-primary); border-radius: 8px; background: var(--bg-input); color: var(--text-primary); font-size: 0.85rem; }
  .viz-content { flex: 1; min-height: 0; }
  .viz-rows { display: flex; flex-direction: column; gap: 8px; }
  .viz-row {
    display: flex; align-items: stretch; gap: 4px;
    border: 1px solid var(--border-primary); border-radius: 10px; background: var(--bg-primary);
  }
  .viz-row.pinned { border-color: var(--color-accent); }
  .viz-row.archived { opacity: 0.7; }
  .viz-row-main { flex: 1; text-align: left; background: none; border: none; cursor: pointer; padding: 12px 14px; color: inherit; border-radius: 10px 0 0 10px; }
  .viz-row-main:hover { background: var(--bg-secondary); }
  .viz-row-title { display: flex; align-items: center; gap: 7px; margin-bottom: 4px; }
  .viz-row-title strong { font-size: 0.95rem; }
  .pin-indicator { color: var(--color-accent); }
  .archived-badge { font-size: 0.68rem; text-transform: uppercase; letter-spacing: 0.04em; background: var(--bg-secondary); color: var(--text-tertiary); padding: 1px 6px; border-radius: 999px; }
  .viz-row-desc { color: var(--text-secondary); font-size: 0.82rem; margin: 0 0 8px; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .viz-row-meta { display: flex; gap: 8px; flex-wrap: wrap; font-size: 0.75rem; color: var(--text-tertiary); align-items: center; }
  .viz-row-date { color: var(--text-tertiary); }
  .viz-row-db, .viz-row-model { background: var(--bg-secondary); color: var(--text-secondary); padding: 1px 7px; border-radius: 999px; }
  .tag-chip {
    display: inline-flex; align-items: center; gap: 3px;
    background: var(--color-accent-light); color: var(--color-accent);
    padding: 1px 7px; border-radius: 999px; font-size: 0.72rem;
  }
  .tag-chip-remove { background: none; border: none; color: var(--color-accent); cursor: pointer; padding: 0; display: flex; opacity: 0.6; }
  .tag-chip-remove:hover { opacity: 1; }
  .viz-row-actions { display: flex; align-items: center; gap: 2px; padding: 0 8px; }
  .row-tag-popover-wrapper { position: relative; }
  .status-badge { font-size: 0.72rem; padding: 1px 8px; border-radius: 999px; background: var(--bg-secondary); }
  .status-success { background: var(--color-success, #1b7f3b); color: #fff; }
  .status-error { background: #b00020; color: #fff; }
  .btn {
    display: inline-flex; align-items: center; gap: 5px; font-size: 0.82rem;
    padding: 6px 12px; border: 1px solid var(--border-primary); border-radius: 6px;
    background: var(--bg-primary); color: var(--text-secondary); cursor: pointer;
  }
  .btn.primary { background: var(--color-accent); color: #fff; border-color: transparent; }
</style>
