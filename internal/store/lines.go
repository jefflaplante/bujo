package store

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/jefflaplante/bujo/internal/model"
)

// Lines typed on a device: a new collection, and a record. Both arrive as
// one line of text from a tile's typed input, so both have a short form
// a person can type on a phone.

// RecordFieldMax bounds a typed record: its fields, a key's length and a
// value's length.
const (
	RecordFieldMax = 20
	RecordKeyMax   = 40
	RecordValueMax = 300
)

// ParseRecordLine reads a record typed as one line:
//
//	name: Rex; date: January 1     two fields
//	Dune                           plain text: {"text": "Dune"}
//
// A line with no colon is plain text. Otherwise each part between
// semicolons is `key: value`, split at its first colon. The error says
// what is wrong in words a person can act on.
func ParseRecordLine(line string) (map[string]any, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil, fmt.Errorf("type a record: a line of text, or key: value; key: value")
	}
	if !strings.Contains(line, ":") {
		if len([]rune(line)) > RecordValueMax {
			return nil, fmt.Errorf("the record is longer than %d characters", RecordValueMax)
		}
		return map[string]any{"text": line}, nil
	}
	out := map[string]any{}
	for _, part := range strings.Split(line, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case !ok:
			return nil, fmt.Errorf("%q has no colon: write each field as key: value, as in name: Rex; date: January 1", clipText(part, 40))
		case k == "":
			return nil, fmt.Errorf("a field has no name before its colon: write key: value")
		case len([]rune(k)) > RecordKeyMax:
			return nil, fmt.Errorf("the field name %q is longer than %d characters", clipText(k, 40), RecordKeyMax)
		case !validKey(k):
			return nil, fmt.Errorf("the field name %q may hold letters, digits, spaces, - and _ only", clipText(k, 40))
		case v == "":
			return nil, fmt.Errorf("the field %q has no value", k)
		case len([]rune(v)) > RecordValueMax:
			return nil, fmt.Errorf("the value of %q is longer than %d characters", k, RecordValueMax)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("the field %q is given twice", k)
		}
		out[k] = v
		if len(out) > RecordFieldMax {
			return nil, fmt.Errorf("a record has at most %d fields", RecordFieldMax)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("type a record: a line of text, or key: value; key: value")
	}
	return out, nil
}

func validKey(k string) bool {
	for _, r := range k {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ParseCollectionLine reads a new collection typed as one line: its name,
// or `records:` or `tracker:` (also `trackers:`, `bullets:`) before it to
// choose that kind. A name alone is a bullets collection.
func ParseCollectionLine(line string) (name, kind string) {
	line = strings.TrimSpace(line)
	if k, rest, ok := strings.Cut(line, ":"); ok {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "bullets", "bullet", "page":
			return bareName(rest), model.KindBullets
		case "records", "record":
			return bareName(rest), model.KindRecords
		case "tracker", "trackers", "habit":
			return bareName(rest), model.KindTracker
		}
	}
	return bareName(line), model.KindBullets
}

// bareName drops the colons and spaces a name can be left starting with
// when its kind was mistyped or lost, as in ": Gifts".
func bareName(s string) string {
	return strings.TrimLeft(strings.TrimSpace(s), ": ")
}
