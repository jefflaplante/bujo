# bujo as a Conduit plugin

[Conduit](https://github.com/jefflaplante/conduit) is an AI-agent gateway.
bujo speaks its plugin protocol (version 1), so Conduit's agent can read and
change your journal, and a Conduit rich client shows the journal's pages as
home tiles you tap, swipe and type into. Every gesture is client → Conduit →
`bujo`, with no model turn. This page covers what bujo provides and how it
is built. For installing and configuring it in Conduit, see Conduit's
[docs/plugin-bujo.md](https://github.com/jefflaplante/conduit/blob/main/docs/plugin-bujo.md);
for the protocol itself, its
[docs/plugins.md](https://github.com/jefflaplante/conduit/blob/main/docs/plugins.md).

## Quick start

```sh
go install github.com/jefflaplante/bujo@latest
bujo init --dir ~/journal
```

Add the entry to Conduit's config, then run `conduit config accept` and
restart Conduit:

```json
"plugins": {"entries": [{
  "name": "bujo",
  "path": "/home/you/go/bin/bujo",
  "env": {"BUJO_DIR": "/home/you/journal"},
  "page": "Journal",
  "tiles": ["ritual", "today", "month", "future", "migration", "trackers", "collections", "stale"]
}]}
```

Upgrading from bujo v0.1.0 and a Conduit v0.32 entry:

1. Run `bujo upgrade` once. It converts the journal to the current layout
   (bujo v0.1.0 cannot read it afterwards) and takes off each entry's text
   the bullet and time typed into it (`o Standup @09:30` becomes the event
   `Standup` at 09:30). Running it again is harmless.
2. A v0.32 entry lists only `today` and `stale` and has no `page`. Replace
   it with the one above, then `conduit config accept` and restart: the
   Journal page is made and the two existing tiles move onto it.

## The `conduit` command

Conduit runs bujo once per request and reads one JSON document from stdout:

```sh
bujo conduit manifest                     # tools, views and the agent's guide
echo '{"protocol":1,"args":{"text":"Water plants"}}' | bujo conduit call log
bujo conduit view today                   # today's log as a Conduit scene
```

The protocol plumbing (request decoding, origins, the manifest check, sheet
stripping, the `paths` tool, the journal lock) is the shared
[aegis-plugin-sdk](https://github.com/jefflaplante/aegis-plugin-sdk);
bujo supplies the tools, the views and the journal.

- `manifest` fails (exit 1, a message on stderr) when the directory has no
  journal. Conduit then lists the plugin as not loaded and creates nothing.
  On a journal in the old single-file layout the manifest loads and every
  tool answers "run `bujo upgrade`".
- `call` prints `{"ok": true, "content", "data", "changed"}`, or
  `{"ok": false, "error"}` for a refusal the model should read (an unknown
  tool or argument, an unknown id, a task that is not open, a task that must
  be rewritten). A journal file that cannot be read, parsed or written, or
  a failed git commit, is a protocol failure: exit 1 with the message on
  stderr. A view answers the same way.
- A call with no `context.origin` is the owner's own (`cli`); an origin
  bujo does not know is refused.
- `changed` names the views a call changed, so Conduit redraws their tiles.
  Stale lists open tasks of every scope, so every change to a task names
  it. `TestChangedNamesEveryViewThatChanged` draws every view before and
  after each write tool and fails on a view that changed unnamed.
- The call's `context.origin` (`agent`, `tap` or `cli`) is recorded on every
  change in `events/YYYY.jsonl`; `bujo stats` counts changes by origin.

## Tools

Conduit names them `bujo_<tool>`. Each tool is also the CLI command of the
same name (`future_add` is `bujo future add`): the commands are built from
the tool definitions in `internal/conduit/plugin.go`, so the command line,
the agent and a tap run the same code. Required arguments are in bold.

| Tool | Effect | Arguments |
|---|---|---|
| `log` | write | **`text`** (rapid logging: `.` `o` `-`, `*` `!` `?`, `@HH:MM`, `#tag`), `scope`, `date`, `month`, `collection`, `parent` |
| `add` | write | **`text`**, `type`, `time`, `priority`, `signifiers`, `tags`, and the place arguments of `log` |
| `list` | read | `scope`, `date`, `from`, `to`, `month`, `collection`, `status`, `type`, `tag` |
| `search` | read | **`query`**, `scope` |
| `complete`, `reopen`, `cancel` | write | **`id`** |
| `edit` | write | **`id`**, `text`, `time`, `type`, `tags` |
| `signify` | write | **`id`**, **`signifier`** (priority, inspiration, explore), `on` |
| `migrate` | write | **`id`**, `to` (a day, default tomorrow; `month` or YYYY-MM), `collection`, `rewrite` |
| `schedule` | write | **`id`**, `month` (also `+1`), `date`; neither is someday |
| `pull` | write | **`id`**, `to` (today, month) |
| `future_list` | read | `month`, `status` |
| `future_add` | write | **`text`**, `month`, `date`, `priority`, `tags` |
| `future_complete` | write | **`id`** |
| `monthly_show` | read | `month` |
| `monthly_set` | write | `month`, `theme`, `goals`, `focus`, `reflection` |
| `review_status` | read | `kind` (day, month), `date`, `month` |
| `review_close` | write | `kind` (day, month, morning), `date`, `month`, `reflection`, `force` |
| `reflect` | write | **`text`**, `date`, `month` |
| `collection_show` | read | `name` |
| `collection_create` | write | **`name`**, `kind` (bullets, records, tracker), `description`; or `line` instead of name and kind (as typed on the tile: `Name`, `records: Name`, `tracker: Name`) |
| `collection_add` | write | **`name`**, **`entry`**, or `line` instead of entry (`key: value; key: value`, or plain text, stored as `{"text": ...}`) |
| `collection_record_edit` | write | **`name`**, **`id`** (the record's `_id`, or a unique prefix), `entry` (all the new fields) or `line` |
| `collection_record_remove` | write | **`name`**, **`id`** |
| `collection_rename` | write | **`name`**, **`to`** |
| `collection_describe` | write | **`name`**, `description` (empty clears it) |
| `collection_delete` | write | **`name`** |
| `collection_convert` | write | **`name`** (a records collection), `to` (tracker), `dry_run`, `name_field`, `dates_field` |
| `track` | write | **`tracker`**, `date`, `on` |
| `stats` | read | `month` |
| `history` | read | **`id`** |
| `stale` | read | `days`, `migrations` |
| `export` | write | `target` |
| `paths` | read | |
| `upgrade` | write | |

Ids are the entries' 8-character ids; a unique prefix works. Dates take
`YYYY-MM-DD`, `today`, `tomorrow` or `yesterday`, months `YYYY-MM`, `this`,
`next` or `last`, in the journal's `timezone` setting. Conduit may run as a
service in UTC, so bujo never uses the process's time zone.

## Views

Eight views, each meant to be a tile. In ritual order:

| View | Shows |
|---|---|
| `ritual` | Until the day is set: tasks carried from earlier days, items due from the future log, the month's tasks not yet on a day, today so far, and the "Day is set" button. From `evening_from` (default 17:00) until the day is closed: today's tasks with "n of m decided", the lines written about the day with a line to add one, and "Close the day". Otherwise one line. |
| `today` | Today's log in the order it was written, nested entries under their parent, with the capture line. |
| `month` | The month's theme and focus, the events still to come, the month's task page, the goals. |
| `future` | One list per month ahead, then someday. Only what is still open is drawn: a row that was pulled, finished or struck leaves the tile once its action has run; `bujo history` and `bujo stats` still have it. |
| `migration` | Last month's tasks that still have no mark. One line once last month is settled. |
| `trackers` | A row of squares per tracker for the last 15 days, then a "New tracker" line. |
| `collections` | The index of every collection as a folder row (name, description, kind, count) and a "New collection" line. Nothing else: no entry, record or mark is ever drawn on this tile. |
| `stale` | Open tasks first logged many days ago or migrated many times, except those now sitting on a later day or month: they come back when that date arrives. The `stale` tool and `bujo stale` list them all. |

A ninth view, `collection`, is a sheet (Conduit's plugins.md, Sheets), not
a tile: the manifest marks it `"sheet": true` and it is drawn with the
argument `name` when a folder row is opened. See Collection sheets below.

A marked row stays on its page with its glyph: `bujo-done`, `bujo-migrated`
(with "→ Dec 16" where the copy went), `bujo-scheduled`, `bujo-struck`.
Signifiers sit in the row's `signifiers`, a struck row has `struck`, a
nested one `indent`.

### Gestures

Every row action is a Conduit `plugin` action with effect `keep` and a
`pending_icon`, whose `args` carry `{"id": "{{item.ref}}"}`; the row's `ref`
is the entry's id. The list's `slider` gives the stops of the phase slider
in the same order.

| Action | Tool call | Offered on |
|---|---|---|
| `done` | `complete` | open tasks (also the bullet's tap) |
| `reopen` | `reopen` | done and struck rows (a done bullet's tap) |
| `tomorrow` | `migrate` to tomorrow | open tasks and events on a day |
| `today` | `migrate` to today | carried tasks, collection tasks |
| `month` | `migrate` to this month's task page | last month's tasks |
| `later` | `schedule`, with a menu of when (`options`: next week, the next three months, someday) | open tasks |
| `strike` | `cancel` | anything not yet marked |
| `rewrite` | `migrate` with `rewrite: "{{input.text}}"` | a task migrated `rewrite_after` times; it replaces the move. A task already on the page it would move to keeps its place and takes the new words |
| `task` | `edit` with type task | notes |
| `pull` | `pull` to today | due future items, the month's tasks |
| `pullmonth`, `push` | `pull` to the month, `schedule` with month `+1` | future log items |
| `priority`, `inspiration`, `explore` | `signify` (toggles) | the hold menu |

A migrated or scheduled row offers nothing: its open copy is elsewhere.

The capture line is the list's `compose`, calling `log` with
`{"text": "{{input.text}}"}` (on the month page with `scope: month`, on a
collection with `collection`). The evening's line calls `reflect` and
carries `icon: bujo-note`: a reflection is a note whatever it starts with.
`*`, `!` and `?` at its start are still its signifiers, and are taken out
of its words (`store.ParseMarked`). The lines written so far are the rows
of that list (`bujo-ritual-reflection`): notes that can be struck or marked.
Buttons are `action` nodes with a `plugin`
handler: "Day is set" and "Close the day" call `review_close`, a tracker
square calls `track` with its day.

Trackers and collections are made and filled from their tiles, with no
agent turn and only these list words, so an older client does it too:

| Line | Tool call |
|---|---|
| "New tracker" under the trackers | `collection_create` with `kind: tracker` |
| "New collection" under the index | `collection_create` with `line`: `Packing list` is a page of bullets, `records: Gifts` a records collection, `tracker: Stretch` a tracker |
| "Add to *name*" in a bullets collection's sheet | `log` with `collection` (the first line of an empty one too) |
| "Add to *name*" in a records collection's sheet | `collection_add` with `line` |

A typed record is `key: value; key: value` (split at each `;`, then at the
first `:`), or plain text without a colon, kept as `{"text": ...}`. At most
20 fields, names of letters, digits, spaces, `-` and `_` up to 40
characters, values up to 300. A line that is none of these is refused with
the reason, which the client shows on the line.

Ticking stays on the trackers tile; a tracker's row in the index opens to
its marks.

### Collection sheets

Every folder row of the `collections` tile carries
`sheet: {view: "collection", args: {name: <slug>}}`, and a client that
opens sheets shows the collection over the home screen when the row is
tapped. For a gateway that does not list `surface.sheet.v1` in the view
request's `supports` (an older gateway, or a request on stdin without it)
the SDK takes those out, so the rows are plain and open nothing; the
content is then reached through the tools and the CLI only. Run by hand at
a terminal, `bujo conduit view collections` draws the full scene. The tile
is the same either way: names, kinds, descriptions and counts.

What the sheet draws, by kind:

| Kind | Rows | Row menu (hold; right-click on a Mac) |
|---|---|---|
| bullets | The page's entries as journal bullets, with the same tap, slider and swipe gestures as the day's log, and an "Add to *name*" line | Edit (`edit`; the prompt starts with the entry's text) and Strike (`cancel`) beside the journal's marks. An entry is never deleted: striking keeps it on the page with a line through it, and Reopen undoes it |
| records | One row per record: the title is its `name`, `title`, `text` or first text field, the other fields are the subtitle. A record whose title or subtitle had to be cut short has every field in the row's detail; a shorter one has no detail, so its menu offers no Details. 100 records a page, newest first, with "Older" and "Newer" rows that open the next page, so every record is reachable. An "Add to *name*" line takes `key: value; key: value` | Edit (`collection_record_edit`; the prompt starts with the record as `key: value; …`, the row's `input_text`) and Remove (`collection_record_remove`, asked first) |
| tracker | The last 15 days as squares that tick, the count of days marked, and the marks by month | none |

Under the rows, "This collection" has Rename (`collection_rename`), Edit
description (`collection_describe`; the sheet cannot clear a description,
since an empty line is not sent: use the tool or the CLI) and Delete
collection (`collection_delete`, asked first). Each is a row whose tap
opens the prompt or the question.

Removing a record takes it out of `collections/<slug>.json`; deleting a
collection takes out its index entry, its file and, for a tracker, its
marks, in one commit. Neither is kept anywhere in the journal's files,
and both stay in its git history: `git revert` of that commit brings the
record or the collection back. The row's undo window (5 seconds) cancels
the call before it is made.

A sheet whose collection is gone (deleted from here or from somewhere
else) draws one line saying so. A rename keeps the collection's slug, the
sheet's argument, so the open sheet shows the new name in place.

**Record ids.** Every record carries `_id`, 8 hex characters, given when
it is added. It is the store's own field: it is not part of a record's
fields in the views, in `collection_convert` or in a typed line, and
editing a record keeps it. `bujo upgrade` gives one to every record that
has none, in one commit of its own; running it again changes nothing.
Until then the sheet still lists such records, without Edit and Remove,
under a note and a "Give them ids" button that calls `upgrade`.

### Habits kept as records

`collection convert` turns a records collection of habits into trackers:
one tracker per distinct value of the name field (`name`, `habit`,
`title`, `tracker` or `text`, or `--name-field`), marked on the days the
dates field holds (the one field whose values are all days, or
`--dates-field`): a day `YYYY-MM-DD` or a timestamp, a list of them, a
string of them, or an object of day → done (`true`, `1`, `x`, `yes`,
`done`). The records collection is left as it is. A tracker of the same
name gets only the missing days, so a second run changes nothing; a run
that changes something is one commit. It refuses, listing the records'
fields, when it cannot tell which field is which.

```bash
bujo collection convert Habits --to tracker --dry-run   # says what it would make
bujo collection convert Habits --to tracker
```

## Concurrency

Conduit may run several bujo processes at once: parallel read calls, a
write beside them, the `conduit plugins` CLI, and your own `bujo` commands.
So every bujo command, except `init`, `version`, `help`, `paths`,
`completion`, the plugin's manifest and its `paths` tool, works like this:

- It holds an exclusive `flock` on the journal directory for the whole
  command (the SDK's `lock` package, through `internal/store/lock.go`). It
  waits up to 10 seconds, then fails with "journal … is busy".
- It writes each file through a temporary file of its own
  (`os.CreateTemp` beside the target), then renames it into place.

Every write is also one git commit in the journal covering every file it
changed, so the agent's and your taps' changes show in `git log` and can be
reverted.

## Code

- `cmd/conduit.go`: the `conduit` command (manifest, call, view), served
  by the SDK's `plugin.Main`.
- `cmd/tools.go`: the CLI commands, generated from the tool definitions.
- `internal/conduit/plugin.go`: the plugin (`Journal.Plugin`), its tools
  and which errors are refusals.
- `internal/conduit/paths.go`: where the journal is (`datadir`) and the
  `paths` report.
- `internal/conduit/views.go`, `collections.go`: the scenes and their
  actions.
- `internal/store/`: the journal (`store.go` files and commits,
  `entries.go` entries and moves, `pages.go` collections, trackers, months
  and reviews, `upgrade.go`, `rapid.go` the rapid-logging parser).
- Tests:
  - `internal/conduit/plugin_test.go`: the manifest, every tool, every view
    checked against Conduit's scene rules, and each gesture run as Conduit
    runs it.
  - `internal/conduit/sdk_test.go`: the SDK's plugin checks on an empty and
    a full journal, every sheet for each kind of gateway, and golden files
    of the main tiles (`UPDATE_GOLDEN=1 go test ./internal/conduit` writes
    them).
  - `cmd/gateway_test.go`: the built binary through the SDK's stand-in
    gateway: agent calls, a tap, refusals, `paths`, a current and a legacy
    gateway's views, and a fault.
  - `cmd/integration_test.go`: the built binary end to end: every command,
    the views and a tap over the protocol, the upgrade, parallel writes.

To try a change with a real model and a rich client, without touching your
own journal or Conduit, use a Conduit sandbox install. Conduit's
[docs/sandbox.md](https://github.com/jefflaplante/conduit/blob/main/docs/sandbox.md)
has a bujo example.
