package store

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
)

// ConvertOptions says how a records collection becomes trackers. Empty
// fields are inferred from the records.
type ConvertOptions struct {
	NameField  string // the field naming each tracker
	DatesField string // the field holding the days it was done
	DryRun     bool
}

// ConvertedTracker is one tracker a conversion makes or adds to.
type ConvertedTracker struct {
	Name     string   `json:"name"`
	Exists   bool     `json:"exists"`   // a tracker of that name was there already
	NewDays  []string `json:"new_days"` // days marked by this conversion
	Records  int      `json:"records"`  // records it came from
	SkipDays []string `json:"skipped_values,omitempty"`
}

// ConvertPlan is what a conversion does (or did).
type ConvertPlan struct {
	From       string             `json:"from"`
	NameField  string             `json:"name_field"`
	DatesField string             `json:"dates_field,omitempty"`
	Trackers   []ConvertedTracker `json:"trackers"`
	Changed    bool               `json:"changed"`
	DryRun     bool               `json:"dry_run"`
}

// The fields tried, in order, for a habit's name.
var nameFieldGuesses = []string{"name", "habit", "title", "tracker", "text"}

// ConvertToTrackers turns a records collection of habits into tracker
// collections: one tracker per distinct value of the name field, marked on
// every day its records' dates field holds. The records collection itself
// is left as it is. A tracker already there of the same name gets the
// missing days only, so running it again changes nothing. Everything it
// changes is one commit; a dry run changes nothing.
//
// The dates field may hold a day (YYYY-MM-DD, or a timestamp), a list of
// days, a string of days separated by commas or spaces, or an object whose
// keys are days and whose values say whether that day counts (true, 1,
// "x", "yes", "done"). A value that is none of these is reported, not
// guessed at.
func (s *Store) ConvertToTrackers(name string, o ConvertOptions) (*ConvertPlan, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	s.reset()
	meta, err := s.Collection(name)
	if err != nil {
		return nil, err
	}
	if meta.Kind != model.KindRecords {
		return nil, fmt.Errorf("collection %q holds %s: only a records collection can be converted", meta.Name, meta.Kind)
	}
	page, err := s.CollectionPage(meta)
	if err != nil {
		return nil, err
	}
	recs := page.Records
	if len(recs) == 0 {
		return nil, fmt.Errorf("collection %q has no records to convert", meta.Name)
	}
	keys := recordKeys(recs)
	nameField, err := pickField(recs, keys, o.NameField, "--name-field", func(f string) bool {
		for _, r := range recs {
			if v, ok := field(r, f).(string); !ok || strings.TrimSpace(v) == "" {
				return false
			}
		}
		return true
	}, nameFieldGuesses)
	if err != nil {
		return nil, err
	}
	datesField := o.DatesField
	if datesField != "" {
		if !hasKey(keys, datesField) {
			return nil, fmt.Errorf("no record has the field %q; the records' fields are: %s", datesField, strings.Join(keys, ", "))
		}
	} else {
		var found []string
		for _, k := range keys {
			if strings.EqualFold(k, nameField) {
				continue
			}
			if datesLike(recs, k) {
				found = append(found, k)
			}
		}
		switch len(found) {
		case 0: // no days to mark: the trackers start empty
		case 1:
			datesField = found[0]
		default:
			return nil, fmt.Errorf("more than one field holds days (%s): say which with --dates-field", strings.Join(found, ", "))
		}
	}

	plan := &ConvertPlan{From: meta.Name, NameField: nameField, DatesField: datesField, DryRun: o.DryRun}
	byName := map[string]*ConvertedTracker{}
	days := map[string]map[string]bool{}
	var order []string
	for _, r := range recs {
		n := strings.TrimSpace(field(r, nameField).(string))
		key := strings.ToLower(n)
		t := byName[key]
		if t == nil {
			t = &ConvertedTracker{Name: n}
			byName[key] = t
			days[key] = map[string]bool{}
			order = append(order, key)
		}
		t.Records++
		if datesField == "" {
			continue
		}
		got, bad := daysOf(field(r, datesField))
		for _, d := range got {
			days[key][d] = true
		}
		t.SkipDays = append(t.SkipDays, bad...)
	}

	idx, err := s.Collections()
	if err != nil {
		return nil, err
	}
	tf, err := s.trackers()
	if err != nil {
		return nil, err
	}
	for _, key := range order {
		t := byName[key]
		if Slug(t.Name) == "" {
			return nil, fmt.Errorf("the record name %q has no letter or digit to name a tracker", t.Name)
		}
		var have map[string]bool
		if c, err := s.Collection(t.Name); err == nil {
			if c.Kind != model.KindTracker {
				return nil, fmt.Errorf("%q is already a %s collection: rename one of them first", c.Name, c.Kind)
			}
			t.Exists = true
			t.Name = c.Name
			if have, err = s.TrackerDays(c.Slug); err != nil {
				return nil, err
			}
		}
		for d := range days[key] {
			if !have[d] {
				t.NewDays = append(t.NewDays, d)
			}
		}
		sort.Strings(t.NewDays)
		if !t.Exists || len(t.NewDays) > 0 {
			plan.Changed = true
		}
		plan.Trackers = append(plan.Trackers, *t)
	}
	if o.DryRun || !plan.Changed {
		s.reset()
		return plan, nil
	}

	for _, t := range plan.Trackers {
		slug := Slug(t.Name)
		if !t.Exists {
			idx.Collections = append(idx.Collections, model.CollectionMeta{
				Name: t.Name, Slug: slug, Kind: model.KindTracker,
				Description: "From the " + meta.Name + " collection", Created: s.nowUTC(),
			})
			s.touch("collections.json")
		}
		if len(t.NewDays) == 0 {
			continue
		}
		var tr *model.Tracker
		for i := range tf.Trackers {
			if tf.Trackers[i].Slug == slug {
				tr = &tf.Trackers[i]
			}
		}
		if tr == nil {
			tf.Trackers = append(tf.Trackers, model.Tracker{Slug: slug, Days: []string{}})
			tr = &tf.Trackers[len(tf.Trackers)-1]
		}
		tr.Days = append(tr.Days, t.NewDays...)
		sort.Strings(tr.Days)
		s.touch("trackers.json")
	}
	return plan, s.commit(fmt.Sprintf("collection: convert %s to %d trackers", meta.Name, len(plan.Trackers)))
}

// recordKeys is every field name the records use, sorted.
func recordKeys(recs []map[string]any) []string {
	seen := map[string]bool{}
	for _, r := range recs {
		for k := range r {
			if k != RecordIDKey {
				seen[k] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hasKey(keys []string, k string) bool {
	for _, x := range keys {
		if strings.EqualFold(x, k) {
			return true
		}
	}
	return false
}

// field is a record's value for a field name, matched without case.
func field(r map[string]any, f string) any {
	if v, ok := r[f]; ok {
		return v
	}
	for k, v := range r {
		if strings.EqualFold(k, f) {
			return v
		}
	}
	return nil
}

// pickField is the field given, which must suit, or the first of guesses
// that suits; failing both, an error listing the records' fields.
func pickField(recs []map[string]any, keys []string, given, flag string, suits func(string) bool, guesses []string) (string, error) {
	if given != "" {
		if !hasKey(keys, given) {
			return "", fmt.Errorf("no record has the field %q; the records' fields are: %s", given, strings.Join(keys, ", "))
		}
		if !suits(given) {
			return "", fmt.Errorf("the field %q is not a non-empty text in every record", given)
		}
		return given, nil
	}
	for _, g := range guesses {
		if hasKey(keys, g) && suits(g) {
			return g, nil
		}
	}
	return "", fmt.Errorf("cannot tell which field names each habit; the records' fields are: %s. Say which with %s",
		strings.Join(keys, ", "), flag)
}

// datesLike reports whether every record that has the field holds days in
// it, and at least one does.
func datesLike(recs []map[string]any, f string) bool {
	any1 := false
	for _, r := range recs {
		v := field(r, f)
		if v == nil {
			continue
		}
		got, bad := daysOf(v)
		if len(bad) > 0 || len(got) == 0 {
			return false
		}
		any1 = true
	}
	return any1
}

// daysOf reads the days a value holds, and the parts it could not read.
func daysOf(v any) (days, bad []string) {
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if d, ok := asDay(s); ok {
			days = append(days, d)
		} else {
			bad = append(bad, s)
		}
	}
	switch x := v.(type) {
	case nil:
	case string:
		for _, part := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
			add(part)
		}
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				add(s)
			} else {
				bad = append(bad, fmt.Sprint(e))
			}
		}
	case map[string]any:
		for k, val := range x {
			if !truthy(val) {
				continue
			}
			add(k)
		}
	default:
		bad = append(bad, fmt.Sprint(x))
	}
	sort.Strings(days)
	return days, bad
}

func asDay(s string) (string, bool) {
	if _, err := time.Parse("2006-01-02", s); err == nil {
		return s, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Format("2006-01-02"), true
	}
	return "", false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "x", "yes", "y", "done", "true", "1", "✓", "✔":
			return true
		}
	}
	return false
}
