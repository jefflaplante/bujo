package store

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/git"
	"github.com/jefflaplante/bujo/internal/model"
)

// Init seeds a new journal in the current layout and makes the first commit.
func Init(dir string) ([]string, error) { return initJournal(dir, "~/obsidian/BuJo") }

// InitPrivate is Init for a journal without an export: a household
// member's, kept in the gateway's private directory.
func InitPrivate(dir string) ([]string, error) { return initJournal(dir, "") }

func initJournal(dir, exportPath string) ([]string, error) {
	s := New(dir)
	if s.IsInitialized() {
		return nil, invalidf("bujo already initialized at %s", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating directory %s: %w", dir, err)
	}
	now := time.Now().UTC()
	seeds := []struct {
		rel string
		v   any
	}{
		{"monthly.json", model.MonthlyFile{Months: []model.MonthlyLog{}}},
		{"future.json", model.Page{Entries: []model.Entry{}}},
		{"trackers.json", model.TrackersFile{Trackers: []model.Tracker{}}},
		{"reviews.json", model.ReviewsFile{Reviews: []model.Review{}}},
		{"collections.json", model.CollectionsIndex{Collections: []model.CollectionMeta{
			{Name: "Birthdays", Slug: "birthdays", Kind: model.KindRecords, Description: "Family and friends birthdays", File: "collections/birthdays.json", Created: now},
			{Name: "Bills & Subscriptions", Slug: "bills", Kind: model.KindRecords, Description: "Recurring bills, autopay status, statement dates", File: "collections/bills.json", Created: now},
		}}},
		{"collections/birthdays.json", model.Page{Name: "Birthdays", Kind: model.KindRecords, Entries: []model.Entry{}}},
		{"collections/bills.json", model.Page{Name: "Bills & Subscriptions", Kind: model.KindRecords, Entries: []model.Entry{}}},
		// Last: it is what makes the directory a journal (IsInitialized), so
		// one that was interrupted is started again.
		{"config.json", model.Config{
			Layout: model.Layout, ObsidianExportPath: exportPath, AutoExportOnCommit: exportPath != "",
			StaleThresholdDays: 5, NagThresholdMigrations: 3, DailyLogTime: "06:00",
			Timezone: "America/Los_Angeles",
		}},
	}
	if err := git.Init(dir); err != nil {
		return nil, err
	}
	var made []string
	for _, seed := range seeds {
		data, err := marshal(seed.v)
		if err != nil {
			return nil, err
		}
		if err := writeFile(filepath.Join(dir, seed.rel), data); err != nil {
			return nil, fmt.Errorf("writing %s: %w", seed.rel, err)
		}
		made = append(made, seed.rel)
	}
	return made, git.Commit(dir, "init")
}

// ─── Upgrade from the single daily.json ─────────────────────────────────────

type oldMigration struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

type oldEntry struct {
	ID         string         `json:"id"`
	Date       string         `json:"date"`
	Type       string         `json:"type"`
	Text       string         `json:"text"`
	Time       string         `json:"time"`
	Status     string         `json:"status"`
	Priority   bool           `json:"priority"`
	Created    time.Time      `json:"created"`
	Completed  *time.Time     `json:"completed"`
	Cancelled  *time.Time     `json:"cancelled"`
	Migrations []oldMigration `json:"migrations"`
	Tags       []string       `json:"tags"`
}

type oldFuture struct {
	ID                string    `json:"id"`
	Text              string    `json:"text"`
	TargetMonth       string    `json:"target_month"`
	TargetDate        string    `json:"target_date"`
	Priority          bool      `json:"priority"`
	Status            string    `json:"status"`
	Created           time.Time `json:"created"`
	MigratedFromDaily string    `json:"migrated_from_daily"`
	Category          string    `json:"category"`
	Tags              []string  `json:"tags"`
}

type oldCollection struct {
	Name    string           `json:"name"`
	Entries []map[string]any `json:"entries"`
}

// hopID is the id of the copy an old entry left on its i-th earlier day. It
// is derived from the entry's id so that an upgrade gives the same journal
// every time.
func hopID(id string, i int) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s/%d", id, i)))
	return hex.EncodeToString(sum[:])[:8]
}

func signifiers(priority bool) []string {
	if priority {
		return []string{model.SigPriority}
	}
	return []string{}
}

func tagsOf(tags []string, extra ...string) []string {
	out := []string{}
	for _, t := range append(append([]string{}, tags...), extra...) {
		if t = strings.TrimSpace(t); t != "" && !containsTag(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func readOld(dir, rel string, v any) error {
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", rel, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parsing %s: %w", rel, err)
	}
	return nil
}

// UpgradeReport says what an upgrade did.
type UpgradeReport struct {
	// Already is true when the journal was in the current layout: its
	// layout was not changed.
	Already bool `json:"already"`
	// Tidied counts entries whose text started with the bullet of their own
	// type or held their own @time, as lines typed into the old layout
	// kept them, and lost them. It runs on every upgrade, so it repairs a
	// journal upgraded before it existed.
	Tidied int `json:"tidied"`
	// RecordIDs counts records that were given an id (records.go). Like
	// Tidied it runs on every upgrade.
	RecordIDs   int `json:"record_ids"`
	Entries     int `json:"entries"`
	Copies      int `json:"migrated_copies"`
	Future      int `json:"future"`
	Months      int `json:"months"`
	Collections int `json:"collections"`
}

// Upgrade converts a journal with the single daily.json to the current
// layout, in place and in one commit, then tidies the text of its entries
// (Tidy) in a second and gives every record an id (EnsureRecordIDs) in a
// third. A journal already in the current layout only gets the last two,
// so running it again is harmless.
//
// An old task that was migrated carried a list of its moves. Each move
// becomes a `migrated` copy on the day it left, and the entry itself, with
// its id, is the live copy on its current day; all share a thread. An old
// task sent to the future log becomes `scheduled`, and the future-log item
// made from it joins its thread.
func (s *Store) Upgrade() (*UpgradeReport, error) {
	rep, err := s.upgradeLayout()
	if err != nil {
		return nil, err
	}
	n, err := s.Tidy()
	if err != nil {
		return nil, err
	}
	rep.Tidied = n
	if rep.RecordIDs, err = s.EnsureRecordIDs(); err != nil {
		return nil, err
	}
	return rep, nil
}

func (s *Store) upgradeLayout() (*UpgradeReport, error) {
	if !s.IsInitialized() {
		return nil, invalidf("no bujo journal in %s: run `bujo init`", s.Dir)
	}
	s.reset()
	cfg, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	if cfg.Layout >= model.Layout {
		return &UpgradeReport{Already: true}, nil
	}
	var daily struct {
		Entries []oldEntry `json:"entries"`
	}
	var future struct {
		Items []oldFuture `json:"items"`
	}
	var index struct {
		Collections []struct {
			Name        string    `json:"name"`
			Description string    `json:"description"`
			File        string    `json:"file"`
			Created     time.Time `json:"created"`
		} `json:"collections"`
	}
	for rel, v := range map[string]any{"daily.json": &daily, "future.json": &future, "collections.json": &index} {
		if err := readOld(s.Dir, rel, v); err != nil {
			return nil, err
		}
	}
	rep := &UpgradeReport{}
	// The new future log and index replace the old files of the same name.
	fp := &model.Page{Entries: []model.Entry{}}
	s.files["future.json"] = fp
	s.touch("future.json")
	idx := &model.CollectionsIndex{Collections: []model.CollectionMeta{}}
	s.files["collections.json"] = idx
	s.touch("collections.json")

	// Day entries, in file order so seq follows the old order per day.
	scheduled := map[string][]*model.Entry{} // "date\x00text" → scheduled originals, for the future log
	months := map[string]bool{}
	for _, o := range daily.Entries {
		if validDate(o.Date) != nil {
			return nil, fmt.Errorf("daily.json: entry %s has date %q", o.ID, o.Date)
		}
		e := model.Entry{
			ID: o.ID, Thread: o.ID, Scope: model.ScopeDay, Date: o.Date,
			Type: model.EntryType(o.Type), Text: o.Text, Time: o.Time, Status: model.EntryStatus(o.Status),
			Signifiers: signifiers(o.Priority), Tags: tagsOf(o.Tags),
			Created: o.Created, Completed: o.Completed, Cancelled: o.Cancelled,
		}
		if !model.ValidType(e.Type) {
			e.Type = model.TypeNote
		}
		if e.Status == "migrated_to_future" {
			e.Status = model.StatusScheduled
		}
		prev := ""
		for i, m := range o.Migrations {
			if validDate(m.From) != nil {
				continue
			}
			c := e
			c.ID, c.Date, c.From, c.Status = hopID(o.ID, i), m.From, prev, model.StatusMigrated
			c.Completed, c.Cancelled = nil, nil
			if prev == "" {
				e.Thread = c.ID
			}
			c.Thread = e.Thread
			if i > 0 {
				c.Created = o.Migrations[i-1].At
			}
			if err := s.insert(c); err != nil {
				return nil, err
			}
			months[c.Date[:7]] = true
			prev = c.ID
			rep.Copies++
		}
		if prev != "" {
			e.From = prev
			e.Created = o.Migrations[len(o.Migrations)-1].At
		}
		if err := s.insert(e); err != nil {
			return nil, err
		}
		months[e.Date[:7]] = true
		rep.Entries++
		if e.Status == model.StatusScheduled {
			got, _, err := s.find(e.ID)
			if err != nil {
				return nil, err
			}
			cp := *got
			key := e.Date + "\x00" + e.Text
			scheduled[key] = append(scheduled[key], &cp)
		}
	}
	rep.Months = len(months)

	// The future log.
	for _, o := range future.Items {
		e := model.Entry{
			ID: o.ID, Thread: o.ID, Scope: model.ScopeFuture, Date: o.TargetDate, Month: o.TargetMonth,
			Type: model.TypeTask, Text: o.Text, Status: model.EntryStatus(o.Status),
			Signifiers: signifiers(o.Priority), Tags: tagsOf(o.Tags, o.Category), Created: o.Created,
		}
		if e.Date != "" && validDate(e.Date) == nil && e.Month == "" {
			e.Month = e.Date[:7]
		}
		if e.Status != model.StatusCompleted && e.Status != model.StatusCancelled {
			e.Status = model.StatusOpen
		}
		key := o.MigratedFromDaily + "\x00" + o.Text
		if from := scheduled[key]; len(from) > 0 {
			e.Thread, e.From = from[0].Thread, from[0].ID
			scheduled[key] = from[1:]
		}
		if err := s.insert(e); err != nil {
			return nil, err
		}
		rep.Future++
	}

	// Collections: the old ones all hold freeform records.
	for _, c := range index.Collections {
		var old oldCollection
		if err := readOld(s.Dir, c.File, &old); err != nil {
			return nil, err
		}
		slug := strings.TrimSuffix(filepath.Base(c.File), ".json")
		idx.Collections = append(idx.Collections, model.CollectionMeta{
			Name: c.Name, Slug: slug, Kind: model.KindRecords, Description: c.Description, File: c.File, Created: c.Created,
		})
		// Records get their ids here, in the layout's own commit.
		for _, r := range old.Entries {
			if r != nil && RecordID(r) == "" {
				r[RecordIDKey] = newID()
			}
		}
		s.files[c.File] = &model.Page{Name: c.Name, Kind: model.KindRecords, Entries: []model.Entry{}, Records: old.Entries}
		s.touch(c.File)
		rep.Collections++
	}

	for rel, v := range map[string]any{
		"trackers.json": &model.TrackersFile{Trackers: []model.Tracker{}},
		"reviews.json":  &model.ReviewsFile{Reviews: []model.Review{}},
	} {
		s.files[rel] = v
		s.touch(rel)
	}
	if _, err := s.monthly(); err != nil {
		return nil, err
	}
	next := *cfg
	next.Layout = model.Layout
	s.cfg = &next
	s.files["config.json"] = &next
	s.touch("config.json")
	if err := s.flush(); err != nil {
		s.reset()
		return nil, err
	}
	if err := os.Remove(filepath.Join(s.Dir, "daily.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("removing daily.json: %w", err)
	}
	return rep, git.Commit(s.Dir, fmt.Sprintf("upgrade to layout %d", model.Layout))
}

// Tidy takes off each entry's text what tidyText takes, in one commit, and
// returns how many entries changed. An entry already tidy is left alone.
func (s *Store) Tidy() (int, error) {
	if err := s.Ready(); err != nil {
		return 0, err
	}
	s.reset()
	rels, err := s.pageFiles()
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.each(rels, func(rel string, e *model.Entry) bool {
		if t := tidyText(e.Text, e.Type, e.Time); t != e.Text {
			e.Text = t
			s.touch(rel)
			n++
		}
		return true
	})
	if err != nil || n == 0 {
		s.reset()
		return 0, err
	}
	return n, s.commit(fmt.Sprintf("tidy: %d entries", n))
}
