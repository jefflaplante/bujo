# bujo

A CLI bullet journal. JSON source of truth, Markdown export for Obsidian.

## Quick Start

```bash
# Build and install to ~/.local/bin
make install

# Initialize a new bujo data directory
bujo init

# Log your first task
bujo log "Try out bujo"

# See today's log
bujo list
```

## Install

```bash
# Build + install to ~/.local/bin (must be on PATH)
make install

# Or build only (binary stays in repo root)
make build

# Uninstall
make uninstall
```

Requires Go 1.21+. No other dependencies.

### Makefile Targets

```
  build          Build the bujo binary
  install        Build and install to ~/.local/bin
  uninstall      Remove installed binary
  test           Run all tests (verbose)
  test-short     Run tests without verbose output
  test-cover     Run tests with coverage report
  vet            Run go vet
  lint           Run all static checks
  clean          Remove build artifacts
  run            Build and run with args: make run ARGS="add 'Buy milk'"
  version        Show version that would be embedded
  help           Show this help
```

## Usage

Every command has `--help`. Ids are 8 characters; a unique prefix works.
Dates take `YYYY-MM-DD`, `today`, `tomorrow` or `yesterday`; months take
`YYYY-MM`, `this`, `next` or `last`.

### Rapid logging

```bash
bujo log "Renew the Acme certificate"        # a task (the default)
bujo log "o Standup @09:30"                  # an event with a time
bujo log "- Paint colour is on the tin"      # a note
bujo log "* . Draft the capacity plan #ops"  # priority, with a tag
bujo log "Plan the January trip" --scope month           # this month's task page
bujo log "Seal the deck" --collection "Home projects"    # a collection's page
bujo log "Outline the sections" --parent 7d1f            # nested under an entry
```

A leading `.` `o` `-` picks task, event or note; a leading `*` `!` `?` marks
priority, inspiration or explore. `bujo add` takes the same fields as flags.

### Pages

```bash
bujo list                          # today's log, in the order it was written
bujo list --date yesterday
bujo list --from 2026-12-01 --to 2026-12-07
bujo list --scope month            # this month's task page
bujo future list                   # later months and someday
bujo collection show "Home projects"
bujo search acme
```

### A task gets a mark

A task is open until you decide it. A marked task stays on its page, as on
paper.

```bash
bujo complete 7d1f                 # done
bujo reopen 7d1f                   # take back a complete or a cancel
bujo cancel 7d1f                   # struck: no longer worth doing
bujo migrate 7d1f                  # to tomorrow; the old day keeps the mark
bujo migrate 7d1f --to month       # to this month's task page
bujo migrate 7d1f --collection "Home projects"
bujo schedule 7d1f --month next    # into the future log
bujo pull 9a2c                     # a future or month entry onto today
bujo edit 7d1f --text "Renew both certificates"
bujo signify 7d1f --signifier priority
bujo history 7d1f                  # every copy the task left, and each change
```

Migrating writes an open copy on the target and leaves the original marked,
so one task can have several entries in one thread. A task migrated three
times is refused until you write it out again:

```bash
bujo migrate 7d1f --rewrite "Buy an E27 bulb and fit it"
```

That cost is deliberate; `bujo config set --rewrite-after 0` turns it off.
Rewriting a task onto the page it is already on changes its words in place.
Nothing rolls over by itself.

### Reflection

```bash
bujo review status                 # what on today is still undecided
bujo review close --kind morning   # "the day is set"
bujo reflect "Slow start, good finish"
bujo review close                  # close the day; refused while tasks are open
bujo review close --force
bujo review status --kind month --month last
bujo stale                         # tasks that keep being put off
bujo stats                         # the month in numbers
```

### Monthly log, collections, trackers

```bash
bujo monthly show
bujo monthly set --theme "Ship the journal" --goals "Finish the tool,Read two books"
bujo future add "Trip to the coast" --month 2027-01
bujo collection create "Home projects"                 # a page of bullets
bujo collection create "Walk Rex" --kind tracker       # one mark per day
bujo track "Walk Rex"                                  # toggle today
bujo collection add Birthdays --entry '{"name":"Rex","date":"January 1"}'
bujo collection add Birthdays --line 'name: Acme; date: January 1'   # the same, typed
bujo collection create --line 'records: Gifts'                  # a kind before the name
bujo collection record_edit Birthdays --id 3fa9 --line 'name: Acme; date: January 2'
bujo collection record_remove Birthdays --id 3fa9      # gone from the files, kept in git history
bujo collection rename Gifts --to "Gift ideas"
bujo collection describe Gifts --description "For the holidays"
bujo collection delete Gifts                           # everything in it; git revert brings it back
bujo collection convert Habits --to tracker --dry-run   # records of habits into trackers
```

### Export and upgrade

```bash
bujo export                        # Markdown for Obsidian, to the configured path
bujo export --target /tmp/vault
bujo upgrade                       # convert a journal from the old single-file layout
```

A journal written by an older bujo (one `daily.json`) must be upgraded
once; every other command says so. The upgrade is one commit and running
it again changes nothing. On an up-to-date journal `bujo upgrade` also
gives every record of a records collection the id (`_id`) that editing
and removing one record needs.

Each export maintains three shortcut symlinks in the vault root —
`TODAY.md`, `WEEK.md`, and `MONTH.md` — pointing at the current day,
ISO week, and month files, so Obsidian links never go stale. Existing
regular files are never replaced, and no dangling links are created
when a target file doesn't exist yet.

## Data Directory

Default: `~/.bujo/` (override with `--dir` flag or `BUJO_DIR` env var).

```
~/.bujo/
├── entries/2026-12.json   # one file per month: day entries and the month's task page
├── future.json            # the future log
├── monthly.json           # theme, goals, focus, reflection per month
├── collections.json       # index of collections
├── collections/           # one file per bullets or records collection
├── trackers.json          # the days each tracker is marked
├── reviews.json           # days set, days closed, months closed
├── events/2026.jsonl      # one line per change: what, when, by cli, tap or agent
└── config.json            # layout version, time zone, thresholds, export target
```

The data directory is a git repository. Every command that changes
something is one commit, and it rewrites only the month it touches.

`bujo paths` (add `--json` for a script) shows the directory a run would
use, what chose it (`--dir`, `BUJO_DIR` or the default), its config file,
the export target, and every other journal it finds on the machine, with a
warning when there is one. It locks and creates nothing. The Conduit
plugin answers the same question for itself, so the two can be compared:

```bash
bujo paths                         # what a command typed here would use
conduit plugins call bujo paths    # what the plugin uses
```

## Design Principles

- **JSON is the source of truth** — never parse Markdown
- **Obsidian Markdown is a one-way export** — generated, never read back
- **Every mutation auto-commits** to the local git repo
- **Markdown output by default** — use `--json` for scripting
- **Self-documenting** — every command has `--help` with examples
- **No external dependencies** — just Go stdlib + Cobra

## AI Agent Integration

### Conduit plugin

bujo is a Conduit plugin (protocol 1). Conduit runs it once per request and
gets typed tools (`bujo_log`, `bujo_list`, `bujo_complete`, …) instead of
driving the CLI through a shell. Every command above is also a tool with the
same arguments:

```bash
bujo conduit manifest                     # tools, views and a guide for the agent, as JSON
echo '{"protocol":1,"args":{"text":"Water plants"}}' | bujo conduit call log
bujo conduit view today                   # today's log as a Conduit surface scene
```

Declare it in Conduit's config:

```json
"plugins": {"entries": [{"name": "bujo", "path": "/home/me/.local/bin/bujo",
                         "tiles": ["ritual", "today", "month", "future",
                                   "migration", "trackers", "collections", "stale"]}]}
```

`tiles` puts the journal's pages on the rich client's home screen, redrawn
whenever a call changes them. Tap a bullet to complete it, swipe or drag it
to migrate, schedule or strike it, type a line to log one; each gesture is
one bujo call, with no agent turn.

`BUJO_DIR` can be passed through the entry's `env`. Dates such as "today"
follow the journal's `timezone` setting, not the time zone Conduit runs in.
Run `bujo init` first: on a directory without a journal `bujo conduit
manifest` fails, so Conduit lists the plugin as not loaded with the reason
(nothing is created, so a mistyped `BUJO_DIR` never starts an empty journal).
The exception is a household member's own instance (the entry has
`"private_data": true` and `"members": "own"`): it keeps a journal of its own in
the member's private directory, made at their first use, ignores `BUJO_DIR`,
and has no `export`.
Each command locks the journal, so Conduit's parallel calls and your own CLI
use are safe together.
Tools, views, gestures, locking and the code: [docs/conduit.md](docs/conduit.md).
The protocol is described in Conduit's `docs/plugins.md`; bujo serves it
through the shared [aegis-plugin-sdk](https://github.com/jefflaplante/aegis-plugin-sdk).

### Skill file

The `skill/` directory contains a SKILL.md that maps natural language intents to CLI commands, for agents without plugin support. Drop `skill/SKILL.md` into the agent's skill search path.

## Global Flags

| Flag | Env Var | Default | Description |
|------|---------|---------|-------------|
| `--dir` | `BUJO_DIR` | `~/.bujo` | Data directory path |
| `--json` | — | `false` | Output as JSON instead of Markdown |
| `--quiet` | — | `false` | Suppress non-essential output |
| `--verbose` | — | `false` | Verbose output |

## License

MIT
