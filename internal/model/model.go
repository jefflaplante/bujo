package model

import "time"

// --- Entry types and statuses ---

// EntryType represents the type of a daily log entry.
type EntryType string

const (
	TypeTask  EntryType = "task"
	TypeEvent EntryType = "event"
	TypeNote  EntryType = "note"
)

// EntryStatus represents the lifecycle state of an entry.
type EntryStatus string

const (
	StatusOpen             EntryStatus = "open"
	StatusCompleted        EntryStatus = "completed"
	StatusCancelled        EntryStatus = "cancelled"
	StatusMigratedToFuture EntryStatus = "migrated_to_future"
	StatusLogged           EntryStatus = "logged"
)

// --- Daily entries ---

// Migration records a single migration event for a task.
type Migration struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// Entry is a single daily log item (task, event, or note).
type Entry struct {
	ID         string      `json:"id"`
	Date       string      `json:"date"`           // YYYY-MM-DD
	Type       EntryType   `json:"type"`
	Text       string      `json:"text"`
	Time       string      `json:"time,omitempty"` // HH:MM for events
	Status     EntryStatus `json:"status"`
	Priority   bool        `json:"priority"`
	Created    time.Time   `json:"created"`
	Completed  *time.Time  `json:"completed,omitempty"`
	Cancelled  *time.Time  `json:"cancelled,omitempty"`
	Migrations []Migration `json:"migrations"`
	Tags       []string    `json:"tags"`
}

// MigrationCount returns the number of migrations for this entry.
// Never stored — always derived from len(Migrations).
func (e Entry) MigrationCount() int {
	return len(e.Migrations)
}

// NewEntry creates an Entry with all slice fields initialized to empty
// (not nil) so they serialize to [] rather than null.
func NewEntry(id, date string, t EntryType, text string) Entry {
	return Entry{
		ID:         id,
		Date:       date,
		Type:       t,
		Text:       text,
		Status:     StatusOpen,
		Created:    time.Now().UTC(),
		Migrations: []Migration{},
		Tags:       []string{},
	}
}

// DailyLog is the top-level structure of daily.json.
type DailyLog struct {
	Entries []Entry `json:"entries"`
}

// --- Monthly ---

// MonthlyLog represents a single month's editorial content.
type MonthlyLog struct {
	Month      string    `json:"month"` // YYYY-MM
	Theme      string    `json:"theme,omitempty"`
	Goals      []string  `json:"goals,omitempty"`
	Focus      string    `json:"focus,omitempty"`
	Reflection string    `json:"reflection,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

// MonthlyFile is the top-level structure of monthly.json.
type MonthlyFile struct {
	Months []MonthlyLog `json:"months"`
}

// --- Future log ---

// FutureEntry is an item in the future log.
type FutureEntry struct {
	ID                string      `json:"id"`
	Text              string      `json:"text"`
	TargetMonth       string      `json:"target_month,omitempty"`       // YYYY-MM
	TargetDate        string      `json:"target_date,omitempty"`        // YYYY-MM-DD
	Priority          bool        `json:"priority"`
	Status            EntryStatus `json:"status"`
	Created           time.Time   `json:"created"`
	MigratedFromDaily string      `json:"migrated_from_daily,omitempty"`
	Category          string      `json:"category,omitempty"`
	Tags              []string    `json:"tags"`
}

// FutureLog is the top-level structure of future.json.
type FutureLog struct {
	Items []FutureEntry `json:"items"`
}

// --- Collections ---

// CollectionMeta describes a collection entry in the index.
type CollectionMeta struct {
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	File        string    `json:"file"`
	Created     time.Time `json:"created"`
}

// CollectionsIndex is the top-level structure of collections.json.
type CollectionsIndex struct {
	Collections []CollectionMeta `json:"collections"`
}

// Collection is a generic collection file — entries are freeform JSON objects.
type Collection struct {
	Name    string                   `json:"name"`
	Entries []map[string]interface{} `json:"entries"`
}

// --- Config ---

// Config holds bujo configuration.
type Config struct {
	ObsidianExportPath     string `json:"obsidian_export_path"`
	AutoExportOnCommit     bool   `json:"auto_export_on_commit"`
	StaleThresholdDays     int    `json:"stale_threshold_days"`
	NagThresholdMigrations int    `json:"nag_threshold_migrations"`
	DailyLogTime           string `json:"daily_log_time"`
	Timezone               string `json:"timezone"`
}
