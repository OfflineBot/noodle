# noodle

Self hosted exam preparation: pull Moodle courses, keep the originals untouched,
prepare them per module, and expose everything to AI agents.

**The backend is an API and nothing else**: REST under `/api`, MCP under `/mcp`.
The interface lives in `frontend/`, the only folder a frontend developer touches -
see `frontend/README.md` for the contract. A build in
`frontend/dist` is served by the backend; a frontend running somewhere else talks
to the API with `DS_CORS_ORIGINS` set.

Go + Fiber + SQLite, one binary, one port (default `19080`), bound to
`127.0.0.1`.

## Status

Working and in use: configuration, SQLite schema with migrations, the Moodle
connection entered through the API with a step by step check, background and
manual sync with hash based deduplication, originals stored as they came, text
extraction on request, images as images, the five module areas, the general
document, full text search, the stored log, the REST API and the MCP server.

Not here: any interface. That is `frontend/`.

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
  libs/                 local clones of external libs, git ignored
frontend/               the interface; dist/ is served as is, no build step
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

`GET http://127.0.0.1:19080/` answers with the API's own name as long as no
frontend is built. Log in with `POST /api/login` and the configured
`frontend_password`, then enter the Moodle username and password with
`PUT /api/moodle`; **Check** (`POST /api/moodle/check`) names the step that
fails. The first sync starts right after a successful save.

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

The deployment needs three values in its environment: `DS_TOKEN`,
`DS_FRONTEND_PASSWORD` and `CLOUDFLARE_TUNNEL_TOKEN`. Everything else has a
default in the image: address, data directory, frontend directory, timezone, log
level and the initial sync interval. The Moodle url, username and password are
entered through the API and live in the database.

`backend/config.json` (see `config.example.json`), every field overridable by
environment variable:

| Field | Variable | Default |
|---|---|---|
| `addr` | `DS_ADDR` | `127.0.0.1:19080` |
| `data_dir` | `DS_DATA_DIR` | `./data` |
| `frontend_dir` | `DS_FRONTEND_DIR` | `../frontend/dist` (a built frontend, if any) |
| `token` | `DS_TOKEN` | – (required; `DS_WRITE_TOKEN` is still read as its former name) |
| `frontend_password` | `DS_FRONTEND_PASSWORD` | – (required) |
| `sync_interval_minutes` | `DS_SYNC_INTERVAL_MINUTES` | `30` |
| `log_level` | `DS_LOG_LEVEL` | `info` |
| `cors_origins` | `DS_CORS_ORIGINS` | – (origins a frontend of its own may call from) |
| – | `TZ` | `Europe/Berlin` (times on the pages) |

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

Not over MCP: the Moodle username and password. They are entered once through
`PUT /api/moodle`, so a credential never passes through an agent's context; an
agent can test the connection and read its status, nothing more.

## Security

- No user accounts and two secrets: the **token** for agents and the API, and the
  **website password**, which opens a session that may write just as much. Reading
  needs neither.
- `GET` and `HEAD` under `/api` are open. Every other method needs the token as
  `Authorization: Bearer <token>`, or the session cookie `POST /api/login` sets
  from the website password. A credential that is present but wrong is a 401,
  also on a read, so a frontend asks again. On MCP a request without a token gets
  the reading tools and the token adds the writing ones.
- **Reading is open to whoever reaches the server.** Behind a public hostname
  that means the course material is public; put the instance behind a tunnel
  with access control if that is not wanted.
- Tokens and the password are compared as SHA-256 hashes in constant time.
- Rate limit of 120 requests per minute on `/api`, `/mcp` and `/login`.
- File access is restricted to the file root; stored names are sanitised.

## Modules

Moodle says whether a course is still running: a course with no end date or one
still ahead is `active`, and only those are pulled. An ended course gets no
module and no downloads; one that ended after it was pulled keeps its material,
is no longer synced and is reported as `active: false` to agents. Manual modules
are always active. Ended modules and those moved there by hand (`archived`) sit
in a collapsed archive under the course tiles.

One module per Moodle course, plus modules created by hand on the overview page,
through `POST /api/modules` or with the MCP tool `create_module`, for a subject
that has no Moodle course. Any module can be deleted with everything below it; a
Moodle course that still exists comes back with the next sync, so deleting is how
a module of a course one is no longer enrolled in gets cleared out. Manual
modules carry a negative placeholder `course_id`, since Moodle never hands out
negative ids.

## Big files

Every Moodle file is pulled, nothing is skipped and nothing can be archived. A
file larger than the limit (settings page: *Big over … MB*, `max_file_mb`, 50 MB
by default, 0 turns it off) is only **marked**: it gets `big: true` wherever it
appears, sits in its own *Big files* section on the module page, and the MCP
instructions tell agents to check the size before reading such a file. It stays
fully usable - readable, searchable, downloadable. The mark follows the setting,
so changing the limit re-marks everything at once without a sync.

## Originals, text and images

An original is stored exactly as Moodle handed it over - a pdf stays a pdf, a
recording stays a recording - and it carries no text. `POST /api/files/:id/extract`
or the MCP tool `extract_text` pulls the text out when it is wanted and keeps it
as a markdown file in the `ai` area, pointing back at the original: the original
stays untouched and the text becomes part of the structure instead of a hidden
row. Pdf text comes from `pdftotext -layout` (poppler, in the image), because the Go
library drops the spaces between words and a text without spaces is not
searchable; it stays as the fallback. Pictures go through tesseract, though an
agent is better off looking at them with `get_file_image`. Everything an agent writes itself - markdown,
uploads - is indexed right away, so search finds prepared content and whatever
has been extracted so far.

## General information

One markdown document that counts for every module - exam phase, dates,
priorities, how to work - on `/general`, `GET`/`PUT /api/general`, and
`get_general_info` / `set_general_info` over MCP, where the instructions point
agents at it first.

## Log

What the application logs is kept in the database as well and shown at the bottom
of the settings page, newest first, scrollable, so a failed sync can be looked at
without the container logs. The newest 500 entries are kept;
`GET /api/logs?limit=` returns them as JSON.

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

One endpoint, `POST /mcp` (streamable HTTP, stateless, JSON responses). Without a
token a client gets the reading tools, with the token all of them. Every tool is
marked: a read tool carries `readOnlyHint`, a write tool `destructiveHint`, so a
client can run reads freely and ask before each write.

| Tool | Kind | Description |
|---|---|---|
| `list_areas` | read | the areas with their kinds |
| `list_modules` | read | all modules with counts |
| `get_module` | read | description plus item count per area |
| `list_files` | read | files of a module, optionally one area |
| `get_file` | read | one file's metadata and its source originals |
| `get_file_text` | read | the text of a file; an archived one needs `include_archived` |
| `search` | read | full text search, `include_archived` reaches the archive |
| `get_general_info` | read | the markdown that counts for all modules |
| `get_file_image` | read | a picture as image content |
| `download_file` | read | the stored bytes as an embedded resource, up to 10 MB |
| `extract_text` | write | pull the text out of an original into the ai area |
| `get_sync_status` | read | is a sync running, its step, next run, last result |
| `get_moodle_status` | read | whether a connection exists and where it points |
| `get_logs` | read | the stored log, newest first |
| `get_settings` | read | sync interval and big file limit |
| `update_module_description` | write | replace the markdown description |
| `write_markdown_file` | write | write a summary, flashcard set, exercise, learning path …; same title overwrites |
| `upload_file` | write | upload any other file, base64, up to 10 MB |
| `set_general_info` | write | replace that markdown |
| `update_file` | write | title, kind and source originals |
| `delete_file` | write | delete a file of a writable area |
| `create_module` | write | add a module for a subject without a Moodle course |
| `delete_module` | write | delete a manual module with its files |
| `set_settings` | write | sync interval and big file limit |
| `start_sync` | write | pull from Moodle, answers at once |
| `check_moodle_connection` | write | test the stored connection step by step |

Agents cannot write the original area; that is the sync's alone. Files written
over MCP are marked as AI generated and keep the agent name, their version and
their source originals as provenance.

The server sends its own instructions on connect, so a client knows the areas and
the workflow without being told. Claude Code connects with:

```
claude mcp add --transport http noodle https://<host>/mcp \
  --header "Authorization: Bearer <token>"
```

The settings page shows that command with the token filled in, plus the rules for
`.claude/settings.json` - `allow` for every reading tool, `ask` for every writing
one. Locally the endpoint is `http://127.0.0.1:19080/mcp`. If the hostname sits behind Cloudflare Access, exclude `/mcp`
from it or give the client a service token, otherwise the agent is sent to a
login page.

Learning progress is deliberately not tracked; quizzes and exercise questions are
stored as markdown files and used in conversation.

## A frontend of its own

Everything the interface needs is in the API, markdown rendering aside - that
belongs to the frontend. `frontend/README.md` holds the whole contract: logging
in, the endpoint table, the shape of a module and a file, and the Dockerfile
stage for bundling a build into the image.

Short version: reading needs nothing at all. For everything else a frontend
hands the website password to `POST /api/login` once and relies on the cookie
that sets, or sends the token as `Authorization: Bearer <token>`. `GET /api/session`
answers `{"write": true}` while the caller may write, and a frontend on another
origin has to be listed in `cors_origins` / `DS_CORS_ORIGINS`.

## REST API

All paths are prefixed with `/api`.

| Method | Path | Description |
|---|---|---|
| GET | `/areas` | the registered areas with their kinds |
| GET | `/modules` | all modules with file and content counts |
| POST | `/modules` | create a module by hand (`{"name": "…", "shortname": "…", "semester": "…"}`) |
| GET | `/modules/:id` | one module including its markdown description |
| DELETE | `/modules/:id` | delete a module with its files |
| PUT | `/modules/:id/description` | replace the description (`{"markdown": "…"}`) |
| PUT | `/modules/:id/archived` | fold it into the archive or back (`{"archived": true}`) |
| GET | `/modules/:id/files?area=` | files of a module |
| POST | `/modules/:id/files` | upload into a writable area (multipart: `file`, `area`, `kind`) |
| POST | `/modules/:id/markdown` | write a markdown file; same title overwrites |
| GET | `/files/:id` | file metadata including its source originals |
| GET | `/files/:id/raw` | the file itself |
| GET | `/files/:id/text` | its text, where it has any |
| PUT | `/files/:id` | change title and kind |
| POST | `/files/:id/extract` | pull the text out of a file into the ai area |
| DELETE | `/files/:id` | delete a file of a writable area |
| GET | `/search?q=&module=&limit=` | full text search over all file text |
| GET | `/sync` | running state, current step, last run, interval |
| POST | `/sync` | start a sync in the background (202, or 409 while one runs) |
| GET | `/settings` | sync interval and big file limit |
| PUT | `/settings` | change them (`{"sync_interval_minutes": 30, "max_file_mb": 50}`) |
| GET | `/general` | the markdown that counts for all modules |
| PUT | `/general` | replace it (`{"markdown": "…"}`) |
| GET | `/logs?limit=` | the stored log, newest first |
| POST | `/sync/error/dismiss` | hide the message of the last failed run |
| GET | `/moodle` | connection status: base url, username, connected — never the password |
| PUT | `/moodle` | store the connection (`{"base_url": "…", "username": "…", "password": "…"}`) |
| POST | `/moodle/check` | test the connection step by step |
| DELETE | `/moodle` | remove the connection |

## Database

SQLite, migrations in `backend/store/migrations`, applied at startup.

| Table | Holds |
|---|---|
| `modules` | one row per Moodle course, with the markdown description |
| `files` | every file of every area: hash, Moodle url, version, provenance |
| `extractions` | the text of a file |
| `file_sources` | which originals a prepared file was derived from |
| `moodle_account` | base url, username, encrypted password, Moodle token |
| `sync_runs` | history of sync runs with counts and errors |
| `settings` | runtime settings: sync interval, big file limit, the general document |
| `logs` | the stored application log |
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
- Everything Moodle offers is downloaded; a file above the limit is only marked.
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
