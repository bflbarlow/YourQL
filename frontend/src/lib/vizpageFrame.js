// Anchor-free dashboard frame.
//
// VizPageSandbox used to be a Svelte component mounted with mount(). Inside
// the MAS (sandboxed WKWebView) build, Svelte's mount hands the root component
// an anchor node that arrives undefined, and every mounted component starts by
// inserting its template through that anchor (`anchor.before(root)`), throwing
// "TypeError: undefined is not an object (evaluating 'e.before(t)')" — which
// WebKit reports to the host only as the opaque "Script error.". This module
// builds the same sandboxed frame with plain DOM APIs, so no Svelte block or
// mount machinery is on the dashboard render path at all.
import { sendVizPageData, isValidVizPageMessage } from './vizpageBridge.js'

/**
 * Create a sandboxed iframe hosting an assembled dashboard document.
 *
 * @param {{
 *   document: string,
 *   payload: unknown,
 *   nonce: string,
 *   height: number,
 *   title: string,
 *   onError?: (message: string) => void,
 *   onReady?: (iframe: HTMLIFrameElement) => void,
 * }} options
 * @returns {{ el: HTMLDivElement, destroy: () => void }}
 */
export function createVizPageFrame({
  document: doc,
  payload,
  nonce,
  height,
  title,
  onError = null,
  onReady = null,
}) {
  const host = window.document.createElement('div')
  host.className = 'viz-frame-host'

  const blobUrl = URL.createObjectURL(new Blob([doc], { type: 'text/html' }))

  const iframe = window.document.createElement('iframe')
  // Dashboards render inside sandbox="allow-scripts" (opaque origin): loading
  // the SAME document via srcdoc failed in the signed/release build, with every
  // in-frame error surfacing to the host only as the opaque "Script error."
  // (no message/stack). A blob: URL resolves the render failure while keeping
  // the frame sandboxed and cross-origin, so the authored page cannot reach the
  // Wails runtime. Do NOT add allow-same-origin.
  iframe.setAttribute('sandbox', 'allow-scripts')
  iframe.title = title
  iframe.src = blobUrl
  iframe.style.cssText =
    'width:100%;flex:1;min-height:' + height + 'px;border:0;background:transparent;display:block;'
  host.appendChild(iframe)

  function handleMessage(event) {
    if (event.source !== iframe.contentWindow) return
    if (!isValidVizPageMessage(event, iframe, nonce)) return
    const m = event.data
    if (m.type === 'yourql:iframe:error') {
      // Raw frame error. Log to the console and surface to the error strip.
      console.info('[vizpage:frame]', String(m.message).slice(0, 400))
      onError?.(String(m.message))
    } else {
      console.info('[vizpage:frame] msg:', m.type)
    }
  }

  function handleLoad() {
    console.info('[vizpage:frame] load: posting payload nonce=' + JSON.stringify(nonce))
    if (iframe && payload) {
      // payload comes from a $state proxy in an ancestor, which is NOT
      // structured-cloneable and makes postMessage throw DataCloneError. The
      // caller is responsible for passing a plain-object snapshot.
      try {
        sendVizPageData(iframe, nonce, payload)
      } catch (e) {
        console.error('[vizpage:frame] payload postMessage failed', e)
      }
    }
    onReady?.(iframe)
  }

  window.addEventListener('message', handleMessage)
  iframe.addEventListener('load', handleLoad)

  return {
    el: host,
    destroy() {
      window.removeEventListener('message', handleMessage)
      iframe.removeEventListener('load', handleLoad)
      iframe.remove()
      URL.revokeObjectURL(blobUrl)
    },
  }
}
