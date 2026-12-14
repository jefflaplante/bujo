// Package store provides JSON file CRUD operations for the bujo data directory.
// Every mutation atomically writes the JSON file and auto-commits via the git package.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jefflaplante/bujo/internal/git"
	"github.com/jefflaplante/bujo/internal/model"
)

// Store manages all JSON files in a bujo data directory.
type Store struct {
	Dir string // root of the .bujo directory
}

// New creates a Store for the given bujo data directory.
// It does NOT check if the directory is initialized — callers should verify.
func New(dir string) *Store {
	return &Store{Dir: dir}
}

// IsInitialized checks if the bujo directory has been initialized.
func (s *Store) IsInitialized() bool {
	_, err := os.Stat(filepath.Join(s.Dir, "daily.json"))
	return err == nil
}

// --- Atomic file helpers ---

// readJSON reads and unmarshals a JSON file into v.
func (s *Store) readJSON(filename string, v interface{}) error {
	path := filepath.Join(s.Dir, filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", filename, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parsing %s: %w", filename, err)
	}
	return nil
}

// writeJSON atomically writes v as indented JSON to filename, then git commits.
func (s *Store) writeJSON(filename string, v interface{}, commitMsg string) error {
	path := filepath.Join(s.Dir, filename)
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling %s: %w", filename, err)
	}
	data = append(data, '\n')

	// Atomic write: write to a temp file of our own, then rename.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", filename, err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0644)
	}
	if werr != nil {
		os.Remove(tmp)
		return fmt.Errorf("writing %s: %w", tmp, werr)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp) // best-effort cleanup
		return fmt.Errorf("renaming %s -> %s: %w", tmp, path, err)
	}

	// Auto-commit.
	if err := git.Commit(s.Dir, commitMsg); err != nil {
		return fmt.Errorf("git commit after %s: %w", filename, err)
	}
	return nil
}

// newID generates a short UUID (first 8 chars of a v4 UUID).
func newID() string {
	return uuid.New().String()[:8]
}

// nowUTC returns the current time in UTC.
func nowUTC() time.Time {
	return time.Now().UTC()
}

// ─────────────────────────────────────────────────────────────────────────────
// Daily entries
// ─────────────────────────────────────────────────────────────────────────────

// LoadDaily reads daily.json and returns the DailyLog.
func (s *Store) LoadDaily() (*model.DailyLog, error) {
	var dl model.DailyLog
	if err := s.readJSON("daily.json", &dl); err != nil {
		return nil, err
	}
	return &dl, nil
}

// AddEntry creates a new daily entry (task, event, or note) and commits.
func (s *Store) AddEntry(entryType model.EntryType, text, date, timeStr string, priority bool, tags []string) (*model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	e := model.NewEntry(newID(), date, entryType, text)
	e.Priority = priority
	e.Time = timeStr
	if tags != nil {
		e.Tags = tags
	}
	// Events and notes are immediately "logged" — they don't have a lifecycle.
	if entryType == model.TypeEvent || entryType == model.TypeNote {
		e.Status = model.StatusLogged
	}

	dl.Entries = append(dl.Entries, e)

	msg := fmt.Sprintf("add %s: %s", entryType, truncate(text, 50))
	if err := s.writeJSON("daily.json", dl, msg); err != nil {
		return nil, err
	}
	return &e, nil
}

// FindEntry finds an entry by exact ID or unique prefix match.
// Returns the entry and its index in the entries slice.
func (s *Store) FindEntry(dl *model.DailyLog, idOrPrefix string) (*model.Entry, int, error) {
	var matches []int
	for i := range dl.Entries {
		if dl.Entries[i].ID == idOrPrefix {
			return &dl.Entries[i], i, nil // exact match
		}
		if strings.HasPrefix(dl.Entries[i].ID, idOrPrefix) {
			matches = append(matches, i)
		}
	}
	switch len(matches) {
	case 0:
		return nil, -1, fmt.Errorf("no entry found matching %q", idOrPrefix)
	case 1:
		return &dl.Entries[matches[0]], matches[0], nil
	default:
		return nil, -1, fmt.Errorf("ambiguous prefix %q matches %d entries", idOrPrefix, len(matches))
	}
}

// CompleteEntry marks a task as completed and commits.
func (s *Store) CompleteEntry(idOrPrefix string) (*model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindEntry(dl, idOrPrefix)
	if err != nil {
		return nil, err
	}

	if entry.Type != model.TypeTask {
		return nil, fmt.Errorf("cannot complete a %s — only tasks", entry.Type)
	}
	if entry.Status == model.StatusCompleted {
		return nil, fmt.Errorf("task %s is already completed", entry.ID)
	}
	if entry.Status == model.StatusCancelled {
		return nil, fmt.Errorf("task %s is cancelled — cannot complete", entry.ID)
	}

	now := nowUTC()
	entry.Status = model.StatusCompleted
	entry.Completed = &now

	msg := fmt.Sprintf("complete: %s", truncate(entry.Text, 50))
	if err := s.writeJSON("daily.json", dl, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// CancelEntry marks a task as cancelled and commits.
func (s *Store) CancelEntry(idOrPrefix string) (*model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindEntry(dl, idOrPrefix)
	if err != nil {
		return nil, err
	}

	if entry.Type != model.TypeTask {
		return nil, fmt.Errorf("cannot cancel a %s — only tasks", entry.Type)
	}
	if entry.Status == model.StatusCancelled {
		return nil, fmt.Errorf("task %s is already cancelled", entry.ID)
	}
	if entry.Status == model.StatusCompleted {
		return nil, fmt.Errorf("task %s is completed — cannot cancel", entry.ID)
	}

	now := nowUTC()
	entry.Status = model.StatusCancelled
	entry.Cancelled = &now

	msg := fmt.Sprintf("cancel: %s", truncate(entry.Text, 50))
	if err := s.writeJSON("daily.json", dl, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// MigrateEntry moves a task to a new date and records the migration.
func (s *Store) MigrateEntry(idOrPrefix, toDate string) (*model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindEntry(dl, idOrPrefix)
	if err != nil {
		return nil, err
	}

	if entry.Type != model.TypeTask {
		return nil, fmt.Errorf("cannot migrate a %s — only tasks", entry.Type)
	}
	if entry.Status != model.StatusOpen {
		return nil, fmt.Errorf("cannot migrate task with status %q — must be open", entry.Status)
	}
	if entry.Date == toDate {
		return nil, fmt.Errorf("task is already on %s", toDate)
	}

	entry.Migrations = append(entry.Migrations, model.Migration{
		From: entry.Date,
		To:   toDate,
		At:   nowUTC(),
	})
	entry.Date = toDate

	msg := fmt.Sprintf("migrate: %s → %s", truncate(entry.Text, 40), toDate)
	if err := s.writeJSON("daily.json", dl, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// MigrateToFuture moves a daily task to the future log.
func (s *Store) MigrateToFuture(idOrPrefix, targetMonth, targetDate, category string) (*model.FutureEntry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindEntry(dl, idOrPrefix)
	if err != nil {
		return nil, err
	}

	if entry.Type != model.TypeTask {
		return nil, fmt.Errorf("cannot migrate a %s to future — only tasks", entry.Type)
	}
	if entry.Status != model.StatusOpen {
		return nil, fmt.Errorf("cannot migrate task with status %q — must be open", entry.Status)
	}

	// Create future entry
	fe := model.FutureEntry{
		ID:                newID(),
		Text:              entry.Text,
		TargetMonth:       targetMonth,
		TargetDate:        targetDate,
		Priority:          entry.Priority,
		Status:            model.StatusOpen,
		Created:           nowUTC(),
		MigratedFromDaily: entry.Date,
		Category:          category,
		Tags:              entry.Tags,
	}

	// Mark daily entry as migrated
	entry.Status = model.StatusMigratedToFuture

	// Save daily first
	if err := s.writeJSON("daily.json", dl, fmt.Sprintf("migrate to future: %s", truncate(entry.Text, 40))); err != nil {
		return nil, err
	}

	// Add to future log
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}
	fl.Items = append(fl.Items, fe)
	if err := s.writeJSON("future.json", fl, fmt.Sprintf("future: add %s", truncate(fe.Text, 40))); err != nil {
		return nil, err
	}

	return &fe, nil
}

// ListEntries filters daily entries by date range, status, type, and tags.
// All filter parameters are optional — empty/nil means no filter.
func (s *Store) ListEntries(dateFrom, dateTo string, status model.EntryStatus, entryType model.EntryType, tag string) ([]model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	var result []model.Entry
	for _, e := range dl.Entries {
		if dateFrom != "" && e.Date < dateFrom {
			continue
		}
		if dateTo != "" && e.Date > dateTo {
			continue
		}
		if status != "" && e.Status != status {
			continue
		}
		if entryType != "" && e.Type != entryType {
			continue
		}
		if tag != "" && !containsTag(e.Tags, tag) {
			continue
		}
		result = append(result, e)
	}
	return result, nil
}

// SearchEntries searches daily entries by text substring (case-insensitive).
func (s *Store) SearchEntries(query string) ([]model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(query)
	var result []model.Entry
	for _, e := range dl.Entries {
		if strings.Contains(strings.ToLower(e.Text), q) {
			result = append(result, e)
		}
	}
	return result, nil
}

// StaleEntries returns open tasks that exceed the stale thresholds.
func (s *Store) StaleEntries(thresholdDays, thresholdMigrations int) ([]model.Entry, error) {
	dl, err := s.LoadDaily()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	var result []model.Entry
	for _, e := range dl.Entries {
		if e.Type != model.TypeTask || e.Status != model.StatusOpen {
			continue
		}
		daysOpen := int(now.Sub(e.Created).Hours() / 24)
		migCount := e.MigrationCount()

		if daysOpen >= thresholdDays || migCount >= thresholdMigrations {
			result = append(result, e)
		}
	}
	return result, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Monthly
// ─────────────────────────────────────────────────────────────────────────────

// LoadMonthly reads monthly.json.
func (s *Store) LoadMonthly() (*model.MonthlyFile, error) {
	var mf model.MonthlyFile
	if err := s.readJSON("monthly.json", &mf); err != nil {
		return nil, err
	}
	return &mf, nil
}

// GetMonth returns the monthly log for a specific month (YYYY-MM).
// Returns nil (not an error) if no entry exists for that month.
func (s *Store) GetMonth(month string) (*model.MonthlyLog, error) {
	mf, err := s.LoadMonthly()
	if err != nil {
		return nil, err
	}
	for i := range mf.Months {
		if mf.Months[i].Month == month {
			return &mf.Months[i], nil
		}
	}
	return nil, nil
}

// SetMonth creates or updates a monthly log entry and commits.
func (s *Store) SetMonth(month, theme, focus, reflection string, goals []string) (*model.MonthlyLog, error) {
	mf, err := s.LoadMonthly()
	if err != nil {
		return nil, err
	}

	now := nowUTC()
	var entry *model.MonthlyLog
	for i := range mf.Months {
		if mf.Months[i].Month == month {
			entry = &mf.Months[i]
			break
		}
	}

	if entry == nil {
		mf.Months = append(mf.Months, model.MonthlyLog{
			Month:   month,
			Created: now,
		})
		entry = &mf.Months[len(mf.Months)-1]
	}

	// Only update fields that were provided (non-empty).
	if theme != "" {
		entry.Theme = theme
	}
	if focus != "" {
		entry.Focus = focus
	}
	if reflection != "" {
		entry.Reflection = reflection
	}
	if goals != nil {
		entry.Goals = goals
	}
	entry.Updated = now

	msg := fmt.Sprintf("monthly: update %s", month)
	if err := s.writeJSON("monthly.json", mf, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Future log
// ─────────────────────────────────────────────────────────────────────────────

// LoadFuture reads future.json.
func (s *Store) LoadFuture() (*model.FutureLog, error) {
	var fl model.FutureLog
	if err := s.readJSON("future.json", &fl); err != nil {
		return nil, err
	}
	return &fl, nil
}

// AddFutureEntry creates a new future log item and commits.
func (s *Store) AddFutureEntry(text, targetMonth, targetDate, category string, priority bool, tags []string) (*model.FutureEntry, error) {
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}

	fe := model.FutureEntry{
		ID:          newID(),
		Text:        text,
		TargetMonth: targetMonth,
		TargetDate:  targetDate,
		Priority:    priority,
		Status:      model.StatusOpen,
		Created:     nowUTC(),
		Category:    category,
		Tags:        tags,
	}
	if fe.Tags == nil {
		fe.Tags = []string{}
	}

	fl.Items = append(fl.Items, fe)

	msg := fmt.Sprintf("future: add %s", truncate(text, 50))
	if err := s.writeJSON("future.json", fl, msg); err != nil {
		return nil, err
	}
	return &fe, nil
}

// FindFutureEntry finds a future entry by ID or prefix.
func (s *Store) FindFutureEntry(fl *model.FutureLog, idOrPrefix string) (*model.FutureEntry, int, error) {
	var matches []int
	for i := range fl.Items {
		if fl.Items[i].ID == idOrPrefix {
			return &fl.Items[i], i, nil
		}
		if strings.HasPrefix(fl.Items[i].ID, idOrPrefix) {
			matches = append(matches, i)
		}
	}
	switch len(matches) {
	case 0:
		return nil, -1, fmt.Errorf("no future entry found matching %q", idOrPrefix)
	case 1:
		return &fl.Items[matches[0]], matches[0], nil
	default:
		return nil, -1, fmt.Errorf("ambiguous prefix %q matches %d future entries", idOrPrefix, len(matches))
	}
}

// CompleteFutureEntry marks a future item as completed.
func (s *Store) CompleteFutureEntry(idOrPrefix string) (*model.FutureEntry, error) {
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindFutureEntry(fl, idOrPrefix)
	if err != nil {
		return nil, err
	}
	if entry.Status != model.StatusOpen {
		return nil, fmt.Errorf("future entry %s has status %q — must be open", entry.ID, entry.Status)
	}

	entry.Status = model.StatusCompleted

	msg := fmt.Sprintf("future: complete %s", truncate(entry.Text, 50))
	if err := s.writeJSON("future.json", fl, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// CancelFutureEntry marks a future item as cancelled.
func (s *Store) CancelFutureEntry(idOrPrefix string) (*model.FutureEntry, error) {
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}

	entry, _, err := s.FindFutureEntry(fl, idOrPrefix)
	if err != nil {
		return nil, err
	}
	if entry.Status != model.StatusOpen {
		return nil, fmt.Errorf("future entry %s has status %q — must be open", entry.ID, entry.Status)
	}

	entry.Status = model.StatusCancelled

	msg := fmt.Sprintf("future: cancel %s", truncate(entry.Text, 50))
	if err := s.writeJSON("future.json", fl, msg); err != nil {
		return nil, err
	}
	return entry, nil
}

// ListFutureEntries filters future items by month and status.
func (s *Store) ListFutureEntries(month string, status model.EntryStatus) ([]model.FutureEntry, error) {
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}

	var result []model.FutureEntry
	for _, fe := range fl.Items {
		if month != "" && fe.TargetMonth != month {
			continue
		}
		if status != "" && fe.Status != status {
			continue
		}
		result = append(result, fe)
	}
	return result, nil
}

// SearchFuture searches future entries by text substring.
func (s *Store) SearchFuture(query string) ([]model.FutureEntry, error) {
	fl, err := s.LoadFuture()
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(query)
	var result []model.FutureEntry
	for _, fe := range fl.Items {
		if strings.Contains(strings.ToLower(fe.Text), q) {
			result = append(result, fe)
		}
	}
	return result, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Collections
// ─────────────────────────────────────────────────────────────────────────────

// LoadCollectionsIndex reads collections.json (the index).
func (s *Store) LoadCollectionsIndex() (*model.CollectionsIndex, error) {
	var ci model.CollectionsIndex
	if err := s.readJSON("collections.json", &ci); err != nil {
		return nil, err
	}
	return &ci, nil
}

// LoadCollection reads an individual collection file.
func (s *Store) LoadCollection(filename string) (*model.Collection, error) {
	var c model.Collection
	if err := s.readJSON(filename, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// FindCollectionByName looks up a collection by name in the index.
func (s *Store) FindCollectionByName(name string) (*model.CollectionMeta, error) {
	ci, err := s.LoadCollectionsIndex()
	if err != nil {
		return nil, err
	}
	nameLower := strings.ToLower(name)
	for i := range ci.Collections {
		if strings.ToLower(ci.Collections[i].Name) == nameLower {
			return &ci.Collections[i], nil
		}
	}
	return nil, fmt.Errorf("collection %q not found", name)
}

// CreateCollection registers a new collection in the index and creates its file.
func (s *Store) CreateCollection(name, description string) error {
	ci, err := s.LoadCollectionsIndex()
	if err != nil {
		return err
	}

	// Check for duplicate.
	nameLower := strings.ToLower(name)
	for _, c := range ci.Collections {
		if strings.ToLower(c.Name) == nameLower {
			return fmt.Errorf("collection %q already exists", name)
		}
	}

	// Derive filename from name: lowercase, spaces → hyphens.
	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	filename := fmt.Sprintf("collections/%s.json", slug)

	// Create the collection file.
	coll := model.Collection{
		Name:    name,
		Entries: []map[string]interface{}{},
	}
	collPath := filepath.Join(s.Dir, filename)
	if err := os.MkdirAll(filepath.Dir(collPath), 0755); err != nil {
		return fmt.Errorf("creating collections dir: %w", err)
	}
	data, err := json.MarshalIndent(coll, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling collection: %w", err)
	}
	if err := os.WriteFile(collPath, append(data, '\n'), 0644); err != nil {
		return fmt.Errorf("writing collection file: %w", err)
	}

	// Update index.
	ci.Collections = append(ci.Collections, model.CollectionMeta{
		Name:        name,
		Description: description,
		File:        filename,
		Created:     nowUTC(),
	})

	msg := fmt.Sprintf("collection: create %s", name)
	return s.writeJSON("collections.json", ci, msg)
}

// AddCollectionEntry adds an entry to a collection and commits.
func (s *Store) AddCollectionEntry(name string, entry map[string]interface{}) error {
	meta, err := s.FindCollectionByName(name)
	if err != nil {
		return err
	}

	coll, err := s.LoadCollection(meta.File)
	if err != nil {
		return err
	}

	coll.Entries = append(coll.Entries, entry)

	msg := fmt.Sprintf("collection: add entry to %s", name)
	return s.writeJSON(meta.File, coll, msg)
}

// ─────────────────────────────────────────────────────────────────────────────
// Config
// ─────────────────────────────────────────────────────────────────────────────

// LoadConfig reads config.json.
func (s *Store) LoadConfig() (*model.Config, error) {
	var cfg model.Config
	if err := s.readJSON("config.json", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// SaveConfig writes config.json and commits.
func (s *Store) SaveConfig(cfg *model.Config) error {
	return s.writeJSON("config.json", cfg, "config: update")
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

// truncate shortens a string to max length, appending "..." if truncated.
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

// containsTag checks if a tag slice contains a specific tag.
func containsTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}
