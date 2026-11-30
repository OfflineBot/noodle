# noodle

Self hosted exam preparation: pull Moodle courses, keep the originals untouched,
prepare them per module, and expose everything to AI agents.

Go + Fiber + SQLite. Runs on one port (default `19080`), bound to `127.0.0.1`.

## Status

Working: configuration, SQLite schema with migrations, the `MoodleSource`
interface with a mock and the real client, background and manual sync with hash
based deduplication, text extraction, the five module areas, full text search,
REST API, MCP server, and the frontend.

## Structure

```
backend/
  main.go               wiring, logging, graceful shutdown
  config/               configuration file plus DS_* environment overrides
  store/                SQL queries and migrations
  service/
    areas/              registry of the five module areas
    content/            writes prepared and own content
    extract/            file text extraction (text, html, pdf, docx, pptx)
    filestore/          original files on disk, path traversal safe
    moodle/             MoodleSource interface, real client, mock
    sync/               sync logic and scheduler
  routes/
    api/                REST endpoints
    mcp/                MCP server and its tools
    web/                server rendered frontend
  libs/nicht-libs/      the external Moodle library (git submodule)
frontend/
  views/                Fiber html templates
  static/               stylesheet and keyboard navigation
```

The Moodle library lives in `backend/libs` as a submodule and is wired in via a
`replace` directive, so clone with:

```
git clone --recurse-submodules https://github.com/OfflineBot/noodle
```

## Run locally

```
cp backend/config.example.json backend/config.json   # set the tokens
cd backend && go run . -config config.json
```

Open http://127.0.0.1:19080 and log in with `frontend_password`.
With `moodle.mock` on, a sync fills two example modules.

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
| `moodle.base_url` | `DS_MOODLE_BASE_URL` | – |
| `moodle.token` | `DS_MOODLE_TOKEN` | – |
| `moodle.mock` | `DS_MOODLE_MOCK` | `true` |

The sync interval can also be changed at runtime in the frontend or via the API;
that value is stored in the database and wins over the configuration.

## Security

- No user accounts: one read token, one write token, one frontend password.
- The REST API needs `Authorization: Bearer <token>`: `GET`/`HEAD` accept the read
  token, every other method needs the write token. On MCP the token decides which
  tools exist for the session.
- Tokens and the password are compared as SHA-256 hashes in constant time.
- Rate limit of 120 requests per minute on `/api`, `/mcp` and `/login`.
- File access is restricted to the file root; stored names are sanitised.

## Module areas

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
| `get_file_text` | read | the text extracted from a file |
| `list_contents` | read | prepared and own contents |
| `get_content` | read | one content with its source originals |
| `search` | read | full text search |
| `update_module_description` | write | replace the markdown description |
| `create_content` | write | add a summary, flashcard set, exercise, learning path … |
| `update_content` | write | overwrite a content, counting up its version |
| `delete_content` | write | delete a content |

Agents cannot write the original area; that is the sync's alone. Contents created
over MCP are marked as AI generated and keep the agent name and their source
originals as provenance.

Claude Code, for example, connects with:

```
claude mcp add --transport http noodle https://<host>/mcp \
  --header "Authorization: Bearer <write-token>"
```

Learning progress is deliberately not tracked; quizzes and exercise questions are
stored as prepared contents and used in conversation.

## REST API

All paths are prefixed with `/api`.

| Method | Path | Description |
|---|---|---|
| GET | `/areas` | the registered areas with their kinds |
| GET | `/modules` | all modules with file and content counts |
| GET | `/modules/:id` | one module including its markdown description |
| PUT | `/modules/:id/description` | replace the description (`{"markdown": "…"}`) |
| GET | `/modules/:id/files?area=` | files of a module, optionally one area |
| POST | `/modules/:id/files` | upload into a writable area (multipart: `file`, `area`, `kind`) |
| GET | `/files/:id` | file metadata |
| GET | `/files/:id/raw` | the original file |
| GET | `/files/:id/text` | the extracted text |
| DELETE | `/files/:id` | delete an uploaded file (never a Moodle original) |
| GET | `/modules/:id/contents?area=` | prepared and own contents |
| POST | `/modules/:id/contents` | create a content |
| GET | `/contents/:id` | one content including its source files |
| PUT | `/contents/:id` | overwrite a content, counting up its version |
| DELETE | `/contents/:id` | delete a content |
| GET | `/search?q=&module=&limit=` | full text search over text and contents |
| GET | `/sync` | running state, last run, interval |
| POST | `/sync` | start a sync (409 while one runs) |
| PUT | `/sync/interval` | set the interval (`{"minutes": 30}`) |

## Database

SQLite, migrations in `backend/store/migrations`, applied at startup.

| Table | Holds |
|---|---|
| `modules` | one row per Moodle course, with the markdown description |
| `files` | originals and own uploads, with hash and Moodle url |
| `extractions` | the extracted text of a file |
| `contents` | prepared and own contents, versioned, with provenance |
| `content_sources` | which originals a content was derived from |
| `sync_runs` | history of sync runs with counts and errors |
| `settings` | runtime settings, currently the sync interval |
| `search_index` | FTS5 index, kept by triggers |

Prepared contents carry a version counter, the agent that wrote them and the
originals they came from. Originals have no history: a changed file replaces the
previous one, as the sync section describes.

## Sync

- Scheduler in the background, interval configurable, default 30 minutes.
- Manual runs via frontend or `POST /api/sync`; parallel runs are rejected.
- Unchanged files are skipped by their Moodle timestamp, changed ones are
  compared by hash, so nothing is stored twice.
- A file changed in Moodle replaces the local version and its derived contents
  are dropped; a file removed in Moodle is deleted locally for good. There is no
  archive and no history of originals.
- Own content and module descriptions are never touched by the sync.

## Tests

```
cd backend && go test ./...
```
