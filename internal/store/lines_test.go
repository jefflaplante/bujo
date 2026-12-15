package store

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jefflaplante/bujo/internal/model"
)

func TestParseRecordLine(t *testing.T) {
	for _, c := range []struct {
		line string
		want map[string]any
	}{
		{"Dune", map[string]any{"text": "Dune"}},
		{"name: Rex; date: January 1", map[string]any{"name": "Rex", "date": "January 1"}},
		{" name : Rex ; ", map[string]any{"name": "Rex"}},
		{"url: https://example.com/a", map[string]any{"url": "https://example.com/a"}},
		{"due date: 2027-01-01", map[string]any{"due date": "2027-01-01"}},
	} {
		got, err := ParseRecordLine(c.line)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseRecordLine(%q) = %v, %v; want %v", c.line, got, err, c.want)
		}
	}
	for _, c := range []struct{ line, says string }{
		{"", "type a record"},
		{"name: Rex; Acme", "has no colon"},
		{": Rex", "no name before its colon"},
		{"name:", `"name" has no value`},
		{"name: Rex; name: Acme", "given twice"},
		{"na*me: Rex", "letters, digits"},
		{"note: " + strings.Repeat("x", RecordValueMax+1), "longer than"},
	} {
		_, err := ParseRecordLine(c.line)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("ParseRecordLine(%q) = %v, want an error saying %q", c.line, err, c.says)
		}
	}
}

func TestParseCollectionLine(t *testing.T) {
	for _, c := range []struct{ line, name, kind string }{
		{"Reading list", "Reading list", model.KindBullets},
		{"records: Gifts", "Gifts", model.KindRecords},
		{"Tracker: Walk Rex", "Walk Rex", model.KindTracker},
		{"habit:Stretch", "Stretch", model.KindTracker},
		{"Project: alpha", "Project: alpha", model.KindBullets},
		{": Gifts", "Gifts", model.KindBullets},
		{"records:: Gifts", "Gifts", model.KindRecords},
	} {
		name, kind := ParseCollectionLine(c.line)
		if name != c.name || kind != c.kind {
			t.Errorf("ParseCollectionLine(%q) = %q, %q; want %q, %q", c.line, name, kind, c.name, c.kind)
		}
	}
}

// habits is an invented records collection of habits.
func habits(t *testing.T, s *Store, recs ...map[string]any) {
	t.Helper()
	if _, err := s.CreateCollection("Habit log", model.KindRecords, ""); err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if _, err := s.AddRecord("Habit log", r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConvertToTrackers(t *testing.T) {
	s := newStore(t)
	habits(t, s,
		map[string]any{"habit": "Walk Rex", "days": []any{"2026-12-01", "2026-12-02"}},
		map[string]any{"habit": "Read", "days": "2026-12-03, 2026-12-05"},
		map[string]any{"habit": "walk rex", "days": []any{"2026-12-02", "2026-12-04"}, "note": "kept"},
	)
	before := commits(t, s)

	dry, err := s.ConvertToTrackers("Habit log", ConvertOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.NameField != "habit" || dry.DatesField != "days" || len(dry.Trackers) != 2 || !dry.Changed {
		t.Fatalf("dry run plan = %+v", dry)
	}
	if got := dry.Trackers[0]; got.Name != "Walk Rex" || got.Records != 2 ||
		!reflect.DeepEqual(got.NewDays, []string{"2026-12-01", "2026-12-02", "2026-12-04"}) {
		t.Errorf("Walk Rex = %+v", got)
	}
	if commits(t, s) != before {
		t.Fatal("a dry run committed")
	}
	if _, err := s.Collection("Read"); err == nil {
		t.Fatal("a dry run created a tracker")
	}

	if _, err := s.ConvertToTrackers("Habit log", ConvertOptions{}); err != nil {
		t.Fatal(err)
	}
	if commits(t, s) != before+1 {
		t.Fatalf("commits = %d, want one more than %d", commits(t, s), before)
	}
	read, err := s.Collection("Read")
	if err != nil || read.Kind != model.KindTracker {
		t.Fatalf("Read = %+v, %v", read, err)
	}
	if days := must(s.TrackerDays(read.Slug))(t); !days["2026-12-03"] || !days["2026-12-05"] || len(days) != 2 {
		t.Errorf("Read days = %v", days)
	}
	orig := must(s.Collection("Habit log"))(t)
	if page := must(s.CollectionPage(orig))(t); len(page.Records) != 3 {
		t.Errorf("the records collection changed: %d records", len(page.Records))
	}

	again, err := s.ConvertToTrackers("Habit log", ConvertOptions{})
	if err != nil || again.Changed {
		t.Fatalf("second run = %+v, %v; want no change", again, err)
	}
	if commits(t, s) != before+1 {
		t.Fatal("the second run committed")
	}
}

func TestConvertMarksFromADayMap(t *testing.T) {
	s := newStore(t)
	habits(t, s, map[string]any{"name": "Stretch", "log": map[string]any{"2026-12-01": true, "2026-12-02": "x", "2026-12-03": false}})
	plan, err := s.ConvertToTrackers("Habit log", ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Trackers[0].NewDays; !reflect.DeepEqual(got, []string{"2026-12-01", "2026-12-02"}) {
		t.Errorf("days = %v", got)
	}
}

func TestConvertRefusesWhatItCannotRead(t *testing.T) {
	s := newStore(t)
	habits(t, s, map[string]any{"what": "Walk Rex", "count": 3.0})
	_, err := s.ConvertToTrackers("Habit log", ConvertOptions{})
	if err == nil || !strings.Contains(err.Error(), "count, what") || !strings.Contains(err.Error(), "--name-field") {
		t.Fatalf("err = %v, want the fields listed and --name-field named", err)
	}
	plan, err := s.ConvertToTrackers("Habit log", ConvertOptions{NameField: "what", DryRun: true})
	if err != nil || plan.Trackers[0].Name != "Walk Rex" || plan.DatesField != "" {
		t.Fatalf("with --name-field: %+v, %v", plan, err)
	}
	if _, err := s.ConvertToTrackers("Habit log", ConvertOptions{NameField: "what", DatesField: "when"}); err == nil ||
		!strings.Contains(err.Error(), `no record has the field "when"`) {
		t.Fatalf("unknown dates field: %v", err)
	}
	if _, err := s.CreateCollection("Errands", model.KindBullets, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConvertToTrackers("Errands", ConvertOptions{}); err == nil {
		t.Fatal("a bullets collection was converted")
	}
}
