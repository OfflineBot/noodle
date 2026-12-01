# noodle

Self hosted exam preparation: pull Moodle courses, keep the originals untouched,
prepare them per module, and expose everything to AI agents.

Go + Fiber + SQLite. Runs on one port (default `19080`), bound to `127.0.0.1`.

## Status

Working: configuration, SQLite schema with migrations, the `MoodleSource`
interface and its client, the Moodle connection entered in the frontend with a
step by step connection check, background and manual sync with hash based
deduplication, text extraction, the five module areas, full text search, the
archive, REST API, MCP server, and the frontend with its settings page.

## Structure

```
backend/
  main.go               wiring, logging, graceful shutdown
  config/               configuration file plus DS_* environment overrides
  store/                SQL queries and migrations
  service/
    areas/              registry of the five module areas
    content/            writes the files of the writable areas
    extract/            file text extraction (text, html, pdf, docx, pptx, images)
    filestore/          original files on disk, path traversal safe
    moodle/             MoodleSource interface, client, stored account, checks
    sync/               sync logic and scheduler
  routes/
    api/                REST endpoints
    mcp/                MCP server and its tools
    web/                server rendered frontend
  libs/                 local clones of external libs, git ignored
frontend/
  views/                Fiber html templates
  static/               stylesheet and keyboard navigation
```

The Moodle library is an ordinary module dependency
(`github.com/OfflineBot/nicht-libs/moodle` in `backend/go.mod`), so a plain
clone builds:

```
git clone https://github.com/OfflineBot/noodle
```

## Run locally

```
cp backend/config.example.json backend/config.json   # set the tokens
cd backend && go run . -config config.json
```

Open http://127.0.0.1:19080 and log in with `frontend_password`. Enter the Moodle
username and password under Settings; the first sync starts right away. **Check**
on the same card tests the connection step by step and names the step that
fails.

## Run with Docker and Cloudflare

```
cp .env.example .env            # tokens, Moodle credentials, tunnel token
mkdir -p data && sudo chown 10001 data
docker compose up -d --build
```

`noodle` listens on `19080` inside the container and is published to
`127.0.0.1:19080` on the host only. The `cloudflared` service connects out to
Cloudflare, so nothing has to be opened in the firewall: create a tunnel in the
Zero Trust dashboard, point its public hostname at `http://noodle:19080`, and
put the tunnel token into `CLOUDFLARE_TUNNEL_TOKEN`. Put Cloudflare Access in
front of the hostname if the frontend password is not enough.

`compose.coolify.yml` is the same stack for Coolify: it takes the tokens from the
deployment environment, publishes no host port at all, and keeps the data in a
named volume so the `uid 10001` ownership of `/data` from the image survives.

## Redeploy

`scripts/redeploy.sh` queues a deployment on the Coolify host over SSH, which
pulls the newest commit of the tracked branch and rebuilds; `--restart` only
restarts the container and `--status` prints the running image tag. It takes the
host and the application from the environment:

```
NOODLE_DEPLOY_HOST=<ssh host> NOODLE_APP_UUID=<coolify app uuid> scripts/redeploy.sh
```

## Configuration

`backend/config.json` (see `config.example.json`), every field overridable by
environment variable:

| Field | Variable | Default |
|---|---|---|
| `addr` | `DS_ADDR` | `127.0.0.1:19080` |
| `data_dir` | `DS_DATA_DIR` | `./data` |
| `frontend_dir` | `DS_FRONTEND_DIR` | `../frontend` |
| `read_token` | `DS_READ_TOKEN` | – (required) |
| `write_token` | `DS_WRITE_TOKEN` | – (required, must differ) |
| `frontend_password` | `DS_FRONTEND_PASSWORD` | – (required) |
| `sync_interval_minutes` | `DS_SYNC_INTERVAL_MINUTES` | `30` |
| `log_level` | `DS_LOG_LEVEL` | `info` |
| `moodle.base_url` | `DS_MOODLE_BASE_URL` | – (only prefills the settings form) |

The sync interval can also be changed at runtime on the settings page, via
`PUT /api/settings` or with the MCP tool `set_settings`; that value is stored in
the database and wins over the configuration. The same card holds the size from
which new originals arrive archived.

## Moodle connection

Username and password are entered on the settings page, never in a configuration
file. It is the Moodle **username**, not an email address. Saving them logs in
once through the Moodle library: the token it returns is stored and used by the
sync, the password is encrypted with AES-GCM and the username is the only part
that can be read back, through the settings page or `GET /api/moodle`. No
endpoint, template or MCP tool returns the password.

The encryption key is derived from `write_token`, so after rotating that token
the password has to be entered again. When Moodle rejects the stored token, the
sync logs in again by itself and stores the new one.

**Check** on the settings page (`POST /api/moodle/check`) walks the connection
step by step - connection saved, site reachable, login, courses - and shows the
first step that fails with what Moodle answered, instead of only reporting that
the sync failed. The settings page also shows the result of the last sync run.

## Security

- No user accounts: one read token, one write token, one frontend password.
- The REST API needs `Authorization: Bearer <token>`: `GET`/`HEAD` accept the read
  token, every other method needs the write token. On MCP the token decides which
  tools exist for the session.
- Tokens and the password are compared as SHA-256 hashes in constant time.
- Rate limit of 120 requests per minute on `/api`, `/mcp` and `/login`.
- File access is restricted to the file root; stored names are sanitised.

## Text extraction

Part of preparing a file, never a change to it: text, markdown, html, pdf, docx
and pptx are read directly, photographed or scanned pages (png, jpg, tiff) go
through tesseract, which the image installs with German and English data. A
scanned pdf without a text layer is not run through OCR.

## Modules

Moodle says whether a course is still running: a course with no end date or one
still ahead is marked `active`, a course that has ended keeps all its material
but shows a `past` badge, moves to the end of the lists and is reported as
`active: false` to agents. Manual modules are always active.

One module per Moodle course, plus modules created by hand on the overview page,
through `POST /api/modules` or with the MCP tool `create_module`, for a subject
that has no Moodle course. Any module can be deleted with everything below it; a
Moodle course that still exists comes back with the next sync, so deleting is how
a module of a course one is no longer enrolled in gets cleared out. Manual
modules carry a negative placeholder `course_id`, since Moodle never hands out
negative ids.

## Archive

A file that is not worth an agent's context is archived: it is still downloaded
and still readable, it is only marked. Archived files drop out of the file lists
and out of the ordinary search, `get_file_text` refuses them until an agent
passes `include_archived`, and `search` only finds them with the same flag. The
module page lists them under **Archive** with their text, their raw download and
an `activate` button; the frontend search reaches them with **with archive**
(<kbd>a</kbd>). Archive and activate by hand on the module page, with
`PUT /api/files/:id/archived` or with the MCP tool `update_file`.

New originals larger than the size limit (settings page: *Archive over … MB*,
`max_file_mb`, 50 MB by default, 0 for no limit) arrive archived, so a lecture
recording never costs an agent its context by accident while it stays one click
away. A file that was activated by hand stays active, no matter its size.

## Module areas

Every area holds files. The originals come from Moodle; the other areas hold
markdown files that the user or an agent writes, plus uploads. In the frontend a
markdown file opens in an editor with live preview, where its title can be
changed as well; writing the same title again overwrites that file.

| Key | Area | Written by |
|---|---|---|
| `original` | the untouched Moodle files | sync only |
| `exercises` | exercises taken from the originals | API, MCP, frontend |
| `exams` | practice exams taken from the originals | API, MCP, frontend |
| `ai` | agent written topic overview and summaries | API, MCP, frontend |
| `own` | `prof_hints`, `old_exam`, `note`, `email` | API, MCP, frontend |

Areas are registered in `backend/service/areas`; frontend, REST API and MCP read
that registry, so a new area only has to be added there.

## MCP

One endpoint, `POST /mcp` (streamable HTTP, stateless, JSON responses). The
bearer token decides which tools a client sees: the read token gets the reading
tools, the write token gets all of them.

| Tool | Token | Description |
|---|---|---|
| `list_areas` | read | the areas with their kinds |
| `list_modules` | read | all modules with counts |
| `get_module` | read | description plus item count per area |
| `list_files` | read | files of a module, optionally one area |
| `get_file` | read | one file's metadata and its source originals |
| `get_file_text` | read | the text of a file; an archived one needs `include_archived` |
| `search` | read | full text search, `include_archived` reaches the archive |
| `get_settings` | read | sync interval and archive size limit |
| `update_module_description` | write | replace the markdown description |
| `write_markdown_file` | write | write a summary, flashcard set, exercise, learning path …; same title overwrites |
| `upload_file` | write | upload any other file, base64, up to 10 MB |
| `update_file` | write | title, kind, source originals, and archived yes/no |
| `delete_file` | write | delete a file of a writable area |
| `create_module` | write | add a module for a subject without a Moodle course |
| `delete_module` | write | delete a manual module with its files |
| `set_settings` | write | sync interval and archive size limit |

Agents cannot write the original area; that is the sync's alone. Files written
over MCP are marked as AI generated and keep the agent name, their version and
their source originals as provenance.

The server sends its own instructions on connect, so a client knows the areas and
the workflow without being told. Claude Code connects with:

```
claude mcp add --transport http noodle https://<host>/mcp \
  --header "Authorization: Bearer <write-token>"
```

Locally that is `http://127.0.0.1:19080/mcp`. Use the read token for a client that
should only read. If the hostname sits behind Cloudflare Access, exclude `/mcp`
from it or give the client a service token, otherwise the agent is sent to a
login page.

Learning progress is deliberately not tracked; quizzes and exercise questions are
stored as markdown files and used in conversation.

## REST API

All paths are prefixed with `/api`.

| Method | Path | Description |
|---|---|---|
| GET | `/areas` | the registered areas with their kinds |
| GET | `/modules` | all modules with file and content counts |
| POST | `/modules` | create a module by hand (`{"name": "…", "shortname": "…", "semester": "…"}`) |
| GET | `/modules/:id` | one module including its markdown description |
| DELETE | `/modules/:id` | delete a manual module with its files |
| PUT | `/modules/:id/description` | replace the description (`{"markdown": "…"}`) |
| GET | `/modules/:id/files?area=&archived=1` | active files of a module, or the archived ones |
| POST | `/modules/:id/files` | upload into a writable area (multipart: `file`, `area`, `kind`) |
| POST | `/modules/:id/markdown` | write a markdown file; same title overwrites |
| GET | `/files/:id` | file metadata including its source originals |
| GET | `/files/:id/raw` | the file itself |
| GET | `/files/:id/text` | its text, extracted or markdown |
| PUT | `/files/:id` | change title and kind |
| PUT | `/files/:id/archived` | archive a file or bring it back (`{"archived": true}`) |
| DELETE | `/files/:id` | delete a file of a writable area |
| GET | `/search?q=&module=&limit=&archived=1` | full text search; `archived=1` includes the archive |
| GET | `/sync` | running state, current step, last run, interval |
| POST | `/sync` | start a sync in the background (202, or 409 while one runs) |
| GET | `/settings` | sync interval and archive size limit |
| PUT | `/settings` | change them (`{"sync_interval_minutes": 30, "max_file_mb": 50}`) |
| GET | `/moodle` | connection status: base url, username, connected — never the password |
| PUT | `/moodle` | store the connection (`{"base_url": "…", "username": "…", "password": "…"}`) |
| POST | `/moodle/check` | test the connection step by step |
| DELETE | `/moodle` | remove the connection |

## Database

SQLite, migrations in `backend/store/migrations`, applied at startup.

| Table | Holds |
|---|---|
| `modules` | one row per Moodle course, with the markdown description |
| `files` | every file of every area: hash, Moodle url, version, provenance, archive flag |
| `extractions` | the text of a file |
| `file_sources` | which originals a prepared file was derived from |
| `moodle_account` | base url, username, encrypted password, Moodle token |
| `sync_runs` | history of sync runs with counts and errors |
| `settings` | runtime settings: sync interval and archive size limit |
| `search_index` | FTS5 index, kept by triggers |

Prepared files carry a version counter, who wrote them and the originals they
came from. Originals have no history: a changed file replaces the previous one,
as the sync section describes.

## Sync

- Scheduler in the background, interval configurable, default 30 minutes.
- Manual runs via frontend or `POST /api/sync`; parallel runs are rejected.
- Unchanged files are skipped by their Moodle timestamp, changed ones are
  compared by hash, so nothing is stored twice.
- A file changed in Moodle replaces the local version and the prepared files
  derived from it are dropped; a file removed in Moodle is deleted locally for
  good. There is no archive and no history of originals.
- Own files, manual modules and module descriptions are never touched by the sync.
- At startup the file directories of modules that no longer exist are removed, so
  a migration that deletes modules leaves nothing behind on disk.
- A new original larger than the size limit is downloaded but arrives archived.
- A course that disappears from Moodle keeps its module, so the notes and uploads
  that belong to it survive.
- The scheduler skips its run while no Moodle connection is set up.
- After a restart or redeploy, a sync runs ten seconds later when the last one is
  older than the interval, so a fresh deployment is not stale for 30 minutes.
- A manual sync starts in the background and the frontend shows the current step
  while Moodle is being read, which takes a while on a real instance.

## Tests

```
cd backend && go test ./...
```
