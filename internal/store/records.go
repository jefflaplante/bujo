package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jefflaplante/bujo/internal/model"
)

// Records have an identity so one can be edited or removed: the reserved
// field "_id", an 8-character id like an entry's. AddRecord gives every new
// record one; `bujo upgrade` gives one to each record written before ids
// existed (EnsureRecordIDs). The field is the store's own: it is never part
// of what a person types or reads as the record's fields.

// RecordIDKey is the reserved field that holds a record's id.
const RecordIDKey = "_id"

// RecordID is a record's id, "" for one written before ids existed.
func RecordID(r map[string]any) string {
	id, _ := r[RecordIDKey].(string)
	return id
}

// RecordFields is a record without the store's own field.
func RecordFields(r map[string]any) map[string]any {
	out := make(map[string]any, len(r))
	for k, v := range r {
		if k != RecordIDKey {
			out[k] = v
		}
	}
	return out
}

// cleanRecord checks a record's fields as given by a caller and returns
// them without a reserved field.
func cleanRecord(fields map[string]any) (map[string]any, error) {
	out := RecordFields(fields)
	if len(out) == 0 {
		return nil, fmt.Errorf("a record needs at least one field")
	}
	for k := range out {
		if strings.HasPrefix(k, "_") {
			return nil, fmt.Errorf("the field name %q is reserved: names starting with _ are the journal's own", k)
		}
	}
	return out, nil
}

// recordsPage is a records collection and its page.
func (s *Store) recordsPage(name string) (*model.CollectionMeta, *model.Page, error) {
	meta, err := s.Collection(name)
	if err != nil {
		return nil, nil, err
	}
	if meta.Kind != model.KindRecords {
		return nil, nil, fmt.Errorf("collection %q holds %s, not records", meta.Name, meta.Kind)
	}
	p, err := s.page(meta.File)
	if err != nil {
		return nil, nil, err
	}
	return meta, p, nil
}

// findRecord is the index of the record with the given id or unique prefix.
func findRecord(p *model.Page, id string) (int, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return -1, fmt.Errorf("a record id is required")
	}
	hit, n := -1, 0
	for i, r := range p.Records {
		rid := RecordID(r)
		if rid == id {
			return i, nil
		}
		if rid != "" && strings.HasPrefix(rid, id) {
			hit = i
			n++
		}
	}
	switch n {
	case 0:
		return -1, fmt.Errorf("no record found matching %q", id)
	case 1:
		return hit, nil
	}
	return -1, fmt.Errorf("ambiguous prefix %q matches %d records", id, n)
}

// AddRecord adds a freeform record to a records collection and returns it
// as stored, with its id.
func (s *Store) AddRecord(name string, record map[string]any) (map[string]any, error) {
	meta, err := s.Collection(name)
	if err != nil {
		return nil, err
	}
	if meta.Kind != model.KindRecords {
		return nil, fmt.Errorf("collection %q holds %s: add to it with log", meta.Name, meta.Kind)
	}
	fields, err := cleanRecord(record)
	if err != nil {
		return nil, err
	}
	p, err := s.page(meta.File)
	if err != nil {
		return nil, err
	}
	fields[RecordIDKey] = newID()
	p.Records = append(p.Records, fields)
	s.touch(meta.File)
	return fields, s.commit("collection: add record to " + meta.Name)
}

// EditRecord replaces the fields of one record; its id stays.
func (s *Store) EditRecord(name, id string, record map[string]any) (map[string]any, error) {
	meta, p, err := s.recordsPage(name)
	if err != nil {
		return nil, err
	}
	i, err := findRecord(p, id)
	if err != nil {
		return nil, err
	}
	fields, err := cleanRecord(record)
	if err != nil {
		return nil, err
	}
	fields[RecordIDKey] = RecordID(p.Records[i])
	p.Records[i] = fields
	s.touch(meta.File)
	return fields, s.commit("collection: edit record in " + meta.Name)
}

// EditRecordLine is EditRecord for a record typed as one line (see
// ParseRecordLine). A typed value is text; a field whose typed value is
// what the stored one reads as keeps the stored value, so a number, a list
// or true that was not touched stays what it was.
func (s *Store) EditRecordLine(name, id, line string) (map[string]any, error) {
	_, p, err := s.recordsPage(name)
	if err != nil {
		return nil, err
	}
	i, err := findRecord(p, id)
	if err != nil {
		return nil, err
	}
	typed, err := ParseRecordLine(line)
	if err != nil {
		return nil, err
	}
	old := p.Records[i]
	for k, v := range typed {
		if was, ok := old[k]; ok && RecordText(was) == v {
			typed[k] = was
		}
	}
	return s.EditRecord(name, RecordID(old), typed)
}

// RemoveRecord takes one record out of its collection and returns it. The
// commit before it still has the record.
func (s *Store) RemoveRecord(name, id string) (map[string]any, error) {
	meta, p, err := s.recordsPage(name)
	if err != nil {
		return nil, err
	}
	i, err := findRecord(p, id)
	if err != nil {
		return nil, err
	}
	gone := p.Records[i]
	p.Records = append(p.Records[:i:i], p.Records[i+1:]...)
	s.touch(meta.File)
	return gone, s.commit("collection: remove record from " + meta.Name)
}

// EnsureRecordIDs gives an id to every record that has none, in one commit,
// and returns how many it gave. Run again it changes nothing.
func (s *Store) EnsureRecordIDs() (int, error) {
	if err := s.Ready(); err != nil {
		return 0, err
	}
	s.reset()
	idx, err := s.Collections()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range idx.Collections {
		if c.Kind != model.KindRecords || c.File == "" {
			continue
		}
		p, err := s.page(c.File)
		if err != nil {
			return 0, err
		}
		seen := map[string]bool{}
		for _, r := range p.Records {
			seen[RecordID(r)] = true
		}
		for _, r := range p.Records {
			if r == nil || RecordID(r) != "" {
				continue
			}
			id := newID()
			for seen[id] {
				id = newID()
			}
			seen[id] = true
			r[RecordIDKey] = id
			s.touch(c.File)
			n++
		}
	}
	if n == 0 {
		s.reset()
		return 0, nil
	}
	return n, s.commit(fmt.Sprintf("records: ids for %d records", n))
}

// RecordText is a record's value as one line of text.
func RecordText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.Join(strings.Fields(x), " ")
	case nil:
		return ""
	case bool, float64, int:
		return fmt.Sprint(x)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// ─── Changing a collection itself ───────────────────────────────────────────

// RenameCollection gives a collection a new name. Its slug, and so its
// file and the entries on its page, stay as they are: the collection is
// still found by its old name's slug as well as by the new name.
func (s *Store) RenameCollection(name, to string) (*model.CollectionMeta, error) {
	to = strings.TrimSpace(to)
	if Slug(to) == "" {
		return nil, fmt.Errorf("a collection name with a letter or digit is required")
	}
	if len([]rune(to)) > 80 {
		return nil, fmt.Errorf("a collection name is at most 80 characters")
	}
	meta, err := s.Collection(name)
	if err != nil {
		return nil, err
	}
	if other, err := s.Collection(to); err == nil && other.Slug != meta.Slug {
		return nil, fmt.Errorf("collection %q already exists", other.Name)
	}
	if meta.Name == to {
		return meta, nil
	}
	old := meta.Name
	meta.Name = to
	s.touch("collections.json")
	if meta.File != "" {
		p, err := s.page(meta.File)
		if err != nil {
			return nil, err
		}
		p.Name = to
		s.touch(meta.File)
	}
	return meta, s.commit(fmt.Sprintf("collection: rename %s to %s", old, to))
}

// DescribeCollection sets what a collection is for; "" clears it.
func (s *Store) DescribeCollection(name, description string) (*model.CollectionMeta, error) {
	description = strings.Join(strings.Fields(description), " ")
	if len([]rune(description)) > 300 {
		return nil, fmt.Errorf("a description is at most 300 characters")
	}
	meta, err := s.Collection(name)
	if err != nil {
		return nil, err
	}
	meta.Description = description
	s.touch("collections.json")
	return meta, s.commit("collection: describe " + meta.Name)
}

// DeleteCollection removes a collection: its line in the index and its
// page, or a tracker's marks. Nothing of it is kept in the journal's
// files; the commit before this one still has all of it, so
// `git -C <journal> revert <commit>` brings it back.
func (s *Store) DeleteCollection(name string) (*model.CollectionMeta, error) {
	meta, err := s.Collection(name)
	if err != nil {
		return nil, err
	}
	gone := *meta
	idx, err := s.Collections()
	if err != nil {
		return nil, err
	}
	kept := idx.Collections[:0:0]
	for _, c := range idx.Collections {
		if c.Slug != gone.Slug {
			kept = append(kept, c)
		}
	}
	idx.Collections = kept
	s.touch("collections.json")
	if gone.Kind == model.KindTracker {
		tf, err := s.trackers()
		if err != nil {
			return nil, err
		}
		left := tf.Trackers[:0:0]
		for _, t := range tf.Trackers {
			if t.Slug != gone.Slug {
				left = append(left, t)
			}
		}
		if len(left) != len(tf.Trackers) {
			tf.Trackers = left
			s.touch("trackers.json")
		}
	}
	if gone.File != "" {
		delete(s.files, gone.File)
		delete(s.dirty, gone.File)
		if err := os.Remove(filepath.Join(s.Dir, gone.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.reset()
			return nil, fmt.Errorf("removing %s: %w", gone.File, err)
		}
	}
	return &gone, s.commit("collection: delete " + gone.Name)
}
