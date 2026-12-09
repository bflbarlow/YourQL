<script>
  // Account tab — YourQL Online connection (token paste, agreement R2).
  // The token is created on the web, pasted here, and stored in the OS keychain
  // (falling back to app_settings). It is never returned to the UI.
  import {
    GetOnlineAccount, VerifyOnlineToken, SignInOnline, CancelOnlineSignIn, SignOutOnline,
    OpenOnlineTokenPage, SetOnlineBaseURL, GetOnlineKeychainSettings, SetOnlineKeychainEnabled
  } from '../../../../wailsjs/go/main/App.js'
  import { EventsOn } from '../../../../wailsjs/runtime/runtime.js'
  import { confirm } from '../../../lib/confirm.svelte.js'

  let account = $state({ connected: false })
  let tokenInput = $state('')
  let verifying = $state(false)
  let signingIn = $state(false)
  let status = $state('') // '' | 'verified' | 'error'
  let errorMsg = $state('')

  let showAdvanced = $state(false)
  let baseUrlInput = $state('')
  let baseUrlStatus = $state('')

  let keychainAvailable = $state(false)
  let keychainEnabled = $state(true)
  let keychainError = $state('')

  loadAccount()

  async function loadAccount() {
    try {
      account = (await GetOnlineAccount()) || { connected: false }
      baseUrlInput = account?.base_url || ''
      const ks = await GetOnlineKeychainSettings()
      keychainAvailable = !!ks?.available
      keychainEnabled = !!ks?.enabled
    } catch (e) {
      errorMsg = String(e)
    }
  }

  async function handleKeychainToggle() {
    keychainError = ''
    try {
      await SetOnlineKeychainEnabled(keychainEnabled)
    } catch (e) {
      keychainError = String(e)
      keychainEnabled = !keychainEnabled
    }
  }

  // Reflect token stored / cleared / rejected-by-401 from anywhere in the app.
  EventsOn('onlineAccountChanged', (payload) => {
    if (payload && typeof payload === 'object') {
      account = { ...account, ...payload }
    } else {
      loadAccount()
    }
  })

  async function handleVerify() {
    verifying = true
    status = ''
    errorMsg = ''
    try {
      account = (await VerifyOnlineToken(tokenInput.trim())) || { connected: false }
      tokenInput = ''
      status = 'verified'
    } catch (e) {
      errorMsg = String(e)
      status = 'error'
    } finally {
      verifying = false
    }
  }

  async function handleSignIn() {
    signingIn = true
    status = ''
    errorMsg = ''
    try {
      account = (await SignInOnline()) || { connected: false }
      status = 'verified'
    } catch (e) {
      errorMsg = String(e)
      status = 'error'
    } finally {
      signingIn = false
    }
  }

  async function handleCancelSignIn() {
    try {
      await CancelOnlineSignIn()
    } catch (e) {
      /* cancel is best-effort */
    }
  }

  async function handleSignOut() {
    const ok = await confirm({
      title: 'Disconnect from YourQL Online?',
      body: 'This clears the token on this machine. Local data is untouched.',
      confirmLabel: 'Disconnect',
      danger: true
    })
    if (!ok) return
    try {
      await SignOutOnline()
      account = { connected: false }
      status = ''
    } catch (e) {
      errorMsg = String(e)
    }
  }

  async function handleSaveBaseUrl() {
    baseUrlStatus = ''
    try {
      await SetOnlineBaseURL(baseUrlInput.trim())
      baseUrlStatus = 'Saved'
      await loadAccount()
    } catch (e) {
      baseUrlStatus = String(e)
    }
  }
</script>

<div class="account-tab">
  <section class="card">
    <h3>YourQL Online</h3>
    {#if account?.connected}
      <p class="connected">
        Connected as <strong>{account.email}</strong>{#if account.organization} · {account.organization.name}{/if}
      </p>
      {#if account.role || (account.scopes && account.scopes.length)}
        <p class="meta">
          Role: {account.role || '—'} · Scopes: {(account.scopes || []).join(', ') || '—'}
        </p>
      {/if}
      <div class="row">
        <button class="btn" onclick={OpenOnlineTokenPage}>Manage tokens on the web</button>
        <button class="btn danger" onclick={handleSignOut}>Disconnect</button>
      </div>
    {:else if signingIn}
      <p class="hint">Waiting for your browser… Finish signing in to YourQL Online in the tab that opened.</p>
      <div class="row">
        <button class="btn" onclick={handleCancelSignIn}>Cancel</button>
      </div>
    {:else}
      <button class="btn primary" onclick={handleSignIn}>Sign in with YourQL Online</button>
      <p class="hint or">or paste a token</p>
      <div class="row">
        <input
          type="password"
          placeholder="yql_…"
          bind:value={tokenInput}
          onkeydown={(e) => e.key === 'Enter' && handleVerify()}
        />
        <button class="btn" onclick={handleVerify} disabled={verifying || !tokenInput.trim()}>
          {verifying ? 'Verifying…' : 'Verify'}
        </button>
      </div>
      <button class="link" onclick={OpenOnlineTokenPage}>Create a token →</button>
    {/if}
    {#if status === 'verified'}<p class="ok">Connected.</p>{/if}
    {#if errorMsg}<p class="err">{errorMsg}</p>{/if}
  </section>

  {#if keychainAvailable}
    <section class="card">
      <h3>Token storage</h3>
      <label class="switch">
        <input type="checkbox" bind:checked={keychainEnabled} onchange={handleKeychainToggle} />
        Store the token in the macOS Keychain
      </label>
      {#if keychainEnabled}
        <p class="hint">The token is kept in your login Keychain. macOS may ask permission when the app reads it (and again after a rebuild).</p>
      {:else}
        <p class="warn">⚠ The token will be stored in the local database in plaintext, and any existing Keychain item is removed. This stops the macOS permission prompt.</p>
      {/if}
      {#if keychainError}<p class="err">{keychainError}</p>{/if}
    </section>
  {/if}

  <section class="card">
    <h3>What connecting enables</h3>
    <p class="hint">
      Publishing and sharing Viz Pages. Your local data never leaves this machine except when you
      explicitly publish a report. A <strong>snapshot</strong> publish uploads that report's data
      (its result rows) to YourQL Online; <em>private</em> controls who can open it, not where the
      data is stored.
    </p>
  </section>

  <section class="card">
    <button class="link" onclick={() => (showAdvanced = !showAdvanced)}>
      {showAdvanced ? '▾' : '▸'} Service URL (advanced)
    </button>
    {#if showAdvanced}
      <div class="row">
        <input type="text" bind:value={baseUrlInput} placeholder="https://yourql.app" />
        <button class="btn" onclick={handleSaveBaseUrl}>Save</button>
      </div>
      {#if baseUrlStatus}<p class="meta">{baseUrlStatus}</p>{/if}
    {/if}
  </section>
</div>

<style>
  .account-tab { display: flex; flex-direction: column; gap: 16px; max-width: 640px; }
  .card {
    border: 1px solid var(--border-primary);
    border-radius: 8px;
    padding: 14px 16px;
    background: var(--bg-primary);
  }
  .card h3 { margin: 0 0 8px; font-size: 0.95rem; }
  .hint { color: var(--text-secondary); font-size: 0.85rem; margin: 0 0 10px; }
  .hint.or { margin: 12px 0 6px; text-transform: uppercase; letter-spacing: 0.04em; font-size: 0.72rem; }
  .connected { margin: 0 0 6px; }
  .meta { color: var(--text-tertiary); font-size: 0.8rem; margin: 4px 0; }
  .row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .row input { flex: 1; min-width: 200px; padding: 6px 8px; border: 1px solid var(--border-primary); border-radius: 6px; background: var(--bg-primary); color: var(--text-primary); }
  .btn {
    padding: 6px 12px; border: 1px solid var(--border-primary); border-radius: 6px;
    background: var(--bg-primary); color: var(--text-secondary); cursor: pointer; font-size: 0.85rem;
  }
  .btn:hover { background: var(--bg-secondary); }
  .btn.primary { background: var(--color-accent); color: #fff; border-color: transparent; }
  .btn.primary:disabled { opacity: 0.5; cursor: default; }
  .btn.danger { color: #b00020; border-color: #b0002055; }
  .link { background: none; border: none; color: var(--color-accent); cursor: pointer; padding: 0; font-size: 0.85rem; }
  .ok { color: #1b7f3b; font-size: 0.85rem; margin: 8px 0 0; }
  .err { color: #b00020; font-size: 0.85rem; margin: 8px 0 0; }
  .warn { color: #b06a00; font-size: 0.85rem; margin: 8px 0 0; }
  .switch { display: inline-flex; align-items: center; gap: 8px; font-size: 0.9rem; }
</style>
