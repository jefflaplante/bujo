// Package model holds the journal's data types as they are stored on disk.
package model

import (
	"encoding/json"
	"time"
)

// Layout is the on-disk layout this version reads and writes: entries
// sharded by month (entries/YYYY-MM.json). Layout 0 is the single daily.json
// of earlier versions; `bujo upgrade` converts it.
const Layout = 2

// EntryType is the bullet: what kind of thing an entry is.
type EntryType string

const (
	TypeTask  EntryType = "task"
	TypeEvent EntryType = "event"
	TypeNote  EntryType = "note"
)

// ValidType reports whether t is a known entry type.
func ValidType(t EntryType) bool {
	return t == TypeTask || t == TypeEvent || t == TypeNote
}

// EntryStatus is what became of an entry.
type EntryStatus string

const (
	StatusOpen      EntryStatus = "open"
	StatusCompleted EntryStatus = "completed"
	// StatusMigrated: moved forward. The entry stays on its page with the
	// mark; an open copy lives on the target page.
	StatusMigrated EntryStatus = "migrated"
	// StatusScheduled: sent to the future log, where the open copy lives.
	StatusScheduled EntryStatus = "scheduled"
	StatusCancelled EntryStatus = "cancelled"
	// StatusLogged is the resting state of events and notes.
	StatusLogged EntryStatus = "logged"
)

// Statuses lists every status, for argument checks and schemas.
var Statuses = []EntryStatus{StatusOpen, StatusCompleted, StatusMigrated, StatusScheduled, StatusCancelled, StatusLogged}

// Scope says which kind of page an entry is on.
type Scope string

const (
	ScopeDay        Scope = "day"        // a day's log (Date)
	ScopeMonth      Scope = "month"      // a month's task page (Month)
	ScopeFuture     Scope = "future"     // the future log (Month and Date optional)
	ScopeCollection Scope = "collection" // a bullets collection (Collection)
)

// Signifiers are the marks in the margin, left of the bullet.
const (
	SigPriority    = "priority"
	SigInspiration = "inspiration"
	SigExplore     = "explore"
)

// Signifiers lists the known signifiers in display order.
var Signifiers = []string{SigPriority, SigInspiration, SigExplore}

// Entry is one bullet on one page. A task that is migrated or scheduled is
// copied: the original keeps its page and gets the mark, the copy is a new
// entry with From naming the original and the same Thread.
type Entry struct {
	ID string `json:"id"`
	// Thread is the id of the first copy; every copy carries it.
	Thread string `json:"thread"`
	// From is the id of the copy this one was written from.
	From  string `json:"from,omitempty"`
	Scope Scope  `json:"scope"`
	// Date is the day (YYYY-MM-DD) of a day entry, or the target day of a
	// future entry.
	Date string `json:"date,omitempty"`
	// Month (YYYY-MM) is the page of a month entry, or the target month of a
	// future entry (empty = someday).
	Month string `json:"month,omitempty"`
	// Collection is the slug of the collection a collection entry is in.
	Collection string      `json:"collection,omitempty"`
	Type       EntryType   `json:"type"`
	Text       string      `json:"text"`
	Time       string      `json:"time,omitempty"` // HH:MM
	Status     EntryStatus `json:"status"`
	Signifiers []string    `json:"signifiers"`
	// Parent is the id of the entry this one is nested under, on the same page.
	Parent string `json:"parent,omitempty"`
	// Seq is the logging order within the page.
	Seq       int        `json:"seq"`
	Tags      []string   `json:"tags"`
	Created   time.Time  `json:"created"`
	Completed *time.Time `json:"completed,omitempty"`
	Cancelled *time.Time `json:"cancelled,omitempty"`
}

// UnmarshalJSON also reads the `priority: true` of earlier versions as the
// priority signifier, and never leaves the list fields nil.
func (e *Entry) UnmarshalJSON(data []byte) error {
	type plain Entry
	aux := struct {
		*plain
		Priority bool `json:"priority"`
	}{plain: (*plain)(e)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.Priority && !e.Has(SigPriority) {
		e.Signifiers = append([]string{SigPriority}, e.Signifiers...)
	}
	if e.Signifiers == nil {
		e.Signifiers = []string{}
	}
	if e.Tags == nil {
		e.Tags = []string{}
	}
	return nil
}

// Has reports whether the entry carries the signifier.
func (e Entry) Has(sig string) bool {
	for _, s := range e.Signifiers {
		if s == sig {
			return true
		}
	}
	return false
}

// Page names the page an entry is on: entries with the same page share one
// seq order.
func (e Entry) Page() string {
	switch e.Scope {
	case ScopeMonth:
		return "month:" + e.Month
	case ScopeFuture:
		return "future"
	case ScopeCollection:
		return "collection:" + e.Collection
	}
	return "day:" + e.Date
}

// Event is one line of events/YYYY.jsonl: a change to one entry.
type Event struct {
	At         time.Time   `json:"at"`
	ID         string      `json:"id"`
	Thread     string      `json:"thread"`
	Type       EntryType   `json:"type"`
	FromStatus EntryStatus `json:"from_status,omitempty"`
	ToStatus   EntryStatus `json:"to_status"`
	// Action is the command: add, complete, reopen, edit, signify, cancel,
	// migrate, schedule, pull.
	Action string `json:"action"`
	// Origin is cli, tap (a gesture on a client, no model) or agent.
	Origin string `json:"origin"`
	Scope  Scope  `json:"scope"`
}

// MonthlyLog is a month's editorial content.
type MonthlyLog struct {
	Month      string    `json:"month"` // YYYY-MM
	Theme      string    `json:"theme,omitempty"`
	Goals      []string  `json:"goals,omitempty"`
	Focus      string    `json:"focus,omitempty"`
	Reflection string    `json:"reflection,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

// MonthlyFile is monthly.json.
type MonthlyFile struct {
	Months []MonthlyLog `json:"months"`
}

// Collection kinds.
const (
	KindBullets = "bullets" // a page of entries
	KindRecords = "records" // freeform JSON objects (birthdays, bills)
	KindTracker = "tracker" // one mark per day, kept in trackers.json
)

// CollectionMeta describes a collection in the index (collections.json).
type CollectionMeta struct {
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Kind        string    `json:"kind"`
	Description string    `json:"description,omitempty"`
	File        string    `json:"file,omitempty"` // empty for a tracker
	Created     time.Time `json:"created"`
}

// CollectionsIndex is collections.json.
type CollectionsIndex struct {
	Collections []CollectionMeta `json:"collections"`
}

// Page is one file of entries: a month shard (entries/YYYY-MM.json), the
// future log (future.json) or a collection (collections/<slug>.json, which
// holds Entries for kind bullets and Records for kind records).
type Page struct {
	Month   string           `json:"month,omitempty"`
	Name    string           `json:"name,omitempty"`
	Kind    string           `json:"kind,omitempty"`
	Entries []Entry          `json:"entries"`
	Records []map[string]any `json:"records,omitempty"`
}

// Tracker is one tracker's marks: the days it was done, sorted.
type Tracker struct {
	Slug string   `json:"slug"`
	Days []string `json:"days"`
}

// TrackersFile is trackers.json.
type TrackersFile struct {
	Trackers []Tracker `json:"trackers"`
}

// Review kinds.
const (
	ReviewMorning = "morning" // "the day is set"
	ReviewDay     = "day"     // the evening close
	ReviewMonth   = "month"   // the monthly migration
)

// Review records that a day or month was closed (or a morning set).
type Review struct {
	Kind string `json:"kind"`
	// Key is the day (YYYY-MM-DD) or, for kind month, the month (YYYY-MM).
	Key      string    `json:"key"`
	ClosedAt time.Time `json:"closed_at"`
	// Forced: closed while tasks were still undecided.
	Forced bool `json:"forced,omitempty"`
	// Reflection is the id of the note the reflection was saved as.
	Reflection string `json:"reflection,omitempty"`
}

// ReviewsFile is reviews.json.
type ReviewsFile struct {
	Reviews []Review `json:"reviews"`
}

// Config is config.json.
type Config struct {
	// Layout is the on-disk layout version; absent means the single
	// daily.json of earlier versions.
	Layout                 int    `json:"layout,omitempty"`
	ObsidianExportPath     string `json:"obsidian_export_path"`
	AutoExportOnCommit     bool   `json:"auto_export_on_commit"`
	StaleThresholdDays     int    `json:"stale_threshold_days"`
	NagThresholdMigrations int    `json:"nag_threshold_migrations"`
	DailyLogTime           string `json:"daily_log_time"`
	Timezone               string `json:"timezone"`
	// RewriteAfter: a task migrated this many times can only be migrated
	// again by rewriting it. Absent = 3; 0 = never ask.
	RewriteAfter *int `json:"rewrite_after,omitempty"`
	// EveningFrom (HH:MM) is when the ritual view turns to the evening
	// reflection. Absent = 17:00.
	EveningFrom string `json:"evening_from,omitempty"`
}

// RewriteLimit is RewriteAfter with its default.
func (c Config) RewriteLimit() int {
	if c.RewriteAfter == nil {
		return 3
	}
	return *c.RewriteAfter
}

// Evening is EveningFrom with its default.
func (c Config) Evening() string {
	if c.EveningFrom == "" {
		return "17:00"
	}
	return c.EveningFrom
}
