<script>
  import { onMount } from 'svelte'
  import { sendVizPageData, isValidVizPageMessage, buildSrcdoc } from '../../lib/vizpageBridge.js'

  let {
    document: doc = '',
    payload = null,
    nonce = '',
    height = 400,
    title = 'Dashboard',
    onError = null,
    onReady = null,
  } = $props()

  let iframe = $state(null)
  let loaded = $state(false)

  function handleMessage(event) {
    if (!isValidVizPageMessage(event, iframe, nonce)) return
    const m = event.data
    if (m.type === 'yourql:iframe:error') {
      onError?.(m.message)
    }
  }

  function handleLoad() {
    loaded = true
    if (iframe && payload) {
      // payload arrives from a $state variable in an ancestor, so it is a
      // Svelte 5 reactive proxy — which is NOT structured-cloneable and makes
      // postMessage throw DataCloneError. Snapshot it to a plain object first.
      sendVizPageData(iframe, nonce, $state.snapshot(payload))
    }
    onReady?.(iframe)
  }

  onMount(() => {
    window.addEventListener('message', handleMessage)
    return () => window.removeEventListener('message', handleMessage)
  })
</script>

<iframe
  bind:this={iframe}
  sandbox="allow-scripts"
  srcdoc={buildSrcdoc(doc)}
  {title}
  onload={handleLoad}
  style="width:100%;flex:1;min-height:{height}px;border:0;background:transparent;display:block;"
></iframe>
