<script>
  import { AlertTriangle } from 'lucide-svelte'
  import VizPageSandbox from './VizPageSandbox.svelte'

  let {
    page = null,
    result = null,
    loading = false,
    onFrame = null,
  } = $props()

  let frameError = $state('')

  const manifest = $derived.by(() => {
    try {
      return JSON.parse(page?.manifest_json || '{}')
    } catch {
      return {}
    }
  })
  const height = $derived(manifest?.render?.height || 400)
</script>

<div class="viz-chart">
  {#if frameError}
    <div class="viz-chart-error">
      <AlertTriangle size={14} /> {frameError}
    </div>
  {/if}

  {#if result?.document}
    {#key result.nonce}
      <VizPageSandbox
        document={result.document}
        payload={result.payload}
        nonce={result.nonce}
        {height}
        title={page?.name || 'Dashboard'}
        onError={(m) => (frameError = m)}
        onReady={(el) => { frameError = ''; onFrame?.(el) }}
      />
    {/key}
  {:else if loading}
    <div class="viz-chart-placeholder">Running dashboard…</div>
  {:else}
    <div class="viz-chart-placeholder">
      No chart yet. {page?.last_run_error ? page.last_run_error : 'Refresh to render.'}
    </div>
  {/if}
</div>

<style>
  .viz-chart { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .viz-chart-error {
    display: flex; align-items: center; gap: 6px;
    padding: 6px 12px; font-size: 0.82rem; color: #b00020;
    background: rgba(176, 0, 32, 0.08);
  }
  .viz-chart-placeholder {
    flex: 1; display: flex; align-items: center; justify-content: center;
    color: var(--text-tertiary); padding: 32px; text-align: center;
  }
</style>
