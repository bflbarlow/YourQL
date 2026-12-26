<script>
  import { onDestroy } from 'svelte'
  import { onThemeChange, getThemeSelection, setThemeSelection } from '../lib/theme.js'

  // Full-screen Getting Started landing page.
  //
  // Shown the very first time the app is opened (tracked by the app_settings
  // key "getting_started_seen"), and on *every* launch when the
  // YOURQL_SHOW_GETTING_STARTED environment variable is set — see .env.
  //
  // The animated walkthrough is the marketing site's self-contained player,
  // bundled under frontend/public/getting-started/ and embedded in an iframe
  // so its styles never leak into the app UI. The iframe is driven in the
  // app's *current* theme (light/dark), not the OS preference.
  export let onDone = () => {}

  // Resolve the app's live theme from the root element (set by lib/theme.js).
  function readAppTheme() {
    return document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light'
  }

  let theme = readAppTheme()
  let themeSelection = getThemeSelection()
  let frame

  // Three-way theme picker shown in the footer (Light / Dark / System).
  function chooseTheme(sel) {
    themeSelection = sel
    setThemeSelection(sel)
  }

  // Force the iframe's document to the app theme. Same-origin, so this is
  // safe; it also covers live theme switches made while the page is open.
  function applyFrameTheme() {
    try {
      const doc = frame && frame.contentDocument
      if (doc && doc.documentElement) {
        doc.documentElement.setAttribute('data-theme', theme)
      }
    } catch {
      // Cross-origin shouldn't happen here; ignore if it ever does.
    }
  }

  // Initial theme is baked into the URL so there's no flash before onload.
  const initialSrc = `./getting-started/index.html?theme=${theme}`

  const unsubscribeTheme = onThemeChange((resolved) => {
    theme = resolved === 'dark' ? 'dark' : 'light'
    applyFrameTheme()
  })
  onDestroy(unsubscribeTheme)

  function onKeydown(e) {
    if (e.key === 'Escape') onDone()
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="gs" role="dialog" aria-modal="true" aria-label="Getting started with YourQL">
  <header class="gs-top">
    <div class="gs-brand">Your<span>QL</span></div>
    <div class="gs-titles">
      <div class="gs-title-row">
        <h1>Ask your database anything</h1>
        <span class="gs-pill">Alpha release</span>
      </div>
      <p class="gs-note">Thanks for trying the alpha — we'd love your feedback.</p>
    </div>
  </header>

  <div class="gs-body">
    <iframe
      class="gs-frame"
      bind:this={frame}
      src={initialSrc}
      title="YourQL walkthrough"
      onload={applyFrameTheme}
    ></iframe>
  </div>

  <footer class="gs-bottom">
    <div class="gs-theme" role="group" aria-label="Color theme">
      {#each [['light', 'Light'], ['dark', 'Dark'], ['system', 'System']] as [sel, label]}
        <button
          class="gs-theme-btn {themeSelection === sel ? 'active' : ''}"
          type="button"
          aria-pressed={themeSelection === sel}
          onclick={() => chooseTheme(sel)}
        >{label}</button>
      {/each}
    </div>
    <button class="gs-cta" type="button" onclick={onDone}>Get started</button>
  </footer>
</div>

<style>
  .gs {
    position: fixed;
    inset: 0;
    z-index: 1000;
    display: flex;
    flex-direction: column;
    background: var(--bg-primary);
    color: var(--text-primary);
  }

  .gs-top {
    display: flex;
    align-items: center;
    gap: var(--space-5xl, 1.5rem);
    padding: var(--space-5xl, 1.5rem) var(--space-7xl, 2.5rem);
    border-bottom: 1px solid var(--border-primary);
  }
  .gs-brand {
    font-size: var(--text-h2, 1.5rem);
    font-weight: 700;
    letter-spacing: -0.02em;
    white-space: nowrap;
  }
  .gs-brand span { color: var(--color-accent); }
  .gs-titles { flex: 1; min-width: 0; }
  .gs-title-row {
    display: flex;
    align-items: center;
    gap: var(--space-lg, 0.625rem);
    flex-wrap: wrap;
  }
  .gs-titles h1 {
    margin: 0;
    font-size: var(--text-title, 1.25rem);
    font-weight: 600;
  }
  /* Alpha release pill — the same treatment as AccountView's "Coming Soon"
     (accent ink on accent-light, contrast-guarded in both themes). */
  .gs-pill {
    display: inline-block;
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.07em;
    text-transform: uppercase;
    color: var(--color-accent);
    background: var(--color-accent-light, rgba(2, 136, 209, 0.1));
    border-radius: 999px;
    padding: 3px 10px;
    white-space: nowrap;
  }
  .gs-note {
    margin: 0.4rem 0 0;
    font-size: var(--text-body, 0.95rem);
    color: var(--text-secondary);
  }
  .gs-body {
    flex: 1;
    min-height: 0;
    background: var(--bg-secondary);
  }
  .gs-frame {
    display: block;
    width: 100%;
    height: 100%;
    border: none;
    background: var(--bg-primary);
  }

  .gs-bottom {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-5xl, 1.5rem);
    padding: var(--space-4xl, 1.25rem) var(--space-7xl, 2.5rem);
    border-top: 1px solid var(--border-primary);
  }
  .gs-theme {
    display: inline-flex;
    gap: 0.15rem;
    padding: 0.2rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border-primary);
    border-radius: var(--radius-md);
  }
  .gs-theme-btn {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    padding: 0.4rem 0.95rem;
    border-radius: calc(var(--radius-md) - 2px);
    font-size: var(--text-body, 0.95rem);
    font-weight: 600;
    cursor: pointer;
    transition: background 0.15s ease, color 0.15s ease;
  }
  .gs-theme-btn:hover { color: var(--text-primary); }
  .gs-theme-btn.active {
    background: var(--color-accent-light);
    color: var(--color-accent);
    box-shadow: 0 1px 2px var(--shadow);
  }
  .gs-cta {
    background: var(--accent-fill);
    color: var(--on-accent);
    border: none;
    padding: var(--space-xl, 0.75rem) var(--space-6xl, 1.875rem);
    border-radius: var(--radius-md);
    font-size: var(--text-body, 0.95rem);
    font-weight: 600;
    cursor: pointer;
  }
  .gs-cta:hover { background: var(--accent-fill-hover); }
</style>
