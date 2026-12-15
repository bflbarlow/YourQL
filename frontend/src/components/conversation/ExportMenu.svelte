<script>
  // Export menu (extracted from ConversationView header).
  import { FileDown, Printer, FileCode, FileText, Send } from 'lucide-svelte'
  import IconBtn from '../ui/IconBtn.svelte'
  import { ExportConversationPDF, ExportConversationHTML, ExportConversationMarkdown, GetConversationMarkdown, GetAppVersion } from '../../../wailsjs/go/main/App.js'
  import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime.js'

  let { conversation = null } = $props()

  let open = $state(false)
  let exportMenuEl = $state(null)

  function handleDocClick(e) {
    if (open && !e.target.closest('.export-btn-wrapper')) open = false
  }

  $effect(() => {
    document.addEventListener('click', handleDocClick)
    return () => document.removeEventListener('click', handleDocClick)
  })

  function handlePrintPDF() {
    const scale = localStorage.getItem('yourql-ui-scale') || 'medium'
    const fontSize = { small: '12px', medium: '13px', large: '14px' }[scale]
    const style = document.createElement('style')
    style.id = 'print-scale'
    style.textContent = '@media print { html { font-size: ' + fontSize + ' !important; } }'
    document.head.appendChild(style)
    document.title = 'YourQL - ' + (conversation?.title || 'Untitled') + ' - ' + new Date().toLocaleDateString()
    ExportConversationPDF()
    setTimeout(() => {
      document.title = 'YourQL'
      const el = document.getElementById('print-scale')
      if (el) el.remove()
    }, 1000)
  }

  async function handleExportHTML() {
    if (!conversation?.id) return
    const err = await ExportConversationHTML(conversation.id)
    if (err) console.error('HTML export failed:', err)
  }

  async function handleExportMarkdown() {
    if (!conversation?.id) return
    const err = await ExportConversationMarkdown(conversation.id)
    if (err) console.error('Markdown export failed:', err)
  }

  // ── Send to Benjamin ─────────────────────────────────────────
  const BENJAMIN_EMAIL = 'benjamin@yourquerylanguage.com'
  const BENJAMIN_OPENER =
    'Hi Benjamin,\n\nHere is a YourQL conversation I wanted to share with you.\n\n'

  // mailto: URLs travel through the OS launcher, which Windows caps at 32,767
  // characters, and percent-encoding expands a Markdown transcript (every space
  // and newline grows), so the body is capped well below that ceiling. Longer
  // conversations are truncated with a note; the user can still attach the full
  // Export as Markdown file.
  const MAX_BODY_CHARS = 16000

  // Wails' BrowserOpenURL validates the URL before handing it to the OS launcher
  // and rejects shell metacharacters — including the ones encodeURIComponent
  // deliberately leaves alone ( ! ' ( ) * ~ ). Encode those too; mail clients
  // decode them normally.
  function encodeMailtoPart(value) {
    return encodeURIComponent(value).replace(/[!'()*~]/g,
      c => '%' + c.charCodeAt(0).toString(16).toUpperCase())
  }

  async function handleSendToBenjamin() {
    const title = conversation?.title || 'Untitled'

    let transcript = ''
    if (conversation?.id) {
      try {
        transcript = await GetConversationMarkdown(conversation.id)
      } catch (e) {
        console.error('Could not build the conversation transcript:', e)
      }
    }

    let version = ''
    try {
      version = await GetAppVersion()
    } catch { /* version is a nice-to-have */ }

    let body = BENJAMIN_OPENER + transcript
    if (body.length > MAX_BODY_CHARS) {
      body = body.slice(0, MAX_BODY_CHARS) + '\n\n[...conversation truncated...]'
    }
    body += '\n\n---\nSent from YourQL' + (version ? ' ' + version : '')

    const mailto = 'mailto:' + BENJAMIN_EMAIL +
      '?subject=' + encodeMailtoPart('YourQL conversation: ' + title) +
      '&body=' + encodeMailtoPart(body)
    BrowserOpenURL(mailto)
  }
</script>

<div class="export-btn-wrapper" bind:this={exportMenuEl}>
  <IconBtn label="Export conversation" onclick={() => open = !open}>
    <FileDown size={16} />
  </IconBtn>
  {#if open}
    <div class="export-popover" role="menu">
      <button class="item" onclick={() => { open = false; handlePrintPDF() }} type="button" role="menuitem">
        <Printer size={14} /><span>Print to PDF</span>
      </button>
      <button class="item" onclick={() => { open = false; handleExportHTML() }} type="button" role="menuitem">
        <FileCode size={14} /><span>Export as HTML</span>
      </button>
      <button class="item" onclick={() => { open = false; handleExportMarkdown() }} type="button" role="menuitem">
        <FileText size={14} /><span>Export as Markdown</span>
      </button>
      <div class="sep"></div>
      <button class="item" title="Email this conversation to benjamin@yourquerylanguage.com"
              onclick={() => { open = false; handleSendToBenjamin() }} type="button" role="menuitem">
        <Send size={14} /><span>Send to Benjamin</span>
      </button>
    </div>
  {/if}
</div>

<style>
  .export-btn-wrapper { position: relative; flex-shrink: 0; }
  .export-popover {
    position: absolute;
    top: calc(100% + var(--space-xs));
    right: 0;
    background: var(--bg-primary);
    border: 1px solid var(--border-primary);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-lg);
    z-index: var(--z-popover);
    min-width: 180px;
    padding: var(--space-xs);
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .item {
    display: flex;
    align-items: center;
    gap: var(--space-lg);
    padding: var(--space-md) var(--space-xl);
    background: none;
    border: none;
    border-radius: var(--radius-sm);
    color: var(--text-primary);
    font-size: var(--font-sm);
    cursor: pointer;
    text-align: left;
    width: 100%;
    transition: background 0.15s ease;
  }
  .item:hover { background: var(--bg-secondary); }
  .sep { height: 1px; background: var(--border-primary); margin: var(--space-xs) 0; }
</style>
