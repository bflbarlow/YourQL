<script>
  // Skills tab — extracted verbatim from SettingsView.
  import { ListSkills, CreateSkill, UpdateSkill, DeleteSkill, SetSkillActive } from '../../../../wailsjs/go/main/App.js'

  let { onUpdate = () => {} } = $props()

  let skills = $state([])
  let skillEditor = $state(null)
  let showSkillEditor = $state(false)

  loadSkills()

  async function loadSkills() {
    try {
      skills = await ListSkills()
    } catch (e) {
      console.error('Failed to load skills:', e)
    }
  }

  async function handleSaveSkill() {
    if (!skillEditor.name.trim()) return
    try {
      if (skillEditor.id) {
        await UpdateSkill(skillEditor.id, skillEditor.name, skillEditor.markdown_content)
      } else {
        await CreateSkill(skillEditor.name, skillEditor.markdown_content)
      }
      showSkillEditor = false
      skillEditor = null
      await loadSkills()
      onUpdate()
    } catch (e) {
      console.error('Failed to save skill:', e)
    }
  }

  async function handleDeleteSkill(id) {
    try {
      await DeleteSkill(id)
      await loadSkills()
      onUpdate()
    } catch (e) {
      console.error('Failed to delete skill:', e)
    }
  }

  async function handleToggleSkillActive(id, active) {
    try {
      await SetSkillActive(id, active)
      const skill = skills.find(s => s.id === id)
      if (skill) skill.is_active = active
      skills = [...skills]
      onUpdate()
    } catch (e) {
      console.error('Failed to toggle skill:', e)
    }
  }

  function openEditor(skill = null) {
    skillEditor = skill ? { ...skill } : { id: null, name: '', markdown_content: '' }
    showSkillEditor = true
  }

  function closeEditor() {
    showSkillEditor = false
    skillEditor = null
  }
</script>

<div class="settings-section">
  {#if showSkillEditor && skillEditor}
    <div class="db-detail-view">
      <div class="db-detail-header">
        <button class="btn btn-secondary btn-back" onclick={closeEditor}>
          ← Back to List
        </button>
        <h3>{skillEditor.id ? (skillEditor.name || 'Edit Skill') : 'New Skill'}</h3>
        {#if skillEditor.id}
          <span class="badge db-type">SKILL</span>
        {/if}
      </div>

      <div class="db-detail-content">
        <div class="db-section">
          <h4>Skill Info</h4>
          <div class="form-group">
            <label for="skill-editor-name">Name <span class="required">*</span></label>
            <input type="text" id="skill-editor-name" bind:value={skillEditor.name} placeholder="Sales Domain Context" />
          </div>
          <div class="form-group" style="margin-top: var(--space-3xl);">
            <label for="skill-editor-content">Markdown Content</label>
            <textarea id="skill-editor-content" rows="12" bind:value={skillEditor.markdown_content} placeholder="Revenue is in USD. Fiscal year starts July 1.&#10;Exclude test accounts from all queries."></textarea>
          </div>
        </div>

        <div class="form-actions">
          <button class="btn btn-primary" onclick={handleSaveSkill}>Save</button>
          <button class="btn btn-secondary" onclick={closeEditor}>Cancel</button>
        </div>
      </div>
    </div>
  {:else}
    <h3>Skills</h3>
    <p class="section-desc">Skills are markdown text blocks added to the system prompt. Use them to give the LLM domain context or behavioral guidance.</p>

    <div class="settings-header-row">
      <button class="btn btn-primary" onclick={() => openEditor()}>+ New Skill</button>
    </div>

    <div class="providers-list">
      <h4>Configured Skills</h4>
      {#if skills.length === 0}
        <p class="empty-hint">No skills configured yet. Create one to add context to your conversations.</p>
      {:else}
        {#each skills as skill (skill.id)}
          <div class="skill-card">
            <div class="skill-card-main">
              <div class="skill-card-name">{skill.name}</div>
              <div class="skill-card-preview">{skill.markdown_content || '(empty content)'}</div>
            </div>
            <div class="skill-card-actions">
              <button onclick={() => openEditor(skill)}>Edit</button>
              <button class="delete" onclick={() => handleDeleteSkill(skill.id)}>Delete</button>
              <label class="toggle-switch">
                <input type="checkbox" checked={skill.is_active} onchange={() => handleToggleSkillActive(skill.id, !skill.is_active)} />
                <span class="slider"></span>
              </label>
            </div>
          </div>
        {/each}
      {/if}
    </div>
  {/if}
</div>
