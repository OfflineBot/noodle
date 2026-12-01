// noodle frontend: plain JS, hash routing, no build step.
const app = document.getElementById('app')
const side = document.getElementById('side')
let timer = null

// Reading is open; writing needs the login. Knowing which decides whether the
// controls that change something are there at all.
let canWrite = false

const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
const md = (text) => DOMPurify.sanitize(marked.parse(text || ''))
const size = (b) => (b > 1e6 ? (b / 1e6).toFixed(1) + ' MB' : Math.max(1, Math.round(b / 1e3)) + ' KB')

// The backend sends UTC as "YYYY-MM-DD HH:MM:SS" without a zone.
const when = (s) =>
  s ? new Date(/[Z+]/.test(s) ? s : s.replace(' ', 'T') + 'Z').toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short' }) : '–'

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

const raw = (id) => fetch(`/api/files/${id}/raw`).then((r) => r.text())

// ---------- file types ----------

// No icons: the extension itself, coloured by what kind of thing it is.
const KINDS = [
  ['pdf', ['pdf']],
  ['zip', ['zip', '7z', 'rar', 'tar', 'gz']],
  ['md', ['md', 'markdown']],
  ['html', ['html', 'htm']],
  ['txt', ['txt', 'csv', 'log']],
  ['img', ['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'tif', 'tiff']],
  ['video', ['mp4', 'mov', 'mkv', 'webm', 'avi']],
  ['audio', ['mp3', 'm4a', 'wav', 'ogg', 'opus']],
  ['doc', ['doc', 'docx', 'odt', 'rtf']],
  ['slides', ['ppt', 'pptx', 'odp']],
  ['sheet', ['xls', 'xlsx', 'ods']],
]
const BY_DOCTYPE = { pdf: 'pdf', image: 'img', markdown: 'md', text: 'txt', html: 'html', video: 'video', archive: 'zip', docx: 'doc', pptx: 'slides' }

function typeTag(file) {
  const ext = (file.filename.split('.').pop() || '').toLowerCase()
  const known = ext.length <= 5 && /^[a-z0-9]+$/.test(ext) ? ext : ''
  const kind = KINDS.find(([, list]) => list.includes(known))?.[0] || BY_DOCTYPE[file.doc_type] || ''
  const label = known || file.doc_type || 'datei'
  return `<span class="type ${kind ? 't-' + kind : ''}">${esc(label.slice(0, 5))}</span>`
}

// ---------- routing ----------

async function route() {
  clearInterval(timer)
  const [page, id, tab, sub] = location.hash.replace(/^#\/?/, '').split('/')
  try {
    canWrite = (await api('/session')).write
    document.querySelector('#find input').value = page === 's' ? decodeURIComponent(id || '') : ''
    await sidebar(page, id)
    if (page === 'k') await course(id, tab || 'original', sub)
    else if (page === 's') await search(decodeURIComponent(id || ''))
    else if (page === 'p') await person(decodeURIComponent(id || ''))
    else if (page === 'settings') await settings()
    else await home()
  } catch (e) {
    if (e.message !== 'unauthorized') app.innerHTML = `<p class="err">${esc(e.message)}</p>`
  }
}
window.addEventListener('hashchange', route)

document.getElementById('find').onsubmit = (e) => {
  e.preventDefault()
  const q = e.target.q.value.trim()
  location.hash = q ? `#/s/${encodeURIComponent(q)}` : '#/'
}

// ---------- sidebar ----------

async function sidebar(page, id) {
  const [modules, users] = await Promise.all([api('/modules'), api('/users')])
  // Courses Moodle has ended are not shown; the ones put aside fold away.
  const running = modules.filter((m) => m.active)
  const shelf = running.filter((m) => m.archived)
  const open = running.filter((m) => !m.archived)
  const active = (key) => (key === `${page}/${id}` ? 'on' : '')

  const item = (m) => `
    <a class="item ${active(`k/${m.id}`)}" href="#/k/${m.id}">
      <span class="name">${esc(m.name)}</span>
      <span>${m.file_count}</span>
    </a>`

  side.innerHTML = `
    <a class="item ${page === undefined || page === '' ? 'on' : ''}" href="#/">
      <span class="name">Allgemein</span>
    </a>

    <div class="group">Kurse <span>${open.length}</span></div>
    ${open.map(item).join('')}
    ${shelf.length ? `
      <details>
        <summary class="group">Beiseite <span>${shelf.length}</span></summary>
        ${shelf.map(item).join('')}
      </details>` : ''}

    <div class="group">Personen <span>${users.length}</span></div>
    ${users.map((u) => `
      <a class="item ${active(`p/${u.username}`)}" href="#/p/${encodeURIComponent(u.username)}">
        <span class="name">${esc(u.username)}</span>
      </a>`).join('')}
    ${canWrite ? `
      <form id="new-person"><input name="username" placeholder="Person anlegen" required></form>` : ''}`

  const form = document.getElementById('new-person')
  if (form) {
    form.onsubmit = (e) => {
      e.preventDefault()
      const name = e.target.username.value.trim()
      if (name) location.hash = `#/p/${encodeURIComponent(name)}`
    }
  }
  showSideSync()
}

async function showSideSync() {
  const el = document.getElementById('side-sync')
  const s = await api('/sync').catch(() => null)
  if (!el || !s) return
  el.textContent = s.running ? `Sync läuft…` : `Sync ${when(s.last_run?.finished_at || s.last_run?.started_at)}`
}

// ---------- home ----------

// The document that counts for every course; agents read it first, so it is
// what the body shows when no course is picked.
async function home() {
  const general = await api('/general')
  app.innerHTML = `
    <div class="head">
      <h1>Allgemein</h1>
      ${canWrite ? '<button class="ghost" id="edit">Bearbeiten</button>' : ''}
    </div>
    <div class="md" id="view">${md(general.markdown) || '<span class="muted">Noch leer.</span>'}</div>
    <form class="editor" id="form" hidden>
      <textarea name="markdown" rows="20">${esc(general.markdown)}</textarea>
      <div class="row"><button>Speichern</button></div>
    </form>`

  const edit = document.getElementById('edit')
  if (!edit) return
  const form = document.getElementById('form')
  edit.onclick = () => {
    form.hidden = !form.hidden
    document.getElementById('view').hidden = !form.hidden
    if (!form.hidden) form.elements.markdown.focus()
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    await api('/general', { method: 'PUT', body: { markdown: form.elements.markdown.value } })
    route()
  }
}

// ---------- person ----------

// One markdown document per person: what holds for them and not for everyone.
async function person(username) {
  if (!username) return (location.hash = '#/')
  const user = await api(`/users/${encodeURIComponent(username)}`).catch(() => ({ username, markdown: '', updated_at: '' }))
  app.innerHTML = `
    <div class="head">
      <h1>${esc(user.username || username)}</h1>
      <div class="row">
        <span class="muted small">${user.updated_at ? when(user.updated_at) : 'neu'}</span>
        ${canWrite ? '<button class="ghost" id="edit">Bearbeiten</button>' : ''}
        ${canWrite && user.updated_at ? '<button class="ghost" id="del">Löschen</button>' : ''}
      </div>
    </div>
    <div class="md" id="view">${md(user.markdown) || '<span class="muted">Noch leer.</span>'}</div>
    <form class="editor" id="form" ${user.markdown ? 'hidden' : ''}>
      <textarea name="markdown" rows="20" placeholder="Was für diese Person gilt…">${esc(user.markdown)}</textarea>
      <div class="row"><button>Speichern</button><p class="err"></p></div>
    </form>`

  const form = document.getElementById('form')
  if (!canWrite) return (form.hidden = true)
  const edit = document.getElementById('edit')
  edit.onclick = () => {
    form.hidden = !form.hidden
    document.getElementById('view').hidden = !form.hidden
    if (!form.hidden) form.elements.markdown.focus()
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    try {
      await api(`/users/${encodeURIComponent(username)}`, {
        method: 'PUT',
        body: { markdown: form.elements.markdown.value },
      })
      route()
    } catch (err) {
      form.querySelector('.err').textContent = err.message
    }
  }
  const del = document.getElementById('del')
  if (del) {
    del.onclick = async () => {
      await api(`/users/${encodeURIComponent(username)}`, { method: 'DELETE' })
      location.hash = '#/'
      route()
    }
  }
}

// ---------- search ----------

// Over everything that has text: what was written here, and the originals
// someone has pulled the text out of.
async function search(query) {
  if (!query) return void (app.innerHTML = `<p class="empty">Wonach?</p>`)
  const [hits, modules] = await Promise.all([
    api(`/search?q=${encodeURIComponent(query)}&limit=60`),
    api('/modules'),
  ])
  const name = Object.fromEntries(modules.map((m) => [m.id, m.name]))
  app.innerHTML = `
    <div class="head">
      <h1>${hits.length} Treffer</h1>
      <span class="muted small">${esc(query)}</span>
    </div>
    ${hits.length ? '' : `<p class="empty">Nichts gefunden.
      <span class="muted small">Originale tragen erst Text, wenn ihn jemand geholt hat.</span></p>`}`

  const groups = new Map()
  for (const h of hits) {
    if (!groups.has(h.module_id)) groups.set(h.module_id, [])
    groups.get(h.module_id).push(h)
  }
  for (const [id, list] of groups) {
    const card = document.createElement('div')
    card.className = 'card'
    card.innerHTML = `
      <h2><a href="#/k/${id}">${esc(name[id] || 'Kurs ' + id)}</a> <span class="muted small">${list.length}</span></h2>
      <ul class="hits">${list.map((h) => `
        <li data-file="${h.file_id}">
          ${typeTag({ filename: h.filename, doc_type: h.area })}
          <span class="title">${esc(h.filename)}</span>
          <span class="badge">${esc(h.area)}</span>
          ${h.big ? '<span class="badge big">groß</span>' : ''}
          <span class="snippet muted small">${esc(h.snippet)}</span>
        </li>`).join('')}</ul>`
    app.append(card)
  }
  for (const li of app.querySelectorAll('.hits li')) {
    li.onclick = async () => openFile(await api(`/files/${li.dataset.file}`))
  }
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

async function course(id, tab, sub) {
  const m = await api(`/modules/${id}`)
  const base = `#/k/${id}`
  const tabs = [['original', 'Original'], ['verarbeitet', 'Verarbeitet'], ['info', 'Info']]
  app.innerHTML = `
    <div class="head">
      <div>
        <h1>${esc(m.name)}</h1>
        <span class="muted small">${esc([m.shortname, m.semester].filter(Boolean).join(' · '))}</span>
      </div>
      <div class="row">
        ${canWrite ? `<a class="btn ghost" href="/api/modules/${id}/zip" download>Alles als ZIP</a>` : ''}
        ${canWrite ? `<button class="ghost" id="aside">${m.archived ? 'Zurückholen' : 'Beiseite legen'}</button>` : ''}
      </div>
    </div>
    <nav class="tabs">${tabs.map(([k, t]) =>
      `<a href="${base}/${k}" class="${k === tab ? 'on' : ''}">${t}</a>`).join('')}</nav>
    <section id="content"></section>`

  const put = document.getElementById('aside')
  if (put) {
    put.onclick = async () => {
      await api(`/modules/${id}/archived`, { method: 'PUT', body: { archived: !m.archived } })
      route()
    }
  }

  const content = document.getElementById('content')
  if (tab === 'original') {
    const extras = sub === 'extras'
    content.innerHTML = pills(`${base}/original`, [['', 'Dateien'], ['extras', 'Extras']], extras ? 'extras' : '')
    if (extras && canWrite) uploader(content, id, 'own', 'old_exam')
    const files = extras
      ? (await api(`/modules/${id}/files?area=own`)).filter((f) => f.kind === 'old_exam')
      : await api(`/modules/${id}/files?area=original`)
    fileList(content, files)
  }

  if (tab === 'verarbeitet') {
    const area = PROCESSED.some(([k]) => k === sub) ? sub : 'exercises'
    content.innerHTML = pills(`${base}/verarbeitet`, PROCESSED, area)
    if (canWrite) uploader(content, id, area)
    fileList(content, await api(`/modules/${id}/files?area=${area}`))
  }

  if (tab === 'info') {
    const own = await api(`/modules/${id}/files?area=own`)
    const label = Object.fromEntries(INFO_KINDS)
    content.innerHTML = `
      ${m.description_md ? `<div class="card md">${md(m.description_md)}</div>` : ''}
      ${canWrite ? '<button id="new">Neue Info</button>' : ''}`
    const add = document.getElementById('new')
    if (add) add.onclick = () => edit(null, id)
    fileList(content, own.filter((f) => label[f.kind]), (f) => label[f.kind])
  }
}

// The upload sits at the end of the pill row and goes into the shown area.
function uploader(el, moduleId, area, kind = '') {
  el.querySelector('.pills').insertAdjacentHTML('beforeend',
    `<label class="upload">Datei hinzufügen<input type="file" multiple hidden></label>`)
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
      ${typeTag(f)}
      <span class="title">${esc(f.title || f.filename)}</span>
      ${f.big ? '<span class="badge big">groß</span>' : ''}
      <span class="muted small">${esc(meta(f))}</span>
      <a class="dl" href="/api/files/${f.id}/raw" download="${esc(f.filename)}">Download</a>`
    li.onclick = (e) => e.target.closest('.dl') || openFile(f)
    ul.append(li)
  }
  el.append(ul)
}

// ---------- viewer ----------

const viewer = document.getElementById('viewer')
const vbody = document.getElementById('viewer-body')
const dl = document.getElementById('viewer-download')
const editBtn = document.getElementById('viewer-edit')
document.getElementById('viewer-close').onclick = () => viewer.close()
viewer.addEventListener('close', () => (vbody.innerHTML = ''))

async function openFile(f) {
  const url = `/api/files/${f.id}/raw`
  document.getElementById('viewer-title').textContent = f.title || f.filename
  dl.hidden = false
  dl.href = url
  dl.download = f.filename
  // Everything written as markdown outside the Moodle originals can be edited.
  editBtn.hidden = !(canWrite && f.doc_type === 'markdown' && f.area !== 'original')
  editBtn.onclick = () => edit(f, f.module_id)
  vbody.innerHTML = '<p class="empty">Lädt…</p>'
  if (!viewer.open) viewer.showModal()

  if (f.doc_type === 'pdf') {
    vbody.innerHTML = `<iframe src="${url}"></iframe>`
  } else if (f.doc_type === 'image') {
    vbody.innerHTML = `<img src="${url}" alt="">`
  } else if (f.doc_type === 'markdown') {
    vbody.innerHTML = `<div class="md">${md(await raw(f.id))}</div>`
  } else if (f.doc_type === 'text') {
    vbody.innerHTML = `<pre>${esc(await raw(f.id))}</pre>`
  } else if (f.has_text) {
    vbody.innerHTML = `<pre>${esc((await api(`/files/${f.id}/text`)).text)}</pre>`
  } else {
    noPreview(f, url)
  }
}

// An original carries no text until someone asks for it; the text then lands in
// Zusammenfassungen, derived from this file.
function noPreview(f, url) {
  vbody.innerHTML = `
    <p class="empty">Keine Vorschau.
      <a href="${url}" download="${esc(f.filename)}">Herunterladen</a>
      ${canWrite ? '<br><br><button id="extract">Text holen</button>' : ''}
    </p>`
  const button = document.getElementById('extract')
  if (!button) return
  button.onclick = async () => {
    button.disabled = true
    button.textContent = 'Holt…'
    try {
      vbody.innerHTML = `<pre>${esc((await api(`/files/${f.id}/extract`, { method: 'POST' })).text)}</pre>`
    } catch (err) {
      vbody.innerHTML = `<p class="err">${esc(err.message)}</p>`
    }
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
        <button>Speichern</button>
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

// ---------- login ----------

function login() {
  app.innerHTML = `
    <div class="login">
      <form>
        <input type="password" name="password" placeholder="Passwort" autofocus required>
        <button>Anmelden</button>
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

// ---------- settings ----------

async function settings() {
  // Reading is open; the settings hold the token, so they need the login.
  if (!canWrite) return login()
  const [moodle, sync, mcp, limits, logs, stats] = await Promise.all([
    api('/moodle'), api('/sync'), api('/mcp'), api('/settings'), api('/logs?limit=30'), api('/stats'),
  ])
  const cmd = `claude mcp add --transport http noodle ${location.origin}/mcp --header "Authorization: Bearer ${mcp.token}"`
  // Claude Code rules: reading tools run unasked, writing tools always ask.
  const rules = JSON.stringify({
    permissions: {
      allow: mcp.read_tools.map((t) => `mcp__noodle__${t}`),
      ask: mcp.write_tools.map((t) => `mcp__noodle__${t}`),
    },
  }, null, 2)

  app.innerHTML = `
    <div class="head">
      <h1>Einstellungen</h1>
      <button class="ghost" id="logout">Abmelden</button>
    </div>

    <div class="card">
      <h2><span class="dot ${moodle.connected ? 'ok' : moodle.configured ? 'bad' : ''}"></span>Moodle</h2>
      <form class="grid" id="moodle">
        <input name="base_url" placeholder="Moodle URL" value="${esc(moodle.base_url || 'https://elearning.dhbw-ravensburg.de/')}" required>
        <input name="username" type="password" placeholder="Benutzername" autocomplete="off" required>
        <input name="password" type="password" placeholder="Passwort" autocomplete="current-password" required>
        <div class="row"><button>Speichern</button><button class="ghost" type="button" id="check">Prüfen</button></div>
      </form>
      <p class="err">${esc(moodle.last_error)}</p>
      <ul class="checks" id="checks" hidden></ul>
    </div>

    <div class="card">
      <h2><span class="dot ${sync.error ? 'bad' : 'ok'}"></span>Sync</h2>
      <p class="muted small" id="sync-status"></p>
      <div class="row">
        <button id="sync-now">Jetzt synchronisieren</button>
        ${sync.error ? '<button class="ghost" id="dismiss">Fehler ausblenden</button>' : ''}
        <form class="row" id="limits">
          <label class="muted small">alle <input name="sync_interval_minutes" type="number" min="1"
            value="${limits.sync_interval_minutes}" style="width:4.5rem"> min</label>
          <label class="muted small">groß ab <input name="max_file_mb" type="number" min="0"
            value="${limits.max_file_mb}" style="width:4.5rem"> MB</label>
          <button class="ghost">Übernehmen</button>
        </form>
      </div>
    </div>

    <div class="card">
      <h2>MCP</h2>
      <div class="copy"><code>${esc(cmd)}</code><button class="ghost" data-copy="${esc(cmd)}">Kopieren</button></div>
      <p class="muted small">Lesen ohne Nachfrage, Schreiben immer mit – in <code>.claude/settings.json</code>:</p>
      <div class="copy"><pre>${esc(rules)}</pre><button class="ghost" data-copy="${esc(rules)}">Kopieren</button></div>
    </div>

    <div class="card">
      <h2>Zugriffe <span class="muted small">seit ${when(stats.since)}</span></h2>
      <p class="muted small">
        ${stats.mcp_calls} MCP-Aufrufe · ${stats.visitors_today} Besucher heute ·
        ${stats.hits_today} Seitenaufrufe heute
      </p>
      <table class="stats">${stats.tools.map((t) => `
        <tr><td class="small">${esc(t.tool)}</td>
            <td class="small" style="text-align:right">${t.calls}</td>
            <td class="muted small">${when(t.last_at)}</td></tr>`).join('')}
      </table>
      ${stats.days.length ? `<p class="muted small">${stats.days.map((d) =>
        `${d.day.slice(5)}: ${d.visitors}/${d.hits}`).join(' · ')}</p>` : ''}
    </div>

    <details class="card log">
      <summary>Log <span class="muted small">${logs.length}</span></summary>
      <table>${logs.map((l) => `
        <tr><td class="muted small">${when(l.at)}</td>
            <td class="small ${l.level === 'error' ? 'bad' : l.level === 'warn' ? 'warn' : 'muted'}">${esc(l.level)}</td>
            <td class="small">${esc(l.message)}</td>
            <td class="muted small">${esc(l.detail || '')}</td></tr>`).join('')}
      </table>
    </details>`

  const form = document.getElementById('moodle')
  form.onsubmit = async (e) => {
    e.preventDefault()
    const button = form.querySelector('button')
    button.disabled = true
    try {
      await api('/moodle', { method: 'PUT', body: Object.fromEntries(new FormData(form)) })
      route()
    } catch (err) {
      form.parentElement.querySelector('.err').textContent = err.message
      button.disabled = false
    }
  }

  // Which part of the connection works, step by step.
  const check = document.getElementById('check')
  check.onclick = async () => {
    const list = document.getElementById('checks')
    check.disabled = true
    list.hidden = false
    list.innerHTML = '<li class="muted small">Prüft…</li>'
    const typed = Object.fromEntries(new FormData(form))
    const { checks } = await api('/moodle/check', {
      method: 'POST',
      body: typed.username && typed.password ? typed : {},
    })
    list.innerHTML = checks.map((c) => `
      <li><span class="${c.ok ? 'ok' : 'bad'}">${c.ok ? '✓' : '✗'}</span>
        ${esc(c.name)} <span class="muted small">${esc(c.detail || '')}</span></li>`).join('')
    check.disabled = false
  }

  document.getElementById('sync-now').onclick = async () => {
    await api('/sync', { method: 'POST' }).catch(() => {})
    showSync(await api('/sync'))
  }
  const dismiss = document.getElementById('dismiss')
  if (dismiss) {
    dismiss.onclick = async () => {
      await api('/sync/error/dismiss', { method: 'POST' })
      route()
    }
  }
  document.getElementById('limits').onsubmit = async (e) => {
    e.preventDefault()
    const data = Object.fromEntries(new FormData(e.target))
    await api('/settings', {
      method: 'PUT',
      body: {
        sync_interval_minutes: Number(data.sync_interval_minutes),
        max_file_mb: Number(data.max_file_mb),
      },
    })
    route()
  }

  for (const b of app.querySelectorAll('[data-copy]')) {
    b.onclick = async () => {
      await navigator.clipboard.writeText(b.dataset.copy)
      b.textContent = '✓'
      setTimeout(() => (b.textContent = 'Kopieren'), 1200)
    }
  }

  document.getElementById('logout').onclick = async () => {
    await api('/logout', { method: 'POST' })
    login()
  }

  showSync(sync)
  timer = setInterval(async () => showSync(await api('/sync')), 3000)
}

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
