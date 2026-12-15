package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/jefflaplante/bujo/internal/model"
)

// ─── Collections ────────────────────────────────────────────────────────────

// Collections reads the index of collections.
func (s *Store) Collections() (*model.CollectionsIndex, error) {
	v, err := s.load("collections.json", &model.CollectionsIndex{})
	if err != nil {
		return nil, err
	}
	idx := v.(*model.CollectionsIndex)
	if idx.Collections == nil {
		idx.Collections = []model.CollectionMeta{}
	}
	return idx, nil
}

var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is a collection name as a file name: "Home projects" → "home-projects".
func Slug(name string) string {
	return strings.Trim(slugRE.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// Collection finds a collection by name or slug (case-insensitive).
func (s *Store) Collection(name string) (*model.CollectionMeta, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("a collection name is required")
	}
	idx, err := s.Collections()
	if err != nil {
		return nil, err
	}
	for i := range idx.Collections {
		c := &idx.Collections[i]
		if strings.EqualFold(c.Name, name) || c.Slug == Slug(name) {
			return c, nil
		}
	}
	return nil, fmt.Errorf("collection %q not found", name)
}

// CreateCollection adds a collection of the given kind (default bullets).
func (s *Store) CreateCollection(name, kind, description string) (*model.CollectionMeta, error) {
	name = strings.TrimSpace(name)
	slug := Slug(name)
	if slug == "" {
		return nil, fmt.Errorf("a collection name with a letter or digit is required")
	}
	if kind == "" {
		kind = model.KindBullets
	}
	if kind != model.KindBullets && kind != model.KindRecords && kind != model.KindTracker {
		return nil, fmt.Errorf("kind must be bullets, records or tracker")
	}
	if _, err := s.Collection(name); err == nil {
		return nil, fmt.Errorf("collection %q already exists", name)
	}
	idx, err := s.Collections()
	if err != nil {
		return nil, err
	}
	meta := model.CollectionMeta{Name: name, Slug: slug, Kind: kind, Description: description, Created: s.nowUTC()}
	if kind != model.KindTracker {
		meta.File = collectionFile(slug)
		p, err := s.page(meta.File)
		if err != nil {
			return nil, err
		}
		p.Name, p.Kind = name, kind
		s.touch(meta.File)
	}
	idx.Collections = append(idx.Collections, meta)
	s.touch("collections.json")
	return &meta, s.commit("collection: create " + name)
}

// CollectionPage reads a bullets or records collection's file.
func (s *Store) CollectionPage(meta *model.CollectionMeta) (*model.Page, error) {
	if meta.File == "" {
		return nil, fmt.Errorf("collection %q is a tracker: it has no page", meta.Name)
	}
	return s.page(meta.File)
}

// AddRecord adds a freeform record to a records collection.
func (s *Store) AddRecord(name string, record map[string]any) error {
	meta, err := s.Collection(name)
	if err != nil {
		return err
	}
	if meta.Kind != model.KindRecords {
		return fmt.Errorf("collection %q holds %s: add to it with log", meta.Name, meta.Kind)
	}
	p, err := s.page(meta.File)
	if err != nil {
		return err
	}
	p.Records = append(p.Records, record)
	s.touch(meta.File)
	return s.commit("collection: add record to " + meta.Name)
}

// ─── Trackers ───────────────────────────────────────────────────────────────

func (s *Store) trackers() (*model.TrackersFile, error) {
	v, err := s.load("trackers.json", &model.TrackersFile{})
	if err != nil {
		return nil, err
	}
	tf := v.(*model.TrackersFile)
	if tf.Trackers == nil {
		tf.Trackers = []model.Tracker{}
	}
	return tf, nil
}

// TrackerDays returns the days a tracker is marked, as a set.
func (s *Store) TrackerDays(slug string) (map[string]bool, error) {
	tf, err := s.trackers()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, t := range tf.Trackers {
		if t.Slug == slug {
			for _, d := range t.Days {
				out[d] = true
			}
		}
	}
	return out, nil
}

// Track marks (on true), clears (on false) or toggles (on nil) a tracker's
// day and reports whether the day is now marked.
func (s *Store) Track(name, date string, on *bool) (bool, error) {
	meta, err := s.Collection(name)
	if err != nil {
		return false, err
	}
	if meta.Kind != model.KindTracker {
		return false, fmt.Errorf("collection %q is not a tracker", meta.Name)
	}
	if date == "" {
		date = s.Today()
	}
	if err := validDate(date); err != nil {
		return false, err
	}
	tf, err := s.trackers()
	if err != nil {
		return false, err
	}
	var t *model.Tracker
	for i := range tf.Trackers {
		if tf.Trackers[i].Slug == meta.Slug {
			t = &tf.Trackers[i]
		}
	}
	if t == nil {
		tf.Trackers = append(tf.Trackers, model.Tracker{Slug: meta.Slug, Days: []string{}})
		t = &tf.Trackers[len(tf.Trackers)-1]
	}
	at := sort.SearchStrings(t.Days, date)
	had := at < len(t.Days) && t.Days[at] == date
	want := !had
	if on != nil {
		want = *on
	}
	switch {
	case want && !had:
		t.Days = append(t.Days, "")
		copy(t.Days[at+1:], t.Days[at:])
		t.Days[at] = date
	case !want && had:
		t.Days = append(t.Days[:at], t.Days[at+1:]...)
	}
	s.touch("trackers.json")
	state := "off"
	if want {
		state = "on"
	}
	return want, s.commit(fmt.Sprintf("track: %s %s %s", meta.Name, date, state))
}

// ─── Monthly ────────────────────────────────────────────────────────────────

func (s *Store) monthly() (*model.MonthlyFile, error) {
	v, err := s.load("monthly.json", &model.MonthlyFile{})
	if err != nil {
		return nil, err
	}
	return v.(*model.MonthlyFile), nil
}

// LoadMonthly reads monthly.json.
func (s *Store) LoadMonthly() (*model.MonthlyFile, error) { return s.monthly() }

// GetMonth returns a month's log, or nil when nothing is set for it.
func (s *Store) GetMonth(month string) (*model.MonthlyLog, error) {
	mf, err := s.monthly()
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

// SetMonth creates or updates a month's log. Empty strings and a nil goals
// list leave the field as it is.
func (s *Store) SetMonth(month, theme, focus, reflection string, goals []string) (*model.MonthlyLog, error) {
	if err := validMonth(month); err != nil {
		return nil, err
	}
	mf, err := s.monthly()
	if err != nil {
		return nil, err
	}
	now := s.nowUTC()
	var ml *model.MonthlyLog
	for i := range mf.Months {
		if mf.Months[i].Month == month {
			ml = &mf.Months[i]
		}
	}
	if ml == nil {
		mf.Months = append(mf.Months, model.MonthlyLog{Month: month, Created: now})
		ml = &mf.Months[len(mf.Months)-1]
	}
	if theme != "" {
		ml.Theme = theme
	}
	if focus != "" {
		ml.Focus = focus
	}
	if reflection != "" {
		ml.Reflection = reflection
	}
	if goals != nil {
		ml.Goals = goals
	}
	ml.Updated = now
	s.touch("monthly.json")
	out := *ml
	return &out, s.commit("monthly: update " + month)
}

// ─── Reviews ────────────────────────────────────────────────────────────────

func (s *Store) reviews() (*model.ReviewsFile, error) {
	v, err := s.load("reviews.json", &model.ReviewsFile{})
	if err != nil {
		return nil, err
	}
	return v.(*model.ReviewsFile), nil
}

// Reviewed returns the review of the given kind and key, or nil.
func (s *Store) Reviewed(kind, key string) (*model.Review, error) {
	rf, err := s.reviews()
	if err != nil {
		return nil, err
	}
	for i := range rf.Reviews {
		if rf.Reviews[i].Kind == kind && rf.Reviews[i].Key == key {
			return &rf.Reviews[i], nil
		}
	}
	return nil, nil
}

// ReviewStatus is where a day's or month's review stands.
type ReviewStatus struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	// Total is the tasks on the page(s); Decided those with a mark.
	Total   int `json:"total"`
	Decided int `json:"decided"`
	// Undecided are the open tasks: each needs a mark before the close.
	Undecided []model.Entry `json:"undecided"`
	Closed    bool          `json:"closed"`
}

// Review reports what is undecided on a day (kind day or morning; key a
// day, default today) or in a month (kind month; key a month, default this
// month): the open tasks on that day's log, or on the month's days and its
// task page.
func (s *Store) Review(kind, key string) (*ReviewStatus, error) {
	var tasks []model.Entry
	switch kind {
	case model.ReviewDay, model.ReviewMorning:
		if key == "" {
			key = s.Today()
		}
		if err := validDate(key); err != nil {
			return nil, err
		}
		es, err := s.List(Filter{From: key, To: key, Type: model.TypeTask})
		if err != nil {
			return nil, err
		}
		tasks = es
	case model.ReviewMonth:
		if key == "" {
			key = s.ThisMonth()
		}
		if err := validMonth(key); err != nil {
			return nil, err
		}
		p, err := s.page(monthFile(key))
		if err != nil {
			return nil, err
		}
		for _, e := range p.Entries {
			if e.Type == model.TypeTask {
				tasks = append(tasks, e)
			}
		}
		SortLogged(tasks)
	default:
		return nil, fmt.Errorf("kind must be day, month or morning")
	}
	st := &ReviewStatus{Kind: kind, Key: key, Total: len(tasks), Undecided: []model.Entry{}}
	for _, e := range tasks {
		if e.Status == model.StatusOpen {
			st.Undecided = append(st.Undecided, e)
		}
	}
	st.Decided = st.Total - len(st.Undecided)
	r, err := s.Reviewed(kind, key)
	if err != nil {
		return nil, err
	}
	st.Closed = r != nil
	return st, nil
}

// ErrUndecided is returned by CloseReview while tasks are still open.
type ErrUndecided struct {
	Kind, Key string
	Left      int
}

func (e ErrUndecided) Error() string {
	return fmt.Sprintf("%d task(s) on %s still need a mark: complete, migrate, schedule or cancel each (or close with force)", e.Left, e.Key)
}

// CloseReview closes a day or month, or sets the morning. A day or month
// with open tasks is refused unless force. A reflection is saved as a note
// tagged `reflection` on that day (or the month's page). Closing again
// updates the record.
func (s *Store) CloseReview(kind, key, reflection string, force bool) (*model.Review, error) {
	st, err := s.Review(kind, key)
	if err != nil {
		return nil, err
	}
	if kind != model.ReviewMorning && len(st.Undecided) > 0 && !force {
		return nil, ErrUndecided{Kind: kind, Key: st.Key, Left: len(st.Undecided)}
	}
	r := model.Review{Kind: kind, Key: st.Key, ClosedAt: s.nowUTC(),
		Forced: kind != model.ReviewMorning && len(st.Undecided) > 0}
	if reflection = strings.TrimSpace(reflection); reflection != "" {
		spec := AddSpec{Type: model.TypeNote, Text: reflection, Tags: []string{"reflection"}, Date: st.Key}
		if kind == model.ReviewMonth {
			spec.Scope, spec.Date, spec.Month = model.ScopeMonth, "", st.Key
		}
		note, err := s.newEntry(spec)
		if err != nil {
			return nil, err
		}
		if err := s.insert(*note); err != nil {
			return nil, err
		}
		s.event(*note, "add", "")
		r.Reflection = note.ID
	}
	rf, err := s.reviews()
	if err != nil {
		return nil, err
	}
	kept := rf.Reviews[:0]
	for _, o := range rf.Reviews {
		if o.Kind == kind && o.Key == st.Key {
			if r.Reflection == "" {
				r.Reflection = o.Reflection
			}
			continue
		}
		kept = append(kept, o)
	}
	rf.Reviews = append(kept, r)
	s.touch("reviews.json")
	return &r, s.commit(fmt.Sprintf("review: close %s %s", kind, st.Key))
}

// ─── Events ─────────────────────────────────────────────────────────────────

// Events reads the event log, oldest first, keeping the events keep accepts
// (nil keeps all).
func (s *Store) Events(keep func(model.Event) bool) ([]model.Event, error) {
	names, err := filepath.Glob(filepath.Join(s.Dir, "events", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := []model.Event{}
	for _, name := range names {
		f, err := os.Open(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			var ev model.Event
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue // a torn last line from a crash is skipped
			}
			if keep == nil || keep(ev) {
				out = append(out, ev)
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
	}
	return out, nil
}

// Stats counts a month's entries and changes.
type Stats struct {
	Month string `json:"month"`
	// ByStatus counts the month's tasks (its days and its task page).
	ByStatus map[model.EntryStatus]int `json:"tasks_by_status"`
	Tasks    int                       `json:"tasks"`
	Events   int                       `json:"events"`
	Notes    int                       `json:"notes"`
	// Actions counts the month's changes by command, and Origins by who
	// made them (cli, tap, agent).
	Actions map[string]int `json:"actions"`
	Origins map[string]int `json:"origins"`
}

// MonthStats counts one month from its shard and the event log.
func (s *Store) MonthStats(month string) (*Stats, error) {
	if err := validMonth(month); err != nil {
		return nil, err
	}
	p, err := s.page(monthFile(month))
	if err != nil {
		return nil, err
	}
	st := &Stats{Month: month, ByStatus: map[model.EntryStatus]int{}, Actions: map[string]int{}, Origins: map[string]int{}}
	for _, e := range p.Entries {
		switch e.Type {
		case model.TypeTask:
			st.Tasks++
			st.ByStatus[e.Status]++
		case model.TypeEvent:
			st.Events++
		default:
			st.Notes++
		}
	}
	loc := s.Location()
	evs, err := s.Events(func(ev model.Event) bool { return ev.At.In(loc).Format("2006-01") == month })
	if err != nil {
		return nil, err
	}
	for _, ev := range evs {
		st.Actions[ev.Action]++
		st.Origins[ev.Origin]++
	}
	return st, nil
}
