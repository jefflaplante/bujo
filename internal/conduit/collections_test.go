package conduit

import (
	"strings"
	"testing"
)

// compose types a line into a list's compose line, as Conduit does.
func (f *fixture) compose(t *testing.T, l map[string]any, input string) *CallResult {
	t.Helper()
	c, ok := l["compose"].(map[string]any)
	if !ok {
		t.Fatalf("list %v has no compose line", l["id"])
	}
	call := c["plugin"].(map[string]any)
	args := map[string]any{}
	for k, v := range call["args"].(map[string]any) {
		if s, ok := v.(string); ok {
			v = strings.ReplaceAll(s, "{{input.text}}", input)
		}
		args[k] = v
	}
	return f.try(t, call["tool"].(string), args)
}

func TestNewTrackerFromTheTile(t *testing.T) {
	f := newFixture(t)
	title, root := f.scene(t, "trackers")
	if title != "Trackers" || strings.Contains(scenesText(root), "bujo collection create") {
		t.Errorf("the empty tile still prints a command: %s %v", title, root)
	}
	if res := f.compose(t, findList(root, "bujo-trackers-new"), "Walk Rex"); !res.OK {
		t.Fatalf("new tracker: %s", res.Error)
	}
	_, root = f.scene(t, "trackers")
	sq := findAction(root, "trk.walk-rex."+f.p.today())
	if sq == nil {
		t.Fatalf("no square for today in %v", root)
	}
	call := sq["plugin"].(map[string]any)
	if res := f.try(t, call["tool"].(string), call["args"].(map[string]any)); !res.OK {
		t.Fatalf("tick: %s", res.Error)
	}
	_, root = f.scene(t, "trackers")
	if sq := findAction(root, "trk.walk-rex."+f.p.today()); sq["on"] != true {
		t.Errorf("today is not filled: %v", sq)
	}
	// The tracker's row in the collections index opens to its marks.
	_, root = f.scene(t, "collections")
	if d := row(t, findList(root, "bujo-collections"), "walk-rex")["detail"].(string); !strings.Contains(d, "Marked on 1 of the last 60 days, 1 day in all.") {
		t.Errorf("tracker detail %q", d)
	}
}

func TestCollectionsFromTheTile(t *testing.T) {
	f := newFixture(t)
	_, root := f.scene(t, "collections")
	index := findList(root, "bujo-collections")
	for _, line := range []string{"Packing list", "records: Gifts", "tracker: Stretch"} {
		if res := f.compose(t, index, line); !res.OK {
			t.Fatalf("new collection %q: %s", line, res.Error)
		}
	}
	_, root = f.scene(t, "collections")
	index = findList(root, "bujo-collections")
	for id, kind := range map[string]string{"packing-list": "bullets", "gifts": "records", "stretch": "tracker"} {
		if got := row(t, index, id)["meta"]; got != kind {
			t.Errorf("%s is %v, want %s", id, got, kind)
		}
	}

	// The first line of an empty bullets collection.
	if res := f.compose(t, findList(root, "bujo-col-packing-list"), ". Pack the charger"); !res.OK {
		t.Fatalf("add to empty page: %s", res.Error)
	}
	// A record, then a line it refuses with a reason.
	recs := findList(root, "bujo-rec-gifts")
	if res := f.compose(t, recs, "who: Rex; what: A ball"); !res.OK {
		t.Fatalf("add record: %s", res.Error)
	}
	if res := f.compose(t, recs, "who: Rex; a ball"); res.OK || !strings.Contains(res.Error, "has no colon") {
		t.Errorf("bad record: %+v", res)
	}

	_, root = f.scene(t, "collections")
	if got := rows(findList(root, "bujo-col-packing-list")); len(got) != 1 || got[0]["title"] != "Pack the charger" {
		t.Errorf("packing list rows %v", got)
	}
	if got := rows(findList(root, "bujo-rec-gifts")); len(got) != 1 || got[0]["title"] != "what: A ball; who: Rex" {
		t.Errorf("gift rows %v", got)
	}
	index = findList(root, "bujo-collections")
	if d := row(t, index, "gifts")["detail"].(string); !strings.Contains(d, "**what**: A ball · **who**: Rex") {
		t.Errorf("records detail %q", d)
	}
	if d := row(t, index, "packing-list")["detail"].(string); !strings.Contains(d, "Pack the charger") {
		t.Errorf("bullets detail %q", d)
	}
}

func TestRecordsDetailIsBounded(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Notes", "kind": "records"})
	for i := 0; i < detailRecords+5; i++ {
		f.call(t, "collection_add", map[string]any{"name": "Notes", "entry": map[string]any{"text": strings.Repeat("*long* ", 100)}})
	}
	_, root := f.scene(t, "collections")
	d := row(t, findList(root, "bujo-collections"), "notes")["detail"].(string)
	if !strings.Contains(d, "5 older records not shown") || strings.Count(d, "\n- ") > detailRecords || strings.Contains(d, " *long*") {
		t.Errorf("detail not bounded or not escaped: %d bytes", len(d))
	}
	if len(rows(findList(root, "bujo-rec-notes"))) != colRecordRows {
		t.Error("the tile shows more than the newest records")
	}
}

// findAction finds an action node by its action id.
func findAction(n map[string]any, id string) map[string]any {
	if n["type"] == "action" && n["action_id"] == id {
		return n
	}
	kids, _ := n["children"].([]any)
	for _, k := range kids {
		if m, ok := k.(map[string]any); ok {
			if got := findAction(m, id); got != nil {
				return got
			}
		}
	}
	return nil
}

// scenesText is every text value in a scene.
func scenesText(n map[string]any) string {
	var b strings.Builder
	if v, ok := n["value"].(string); ok {
		b.WriteString(v + "\n")
	}
	kids, _ := n["children"].([]any)
	for _, k := range kids {
		if m, ok := k.(map[string]any); ok {
			b.WriteString(scenesText(m))
		}
	}
	return b.String()
}
