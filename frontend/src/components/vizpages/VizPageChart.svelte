<script>
  // ANCHOR-FREE implementation (WebKit crash hardening).
  //
  // Earlier versions used Svelte block machinery ({#if}/{#key}) and even Svelte
  // mount() here. In the MAS (sandboxed WKWebView) build, Svelte's block
  // anchors and mount()'s root anchor both arrived undefined, crashing with
  // "TypeError: undefined is not an object (evaluating 'e.before(t)')" — an
  // error WebKit reports to the host only as the opaque "Script error.".
  // This version contains NO {#if}/{#key} blocks and NO mount(): the template
  // is a single static <div> and all content (error strip, dashboard frame,
  // placeholder) is built with plain DOM APIs in $effect. There is no code
  // path here that can reach `.before(...)` through a Svelte anchor.
  import { createVizPageFrame } from '../../lib/vizpageFrame.js'

  let {
    page = null,
    result = null,
    loading = false,
    onFrame = null,
  } = $props()

  let frameError = $state('')
  let container = $state(null)
  let frame = null
  // Accumulated frame errors. The strip shows the last few joined with newlines.
  let frameMsgs = []
  function pushFrameMsg(m) {
    frameMsgs.push(String(m))
    if (frameMsgs.length > 30) frameMsgs = frameMsgs.slice(-30)
    frameError = frameMsgs.join('\n')
  }
  function clearFrameMsgs() {
    frameMsgs = []
    frameError = ''
  }

  const manifest = $derived.by(() => {
    try {
      return JSON.parse(page?.manifest_json || '{}')
    } catch {
      return {}
    }
  })
  const height = $derived(manifest?.render?.height || 400)

  const ALERT_SVG =
    '<svg xmlns="http://www.w3.org/2000/svg" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"></path><path d="M12 9v4"></path><path d="M12 17h.01"></path></svg>'

  // Frame-error strip: plain DOM, updated independently of the sandbox.
  $effect(() => {
    if (!container) return
    let el = container.querySelector(':scope > .viz-chart-error')
    if (frameError) {
      if (!el) {
        el = document.createElement('div')
        el.className = 'viz-chart-error'
        const icon = document.createElement('span')
        icon.style.display = 'inline-flex'
        icon.innerHTML = ALERT_SVG
        el.appendChild(icon)
        const text = document.createElement('span')
        el.appendChild(text)
        container.prepend(el)
      }
      el.lastChild.textContent = frameError
    } else if (el) {
      el.remove()
    }
  })

  // Sandbox / placeholder: rebuilt whenever the result changes.
  $effect(() => {
    if (!container) return
    const r = result
    const h = height
    const isLoading = loading
    const lastError = page?.last_run_error

    if (frame) {
      frame.destroy()
      frame = null
    }
    container.textContent = ''

    if (r?.document) {
      // New frame: start its message log fresh.
      clearFrameMsgs()
      frame = createVizPageFrame({
        document: r.document,
        // payload arrives from a $state variable in an ancestor, so it is a
        // Svelte 5 reactive proxy — which is NOT structured-cloneable and makes
        // postMessage throw DataCloneError. Snapshot it to a plain object.
        payload: $state.snapshot(r.payload ?? {}),
        nonce: r.nonce,
        height: h,
        title: page?.name || 'Dashboard',
        onError: (m) => pushFrameMsg(m),
        onReady: (el) => onFrame?.(el),
      })
      container.appendChild(frame.el)
    } else {
      const ph = document.createElement('div')
      ph.className = 'viz-chart-placeholder'
      ph.textContent = isLoading
        ? 'Running dashboard…'
        : lastError
          ? `No chart yet. ${lastError}`
          : 'No chart yet. Refresh to render.'
      container.appendChild(ph)
    }

    return () => {
      if (frame) {
        frame.destroy()
        frame = null
      }
    }
  })
</script>

<div class="viz-chart" bind:this={container}></div>

<style>
  .viz-chart { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .viz-chart :global(.viz-frame-host) { display: flex; flex-direction: column; flex: 1; min-height: 0; }
  .viz-chart :global(.viz-chart-error) {
    display: flex; align-items: center; gap: 6px;
    padding: 6px 12px; font-size: 0.82rem; color: #b00020;
    background: rgba(176, 0, 32, 0.08);
  }
  .viz-chart :global(.viz-chart-placeholder) {
    flex: 1; display: flex; align-items: center; justify-content: center;
    color: var(--text-tertiary); padding: 32px; text-align: center;
  }
</style>
