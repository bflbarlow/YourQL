<script>
  import { onMount } from 'svelte'
  import {
    Plus, Pin, PinOff, Search, X, Settings, Tag,
  } from 'lucide-svelte'
  import {
    ListVizPages, SetVizPagePinned, ListDataSources, ListLLMProviders,
    RemoveTagFromVizPage,
  } from '../wailsjs/go/main/App.js'
  import VizPageBuilder from './components/vizpages/VizPageBuilder.svelte'
  import VizPageSettingsDialog from './components/vizpages/VizPageSettingsDialog.svelte'
  import VizPageTagPopover from './components/vizpages/VizPageTagPopover.svelte'
  import IconBtn from './components/ui/IconBtn.svelte'
  import EmptyState from './components/ui/EmptyState.svelte'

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
  let filterDataSource = $state('')
  let filterLLM = $state('')
  let settingsPage = $state(null)
  let rowTagPopoverForId = $state(null)

  let dataSourceNameByID = $derived(Object.fromEntries((dataSources || []).map((d) => [d.id, d.name])))
  let providerNameByID = $derived(Object.fromEntries((providers || []).map((p) => [p.id, p.name])))
  let allTags = $derived([...new Set((pages || []).flatMap((p) => p.tags || []))].sort())

  let filtered = $derived(
    (pages || []).filter((p) => {
      if (filterTag && !(p.tags || []).includes(filterTag)) return false
      if (filterDataSource && p.data_source_id !== +filterDataSource) {
        if (!p.pinned) return false
      }
      if (filterLLM && p.llm_provider_id !== +filterLLM) {
        if (!p.pinned) return false
      }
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
    filterDataSource = ''
    filterLLM = ''
  }

  function statusBadge(p) {
    return `status-badge status-${p.last_run_status || 'never'}`
  }

  onMount(load)
</script>

<div class="view-container list-view">
  <div class="view-header">
    <h2>Dashboards</h2>
    <div class="view-header-actions">
      <label class="archived-toggle">
        <input type="checkbox" bind:checked={showArchived} onchange={load} />
        Show archived
      </label>
      <button class="btn btn-primary" onclick={() => (showBuilder = true)}><Plus size={14} style="vertical-align: -2px;" /> New Dashboard</button>
    </div>
  </div>

  <div class="discussion-filters">
    <div class="search-row">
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
      <select class="filter-select" bind:value={filterDataSource}>
        <option value="">All data sources</option>
        {#each dataSources as ds}
          <option value={ds.id}>{ds.name}</option>
        {/each}
      </select>
      <select class="filter-select" bind:value={filterLLM}>
        <option value="">All models</option>
        {#each providers as pr}
          <option value={pr.id}>{pr.name}</option>
        {/each}
      </select>
      <select class="filter-select" bind:value={filterTag}>
        <option value="">All tags</option>
        {#each allTags as tag}
          <option value={tag}>{tag}</option>
        {/each}
      </select>
    </div>
    {#if searchQuery || filterTag || filterDataSource || filterLLM}
      <div class="active-filters-row">
        <span class="active-filters-label">{filtered.length} of {pages.length} dashboards</span>
        {#if filterDataSource}
          <span class="filter-pill">{dataSourceNameByID[+filterDataSource] || 'Data source'} <button onclick={() => (filterDataSource = '')} title="Remove filter"><X size={11} /></button></span>
        {/if}
        {#if filterLLM}
          <span class="filter-pill">{providerNameByID[+filterLLM] || 'Model'} <button onclick={() => (filterLLM = '')} title="Remove filter"><X size={11} /></button></span>
        {/if}
        {#if filterTag}
          <span class="filter-pill">{filterTag} <button onclick={() => (filterTag = '')} title="Remove filter"><X size={11} /></button></span>
        {/if}
        <button class="btn-clear-filters" onclick={clearFilters}>Clear all</button>
      </div>
    {/if}
  </div>

  <div class="view-content">
    {#if error}<div class="viz-list-error">{error}</div>{/if}
    {#if loading}
      <div class="viz-list-empty">Loading…</div>
    {:else if pages.length === 0}
      <EmptyState
        title="No dashboards found"
        hint="Create a new dashboard to start visualizing your data."
        actionLabel="+ New Dashboard"
        onaction={() => (showBuilder = true)}
      />
    {:else if filtered.length === 0}
      <EmptyState
        title="No dashboards match your filters."
        hint="Try broadening your search or clearing the filters."
        actionLabel="Clear filters"
        onaction={clearFilters}
      />
    {:else}
      <div class="conversations-list">
        {#each filtered as p (p.id)}
          <div class="conversation-row" class:archived={p.status === 'archived'} class:pinned={p.pinned}>
            <div
              class="conversation-item"
              role="button"
              tabindex="0"
              onclick={() => onOpen?.(p.id)}
              onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen?.(p.id) } }}
            >
              <div class="conversation-title">
                {#if p.pinned}<Pin size={13} class="pin-indicator" />{/if}
                {p.name}
              </div>
              {#if p.description}<p class="conversation-desc">{p.description}</p>{/if}
              <div class="conversation-meta">
                <span>{new Date(p.updated_at).toLocaleDateString()}</span>
                <span class={statusBadge(p)}>{p.last_run_status || 'never'}</span>
                {#each p.tags || [] as tag}
                  <span class="tag-chip tag-chip-row">
                    {tag}
                    <button class="tag-chip-remove" onclick={(e) => handleRowRemoveTag(p, tag, e)} title="Remove tag">
                      <X size={9} />
                    </button>
                  </span>
                {/each}
                {#if p.data_source_id}
                  <span class="conversation-db">{dataSourceNameByID[p.data_source_id] || 'DB'}</span>
                {/if}
                {#if p.llm_provider_id}
                  <span class="conversation-model">{providerNameByID[p.llm_provider_id] || 'LLM'}</span>
                {/if}
              </div>
            </div>
            <div class="conversation-row-actions">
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
  onclose={(changed, duplicated) => {
    settingsPage = null
    // Duplicating hands back the new copy so it can be opened directly.
    if (duplicated) onOpen?.(duplicated.id)
    else if (changed) load()
  }}
/>

<style>
  /* Only dashboard-specific styles live here; all list chrome/rows come from
   * the shared .list-view stylesheet (src/lists.css), identical to Discussions. */
  .viz-list-error {
    padding: var(--space-md) var(--space-lg);
    background: rgba(176, 0, 32, 0.08);
    color: #b00020;
    border-radius: var(--radius-md);
    margin-bottom: var(--space-lg);
    font-size: var(--font-sm);
  }
  .viz-list-empty {
    color: var(--text-tertiary);
    padding: var(--space-7xl);
    text-align: center;
  }
  .status-badge {
    font-size: var(--font-xs);
    padding: var(--space-2xs) var(--space-md);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    text-transform: capitalize;
  }
  .status-success { background: var(--color-success, #1b7f3b); color: #fff; }
  .status-error { background: #b00020; color: #fff; }
</style>
