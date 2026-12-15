package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
)

func TestTidyText(t *testing.T) {
	for _, c := range []struct {
		text string
		typ  model.EntryType
		at   string
		want string
	}{
		{"o Standup @09:30", model.TypeEvent, "09:30", "Standup"},
		{"o Standup @9:30", model.TypeEvent, "09:30", "Standup"},
		{"o Standup", model.TypeEvent, "", "Standup"},
		{". Order printer paper", model.TypeTask, "", "Order printer paper"},
		{"- Paint is in the shed", model.TypeNote, "", "Paint is in the shed"},
		// Another type's bullet is the entry's words, not its bullet.
		{"- Order printer paper", model.TypeTask, "", "- Order printer paper"},
		{"o Standup", model.TypeTask, "", "o Standup"},
		// A different time is kept, and so is a time on a timeless entry.
		{"Standup @10:00", model.TypeEvent, "09:30", "Standup @10:00"},
		{"Standup @09:30", model.TypeEvent, "", "Standup @09:30"},
		// One word is never emptied; tidy text is left as it is.
		{"o", model.TypeEvent, "", "o"},
		{"Standup  with  Rex", model.TypeEvent, "", "Standup  with  Rex"},
	} {
		if got := tidyText(c.text, c.typ, c.at); got != c.want {
			t.Errorf("tidyText(%q, %s, %q) = %q, want %q", c.text, c.typ, c.at, got, c.want)
		}
	}
}

func TestAddTakesOffItsOwnBullet(t *testing.T) {
	s := newStore(t)
	e := must(s.Add(AddSpec{Type: model.TypeEvent, Text: "o Standup @09:30", Time: "09:30"}))(t)
	if e.Text != "Standup" || e.Time != "09:30" {
		t.Fatalf("event: %+v", e)
	}
	n := must(s.Add(AddSpec{Type: model.TypeNote, Text: "- Paint is in the shed"}))(t)
	if n.Text != "Paint is in the shed" {
		t.Fatalf("note: %q", n.Text)
	}
}

// oldJournalWithBullets is oldJournal with lines typed as the old layout
// kept them: the bullet, and the event's time, still in the text.
func oldJournalWithBullets(t *testing.T) *Store {
	t.Helper()
	s := oldJournal(t)
	path := filepath.Join(s.Dir, "daily.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(raw), `"text":"Standup"`, `"text":"o Standup @09:30"`, 1)
	body = strings.Replace(body, `"text":"Paint is in the shed"`, `"text":"- Paint is in the shed"`, 1)
	if body == string(raw) {
		t.Fatal("the fixture did not change")
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpgradeTidiesAndIsIdempotent(t *testing.T) {
	s := oldJournalWithBullets(t)
	before := commits(t, s)
	rep := must(s.Upgrade())(t)
	if rep.Already || rep.Tidied != 2 {
		t.Fatalf("report: %+v", rep)
	}
	if got := commits(t, s); got != before+2 {
		t.Errorf("%d commits, want 2 (the layout, then the tidy)", got-before)
	}
	if e := must(s.Get("aaaa0003"))(t); e.Text != "Standup" || e.Time != "09:30" {
		t.Errorf("event: %+v", e)
	}
	if e := must(s.Get("aaaa0005"))(t); e.Text != "Paint is in the shed" {
		t.Errorf("note: %q", e.Text)
	}

	// Again, on the current layout: nothing to do, and no commit.
	before = commits(t, s)
	rep = must(s.Upgrade())(t)
	if !rep.Already || rep.Tidied != 0 {
		t.Fatalf("second run: %+v", rep)
	}
	if got := commits(t, s); got != before {
		t.Errorf("a second upgrade made %d commits", got-before)
	}
	if out := gitOut(t, s.Dir, "status", "--porcelain"); out != "" {
		t.Errorf("not clean:\n%s", out)
	}
}

// A journal upgraded before tidying existed still has the bullets: an
// upgrade run on it now takes them off.
func TestUpgradeRepairsAJournalAlreadyUpgraded(t *testing.T) {
	s := oldJournalWithBullets(t)
	if _, err := s.upgradeLayout(); err != nil {
		t.Fatal(err)
	}
	s = New(s.Dir)
	s.Now = func() time.Time { return testNow }
	if e := must(s.Get("aaaa0003"))(t); e.Text != "o Standup @09:30" {
		t.Fatalf("the layout upgrade alone changed the text: %q", e.Text)
	}
	rep := must(s.Upgrade())(t)
	if !rep.Already || rep.Tidied != 2 {
		t.Fatalf("report: %+v", rep)
	}
	if e := must(s.Get("aaaa0003"))(t); e.Text != "Standup" {
		t.Errorf("event: %q", e.Text)
	}
}
