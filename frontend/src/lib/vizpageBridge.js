// YourQL — parent-side postMessage protocol for Viz Page frames.
//
// The assembled document (built by the Go engine) contains a frame-side bridge
// that listens for a single message shape:
//
//   { nonce: <string>, type: "yourql:data", payload: <YourQLVizPage payload> }
//
// The parent delivers the payload after the iframe loads. Every incoming
// message from the frame is validated against the iframe's contentWindow and
// the per-render nonce before it is trusted. The frame runs with
// sandbox="allow-scripts" (opaque origin) and never has same-origin access.

// toCloneable returns a structured-cloneable copy of value. Svelte 5 $state
// proxies (and other exotic objects) throw DataCloneError on postMessage, so
// we fall back to a JSON round-trip of the plain data. Returns the original on
// complete failure so the caller still gets a usable (if lesser) value.
function toCloneable(value) {
  if (value == null || typeof value !== "object") return value;
  try {
    return structuredClone(value);
  } catch {
    try {
      return JSON.parse(JSON.stringify(value));
    } catch {
      return value;
    }
  }
}

export function sendVizPageData(iframe, nonce, payload) {
  if (!iframe || !iframe.contentWindow) return;
  try {
    iframe.contentWindow.postMessage(
      { nonce, type: "yourql:data", payload: toCloneable(payload) },
      "*", // opaque origin: cannot target a specific origin
    );
  } catch (e) {
    console.error("vizpage: failed to post data", e);
  }
}

// sendVizPageFilters pushes updated report-filter values to the frame WITHOUT
// re-running SQL. The page re-filters the already-fetched rows client-side.
export function sendVizPageFilters(iframe, nonce, filters) {
  if (!iframe || !iframe.contentWindow) return;
  try {
    iframe.contentWindow.postMessage(
      { nonce, type: "yourql:filters", filters: toCloneable(filters) },
      "*",
    );
  } catch (e) {
    console.error("vizpage: failed to post filters", e);
  }
}

export function isValidVizPageMessage(event, iframe, nonce) {
  if (!iframe || !iframe.contentWindow) return false;
  if (event.source !== iframe.contentWindow) return false;
  const m = event.data;
  if (!m || typeof m !== "object") return false;
  if (m.nonce !== nonce) return false;
  return true;
}

// requestVizPagePNG asks the frame's bridge to rasterize its largest canvas (or
// serialize its <svg>) and returns a PNG data URL. It resolves with the data
// URL or rejects if the frame cannot produce one. This is best-effort: charts
// that render to canvas work; others fall back to the engine-rendered Details view.
export function requestVizPagePNG(iframe, nonce, timeoutMs = 5000) {
  return new Promise((resolve, reject) => {
    if (!iframe || !iframe.contentWindow) {
      reject(new Error("no frame"));
      return;
    }
    const id = Math.random().toString(36).slice(2);
    const timer = setTimeout(() => {
      window.removeEventListener("message", handler);
      reject(new Error("png capture timed out"));
    }, timeoutMs);
    function handler(event) {
      if (!isValidVizPageMessage(event, iframe, nonce)) return;
      const m = event.data;
      if (m.type === "yourql:png-response" && m.id === id) {
        clearTimeout(timer);
        window.removeEventListener("message", handler);
        if (m.error) reject(new Error(m.error));
        else resolve(m.dataUrl);
      }
    }
    window.addEventListener("message", handler);
    iframe.contentWindow.postMessage({ nonce, type: "yourql:png-request", id }, "*");
  });
}

// buildSrcdoc returns the document unchanged; it exists so callers have a
// single place to reason about how the document reaches the frame. The engine
// already produced a complete, self-contained HTML string.
export function buildSrcdoc(document) {
  return document || "<!DOCTYPE html><html><body></body></html>";
}
