package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fixedTime returns a deterministic UTC time for use in tests.
func fixedTime() time.Time {
	return time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
}

// fixedTimePtr returns a pointer to fixedTime().
func fixedTimePtr() *time.Time {
	t := fixedTime()
	return &t
}

// roundTrip marshals v to JSON, unmarshals into a new value of the same type,
// and returns it. Panics on error (test helper).
func roundTrip[T any](t *testing.T, v T) T {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

// --- Round-trip tests ---

func TestDailyLogRoundTrip(t *testing.T) {
	ts := fixedTime()
	done := fixedTimePtr()

	orig := DailyLog{
		Entries: []Entry{
			{
				ID:        "e1",
				Date:      "2026-03-01",
				Type:      TypeTask,
				Text:      "Write model tests",
				Status:    StatusCompleted,
				Priority:  true,
				Created:   ts,
				Completed: done,
				Migrations: []Migration{
					{From: "2026-02-28", To: "2026-03-01", At: ts},
				},
				Tags: []string{"dev", "bujo"},
			},
			{
				ID:         "e2",
				Date:       "2026-03-01",
				Type:       TypeEvent,
				Text:       "Stand-up",
				Time:       "09:00",
				Status:     StatusLogged,
				Priority:   false,
				Created:    ts,
				Migrations: []Migration{},
				Tags:       []string{},
			},
		},
	}

	got := roundTrip(t, orig)
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("DailyLog round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

func TestMonthlyFileRoundTrip(t *testing.T) {
	ts := fixedTime()
	orig := MonthlyFile{
		Months: []MonthlyLog{
			{
				Month:      "2026-03",
				Theme:      "Focus",
				Goals:      []string{"ship model", "write tests"},
				Focus:      "ship it",
				Reflection: "good month",
				Created:    ts,
				Updated:    ts,
			},
		},
	}
	got := roundTrip(t, orig)
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("MonthlyFile round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

func TestFutureLogRoundTrip(t *testing.T) {
	ts := fixedTime()
	orig := FutureLog{
		Items: []FutureEntry{
			{
				ID:                "f1",
				Text:              "Plan conference materials",
				TargetMonth:       "2026-06",
				TargetDate:        "2026-06-15",
				Priority:          true,
				Status:            StatusOpen,
				Created:           ts,
				MigratedFromDaily: "2026-03-01",
				Category:          "travel",
				Tags:              []string{"paris", "trip"},
			},
		},
	}
	got := roundTrip(t, orig)
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("FutureLog round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

func TestCollectionsIndexRoundTrip(t *testing.T) {
	ts := fixedTime()
	orig := CollectionsIndex{
		Collections: []CollectionMeta{
			{
				Name:        "Birthdays",
				Description: "Family birthdays",
				File:        "collections/birthdays.json",
				Created:     ts,
			},
		},
	}
	got := roundTrip(t, orig)
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("CollectionsIndex round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

func TestCollectionRoundTrip(t *testing.T) {
	orig := Collection{
		Name: "Birthdays",
		Entries: []map[string]interface{}{
			{"name": "Alice", "date": "06-15"},
			{"name": "Bob", "date": "03-22"},
		},
	}
	got := roundTrip(t, orig)
	// reflect.DeepEqual handles map[string]interface{} correctly after JSON round-trip
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("Collection round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	orig := Config{
		ObsidianExportPath:     "/tmp/test-obsidian/BuJo",
		AutoExportOnCommit:     true,
		StaleThresholdDays:     7,
		NagThresholdMigrations: 3,
		DailyLogTime:           "08:00",
		Timezone:               "America/Los_Angeles",
	}
	got := roundTrip(t, orig)
	if !reflect.DeepEqual(orig, got) {
		t.Errorf("Config round-trip mismatch:\n  orig: %+v\n   got: %+v", orig, got)
	}
}

// --- JSON key verification ---

func TestEntryJSONKeys(t *testing.T) {
	ts := fixedTime()
	done := fixedTimePtr()

	e := Entry{
		ID:        "e1",
		Date:      "2026-03-01",
		Type:      TypeTask,
		Text:      "check keys",
		Status:    StatusCompleted,
		Priority:  true,
		Created:   ts,
		Completed: done,
		Migrations: []Migration{
			{From: "2026-02-28", To: "2026-03-01", At: ts},
		},
		Tags: []string{"test"},
	}

	data, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(data)

	required := []string{
		`"id"`, `"date"`, `"type"`, `"text"`, `"status"`,
		`"priority"`, `"created"`, `"completed"`, `"migrations"`, `"tags"`,
		`"migrated_from_daily"`,
	}
	// migrated_from_daily comes from FutureEntry; skip for Entry — test only Entry keys
	required = []string{
		`"id"`, `"date"`, `"type"`, `"text"`, `"status"`,
		`"priority"`, `"created"`, `"completed"`, `"migrations"`, `"tags"`,
	}

	for _, key := range required {
		if !strings.Contains(s, key) {
			t.Errorf("expected key %s in JSON, got: %s", key, s)
		}
	}

	// Verify snake_case for migration fields
	m := Migration{From: "a", To: "b", At: ts}
	md, _ := json.Marshal(m)
	ms := string(md)
	for _, key := range []string{`"from"`, `"to"`, `"at"`} {
		if !strings.Contains(ms, key) {
			t.Errorf("expected Migration key %s in JSON, got: %s", key, ms)
		}
	}

	// Verify FutureEntry has migrated_from_daily
	fe := FutureEntry{
		ID:                "f1",
		Text:              "x",
		Status:            StatusOpen,
		Created:           ts,
		MigratedFromDaily: "2026-03-01",
		Tags:              []string{},
	}
	fd, _ := json.Marshal(fe)
	fs := string(fd)
	if !strings.Contains(fs, `"migrated_from_daily"`) {
		t.Errorf("expected migrated_from_daily in FutureEntry JSON, got: %s", fs)
	}
}

// --- Nullable field tests ---

func TestNullableCompletedCancelled(t *testing.T) {
	// When nil — fields should be absent from JSON
	e := Entry{
		ID:         "e1",
		Date:       "2026-03-01",
		Type:       TypeTask,
		Text:       "nullable test",
		Status:     StatusOpen,
		Created:    fixedTime(),
		Migrations: []Migration{},
		Tags:       []string{},
	}
	data, _ := json.Marshal(e)
	s := string(data)
	if strings.Contains(s, `"completed"`) {
		t.Errorf("completed should be absent when nil, got: %s", s)
	}
	if strings.Contains(s, `"cancelled"`) {
		t.Errorf("cancelled should be absent when nil, got: %s", s)
	}

	// When set — fields should be present
	e.Completed = fixedTimePtr()
	e.Cancelled = fixedTimePtr()
	data, _ = json.Marshal(e)
	s = string(data)
	if !strings.Contains(s, `"completed"`) {
		t.Errorf("completed should be present when set, got: %s", s)
	}
	if !strings.Contains(s, `"cancelled"`) {
		t.Errorf("cancelled should be present when set, got: %s", s)
	}
}

// --- MigrationCount ---

func TestMigrationCount(t *testing.T) {
	e := Entry{Migrations: []Migration{}}
	if got := e.MigrationCount(); got != 0 {
		t.Errorf("MigrationCount() = %d, want 0", got)
	}

	e.Migrations = append(e.Migrations, Migration{From: "a", To: "b", At: fixedTime()})
	if got := e.MigrationCount(); got != 1 {
		t.Errorf("MigrationCount() = %d, want 1", got)
	}

	e.Migrations = append(e.Migrations, Migration{From: "b", To: "c", At: fixedTime()})
	e.Migrations = append(e.Migrations, Migration{From: "c", To: "d", At: fixedTime()})
	if got := e.MigrationCount(); got != 3 {
		t.Errorf("MigrationCount() = %d, want 3", got)
	}
}

// --- Empty slice serialization ---

func TestEmptySliceNotNull(t *testing.T) {
	dl := DailyLog{Entries: []Entry{}}
	data, _ := json.Marshal(dl)
	s := string(data)
	if s != `{"entries":[]}` {
		t.Errorf(`DailyLog with empty Entries: got %s, want {"entries":[]}`, s)
	}
}

func TestNewEntrySlicesNotNull(t *testing.T) {
	e := NewEntry("id1", "2026-03-01", TypeTask, "test task")
	data, _ := json.Marshal(e)
	s := string(data)

	if strings.Contains(s, `"migrations":null`) {
		t.Errorf("NewEntry Migrations serialized as null: %s", s)
	}
	if strings.Contains(s, `"tags":null`) {
		t.Errorf("NewEntry Tags serialized as null: %s", s)
	}
	if !strings.Contains(s, `"migrations":[]`) {
		t.Errorf("NewEntry Migrations should be [], got: %s", s)
	}
	if !strings.Contains(s, `"tags":[]`) {
		t.Errorf("NewEntry Tags should be [], got: %s", s)
	}
}

// --- Status value verification ---

func TestStatusValues(t *testing.T) {
	cases := []struct {
		status EntryStatus
		want   string
	}{
		{StatusOpen, "open"},
		{StatusCompleted, "completed"},
		{StatusCancelled, "cancelled"},
		{StatusMigratedToFuture, "migrated_to_future"},
		{StatusLogged, "logged"},
	}
	for _, c := range cases {
		if string(c.status) != c.want {
			t.Errorf("status %v = %q, want %q", c.status, c.status, c.want)
		}
	}
}
