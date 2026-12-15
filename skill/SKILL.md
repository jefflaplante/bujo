---
name: bujo
description: >
  Manage your Bullet Journal via the bujo CLI. Data is stored as structured JSON
  in ~/.bujo/ (git-tracked). Export to Obsidian when requested. Always render output
  as markdown for chat display — never show raw JSON.
tool: skill_bujo
actions:
  - log
  - add
  - list
  - complete
  - reopen
  - cancel
  - migrate
  - schedule
  - pull
  - review
  - reflect
  - stale
  - search
  - monthly
  - future
  - collection
  - track
  - export
  - init
---

# BuJo Skill

## Quick Reference

```bash
# Log entries (rapid logging: . task, o event, - note; * ! ? signifiers)
bujo log "Fix sprinkler zone 3 #home"
bujo log "o Dentist @14:00" --date 2026-03-30
bujo log "* . Renew the Acme certificate"
bujo log "Plan the trip" --scope month

# List and query
bujo list
bujo list --date yesterday
bujo list --scope month
bujo search acme
bujo future list

# Give a task its mark
bujo complete 7d1f
bujo cancel 7d1f
bujo migrate 7d1f                  # tomorrow
bujo migrate 7d1f --to month
bujo schedule 7d1f --month next
bujo migrate 7d1f --rewrite "..."  # required after three migrations
bujo reopen 7d1f

# Reflection
bujo review status
bujo review close --kind morning
bujo reflect "One line about today"
bujo review close
bujo stale

# Monthly log, collections, trackers
bujo monthly show
bujo monthly set --theme "..." --goals "a,b"
bujo collection show
bujo collection create "Walk Rex" --kind tracker
bujo track "Walk Rex"

# Export to Obsidian, upgrade an old journal
bujo export
bujo upgrade
```

## Behavior Rules

1. **Always use the bujo CLI**, never edit the JSON files directly
2. **Output is Markdown** by default; `--json` is for scripts
3. **Ids support prefix match**: `7d1f` matches `7d1ff01f`
4. **Every change is a git commit** in the journal
5. **Nothing rolls over by itself.** Never migrate tasks in bulk unasked:
   each open task is the owner's decision (done, migrated, scheduled, struck)
6. **A task migrated three times must be rewritten** to move again. Ask
   whether it is still worth doing before you rewrite it
7. **Export is on demand**: run `bujo export` when asked to sync with Obsidian

## Data Location

- JSON data: `~/.bujo/` (a git repository)
- Obsidian export: the `obsidian_export_path` in `bujo config show`
