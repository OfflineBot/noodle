# frontend

The only folder a frontend touches; the backend is an API and nothing else. The
current interface is plain HTML, CSS and JavaScript in `dist/` - no build step,
the backend serves the folder as is. `dist/vendor/` holds marked and DOMPurify
for the markdown.

Two ways to run it:

- **Separate**: your dev server or host serves the frontend, the backend runs
  wherever it runs. Put your origin into `DS_CORS_ORIGINS`
  (e.g. `http://localhost:5173`), otherwise the browser blocks the calls.
- **Together**: build into `frontend/dist`. When `index.html` lies there, the
  backend serves it at `/` and sends every unknown path to it, so client side
  routing works. Set `DS_FRONTEND_DIR` if the build lands somewhere else
  (default `../frontend/dist`, `/app/frontend/dist` in the image). For the
  image, add a build stage to the `Dockerfile`:

  ```dockerfile
  FROM node:22-alpine AS frontend
  WORKDIR /src
  COPY frontend/package*.json ./
  RUN npm ci
  COPY frontend/ ./
  RUN npm run build
  # then, in the runtime stage, instead of COPY frontend /app/frontend:
  COPY --from=frontend /src/dist /app/frontend/dist
  ```

## Logging in

```js
const { token } = await fetch('/api/login', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ password }),
}).then((r) => r.json())
```

That token goes into every other call as `Authorization: Bearer <token>`. It may
read and write, and nothing can be read without it: the login is the door to the
whole thing, not only to the controls that change something. `GET /api/session`
answers 200 while it is valid and 401 once it is not, which is the signal to show
the login form again. `POST /api/logout` clears the cookie. `GET /api/mcp` hands
the token, the tool names and whether agents are unlocked to a caller that may
write, so a settings page can show a ready MCP setup and close it again with
`POST /api/mcp/lock`.

Served from the same origin, the session cookie is set as well, so `<img
src="/api/files/7/raw">` and download links work without JavaScript. From
another origin a tag cannot send the header: fetch the file and use
`URL.createObjectURL(blob)`.

## Endpoints

Errors always come back as `{"error": "…"}` with a fitting status code.

| | | |
|---|---|---|
| `GET` | `/api/session` | `{ok, write}` - whether this caller may write |
| `POST` | `/api/login` | `{password}` → `{ok, write}`, sets the cookie |
| `POST` | `/api/logout` | clears the cookie |
| `GET` | `/api/general` | `{markdown}` - what counts for every module, read this first |
| `GET` | `/api/users` | the AddOns here: username, chars, updated_at |
| `GET` | `/api/users/{username}` | one person's markdown, 404 for an unknown name |
| `PUT` | `/api/users/{username}` | `{markdown}` - creates the user if the name is new |
| `DELETE` | `/api/users/{username}` | remove them with their document |
| `PUT` | `/api/general` | `{markdown}` |
| `GET` | `/api/areas` | the five areas: key, title, read_only, kinds, allows_files |
| `GET` | `/api/modules` | every module, running ones first |
| `POST` | `/api/modules` | `{name, shortname, semester}` → `{id}` |
| `GET` | `/api/modules/:id` | one module |
| `GET` | `/api/modules/:id/areas` | the areas with the file count per area |
| `DELETE` | `/api/modules/:id` | with all its files |
| `PUT` | `/api/modules/:id/description` | `{markdown}` |
| `PUT` | `/api/modules/:id/archived` | `{archived}`, folds it into the archive |
| `GET` | `/api/modules/:id/files?area=` | the files, `area` optional |
| `GET` | `/api/modules/:id/zip` | the whole module as one zip - needs the token |
| `GET` | `/api/modules/:id/zip` | every file of the module as one zip, a folder per area |
| `POST` | `/api/modules/:id/files` | multipart `file`, `area`, `kind` → `{id}` |
| `POST` | `/api/modules/:id/markdown` | `{area, kind, title, body_md, source_files, is_ai, generated_by}` → `{id}` |
| `GET` | `/api/files/:id` | one file with its metadata |
| `GET` | `/api/files/:id/raw` | the file itself, original bytes |
| `GET` | `/api/files/:id/text` | `{text}` where text exists |
| `GET` | `/api/files/:id/body` | `{body_md}` for an editor |
| `PUT` | `/api/files/:id/body` | `{title, body_md}` → `{id}`; the file keeps its name |
| `PUT` | `/api/files/:id` | `{title, kind}` |
| `POST` | `/api/files/:id/extract` | pull the text out of an original into the ai area → `{file_id, text}` |
| `DELETE` | `/api/files/:id` | only in a writable area |
| `GET` | `/api/search?q=&module=&limit=` | hits with a snippet |
| `GET` | `/api/sync` | `{running, step, interval_minutes, next_run, last_run, error}` |
| `POST` | `/api/sync` | starts one, answers 202 at once |
| `POST` | `/api/sync/error/dismiss` | drops the message of the last failed run |
| `GET` | `/api/mcp` | `{token, read_tools, write_tools, open, open_until}`, session or token only |
| `POST` | `/api/mcp/lock` | shut the agents out again before the unlock runs out |
| `GET` | `/api/settings` | `{sync_interval_minutes, max_file_mb}` |
| `PUT` | `/api/settings` | either field |
| `GET` | `/api/moodle` | `{configured, base_url, connected, last_error, updated_at}` |
| `PUT` | `/api/moodle` | `{base_url, username, password}`, logs in once |
| `POST` | `/api/moodle/check` | step by step check; a body with credentials tests those |
| `DELETE` | `/api/moodle` | drops the connection |
| `GET` | `/api/logs?limit=` | the stored log, newest first |

## MCP, for comparison

Agents use `/mcp` - without a token for reading, with the token for writing, and
in both cases only after calling `unlock` with the website password - and have
the same reach, minus the Moodle credentials: they can read everything, write files, modules and the general
document, trigger a sync, check the connection and read the log. Setting up the
Moodle connection stays a job for the frontend.

## What the data looks like

A module: `id, course_id, source (moodle|manual), name, shortname, semester,
active, archived, description_md, updated_at, file_count, prepared_count`.
`active` is Moodle's own answer - a course that has ended is `false` and no longer
synced; `archived` is the user's choice to fold it away.

A file: `id, module_id, source (moodle|own), area, kind, filename, mime,
doc_type (pdf|image|markdown|text|other), size, sha256, moodle_url, title,
version, is_ai, generated_by, has_text, big, source_files`. `big` marks a file
over the size limit from the settings. `has_text` says whether
`/api/files/:id/text` has anything.

Originals are stored exactly as Moodle handed them over and carry no text:
`POST /api/files/:id/extract` pulls it out when it is wanted and keeps it as a
markdown file in the `ai` area, pointing back at the original. Markdown is yours
to render.

Areas: `original` (read only, from the sync), `exercises`, `exams`, `ai`, `own`
(kinds `prof_hints`, `old_exam`, `note`, `email`). Writing the same title into an
area again overwrites that file and counts its version up.
