---
name: bujo
description: >
  Manage your Bullet Journal via the bujo CLI. Data is stored as structured JSON
  in ~/.bujo/ (git-tracked). Export to Obsidian when requested. Always render output
  as markdown for chat display — never show raw JSON.
tool: skill_bujo
actions:
  - add
  - list
  - complete
  - cancel
  - migrate
  - stale
  - search
  - monthly
  - future
  - collection
  - export
  - init
---

# BuJo Skill

## Quick Reference

```bash
# Add entries
bujo add --type task --text "Fix sprinkler zone 3" --priority --tags home,yard
bujo add --type event --text "Dentist" --date 2026-03-30 --time 14:00
bujo add --type note --text "The dog got out of the yard again"

# List and query
bujo list                          # today's entries
bujo list --date 2026-03-28        # specific date
bujo list --from 2026-03-25 --to 2026-03-28  # date range
bujo list --status open --type task

# Complete / Cancel
bujo complete <id>                 # prefix match OK (e.g. "7d1f")
bujo cancel <id>

# Migrate tasks
bujo migrate <id> --to 2026-03-29
bujo migrate <id> --future --month 2026-06

# Stale task check (nag report)
bujo stale                         # uses config thresholds
bujo stale --days 7 --migrations 3

# Search across daily + future
bujo search "sprinkler"

# Monthly log
bujo monthly show --month 2026-03
bujo monthly set --month 2026-03 --theme "Ship it" --goals "Goal1,Goal2"

# Future log
bujo future list
bujo future add --text "Conference prep" --month 2026-06 --category work
bujo future complete <id>

# Collections
bujo collection list
bujo collection show Birthdays
bujo collection add Birthdays --entry '{"name":"Alice","date":"2025-06-15"}'
bujo collection create "Wishlist" --description "Things I want"

# Config
bujo config show
bujo config set stale_threshold_days 7

# Export to Obsidian
bujo export                        # uses config path
bujo export --target /tmp/test     # override target
bujo export --verbose

# Initialize (first time only)
bujo init
bujo init --dir ~/my-journal
```

## Behavior Rules

1. **Always use bujo CLI** — never edit JSON files directly
2. **Output is always markdown** — the CLI renders markdown by default
3. **IDs support prefix match** — `7d1f` matches `7d1ff01f`
4. **Every mutation auto-commits** — git history is built in
5. **Export is on-demand** — run `bujo export` when the user asks to sync with Obsidian
6. **Stale check in briefings** — run `bujo stale` during morning briefing cron

## Data Location

- JSON data: `~/.bujo/` (git repo, auto-committed)
- Obsidian export: `/path/to/obsidian/BuJo` (NFS mount)

## Cron Jobs

```
# Morning daily log (06:00 PT)
bujo add --type note --text "Daily log started" --quiet

# Stale task check (06:15 PT, feeds into morning briefing)
bujo stale

# Export to Obsidian (hourly, if NFS available)
bujo export --quiet
```

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | General error |
| 2 | Ambiguous ID prefix |
| 3 | Entry not found |
| 4 | Uninitialized repo |
| 5 | NFS/export target unavailable |
