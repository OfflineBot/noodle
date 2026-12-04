// noodle frontend: plain JS, hash routing, no build step.
const app = document.getElementById('app')
const side = document.getElementById('side')
let timer = null

// The password is the whole door now: without it nothing is readable either.
// What the session reports is still asked rather than assumed, so the controls
// that change something only appear when the API says they may.
let canWrite = false

const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
const md = (text) => DOMPurify.sanitize(marked.parse(text || ''))
const size = (b) => (b > 1e6 ? (b / 1e6).toFixed(1) + ' MB' : Math.max(1, Math.round(b / 1e3)) + ' KB')

// The backend sends UTC as "YYYY-MM-DD HH:MM:SS" without a zone.
const when = (s) =>
  s ? new Date(/[Z+]/.test(s) ? s : s.replace(' ', 'T') + 'Z').toLocaleString('en-GB', { dateStyle: 'short', timeStyle: 'short' }) : '–'

// Course names come prefixed with their programme code; the sidebar has no room
// for it and every course carries the same one.
const short = (name) => String(name).replace(/^[A-Z]{2,}\d*\s*[-–]\s*/, '')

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

const rawText = (id) => fetch(`/api/files/${id}/raw`).then((r) => r.text())

// Asking first, with one line on what it means.
const asker = document.getElementById('ask')
function ask(title, detail, confirm) {
  document.getElementById('ask-title').textContent = title
  document.getElementById('ask-detail').textContent = detail
  const yes = document.getElementById('ask-yes')
  yes.textContent = confirm
  asker.showModal()
  return new Promise((resolve) => {
    const done = (answer) => {
      asker.close()
      resolve(answer)
    }
    yes.onclick = () => done(true)
    document.getElementById('ask-no').onclick = () => done(false)
    asker.onclose = () => resolve(false)
  })
}

async function copy(button, value) {
  await navigator.clipboard.writeText(value)
  const was = button.textContent
  button.textContent = 'Copied'
  setTimeout(() => (button.textContent = was), 1200)
}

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
  const ext = (String(file.filename).split('.').pop() || '').toLowerCase()
  const known = ext.length <= 5 && /^[a-z0-9]+$/.test(ext) ? ext : ''
  const kind = KINDS.find(([, list]) => list.includes(known))?.[0] || BY_DOCTYPE[file.doc_type] || ''
  const label = known || file.doc_type || 'file'
  return `<span class="type ${kind ? 't-' + kind : ''}">${esc(label.slice(0, 5))}</span>`
}

// ---------- routing ----------

async function route() {
  clearInterval(timer)
  const [page, id, tab, sub] = location.hash.replace(/^#\/?/, '').split('/')
  try {
    canWrite = (await api('/session')).write
    document.querySelector('#find input').value = page === 's' ? decodeURIComponent(id || '') : ''
    await sidebar(page, id, tab, sub)
    app.scrollTop = 0
    if (page === 'k') await course(id, tab || 'original', sub)
    else if (page === 's') await search(decodeURIComponent(id || ''))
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

async function sidebar(page, id, tab, sub) {
  const modules = await api('/modules')
  // What is in use: courses Moodle still runs and that are not archived. The
  // archived ones live in the settings, so this list stays short.
  const open = modules.filter((m) => m.active && !m.archived)

  // Looking at the info of one course and clicking the next means wanting its
  // info, not its originals: the place one is in stays.
  const keep = page === 'k' && tab ? `/${tab}${sub ? '/' + sub : ''}` : ''

  const item = (m) => `
    <a class="item ${page === 'k' && String(m.id) === id ? 'on' : ''}" href="#/k/${m.id}${keep}" title="${esc(m.name)}">
      <span class="name">${esc(short(m.name))}</span>
      <span>${m.file_count}</span>
    </a>`

  side.innerHTML = `
    <a class="item general ${page ? '' : 'on'}" href="#/">
      <span class="name">General information</span>
    </a>
    <div class="group">Courses <span>${open.length}</span></div>
    ${open.map(item).join('')}`
  showSideSync()
}

async function showSideSync() {
  const el = document.getElementById('side-sync')
  const s = await api('/sync').catch(() => null)
  if (!el || !s) return
  el.textContent = s.running ? 'syncing…' : `synced ${when(s.last_run?.finished_at || s.last_run?.started_at)}`
}

// ---------- home ----------

// What counts for every course, and the first thing an agent reads.
async function home() {
  const general = await api('/general')
  app.innerHTML = `
    <div class="head">
      <h1>General</h1>
      ${canWrite ? '<button class="ghost" id="edit">Edit</button>' : ''}
    </div>
    ${general.markdown ? `<div class="md" id="view">${md(general.markdown)}</div>` : ''}
    <form class="editor" id="form" hidden>
      <div class="editor-bar">
        <button>Save</button>
        <button class="ghost" type="button" id="cancel">Cancel</button>
        <span class="muted small">Exam phase, dates, priorities - what holds for every course.</span>
      </div>
      <textarea name="markdown">${esc(general.markdown)}</textarea>
    </form>`

  const edit = document.getElementById('edit')
  if (!edit) return
  const form = document.getElementById('form')
  const view = document.getElementById('view')
  const show = (editing) => {
    form.hidden = !editing
    if (view) view.hidden = editing
    edit.textContent = editing ? 'Reading' : 'Edit'
    if (editing) form.elements.markdown.focus()
  }
  if (!general.markdown) show(true)
  edit.onclick = () => show(form.hidden)
  document.getElementById('cancel').onclick = () => {
    form.elements.markdown.value = general.markdown
    show(false)
  }
  form.elements.markdown.onkeydown = (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault()
      form.requestSubmit()
    }
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    await api('/general', { method: 'PUT', body: { markdown: form.elements.markdown.value } })
    route()
  }
}

// ---------- search ----------

// Two kinds of hit: a name one remembers, and a word one read somewhere. Both
// are shown, apart, because they answer different questions.
async function search(query) {
  if (!query) {
    app.innerHTML = `<div class="head"><h1>Search</h1></div>
      <p class="empty">File names, course names, and the text of everything that has text.</p>`
    return
  }
  const hits = await api(`/search?q=${encodeURIComponent(query)}&limit=60`)
  const names = hits.filter((h) => h.match === 'name')
  const texts = hits.filter((h) => h.match === 'text')

  app.innerHTML = `
    <div class="head">
      <h1>${hits.length} ${hits.length === 1 ? 'hit' : 'hits'}</h1>
      <span class="muted small">${esc(query)}</span>
    </div>
    ${hits.length ? '' : `<p class="empty">Nothing found.
      <span class="muted small">Searched the names and the text that exists. An original
      carries no text until it is pulled out.</span></p>`}`

  const section = (title, list) => {
    if (!list.length) return
    const card = document.createElement('div')
    card.className = 'card'
    card.innerHTML = `<h2>${title} <span class="muted small">${list.length}</span></h2>
      <ul class="hits">${list.map((h) => `
        <li data-file="${h.file_id}">
          ${typeTag({ filename: h.filename })}
          <span class="title">${esc(h.title || h.filename)}</span>
          <a class="where" href="#/k/${h.module_id}">${esc(short(h.module))}</a>
          <span class="badge">${esc(h.area)}</span>
          ${h.big ? '<span class="badge big">big</span>' : ''}
          ${h.snippet ? `<span class="snippet muted small">${esc(h.snippet)}</span>` : ''}
        </li>`).join('')}</ul>`
    app.append(card)
  }
  section('Files', names)
  section('In the text', texts)

  for (const li of app.querySelectorAll('.hits li')) {
    li.onclick = async (e) => {
      if (e.target.closest('.where')) return
      openFile(await api(`/files/${li.dataset.file}`))
    }
  }
}

// ---------- course ----------

const PROCESSED = [
  ['exercises', 'Exercises'],
  ['ai', 'Summaries'],
  ['exams', 'Practice exams'],
]
const INFO_KINDS = [
  ['note', 'Note'],
  ['email', 'Mail'],
]
const KIND_LABEL = { ...Object.fromEntries(INFO_KINDS), prof_hints: 'Exam', old_exam: 'Old exam' }

async function course(id, tab, sub) {
  const [m, areas] = await Promise.all([api(`/modules/${id}`), api(`/modules/${id}/areas`)])
  const base = `#/k/${id}`
  const count = Object.fromEntries(areas.map((a) => [a.key, a.count]))
  // Three places, one line, each with how much is in it.
  const tabs = [
    ['original', 'Original', count.original || 0],
    ['processed', 'Processed', (count.exercises || 0) + (count.ai || 0) + (count.exams || 0)],
    ['info', 'Info', count.own || 0],
  ]
  app.innerHTML = `
    <div class="head">
      <div>
        <h1>${esc(short(m.name))}</h1>
        <span class="muted small">${esc([m.shortname, m.semester].filter(Boolean).join(' · '))}</span>
      </div>
      <div class="row">
        ${canWrite ? `<a class="btn ghost" href="/api/modules/${id}/zip" download>ZIP</a>` : ''}
        ${canWrite ? `<button class="ghost" id="archive">${m.archived ? 'Unarchive' : 'Archive'}</button>` : ''}
      </div>
    </div>
    <nav class="segments">${tabs.map(([k, t, n]) => `
      <a href="${base}/${k}" class="${k === tab ? 'on' : ''}">${t}<span class="count">${n}</span></a>`).join('')}</nav>
    <section id="content"></section>`

  const archive = document.getElementById('archive')
  if (archive) {
    archive.onclick = async () => {
      if (!m.archived && !(await ask(
        `Archive ${short(m.name)}?`,
        'It keeps every file and keeps syncing, it only moves out of the course list into Archived.',
        'Archive'))) return
      await api(`/modules/${id}/archived`, { method: 'PUT', body: { archived: !m.archived } })
      route()
    }
  }

  const content = document.getElementById('content')
  if (tab === 'original') {
    const extras = sub === 'extras'
    content.innerHTML = pills(`${base}/original`, [['', 'Files'], ['extras', 'Extras']], extras ? 'extras' : '')
    if (extras && canWrite) uploader(content, id, 'own', 'old_exam')
    const files = extras
      ? (await api(`/modules/${id}/files?area=own`)).filter((f) => f.kind === 'old_exam')
      : await api(`/modules/${id}/files?area=original`)
    fileList(content, files)
  }

  if (tab === 'processed') {
    const area = PROCESSED.some(([k]) => k === sub) ? sub : 'exercises'
    content.innerHTML = pills(`${base}/processed`, PROCESSED, area)
    if (canWrite) uploader(content, id, area)
    fileList(content, await api(`/modules/${id}/files?area=${area}`))
  }

  if (tab === 'info') {
    const own = await api(`/modules/${id}/files?area=own`)
    content.innerHTML = `
      ${m.description_md ? `<div class="card md">${md(m.description_md)}</div>` : ''}
      ${canWrite ? '<button id="new">New note</button>' : ''}`
    const add = document.getElementById('new')
    if (add) add.onclick = () => edit(null, id)
    // The exam information first, then the notes and mails. Old exams belong to
    // the originals, not here.
    const info = own.filter((f) => f.kind !== 'old_exam')
      .sort((a, b) => (a.kind === 'prof_hints' ? -1 : b.kind === 'prof_hints' ? 1 : 0))
    fileList(content, info, (f) => KIND_LABEL[f.kind] || f.kind)
  }
}

// The upload sits at the end of the pill row and goes into the shown area.
function uploader(el, moduleId, area, kind = '') {
  el.querySelector('.pills').insertAdjacentHTML('beforeend',
    `<label class="upload">Add file<input type="file" multiple hidden></label>`)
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
    el.insertAdjacentHTML('beforeend', `<p class="empty">Nothing here.</p>`)
    return
  }
  const ul = document.createElement('ul')
  ul.className = 'files'
  for (const f of files) {
    const li = document.createElement('li')
    li.innerHTML = `
      ${typeTag(f)}
      <span class="title">${esc(f.title || f.filename)}</span>
      ${f.big ? '<span class="badge big">big</span>' : ''}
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
const delBtn = document.getElementById('viewer-delete')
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
  // An original belongs to the sync and would come back with the next run; what
  // was written or uploaded here can go.
  delBtn.hidden = !(canWrite && f.area !== 'original')
  delBtn.onclick = async () => {
    if (!(await ask(`Delete ${f.title || f.filename}?`,
      'The file and its text are gone for good. The originals it came from stay.',
      'Delete'))) return
    await api(`/files/${f.id}`, { method: 'DELETE' })
    viewer.close()
    route()
  }
  vbody.innerHTML = '<p class="empty">Loading…</p>'
  if (!viewer.open) viewer.showModal()

  if (f.doc_type === 'pdf') {
    vbody.innerHTML = `<iframe src="${url}"></iframe>`
  } else if (f.doc_type === 'image') {
    vbody.innerHTML = `<img src="${url}" alt="">`
  } else if (f.doc_type === 'markdown') {
    vbody.innerHTML = `<div class="md">${md(await rawText(f.id))}</div>`
  } else if (f.doc_type === 'text') {
    vbody.innerHTML = `<pre>${esc(await rawText(f.id))}</pre>`
  } else if (f.has_text) {
    vbody.innerHTML = `<pre>${esc((await api(`/files/${f.id}/text`)).text)}</pre>`
  } else {
    noPreview(f, url)
  }
}

// An original carries no text until someone asks for it; the text then lands in
// Summaries, derived from this file.
function noPreview(f, url) {
  vbody.innerHTML = `
    <p class="empty">No preview.
      <a href="${url}" download="${esc(f.filename)}">Download</a>
      ${canWrite ? '<br><br><button id="extract">Pull the text out</button>' : ''}
    </p>`
  const button = document.getElementById('extract')
  if (!button) return
  button.onclick = () => pullText(f, '')
}

async function pullText(f, password) {
  vbody.innerHTML = '<p class="empty">Working…</p>'
  try {
    const body = password ? { password } : undefined
    vbody.innerHTML = `<pre>${esc((await api(`/files/${f.id}/extract`, { method: 'POST', body })).text)}</pre>`
  } catch (err) {
    if (/password protected/i.test(err.message)) return askPDFPassword(f, password !== '')
    vbody.innerHTML = `<p class="err">${esc(err.message)}</p>`
  }
}

// A locked pdf is the one file that needs a word from the reader. It is asked
// for when the extractor says so, used for that one call and kept nowhere.
function askPDFPassword(f, again) {
  vbody.innerHTML = `
    <form class="pdf-pw">
      <p class="muted small">${again ? 'That was not it.' : 'This pdf is locked.'}
        The password is often written on the course page in Moodle.</p>
      <input type="password" name="password" placeholder="PDF password" autofocus required>
      <button>Read it</button>
    </form>`
  const form = vbody.querySelector('form')
  form.onsubmit = (e) => {
    e.preventDefault()
    pullText(f, form.password.value)
  }
}

// Minimal markdown editor; f = null creates a new note.
async function edit(f, moduleId) {
  const body = f ? (await api(`/files/${f.id}/body`)).body_md : ''
  document.getElementById('viewer-title').textContent = f ? 'Edit' : 'New note'
  dl.hidden = editBtn.hidden = delBtn.hidden = true
  vbody.innerHTML = `
    <form class="editor">
      <div class="editor-bar">
        <button>Save</button>
        <button class="ghost" type="button" data-cancel>Cancel</button>
        <input name="title" placeholder="Title" required>
        ${f ? '' : `<select name="kind">${INFO_KINDS.map(([k, t]) => `<option value="${k}">${t}</option>`).join('')}</select>`}
      </div>
      <p class="err"></p>
      <textarea name="body_md" placeholder="Markdown…"></textarea>
    </form>`
  const form = vbody.querySelector('form')
  form.querySelector('[data-cancel]').onclick = () => viewer.close()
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

// Nothing is readable without the password, so this is the door and not just
// the way to the editing controls: the sidebar goes with it.
function login() {
  side.innerHTML = ''
  document.getElementById('side-sync').textContent = ''
  app.innerHTML = `
    <div class="login">
      <form>
        <input type="password" name="password" placeholder="Password" autofocus required>
        <button>Sign in</button>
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
      form.querySelector('.err').textContent = 'Wrong password'
    }
  }
}

// ---------- settings ----------

// What the reader opened stays open across a re-render of the page.
const opened = new Set(['moodle', 'sync'])

function foldable(key, title, count, body) {
  return `<details class="card" data-fold="${key}" ${opened.has(key) ? 'open' : ''}>
    <summary><h2>${title}${count === undefined ? '' : ` <span class="muted small">${count}</span>`}</h2></summary>
    ${body}
  </details>`
}

async function settings() {
  if (!canWrite) return login()
  const [moodle, sync, mcp, limits, people, logs, stats, modules] = await Promise.all([
    api('/moodle'), api('/sync'), api('/mcp'), api('/settings'),
    api('/users'), api('/logs?limit=30'), api('/stats'), api('/modules'),
  ])
  // Everything that is not in the sidebar: put aside by hand, or ended by
  // Moodle. Without the second half, a course Moodle has finished stood in no
  // list at all and was reachable only by its address.
  const archived = modules.filter((m) => m.archived || !m.active)
  const cmd = `claude mcp add --transport http noodle ${location.origin}/mcp --header "Authorization: Bearer ${mcp.token}"`
  // The same address without the token: enough to read everything, not enough
  // to change anything.
  const reading = `claude mcp add --transport http noodle ${location.origin}/mcp`
  // The desktop app reads a config file and speaks plain http through mcp-remote.
  const desktop = JSON.stringify({
    mcpServers: {
      noodle: {
        command: 'npx',
        args: ['-y', 'mcp-remote', `${location.origin}/mcp`, '--header', `Authorization: Bearer ${mcp.token}`],
      },
    },
  }, null, 2)
  // Claude Code rules, in two flavours: asked for every write, or allowed once
  // and never asked again.
  const tool = (t) => `mcp__noodle__${t}`
  const rules = JSON.stringify({
    permissions: {
      allow: mcp.read_tools.map(tool),
      ask: mcp.write_tools.map(tool),
    },
  }, null, 2)
  const trusting = JSON.stringify({
    permissions: {
      allow: [...mcp.read_tools, ...mcp.write_tools].map(tool),
      ask: [tool('delete_file'), tool('delete_module'), tool('delete_user')],
    },
  }, null, 2)

  app.innerHTML = `
    <div class="head">
      <h1>Settings</h1>
      <button class="ghost" id="logout">Sign out</button>
    </div>

    ${foldable('moodle', `<span class="dot ${moodle.connected ? 'ok' : moodle.configured ? 'bad' : ''}"></span>Moodle`, undefined, `
      <form class="grid" id="moodle">
        <input name="base_url" placeholder="Moodle url" value="${esc(moodle.base_url || 'https://elearning.dhbw-ravensburg.de/')}" required>
        <input name="username" type="password" placeholder="Username" autocomplete="off" required>
        <input name="password" type="password" placeholder="Password" autocomplete="current-password" required>
        <div class="row"><button>Save</button><button class="ghost" type="button" id="check">Check</button></div>
      </form>
      <p class="err">${esc(moodle.last_error)}</p>
      <ul class="checks" id="checks" hidden></ul>`)}

    ${foldable('sync', `<span class="dot ${sync.error ? 'bad' : 'ok'}"></span>Sync`, undefined, `
      <p class="muted small" id="sync-status"></p>
      <p class="err small" id="sync-note"></p>
      <div class="row">
        <button id="sync-now">Sync now</button>
        ${sync.error ? '<button class="ghost" id="dismiss">Dismiss the error</button>' : ''}
        <form class="row" id="limits">
          <label class="muted small">every <input name="sync_interval_minutes" type="number"
            min="${limits.min_interval_minutes}" step="5"
            value="${limits.sync_interval_minutes}" style="width:4.5rem"> min</label>
          <label class="muted small">big from <input name="max_file_mb" type="number" min="0"
            value="${limits.max_file_mb}" style="width:4.5rem"> MB</label>
          <button class="ghost">Apply</button>
        </form>
      </div>`)}

    ${foldable('people', 'AddOns', people.length, `
      <ul class="people">${people.map((p) => `
        <li>
          <button class="link" data-person="${esc(p.username)}">${esc(p.username)}</button>
          <span class="muted small">${Math.round(p.chars / 100) / 10}k · ${when(p.updated_at)}</span>
          <span class="spacer"></span>
          <button class="link" data-drop="${esc(p.username)}">Remove</button>
        </li>`).join('')}
      </ul>
      <form class="row" id="new-person">
        <input name="username" placeholder="Name" required>
        <button class="ghost">Add</button>
      </form>
      <p class="muted small">One markdown document each, for what holds for that one only.
        Add as many AddOns as you like; the password belongs to the instance, not to them.</p>`)}

    ${foldable('archive', 'Archived and past courses', archived.length, `
      ${archived.length ? `<ul class="people">${archived.map((m) => `
        <li>
          <a href="#/k/${m.id}">${esc(short(m.name))}</a>
          <span class="muted small">${m.file_count} files${m.active ? '' : ' · ended'}</span>
          <span class="spacer"></span>
          ${m.archived ? `<button class="link" data-unarchive="${m.id}">Unarchive</button>` : ''}
        </li>`).join('')}</ul>`
        : '<p class="muted small">None. Archiving a course keeps every file and keeps it syncing, it only takes it out of the course list.</p>'}
      <p class="muted small">A course Moodle has ended keeps everything it had; it is not pulled again.</p>`)}

    ${foldable('transfer', 'Transfer', undefined, `
      <p class="muted small">Everything made here - prepared files, notes, AddOns, the general
        document - as one archive. The originals stay behind: the other side pulls those from
        the same Moodle.</p>
      <div class="row">
        <a class="btn" href="/api/export" download>Export</a>
        <label class="btn ghost">Import<input type="file" id="import" accept=".zip" hidden></label>
      </div>
      <p class="muted small" id="import-note"></p>`)}

    ${foldable('mcp', 'MCP', undefined, `
      <div class="copy"><code>${esc(cmd)}</code><button class="ghost" data-copy="cmd">Copy</button></div>
      <p class="muted small">To share with someone who may only read – no token, so writing stays
        shut until an agent hands the token to <code>approve_writing</code>, which opens it for
        four hours:</p>
      <div class="copy"><code>${esc(reading)}</code><button class="ghost" data-copy="reading">Copy</button></div>
      <p class="muted small">Reading runs unasked, writing always asks – in <code>.claude/settings.json</code>:</p>
      <div class="copy"><pre>${esc(rules)}</pre><button class="ghost" data-copy="rules">Copy</button></div>
      <p class="muted small">Or approve writing once and for all – deleting still asks:</p>
      <div class="copy"><pre>${esc(trusting)}</pre><button class="ghost" data-copy="trusting">Copy</button></div>
      <p class="muted small">Desktop app – <code>claude_desktop_config.json</code>:</p>
      <div class="copy"><pre>${esc(desktop)}</pre><button class="ghost" data-copy="desktop">Copy</button></div>`)}

    ${foldable('usage', 'Usage', undefined, `
      <p class="muted small">
        ${stats.mcp_calls} MCP calls · ${stats.visitors} visitors · ${stats.hits} requests
      </p>
      <table class="stats">${(stats.tools || []).map((t) => `
        <tr><td class="small">${esc(t.tool)}</td>
            <td class="small" style="text-align:right">${t.calls}</td>
            <td class="muted small">${when(t.last_at)}</td></tr>`).join('')}
      </table>`)}

    ${foldable('log', 'Log', logs.length, `
      <table class="log">${logs.map((l) => `
        <tr><td class="muted small">${when(l.at)}</td>
            <td class="small ${l.level === 'error' ? 'bad' : l.level === 'warn' ? 'warn' : 'muted'}">${esc(l.level)}</td>
            <td class="small">${esc(l.message)}</td>
            <td class="muted small">${esc(l.detail || '')}</td></tr>`).join('')}
      </table>`)}`

  for (const fold of app.querySelectorAll('[data-fold]')) {
    fold.ontoggle = () => (fold.open ? opened.add(fold.dataset.fold) : opened.delete(fold.dataset.fold))
  }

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
    list.innerHTML = '<li class="muted small">Checking…</li>'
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
    // A refused run has a reason - one is running, or the last one just ran -
    // and swallowing it leaves a button that seems to do nothing.
    const note = document.getElementById('sync-note')
    note.textContent = ''
    try {
      await api('/sync', { method: 'POST' })
    } catch (err) {
      note.textContent = err.message
    }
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

  for (const b of app.querySelectorAll('[data-unarchive]')) {
    b.onclick = async () => {
      await api(`/modules/${b.dataset.unarchive}/archived`, { method: 'PUT', body: { archived: false } })
      route()
    }
  }

  // One document per person, edited in the same dialog as everything else.
  for (const b of app.querySelectorAll('[data-person]')) b.onclick = () => editPerson(b.dataset.person)
  for (const b of app.querySelectorAll('[data-drop]')) {
    b.onclick = async () => {
      if (!(await ask(`Remove ${b.dataset.drop}?`,
        'Their document goes with them. The course material is not touched.', 'Remove'))) return
      await api(`/users/${encodeURIComponent(b.dataset.drop)}`, { method: 'DELETE' })
      route()
    }
  }
  document.getElementById('new-person').onsubmit = (e) => {
    e.preventDefault()
    const name = e.target.username.value.trim()
    if (name) editPerson(name)
  }

  // Importing merges: a course is matched by its Moodle id, a file by its name.
  const picker = document.getElementById('import')
  picker.onchange = async () => {
    const note = document.getElementById('import-note')
    if (!picker.files.length) return
    note.textContent = 'Reading…'
    const form = new FormData()
    form.append('file', picker.files[0])
    const res = await fetch('/api/import', { method: 'POST', body: form })
    const out = await res.json().catch(() => ({}))
    if (!res.ok) {
      note.textContent = out.error || res.statusText
      return
    }
    note.textContent = `${out.modules} courses · ${out.added} added · ${out.updated} updated` +
      ` · ${out.skipped} skipped · ${out.users} AddOns`
  }

  const snippets = { cmd, reading, rules, trusting, desktop }
  for (const b of app.querySelectorAll('[data-copy]')) {
    b.onclick = () => copy(b, snippets[b.dataset.copy])
  }

  document.getElementById('logout').onclick = async () => {
    await api('/logout', { method: 'POST' })
    login()
  }

  showSync(sync)
  timer = setInterval(async () => showSync(await api('/sync')), 3000)
}

// A person's document: the save button sits at the top, so it is there however
// long the text gets.
async function editPerson(username) {
  const person = await api(`/users/${encodeURIComponent(username)}`)
    .catch(() => ({ username, markdown: '', updated_at: '' }))
  document.getElementById('viewer-title').textContent = person.username || username
  dl.hidden = editBtn.hidden = delBtn.hidden = true
  vbody.innerHTML = `
    <form class="editor">
      <div class="editor-bar">
        <button>Save</button>
        <button class="ghost" type="button" data-cancel>Cancel</button>
        <span class="muted small">${person.updated_at ? when(person.updated_at) : 'new'}</span>
      </div>
      <p class="err"></p>
      <textarea name="markdown" placeholder="Semester, where they struggle, how they want to be helped…">${esc(person.markdown)}</textarea>
    </form>`
  const form = vbody.querySelector('form')
  form.querySelector('[data-cancel]').onclick = () => viewer.close()
  if (!viewer.open) viewer.showModal()
  form.elements.markdown.focus()

  form.elements.markdown.onkeydown = (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault()
      form.requestSubmit()
    }
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    try {
      await api(`/users/${encodeURIComponent(username)}`, {
        method: 'PUT',
        body: { markdown: form.elements.markdown.value },
      })
      viewer.close()
      route()
    } catch (err) {
      form.querySelector('.err').textContent = err.message
    }
  }
}

function showSync(s) {
  const el = document.getElementById('sync-status')
  if (!el) return
  document.getElementById('sync-now').disabled = s.running
  el.innerHTML = s.running
    ? `Running… ${esc(s.step)}`
    : `Last: ${when(s.last_run?.finished_at || s.last_run?.started_at)} · next: ${when(s.next_run)}` +
      (s.error ? `<br><span class="err">${esc(s.error)}</span>` : '')
}

route()
