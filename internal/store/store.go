// Package store reads and changes a bujo journal directory.
//
// The journal is JSON files in a git repository:
//
//	config.json             settings and the layout version
//	entries/YYYY-MM.json    day and month entries, by the entry's month
//	future.json             the future log
//	collections.json        the index of collections
//	collections/<slug>.json one collection (bullets or records)
//	trackers.json           tracker marks
//	monthly.json            theme, goals, focus, reflection per month
//	reviews.json            which days and months were closed
//	events/YYYY.jsonl       one line per change, append-only
//
// A Store is one unit of work: it loads the files a command touches, each
// once, writes back only the ones it changed (atomically) and makes one git
// commit for the command. The caller holds Lock across it.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jefflaplante/bujo/internal/git"
	"github.com/jefflaplante/bujo/internal/model"
)

// ErrOldLayout is returned by every command but upgrade for a journal that
// still has the single daily.json.
var ErrOldLayout error = &InvalidError{errors.New("this journal has the old layout: run `bujo upgrade`")}

// Store manages one journal directory.
type Store struct {
	Dir string
	// Now returns the current time; nil means time.Now.
	Now func() time.Time
	// Origin is recorded on every event: cli, tap or agent. Empty means cli.
	Origin string

	files  map[string]any // loaded files by relative path
	dirty  map[string]bool
	events []model.Event
	cfg    *model.Config
}

// New creates a Store for the given journal directory. It does not check
// that the directory is initialized.
func New(dir string) *Store {
	s := &Store{Dir: dir}
	s.reset()
	return s
}

func (s *Store) reset() {
	s.files = map[string]any{}
	s.dirty = map[string]bool{}
	s.events = nil
	s.cfg = nil
}

// IsInitialized reports whether the directory holds a journal, old or new.
func (s *Store) IsInitialized() bool {
	_, err := os.Stat(filepath.Join(s.Dir, "config.json"))
	return err == nil
}

// NeedsUpgrade reports whether the journal still has the old layout.
func (s *Store) NeedsUpgrade() bool {
	cfg, err := s.LoadConfig()
	return err == nil && cfg.Layout < model.Layout
}

// Ready returns nil for an initialized journal in the current layout.
func (s *Store) Ready() error {
	if !s.IsInitialized() {
		return invalidf("no bujo journal in %s: run `bujo init`", s.Dir)
	}
	cfg, err := s.LoadConfig()
	if err != nil {
		return err
	}
	if cfg.Layout < model.Layout {
		return ErrOldLayout
	}
	if cfg.Layout > model.Layout {
		return invalidf("this journal has layout %d, newer than this bujo understands (%d): update bujo", cfg.Layout, model.Layout)
	}
	return nil
}

// ─── Time ───────────────────────────────────────────────────────────────────

// Location is the journal's time zone (config "timezone"), else local.
func (s *Store) Location() *time.Location {
	if cfg, err := s.LoadConfig(); err == nil && cfg.Timezone != "" {
		if loc, err := time.LoadLocation(cfg.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

// Clock is the current time in the journal's time zone.
func (s *Store) Clock() time.Time {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return now().In(s.Location())
}

// Today is the current day in the journal's time zone.
func (s *Store) Today() string { return s.Clock().Format("2006-01-02") }

// ThisMonth is the current month in the journal's time zone.
func (s *Store) ThisMonth() string { return s.Clock().Format("2006-01") }

func (s *Store) nowUTC() time.Time { return s.Clock().UTC() }

// ─── Files ──────────────────────────────────────────────────────────────────

// load reads a JSON file once and caches it. A missing file leaves v as
// given (its empty value) and is not an error.
func (s *Store) load(rel string, v any) (any, error) {
	if got, ok := s.files[rel]; ok {
		return got, nil
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, rel))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("reading %s: %w", rel, err)
	default:
		if err := json.Unmarshal(data, v); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", rel, err)
		}
	}
	s.files[rel] = v
	return v, nil
}

func (s *Store) touch(rel string) { s.dirty[rel] = true }

// writeFile writes data atomically: a temp file of our own, then rename.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		os.Remove(tmp)
		return werr
	}
	return nil
}

func marshal(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// commit writes every changed file, appends the command's events and makes
// one git commit. On failure the Store forgets what it loaded, so a later
// command starts from the files.
func (s *Store) commit(msg string) (err error) {
	defer func() {
		if err != nil {
			s.reset()
		}
	}()
	if err := s.flush(); err != nil {
		return err
	}
	if err := git.Commit(s.Dir, msg); err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

// flush writes every changed file and appends the pending events.
// config.json goes last: it carries the layout version, so an interrupted
// upgrade is still an old journal and can be run again.
func (s *Store) flush() error {
	rels := make([]string, 0, len(s.dirty))
	for rel := range s.dirty {
		rels = append(rels, rel)
	}
	sort.Slice(rels, func(i, j int) bool {
		if ci, cj := rels[i] == "config.json", rels[j] == "config.json"; ci != cj {
			return cj
		}
		return rels[i] < rels[j]
	})
	for _, rel := range rels {
		data, err := marshal(s.files[rel])
		if err != nil {
			return fmt.Errorf("encoding %s: %w", rel, err)
		}
		if err := writeFile(filepath.Join(s.Dir, rel), data); err != nil {
			return fmt.Errorf("writing %s: %w", rel, err)
		}
	}
	s.dirty = map[string]bool{}
	return s.appendEvents()
}

// appendEvents adds the pending events to events/YYYY.jsonl, one write per
// year file.
func (s *Store) appendEvents() error {
	byYear := map[string][]byte{}
	for _, ev := range s.events {
		line, err := json.Marshal(ev)
		if err != nil {
			return fmt.Errorf("encoding event: %w", err)
		}
		y := ev.At.In(s.Location()).Format("2006")
		byYear[y] = append(append(byYear[y], line...), '\n')
	}
	s.events = nil
	for y, data := range byYear {
		path := filepath.Join(s.Dir, "events", y+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("opening %s: %w", path, err)
		}
		_, werr := f.Write(data)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("writing %s: %w", path, werr)
		}
	}
	return nil
}

// ─── Pages ──────────────────────────────────────────────────────────────────

func monthFile(month string) string { return "entries/" + month + ".json" }

func collectionFile(slug string) string { return "collections/" + slug + ".json" }

// pageFile is the file an entry lives in.
func pageFile(e model.Entry) string {
	switch e.Scope {
	case model.ScopeFuture:
		return "future.json"
	case model.ScopeCollection:
		return collectionFile(e.Collection)
	case model.ScopeMonth:
		return monthFile(e.Month)
	}
	return monthFile(e.Date[:7])
}

func (s *Store) page(rel string) (*model.Page, error) {
	v, err := s.load(rel, &model.Page{})
	if err != nil {
		return nil, err
	}
	p := v.(*model.Page)
	if p.Entries == nil {
		p.Entries = []model.Entry{}
	}
	if p.Month == "" && strings.HasPrefix(rel, "entries/") {
		p.Month = strings.TrimSuffix(strings.TrimPrefix(rel, "entries/"), ".json")
	}
	return p, nil
}

// Months lists the months that have a shard, newest first.
func (s *Store) Months() ([]string, error) {
	names, err := filepath.Glob(filepath.Join(s.Dir, "entries", "*.json"))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	add := func(m string) {
		if _, err := time.Parse("2006-01", m); err == nil && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, n := range names {
		add(strings.TrimSuffix(filepath.Base(n), ".json"))
	}
	for rel := range s.files { // shards created by this command, not yet written
		if strings.HasPrefix(rel, "entries/") {
			add(strings.TrimSuffix(strings.TrimPrefix(rel, "entries/"), ".json"))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

// pageFiles lists every file that holds entries: month shards newest first,
// then the future log, then bullets collections.
func (s *Store) pageFiles() ([]string, error) {
	months, err := s.Months()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range months {
		out = append(out, monthFile(m))
	}
	out = append(out, "future.json")
	idx, err := s.Collections()
	if err != nil {
		return nil, err
	}
	for _, c := range idx.Collections {
		if c.Kind == model.KindBullets {
			out = append(out, c.File)
		}
	}
	return out, nil
}

// each calls fn for every entry of the given files until fn returns false.
func (s *Store) each(rels []string, fn func(rel string, e *model.Entry) bool) error {
	for _, rel := range rels {
		p, err := s.page(rel)
		if err != nil {
			return err
		}
		for i := range p.Entries {
			if !fn(rel, &p.Entries[i]) {
				return nil
			}
		}
	}
	return nil
}

// find locates an entry by id or unique prefix. The pointer is into the
// loaded page: it is valid until an entry is added to that page.
func (s *Store) find(idOrPrefix string) (*model.Entry, string, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	if idOrPrefix == "" {
		return nil, "", invalidf("an entry id is required")
	}
	rels, err := s.pageFiles()
	if err != nil {
		return nil, "", err
	}
	var hit *model.Entry
	var hitRel string
	err = s.each(rels, func(rel string, e *model.Entry) bool {
		if e.ID == idOrPrefix {
			hit, hitRel = e, rel
			return false
		}
		return true
	})
	if err != nil || hit != nil {
		return hit, hitRel, err
	}
	n := 0
	_ = s.each(rels, func(rel string, e *model.Entry) bool {
		if strings.HasPrefix(e.ID, idOrPrefix) {
			hit, hitRel = e, rel
			n++
		}
		return true
	})
	switch n {
	case 0:
		return nil, "", invalidf("no entry found matching %q", idOrPrefix)
	case 1:
		return hit, hitRel, nil
	}
	return nil, "", invalidf("ambiguous prefix %q matches %d entries", idOrPrefix, n)
}

// Get returns a copy of the entry with the given id or unique prefix.
func (s *Store) Get(idOrPrefix string) (*model.Entry, error) {
	e, _, err := s.find(idOrPrefix)
	if err != nil {
		return nil, err
	}
	c := *e
	return &c, nil
}

// insert appends a new entry to its page, giving it the next seq there.
func (s *Store) insert(e model.Entry) error {
	rel := pageFile(e)
	p, err := s.page(rel)
	if err != nil {
		return err
	}
	seq := 0
	for _, o := range p.Entries {
		if o.Page() == e.Page() && o.Seq > seq {
			seq = o.Seq
		}
	}
	e.Seq = seq + 1
	p.Entries = append(p.Entries, e)
	s.touch(rel)
	return nil
}

func (s *Store) event(e model.Entry, action string, from model.EntryStatus) {
	origin := s.Origin
	if origin == "" {
		origin = "cli"
	}
	s.events = append(s.events, model.Event{
		At: s.nowUTC(), ID: e.ID, Thread: e.Thread, Type: e.Type,
		FromStatus: from, ToStatus: e.Status, Action: action, Origin: origin, Scope: e.Scope,
	})
}

func newID() string { return uuid.New().String()[:8] }

// ─── Config ─────────────────────────────────────────────────────────────────

// LoadConfig reads config.json.
func (s *Store) LoadConfig() (*model.Config, error) {
	if s.cfg != nil {
		return s.cfg, nil
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, "config.json"))
	if err != nil {
		return nil, fmt.Errorf("reading config.json: %w", err)
	}
	var cfg model.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config.json: %w", err)
	}
	s.cfg = &cfg
	return s.cfg, nil
}

// SaveConfig writes config.json and commits.
func (s *Store) SaveConfig(cfg *model.Config) error {
	s.cfg = cfg
	s.files["config.json"] = cfg
	s.touch("config.json")
	return s.commit("config: update")
}

// ─── Helpers ────────────────────────────────────────────────────────────────

// truncate shortens a string to max runes, appending "..." if cut.
func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-3]) + "..."
}

func containsTag(tags []string, tag string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

func validDate(d string) error {
	if _, err := time.Parse("2006-01-02", d); err != nil {
		return invalidf("date %q: use YYYY-MM-DD", d)
	}
	return nil
}

func validMonth(m string) error {
	if _, err := time.Parse("2006-01", m); err != nil {
		return invalidf("month %q: use YYYY-MM", m)
	}
	return nil
}
