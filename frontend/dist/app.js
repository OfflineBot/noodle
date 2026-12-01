// Noodle frontend: plain JS, hash routing, no build step.
const app = document.getElementById('app')
let timer = null

const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
const md = (text) => DOMPurify.sanitize(marked.parse(text || ''))

async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch('/api' + path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
  })
  if (res.status === 401 && path !== '/login') {
    login()
    throw new Error('unauthorized')
  }
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || res.statusText)
  if (res.status === 204) return null
  // Go sends empty lists as null.
  return (await res.json()) ?? []
}

const text = (id) => fetch(`/api/files/${id}/raw`).then((r) => r.text())

// ---------- routing ----------

async function route() {
  clearInterval(timer)
  const [page, id, tab, sub] = location.hash.replace(/^#\/?/, '').split('/')
  try {
    if (page === 'k') await course(id, tab || 'original', sub)
    else if (page === 'settings') await settings()
    else await home()
  } catch (e) {
    if (e.message !== 'unauthorized') app.innerHTML = `<p class="err">${esc(e.message)}</p>`
  }
}
window.addEventListener('hashchange', route)

function login() {
  app.innerHTML = `
    <div class="login">
      <h1>🍜 Noodle</h1>
      <form>
        <input type="password" name="password" placeholder="Passwort" autofocus required>
        <button class="btn">Anmelden</button>
        <p class="err"></p>
      </form>
    </div>`
  const form = app.querySelector('form')
  form.onsubmit = async (e) => {
    e.preventDefault()
    try {
      await api('/login', { method: 'POST', body: { password: form.password.value } })
      route()
    } catch (err) {
      form.querySelector('.err').textContent = 'Falsches Passwort'
    }
  }
}

// ---------- home ----------

async function home() {
  const modules = await api('/modules')
  if (!modules.length) {
    app.innerHTML = `<p class="empty">Noch keine Kurse. <a href="#/settings" style="color:var(--accent)">Moodle verbinden →</a></p>`
    return
  }
  // Archived by hand or ended in Moodle: out of the way, folded under the tiles.
  const away = (m) => m.archived || !m.active
  const shelf = modules.filter(away)
  app.innerHTML = `
    <div class="tiles">${modules.filter((m) => !away(m)).map(tile).join('')}</div>
    ${shelf.length ? `
      <details class="shelf">
        <summary>Archiv (${shelf.length})</summary>
        <div class="tiles">${shelf.map(tile).join('')}</div>
      </details>` : ''}`
  // ⋯ opens the tile's menu; archiving is a deliberate second click.
  for (const more of app.querySelectorAll('.more')) {
    // The menu sits inside the tile's link; a click on it must not open the course.
    more.nextElementSibling.onclick = (e) => e.preventDefault()
    more.onclick = (e) => {
      e.preventDefault()
      const menu = more.nextElementSibling
      const open = menu.hidden
      closeMenus()
      menu.hidden = !open
    }
  }
  for (const btn of app.querySelectorAll('[data-archive]')) {
    btn.onclick = async (e) => {
      e.preventDefault()
      await api(`/modules/${btn.dataset.id}/archived`, { method: 'PUT', body: { archived: btn.dataset.archive === '1' } })
      route()
    }
  }
}

const closeMenus = () => document.querySelectorAll('.tile .menu').forEach((m) => (m.hidden = true))
document.addEventListener('click', (e) => e.target.closest('.tile .more, .tile .menu') || closeMenus())

function tile(m) {
  // An ended course stays in the archive, so it gets no menu to leave it.
  const item = m.archived
    ? `<button data-id="${m.id}" data-archive="0">Zurückholen</button>`
    : m.active ? `<button data-id="${m.id}" data-archive="1">Archivieren</button>` : ''
  const move = item
    ? `<button class="more" title="Mehr">⋯</button><div class="menu" hidden>${item}</div>`
    : ''
  return `
    <a class="tile" href="#/k/${m.id}">
      ${move}
      <span class="name">${esc(m.name)}</span>
      <span class="muted small">${esc(m.semester || m.shortname)} · ${m.file_count} Dateien</span>
    </a>`
}

// ---------- course ----------

const PROCESSED = [
  ['exercises', 'Übungsaufgaben'],
  ['ai', 'Zusammenfassungen'],
  ['exams', 'Übungsklausuren'],
]
const INFO_KINDS = [
  ['prof_hints', 'Prof'],
  ['email', 'Mails'],
  ['note', 'Notizen'],
]
const ICONS = { pdf: '📕', image: '🖼', markdown: '📝', text: '📄' }

async function course(id, tab, sub) {
  const m = await api(`/modules/${id}`)
  const base = `#/k/${id}`
  const tabs = [['original', 'Original'], ['verarbeitet', 'Verarbeitet'], ['info', 'Info']]
  app.innerHTML = `
    <a class="back" href="#/">← Kurse</a>
    <div class="course-head">
      <div>
        <h1>${esc(m.name)}</h1>
        <span class="muted small">${esc([m.shortname, m.semester].filter(Boolean).join(' · '))}</span>
      </div>
      <a class="btn ghost" href="/api/modules/${id}/zip" download>⬇ Alles als ZIP</a>
    </div>
    <nav class="tabs">${tabs.map(([k, t]) =>
      `<a href="${base}/${k}" class="${k === tab ? 'on' : ''}">${t}</a>`).join('')}</nav>
    <section id="content"></section>`
  const content = document.getElementById('content')

  if (tab === 'original') {
    const extras = sub === 'extras'
    content.innerHTML = pills(`${base}/original`, [['', 'Dateien'], ['extras', 'Extras']], extras ? 'extras' : '')
    if (extras) uploader(content, id, 'own', 'old_exam')
    const files = extras
      ? (await api(`/modules/${id}/files?area=own`)).filter((f) => f.kind === 'old_exam')
      : await api(`/modules/${id}/files?area=original`)
    fileList(content, files)
  }

  if (tab === 'verarbeitet') {
    const area = PROCESSED.some(([k]) => k === sub) ? sub : 'exercises'
    content.innerHTML = pills(`${base}/verarbeitet`, PROCESSED, area)
    uploader(content, id, area)
    fileList(content, await api(`/modules/${id}/files?area=${area}`))
  }

  if (tab === 'info') {
    const own = await api(`/modules/${id}/files?area=own`)
    const label = Object.fromEntries(INFO_KINDS)
    content.innerHTML = `
      ${m.description_md ? `<div class="note md">${md(m.description_md)}</div>` : ''}
      <button class="btn" id="new">+ Neu</button>`
    content.querySelector('#new').onclick = () => edit(null, id)
    fileList(content, own.filter((f) => label[f.kind]), (f) => label[f.kind])
  }
}

// A "+ Datei" button at the end of the pill row; uploads go to the given area.
function uploader(el, moduleId, area, kind = '') {
  el.querySelector('.pills').insertAdjacentHTML('beforeend',
    `<label class="upload">+ Datei<input type="file" multiple hidden></label>`)
  const input = el.querySelector('.upload input')
  input.onchange = async () => {
    for (const file of input.files) {
      const form = new FormData()
      form.append('file', file)
      form.append('area', area)
      form.append('kind', kind)
      const res = await fetch(`/api/modules/${moduleId}/files`, { method: 'POST', body: form })
      if (!res.ok) alert((await res.json().catch(() => ({}))).error || res.statusText)
    }
    route()
  }
}

const pills = (base, items, active) =>
  `<nav class="pills">${items.map(([k, t]) =>
    `<a href="${base}${k ? '/' + k : ''}" class="${k === active ? 'on' : ''}">${t}</a>`).join('')}</nav>`

function fileList(el, files, meta = (f) => size(f.size)) {
  if (!files.length) {
    el.insertAdjacentHTML('beforeend', `<p class="empty">Nichts hier.</p>`)
    return
  }
  const ul = document.createElement('ul')
  ul.className = 'files'
  for (const f of files) {
    const li = document.createElement('li')
    li.innerHTML = `
      <span class="icon">${ICONS[f.doc_type] || '📎'}</span>
      <span class="title">${esc(f.title || f.filename)}</span>
      <span class="muted small">${esc(meta(f))}</span>
      <a class="dl" href="/api/files/${f.id}/raw" download="${esc(f.filename)}" title="Download">⬇</a>`
    li.onclick = (e) => e.target.closest('.dl') || openFile(f)
    ul.append(li)
  }
  el.append(ul)
}

const size = (b) => (b > 1e6 ? (b / 1e6).toFixed(1) + ' MB' : Math.max(1, Math.round(b / 1e3)) + ' KB')

// ---------- viewer ----------

const viewer = document.getElementById('viewer')
const vbody = document.getElementById('viewer-body')
document.getElementById('viewer-close').onclick = () => viewer.close()
viewer.addEventListener('close', () => (vbody.innerHTML = ''))

const dl = document.getElementById('viewer-download')
const editBtn = document.getElementById('viewer-edit')

async function openFile(f) {
  const raw = `/api/files/${f.id}/raw`
  document.getElementById('viewer-title').textContent = f.title || f.filename
  dl.hidden = false
  dl.href = raw
  dl.download = f.filename
  // Everything written as markdown outside the Moodle originals can be edited.
  editBtn.hidden = !(f.doc_type === 'markdown' && f.area !== 'original')
  editBtn.onclick = () => edit(f, f.module_id)
  vbody.innerHTML = '<p class="empty">Lädt…</p>'
  if (!viewer.open) viewer.showModal()

  const type = f.doc_type
  if (type === 'pdf') {
    vbody.innerHTML = `<iframe src="${raw}"></iframe>`
  } else if (type === 'image') {
    vbody.innerHTML = `<img src="${raw}" alt="">`
  } else if (type === 'markdown') {
    vbody.innerHTML = `<div class="md">${md(await text(f.id))}</div>`
  } else if (type === 'text') {
    vbody.innerHTML = `<pre>${esc(await text(f.id))}</pre>`
  } else if (f.has_text) {
    const { text: t } = await api(`/files/${f.id}/text`)
    vbody.innerHTML = `<pre>${esc(t)}</pre>`
  } else {
    vbody.innerHTML = `<p class="empty">Keine Vorschau – <a href="${raw}" download="${esc(f.filename)}" style="color:var(--accent)">herunterladen</a></p>`
  }
}

// Minimal markdown editor; f = null creates a new info entry.
async function edit(f, moduleId) {
  const body = f ? (await api(`/files/${f.id}/body`)).body_md : ''
  document.getElementById('viewer-title').textContent = f ? 'Bearbeiten' : 'Neue Info'
  dl.hidden = editBtn.hidden = true
  vbody.innerHTML = `
    <form class="editor">
      <div class="editor-bar">
        <input name="title" placeholder="Titel" required>
        ${f ? '' : `<select name="kind">${INFO_KINDS.map(([k, t]) => `<option value="${k}">${t}</option>`).join('')}</select>`}
        <button class="btn">Speichern</button>
      </div>
      <p class="err"></p>
      <textarea name="body_md" placeholder="Markdown…"></textarea>
    </form>`
  const form = vbody.querySelector('form')
  const el = form.elements
  el.title.value = f ? f.title || f.filename.replace(/\.md$/, '') : ''
  el.body_md.value = body
  if (!viewer.open) viewer.showModal()
  ;(f ? el.body_md : el.title).focus()

  el.body_md.onkeydown = (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault()
      form.requestSubmit()
    }
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    const data = { title: el.title.value, body_md: el.body_md.value }
    try {
      if (f) await api(`/files/${f.id}/body`, { method: 'PUT', body: data })
      else await api(`/modules/${moduleId}/markdown`, { method: 'POST', body: { ...data, area: 'own', kind: el.kind.value } })
      viewer.close()
      route()
    } catch (err) {
      form.querySelector('.err').textContent = err.message
    }
  }
}

// ---------- settings ----------

async function settings() {
  // Reading is open; the settings hold the token, so they need the login.
  if (!(await api('/session')).write) return login()
  const [moodle, sync, mcp, general] = await Promise.all([api('/moodle'), api('/sync'), api('/mcp'), api('/general')])
  const mcpUrl = location.origin + '/mcp'
  const cmd = `claude mcp add --transport http noodle ${mcpUrl} --header "Authorization: Bearer ${mcp.token}"`
  // Claude Code rules: reading tools run unasked, writing tools always ask.
  const rules = JSON.stringify({
    permissions: {
      allow: mcp.read_tools.map((t) => `mcp__noodle__${t}`),
      ask: mcp.write_tools.map((t) => `mcp__noodle__${t}`),
    },
  }, null, 2)
  app.innerHTML = `
    <a class="back" href="#/">← Kurse</a>
    <div class="course-head" style="margin-bottom:18px">
      <h1>Einstellungen</h1>
      <button class="btn ghost" id="logout">Abmelden</button>
    </div>

    <div class="card">
      <h2><span class="dot ${moodle.connected ? 'ok' : moodle.configured ? 'bad' : ''}"></span>Moodle</h2>
      <form class="grid" id="moodle">
        <input name="base_url" placeholder="Moodle URL" value="${esc(moodle.base_url || 'https://elearning.dhbw-ravensburg.de/')}" required>
        <input name="username" placeholder="Benutzername" autocomplete="username" required>
        <input name="password" type="password" placeholder="Passwort" autocomplete="current-password" required>
        <button class="btn">Speichern</button>
        <p class="err">${esc(moodle.last_error)}</p>
      </form>
    </div>

    <div class="card">
      <h2><span class="dot ${sync.error ? 'bad' : 'ok'}"></span>Sync</h2>
      <p class="muted small" id="sync-status"></p>
      <button class="btn" id="sync-now">Jetzt synchronisieren</button>
    </div>

    <div class="card">
      <h2>MCP</h2>
      ${copyRow(cmd)}
      <p class="muted small">Lesen ohne Nachfrage, Schreiben immer mit – in <code>.claude/settings.json</code>:</p>
      <div class="copy"><pre>${esc(rules)}</pre><button class="btn ghost" data-copy="${esc(rules)}">Kopieren</button></div>
    </div>

    <div class="card">
      <h2>Allgemein <button class="link" id="general-edit">Bearbeiten</button></h2>
      <div class="md" id="general-view">${md(general.markdown) || '<span class="muted small">Noch leer.</span>'}</div>
      <form class="editor" id="general-form" hidden>
        <textarea name="markdown" rows="16"></textarea>
        <button class="btn">Speichern</button>
      </form>
    </div>`

  const form = document.getElementById('moodle')
  form.onsubmit = async (e) => {
    e.preventDefault()
    const btn = form.querySelector('button')
    btn.disabled = true
    try {
      await api('/moodle', { method: 'PUT', body: Object.fromEntries(new FormData(form)) })
      route()
    } catch (err) {
      form.querySelector('.err').textContent = err.message
      btn.disabled = false
    }
  }

  for (const b of app.querySelectorAll('[data-copy]')) {
    b.onclick = async () => {
      await navigator.clipboard.writeText(b.dataset.copy)
      b.textContent = '✓'
      setTimeout(() => (b.textContent = 'Kopieren'), 1200)
    }
  }

  document.getElementById('sync-now').onclick = async () => {
    await api('/sync', { method: 'POST' }).catch(() => {})
    showSync(await api('/sync'))
  }
  // The markdown that counts for every course; agents read it first.
  const gform = document.getElementById('general-form')
  gform.elements.markdown.value = general.markdown
  document.getElementById('general-edit').onclick = () => {
    gform.hidden = !gform.hidden
    document.getElementById('general-view').hidden = !gform.hidden
    if (!gform.hidden) gform.elements.markdown.focus()
  }
  gform.onsubmit = async (e) => {
    e.preventDefault()
    await api('/general', { method: 'PUT', body: { markdown: gform.elements.markdown.value } })
    route()
  }

  document.getElementById('logout').onclick = async () => {
    await api('/logout', { method: 'POST' })
    login()
  }

  showSync(sync)
  timer = setInterval(async () => showSync(await api('/sync')), 3000)
}

const copyRow = (value) =>
  `<div class="copy"><code>${esc(value)}</code><button class="btn ghost" data-copy="${esc(value)}">Kopieren</button></div>`

// The backend sends UTC as "YYYY-MM-DD HH:MM:SS" without a zone.
const when = (s) => (s ? new Date(/[Z+]/.test(s) ? s : s.replace(' ', 'T') + 'Z').toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short' }) : '–')

function showSync(s) {
  const el = document.getElementById('sync-status')
  if (!el) return
  document.getElementById('sync-now').disabled = s.running
  el.innerHTML = s.running
    ? `Läuft… ${esc(s.step)}`
    : `Zuletzt: ${when(s.last_run?.finished_at || s.last_run?.started_at)} · Nächster: ${when(s.next_run)}` +
      (s.error ? `<br><span class="err">${esc(s.error)}</span>` : '')
}

route()
