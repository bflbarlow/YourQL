<script>
  // Viz Page settings — the "settings" half of the list/chat experience. Edits
  // are persisted through UpdateVizPageSettings; tags are managed separately.
  import { Copy, Trash2 } from 'lucide-svelte'
  import Modal from '../ui/Modal.svelte'
  import ConfirmDialog from '../ui/ConfirmDialog.svelte'
  import {
    UpdateVizPageSettings, SetVizPageStatus, DeleteVizPage,
    AddTagToVizPage, RemoveTagFromVizPage, GetTagsForVizPage, ListAllTags,
    DuplicateVizPage,
  } from '../../../wailsjs/go/main/App.js'

  let {
    page = null,
    dataSources = [],
    llmProviders = [],
    open = false,
    onclose = () => {},      // onclose(changed:boolean, duplicated?)
    ondeleted = () => {},    // fired after a successful delete
  } = $props()

  let form = $state({
    name: '', description: '', data_source_id: 0,
    llm_provider_id: null, refresh_mode: 'manual',
    refresh_interval_seconds: 0, status: 'active',
  })
  let tags = $state([])
  let allTags = $state([])
  let tagInput = $state('')
  let deleteConfirmOpen = $state(false)
  let error = $state('')

  $effect(() => {
    if (open && page?.id) {
      form = {
        name: page.name || '',
        description: page.description || '',
        data_source_id: page.data_source_id || 0,
        llm_provider_id: page.llm_provider_id ?? null,
        refresh_mode: page.refresh_mode || 'manual',
        refresh_interval_seconds: page.refresh_interval_seconds || 0,
        status: page.status || 'active',
      }
      error = ''
      loadTags()
    }
  })

  async function loadTags() {
    try {
      tags = (await GetTagsForVizPage(page.id)) || []
      allTags = (await ListAllTags()) || []
    } catch (e) { console.error('Failed to load viz page tags:', e) }
  }

  let tagSuggestions = $derived(
    (allTags || []).filter(t =>
      t.toLowerCase().includes((tagInput || '').toLowerCase()) && !tags.includes(t)
    ).slice(0, 8)
  )

  // Serialize saves so rapid edits don't race; keep only the latest.
  let saving = false
  let pending = false
  async function save() {
    if (!page?.id) return
    if (saving) { pending = true; return }
    saving = true
    try {
      await UpdateVizPageSettings(page.id, {
        name: form.name,
        description: form.description,
        data_source_id: Number(form.data_source_id) || 0,
        llm_provider_id: form.llm_provider_id ? Number(form.llm_provider_id) : null,
        refresh_mode: form.refresh_mode,
        refresh_interval_seconds: Number(form.refresh_interval_seconds) || 0,
        status: form.status,
      })
      error = ''
    } catch (e) {
      error = String(e)
    } finally {
      saving = false
      if (pending) { pending = false; save() }
    }
  }

  function handleRefreshMode(e) {
    form.refresh_mode = e.target.value
    if (form.refresh_mode !== 'interval') form.refresh_interval_seconds = 0
    save()
  }

  async function addTag(name) {
    const val = (name || '').trim()
    if (!val) return
    try {
      await AddTagToVizPage(page.id, val)
      tags = (await GetTagsForVizPage(page.id)) || []
      allTags = (await ListAllTags()) || []
      tagInput = ''
    } catch (e) { console.error('Failed to add tag:', e) }
  }

  async function removeTag(name) {
    try {
      await RemoveTagFromVizPage(page.id, name)
      tags = (await GetTagsForVizPage(page.id)) || []
      allTags = (await ListAllTags()) || []
    } catch (e) { console.error('Failed to remove tag:', e) }
  }

  function handleTagKeydown(e) {
    if (e.key === 'Enter') {
      e.preventDefault()
      const val = tagInput.trim()
      if (!val) return
      const match = tagSuggestions.find(t => t.toLowerCase() === val.toLowerCase())
      addTag(match || val)
    }
  }

  async function archive() {
    form.status = 'archived'
    await save()
    onclose(true)
  }
  async function restore() {
    form.status = 'active'
    await save()
    onclose(true)
  }
  // Copy this dashboard: the original is kept exactly as it is and the copy is
  // handed back so the host can open it and work on the new idea.
  async function duplicate() {
    try {
      const dup = await DuplicateVizPage(page.id)
      onclose(false, dup)
    } catch (e) { error = String(e) }
  }

  async function doDelete() {
    try {
      await DeleteVizPage(page.id)
      deleteConfirmOpen = false
      ondeleted(page.id)
      onclose(true)
    } catch (e) { error = String(e) }
  }
</script>

<Modal open={open && !!page} title={page ? `Settings for “${page.name}”` : ''} width="lg" onclose={() => onclose(false)}>
  {#if page}
    <div class="vp-body">
      {#if error}<div class="vp-error">{error}</div>{/if}

      <section>
        <label class="field-label" for="vp-name">Name</label>
        <input id="vp-name" type="text" bind:value={form.name}
          onkeydown={(e) => e.key === 'Enter' && e.target.blur()}
          onblur={save} />
      </section>

      <section>
        <label class="field-label" for="vp-desc">Description</label>
        <textarea id="vp-desc" rows="3" bind:value={form.description} onblur={save}></textarea>
      </section>

      <section>
        <label class="field-label" for="vp-source">Data source</label>
        <select id="vp-source" bind:value={form.data_source_id} onchange={save}>
          {#each dataSources as ds}
            <option value={ds.id}>{ds.name}{ds.archived ? ' (archived)' : ''}</option>
          {/each}
        </select>
      </section>

      <section>
        <label class="field-label" for="vp-provider">LLM provider (for the chat)</label>
        <select id="vp-provider" bind:value={form.llm_provider_id} onchange={save}>
          <option value={null}>(default)</option>
          {#each llmProviders as p}
            <option value={p.id}>{p.name}{p.archived ? ' (archived)' : ''}</option>
          {/each}
        </select>
      </section>

      <section>
        <span class="field-label">Refresh</span>
        <div class="limit-group">
          <select bind:value={form.refresh_mode} onchange={handleRefreshMode}>
            <option value="manual">Manual</option>
            <option value="on_open">On open</option>
            <option value="interval">Interval</option>
          </select>
          {#if form.refresh_mode === 'interval'}
            <input type="number" min="60" max="86400" bind:value={form.refresh_interval_seconds} onblur={save} />
            <span class="hint-inline">seconds</span>
          {/if}
        </div>
      </section>

      <section>
        <label class="check"><input type="checkbox" checked={form.status === 'active'} onchange={(e) => { form.status = e.target.checked ? 'active' : 'archived'; save() }} /> Active (uncheck to archive)</label>
      </section>

      <hr />

      <section>
        <span class="section-title">Tags</span>
        <div class="tag-chips">
          {#each tags as tag}
            <span class="chip">
              {tag}
              <button onclick={() => removeTag(tag)} title="Remove tag" aria-label="Remove tag {tag}" type="button">&times;</button>
            </span>
          {/each}
        </div>
        <div class="tag-input-wrapper">
          <input type="text" placeholder="Add a tag…" bind:value={tagInput} onkeydown={handleTagKeydown} />
          {#if tagSuggestions.length > 0}
            <div class="tag-suggestions">
              {#each tagSuggestions as suggestion}
                <button type="button" onclick={() => addTag(suggestion)}>{suggestion}</button>
              {/each}
            </div>
          {/if}
        </div>
      </section>

      <hr />

      <section class="actions">
        <button class="action-btn" onclick={duplicate} title="Duplicate — keep this dashboard and edit the copy" type="button"><Copy size={14} /> Duplicate</button>
        {#if form.status === 'archived'}
          <button class="action-btn success-ghost" onclick={restore} type="button">Restore</button>
        {:else}
          <button class="action-btn" onclick={archive} type="button">Archive</button>
        {/if}
        <button class="action-btn danger-solid" onclick={() => (deleteConfirmOpen = true)} type="button"><Trash2 size={14} /> Delete</button>
      </section>
    </div>
  {/if}
</Modal>

<ConfirmDialog
  open={deleteConfirmOpen}
  title="Delete Dashboard"
  body={page ? `Delete “${page.name}”? Its run history is removed too.` : ''}
  confirmLabel="Delete"
  onconfirm={doDelete}
  onclose={() => (deleteConfirmOpen = false)}
/>

<style>
  .vp-body { display: flex; flex-direction: column; gap: var(--space-xl); }
  section { padding: var(--space-md); }
  hr { border: none; border-top: 1px solid var(--border-secondary); margin: 0; }
  .vp-error { margin: var(--space-md); padding: var(--space-sm) var(--space-md); background: rgba(176,0,32,0.08); color: #b00020; border-radius: var(--radius-md); font-size: var(--font-sm); }
  .field-label {
    display: block; font-size: var(--font-xs); font-weight: 600; color: var(--text-secondary);
    text-transform: uppercase; letter-spacing: 0.5px; margin-bottom: var(--space-xs);
  }
  .section-title { display: block; font-weight: 600; font-size: var(--font-sm); margin-bottom: var(--space-sm); color: var(--text-secondary); }
  section select, section input[type="text"], section input[type="number"], section textarea {
    width: 100%; padding: var(--space-md) var(--space-xl); border: 1px solid var(--border-primary);
    border-radius: var(--radius-md); font-size: var(--font-md); color: var(--text-primary);
    background: var(--bg-input); box-sizing: border-box;
  }
  section textarea { resize: vertical; font-family: inherit; }
  section select:focus, section input:focus, section textarea:focus { outline: none; border-color: var(--color-accent); }
  .limit-group { display: flex; gap: var(--space-md); align-items: center; }
  .limit-group select { flex: 1; }
  .limit-group input[type="number"] { width: 8rem; }
  .hint-inline { color: var(--text-tertiary); font-size: var(--font-xs); }
  .check { display: flex; align-items: center; gap: var(--space-md); font-size: var(--font-base); color: var(--text-secondary); cursor: pointer; }
  .check input { width: var(--space-3xl); height: var(--space-3xl); accent-color: var(--color-accent); }
  .tag-chips { display: flex; flex-wrap: wrap; gap: var(--space-xs); }
  .chip {
    display: inline-flex; align-items: center; gap: var(--space-2xs);
    background: var(--color-accent-light); color: var(--color-accent);
    padding: var(--space-2xs) var(--space-sm); border-radius: var(--radius-sm); font-size: var(--font-xs);
  }
  .chip button { background: none; border: none; color: var(--color-accent); cursor: pointer; padding: 0; line-height: 1; opacity: 0.6; }
  .chip button:hover { opacity: 1; }
  .tag-input-wrapper { position: relative; margin-top: var(--space-sm); }
  .tag-suggestions {
    position: absolute; top: 100%; left: 0; right: 0; background: var(--bg-primary);
    border: 1px solid var(--border-primary); border-top: none;
    border-radius: 0 0 var(--radius-md) var(--radius-md); z-index: calc(var(--z-modal) + 1); max-height: 200px; overflow-y: auto;
  }
  .tag-suggestions button {
    display: block; width: 100%; text-align: left; padding: var(--space-sm) var(--space-md);
    background: none; border: none; color: var(--text-primary); font-size: var(--font-sm); cursor: pointer;
  }
  .tag-suggestions button:hover { background: var(--bg-surface); }
  .actions { display: flex; gap: var(--space-md); flex-wrap: wrap; }
  .action-btn {
    flex: 1; min-width: 5rem; display: inline-flex; align-items: center; justify-content: center; gap: var(--space-xs);
    padding: var(--space-md) var(--space-xl); border-radius: var(--radius-md); font-size: var(--font-base);
    font-weight: 500; cursor: pointer; border: 1px solid var(--border-primary);
    background: var(--bg-primary); color: var(--text-primary);
  }
  .success-ghost { color: var(--color-success); border-color: var(--color-success); }
  .success-ghost:hover { background: var(--color-success); color: #fff; }
  .danger-solid { background: var(--color-danger); color: #fff; border-color: var(--color-danger); font-weight: 600; }
  .danger-solid:hover { background: var(--color-danger-hover); }
</style>
