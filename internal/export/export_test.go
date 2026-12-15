package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("export did not write %s: %v", filepath.Base(path), err)
	}
	return string(data)
}

// The export keeps working on the month-sharded journal: every page of a
// small made-up journal comes out as Markdown.
func TestExportAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := store.Init(dir); err != nil {
		t.Fatal(err)
	}
	s := store.New(dir)
	s.Now = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	cfg, _ := s.LoadConfig()
	cfg.Timezone = "UTC"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	add := func(a store.AddSpec) *model.Entry {
		t.Helper()
		e, err := s.Add(a)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	done := add(store.AddSpec{Text: "Call Acme about the invoice"})
	if _, err := s.Complete(done.ID); err != nil {
		t.Fatal(err)
	}
	moved := add(store.AddSpec{Text: "Order printer paper", Signifiers: []string{model.SigPriority}})
	if _, _, err := s.Migrate(moved.ID, store.MigrateSpec{ToDate: "2026-12-16"}); err != nil {
		t.Fatal(err)
	}
	add(store.AddSpec{Type: model.TypeEvent, Text: "Standup", Time: "09:30"})
	add(store.AddSpec{Text: "Renew car registration", Date: "2026-11-20"})
	add(store.AddSpec{Text: "Trip to the coast", Scope: model.ScopeFuture, Month: "2027-01"})
	if _, err := s.SetMonth("2026-12", "Ship the journal", "", "", []string{"Read two books"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCollection("Home projects", model.KindBullets, ""); err != nil {
		t.Fatal(err)
	}
	add(store.AddSpec{Text: "Seal the deck", Collection: "Home projects"})
	if _, err := s.AddRecord("Birthdays", map[string]any{"name": "Rex", "date": "January 1"}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "vault")
	if err := New(s, out).ExportAll(); err != nil {
		t.Fatalf("ExportAll: %v", err)
	}
	var files []string
	_ = filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(out, path)
			files = append(files, rel)
		}
		return nil
	})
	all := strings.Join(files, "\n")
	for _, want := range []string{"2026-12-15", "2026-12-16", "2026-11-20", "Future Log.md", "Collections/Home projects.md", "Collections/Birthdays.md"} {
		if !strings.Contains(all, want) {
			t.Errorf("no exported file for %q in:\n%s", want, all)
		}
	}
	var day string
	for _, f := range files {
		if strings.Contains(f, "2026-12-15") {
			day = read(t, filepath.Join(out, f))
		}
	}
	for _, want := range []string{"Call Acme about the invoice", "Order printer paper", "Standup"} {
		if !strings.Contains(day, want) {
			t.Errorf("the day's page lacks %q:\n%s", want, day)
		}
	}
	if got := read(t, filepath.Join(out, "Future Log.md")); !strings.Contains(got, "Trip to the coast") {
		t.Errorf("future log:\n%s", got)
	}
	if got := read(t, filepath.Join(out, "Collections", "Home projects.md")); !strings.Contains(got, "Seal the deck") {
		t.Errorf("collection page:\n%s", got)
	}
	if got := read(t, filepath.Join(out, "Collections", "Birthdays.md")); !strings.Contains(got, "Rex") {
		t.Errorf("records page:\n%s", got)
	}
}
