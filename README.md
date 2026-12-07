# noodle

## About

noodle pulls the material of your Moodle courses, keeps it, prepares it, and
hands it to AI agents over MCP. That is all it does.

It does nothing else with that data. It makes it available - over MCP, and over
the REST API those same calls sit on - and stops there. There is no plan for it
to ever do more than that.

Originals are kept exactly as Moodle handed them over: a pdf stays a pdf, a
recording stays a recording, and nothing is pulled out of them by itself. An
agent extracts the text of a file when it needs it, and keeps what it writes
beside the original it came from. Only running courses are pulled; a course that
has ended keeps the module it left behind, marked as past.

Several people can share one instance - AddOns: a name and one markdown document
each for what holds only for them, as many as you like. The general document
holds for everyone.

The frontend is visual feedback, nothing more. It shows what is there and is not
needed to use any of this.

Go, Fiber, SQLite. One binary, one port, the website behind a password and the
API behind it or the token. Everything else - running it, hosting it, how the areas and the sync
behave - is in [ABOUT.md](ABOUT.md).

## MCP

```
claude mcp add --transport http noodle https://<host>/mcp \
  --header "Authorization: Bearer $DS_TOKEN"
```

Reading needs no token. Writing needs it - in the header, as above, or handed to
`approve_writing` in the session, which opens writing for four hours. That is
there so a connection can be shared without the token in it: whoever has the
address reads, and whoever knows the token can say it in the chat when something
is to be written. While an approval holds it holds for the server, not for one
chat, and a restart closes it.

Every tool says in its annotations whether it only reads or changes something,
and the server sends its own instructions on connect, so a client is told how the
areas and the files are meant to be used.

| tool | | |
|---|---|---|
| `approve_writing` | gate | open writing for four hours with the token |
| `get_general_info` | read | the one markdown document that counts for every module |
| `list_users` | read | the AddOns, the people who share this instance |
| `get_user_info` | read | one person's markdown, for what holds only for them |
| `list_areas` | read | the five areas a module is split into |
| `list_modules` | read | every module, running courses first, past ones marked |
| `get_module` | read | one module with its description and the count per area |
| `list_files` | read | files by module, area and kind, each optional; without a module across every course, `big` marking the heavy ones |
| `get_file` | read | one file with its metadata and the originals it came from |
| `get_file_text` | read | the text of a prepared file, or of an extracted original, in pieces of 30000 characters |
| `get_file_pages` | read | single pages of a pdf or slides of a deck, `"7"`, `"12-18"`, `"3,7,12-14"`, read from the original and labelled |
| `get_file_image` | read | a picture as image content, to look at |
| `download_file` | read | the file as it is stored, embedded, up to 10 MB |
| `search` | read | full text search over everything that has text |
| `get_sync_status` | read | whether a sync runs, its step, the next run, the last result |
| `get_moodle_status` | read | whether a Moodle connection exists and where it points |
| `get_settings` | read | sync interval, and the size from which a file counts as big |
| `get_logs` | read | the stored log, newest first |
| `set_general_info` | write | replace that one document |
| `set_user_info` | write | one person's markdown; a new name creates the user |
| `delete_user` | write | remove a person with their document |
| `update_module_description` | write | the exam format and topics of a module |
| `write_markdown_file` | write | a summary, exercise or practice exam; same title overwrites |
| `upload_file` | write | a file into an area, base64, up to 10 MB |
| `update_file` | write | title, kind, and the originals a file came from |
| `extract_text` | write | pull the text out of an original into the ai area; `password` opens a locked pdf |
| `delete_file` | write | a file of a writable area |
| `create_module` | write | a module by hand, for a subject without a Moodle course |
| `delete_module` | write | a module with its files |
| `set_settings` | write | sync interval and the big file limit |
| `start_sync` | write | pull from Moodle, answers at once |
| `check_moodle_connection` | write | test the connection step by step |

The Moodle username and password are deliberately not here: they are entered
through the API, so a credential never passes through an agent's context.

## REST API

All paths under `/api`, and every one of them, reading included, needs
`Authorization: Bearer $DS_TOKEN` or the session cookie `POST /api/login` sets
from the website password. Errors come back as `{"error": "…"}`.

| | | |
|---|---|---|
| `POST` | `/login` | `{password}` → `{ok, write}`, sets the cookie |
| `POST` | `/logout` | clears the cookie |
| `GET` | `/session` | `{ok, write}` - whether this caller may write |
| `GET` `PUT` | `/general` | the markdown that counts for every module |
| `GET` | `/users` | the people here, with the size of each document |
| `GET` `PUT` `DELETE` | `/users/:username` | one person's markdown; `PUT` creates them |
| `GET` | `/areas` | the areas with their kinds |
| `GET` `POST` | `/modules` | list, or create one by hand |
| `GET` `DELETE` | `/modules/:id` | one module, or drop it with its files |
| `GET` | `/modules/:id/areas` | the areas with the file count per area |
| `PUT` | `/modules/:id/description` | `{markdown}` |
| `PUT` | `/modules/:id/archived` | `{archived}` - fold a module away, it keeps syncing |
| `GET` | `/files?module=&area=&kind=` | files across modules, every filter optional |
| `GET` | `/export` | everything made here as one zip, token only |
| `POST` | `/import` | merge such a zip, multipart `file`, token only |
| `GET` | `/modules/:id/files?area=` | the files of a module |
| `POST` | `/modules/:id/files` | upload, multipart `file`, `area`, `kind` |
| `POST` | `/modules/:id/markdown` | write a markdown file into an area |
| `GET` | `/modules/:id/zip` | every file of the module as one zip - **token** |
| `GET` `PUT` `DELETE` | `/files/:id` | metadata, title and kind, or delete |
| `GET` | `/files/:id/raw` | the file itself, original bytes |
| `GET` | `/files/:id/text` | its extracted text |
| `GET` `PUT` | `/files/:id/body` | the raw markdown of a file, for an editor |
| `POST` | `/files/:id/extract` | pull the text out into the ai area |
| `GET` | `/search?q=&module=&limit=` | hits with a snippet |
| `GET` `POST` | `/sync` | status, or start one |
| `POST` | `/sync/error/dismiss` | drop the message of the last failed run |
| `GET` `PUT` | `/settings` | sync interval and the big file limit |
| `GET` `PUT` `DELETE` | `/moodle` | connection status, store it, or drop it |
| `POST` | `/moodle/check` | test the connection step by step |
| `GET` | `/mcp` | the token and the tool names - **token** |
| `GET` | `/stats` | how often each MCP tool was called, visitors per day - **token** |
| `GET` | `/logs?limit=` | the stored log |
| `GET` | `/healthz` | |
