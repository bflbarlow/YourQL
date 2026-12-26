# SCRIPT_ERROR_INVESTIGATION

**Status:** CLOSED ✅ — root cause found (§20), fixed, verified on the installed build, and the
diagnostic instrumentation stripped for release (§21). No open items remain. Wails
injects a document-end `WKUserScript` (`window.wails.flags.disableDefaultContextMenu = true;`)
into every frame; in a dashboard iframe `window.wails` does not exist, so the user script throws
and WebKit masks it as `Script error.` (even same-origin/unsandboxed). Fixed in `buildBridge`
with a non-capable `window.wails` stub and verified on the installed build.
**Owner:** viz-page / dashboard rendering subsystem.
**Closed:** 2026-12-26 (release `107.1798302682`).

> **RESOLVED (§20).** All §16–§18 diagnostic instrumentation has been stripped for release (§21).
> **Read §20 first.** The sandbox was not the cause of the masking: the unsandboxed standalone
> probe (§19.6) reported the same masked error, which pointed at a script outside the document —
> Wails' `forMainFrameOnly:false` document-end user script. §19 remains as the record of the
> exhausted in-frame theory and the two probing moves.
**Related:** `documentation/issues/`, `pkg/vizpages/assemble.go`, `frontend/src/lib/vizpageFrame.js`, `frontend/src/components/vizpages/VizPageChart.svelte`.

---

## 1. Summary (TL;DR)

Dashboard pages render inside a **sandboxed `WKWebView` iframe** (`sandbox="allow-scripts"`,
opaque origin, blob-relative assembly). One dashboard — page 15, "PrismPop Labs — Customer
Profile" — throws at runtime and surfaces to the host **only as the opaque string
`Script error.`** with `file:""`, `line:0`, `col:0`, no stack.

Everything else works: the document parses, all scripts run, the data bridge delivers
(`ready`/`apply`), charts render, the host receives the payload. The failure is a single
uncaught exception in one async callback whose **entry point we have not yet wrapped.**

Because WebKit **refuses to hand the detail of an uncaught error to a sandboxed frame**, we
cannot read `message`/`stack` from the `error` event. The only way to recover the detail is to
**catch the throw at its call site** — a caught exception is never masked. The investigation
therefore proceeds by *wrapping every async entry point JavaScript can offer*, so that the
eventual throw lands in a `try/catch` that reports the real message, stack, and originating
statement.

The current instrumented build (`107.1798269795`) wraps or identifies **every entry point we
know of**, including the four that accounted for all previous escapes:

* inline `on*` **attribute** handlers (`onerror="…"`),
* element `on*` **property** handlers (`img.onerror = …`),
* dynamically injected `<script>` elements,
* `eval` / `new Function`.

The next run must either produce a `caught` beacon naming the exact expression, or — if it is
still masked — prove the throw originates from a context not on the list in §7, which then
becomes the next thing to instrument.

---

## 2. Symptom (exact observed output)

Build `107.1798268976` trace, pruned:

```
DIAG {"kind":"script-start","name":"bridge"}
DIAG {"kind":"script-start","name":"lib:chart.js"}
DIAG {"kind":"script-start","name":"page:1"}
DIAG {"kind":"script-start","name":"doc-end"}
DIAG {"kind":"event","name":"DOMContentLoaded"}
DIAG {"kind":"win-error","script":"doc-end","message":"Script error.","file":"","line":0,"col":0,"stack":""}
Script error.
DIAG {"kind":"event","name":"load"}
DIAG {"kind":"ready","queries":1,"rows":1000}
DIAG {"kind":"apply","via":"postMessage","queries":1,"rows":1000}
```

Facts derived from this ordering:

1. **The throw happens between `DOMContentLoaded` and `load`.**
   The `win-error` beacon sits *after* `DOMContentLoaded` and *before* `load`. So it is **not**
   a parse-time top-level statement (those would fire before `DOMContentLoaded`) and **not** a
   `load` handler (those fire during the `load` event, after our `load` beacon which is
   registered first).
2. **No `caught` beacon.** The throw passed through **none** of the wrapped entry points
   (timers, rAF, idle, microtask, `addEventListener` listeners, observers, `on*` properties).
3. **The message is masked** (`"Script error."`, empty file/line/stack). WebKit hides the
   detail.
4. **Nothing is actually broken by it.** The bridge still goes `ready` → `apply`; charts render.
   This is a *noisy* uncaught error, not necessarily a functional failure on this page. It must
   still be eliminated because (a) it pollutes the error strip and (b) in other pages the same
   code path may be fatal.

## 2.1 Latest capture (build `107.1798269795`, payload `queries:3 rows:53`)

```
DIAG {"kind":"script-start","name":"bridge"}
DIAG {"kind":"script-start","name":"lib:chart.js"}
DIAG {"kind":"script-start","name":"page:1"}
DIAG {"kind":"script-start","name":"doc-end"}
DIAG {"kind":"event","name":"DOMContentLoaded"}
DIAG {"kind":"win-error","script":"doc-end","message":"Script error.","file":"","line":0,"col":0,"stack":""}
Script error.
DIAG {"kind":"event","name":"load"}
DIAG {"kind":"ready","queries":3,"rows":53}
DIAG {"kind":"apply","via":"postMessage","queries":3,"rows":53}
TypeError: undefined is not an object
```

Same failure as §2 (still `DCL → win-error → load`), plus one new and decisive line:

> `TypeError: undefined is not an object`

### What each line actually is

| Line | Source | Notes |
|---|---|---|
| `DIAG {…"win-error"…"Script error."}` | bootstrap `error` listener | the **masked** JS event payload |
| `Script error.` | **bridge** `reportError` — a *second* listener on the same `error` event | redundant; the bridge reports too |
| `TypeError: undefined is not an object` | **the console** (no `DIAG ` prefix, no JSON) | **not one of our beacons** |

The trailing line has no `DIAG ` prefix, so it did **not** travel through `__yqlDiag`. It is the **WebKit console’s own, un-masked** rendering of the same throw. **This is the crucial new fact:**

* WebKit **masks the `error` *event* payload** (`"Script error."`, empty file/line/stack) **but its console/inspector still prints the real error type** (`TypeError`).
* The console is therefore a **less-masked channel**, and the Web Inspector attaches a **clickable source location** to it — even for a sandboxed frame (§15.1).
* It confirms the throw is a **`TypeError`** (property access on `undefined`/`null`) — consistent with a handler dereferencing an element/context that is `undefined`.

Section **§15** is the triangulation plan this capture demands.

Facts derived from the offline document dump (`/tmp/vp_doc_current.html`):

* The error is **not** from a `type="module"` script — module count is **0**.
* The document contains: 1 bridge script, 1 `chart.js` library script, 4 plain page
  `<script>` blocks, and exactly **one** `new Image(` and **one** `.onerror` — inside the
  bridge's PNG-capture path (see §5.6), which is **not** invoked automatically.

---

## 3. Why this is hard: WebKit's error masking

When a document runs in a **sandboxed iframe without `allow-same-origin`**, it gets an
**opaque origin**. WebKit then treats uncaught exceptions as cross-origin information and
**sanitizes** them before they reach any `error` handler:

```js
// Both of these receive only the opaque form:
window.addEventListener('error', e => e.message);   // "Script error."
window.onerror = (m, f, l, c, err) => ...;          // m="Script error.", f="", l=0, c=0, err=null
```

The masking is applied to the **`error` event payload**, not to the throw itself. Key
consequences that drive the whole strategy:

| Situation | Detail available to the frame? |
|---|---|
| Uncaught throw, sandboxed opaque frame | ❌ masked → `"Script error."` |
| Throw inside `try/catch` (we catch it) | ✅ full `message` + `stack` |
| `unhandledrejection` (promise rejection) | ✅ **not** masked |
| Resource-load failure (`img`/`link`/`script` src) | n/a — dispatches an `error` event with no message; not a script error |

Therefore the method is: **wrap the entry point** so the throw becomes *caught*, then
`rethrow` (or swallow) after reporting. A caught throw is never masked.

> **Hard constraint (do not violate):** we must **not** add `allow-same-origin` to the iframe
> sandbox. Doing so would unmask errors trivially, but it also hands the authored page the
> host's origin and the Wails runtime — a security regression the product has explicitly
> rejected. Masking is the price of isolation; call-site catching is the remedy.

---

## 4. Architecture: how a dashboard document is built and delivered

```
Go backend                         Frontend (Svelte + plain DOM)            Frame (opaque origin)
─────────────                      ────────────────────────────            ─────────────────────
vizpages.Assemble(bundle,payload,  VizPageChart.svelte builds a           assembled doc runs at
  assets, opts)                      <iframe sandbox="allow-scripts">        blob:myapp://…
        │                               │  src = blob URL of the doc           │
        │  buildDiagBootstrap(nonce)     │                                     │  bridge + page
        │  scriptStartBeacon(...)        │  postMessage(payload) ─────────────▶│  scripts execute
        │  buildBridge(nonce, …)         │                                     │
        ▼                               │  ◀───── yourql:iframe:error ────────│  reports beacons
   single self-contained HTML           │   vizpageFrame.js validates nonce   │  & masked errors
   (all libs inlined)                   │   VizPageChart pushes to strip      │
```

* **Assembly** — `pkg/vizpages/assemble.go`. Inlines CSS and JS libraries, injects the bridge
  and the diagnostic bootstrap into `<head>` as early as possible, injects per-script
  start-beacons, and appends a `doc-end` beacon before `</body>`.
* **Delivery** — the host creates a `Blob` from the assembled HTML and points the iframe at the
  resulting `blob:` URL. Because the frame is `sandbox="allow-scripts"`, its origin is opaque
  and WebKit shows the blob URL as `blob:myapp://wails.localhost/<uuid>`.
* **Data** — the host `postMessage`s `{queries, rows}`; the bridge validates the per-render
  `nonce`, applies the payload, and resolves `window.YourQLVizPage.ready`.
* **Reporting** — the instrumentation posts every beacon on the existing
  `yourql:iframe:error` channel (`parent.postMessage({nonce, type, message})`). The host's
  `vizpageFrame.js` validates the nonce and calls `onError`, which appends to a plain-DOM
  error strip (`VizPageChart.svelte`).

### 4.1 Why the dashboard path is "anchor-free"

An earlier generation rendered the dashboard with Svelte blocks (`{#if}`, `{#key}`, `{#each}`).
In the MAS/WKWebView build that crashed the host at `e.before(t)`. The fix was to build the
frame subtree with **plain DOM APIs** only (`vizpageFrame.js`), with no Svelte blocks anywhere
on the render path. This is unrelated to the `Script error.` but explains why the rendering
code looks unusual — **do not reintroduce Svelte blocks on this path.**

---

## 5. The diagnostic instrumentation

All of it lives in **`buildDiagBootstrap(nonce)`** in `pkg/vizpages/assemble.go` plus
`scriptStartBeacon` / `injectScriptBeacons`. It is injected as the **first script** in the
document, so it precedes every library and page script.

### 5.1 `window.__yqlDiag(o)` — the beacon reporter

```js
function diag(o) {
  o.kind = o.kind || "diag";
  parent.postMessage({ nonce: NONCE, type: "yourql:iframe:error",
                       message: "DIAG " + JSON.stringify(o) }, "*");
}
window.__yqlDiag = diag;
window.__yqlLastStart = "(none)";
```

Every beacon is a JSON object prefixed with `DIAG `. It travels the **same** channel as the
bridge's error reports, so it needs no new host plumbing — the existing nonce-validated handler
in `vizpageFrame.js` forwards it to the strip.

### 5.2 Script-start beacons — attributing a failure to a script

`scriptStartBeacon(name)` returns a tiny script that runs **as its own `<script>` element**:

```html
<script data-yourql-diag="1">try{
  window.__yqlDiag({kind:"script-start",name:"page:1"});
  window.__yqlLastStart="page:1";
}catch(e){}</script>
```

Because each beacon is a separate script element, **a throw in the preceding script cannot skip
the next beacon.** `window.__yqlLastStart` records the most recently *started* script, and the
window `error` handler stamps every `win-error` with `script: window.__yqlLastStart`.

`injectScriptBeacons(html)` walks the bundle HTML and inserts a beacon **before every executable
inline `<script>`**, naming them `page:1`, `page:2`, … in document order. It **skips** tags
whose `type` contains `application/` (data blocks, e.g. `application/json`) or `module`.

Beacon names in use: `bridge`, `lib:<id>` (one per JS library), `page:N`, `doc-end`.

### 5.3 Error + rejection listeners

```js
window.addEventListener("error", function (e) { … }, true);        // capture phase
window.addEventListener("unhandledrejection", function (e) { … });
```

* The `error` listener reports `kind:"win-error"` with `message`, `file`, `line`, `col`,
  `stack`, and the last script-start. **For an uncaught sandboxed throw, `message` is
  `"Script error."` and the rest are empty** — this is exactly the masked case.
* It **skips resource-load errors**: an `error` event with no `message`, no `error` object, and
  an element `target` is an image/link/script load failure, not a script error. Without this
  filter the strip filled with false `win-error "(no message)"` entries.
* The `unhandledrejection` listener reports `kind:"unhandled-rejection"`. This one is
  **never masked**, so promise-based failures are fully visible.

### 5.4 `wrapFn` and the async entry points it fronts

```js
function wrapFn(f, where) {
  return function () {
    try { return f.apply(this, arguments); }
    catch (e) {
      diag({ kind:"caught", where, message:String((e&&e.message)||e),
             stack: e && e.stack ? String(e.stack).slice(0,800) : "" });
      throw e;                       // preserve original behaviour
    }
  };
}
```

Wrapped entry points (each reports `kind:"caught"` with a distinguishing `where`):

| Entry point | `where` value |
|---|---|
| `setTimeout(fn, …)` | `setTimeout` |
| `setInterval(fn, …)` | `setInterval` |
| `requestAnimationFrame(fn)` | `requestAnimationFrame` |
| `queueMicrotask(fn)` | `queueMicrotask` |
| `requestIdleCallback(fn)` | `requestIdleCallback` |
| `EventTarget.prototype.addEventListener(t, fn)` | `listener:<type>` |
| `addEventListener(t, {handleEvent})` | `listener:<type>` (wrapped via `.handleEvent`) |
| `MutationObserver`/`ResizeObserver`/`IntersectionObserver`/`PerformanceObserver` ctor callbacks | `<ObserverName>` |
| `on*` property handlers (see §5.5) | `<prop>` or `<prop>(own)` |
| inline `on*` attribute handlers (see §5.6) | `inline-attr:<type>` |

Notes:

* `setTimeout("string")` (string form) is **not** wrapped — only function callbacks are. It is
  on the gap list (§7).
* `wrapFn` **rethrows** after reporting, so application behaviour is unchanged; a page that
  expects the throw to propagate still sees it.
* All wrapping is done with `try/catch` around the *application*, and the installation itself
  is also defensively `try/catch`-ed so a WebKit quirk cannot break document boot.

### 5.5 `on*` property handlers (the "own property" problem)

`el.onload = fn` does **not** pass through `EventTarget.prototype.addEventListener`, so it
needs its own patch. The accessors live on **interface prototypes** that shadow
`EventTarget.prototype` (`Window.prototype`, `Document.prototype`, `HTMLElement.prototype`,
`XMLHttpRequestEventTarget.prototype`, `WebSocket.prototype`, `MessagePort.prototype`,
`EventSource.prototype`, `FileReader.prototype`). The bootstrap walks up to 4 prototype hops
from each and replaces the setter with one that wraps the assigned function.

**Crucial WebKit detail discovered empirically:** `window` and `document` define their
`on*` handlers as **own accessor properties on the instance** (property interceptors), *not*
on `Window.prototype`/`Document.prototype`. Prototype patching alone therefore missed
`window.onload`. The fix patches the `window` and `document` **instances directly** as well,
reported as `where:"onload(own)"`.

Empirical probe (the harness) established the descriptor locations:

```
img.onerror          → own:false, HTMLElement.prototype:true   (prototype accessor)
window.onload        → own:true                                (instance accessor)
```

The `on*` list currently patched:
`onload, onerror, onmessage, onmessageerror, onresize, onreadystatechange, onanimationstart,
onanimationend, ontransitionend, onloadstart, onloadend, onabort, oncanplay, onplaying,
ontimeout`.

### 5.6 Inline `on*` **attribute** handlers

`<img src="…" onerror="…">` is compiled by the parser and is **not** a property assignment and
**not** an `addEventListener` registration, so nothing above sees it. At `DOMContentLoaded`
(and for dynamically added nodes, via a `MutationObserver`) the bootstrap:

1. scans all elements for attributes matching `/^on[a-z]+$/`;
2. **removes** the attribute (so the original, unwrappable handler no longer runs);
3. reports `kind:"inline-handler"` with `tag`, `attr`, and the code head;
4. re-attaches an equivalent **wrapped** listener:

```js
new Function("event", "with(this.ownerDocument){with(this){" + code + "}}")
  .call(el, ev);
```

(the `with` scopes approximate the inline-handler scope: `document`, then the element).
A throw is reported as `kind:"caught", where:"inline-attr:<type>"` with message + stack.

> **Caveat:** the rewrite happens at `DOMContentLoaded`. An inline handler whose event fires
> *before* `DOMContentLoaded` (a very fast image error during parse) would run unwrapped and
> potentially masked. The observed failure is post-`DOMContentLoaded`, so this is acceptable
> for now; see §7.

### 5.7 Dynamically injected scripts, `eval`, `new Function`

These execute outside every wrap point, so they are **reported (not caught)**:

```js
// appendChild / insertBefore / replaceChild, when the node is a <script>:
diag({ kind:"dynamic-script", src, head: textContent.slice(0,240),
       stack: (new Error()).stack.slice(0,400) });

// window.eval:
diag({ kind:"eval", head: src.slice(0,240), stack: (new Error()).stack.slice(0,400) });
```

The `head` is the first ~240 chars of the code and the `stack` shows **who injected it** —
enough to identify the culprit even though the throw itself remains masked. Wrapping the *body*
of these was deliberately avoided: rewriting a dynamically injected script or an `eval` string
in `try{…}` changes `var`/`let`/`const` scoping and can break the very code we are diagnosing.

### 5.8 Bridge + host side

* `buildBridge(nonce, inline, assetsJSON)` reports `kind:"apply"` (`{via, queries, rows}`) and
  `kind:"ready"` (`{queries, rows}`) so the data path is independently visible.
* `frontend/src/lib/vizpageFrame.js` — sets `sandbox="allow-scripts"`, owns the blob URL,
  validates the nonce on every `message`, and calls `onError`. It logs
  `console.info('[vizpage:frame]', …)` per message (dev aids only).
* `frontend/src/components/vizpages/VizPageChart.svelte` — the error **strip** is plain DOM.
  `pushFrameMsg` accumulates the last **30** messages into `frameError`; `clearFrameMsgs` runs
  **at frame creation** (not on `ready`) so pre-`load` beacons are not discarded.

---

## 6. How to read the strip (beacon contract)

| `kind` | Meaning | Fields that matter |
|---|---|---|
| `script-start` | A script began executing. | `name` |
| `event` | A lifecycle event fired. | `name` = `DOMContentLoaded`/`load` |
| `win-error` | An uncaught error event. **If masked, it is opaque.** | `script`, `message`, `file`, `line`, `col`, `stack` |
| `unhandled-rejection` | A rejected promise with no handler. Never masked. | `message`, `stack`, `script` |
| `caught` | ✅ **A throw was caught; this is the prize.** | `where`, `message`, `stack` |
| `inline-handler` | An inline `on*` attribute was found and rewritten. | `tag`, `attr`, `code` |
| `dynamic-script` | A `<script>` was appended at runtime. | `src`, `head`, `stack` |
| `eval` | `window.eval` was called. | `head`, `stack` |
| `ready` / `apply` | Bridge data lifecycle. | `queries`, `rows`, `via` |

**Interpretation guide:**

* A `caught` beacon with a `stack` naming a document line:col → **you have the root cause.**
  Go to that line in the assembled document (the line numbers are stable per build) and fix it.
* A `dynamic-script`/`eval` beacon immediately preceding a masked `win-error` → the throw is in
  that code; its `head` + `stack` identify it.
* No `caught` beacon at all, with a masked `win-error` → the throw is from a context in §7.

---

## 7. Coverage matrix and remaining gaps

| Entry point | Status |
|---|---|
| top-level page scripts | beacons only (a top-level throw fires *before* `DOMContentLoaded`) |
| `setTimeout`/`setInterval` (function form) | ✅ wrapped |
| `requestAnimationFrame` | ✅ wrapped |
| `queueMicrotask` | ✅ wrapped |
| `requestIdleCallback` | ✅ wrapped |
| `addEventListener` (fn and `{handleEvent}`) | ✅ wrapped |
| `Mutation/Resize/Intersection/PerformanceObserver` | ✅ wrapped |
| `on*` **properties** (window/document/Element/HTMLElement/XHR/WebSocket/MessagePort/EventSource/FileReader) | ✅ wrapped |
| inline `on*` **attributes** | ✅ rewritten (post-DCL) |
| dynamically injected `<script>` | ⚠️ **reported**, not caught |
| `eval` / `new Function` | ⚠️ **reported**, not caught |
| `document.write` of a script | ❌ not instrumented |
| `setTimeout`/`setInterval` **string** form | ❌ not instrumented |
| `import()` dynamic module | ❌ not instrumented (should be absent — module count 0) |
| `element.setAttribute('on*', …)` **after parse** | ❌ not instrumented — the `MutationObserver` watches `childList` only, not `attributes` |
| **`MediaQueryList.prototype.addListener`/`removeListener`** (deprecated API; NOT via `addEventListener`) | ❌ not instrumented — an `EventTarget` gap the prototype patch does not reach |
| `Worker` / `SharedWorker` (message handlers) | ❌ not instrumented |
| `BroadcastChannel.onmessage` | ❌ not instrumented |
| `CustomElement` lifecycle (`connectedCallback`, `attributeChangedCallback`) during upgrade | ❌ not instrumented |
| `document.fonts.ready` / FontFace API | ❌ not instrumented |
| `MessagePort` instance `onmessage` (own, like window) | ⚠️ prototype-patched; instance-own not verified |
| resource load handlers (`img`/`link` `onload`/`onerror`) | ✅ (prototype) + resource-error noise suppressed (but **not** attributed — see §15.3) |
| promise rejections | ✅ `unhandledrejection` (never masked) |
| `window.reportError` / `Error.prepareStackTrace` | ❌ not instrumented |
| `console.error` / `console.warn` | ❌ not instrumented |

The four rows that close out the **observed** failure window (`DOMContentLoaded → load` after a
clean parse) are the ✅ rows; the ⚠️ rows are the ones most likely to still hide the culprit,
because a report precedes the masked throw rather than catching it.

---

## 8. Evidence timeline (how the net was narrowed)

1. **Host crash `e.before(t)`** (earlier generation) — fixed by the anchor-free rewrite; not the
   same bug as `Script error.`.
2. **First instrumented build** showed `script-start` for every script + `doc-end`, but the
   masked `win-error` between `doc-end` and `ready`.
3. Confirmed masking is WebKit's, not ours: a deliberately thrown error in the harness shows as
   `"Script error."` to the frame's own `window.onerror`.
4. Established `handled rejection` is **not** masked → the culprit is a **plain callback**, not
   a promise.
5. Found `window.onload` is an **own** property of the window instance in WebKit; prototype
   patching had been a no-op for it. Patched instances directly (`onload(own)`) → the
   reproducer's `window.onload` throw became a `caught` beacon.
6. **Harness matrix** (see §9) proved four categories still escaped: inline attributes,
   element `on*` properties, dynamic `<script>`, `eval`. All four are now instrumented.
7. Resource-load failures were found polluting the strip as `win-error "(no message)"`; they are
   now filtered.
8. Current build `107.1798269795` ships all of the above.

---

## 9. Reproducing locally (the WebKit harness)

The MAS **sandbox itself cannot be reproduced outside an App-Sandboxed signed app** — an
App-Sandboxed CLI harness was attempted and died with `SIGTRAP`/exit 133. What *can* be
reproduced is the **masking**, because it is opaque-origin behaviour: any sandboxed iframe fed
a blob URL masks errors identically.

Harness infrastructure (reusable, under `/tmp`):

| Path | Purpose |
|---|---|
| `/tmp/wktest/scheme.swift` | `WKURLSchemeHandler` serving `myapp://wails.localhost/`; reproduces the non-http origin + blob URL |
| `/tmp/hostapp/` | built frontend `dist` + `vpdocs.html` (the assembled document) |
| `/tmp/gen.js` | builds `/tmp/hostapp/index.html` with a `window.go.main.App` stub (`GetVizPageDocument` returns the nonce) |
| `/tmp/real_payload.json` | a representative multi-query payload |

To exercise the instrumentation against a synthetic page, write a temporary Go test that
assembles a document with a page body containing the cases you want (inline attr, `img.onerror`,
dynamic script, `eval`, …), write it to `/tmp/hostapp/vpdocs.html`, run `node /tmp/gen.js`, then
run the Swift driver and print the strip. The harness reads the frame's strip through the same
`yourql:iframe:error` channel, so **what it prints is exactly what the app's strip shows.**

Reproducer used to validate the current build:

```html
<img id="a" src="data:image/gif;base64,AAAA" onerror="var z1; z1.attr();">
<img id="b" src="data:image/gif;base64,AAAA">
<script>
document.getElementById('b').onerror = function () { var z2; z2.prop(); };
setTimeout(function () {
  var s = document.createElement('script');
  s.textContent = 'var q; q.dyn();';
  document.body.appendChild(s);
}, 30);
setTimeout(function () { eval('var e1; e1.ev();'); }, 40);
</script>
```

Expected (and observed) result with the current build:

```
DIAG {"kind":"caught","where":"inline-attr:error","message":"undefined is not an object (evaluating 'z1.attr')","stack":"…:182:97"}
DIAG {"kind":"caught","where":"onerror","message":"undefined is not an object (evaluating 'z2.prop')","stack":"…:466:64"}
DIAG {"kind":"dynamic-script","src":"","head":"var q; q.dyn();","stack":"reportDynamic@…"}
DIAG {"kind":"eval","head":"var e1; e1.ev();","stack":"…"}
DIAG {"kind":"caught","where":"setTimeout","message":"undefined is not an object (evaluating 'e1.ev')","stack":"eval code@…"}
```

`z1`/`z2` are caught; `q` (dynamic script) is reported then masked; `e1` is reported and caught.

---

## 10. Decision tree for the next capture

```
Run build 107.1798269795 → open page 15 → paste strip.
│
├─ A `caught` beacon appears
│     → ROOT CAUSE FOUND. Note `where` + `stack` line:col. Open the assembled document at that
│       line (or the page's source at the equivalent position) and fix the expression.
│       Then re-verify with a fresh clean build (§11).
│
├─ A `dynamic-script` (or `eval`) beacon immediately precedes the masked `win-error`
│     → The throw is in that code. Read `head` (the code) and `stack` (the injector). Fix the
│       injector — usually a generated page that appends a `<script>` string or evals.
│
└─ Still only a masked `win-error`, no `caught`, no preceding report
      → The throw is from a context NOT in the ✅ rows of §7. Instrument, in order:
        1. `setTimeout`/`setInterval` STRING form (wrap by pre-parsing).
        2. `document.write` / `document.writeln`.
        3. Custom-element lifecycle: patch `HTMLElement` upgrade path or observe
           `customElements.define` and wrap `connectedCallback`/`attributeChangedCallback`.
        4. `document.fonts.ready` and `FontFace` load rejections.
        5. `Worker`/`SharedWorker`/`MessagePort` instance-own message handlers
           (verify own-vs-prototype like window in §5.5).
        6. `BroadcastChannel.onmessage`.
        7. `import()` (should not exist here; confirm module count stays 0).
```

---

## 11. Build & submission hygiene

* Diagnose with a **devtools** build:

  ```sh
  WITH_DEVTOOLS=1 bash scripts/build-mas.sh     # adds +devtools; fine for local testing
  ```

* The instrumentation is **product code while this is open**, but it is meant to be **stripped
  before submission**. The strip must not ship to App Store Connect.
* Do **not** submit a `WITH_DEVTOOLS=1` build to App Store Connect.
* The script auto-stamps a unique `CFBundleVersion`; verify the built binary actually carries
  the new frontend by checking the bundle hash:

  ```sh
  /usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' build/bin/YourQL.app/Contents/Info.plist
  strings build/bin/YourQL.app/Contents/MacOS/YourQL \
    | grep -o 'index-[A-Za-z0-9_-]*\.js' | sort -u
  ```

* Non-devtools submission builds use `BUILD_TAGS="minicore_disabled"` (see `scripts/build-mas.sh`).

Known bundle hashes:

| Hash | Meaning |
|---|---|
| `index-DBbahhHw.js` | main **clean** build (no instrumentation) |
| `index-CTppkiD3.js` | first instrumented builds |
| `index-BXNxBOSv.js` | current instrumented build (`107.1798269795`) |

---

## 12. Constraints (do not regress)

1. **No `allow-same-origin`** on the dashboard iframe sandbox. Masking is accepted; catch at the
   call site instead.
2. **No Svelte blocks** on the dashboard render path (see §4.1). Plain DOM only.
3. **Do not remove the instrumentation** until the root cause is fixed and verified; the user
   requirement is explicit: *"NEVER remove the CONSOLE LOG!"*
4. **Data-source read-only invariant:** never write/DDL to a configured data source.
5. `gofmt` is a pre-commit hook; `main.go` is intentionally not reformatted.

---

## 13. Key file map

| File | Role |
|---|---|
| `pkg/vizpages/assemble.go` | Document assembly; `buildDiagBootstrap`, `scriptStartBeacon`, `injectScriptBeacons`, `buildBridge`; source-map stripping; asset inlining |
| `frontend/src/lib/vizpageFrame.js` | Creates the sandboxed iframe, owns the blob URL, validates the nonce, forwards `yourql:iframe:error` to `onError` |
| `frontend/src/components/vizpages/VizPageChart.svelte` | Plain-DOM frame host + the 30-message error strip (`pushFrameMsg`, `clearFrameMsgs`) |
| `frontend/src/lib/vizpageBridge.js` | `toCloneable`, `sendVizPageData`, `sendVizPageFilters`, `isValidVizPageMessage`, `requestVizPagePNG` |
| `frontend/src/VizPageTab.svelte` | Dashboard tab (JSON export; uses Svelte blocks — not on the crash path) |
| `scripts/build-mas.sh` | MAS `.pkg` build; `+devtools` under `WITH_DEVTOOLS=1` |

---

## 14. Open questions

* Is the failing handler in **generated page code** (a bug in a page authored by the model) or
  in **shared runtime/bridge code**? A `dynamic-script`/`eval` report would point at generated
  code; a `caught` `inline-attr`/`onerror` beacon points at generated markup; a `caught` in
  bridge code would point at us.
* Why does this page (and not others) trip it? Candidates: an `onerror`-based image fallback,
  a lazily appended `<script>` (e.g. a chart plugin), or a `fonts.ready`/`img.decode()` chain.
* Should inline-attribute rewriting move **earlier than `DOMContentLoaded`** (to cover
  parse-time resource errors)? Only if a future capture shows a pre-DCL masked error.
* Is the error actually harmless (charts render, data applies), or does it indicate a page that
  is silently degrading? The `caught` detail will answer this once obtained.

---

## 15. Triangulation plan — the logging that will finally localize the throw

**Goal:** turn the masked `TypeError: undefined is not an object` in the `DOMContentLoaded →`
`load` window into a **`caught`** beacon with a source `line:col`, or — failing that — a beacon
that names the **event/handler/resource** whose dispatch immediately preceded the throw.

The plan is ordered by *cost*: do §15.1 first (it is free and, on its own, may end this). Only
implement §15.2–§15.4 if §15.1 cannot be used.

### 15.0 The single most important realization

The `TypeError: undefined is not an object` line in the last capture is **not ours** (no `DIAG `
prefix). It is the **console's** copy of the same throw, and the console is **less masked than
the `error` event**. Consequently:

* The **Web Inspector** already knows the real type **and the source location**; we have simply
  not been reading that channel. See §15.1.
* Any future capture should **separate the channels**: `DIAG …` = our in-frame beacons; a bare
  `TypeError …` / `Uncaught …` line = the console (un-masked, has a location).

### 15.1 Phase 0 — read the console/inspector (decisive, no code)

The devtools build makes the WKWebView inspectable, so the sandboxed frame can be inspected:

1. Build & install the devtools package: `WITH_DEVTOOLS=1 bash scripts/build-mas.sh`.
2. Launch the app, open the PrismPop dashboard (frame mounts).
3. Open **Safari → Develop → [your Mac] → [the app name] → [the WKWebView]**. If the frame
   appears as a separate inspectable target, pick that one.
4. In **Console**, click the `TypeError: undefined is not an object` entry.

Expected: the console **expands to show the source file and line**, and the **Sources** tab
highlights the throwing statement. In a sandboxed frame WebKit still resolves the console
location even when the JS `error` event is masked. **That location ends the investigation.**

If the console line is present but has **no** source link, WebKit has masked the location too;
fall through to §15.2.

> Screenshot the expanded console entry and the **Sources** highlight. Do not prune: the
> location *is* the answer.

### 15.2 Phase 1 — close the remaining entry points (in-frame instrumentation)

Add these to `buildDiagBootstrap` in `pkg/vizpages/assemble.go`. Each converts a would-be-masked
throw into a `caught` beacon. Ordered by likelihood for *this* page (a Chart.js dashboard whose
failure fires after `DOMContentLoaded`).

**15.2.1 Record the last wrapper entered, and stamp every `win-error` with it.**
This is the cheapest, most general win: even when a throw escapes our `try/catch` (because the
entry point is unwrapped), the error beacon will name the **last wrapped callback that ran**,
which is usually the dispatch that led to the throw.

```js
// in wrapFn, before calling f:
window.__yqlLastWrap = where;
// and in the win-error / unhandled-rejection diag objects, add:
wrap: window.__yqlLastWrap || "(none)",
```

**15.2.2 `MediaQueryList` (deprecated `addListener`).** `matchMedia()` returns an `EventTarget`,
but its **`addListener(cb)`** API does **not** go through `EventTarget.prototype.addEventListener`,
so the existing patch misses it. Chart.js consults
`matchMedia('(prefers-reduced-motion: reduce)')` around first render — i.e. **between
`DOMContentLoaded` and `load`**. This is the prime suspect.

```js
if (window.MediaQueryList) {
  var _mqlAdd = MediaQueryList.prototype.addListener;
  MediaQueryList.prototype.addListener = function (cb) {
    if (typeof cb === "function") cb = wrapFn(cb, "matchMedia:addListener");
    return _mqlAdd.call(this, cb);
  };
}
```

**15.2.3 Dynamic `setAttribute('on*', …)`.** The rewrite in §5.6 runs at `DOMContentLoaded` and
on added **nodes**, but a page that later does `el.setAttribute('onerror', 'code')` on an
existing element is invisible to both. Patch the attribute entry points:

```js
["setAttribute", "setAttributeNode", "setAttributeNodeNS"].forEach(function (fn) {
  var orig = Element.prototype[fn];
  Element.prototype[fn] = function () {
    var r = orig.apply(this, arguments);
    try {
      var name = (arguments[0] && arguments[0].name) || arguments[0];
      if (typeof name === "string" && /^on[a-z]+$/i.test(name)) wrapInlineHandlers(this);
    } catch (e) {}
    return r;
  };
});
```

> The `MutationObserver` cannot wildcard `on*` via `attributeFilter`. Prefer the `setAttribute`
> patch above; or watch **all** attributes and test `attributeName` starts with `on`.

**15.2.4 `window.reportError`.** Some runtimes/frameworks forward errors here; it otherwise
bypasses every wrapper.

```js
if (window.reportError) {
  var _re = window.reportError;
  window.reportError = function (e) {
    try { diag({ kind: "reportError", message: String((e && e.message) || e),
                 stack: e && e.stack ? String(e.stack).slice(0, 800) : "" }); } catch (_) {}
    return _re.apply(this, arguments);
  };
}
```

**15.2.5 String-form timers.** `setTimeout("code", ms)` is not wrapped (only function callbacks
are). Convert to a wrapped function:

```js
window.setTimeout = function (f) {
  if (typeof f === "string") {
    var code = f;
    try { diag({ kind: "string-timer", where: "setTimeout", head: code.slice(0, 240) }); } catch (_) {}
    var a = Array.prototype.slice.call(arguments);
    a[0] = wrapFn(function () { return (0, eval)(code); }, "setTimeout(string)");
    return _setTimeout.apply(window, a);
  }
  /* … existing function-form handling … */
};
```

**15.2.6 `document.write` / `writeln`.** A written `<script>` executes outside every wrapper.

```js
["write", "writeln"].forEach(function (fn) {
  var orig = document[fn];
  document[fn] = function (html) {
    try { diag({ kind: "document-write", head: String(html).slice(0, 240) }); } catch (_) {}
    return orig.apply(document, arguments);
  };
});
```

**15.2.7 Custom-element lifecycle.** An upgrade at `DOMContentLoaded` can throw from
`connectedCallback`/`attributeChangedCallback`; wrap them at `define` time.

```js
if (window.customElements) {
  var _define = CustomElementRegistry.prototype.define;
  CustomElementRegistry.prototype.define = function (name, ctor) {
    try {
      ["connectedCallback", "disconnectedCallback", "attributeChangedCallback", "adoptedCallback"]
        .forEach(function (m) {
          if (ctor && ctor.prototype && typeof ctor.prototype[m] === "function") {
            ctor.prototype[m] = wrapFn(ctor.prototype[m], "custom-element:" + name + "." + m);
          }
        });
    } catch (e) {}
    return _define.apply(this, arguments);
  };
}
```

**15.2.8 Fonts.** Attach a listener so a font-loading failure becomes a beacon instead of a
silent rejection.

```js
if (document.fonts && document.fonts.addEventListener) {
  document.fonts.addEventListener("loadingerror", function (e) {
    diag({ kind: "font-loading-error", family: (e && e.font && e.font.family) || "" });
  });
}
```

**15.2.9 Workers / channels.** `addEventListener` on these is already wrapped; only
**instance-own `onmessage`/`onerror`** may escape (verify own-vs-prototype as in §5.5). Patch the
constructors:

```js
["Worker", "SharedWorker"].forEach(function (name) {
  var C = window[name];
  if (typeof C !== "function") return;
  function Wrapped(url, opts) {
    var w = new C(url, opts);
    ["onmessage", "onerror", "onmessageerror"].forEach(function (p) {
      try {
        var d = Object.getOwnPropertyDescriptor(w, p);
        if (d && d.set) Object.defineProperty(w, p,
          { get: d.get,
            set: function (f) { d.set.call(w, typeof f === "function" ? wrapFn(f, name + ":" + p) : f); },
            configurable: true });
      } catch (e) {}
    });
    return w;
  }
  Wrapped.prototype = C.prototype;
  window[name] = Wrapped;
});
```

**15.2.10 `console.error` / `console.warn`.** Turns framework "log and continue" soft failures
into beacons with a stack. Low risk, sometimes catches the actual exception object.

```js
["error", "warn"].forEach(function (lvl) {
  var orig = console[lvl];
  console[lvl] = function () {
    try {
      var first = arguments[0];
      diag({ kind: "console-" + lvl,
             message: (first && (first.message || first.stack))
               ? String(first.message || first.stack).slice(0, 600)
               : String(first).slice(0, 400),
             stack: (new Error()).stack ? String((new Error()).stack).slice(0, 400) : "" });
    } catch (e) {}
    return orig.apply(console, arguments);
  };
});
```

### 15.3 Phase 2 — adjacency: name the dispatch that preceded the throw

When even §15.2 does not yield a `caught` beacon, stop enumerating entry points and instead
**record what happened immediately before the masked error**. The throwing context is in the
`DCL → load` window, i.e. very likely a **resource-load handler**, so:

**15.3.1 Emit resource-error beacons (do not suppress them).** Today resource errors are dropped
(§5.3). Instead emit a *distinct* beacon — then the masked error has an immediate predecessor
naming the element:

```js
window.addEventListener("error", function (e) {
  if (e && !e.message && !e.error && e.target && e.target !== window && e.target.nodeType === 1) {
    diag({ kind: "resource-error", tag: e.target.tagName,
           src: e.target.currentSrc || e.target.src || e.target.href || "" });
    return;                       // still not a script error
  }
  /* … existing win-error reporting … */
}, true);
```

**15.3.2 Event-dispatch breadcrumbs.** Register a capture listener for the small set of events
that fire in the `DCL → load` window and beacon the ones that dispatch with an element target:

```js
["error", "load", "abort", "readystatechange", "animationstart", "animationend",
 "transitionend", "loadstart", "loadend", "canplay", "playing", "stalled", "suspend"]
 .forEach(function (type) {
   try {
     window.addEventListener(type, function (e) {
       var t = e && e.target;
       if (!t || t === window || t === document) return;
       diag({ kind: "evt", type: type, tag: t.tagName || String(t),
              src: t.currentSrc || t.src || t.href || "" });
     }, true);
   } catch (_) {}
 });
```

**15.3.3 Resource-request breadcrumbs.** Patch the resource setters so we see *when* each
subresource is requested (the request precedes its load/error event, which precedes the throw):

```js
[["HTMLImageElement", "src"], ["HTMLLinkElement", "href"],
 ["HTMLScriptElement", "src"], ["HTMLIFrameElement", "src"]].forEach(function (pair) {
  var P = window[pair[0]] && window[pair[0]].prototype; if (!P) return;
  var d = Object.getOwnPropertyDescriptor(P, pair[1]); if (!d || !d.set) return;
  Object.defineProperty(P, pair[1], {
    get: d.get,
    set: function (v) {
      try { diag({ kind: "res-request", tag: pair[0], url: String(v).slice(0, 200) }); } catch (_) {}
      return d.set.call(this, v);
    },
    configurable: true,
  });
});
```

**How to read adjacency:** a `res-request <img src=…>` → `resource-error <img src=…>` →
`win-error "Script error."` chain means **that image's error handler** threw. If it was inline
and pre-`DCL`, §5.6 did not cover it; if it was set via a *string* attribute, §15.2.3 now will.

### 15.4 Phase 3 — separate the channels host-side

Right now a masked frame error appears **three times** in one strip (`win-error` DIAG + bridge
`Script error.` + console line), which is hard to read. Two changes make the next paste
unambiguous:

1. **Prefix every host-side report.** In `vizpageFrame.js`, tag forwarded items (`[frame] …`) and
   host-side catches (`[host] …`) so a bare `TypeError …` can be classified at a glance.
2. **De-duplicate the bridge report.** The bridge's `reportError` and the bootstrap's `win-error`
   report the same event; keep one (the bootstrap's, which carries `script`/`wrap`). This halves
   the strip noise for every masked error.

### 15.5 Decision matrix — what the next capture means

| Next capture contains… | Conclusion | Action |
|---|---|---|
| A `caught` beacon | **Found it.** | Fix the expression at the named `stack` `line:col`. |
| `matchMedia:addListener` / `string-timer` / `custom-element` / `font-loading-error` / `document-write` / `reportError` beacon adjacent to `win-error` | Found the entry point. | Implement that §15.2.x wrap permanently; re-run. |
| `res-request`→`resource-error`→`win-error` (no `caught`) | A resource handler threw, still unwrapped. | Inspect that element's handler; wire §15.2.3. |
| `win-error` with `wrap:"(none)"` and no `evt`/`res` predecessor | The throw is **not** from any wrapped/dispatched path — likely a microtask/generator or a native callback. | Add §15.2.9–15.2.10 + a `Promise`/`queueMicrotask` audit; reconsider §15.6. |
| `wrap:"<known>"` but no `caught` | A wrapped entry was **entered** but the throw escaped the wrap (e.g. thrown in a nested native callback we did not wrap). | Add `wrap` to *that* entry's nested callbacks. |
| Same masked line **before** `DOMContentLoaded` | A **parse-time** resource handler (pre-DCL rewrite). | Move inline-handler rewriting earlier (§15.6.2). |

### 15.6 Nuclear options (if §15.1–§15.4 all fail)

1. **Parallel clean render for bisection, in-app.** Render the *same* assembled document in a
   **non-sandboxed** `iframe` (or a top-level `<div>`) behind a dev flag. Errors there are
   **un-masked** and yield message + stack immediately. Diagnostic-only; **must not ship**
   (exposes the host origin). Gate behind `WITH_DEVTOOLS`. One run names the line.
2. **Rewrite inline handlers at parse time.** Pre-pass the page so `on*="…"` becomes
   `data-yql-on*` (no handler attached), then attach the wrapped listener from a
   `MutationObserver` started before `document.documentElement` — removing the pre-`DCL` blind
   spot in §5.6.
3. **`document.write` a wrapped harness around the page body.** Only if nothing else works:
   buffer the page's scripts, re-emit each as `try{ … }catch(e){diag;throw e}`, and accept the
   `var`/`let`/`const` scoping change — unsuitable for shipping, decisive for a one-off run.
4. **Native-side console capture.** On the Wails/Go side, bridge the WKWebView console to the
   app log (`WKScriptMessageHandler`, or the WebKit console via `isInspectable`). This surfaces
   the **un-masked console channel** (§15.0) without a debugger attached.

### 15.7 Minimal change set to ship for the next capture

If only one iteration is affordable, ship **§15.1 (no code) + §15.2.1 + §15.2.2 + §15.3.1**.
That yields, in a single run:

* the **last wrapper entered** (`wrap:`) on every masked error → narrows the subsystem,
* a **`caught`** beacon if it is the `matchMedia` path (prime suspect for Chart.js), and
* **resource adjacency** → names the element whose handler threw in every other case.

---

## 16. Second-order instrumentation — what to add when §15 still yields nothing

### 16.0 What the last two probes ruled out (keep this current)

Two assumptions have now been *empirically* checked in the WebKit harness, so stop re-testing
them:

1. **Beacon injection is correct.** `injectScriptBeacons` over `/tmp/vp15.html` (4 `<script>`
   blocks) produces exactly `page:1, page:2, page:3, page:4`. **Therefore the live page that
   emitted only `page:1` has exactly ONE `<script>` block** — it is *not* the archived
   `/tmp/vp15.html` (which has 4 scripts and 7 queries). **All reasoning from `/tmp/vp15.html`
   is against a stale revision.** The live page (3 queries / 53 rows) must be captured — §16.2.
2. **`window.addEventListener` IS wrapped.** `window.addEventListener ===
   EventTarget.prototype.addEventListener` is `true`, and a throw inside a `window.addEventListener`
   listener is caught as `caught where:"listener:custom-x"`. (The *`on*` properties* are the own
   ones — §5.5 — not `addEventListener`.)

And the structural consequence of the single-script page:

> If the live page follows the archived page's shape — one script whose work is an
> `(async () => { await P.ready; … })()` — then **nothing the page wrote runs between
> `DOMContentLoaded` and `load`** (`P.ready` resolves only after `load`). A throw in that window
> therefore cannot be the page's *visible* render; it is a **resource/browser callback**, **our
> own instrumentation**, or **code we cannot yet see**.

Three consequences drive §16: (a) we may be missing the live code → **dump it**; (b) a wrap we
believe in may have silently failed → **self-check**; (c) the throw may be from a call we did not
anticipate → **trace native calls and null returns**.

### 16.1 Coverage self-check — verify our own wraps actually installed (do FIRST)

Every capture so far *assumed* the wrapping installed. One silent failure (non-configurable
property, a constructor replacement that did not take, an accessor whose setter is read-only)
leaves a "covered" entry point as a live gap — and it looks *exactly* like this trace. Add a
`__yqlWrapped = true` marker inside every wrap, then emit:

```js
window.__yqlDiag({ kind: "coverage",
  addEventListener:   !!EventTarget.prototype.addEventListener.__yqlWrapped,
  setTimeout:         !!window.setTimeout.__yqlWrapped,
  setInterval:        !!window.setInterval.__yqlWrapped,
  rAF:                !!(window.requestAnimationFrame && window.requestAnimationFrame.__yqlWrapped),
  queueMicrotask:     !!(window.queueMicrotask && window.queueMicrotask.__yqlWrapped),
  requestIdle:        !!(window.requestIdleCallback && window.requestIdleCallback.__yqlWrapped),
  htmlOnError:        !!((Object.getOwnPropertyDescriptor(HTMLElement.prototype, "onerror") || {}).set || {}).__yqlWrapped,
  winOnLoad:          !!((Object.getOwnPropertyDescriptor(window, "onload") || {}).set || {}).__yqlWrapped,
  docOnReady:         !!((Object.getOwnPropertyDescriptor(document, "onreadystatechange") || {}).set || {}).__yqlWrapped,
  resizeObserver:     !!(window.ResizeObserver && window.ResizeObserver.__yqlWrapped),
  mutationObserver:   !!(window.MutationObserver && window.MutationObserver.__yqlWrapped),
  appendChild:        !!Node.prototype.appendChild.__yqlWrapped,
  eval:               !!(window.eval && window.eval.__yqlWrapped),
  addEventListenerOwn:    Object.prototype.hasOwnProperty.call(window, "addEventListener"),
  locationHref:          String(location.href).slice(0, 80),
  readyState:            document.readyState
});
```

**If any line reads `false`, that wrapper did not install — and that is very likely the gap.**

### 16.2 `dom-dump` — capture the live page (highest-value single addition)

We are debugging a document we have never seen. Have the frame post **its own scripts and inline
handlers** back to the host at `DOMContentLoaded`:

```js
window.__yqlDiag({ kind: "dom-dump",
  readyState: document.readyState,
  scriptCount: document.scripts.length,
  scripts: Array.prototype.map.call(document.scripts, function (s, i) {
    return { i: i, src: s.src || "", type: s.type || "", len: (s.textContent || "").length,
             head: (s.textContent || "").replace(/\s+/g, " ").slice(0, 100) };
  }),
  inlineHandlers: Array.prototype.map.call(document.querySelectorAll("*"), function (el) {
    var names = [];
    for (var i = 0; i < el.attributes.length; i++) {
      if (/^on/i.test(el.attributes[i].name)) names.push(el.attributes[i].name);
    }
    return names.length ? (el.tagName + "[" + names.join(",") + "]") : null;
  }).filter(Boolean),
  canvases: document.querySelectorAll("canvas").length,
  images: document.querySelectorAll("img").length,
  links: document.querySelectorAll("link").length,
  iframes: document.querySelectorAll("iframe").length
});
```

For the *full* body, post it in chunks (the frame may send as many `yourql:iframe:error`
messages as it likes):

```js
(function () {
  var html = document.documentElement.outerHTML, CH = 2000, i = 0;
  var timer = setInterval(function () {
    window.__yqlDiag({ kind: "dom-chunk", i: i, of: Math.ceil(html.length / CH),
                       html: html.slice(i * CH, (i + 1) * CH) });
    if (++i >= Math.ceil(html.length / CH)) clearInterval(timer);
  }, 0);
})();
```

> Gated to devtools builds. Dumping the page is the only way to see code we cannot otherwise
> obtain.

### 16.3 Native-call ring buffer — a poor-man's stack that defeats masking

Wrap every prototype/static method of every global; record the last N "where" labels; dump them
on every `win-error`. The throwing statement almost always follows the last native call by a few
operations, so the tail localizes it **even when the throw itself is masked**.

```js
window.__yqlTrace = [];
function noteNative(s) { var t = window.__yqlTrace; t.push(s); if (t.length > 40) t.shift(); }
function wrapProto(C, label) {
  if (!C || !C.prototype) return;
  Object.getOwnPropertyNames(C.prototype).forEach(function (m) {
    try {
      var d = Object.getOwnPropertyDescriptor(C.prototype, m);
      if (!d || typeof d.value !== "function" || d.value.__yqlB) return;
      var orig = d.value;
      var w = function () { noteNative(label + "." + m); return orig.apply(this, arguments); };
      w.__yqlB = true;
      Object.defineProperty(C.prototype, m, { value: w, writable: d.writable, configurable: true });
    } catch (e) {}
  });
}
Object.getOwnPropertyNames(window).forEach(function (g) {
  try { wrapProto(window[g], g); } catch (e) {}
});
```

Add `trace: window.__yqlTrace.slice(-40)` to the `win-error` and `unhandled-rejection` beacons.

Expect the tail to end at the API the failing handler was using — e.g.
`CanvasRenderingContext2D.createLinearGradient`, `DOMTokenList.add`, `Element.setAttribute`,
`document.createEvent`, `CSSStyleDeclaration.setProperty` — which names the statement.

### 16.4 Null-return traps — the classic origin of "undefined is not an object"

A `TypeError: undefined is not an object` is almost always a lookup that returned nothing. Trap
the lookups and report *who asked*:

```js
function trapNull(proto, method, label) {
  if (!proto || typeof proto[method] !== "function") return;
  var orig = proto[method];
  proto[method] = function () {
    var r = orig.apply(this, arguments);
    if (r == null) {
      try { diag({ kind: "null-return", where: label,
                   stack: (new Error()).stack ? String((new Error()).stack).slice(0, 600) : "" }); } catch (e) {}
    }
    return r;
  };
}
trapNull(Document.prototype, "getElementById", "getElementById");
trapNull(Document.prototype, "querySelector", "document.querySelector");
trapNull(Document.prototype, "querySelectorAll", "document.querySelectorAll");
trapNull(Element.prototype, "querySelector", "element.querySelector");
trapNull(Element.prototype, "querySelectorAll", "element.querySelectorAll");
trapNull(Element.prototype, "closest", "closest");
trapNull(Element.prototype, "insertAdjacentElement", "insertAdjacentElement");
trapNull(HTMLCanvasElement.prototype, "getContext", "canvas.getContext");
```

`canvas.getContext('2d')` returning **`null`** (context-creation failure — oversized canvas, too
many live contexts) followed by chart code doing `ctx.save()` is the **textbook**
"undefined is not an object", and a textbook Chart.js failure. Trap it first.

### 16.5 Whole-event timeline with timestamps

Add `t: Math.round(performance.now())` to **every** beacon so sub-millisecond ordering is
readable, then add capture breadcrumbs for the full set of events that can fire in the
`DCL → load` window — coalescing identical `(type,tag)` tuples to keep the strip legible:

```js
var _seen = {};
["error","load","abort","loadstart","loadend","stalled","suspend","progress","readystatechange",
 "animationstart","animationend","animationiteration","transitionstart","transitionrun",
 "transitionend","transitioncancel","beginEvent","endEvent","canplay","playing","seeked",
 "timeupdate","durationchange","volumechange","emptied","waiting","ratechange"]
 .forEach(function (type) {
   try {
     window.addEventListener(type, function (e) {
       var tg = e && e.target;
       if (!tg || tg === window) return;
       var key = type + "|" + (tg.tagName || tg);
       diag({ kind: "evt", type: type, tag: tg.tagName || String(tg),
              src: (tg.currentSrc || tg.src || tg.href || "").slice(0, 120), t: Math.round(performance.now()) });
     }, true);
   } catch (_) {}
 });
```

The sequence `evt error <img> t=812` → `win-error t=812.4` **pins the handler** by adjacency.

### 16.6 Close the remaining prototype holes

`on*` accessors are not all on `HTMLElement.prototype`. Extend the walk (§5.5) to and **verify
with §16.1**:

* `SVGElement.prototype` — SVG `onload`/`onerror`
* `Animation.prototype` — `onfinish`, `oncancel` (Web Animations)
* `MediaQueryList.prototype` — via **`addListener`** (deprecated; §15.2.2)
* `FontFaceSet.prototype` — `onloading`, `onloadingdone`, `onloadingerror`
* `HTMLMediaElement` — confirm the HTMLElement hop reaches it
* `MediaSource`, `SourceBuffer`, `RTCDataChannel`, `RTCPeerConnection`, `BroadcastChannel`,
  `Worker`, `MessagePort` — check **own-vs-prototype** per object (like `window`, §5.5)

### 16.7 Capture *handled* rejections too

`unhandledrejection` only fires for unhandled ones. A `.catch(e => { throw e })` can still throw
while being nominally "handled". Record the last chained continuation:

```js
["then", "catch", "finally"].forEach(function (m) {
  var orig = Promise.prototype[m];
  Promise.prototype[m] = function (f) {
    if (typeof f === "function") {
      var of = f;
      f = function (v) { window.__yqlLastAsync = "promise:" + m; return of.apply(this, arguments); };
    }
    return orig.apply(this, arguments);
  };
});
```

Add `async: window.__yqlLastAsync || "(none)"` to the error beacons.

### 16.8 Mark our own instrumentation — rule the framework out

We must be able to tell if the throw is *ours*. Set `window.__yqlLastWrap = "bootstrap:<step>"`
around `wrapInlineHandlers`, the `MutationObserver` callback, the `on*` setter, etc. If the
`win-error`'s `wrap`/`trace` points into `bootstrap`, the bug is in the instrumentation (for
example, the inline-handler wrapper's `new Function(...)` body executing page code that throws
and rethrows).

### 16.9 Environment / origin beacon (once, at boot)

```js
window.__yqlDiag({ kind: "env",
  href: String(location.href).slice(0, 80),
  origin: String(location.origin),
  isSecureContext: window.isSecureContext,
  crossOriginIsolated: window.crossOriginIsolated,
  ua: navigator.userAgent.slice(0, 120),
  readyState: document.readyState });
```

Confirms the opaque origin and pins the WebKit version, so future behaviour changes are
attributable.

### 16.10 The one-shot bundle to ship next

Ship **§16.1 + §16.2 + §16.3 + §16.4 + §16.5** together. One run then answers, in order:

1. **§16.1** — did every wrap actually install? (If not, we have the gap.)
2. **§16.2** — what is the *real* live page? (We have been reading a stale file.)
3. **§16.4** — did a DOM/context lookup return `null`? (The usual `TypeError` precursor.)
4. **§16.3** — what was the code path immediately before the throw?
5. **§16.5** — which event/resource dispatch immediately preceded it?

Any one of these can end the investigation; together they cannot all be silent.

### 16.11 When to stop adding in-frame logging

If §16.10 still produces a masked `win-error` with none of the above yielding a location, the
JS-visible channel is exhausted. **This condition has been reached — see §19.** Then the answer is **native**: read the **WebKit console**, which
we already know prints the un-masked type (`TypeError`, §2.1), via

* the **Web Inspector** (§15.1), or
* a **native console bridge** (Wails/Go side) that forwards the WKWebView console into the app
  log — no debugger attached (§15.6.4), or
* the **non-sandboxed parallel render** bisection (§15.6.1), which un-masks by construction and
  is diagnostic-only.

---

## 17. Implementation status — §16 is now shipped

All of §16.1–§16.9 is implemented and verified in the WebKit harness.

### 17.1 What was added

* **`buildDiagBootstrap2(nonce)`** (`pkg/vizpages/assemble.go`) — a second
  `<script data-yourql-diag="2">` injected immediately after bootstrap 1, before the bridge.
  It installs:
  * **§16.9** `env` beacon (href/origin/isSecureContext/crossOriginIsolated/UA) at boot.
  * **§16.7** `Promise.prototype.{then,catch,finally}` continuation capture → `__yqlLastAsync`.
  * **§16.3** native-call ring buffer (`__yqlTrace`, last 40) wrapping every prototype method of
    every global.
  * **§16.4** null-return traps on `getElementById`, `querySelector(All)`, `closest`,
    `insertAdjacentElement`, and **`canvas.getContext`**.
  * **§16.5** coalesced capture-phase event timeline (`evt` beacons) for the full
    `DCL → load` event set.
  * **§16.1** `coverage` self-check and **§16.2** `dom-dump` (scripts with full text + inline
    handlers + counts + capped HTML) at `DOMContentLoaded`.
* **Bootstrap 1** now stamps every wrapper with `__yqlWrapped` (via `mark()`), initialises
  `__yqlLastWrap`/`__yqlLastAsync`, adds `t` (timestamp) to every beacon, and attaches
  `wrap`/`async`/`trace` to the `win-error` and `unhandled-rejection` beacons.
* **§16.6** prototype coverage extended: `HTMLMediaElement`, `HTMLImageElement`, `SVGElement`,
  `Animation`, `FontFaceSet`, `MediaQueryList` prototypes added to the `on*` walk, plus a
  `MediaQueryList.prototype.addListener` wrap.
* **§16.8** self-marking: `__yqlLastWrap` is set in `wrapInlineHandlers` and the
  `MutationObserver` callback.

### 17.2 The recursion trap (and its fix)

The first build of §16.3 **hung the page**. Wrapping *every* prototype method wrapped
`Function.prototype.{apply,call,bind}` and `Array.prototype.push/shift` — the very primitives
the wrapper machinery uses — so every wrapped call recursed into itself. Fixed by:

* capturing `_apply = Function.prototype.apply`, `_push = Array.prototype.push`,
  `_shift = Array.prototype.shift` **before** wrapping, and using those captured originals in
  `noteNative`/`wrapProto`;
* never wrapping `Function.prototype.{apply,call,bind,constructor}`;
* skipping any method already marked `__yqlB` **or** `__yqlWrapped` (so bootstrap-1 wrappers are
  not double-wrapped).

### 17.3 Harness verification (custom-scheme WebKit driver)

A page exercising a missing `getElementById`, a `getContext`, an inline `onerror`, and a throwing
timer produced, in order:

```
env → script-start bridge → null-return getElementById → script-start lib:chart.js
→ inline-handler IMG[onerror] → script-start page:1 → null-return getElementById
→ script-start doc-end → evt readystatechange → event DOMContentLoaded
→ coverage → dom-dump → evt error IMG → caught inline-attr:error → win-error(trace)
→ evt load → event load → ready → apply → caught setTimeout → win-error(trace)
```

* `coverage` reported every wrapper installed **except** `requestIdle:false` — correct, WebKit
  has no `requestIdleCallback`.
* `docOnReady` initially read `false` because the check probed the *instance*; corrected to probe
  `Document.prototype` → `true`.
* The bridge's own optional-element lookup (`hdvb-payload`) was filling the strip with a benign
  `null-return`; the bridge now sets `window.__yqlInBridge` around it and `trapNull` skips while
  set. Only genuine page null-returns remain.
* `win-error` now carries `trace` (last native calls), `wrap`, and `async`.

### 17.4 Build

`WITH_DEVTOOLS=1 scripts/build-mas.sh` → `build/bin/YourQL-MAS.pkg`,
`CFBundleVersion 107.1798270807`, frontend bundle `index-BXNxBOSv.js` (unchanged — all changes
are in the Go binary).

### 17.5 What to look for in the next strip

1. **`coverage`** — any `false` (other than `requestIdle`) is a real gap.
2. **`dom-dump`** — the live page's actual scripts and inline handlers. If `scriptCount > 1` but
   the trace shows only `page:1`, beacon injection is failing.
3. **`null-return`** — a DOM/canvas lookup that returned nothing; its `stack` names the caller.
4. **`win-error.trace`** — the native calls immediately before the throw.
5. **`evt`** — the event dispatch adjacent to the throw.

If the throw still arrives with none of these naming a location, the JS channel is exhausted and
the answer is native (§16.11): the Web Inspector, a native console bridge, or the non-sandboxed
parallel render.

### 17.6 Strip before submission

All of §16 is **product code while this investigation is open** (user-approved). It must be
stripped — or gated behind the `devtools` build tag — before the App Store submission build.

---

## 18. The real page, and the decisive fix — `page-throw`

### 18.1 What the first §16 capture revealed

The first devtools run of the §16 bundle (build `107.1798270807`) finally returned the **live
page** — and it is *not* the archived `/tmp/vp15.html`. It is a movie-awards dashboard with
**one** page script (`page:1`), three canvases, and three queries (`top_awards`,
`decade_awards`, `genre_awards`). The `dom-dump` handed us the full script text.

Two facts fell out immediately:

1. **The `win-error` trace was entirely our own instrumentation.** Its last 40 native calls were
   `RegExp.exec/test` (the `on*` scan), `Array.filter`, `Document.querySelectorAll` ×4, and
   `String.slice` — i.e. the `dom-dump` itself. The trace was useless because our dump overwrote
   it.
2. **The error fires at `t:10`, after `DOMContentLoaded`, before `load`** — while the page's own
   render (`B.ready.then(...)`) only runs at `t:12` (after `ready`). So the page's *visible* render
   is not the culprit; the throw is either a **top-level throw in the page script** (WebKit queues
   the report to `t:10`) or something between DCL and load.

### 18.2 The fix: wrap the page script body

Because the page has **exactly one** executable inline script, its body can be wrapped in
`try/catch` **without any scoping hazard** (there is no other script to share top-level
`const`/`let`/`class` with). `injectScriptBeacons` now emits:

```html
<script data-yourql-diag="1">…script-start page:1…</script>
<script>
try{
  …original page script…
}catch(__yqlE){
  window.__yqlDiag({kind:"page-throw",script:"page:1",
    message:String((__yqlE&&__yqlE.message)||__yqlE),
    stack:__yqlE&&__yqlE.stack?String(__yqlE.stack).slice(0,800):""});
  throw __yqlE;
}
</script>
```

A top-level throw is now caught with its **real, unmasked message and stack** before it is
rethrown (so the page still fails exactly as before). Library scripts (chart.js) get the same
treatment as `lib-throw`, since UMD bundles have no top-level lexical declarations.

The wrap is applied **only when the page has a single executable inline script**; multi-script
pages are left unwrapped (wrapping would move their shared top-level `const`/`let` into the try
block's scope and break them). `"use strict"` directives are preserved by re-emitting them ahead
of the `try`.

### 18.3 Supporting changes

* **`__yqlInDiag` trace suppression** — `noteNative` skips while the coverage/`dom-dump` runs, so
  a later error's `trace` shows **page** code, not our dump.
* **Promise-continuation catch** — §16.7 now wraps each `then`/`catch`/`finally` callback in
  `try/catch`, emits a `caught` beacon with the real message, then rethrows (promise semantics
  preserved).
* **`window.reportError`** is wrapped and reported as `reportError`.

### 18.4 Harness verification

A page with a top-level `var z; z.boom();` now yields, before the masked `win-error`:

```
DIAG {"kind":"page-throw","script":"page:1",
      "message":"undefined is not an object (evaluating 'z.boom')",
      "stack":"global code@blob:…:695:9"}
```

The real message and a source line:col, with no masking.

### 18.5 Build

`WITH_DEVTOOLS=1 scripts/build-mas.sh` → `build/bin/YourQL-MAS.pkg`,
`CFBundleVersion 107.1798271606`.

### 18.6 What the next strip should show

If the live error is a top-level throw in the page script, a **`page-throw`** beacon with the real
message now appears at `t:9` (just after `script-start page:1`). If instead a **`lib-throw`**
appears, chart.js is the source. If neither appears, the throw is in an async entry point we have
not yet wrapped, and the (now-suppressed) `win-error.trace` will show the last **page** call.

### 18.7 Second devtools capture — the throw is async and uncaught

Build `107.1798271606` (with `page-throw`/`lib-throw` in place) produced **neither** a `page-throw`
nor a `lib-throw` beacon: the page script (i=8, the awards dashboard) and chart.js (i=5) both
completed their top-level execution cleanly. The masked `win-error` still appeared — now at
`t:24`, **before `load`, after the `dom-dump`**, with `wrap:""` and `async:""`. The trace's last
entries were our own `wrapInlineHandlers` `RegExp.exec/test` scan (the `dom-dump`'s own calls are
now suppressed by `__yqlInDiag`).

So the throw is **async and from an entry point we do not wrap** — neither a top-level script
throw, a promise continuation, nor `wrapInlineHandlers`.

### 18.8 New instruments

* **`native-throw`** — `wrapProto` now wraps the *call* to the original native method in
  `try/catch`; a throw is reported once per method (`where:"Document.querySelector"`, etc.) with
  its real message and stack, then rethrown. This names the exact native call if WebKit (or our
  own machinery) invokes a wrapped method that throws.
* **`window.onerror`** — a second, independent delivery path; some WebKit paths use it instead of
  the `error` event. Reported as kind `onerror` with the same `script`/`wrap`/`async` context.
* Harness-verified: both fire, with real messages, alongside `page-throw`.

### 18.9 Correctness fix: strict-mode wrappers

The forwarding wrappers (`wrapFn`, the §16.7 promise wrapper, `wrapProto`, `trapNull`, the
`addEventListener`/`Node` method wrappers, `eval`, `reportError`, `MediaQueryList.addListener`)
were **sloppy-mode** functions, so a `null`/`undefined` `this` was coerced to `window` before being
forwarded to the original — silently changing the semantics of `fn.call(null, …)` /
`method.call(undefined, …)`. Each now begins with `"use strict";`, so `this` is forwarded
faithfully. Harness-verified: `Object.prototype.toString.call(null)` returns `"[object Null]"`
(not `"[object Window]"`).

### 18.10 Build note

`WITH_DEVTOOLS=1 scripts/build-mas.sh` re-ran the app build and stamped `CFBundleVersion
107.1798272241`, but `codesign --timestamp` and the installer signing both hang on the login
keychain (private-key access blocks, even for a trivial file). For a **local diagnostic** the app
was ad-hoc signed with the store entitlements (`--sign -` embeds
`com.apple.security.app-sandbox` + `com.apple.application-identifier`), and an **unsigned** pkg
was produced with `productbuild` (no `--sign`). Both reproduce the sandbox. A real submission
still needs the keychain unlocked so the distribution/installer identities can sign.

---

## 19. Third capture — the in-frame JS channel is exhausted; stop the treadmill

**Build:** `107.1798300480` (`WITH_DEVTOOLS=1`, signed MAS pkg). Includes everything in §18:
`page-throw`/`lib-throw` script-body wraps, `native-throw`, `window.onerror`, the strict-mode
wrapper fix, and `__yqlInDiag` trace suppression.

### 19.1 Result

The masked error still appears. The strip shows the same `win-error` with
`message:"Script error."`, `file:""`, `line:0`, `col:0`, `stack:""`, and the bare console
`Script error.`. **None** of the named instruments fired:

* no `page-throw` — the page script's top level is clean,
* no `lib-throw` — chart.js's top level is clean,
* no `native-throw` — no wrapped native method threw,
* no `onerror` carrying a real message — the `window.onerror` path delivers the masked text too,
* no `caught` — no wrapped async entry point ran the throw,
* and the `coverage` self-check reports every wrapper installed.

**This is the stop condition §16.11 was written for.** The full JS-visible channel has been
exercised and yielded nothing. Adding a nineteenth wrapper is not a plan; it is the treadmill.

### 19.2 What has actually been proven

Solid (the instrumentation did establish this):

1. The throw is not a top-level throw in the generated page script or in chart.js.
2. It is not in any async entry point JavaScript exposes to us — timers, rAF, microtasks,
   promise continuations, `addEventListener`, `on*` properties/attributes, observers,
   `reportError`, `eval`, dynamic scripts (the coverage self-check proves the wraps installed,
   and none fired).
3. It is not a wrapped native method throwing.
4. It is not a DOM/canvas null-return that our traps see.

What has **not** been established — and what the document has been treating as settled:

* that the frame is actually opaque-origin, and
* that the masking comes from the sandbox at all.

### 19.3 The unverified premise

The whole strategy — "WebKit masks the `error` event *because* the frame is sandboxed without
`allow-same-origin`; therefore catch the throw at the call site" — rests on a premise that has never
been measured in the failing environment:

* **The harness does reproduce the opaque origin — but the beacon never showed it.** The
  harness loads the real frontend app, which creates the same `sandbox="allow-scripts"` iframe;
  the old `env` field (`location.origin`) reported the URL's scheme (`myapp://wails.localhost`) and
  hid that the *document* origin is opaque. The extended §16.9 probe now measures it directly:
  for the sandboxed frame it reports `windowOrigin:"null"`, `frameElement:"null"`,
  `parentHref:"throws:SecurityError"`, `position:"iframe"`, while `locationOrigin` still prints
  `myapp://wails.localhost`. The host side now also reports `event.origin` (`"null"` for opaque)
  and whether `contentWindow.location` is readable (`throws:SecurityError`).
* **The host-side view was unmeasured.** Nothing recorded `event.origin` on the frame's
  `postMessage` or whether the host could read `iframe.contentWindow.location` — both are direct
  tells for opaque-origin vs same-origin.
* **The `env` beacon measures the wrong thing.** `origin: String(location.origin)` is the URL's
  origin, not the document's security origin. In a sandboxed frame the document's origin is
  opaque even when `location.origin` prints a real scheme; the beacon cannot tell the two apart.
  It also does not record whether the frame is sandboxed, whether `parent` is reachable, or
  `crossOriginIsolated`.
* **The masking may not be sandbox masking.** A masked `Script error.` can equally come from any
  script with a foreign/opaque origin, from a WebKit-internal callback, or from our injected
  `blob:` document's relationship to its parent. None of these have been separated.

So §15–§18 kept adding wraps on top of a premise instead of removing the one variable — the
sandbox — that is supposed to produce the masking in the first place.

### 19.4 The two cheap, decisive moves

**Move A — confirm the frame's real origin / security context** (no sandbox change). Replace /
extend the `env` beacon with a probe that actually measures the security context, and read it in
the live app:

```js
var probe = {};
try { probe.parentOrigin = String(parent.location.origin); }
catch (e) { probe.parentRead = "throws:" + e.name; }
probe.selfOrigin = (self.origin !== undefined) ? String(self.origin) : "(none)";
probe.docOrigin = document.origin || "(none)";
try { probe.frame = (window.self === window.top) ? "top" : "iframe"; }
catch (e) { probe.frame = "iframe-cross"; }
probe.isSecureContext = self.isSecureContext;
probe.crossOriginIsolated = self.crossOriginIsolated;
probe.referrer = document.referrer;
```

What it tells us:

| Observation | Meaning |
|---|---|
| `parent.location` read **throws SecurityError** and `self.origin` is `"null"` | the frame really is opaque-origin; masking is consistent with the premise |
| `parent.location` readable / `self.origin` is a real origin | the frame is **not** opaque-origin; the masking premise is false and the sandbox-masking theory dies here |
| `window.self === window.top` | the doc is not in an iframe at all (the whole model is wrong) |

The host side can also assert the markup it creates: `<iframe sandbox="allow-scripts">` with no
`allow-same-origin` in `vizpageFrame.js` — confirm the shipped bundle actually contains that
attribute, not just the source.

**Move B — render the assembled document standalone (no sandbox) and read the real stack.**
Take the exact assembled HTML for the failing page (same payload) and render it once with the
sandbox attribute **removed** (or as a top-level document, as the harness does). This is §15.6.1,
still unbuilt. Two outcomes:

| Standalone outcome | Conclusion |
|---|---|
| same error, **un-masked** message + stack | the throw is the page/lib code; the named line ends the investigation |
| **no error at all** standalone | the sandbox/origin context itself is producing the error (or the difference between the two contexts is the bug) — then the fix is about what the frame does differently under sandbox, not about the page logic |

Diagnostic-only: gate behind the devtools build (it exposes the host origin; it is not a
shipping change).

### 19.5 Stop rule

Do not add another wrapper unless Move A or Move B produces a location. If neither does, the
remaining channel is native: the Web Inspector console (which already prints the un-masked
`TypeError: undefined is not an object`) or a native `WKScriptMessageHandler` console bridge —
§15.1 and §15.6.4.

### 19.6 Implemented — the two decisive moves

**Move A — origin / security context — is now measured on both sides.**

* In-frame (`buildDiagBootstrap2`, `pkg/vizpages/assemble.go`): the `env` beacon is extended with
  individually guarded probes — `protocol`, `host`, `locationOrigin`, `windowOrigin`,
  `documentOrigin`, `domain`, `frameElement`, `parentHref`, `parentOrigin`, `position`,
  `referrer`. Any read that throws yields `"throws:<ErrorName>"`, which is itself the signal.
* Host-side (`frontend/src/lib/vizpageFrame.js`): on the first `postMessage` from a frame, emits
  one `host-context` beacon naming `sandboxAttr`, `sandboxToken`, `eventOrigin`,
  `eventSourceIsFrame`, and whether `contentWindow.location` is readable.

Harness result (real app, real `vizpageFrame.js`):

```
DIAG {"kind":"host-context","probe":"sandboxed","sandboxAttr":"allow-scripts",
      "eventOrigin":"null","eventSourceIsFrame":true,"frameLocation":"throws:SecurityError"}
DIAG {"kind":"env", "windowOrigin":"null","frameElement":"null",
      "parentHref":"throws:SecurityError","parentOrigin":"throws:SecurityError",
      "locationOrigin":"myapp://wails.localhost","position":"iframe", ...}
```

This confirms the **opaque-origin premise** — for the sandboxed frame, by measurement rather
than assumption. (The old `env` field, `location.origin`, was the URL's scheme; the document
origin is `window.origin = "null"`.)

**Move B — standalone (no-sandbox) render — is implemented, devtools-only.**

* `createVizPageFrame` takes `sandboxed` (default `true`) and `probeLabel`. With
  `sandboxed: false` the iframe gets **no `sandbox` attribute** and
  `data-yourql-probe="standalone"`.
* `VizPageChart.svelte` calls the new Go binding `DevToolsEnabled()` (returns
  `openInspectorOnStartup()`, i.e. true ONLY under the `devtools` build tag). When true, it
  renders the same document + payload a second time in the unsandboxed probe frame and forwards
  its `host-context`/`env`/`win-error`/`onerror`/`page-throw`/`lib-throw`/`native-throw`/`caught`
  beacons to the strip prefixed `[standalone]` (other chatter is dropped so it cannot push the
  sandboxed frame's beacons out of the 30-entry strip).
* Release builds never take this path: `DevToolsEnabled()` is false without `-tags devtools`, so
  the unsandboxed frame (same-origin with the host) is never created.

Harness result for a deliberate top-level throw:

```
[standalone] host-context {"probe":"standalone","sandboxAttr":null,
      "eventOrigin":"myapp://wails.localhost","frameLocation":"myapp://wails.localhost blob:..."}
[standalone] win-error {"message":"SyntaxError: '[' is not a valid selector.",
      "file":"blob:myapp://...", "line":754, "col":210, "stack":"..."}
[standalone] env {"windowOrigin":"myapp://wails.localhost",
      "parentHref":"myapp://wails.localhost/index.html","frameElement":"readable", ...}
```

So the standalone frame yields the **unmasked message, file, line, col and stack** for the same
document that the sandboxed frame masks to `"Script error."`.

### 19.7 What the next run decides

Run the devtools build and read, in order:

1. **`env` + `host-context`** (sandboxed frame) — confirms the live app reproduces the opaque
   origin (`windowOrigin:"null"`, `eventOrigin:"null"`, `frameLocation:"throws:SecurityError"`).
   If it does **not**, the masking premise is wrong and the sandbox is not the cause.
2. **`[standalone] win-error` / `[standalone] onerror`** — the same throw, unmasked: message +
   file:line:col + stack → the source statement. Fix that.
3. **No `[standalone]` error at all** — the sandbox/origin context itself produces the error, or
   the difference between the two contexts is the bug: compare the two frames' full beacon
   sequences (the standalone frame logs everything to the console as `[vizpage:frame]`).

---

## 20. ROOT CAUSE — Wails injects a document-end user script into every frame

### 20.1 The decisive observation

The `107.1798301521` strip (a table dashboard: 1 query, 60 rows, **no chart.js, no
canvases/images/links/iframes**) showed:

* sandboxed frame: `host-context {sandboxAttr:"allow-scripts", eventOrigin:"null",
  frameLocation:"throws:SecurityError"}` and `env {windowOrigin:"null", parentHref:"throws:SecurityError"}` —
  the opaque-origin premise is **confirmed** for the sandboxed frame;
* **the unsandboxed standalone probe (same-origin: `windowOrigin:"wails://wails"`,
  `parentHref` readable, `frameElement:"readable"`) reported the exact same
  `win-error {message:"Script error.", file:"", line:0, col:0, stack:""}`** with the same
  trace (our `wrapInlineHandlers` RegExp scan).

So the **sandbox is not what masks this error** — removing it changes nothing. And none of
`page-throw`, `lib-throw`, `caught`, `native-throw`, `unhandled-rejection`, `dynamic-script`
fired; the trace ends at our own attribute scan; the error fires DCL → `load`.

### 20.2 The cause

Wails v2 (`internal/frontend/desktop/darwin/WailsContext.m`) injects a `WKUserScript` at
document end in **every frame** (`forMainFrameOnly:false`) whenever the default context menu is
off — which is the case in production **and** in our `devtools` build (`debug` is false there):

```objc
if (!self.defaultContextMenuEnabled) {
    WKUserScript *initScript = [WKUserScript new];
    [initScript initWithSource:@"window.wails.flags.disableDefaultContextMenu = true;"
                 injectionTime:WKUserScriptInjectionTimeAtDocumentEnd
              forMainFrameOnly:false];
    [userContentController addUserScript:initScript];
}
```

`window.wails` (the Wails runtime, defined by the runtime bundle served to the top-level document)
does **not** exist in a dashboard iframe. So the user script throws
`TypeError: undefined is not an object (evaluating 'window.wails.flags')`.

It is a **user script**, not a document script: its source is not same-origin with the document,
so WebKit reports it as the opaque **`Script error.`** — in the sandboxed frame *and* in the
same-origin unsandboxed frame alike. That explains every observation that defeated the
previous theory:

| Observation | Explained by the user script |
|---|---|
| Fires DCL → `load` | `WKUserScriptInjectionTimeAtDocumentEnd` |
| Masked even same-origin/unsandboxed | user-script source is not the document origin |
| No `page-throw` / `lib-throw` / `caught` / `native-throw` | the thrower is not in the document or any wrapped entry point |
| Not in `document.scripts` / `dom-dump` | user script is not a DOM script |
| Trace ends at our own `wrapInlineHandlers` scan | the user script makes no wrapped native call before throwing |
| Never reproduced in the WebKit harness | the harness has no `WKUserScript` |
| Happens on every dashboard | every frame gets the script |

### 20.3 The fix

In `buildBridge` (`pkg/vizpages/assemble.go`), before anything else in the frame, define the
minimal non-capable flags object the user script assigns into:

```js
if (!window.wails) { window.wails = { flags: {} }; }
```

It exposes no `WailsInvoke` / runtime, so the frame stays isolated under
`sandbox="allow-scripts"`. The bridge is product code (not the diagnostic bootstrap), so this
survives the §17.6 instrumentation strip.

A diagnostic field was added to the bootstrap's `load` event beacon so the next strip confirms
the mechanism: `wails:"object"`, `wailsContextMenuFlag:true` (the user script ran and found the
stub).

### 20.4 Harness verification (simulated user script)

A page with a trailing `<script>window.wails.flags.disableDefaultContextMenu = true;</script>`
(simulating the Wails user script):

* **without** the stub — `win-error {"message":"Script error.","file":"","line":0,"col":0,"stack":""}`
  in **both** the sandboxed and the standalone frame, with `wails:"undefined"`,
  `wailsContextMenuFlag:false` — exactly the live strip;
* **with** the stub — no `win-error`; `load` beacon reports `wails:"object"`,
  `wailsContextMenuFlag:true`.

### 20.5 Next

Install the rebuild and open a dashboard: the `Script error.` should be gone and the `load`
beacon should show `wailsContextMenuFlag:true`. Then strip the §16–§18 diagnostic
instrumentation (§17.6) and produce the release package.

---

## 21. Instrumentation stripped — release cut

The §16–§18 diagnostic instrumentation was product code only while the root cause was
open (§17.6). With §20 fixed and **verified on the installed build** (`load` beacon showed
`wails:"object"`, `wailsContextMenuFlag:true`; no `win-error`/`onerror` in either the
sandboxed frame or the standalone probe), it was removed:

* `pkg/vizpages/assemble.go` — deleted `buildDiagBootstrap`, `buildDiagBootstrap2`,
  `scriptStartBeacon`, `injectScriptBeacons` (and its helpers `scriptBlockRe`,
  `isExecutableInline`, `startsWithUseStrict`). Library scripts and page scripts are again
  inlined verbatim (no `try/catch` body wraps). **The `window.wails` stub in `buildBridge`
  is the real fix and stays.**
* `frontend/src/lib/vizpageFrame.js` — removed the `sandboxed`/`probeLabel` options and the
  host-side `host-context` probe; the frame is always `sandbox="allow-scripts"`.
* `frontend/src/components/vizpages/VizPageChart.svelte` — removed the devtools-only
  standalone probe frame and its `DevToolsEnabled()` gate.
* `app.go` + `frontend/wailsjs/go/main/{App.js,App.d.ts}` — removed the `DevToolsEnabled`
  binding.

Verification on the release binary (`CFBundleVersion` **`107.1798302682`**, bundle
`index-buiufM39.js`, signed pkg):

```
strings YourQL | grep -c "__yqlDiag\|script-start\|lib-throw\|page-throw"   -> 0
strings YourQL | grep -c "window.wails = { flags: {} }"                     -> present (fix kept)
strings YourQL | grep -c "DevToolsEnabled"                                  -> 0
```

`gofmt -l pkg/vizpages/` clean; `go build ./...`; `go test ./pkg/vizpages/`; `npm run build`
all pass. `build/bin/YourQL-MAS.pkg` signed by
`3rd Party Mac Developer Installer: Benjamin Barlow (7666LKBGG8)`.

---

## 22. Closed

**2026-12-26.** The dashboard `Script error.` is fixed and verified end-to-end.

- **Cause (§20):** Wails injects `window.wails.flags.disableDefaultContextMenu = true;` as a
  `WKUserScript` (`forMainFrameOnly:false`) at document end into every frame. In a dashboard
  iframe `window.wails` does not exist, so the user script threw a `TypeError` that WebKit
  reported as the opaque `Script error.` — even in a same-origin, unsandboxed frame.
- **Fix (§20.3):** the frame bridge defines the minimal non-capable
  `window.wails = { flags: {} }` the user script assigns into.
- **Verification:** on the installed build the `load` beacon showed `wails:"object"`,
  `wailsContextMenuFlag:true`, with no `win-error`/`onerror` in either the sandboxed frame or
  the standalone probe; the dashboard rendered (`ready`/`apply` fired).
- **Release (§21):** all §16–§18 instrumentation stripped; only the `window.wails` stub ships.
  `build/bin/YourQL-MAS.pkg`, signed, `CFBundleVersion` `107.1798302682`.

No follow-up work is required. The §16–§18 sections are retained as the historical record of
the investigation.
