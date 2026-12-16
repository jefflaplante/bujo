package store

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
)

// AddSpec describes a new entry.
type AddSpec struct {
	Type model.EntryType // default task
	Text string
	Time string // HH:MM
	// Scope defaults to day. Date is the day (default today) or a future
	// entry's target day; Month a month page (default this month) or a
	// future entry's target month; Collection a bullets collection's name.
	Scope      model.Scope
	Date       string
	Month      string
	Collection string
	Parent     string
	Signifiers []string
	Tags       []string
}

// Add writes a new entry on its page and commits.
func (s *Store) Add(a AddSpec) (*model.Entry, error) {
	e, err := s.newEntry(a)
	if err != nil {
		return nil, err
	}
	if err := s.insert(*e); err != nil {
		return nil, err
	}
	got, _, err := s.find(e.ID)
	if err != nil {
		return nil, err
	}
	s.event(*got, "add", "")
	out := *got
	return &out, s.commit(fmt.Sprintf("add %s: %s", out.Type, truncate(out.Text, 50)))
}

func (s *Store) newEntry(a AddSpec) (*model.Entry, error) {
	if a.Type == "" {
		a.Type = model.TypeTask
	}
	text := tidyText(strings.TrimSpace(a.Text), a.Type, a.Time)
	if text == "" {
		return nil, fmt.Errorf("text is required")
	}
	if !model.ValidType(a.Type) {
		return nil, fmt.Errorf("type must be task, event or note")
	}
	if a.Time != "" {
		if _, err := time.Parse("15:04", a.Time); err != nil {
			return nil, fmt.Errorf("time %q: use HH:MM", a.Time)
		}
	}
	e := model.Entry{
		ID: newID(), Type: a.Type, Text: text, Time: a.Time,
		Status: model.StatusOpen, Signifiers: []string{}, Tags: []string{}, Created: s.nowUTC(),
	}
	e.Thread = e.ID
	if a.Type != model.TypeTask {
		e.Status = model.StatusLogged
	}
	for _, sig := range a.Signifiers {
		if !knownSignifier(sig) {
			return nil, fmt.Errorf("signifier %q: use priority, inspiration or explore", sig)
		}
		if !e.Has(sig) {
			e.Signifiers = append(e.Signifiers, sig)
		}
	}
	for _, t := range a.Tags {
		if t = strings.TrimPrefix(strings.TrimSpace(t), "#"); t != "" && !containsTag(e.Tags, t) {
			e.Tags = append(e.Tags, t)
		}
	}
	if err := s.place(&e, a.Scope, a.Date, a.Month, a.Collection); err != nil {
		return nil, err
	}
	if a.Parent != "" {
		parent, _, err := s.find(a.Parent)
		if err != nil {
			return nil, fmt.Errorf("parent: %w", err)
		}
		if parent.Page() != e.Page() {
			return nil, fmt.Errorf("parent %s is on another page", parent.ID)
		}
		if s.depth(*parent) >= 2 {
			return nil, fmt.Errorf("entries nest two levels deep at most")
		}
		e.Parent = parent.ID
	}
	return &e, nil
}

// place sets the page fields of e, checking them.
func (s *Store) place(e *model.Entry, scope model.Scope, date, month, collection string) error {
	if scope == "" {
		scope = model.ScopeDay
		if collection != "" {
			scope = model.ScopeCollection
		}
	}
	e.Scope, e.Date, e.Month, e.Collection = scope, "", "", ""
	switch scope {
	case model.ScopeDay:
		if date == "" {
			date = s.Today()
		}
		if err := validDate(date); err != nil {
			return err
		}
		e.Date = date
	case model.ScopeMonth:
		if month == "" {
			month = s.ThisMonth()
		}
		if err := validMonth(month); err != nil {
			return err
		}
		e.Month = month
	case model.ScopeFuture:
		if date != "" {
			if err := validDate(date); err != nil {
				return err
			}
			if month != "" && month != date[:7] {
				return fmt.Errorf("date %s is not in month %s", date, month)
			}
			month = date[:7]
		}
		if month != "" {
			if err := validMonth(month); err != nil {
				return err
			}
		}
		e.Date, e.Month = date, month
	case model.ScopeCollection:
		meta, err := s.Collection(collection)
		if err != nil {
			return err
		}
		if meta.Kind != model.KindBullets {
			return fmt.Errorf("collection %q holds %s, not bullets", meta.Name, meta.Kind)
		}
		e.Collection = meta.Slug
	default:
		return fmt.Errorf("scope must be day, month, future or collection")
	}
	return nil
}

// depth is how deeply an entry is nested: 0 for a top-level entry.
func (s *Store) depth(e model.Entry) int {
	d := 0
	for e.Parent != "" && d < 8 {
		p, _, err := s.find(e.Parent)
		if err != nil {
			break
		}
		e = *p
		d++
	}
	return d
}

func knownSignifier(sig string) bool {
	for _, k := range model.Signifiers {
		if k == sig {
			return true
		}
	}
	return false
}

// change finds an entry, lets fn change it, records the event and commits.
func (s *Store) change(id, action string, fn func(e *model.Entry) error) (*model.Entry, error) {
	e, rel, err := s.find(id)
	if err != nil {
		return nil, err
	}
	from := e.Status
	if err := fn(e); err != nil {
		return nil, err
	}
	s.touch(rel)
	s.event(*e, action, from)
	out := *e
	return &out, s.commit(fmt.Sprintf("%s: %s", action, truncate(out.Text, 50)))
}

// Complete marks an open task done.
func (s *Store) Complete(id string) (*model.Entry, error) {
	return s.change(id, "complete", func(e *model.Entry) error {
		if e.Type != model.TypeTask {
			return fmt.Errorf("cannot complete a %s: only tasks", e.Type)
		}
		if e.Status != model.StatusOpen {
			return fmt.Errorf("task %s is %s, not open", e.ID, e.Status)
		}
		now := s.nowUTC()
		e.Status, e.Completed = model.StatusCompleted, &now
		return nil
	})
}

// Reopen takes back a complete or a cancel.
func (s *Store) Reopen(id string) (*model.Entry, error) {
	return s.change(id, "reopen", func(e *model.Entry) error {
		if e.Status != model.StatusCompleted && e.Status != model.StatusCancelled {
			return fmt.Errorf("%s %s is %s: only a completed or cancelled entry can be reopened", e.Type, e.ID, e.Status)
		}
		e.Status, e.Completed, e.Cancelled = restingStatus(e.Type), nil, nil
		return nil
	})
}

// restingStatus is the status of an entry nothing has happened to.
func restingStatus(t model.EntryType) model.EntryStatus {
	if t == model.TypeTask {
		return model.StatusOpen
	}
	return model.StatusLogged
}

// Cancel strikes an entry: a task that is no longer worth doing, an event
// that did not happen, a note that was wrong. It stays on its page.
func (s *Store) Cancel(id string) (*model.Entry, error) {
	return s.change(id, "cancel", func(e *model.Entry) error {
		if e.Status != restingStatus(e.Type) {
			return fmt.Errorf("%s %s is %s: it cannot be cancelled", e.Type, e.ID, e.Status)
		}
		now := s.nowUTC()
		e.Status, e.Cancelled = model.StatusCancelled, &now
		return nil
	})
}

// EditSpec names what to change; nil fields stay.
type EditSpec struct {
	Text *string
	Time *string
	Type *model.EntryType
	Tags *[]string
}

// Edit changes an entry's text, time, type or tags. Changing the type of an
// entry nothing has happened to (a note that turns out to be a task) gives
// it the new type's resting status.
func (s *Store) Edit(id string, spec EditSpec) (*model.Entry, error) {
	return s.change(id, "edit", func(e *model.Entry) error {
		if spec.Text == nil && spec.Time == nil && spec.Type == nil && spec.Tags == nil {
			return fmt.Errorf("give at least one of text, time, type or tags")
		}
		if spec.Text != nil {
			t := strings.TrimSpace(*spec.Text)
			if t == "" {
				return fmt.Errorf("text cannot be empty")
			}
			e.Text = t
		}
		if spec.Time != nil {
			if *spec.Time != "" {
				if _, err := time.Parse("15:04", *spec.Time); err != nil {
					return fmt.Errorf("time %q: use HH:MM", *spec.Time)
				}
			}
			e.Time = *spec.Time
		}
		if spec.Type != nil && *spec.Type != e.Type {
			if !model.ValidType(*spec.Type) {
				return fmt.Errorf("type must be task, event or note")
			}
			if e.Status != restingStatus(e.Type) {
				return fmt.Errorf("%s %s is %s: its type cannot change", e.Type, e.ID, e.Status)
			}
			e.Type, e.Status = *spec.Type, restingStatus(*spec.Type)
		}
		if spec.Tags != nil {
			e.Tags = []string{}
			for _, t := range *spec.Tags {
				if t = strings.TrimPrefix(strings.TrimSpace(t), "#"); t != "" && !containsTag(e.Tags, t) {
					e.Tags = append(e.Tags, t)
				}
			}
		}
		return nil
	})
}

// Signify sets (on true), clears (on false) or toggles (on nil) a signifier.
func (s *Store) Signify(id, sig string, on *bool) (*model.Entry, error) {
	return s.change(id, "signify", func(e *model.Entry) error {
		if !knownSignifier(sig) {
			return fmt.Errorf("signifier %q: use priority, inspiration or explore", sig)
		}
		want := !e.Has(sig)
		if on != nil {
			want = *on
		}
		kept := []string{}
		for _, k := range model.Signifiers { // keep display order
			if (k == sig && want) || (k != sig && e.Has(k)) {
				kept = append(kept, k)
			}
		}
		e.Signifiers = kept
		return nil
	})
}

// ─── Moving entries ─────────────────────────────────────────────────────────

// Hops is how many times the entry's task has been copied forward to reach
// this copy: the copies in its thread before it.
func (s *Store) Hops(e model.Entry) int {
	n := 0
	for e.From != "" && n < 1000 {
		p, _, err := s.find(e.From)
		if err != nil {
			break
		}
		e = *p
		n++
	}
	return n
}

// copyTo marks the original with status, writes an open copy on the page
// place describes and commits. It returns the original and the copy. An
// entry that is already on that page is refused, unless it is given new
// words: then they replace the old ones and no copy is made.
func (s *Store) copyTo(id, action string, status model.EntryStatus, rewrite string, check func(e model.Entry) error, place func(c *model.Entry) error) (*model.Entry, *model.Entry, error) {
	e, rel, err := s.find(id)
	if err != nil {
		return nil, nil, err
	}
	if err := check(*e); err != nil {
		return nil, nil, err
	}
	c := model.Entry{
		ID: newID(), Thread: e.Thread, From: e.ID, Type: e.Type, Text: e.Text, Time: e.Time,
		Status:     restingStatus(e.Type),
		Signifiers: append([]string{}, e.Signifiers...), Tags: append([]string{}, e.Tags...),
		Created: s.nowUTC(),
	}
	if rewrite = strings.TrimSpace(rewrite); rewrite != "" {
		c.Text = rewrite
	}
	if err := place(&c); err != nil {
		return nil, nil, err
	}
	if c.Page() == e.Page() {
		if rewrite == "" || rewrite == e.Text {
			return nil, nil, fmt.Errorf("%s %s is already on that page", e.Type, e.ID)
		}
		// Written out again on the page it is already on: there is
		// nowhere to copy it to, so the words change where it stands.
		before := *e
		after, err := s.change(id, "rewrite", func(e *model.Entry) error {
			e.Text = rewrite
			return nil
		})
		return &before, after, err
	}
	from := e.Status
	e.Status = status
	orig := *e
	s.touch(rel)
	if err := s.insert(c); err != nil {
		return nil, nil, err
	}
	got, _, err := s.find(c.ID)
	if err != nil {
		return nil, nil, err
	}
	s.event(orig, action, from)
	s.event(*got, action, "")
	out := *got
	return &orig, &out, s.commit(fmt.Sprintf("%s: %s", action, truncate(out.Text, 50)))
}

// MigrateSpec says where a task goes. Exactly one of ToDate, ToMonth and
// Collection is set.
type MigrateSpec struct {
	ToDate     string // a day
	ToMonth    string // a month's task page
	Collection string // a bullets collection
	// Rewrite is the task written out again. It is required once the task
	// has been migrated config rewrite_after times: on paper the cost of
	// copying a task is what makes you drop it.
	Rewrite string
}

// ErrRewrite is returned by Migrate for a task that must be rewritten.
type ErrRewrite struct {
	ID   string
	Hops int
}

func (e ErrRewrite) Error() string {
	return fmt.Sprintf("task %s has been migrated %d times: rewrite it to keep it (rewrite), or cancel it", e.ID, e.Hops)
}

// Migrate moves an open task (or an event) forward: the original stays on
// its page marked migrated, and an open copy is written on the target.
func (s *Store) Migrate(id string, m MigrateSpec) (orig, copy *model.Entry, err error) {
	limit := 3
	if cfg, err := s.LoadConfig(); err == nil {
		limit = cfg.RewriteLimit()
	}
	return s.copyTo(id, "migrate", model.StatusMigrated, m.Rewrite, func(e model.Entry) error {
		if e.Type == model.TypeNote {
			return fmt.Errorf("cannot migrate a note: only tasks and events")
		}
		if e.Status != restingStatus(e.Type) {
			return fmt.Errorf("cannot migrate %s %s: it is %s", e.Type, e.ID, e.Status)
		}
		if hops := s.Hops(e); e.Type == model.TypeTask && limit > 0 && hops >= limit && strings.TrimSpace(m.Rewrite) == "" {
			return ErrRewrite{ID: e.ID, Hops: hops}
		}
		return nil
	}, func(c *model.Entry) error {
		switch {
		case m.Collection != "":
			return s.place(c, model.ScopeCollection, "", "", m.Collection)
		case m.ToMonth != "":
			return s.place(c, model.ScopeMonth, "", m.ToMonth, "")
		case m.ToDate != "":
			return s.place(c, model.ScopeDay, m.ToDate, "", "")
		}
		return fmt.Errorf("say where to migrate to: a day, a month or a collection")
	})
}

// Schedule sends an open task (or an event) to the future log: the original
// is marked scheduled and an open copy is written there for month or date
// (neither = someday).
func (s *Store) Schedule(id, month, date string) (orig, copy *model.Entry, err error) {
	return s.copyTo(id, "schedule", model.StatusScheduled, "", func(e model.Entry) error {
		if e.Type == model.TypeNote {
			return fmt.Errorf("cannot schedule a note: only tasks and events")
		}
		if e.Status != restingStatus(e.Type) {
			return fmt.Errorf("cannot schedule %s %s: it is %s", e.Type, e.ID, e.Status)
		}
		if e.Scope == model.ScopeFuture {
			return fmt.Errorf("%s %s is already in the future log", e.Type, e.ID)
		}
		return nil
	}, func(c *model.Entry) error {
		return s.place(c, model.ScopeFuture, date, month, "")
	})
}

// Pull brings a future-log or month-page entry nearer: the original is
// marked migrated and an open copy is written on today (toMonth false) or on
// this month's task page (toMonth true, future entries only).
func (s *Store) Pull(id string, toMonth bool) (orig, copy *model.Entry, err error) {
	return s.copyTo(id, "pull", model.StatusMigrated, "", func(e model.Entry) error {
		if e.Scope != model.ScopeFuture && e.Scope != model.ScopeMonth {
			return fmt.Errorf("only a future-log or month-page entry can be pulled: %s is a %s entry", e.ID, e.Scope)
		}
		if e.Status != restingStatus(e.Type) {
			return fmt.Errorf("cannot pull %s %s: it is %s", e.Type, e.ID, e.Status)
		}
		return nil
	}, func(c *model.Entry) error {
		if toMonth {
			return s.place(c, model.ScopeMonth, "", s.ThisMonth(), "")
		}
		return s.place(c, model.ScopeDay, s.Today(), "", "")
	})
}

// ─── Queries ────────────────────────────────────────────────────────────────

// Filter selects entries. Empty fields do not filter.
type Filter struct {
	Scope      model.Scope // "" = day entries
	From, To   string      // day range (day entries)
	Month      string      // month page, or future target month
	Collection string
	Status     model.EntryStatus
	Type       model.EntryType
	Tag        string
}

// List returns the entries the filter selects, in page then seq order.
func (s *Store) List(f Filter) ([]model.Entry, error) {
	var rels []string
	switch f.Scope {
	case "", model.ScopeDay:
		f.Scope = model.ScopeDay
		months, err := s.Months()
		if err != nil {
			return nil, err
		}
		for _, m := range months {
			if (f.From == "" || m >= f.From[:7]) && (f.To == "" || m <= f.To[:7]) {
				rels = append(rels, monthFile(m))
			}
		}
	case model.ScopeMonth:
		if f.Month == "" {
			f.Month = s.ThisMonth()
		}
		rels = []string{monthFile(f.Month)}
	case model.ScopeFuture:
		rels = []string{"future.json"}
	case model.ScopeCollection:
		meta, err := s.Collection(f.Collection)
		if err != nil {
			return nil, err
		}
		if meta.Kind != model.KindBullets {
			return nil, fmt.Errorf("collection %q holds %s, not bullets", meta.Name, meta.Kind)
		}
		rels = []string{meta.File}
	default:
		return nil, fmt.Errorf("scope must be day, month, future or collection")
	}
	out := []model.Entry{}
	err := s.each(rels, func(_ string, e *model.Entry) bool {
		switch {
		case e.Scope != f.Scope,
			f.Scope == model.ScopeDay && (f.From != "" && e.Date < f.From || f.To != "" && e.Date > f.To),
			f.Scope != model.ScopeDay && f.Scope != model.ScopeCollection && f.Month != "" && e.Month != f.Month,
			f.Status != "" && e.Status != f.Status,
			f.Type != "" && e.Type != f.Type,
			f.Tag != "" && !containsTag(e.Tags, f.Tag):
			return true
		}
		out = append(out, *e)
		return true
	})
	SortLogged(out)
	return out, err
}

// SortLogged orders entries by page (days and months ascending, undated
// future entries last), then in the order they were logged.
func SortLogged(es []model.Entry) {
	key := func(e model.Entry) string {
		switch {
		case e.Date != "":
			return e.Date
		case e.Month != "":
			return e.Month + "-99"
		}
		return "9999"
	}
	sort.SliceStable(es, func(i, j int) bool {
		if ki, kj := key(es[i]), key(es[j]); ki != kj {
			return ki < kj
		}
		return es[i].Seq < es[j].Seq
	})
}

// All returns every entry in the journal.
func (s *Store) All() ([]model.Entry, error) {
	rels, err := s.pageFiles()
	if err != nil {
		return nil, err
	}
	out := []model.Entry{}
	err = s.each(rels, func(_ string, e *model.Entry) bool {
		out = append(out, *e)
		return true
	})
	return out, err
}

// Search finds entries whose text contains query (case-insensitive), in
// every scope or just one.
func (s *Store) Search(query string, scope model.Scope) ([]model.Entry, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	out := []model.Entry{}
	for _, e := range all {
		if (scope == "" || e.Scope == scope) && strings.Contains(strings.ToLower(e.Text), q) {
			out = append(out, e)
		}
	}
	SortLogged(out)
	return out, nil
}

// Thread returns every copy of an entry's task, oldest first.
func (s *Store) Thread(id string) ([]model.Entry, error) {
	e, _, err := s.find(id)
	if err != nil {
		return nil, err
	}
	thread := e.Thread
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	out := []model.Entry{}
	for _, o := range all {
		if o.Thread == thread {
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

// First returns the first copy of an entry's task (the entry itself when it
// was never moved).
func (s *Store) First(e model.Entry) model.Entry {
	if e.Thread == e.ID || e.Thread == "" {
		return e
	}
	if f, _, err := s.find(e.Thread); err == nil {
		return *f
	}
	return e
}

// StaleTask is an open task that keeps being put off.
type StaleTask struct {
	model.Entry
	DaysOpen int    `json:"days_open"`
	Hops     int    `json:"migrations"`
	First    string `json:"first_logged"` // the day it was first written
}

// Stale returns open tasks first logged days or more ago, or migrated hops
// or more times, oldest first. A threshold of 0 is not applied.
func (s *Store) Stale(days, hops int) ([]StaleTask, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	now := s.Clock()
	out := []StaleTask{}
	for _, e := range all {
		if e.Type != model.TypeTask || e.Status != model.StatusOpen {
			continue
		}
		first := s.First(e)
		st := StaleTask{Entry: e, Hops: s.Hops(e), First: first.Created.In(now.Location()).Format("2006-01-02"),
			DaysOpen: int(now.Sub(first.Created).Hours() / 24)}
		if (days > 0 && st.DaysOpen >= days) || (hops > 0 && st.Hops >= hops) {
			out = append(out, st)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DaysOpen > out[j].DaysOpen })
	return out, nil
}

// Reschedule gives a future-log entry a new target month or day (neither =
// someday). The entry stays where it is: the future log is one page, so
// moving a target leaves no copy behind.
func (s *Store) Reschedule(id, month, date string) (*model.Entry, error) {
	return s.change(id, "reschedule", func(e *model.Entry) error {
		if e.Scope != model.ScopeFuture {
			return fmt.Errorf("%s %s is not in the future log", e.Type, e.ID)
		}
		if e.Status != restingStatus(e.Type) {
			return fmt.Errorf("cannot reschedule %s %s: it is %s", e.Type, e.ID, e.Status)
		}
		return s.place(e, model.ScopeFuture, date, month, "")
	})
}

// Copies maps the id of each given entry that was migrated or scheduled to
// the copy made from it. It looks where a copy usually lands: the entry's
// own month and the next, the future log and the collections.
func (s *Store) Copies(es []model.Entry) map[string]model.Entry {
	want := map[string]bool{}
	seen := map[string]bool{}
	var rels []string
	add := func(rel string) {
		if !seen[rel] {
			seen[rel] = true
			rels = append(rels, rel)
		}
	}
	for _, e := range es {
		if e.Status != model.StatusMigrated && e.Status != model.StatusScheduled {
			continue
		}
		want[e.ID] = true
		month := e.Month
		if e.Scope == model.ScopeDay && len(e.Date) >= 7 {
			month = e.Date[:7]
		}
		if t, err := time.Parse("2006-01", month); err == nil {
			add(monthFile(month))
			add(monthFile(t.AddDate(0, 1, 0).Format("2006-01")))
		}
	}
	out := map[string]model.Entry{}
	if len(want) == 0 {
		return out
	}
	add(monthFile(s.ThisMonth()))
	add("future.json")
	if idx, err := s.Collections(); err == nil {
		for _, c := range idx.Collections {
			if c.Kind == model.KindBullets && c.File != "" {
				add(c.File)
			}
		}
	}
	_ = s.each(rels, func(_ string, e *model.Entry) bool {
		if e.From != "" && want[e.From] {
			out[e.From] = *e
		}
		return true
	})
	return out
}
