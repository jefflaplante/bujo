package conduit

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/bujo/internal/store"
)

// compose types a line into a list's compose line, as Conduit does.
func (f *fixture) compose(t *testing.T, l map[string]any, input string) *plugin.Result {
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
	sq := findAction(root, "trk.walk-rex."+f.j.today())
	if sq == nil {
		t.Fatalf("no square for today in %v", root)
	}
	call := sq["plugin"].(map[string]any)
	if res := f.try(t, call["tool"].(string), call["args"].(map[string]any)); !res.OK {
		t.Fatalf("tick: %s", res.Error)
	}
	_, root = f.scene(t, "trackers")
	if sq := findAction(root, "trk.walk-rex."+f.j.today()); sq["on"] != true {
		t.Errorf("today is not filled: %v", sq)
	}
	// The tracker's row in the index opens its sheet: the same squares and
	// its marks by month.
	title, sheet := f.collectionSheet(t, "walk-rex")
	if title != "Walk Rex" {
		t.Errorf("sheet title %q", title)
	}
	sq = findAction(sheet, "trk.walk-rex."+f.j.today())
	if sq == nil || sq["on"] != true {
		t.Fatalf("the sheet's square for today: %v", sq)
	}
	months := rows(findList(sheet, "bujo-trk-walk-rex"))
	if len(months) != 1 || months[0]["title"] != "December 2026" || months[0]["subtitle"] != "15" || months[0]["badge"] != "1" {
		t.Errorf("months %v", months)
	}
	call = sq["plugin"].(map[string]any)
	if res := f.try(t, call["tool"].(string), call["args"].(map[string]any)); !res.OK || !containsStr(res.Changed, "collection") {
		t.Fatalf("clear from the sheet: %+v", res)
	}
	_, sheet = f.collectionSheet(t, "walk-rex")
	if got := rows(findList(sheet, "bujo-trk-walk-rex")); len(got) != 0 {
		t.Errorf("months after clearing %v", got)
	}
}

// TestCollectionsTileShowsNoContents is the privacy rule: the home tile is
// the index, and nothing a collection holds is drawn on it, whatever the
// gateway can show.
func TestCollectionsTileShowsNoContents(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Packing list", "description": "For the January trip"})
	f.call(t, "log", map[string]any{"text": ". Pack the zebra charger", "collection": "Packing list"})
	f.call(t, "collection_create", map[string]any{"name": "Gifts", "kind": "records"})
	f.call(t, "collection_add", map[string]any{"name": "Gifts", "line": "who: Rex; what: A quokka ball"})
	f.call(t, "collection_create", map[string]any{"name": "Stretch", "kind": "tracker"})
	f.call(t, "track", map[string]any{"tracker": "Stretch"})
	for _, supports := range [][]string{nil, {protocol.CapSheet}} {
		title, root := f.sceneOf(t, protocol.ViewRequest{View: "collections", Supports: supports})
		if title != "Collections · 5" || root["type"] != "list" || root["id"] != "bujo-collections" {
			t.Fatalf("the tile is not the index alone: %q %v", title, root["type"])
		}
		raw, _ := json.Marshal(root)
		for _, secret := range []string{"zebra", "quokka", "Rex", f.j.today()} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("supports %v: the tile shows %q from inside a collection", supports, secret)
			}
		}
		for slug, want := range map[string][3]string{
			"packing-list": {"bullets", "1", "For the January trip"},
			"gifts":        {"records", "1", ""},
			"stretch":      {"tracker", "1", ""},
		} {
			r := row(t, root, slug)
			sub, _ := r["subtitle"].(string)
			if r["meta"] != want[0] || r["badge"] != want[1] || sub != want[2] || r["icon"] != "folder" {
				t.Errorf("%s row %v", slug, r)
			}
			if _, has := r["sheet"]; has != (supports != nil) {
				t.Errorf("supports %v: %s row sheet %v", supports, slug, r["sheet"])
			}
		}
		if _, ok := root["compose"].(map[string]any); !ok {
			t.Error("no line to add a collection")
		}
	}
}

func TestBulletsSheet(t *testing.T) {
	f := newFixture(t)
	_, root := f.scene(t, "collections")
	if res := f.compose(t, findList(root, "bujo-collections"), "Packing list"); !res.OK {
		t.Fatalf("new collection: %s", res.Error)
	}
	title, sheet := f.collectionSheet(t, "packing-list")
	page := findList(sheet, "bujo-col-packing-list")
	if title != "Packing list" || page == nil || len(rows(page)) != 0 {
		t.Fatalf("empty sheet %q %v", title, sheet)
	}
	for _, line := range []string{". Pack the charger", "- Passport is in the desk", "o Flight at noon"} {
		if res := f.compose(t, page, line); !res.OK || !containsStr(res.Changed, "collection") || !containsStr(res.Changed, "collections") {
			t.Fatalf("add %q: %+v", line, res)
		}
	}
	_, sheet = f.collectionSheet(t, "packing-list")
	page = findList(sheet, "bujo-col-packing-list")
	got := rows(page)
	if len(got) != 3 || got[0]["title"] != "Pack the charger" || got[0]["icon"] != "bujo-task" || got[1]["icon"] != "bujo-note" || got[2]["icon"] != "bujo-event" {
		t.Fatalf("rows %v", got)
	}
	// The row's menu edits it, with the whole text in the line to change.
	charger := got[0]
	if charger["input_text"] != "Pack the charger" || !containsStr(strList(page["menu"]), "edit") {
		t.Fatalf("no edit on the row: %v menu %v", charger, page["menu"])
	}
	id := charger["id"].(string)
	if res := f.swipe(t, page, id, "edit", 0, "Pack both chargers"); !res.OK || !containsStr(res.Changed, "collection") {
		t.Fatalf("edit: %+v", res)
	}
	// Remove is the journal's strike: the row stays, struck through, and
	// can be reopened.
	if res := f.swipe(t, page, id, "strike", 0, ""); !res.OK {
		t.Fatalf("strike: %s", res.Error)
	}
	_, sheet = f.collectionSheet(t, "packing-list")
	page = findList(sheet, "bujo-col-packing-list")
	r := row(t, page, id)
	if r["title"] != "Pack both chargers" || r["struck"] != true || !containsStr(strList(r["leading"]), "reopen") {
		t.Errorf("struck row %v", r)
	}
	if res := f.swipe(t, page, id, "reopen", 0, ""); !res.OK {
		t.Fatalf("reopen: %s", res.Error)
	}
}

func TestRecordsSheet(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Gifts", "kind": "records", "description": "Who got what"})
	_, sheet := f.collectionSheet(t, "gifts")
	recs := findList(sheet, "bujo-rec-gifts")
	if !strings.Contains(scenesText(sheet), "Who got what") || len(rows(recs)) != 0 {
		t.Fatalf("empty records sheet %v", sheet)
	}
	if res := f.compose(t, recs, "who: Rex; what: A ball; name: Birthday"); !res.OK || !containsStr(res.Changed, "collection") {
		t.Fatalf("add record: %+v", res)
	}
	if res := f.compose(t, recs, "who: Acme; a ball"); res.OK || !strings.Contains(res.Error, "has no colon") {
		t.Errorf("bad record: %+v", res)
	}
	if res := f.compose(t, recs, "A plain line"); !res.OK {
		t.Fatalf("plain record: %s", res.Error)
	}
	_, sheet = f.collectionSheet(t, "gifts")
	recs = findList(sheet, "bujo-rec-gifts")
	got := rows(recs)
	if len(got) != 2 || got[0]["title"] != "A plain line" || got[1]["title"] != "Birthday" ||
		got[1]["subtitle"] != "what: A ball · who: Rex" || got[1]["input_text"] != "name: Birthday; what: A ball; who: Rex" {
		t.Fatalf("rows %v", got)
	}
	// A record the row shows whole has no details to open; one the row
	// cuts short has its fields there in full.
	if d, ok := got[1]["detail"]; ok {
		t.Errorf("a short record carries details: %v", d)
	}
	long := strings.Repeat("Acme ", 60)
	if res := f.compose(t, recs, "name: Long; note: "+long); !res.OK {
		t.Fatalf("long record: %s", res.Error)
	}
	_, sheet = f.collectionSheet(t, "gifts")
	recs = findList(sheet, "bujo-rec-gifts")
	cut := rows(recs)[0]
	if d, _ := cut["detail"].(string); cut["title"] != "Long" || !strings.HasSuffix(cut["subtitle"].(string), "…") ||
		!strings.Contains(d, "- **note**: "+strings.TrimSpace(long)) || strings.Contains(d, "_id") {
		t.Errorf("long record %v", cut)
	}
	if res := f.swipe(t, recs, cut["id"].(string), "remove", 0, ""); !res.OK {
		t.Fatalf("remove the long record: %s", res.Error)
	}
	_, sheet = f.collectionSheet(t, "gifts")
	recs = findList(sheet, "bujo-rec-gifts")
	id := got[1]["id"].(string)
	if strList(got[1]["leading"])[0] != "edit" || strList(got[1]["trailing"])[0] != "remove" {
		t.Fatalf("row offers %v %v", got[1]["leading"], got[1]["trailing"])
	}
	// Edit: the typed line replaces the record; a bad line is refused with
	// its reason and changes nothing.
	if res := f.swipe(t, recs, id, "edit", 0, "name: Birthday; what: A rope"); !res.OK || !containsStr(res.Changed, "collections") {
		t.Fatalf("edit: %+v", res)
	}
	if res := f.swipe(t, recs, id, "edit", 0, "name Birthday; what: x"); res.OK || !strings.Contains(res.Error, "has no colon") {
		t.Errorf("bad edit: %+v", res)
	}
	_, sheet = f.collectionSheet(t, "gifts")
	recs = findList(sheet, "bujo-rec-gifts")
	if r := row(t, recs, id); r["subtitle"] != "what: A rope" {
		t.Errorf("edited row %v", r)
	}
	// Remove takes the record out; the action asks first.
	for _, raw := range recs["actions"].([]any) {
		if a := raw.(map[string]any); a["id"] == "remove" && (a["confirm"] == nil || a["effect"] != "remove") {
			t.Errorf("remove does not confirm: %v", a)
		}
	}
	if res := f.swipe(t, recs, id, "remove", 0, ""); !res.OK {
		t.Fatalf("remove: %s", res.Error)
	}
	if res := f.swipe(t, recs, id, "remove", 0, ""); res.OK || !strings.Contains(res.Error, "no record found") {
		t.Errorf("removing it twice: %+v", res)
	}
	_, sheet = f.collectionSheet(t, "gifts")
	if got := rows(findList(sheet, "bujo-rec-gifts")); len(got) != 1 {
		t.Errorf("rows after remove %v", got)
	}
	_, root := f.scene(t, "collections")
	if r := row(t, root, "gifts"); r["badge"] != "1" {
		t.Errorf("index count %v", r["badge"])
	}
}

// TestRecordsSheetReachesEveryRecord pages a long collection: every record
// is on exactly one page, and a row opens the next.
func TestRecordsSheetReachesEveryRecord(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Notes", "kind": "records"})
	const n = 2*sheetPage + 30
	for i := 0; i < n; i++ {
		if _, err := f.j.Store.AddRecord("Notes", map[string]any{"text": fmt.Sprintf("Note %03d %s", i, strings.Repeat("*long* ", 60))}); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	_, sheet := f.collectionSheet(t, "notes")
	for page := 1; ; page++ {
		got := rows(findList(sheet, "bujo-rec-notes"))
		for _, r := range got {
			if seen[r["id"].(string)] {
				t.Fatalf("record %v is on two pages", r["id"])
			}
			seen[r["id"].(string)] = true
		}
		raw, _ := json.Marshal(sheet)
		if len(raw) > 200<<10 {
			t.Fatalf("page %d is %d bytes: more than Conduit takes in one scene", page, len(raw))
		}
		var next map[string]any
		for _, r := range rows(findList(sheet, "bujo-col-pages")) {
			if r["title"] == "Older" {
				next = r
			}
		}
		if next == nil {
			break
		}
		_, sheet = f.sheet(t, next)
	}
	if len(seen) != n {
		t.Errorf("%d of %d records reachable", len(seen), n)
	}
}

// TestRecordsWithoutIDs is a collection from before records had ids: its
// rows are read only until the upgrade button gives them ids.
func TestRecordsWithoutIDs(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Gifts given", "kind": "records"})
	f.call(t, "collection_add", map[string]any{"name": "Gifts given", "line": "who: Rex; what: A ball"})
	f.stripRecordIDs(t, "gifts-given")
	_, sheet := f.collectionSheet(t, "gifts-given")
	got := rows(findList(sheet, "bujo-rec-gifts-given"))
	if len(got) != 1 || len(strList(got[0]["leading"]))+len(strList(got[0]["trailing"])) != 0 {
		t.Fatalf("a record without an id offers %v", got)
	}
	b := findAction(sheet, "record-ids")
	if b == nil {
		t.Fatal("no button to give the records ids")
	}
	call := b["plugin"].(map[string]any)
	res := f.try(t, call["tool"].(string), call["args"].(map[string]any))
	if !res.OK || !containsStr(res.Changed, "collection") || !strings.Contains(res.Content, "Gave ids to 1 record") {
		t.Fatalf("upgrade: %+v", res)
	}
	if res := f.call(t, "upgrade", map[string]any{}); strings.Contains(res.Content, "Gave ids") {
		t.Errorf("a second upgrade gave ids again: %s", res.Content)
	}
	_, sheet = f.collectionSheet(t, "gifts-given")
	got = rows(findList(sheet, "bujo-rec-gifts-given"))
	if strList(got[0]["trailing"])[0] != "remove" || findAction(sheet, "record-ids") != nil {
		t.Errorf("after the upgrade: %v", got)
	}
}

// TestManageACollection renames, describes and deletes from the sheet.
func TestManageACollection(t *testing.T) {
	f := newFixture(t)
	f.call(t, "collection_create", map[string]any{"name": "Packing list"})
	f.call(t, "log", map[string]any{"text": ". Pack the charger", "collection": "Packing list"})
	_, sheet := f.collectionSheet(t, "packing-list")
	m := findList(sheet, "bujo-col-manage")
	if r := row(t, m, "rename"); r["tap"] != "rename" || r["input_text"] != "Packing list" {
		t.Fatalf("rename row %v", r)
	}
	if res := f.swipe(t, m, "rename", "rename", 0, "Trip kit"); !res.OK || !containsStr(res.Changed, "collections") || !containsStr(res.Changed, "collection") {
		t.Fatalf("rename: %+v", res)
	}
	if res := f.swipe(t, m, "rename", "rename", 0, "Birthdays"); res.OK || !strings.Contains(res.Error, "already exists") {
		t.Errorf("rename onto another collection: %+v", res)
	}
	if res := f.swipe(t, m, "describe", "describe", 0, "What to take"); !res.OK {
		t.Fatalf("describe: %s", res.Error)
	}
	// The sheet is still the same one: its row named the collection by slug.
	title, sheet := f.collectionSheet(t, "packing-list")
	if title != "Trip kit" || !strings.Contains(scenesText(sheet), "What to take") ||
		len(rows(findList(sheet, "bujo-col-packing-list"))) != 1 {
		t.Fatalf("after rename: %q %v", title, sheet)
	}
	if res := f.call(t, "log", map[string]any{"text": ". Pack socks", "collection": "Trip kit"}); !res.OK {
		t.Fatal(res.Error)
	}
	m = findList(sheet, "bujo-col-manage")
	for _, raw := range m["actions"].([]any) {
		if a := raw.(map[string]any); a["id"] == "delete" && !strings.Contains(a["confirm"].(string), "git history") {
			t.Errorf("delete does not say how it comes back: %v", a["confirm"])
		}
	}
	if res := f.swipe(t, m, "delete", "delete", 0, ""); !res.OK || !containsStr(res.Changed, "stale") {
		t.Fatalf("delete: %+v", res)
	}
	_, root := f.scene(t, "collections")
	for _, r := range rows(root) {
		if r["id"] == "packing-list" {
			t.Error("the deleted collection is still in the index")
		}
	}
	// An open sheet of it says so rather than failing.
	title, sheet = f.sceneOf(t, protocol.ViewRequest{View: "collection", Args: map[string]any{"name": "packing-list"}})
	if title != "Collection" || !strings.Contains(scenesText(sheet), "git history") {
		t.Errorf("sheet of a deleted collection: %q %v", title, sheet)
	}
	// And the journal's history brings it back.
	if out, err := exec.Command("git", "-C", f.j.Store.Dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "revert", "--no-edit", "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("git revert: %v %s", err, out)
	}
	f.j.Store = store.New(f.j.Store.Dir)
	f.j.Store.Now = func() time.Time { return f.now }
	if _, sheet = f.collectionSheet(t, "packing-list"); len(rows(findList(sheet, "bujo-col-packing-list"))) != 2 {
		t.Errorf("after the revert: %v", sheet)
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
