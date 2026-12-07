# About noodle

How to run it, how to host it, and how it behaves. What noodle is and what it
offers is in the [README](README.md).

## What works today

In use: configuration, SQLite schema with migrations, the Moodle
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
  **website password**, which opens a session that may write just as much.
  Nothing works without one of them.
- **Nothing is readable without a credential**, `GET` included: every call under
  `/api` needs the token as `Authorization: Bearer <token>` or the session cookie
  `POST /api/login` sets from the website password. A credential that is present
  but wrong is a 401 as well, so a frontend asks again instead of carrying it
  around. The website is a password prompt until it is given.
- **Over MCP reading is open and writing needs the token.** The password guards
  the website, nothing over MCP. Every tool is listed either way, because a
  client reads that list once and could never call what is missing from it: a
  request that carries the token writes at once, and one that does not gets
  "writing needs the noodle token" until an agent hands it to
  `approve_writing`, which opens writing for four hours. So a connection can be
  passed on without the token in it - the address reads, the token writes - and
  the token can be said in the chat instead of put in a config file.
- That approval is a window on the server and not on one chat: the MCP
  connection is stateless, so there is no session to hang it on. While it is
  open, a client that only reads can write too. It is a deliberate trade for
  not carrying the token around, and a restart closes it.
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
searchable; it stays as the fallback. A pdf that asks for a password says so and
takes one. Pictures go through tesseract, though an
agent is better off looking at them with `get_file_image`. Everything an agent writes itself - markdown,
uploads - is indexed right away, so search finds prepared content and whatever
has been extracted so far.

A document of two hundred pages does not fit in an agent's context, and a file
over the size limit should not be extracted whole at all. `get_file_pages` reads
single pages of a pdf or single slides of a deck - `"7"`, `"12-18"`,
`"3,7,12-14"` - straight from the original with `pdftotext -f -l`, or out of the
slide parts of the pptx container. Every page is labelled with its number, so a
summary can say where it got something, and nothing is extracted or stored on
the way. The counterpart for text that already exists is `get_file_text`, which
hands a long text back in pieces of 30000 characters with `next_offset` pointing
at the rest.

## The text on the course page

Not everything in a course is a file. A professor writes questions, hints and
whole exercises straight onto the Moodle page, as a label or as the description
of an activity, and none of that is downloadable. The sync collects it - the
summary of every section, the text of every activity, and the body of a page
that Moodle hands over inline - strips the markup and keeps it as
`moodle_text.md` in the original area, with the title "Text on the Moodle
page". It is text already, so it is searchable at once, unlike a pdf. Taken off
the page again, the file goes with it.

## Two instances

Two noodle instances that pull from the same Moodle hold the same originals, so
only the work made on top of them has to travel: `GET /api/export` hands out the
prepared files, the own notes, the people and the general document as one zip,
and `POST /api/import` merges such a zip into the other side. Both need the
token. A course is matched by its Moodle id - the same number on both sides - a
module made by hand by its name, and a file by its name within an area: the
same file is replaced, a new one added, an identical one left alone. Nothing is
deleted, and a course the other side does not have is counted as skipped rather
than invented, because a course it cannot sync is a course it cannot fill. The
sources a prepared file names travel as file names and are looked up again on
arrival, so "made from this original" survives the move.

## Limits of the sync

The schedule runs at least 30 minutes apart - a run takes minutes, little
changes between two of them, and the courses sit on someone else's server. A
shorter value is refused, and one left in an older database is lifted to that
floor. A manual run waits five minutes for the one before it, whoever reaches
the API, so the button cannot be used to hammer Moodle.

## The one file every module has

`exam_information.md` in the `own` area, kind `prof_hints`: format, date, allowed
material, what the professor stressed. The sync writes it for every module it
touches and a module created by hand gets it at once, with an empty template, so
it is always there to read and to fill. Editing a file keeps its name - a new
title changes what a reader sees, not the file - so this one cannot be renamed
away by accident.

## AddOns

An AddOn is a person this instance is shared with: a name and one markdown
document, and as many of them as you like. They are called users in the API and
in the MCP tools, which kept their older names. Writing one creates it,
names are unique and matched without case (`Leon` and `leon` are the same
person), and any name is allowed as long as it carries no slash and no control
character - the url it sits in has to survive. Names reach the database as
parameters, never as text in a query.

What goes in there is what holds for that one and not for the others: their
semester, where they struggle, how they want to be helped. The general document
below holds for everyone. An AddOn has no password of its own - the one website
password opens the instance. Over REST `/api/users`, over MCP `list_users`,
`get_user_info`, `set_user_info` and `delete_user`.

## General information

One markdown document that counts for every module - exam phase, dates,
priorities, how to work - on `/general`, `GET`/`PUT /api/general`, and
`get_general_info` / `set_general_info` over MCP, where the instructions point
agents at it first.

## What is being used

`GET /api/stats` counts two things, and the settings page shows them: how often
each MCP tool was called with when it last ran, and how many people looked at
the site on a day with how many requests. A visitor is a hash of the address
salted with the token, so two visitors can be told apart but none can be named,
and the address itself is never stored. The calls a page makes by itself - the
sync status it polls, the session it checks - are left out, because they would
drown the real visits.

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

## A frontend of its own

Everything the interface needs is in the API, markdown rendering aside - that
belongs to the frontend. `frontend/README.md` holds the whole contract: logging
in, the endpoint table, the shape of a module and a file, and the Dockerfile
stage for bundling a build into the image. The endpoints themselves are listed in
the [README](README.md).

Short version: reading needs nothing at all. For everything else a frontend
hands the website password to `POST /api/login` once and relies on the cookie
that sets, or sends the token as `Authorization: Bearer <token>`. `GET /api/session`
answers `{"write": true}` while the caller may write, and a frontend on another
origin has to be listed in `cors_origins` / `DS_CORS_ORIGINS`.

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

## Icon

The bowl is "Noodles" by Magnific on Flaticon (2177581), recoloured in Mellow:
the noodles and chopsticks in text, the bowl in six bands of the palette. Free
use of that drawing asks for the credit above.
