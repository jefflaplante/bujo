# bujo as a Conduit plugin

[Conduit](https://github.com/jefflaplante/conduit) is an AI-agent gateway.
bujo speaks its plugin protocol (version 1), so Conduit's agent can read and
change your journal, and a Conduit rich client can show today's log as a
home tile you swipe. This page covers what bujo provides and how it is
built. For installing and configuring it in Conduit, see Conduit's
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
  "tiles": ["today", "stale"]
}]}
```

## The `conduit` command

Conduit runs bujo once per request and reads one JSON document from stdout:

```sh
bujo conduit manifest                     # tools, views and the agent's guide
echo '{"protocol":1,"args":{"text":"Water plants"}}' | bujo conduit call add
bujo conduit view today                   # today's log as a Conduit scene
```

- `manifest` fails (exit 1, a message on stderr) when the directory has no
  journal. Conduit then lists the plugin as not loaded and creates nothing.
- `call` prints `{"ok": true, "content", "data", "changed"}`, or
  `{"ok": false, "error"}` for a refusal the model should read (an unknown
  id, a task that is not open). A non-zero exit means something broke.
- `changed` names the views a call changed (`today`, `stale`), so Conduit
  redraws their tiles.

## Tools

Conduit names them `bujo_<tool>`. Required arguments are in bold.

| Tool | Effect | Arguments |
|---|---|---|
| `add` | write | **`text`**, `type` (task, event, note), `date`, `time`, `priority`, `tags` |
| `list` | read | `date`, `from`, `to`, `type`, `status`, `tag` |
| `complete` | write | **`id`** |
| `cancel` | write | **`id`** |
| `migrate` | write | **`id`**, `to` (default tomorrow), or `future` with `month` and `category` |
| `search` | read | **`query`**, `scope` (daily, future, all) |
| `stale` | read | `days`, `migrations` (default: the journal's thresholds) |
| `future_list` | read | `month`, `status` |
| `future_add` | write | **`text`**, `month`, `date`, `category`, `priority`, `tags` |
| `future_complete` | write | **`id`** |
| `monthly_show` | read | `month` |
| `monthly_set` | write | `month`, `theme`, `goals`, `focus`, `reflection` |
| `collection_show` | read | `name` |
| `collection_add` | write | **`name`**, **`entry`** |

Ids are the entries' 8-character ids; a unique prefix works. Dates take
`YYYY-MM-DD`, `today`, `tomorrow` or `yesterday`, in the journal's
`timezone` setting. Conduit may run as a service in UTC, so bujo never uses
the process's time zone.

## Views

| View | Shows | Row swipes |
|---|---|---|
| `today` | Today's log: open tasks, then events and notes; the title counts open and done tasks | tasks: Done (`complete`), Tomorrow (`migrate`), Cancel (`cancel`) |
| `stale` | Open tasks open for many days or migrated many times, oldest first | the same three |

Each row's `ref` is the entry's id. Every swipe is a Conduit `plugin`
action whose `args` are `{"id": "{{item.ref}}"}`. The action calls the tool
with no model turn, then Conduit redraws the tile. Events and notes have no
swipes.

## Concurrency

Conduit may run several bujo processes at once: parallel read calls, a
write beside them, the `conduit plugins` CLI, and your own `bujo` commands.
So every bujo command, except `init`, `version`, `help`, `manifest` and
`completion`, works like this:

- It holds an exclusive `flock` on the journal directory for the whole
  command (`internal/store/lock_unix.go`). It waits up to 10 seconds, then
  fails with "journal … is busy".
- It writes each file through a temporary file of its own
  (`os.CreateTemp` beside the target), then renames it into place.

Every write is also a git commit in the journal, so the agent's changes
show in `git log` and can be reverted.

## Code

- `cmd/conduit.go`: the `conduit` command (manifest, call, view).
- `internal/conduit/protocol.go`: the protocol's JSON types.
- `internal/conduit/plugin.go`: the manifest, tools and argument checks.
- `internal/conduit/views.go`: the `today` and `stale` scenes.
- Tests:
  - `internal/conduit/plugin_test.go`
  - `cmd/conduit_test.go`: the built binary end to end, 8 parallel adds,
    and the manifest without a journal.

To try a change with a real model and a rich client, without touching your
own journal or Conduit, use a Conduit sandbox install. Conduit's
[docs/sandbox.md](https://github.com/jefflaplante/conduit/blob/main/docs/sandbox.md)
has a bujo example.
