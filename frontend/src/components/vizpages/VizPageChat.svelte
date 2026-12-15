<script>
  // Per-page chat: discuss the report and have the AI change it. Styled to match
  // the discussion view (ConversationView.svelte) so it reads as the same surface.
  // Each turn runs the builder in edit mode against this page; a valid result is
  // saved and surfaced to the parent via onupdated() so the page can re-render.
  import { onMount, onDestroy } from 'svelte'
  import { EventsOn } from '../../../wailsjs/runtime/runtime.js'
  import { Trash2, X } from 'lucide-svelte'
  import Busy from '../ui/Busy.svelte'
  import { formatTime } from '../../lib/format.js'
  import { confirm } from '../../lib/confirm.svelte.js'
  import {
    ListVizPageChatMessages, VizPageChat, ClearVizPageChat, CancelVizPageBuild,
  } from '../../../wailsjs/go/main/App.js'

  let { pageId = null, providerID = null, onupdated = () => {}, onclose = null } = $props()

  let messages = $state([])
  let input = $state('')
  let sending = $state(false)
  let steps = $state([])      // live builder progress lines for the in-flight turn
  let waiting = $state('')    // transient "still working…" line
  let error = $state('')
  let logEl = $state(null)
  let textareaEl = $state(null)
  let unsub = null

  async function load() {
    if (!pageId) return
    try {
      messages = (await ListVizPageChatMessages(pageId)) || []
    } catch (e) { error = String(e) }
  }

  onMount(() => {
    unsub = EventsOn('vizpage:chat:progress', onProgress)
  })

  onDestroy(() => { if (typeof unsub === 'function') unsub() })

  // Load the thread on mount and whenever the page changes.
  $effect(() => { pageId; load() })

  function onProgress(ev) {
    if (!ev) return
    if (ev.type === 'waiting') { waiting = ev.message || 'Working…'; return }
    waiting = ''
    let line = ''
    switch (ev.type) {
      case 'phase': line = ev.message || ev.phase; break
      case 'tool': line = ev.message ? `Calling ${ev.message}` : 'Working'; break
      case 'artifact': line = `Wrote ${ev.artifact} artifact`; break
      case 'repair': line = `Auto-repair: ${ev.message}`; break
      case 'error': line = `Error: ${ev.message}`; break
      default: line = ev.message || ''
    }
    if (line) steps = [...steps, line]
  }

  function scrollToBottom() {
    if (logEl) logEl.scrollTop = logEl.scrollHeight
  }
  $effect(() => { messages.length; steps.length; waiting; scrollToBottom() })

  function handleInput(e) {
    input = e.target.value
    const el = e.target
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, Math.floor(window.innerHeight * 0.4)) + 'px'
  }

  function handleKeydown(e) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      send()
    }
  }

  async function send() {
    const msg = input.trim()
    if (!msg || sending || !pageId) return
    input = ''
    if (textareaEl) textareaEl.style.height = ''
    error = ''
    steps = []
    waiting = ''
    sending = true
    // Optimistically show the user's turn (same shape as the discussion view).
    messages = [...messages, { id: -Date.now(), role: 'user', content: msg, created_at: new Date().toISOString() }]
    try {
      const res = await VizPageChat(pageId, providerID ? Number(providerID) : 0, msg)
      messages = res?.messages || (await ListVizPageChatMessages(pageId))
      if (res?.updated) onupdated?.()
      if (res?.validation?.length) {
        error = 'The report has validation issues, so it was not saved: ' +
          res.validation.map((v) => `${v.artifact}${v.field ? '.' + v.field : ''}: ${v.message}`).join('; ')
      }
    } catch (e) {
      error = String(e)
      await load()
    } finally {
      sending = false
      steps = []
      waiting = ''
    }
  }

  async function cancel() {
    try { await CancelVizPageBuild() } catch (e) { console.error(e) }
  }

  async function clear() {
    const ok = await confirm({
      title: 'Clear this chat thread?',
      body: 'The report itself is not changed.',
      confirmLabel: 'Clear',
      danger: true
    })
    if (!ok) return
    try {
      await ClearVizPageChat(pageId)
      messages = []
    } catch (e) { error = String(e) }
  }
</script>

<div class="conversation-view">
  <div class="conversation-header">
    <div class="conversation-info">
      <h3>Discuss &amp; change</h3>
      <div class="conversation-meta">
        <span class="meta-tag">AI edits this report</span>
      </div>
    </div>
    <button class="header-btn" title="Clear chat" onclick={clear} aria-label="Clear chat"><Trash2 size={15} /></button>
    {#if onclose}
      <button class="header-btn" title="Hide chat" onclick={() => onclose?.()} aria-label="Hide chat"><X size={15} /></button>
    {/if}
  </div>

  <div class="messages-container" bind:this={logEl}>
    {#if messages.length === 0 && !sending}
      <div class="empty-conversation">
        <p>No messages yet</p>
        <p class="hint">
          Ask for a change in plain English — e.g. “add a monthly trend chart”,
          “switch the palette to blues”, or “filter to the North region”.
        </p>
      </div>
    {:else}
      {#each messages as m (m.id)}
        <div class="message {m.role}">
          <div class="message-content">
            {#if m.role === 'user'}
              <div class="user-message" style="white-space: pre-wrap">{m.content}</div>
            {:else}
              <div class="assistant-message" style="white-space: pre-wrap">{m.content}</div>
            {/if}
          </div>
          <div class="message-time">{formatTime(m.created_at)}</div>
        </div>
      {/each}
    {/if}

    {#if sending}
      <div class="message assistant">
        <div class="message-content">
          <div class="streaming-bubble">
            {#if waiting}<div class="streaming-text">{waiting}</div>{/if}
            {#each steps as s}
              <div class="streaming-tool-card">
                <span class="tool-status-dot"></span>
                <span class="tool-name">{s}</span>
              </div>
            {/each}
            {#if !waiting && steps.length === 0}<Busy />{/if}
          </div>
        </div>
      </div>
    {/if}
  </div>

  <div class="message-input-container">
    {#if error}<div class="error-message">{error}</div>{/if}
    <div class="message-input-wrapper">
      <textarea
        bind:this={textareaEl}
        value={input}
        placeholder="Describe a change…"
        oninput={handleInput}
        onkeydown={handleKeydown}
        rows="1"
      ></textarea>
      {#if sending}
        <button class="cancel-btn" onclick={cancel} title="Cancel" aria-label="Cancel">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor">
            <rect x="6" y="6" width="12" height="12" rx="2"></rect>
          </svg>
        </button>
      {:else}
        <button class="send-btn" onclick={send} disabled={!input.trim()} aria-label="Send message">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="22" y1="2" x2="11" y2="13"></line>
            <polygon points="22 2 15 22 11 13 2 9 22 2"></polygon>
          </svg>
        </button>
      {/if}
    </div>
  </div>
</div>

<style>
  /* Mirrors ConversationView.svelte so the chat reads as the same surface. */
  .conversation-view { height: 100%; display: flex; flex-direction: column; position: relative; }

  .conversation-header {
    padding: var(--space-xl) var(--space-3xl);
    border-bottom: 1px solid var(--border-primary);
    display: flex; align-items: center; gap: var(--space-md);
  }
  .conversation-info { flex: 1; min-width: 0; }
  .conversation-info h3 { margin: 0 0 2px; font-size: var(--font-lg); font-weight: 600; color: var(--text-primary); }
  .conversation-meta { display: flex; gap: var(--space-sm); flex-wrap: wrap; }
  .meta-tag {
    background: var(--color-accent-light); color: var(--color-accent);
    padding: var(--space-2xs) var(--space-sm); border-radius: var(--radius-md); font-size: var(--font-2xs);
  }
  .header-btn {
    display: inline-flex; align-items: center; justify-content: center; padding: var(--space-sm);
    border: 1px solid var(--border-primary); border-radius: var(--radius-md);
    background: var(--bg-secondary); color: var(--text-secondary); cursor: pointer;
  }
  .header-btn:hover { background: var(--border-primary); color: var(--text-primary); }

  .messages-container { flex: 1; overflow-y: auto; padding: var(--space-4xl) var(--space-3xl); }

  .empty-conversation { text-align: center; padding: var(--space-6xl) var(--space-2xl); color: var(--text-tertiary); }
  .empty-conversation p { margin: 0 0 var(--space-md); font-size: var(--font-lg); }
  .empty-conversation .hint { font-size: var(--font-sm); color: var(--text-tertiary); line-height: 1.5; }

  .message { margin-bottom: var(--space-3xl); display: flex; flex-direction: column; animation: messageSlideIn 0.35s ease-out; }
  .message.user { align-items: flex-end; }
  .message.assistant { align-items: flex-start; }
  .message-content { max-width: 100%; width: 100%; }

  .user-message {
    background: var(--accent-fill); color: var(--on-accent);
    padding: var(--space-lg) var(--space-2xl); border-radius: var(--radius-md);
    font-size: var(--font-md); line-height: 1.5; word-break: break-word;
  }
  .assistant-message {
    background: var(--bg-tertiary); color: var(--text-primary);
    padding: var(--space-2xl) var(--space-3xl); border-radius: var(--radius-md);
    border: 1px solid var(--border-primary);
    font-size: var(--font-md); line-height: 1.6; word-break: break-word;
  }
  .message-time { font-size: var(--font-sm); color: var(--text-tertiary); margin-top: 0.3125rem; }
  .message.user .message-time { text-align: right; }

  .streaming-bubble {
    background: var(--bg-primary); border: 1px solid var(--border-primary);
    border-radius: var(--radius-lg); padding: var(--space-lg) var(--space-xl);
    font-size: var(--font-sm); line-height: 1.6;
  }
  .streaming-text { white-space: pre-wrap; word-break: break-word; }
  .streaming-tool-card {
    display: flex; align-items: center; gap: var(--space-sm);
    padding: var(--space-sm) var(--space-md); margin-top: var(--space-sm);
    background: var(--bg-surface); border: 1px solid var(--border-primary);
    border-radius: var(--radius-md); font-size: var(--font-2xs);
  }
  .tool-status-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--color-accent); animation: busy-loading 1.4s infinite ease-in-out; }
  .tool-name { font-weight: 600; color: var(--text-primary); }

  @keyframes busy-loading {
    0%, 80%, 100% { transform: scale(0.6); opacity: 0.5; }
    40% { transform: scale(1); opacity: 1; }
  }
  @keyframes messageSlideIn {
    from { opacity: 0; transform: translateY(var(--space-3xl)) scale(0.97); }
    to { opacity: 1; transform: translateY(0) scale(1); }
  }

  .message-input-container {
    padding: var(--space-lg) var(--space-3xl) var(--space-2xl);
    border-top: 1px solid var(--border-primary); background: var(--bg-primary);
  }
  .error-message {
    background: rgba(239, 83, 80, 0.1); border: 1px solid var(--color-danger);
    color: var(--color-danger); padding: var(--space-md) var(--space-lg);
    border-radius: var(--radius-md); font-size: var(--font-sm); margin: 0 0 var(--space-md);
  }
  .message-input-wrapper { display: flex; gap: var(--space-md); align-items: flex-end; }
  .message-input-wrapper textarea {
    flex: 1; padding: var(--space-md) var(--space-lg);
    border: 1px solid var(--border-primary); border-radius: var(--radius-md);
    font-size: var(--font-md); color: var(--text-primary); background: var(--bg-input);
    resize: none; font-family: inherit; line-height: 1.5; min-height: 2.5rem; max-height: 40vh;
    transition: border-color 0.2s ease;
  }
  .message-input-wrapper textarea:focus { outline: none; border-color: var(--color-accent); }
  .message-input-wrapper textarea::placeholder { color: var(--text-tertiary); }

  .send-btn {
    background: var(--accent-fill); color: var(--on-accent); border: none; border-radius: var(--radius-md);
    width: 2.5rem; height: 2.5rem; display: flex; align-items: center; justify-content: center;
    cursor: pointer; transition: all 0.2s ease; flex-shrink: 0;
  }
  .send-btn:hover:not(:disabled) { background: var(--accent-fill-hover); }
  .send-btn:disabled { opacity: 0.6; cursor: not-allowed; }
  .cancel-btn {
    background: var(--color-danger); color: #ffffff; border: none; border-radius: var(--radius-md);
    width: 2.5rem; height: 2.5rem; display: flex; align-items: center; justify-content: center;
    cursor: pointer; transition: all 0.2s ease; flex-shrink: 0;
  }
  .cancel-btn:hover { background: var(--color-danger-hover); }
</style>
