package conduit

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jefflaplante/aegis-plugin-sdk/scene"
	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// The collections tile is the index only: one row per collection with its
// name, kind, description and size. Nothing a collection holds is drawn on
// the home screen. A row opens the collection as a sheet (the `collection`
// view), where its entries, records or marks are read and changed.

// Bounds on what a collection's sheet shows.
const (
	sheetPage      = 100 // rows of a collection on one page of its sheet
	sheetInputMax  = 500 // Conduit's bound on a line typed into a row's action
	sheetSubtitle  = 200 // characters of a record's other fields under its title
	sheetFieldLen  = 400 // characters of one field in a record's opened detail
	sheetMonths    = 24  // months of a tracker's marks listed
	indexRows      = 50  // collections the index draws: Conduit's most for a list
	sheetViewName  = "collection"
	editIcon       = "edit"
	noRecordIDNote = "These records were written before records had ids, so they cannot be edited or removed here yet."
)

// collections is the index of every collection, with a line to add one.
func (v *viewer) collections() (string, map[string]any, error) {
	idx, err := v.s.Collections()
	if err != nil {
		return "", nil, err
	}
	index := map[string]any{"type": "list", "id": "bujo-collections", "empty": "No collections yet", "max_rows": indexRows,
		"compose": composeLine("New collection: a name; records: or tracker: before it for those", "collection_create",
			map[string]any{"line": "{{input.text}}"})}
	rows := []any{}
	for _, c := range idx.Collections {
		n, unit, err := v.collectionSize(c)
		if err != nil {
			return "", nil, err
		}
		row := map[string]any{"id": c.Slug, "ref": c.Slug, "title": clip(c.Name, 120), "meta": c.Kind, "icon": "folder",
			"badge": strconv.Itoa(n), "leading": []string{}, "trailing": []string{}, "menu": []string{}}
		if c.Description != "" {
			row["subtitle"] = clip(c.Description, 200)
		}
		// What a client that opens no sheets shows for the row: what the
		// index already says, and nothing the collection holds.
		detail := "**" + mdEscape(c.Name) + "**\n\n- " + c.Kind + ", " + plural(n, unit, unit+"s") + "\n"
		if c.Description != "" {
			detail += "- " + mdEscape(c.Description) + "\n"
		}
		row["detail"] = detail + "\n_Its contents open in a sheet on a newer Aegis and Conduit, or ask for the collection by name._"
		row["sheet"] = scene.Sheet(sheetViewName, map[string]any{"name": c.Slug})
		rows = append(rows, row)
	}
	index["items"] = rows
	return fmt.Sprintf("Collections · %d", len(rows)), index, nil
}

// collectionSize is how much a collection holds and what one of it is called.
func (v *viewer) collectionSize(c model.CollectionMeta) (int, string, error) {
	switch c.Kind {
	case model.KindRecords:
		p, err := v.s.CollectionPage(&c)
		if err != nil {
			return 0, "", err
		}
		return len(p.Records), "record", nil
	case model.KindTracker:
		days, err := v.s.TrackerDays(c.Slug)
		if err != nil {
			return 0, "", err
		}
		return len(days), "day", nil
	}
	es, err := v.s.List(store.Filter{Scope: model.ScopeCollection, Collection: c.Slug})
	if err != nil {
		return 0, "", err
	}
	n := 0
	for _, e := range es {
		if e.Status == model.StatusOpen || e.Status == model.StatusLogged {
			n++
		}
	}
	return n, "open entry", nil
}

// ─── One collection's sheet ─────────────────────────────────────────────────

// argText is a sheet argument as text; a number reads as its digits.
func argText(args map[string]any, key string) string {
	switch x := args[key].(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.Itoa(int(x))
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

// collection draws the collection the sheet's `name` argument names: a
// page of bullets, records one to a row, or a tracker's marks.
func (v *viewer) collection() (string, map[string]any, error) {
	name := argText(v.args, "name")
	if name == "" {
		return "Collection", scene.Text("Open a collection from its row on the Collections tile.", "caption"), nil
	}
	meta, err := v.s.Collection(name)
	if err != nil {
		// Deleted while its sheet was open, or a row from before a delete.
		return "Collection", scene.Text("This collection is no longer in the journal. If it was deleted, the journal's git history still has it.", "caption"), nil
	}
	c := *meta
	page, _ := strconv.Atoi(argText(v.args, "page"))
	if page < 1 {
		page = 1
	}
	var kids []scene.Node
	if c.Description != "" {
		kids = append(kids, scene.Text(clip(c.Description, 300), "caption"))
	}
	var body []scene.Node
	switch c.Kind {
	case model.KindRecords:
		body, err = v.recordsSheet(c, page)
	case model.KindTracker:
		body, err = v.trackerSheet(c)
	default:
		body, err = v.bulletsSheet(c, page)
	}
	if err != nil {
		return "", nil, err
	}
	kids = append(append(kids, body...), scene.Label("This collection"), manageList(c))
	return clip(c.Name, 100), scene.VStack(8, kids...), nil
}

// pageOf cuts rows to one page and says where the page sits: "101–200 of
// 340", or "" when everything fits on one.
func pageOf(rows []any, page int) (shown []any, where string, pages int) {
	pages = (len(rows) + sheetPage - 1) / sheetPage
	if pages <= 1 {
		return rows, "", pages
	}
	if page > pages {
		page = pages
	}
	from := (page - 1) * sheetPage
	to := min(from+sheetPage, len(rows))
	return rows[from:to], fmt.Sprintf("%d–%d of %d", from+1, to, len(rows)), pages
}

// pagesList is the rows that open a collection's other pages.
func pagesList(c model.CollectionMeta, page, pages int) map[string]any {
	items := []any{}
	add := func(n int, title string) {
		items = append(items, map[string]any{"id": fmt.Sprintf("page%d", n), "title": title, "icon": "more",
			"meta":    fmt.Sprintf("page %d of %d", n, pages),
			"leading": []string{}, "trailing": []string{}, "menu": []string{},
			"sheet": scene.Sheet(sheetViewName, map[string]any{"name": c.Slug, "page": strconv.Itoa(n)})})
	}
	if page > 1 {
		add(page-1, "Newer")
	}
	if page < pages {
		add(page+1, "Older")
	}
	return map[string]any{"type": "list", "id": "bujo-col-pages", "max_rows": 2, "items": items}
}

func (v *viewer) bulletsSheet(c model.CollectionMeta, page int) ([]scene.Node, error) {
	es, err := v.s.List(store.Filter{Scope: model.ScopeCollection, Collection: c.Slug})
	if err != nil {
		return nil, err
	}
	l := v.newSheetList("bujo-col-"+c.Slug, modeCollection, "Nothing on this page yet", es)
	l.compose = composeLine("Add to "+c.Name+":  . task   o event   - note", "log",
		map[string]any{"text": "{{input.text}}", "collection": c.Slug})
	open, done, _, _ := counts(es)
	rows, where, pages := pageOf(l.items, page)
	l.items = rows
	head := fmt.Sprintf("%d open · %d done", open, done)
	if where != "" {
		head += " · " + where
	}
	out := []scene.Node{scene.Label(head), l.node()}
	if pages > 1 {
		out = append(out, pagesList(c, min(page, pages), pages))
	}
	return out, nil
}

// newSheetList is newList for a sheet: every row can be edited from its
// menu, with its whole text put in the line to change.
func (v *viewer) newSheetList(id string, m mode, empty string, es []model.Entry) *list {
	l := &list{v: v, id: id, mode: m, empty: empty, maxRows: 50, used: map[string]bool{}, sheet: true, rewriteTo: "today"}
	l.copies = v.s.Copies(es)
	for _, e := range nest(es) {
		l.add(e.Entry, e.depth, "")
	}
	return l
}

// ─── Records ────────────────────────────────────────────────────────────────

// Fields tried, in order, for a record's title.
var titleFields = []string{"name", "title", "text"}

// recordTitle picks the field a record is called by: name, title or text,
// else its first field by name.
func recordTitle(fields map[string]any) (key, title string) {
	keys := recordKeysOf(fields)
	for _, want := range titleFields {
		for _, k := range keys {
			if strings.EqualFold(k, want) && store.RecordText(fields[k]) != "" {
				return k, store.RecordText(fields[k])
			}
		}
	}
	for _, k := range keys {
		if t := store.RecordText(fields[k]); t != "" {
			return k, t
		}
	}
	if len(keys) > 0 {
		return keys[0], "(empty)"
	}
	return "", "(empty)"
}

// editLine is a record as the one line it can be typed back as, or "" when
// it has no such line: too long, or a field a typed line cannot say.
func editLine(fields map[string]any) string {
	line := recordLine(fields)
	if len([]rune(line)) > sheetInputMax {
		return ""
	}
	back, err := store.ParseRecordLine(line)
	if err != nil || len(back) != len(fields) {
		return ""
	}
	for k, val := range back {
		if was, ok := fields[k]; !ok || store.RecordText(was) != val {
			return ""
		}
	}
	return line
}

func (v *viewer) recordsSheet(c model.CollectionMeta, page int) ([]scene.Node, error) {
	p, err := v.s.CollectionPage(&c)
	if err != nil {
		return nil, err
	}
	rows := []any{}
	noID := 0
	for i := len(p.Records) - 1; i >= 0; i-- { // newest first
		rec := p.Records[i]
		fields := store.RecordFields(rec)
		id := store.RecordID(rec)
		key, title := recordTitle(fields)
		row := map[string]any{"id": "r-" + id, "ref": id, "title": clip(title, 120), "icon": iconNote,
			"leading": []string{}, "trailing": []string{"remove"}, "menu": []string{}}
		if id == "" {
			noID++
			row["id"], row["ref"] = fmt.Sprintf("n%d", i), fmt.Sprintf("n%d", i)
			row["trailing"] = []string{}
		} else if line := editLine(fields); line != "" {
			row["leading"] = []string{"edit"}
			row["input_text"] = line
		}
		var rest, detail []string
		for _, k := range recordKeysOf(fields) {
			val := store.RecordText(fields[k])
			detail = append(detail, "- **"+mdEscape(k)+"**: "+mdEscape(clip(val, sheetFieldLen)))
			if k != key {
				rest = append(rest, k+": "+val)
			}
		}
		subtitle := strings.Join(rest, " · ")
		if len(rest) > 0 {
			row["subtitle"] = clip(subtitle, sheetSubtitle)
		}
		// The details are the record's fields again, so a row carries them
		// only when it had to cut its title or subtitle short: a client
		// offers Details for a row that has some, and for a short record
		// they would repeat the row.
		if clip(title, 120) != title || clip(subtitle, sheetSubtitle) != subtitle {
			row["detail"] = clip(strings.Join(detail, "\n"), 4000)
		}
		rows = append(rows, row)
	}
	shown, where, pages := pageOf(rows, page)
	l := map[string]any{"type": "list", "id": "bujo-rec-" + c.Slug, "max_rows": 50,
		"empty": "No records yet", "items": shown,
		"actions": []any{
			func() map[string]any {
				a := act("edit", "Edit", editIcon, "accent", "", "collection_record_edit",
					map[string]any{"name": c.Slug, "id": "{{item.ref}}", "line": "{{input.text}}"})
				a["input"] = map[string]any{"placeholder": "key: value; key: value"}
				return a
			}(),
			func() map[string]any {
				a := act("remove", "Remove", "trash", "crit", "", "collection_record_remove",
					map[string]any{"name": c.Slug, "id": "{{item.ref}}"})
				a["effect"] = "remove"
				a["confirm"] = "Remove this record? It leaves the collection; the journal's git history keeps it."
				return a
			}(),
		},
		"compose": composeLine("Add to "+c.Name+": key: value; key: value", "collection_add",
			map[string]any{"name": c.Slug, "line": "{{input.text}}"})}
	head := plural(len(p.Records), "record", "records")
	if where != "" {
		head += " · " + where
	}
	out := []scene.Node{scene.Label(head), l}
	if pages > 1 {
		out = append(out, pagesList(c, min(page, pages), pages))
	}
	if noID > 0 {
		out = append(out, scene.Text(noRecordIDNote, "caption"), scene.Button("record-ids", "Give them ids", "upgrade", nil))
	}
	return out, nil
}

// ─── A tracker ──────────────────────────────────────────────────────────────

func (v *viewer) trackerSheet(c model.CollectionMeta) ([]scene.Node, error) {
	marked, err := v.s.TrackerDays(c.Slug)
	if err != nil {
		return nil, err
	}
	out := []scene.Node{scene.Label(fmt.Sprintf("Last %d days · tap a day to fill it", trackerDays)), v.squares(c, marked)}
	byMonth := map[string][]string{}
	for d := range marked {
		if len(d) >= 10 {
			byMonth[d[:7]] = append(byMonth[d[:7]], d)
		}
	}
	months := make([]string, 0, len(byMonth))
	for m := range byMonth {
		months = append(months, m)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(months)))
	items := []any{}
	for i, m := range months {
		if i == sheetMonths {
			break
		}
		ds := byMonth[m]
		sort.Strings(ds)
		nums := make([]string, len(ds))
		for k, d := range ds {
			nums[k] = strings.TrimLeft(d[8:], "0")
		}
		t, _ := time.Parse("2006-01", m)
		items = append(items, map[string]any{"id": "m" + m, "title": t.Format("January 2006"),
			"subtitle": strings.Join(nums, " "), "badge": strconv.Itoa(len(ds)), "icon": "check",
			"leading": []string{}, "trailing": []string{}, "menu": []string{}})
	}
	head := plural(len(marked), "day", "days") + " marked"
	if len(months) > sheetMonths {
		head += fmt.Sprintf(" · the last %d months", sheetMonths)
	}
	return append(out, scene.Label(head), map[string]any{"type": "list", "id": "bujo-trk-" + c.Slug, "max_rows": 50,
		"empty": "Not marked yet", "items": items}), nil
}

// squares is one row of day squares for a tracker, the last trackerDays.
func (v *viewer) squares(c model.CollectionMeta, marked map[string]bool) map[string]any {
	var squares []any
	for i := trackerDays - 1; i >= 0; i-- {
		d := v.now.AddDate(0, 0, -i)
		day := d.Format("2006-01-02")
		sq := scene.Button("trk."+c.Slug+"."+day, d.Format("2"), "track",
			map[string]any{"tracker": c.Name, "date": day, "on": !marked[day]})
		sq["style"] = "square"
		if marked[day] {
			sq["on"] = true
		}
		if i == 0 {
			sq["tone"] = "accent"
		}
		squares = append(squares, sq)
	}
	return map[string]any{"type": "stack", "axis": "h", "gap": 4, "children": squares}
}

// ─── The collection itself ──────────────────────────────────────────────────

// manageList is three rows that change the collection itself: a tap on one
// asks for the new name or description, or to confirm the delete.
func manageList(c model.CollectionMeta) map[string]any {
	row := func(id, title, icon, subtitle, prefill string) map[string]any {
		r := map[string]any{"id": id, "ref": c.Slug, "title": title, "icon": icon, "tap": id,
			"leading": []string{}, "trailing": []string{}, "menu": []string{}}
		if subtitle != "" {
			r["subtitle"] = clip(subtitle, 200)
		}
		if prefill != "" {
			r["input_text"] = clip(prefill, sheetInputMax)
		}
		return r
	}
	rename := act("rename", "Rename", editIcon, "accent", "", "collection_rename",
		map[string]any{"name": "{{item.ref}}", "to": "{{input.text}}"})
	rename["input"] = map[string]any{"placeholder": "The collection's new name"}
	describe := act("describe", "Edit description", editIcon, "accent", "", "collection_describe",
		map[string]any{"name": "{{item.ref}}", "description": "{{input.text}}"})
	describe["input"] = map[string]any{"placeholder": "What this collection is for"}
	del := act("delete", "Delete", "trash", "crit", "", "collection_delete", map[string]any{"name": "{{item.ref}}"})
	del["confirm"] = "Delete " + clip(c.Name, 60) + " and everything in it? The journal's git history keeps it, so it can be brought back from there."
	desc := c.Description
	if desc == "" {
		desc = "No description yet"
	}
	gone := row("delete", "Delete collection", "trash", "Kept in the journal's git history", "")
	gone["tone"] = "crit"
	return map[string]any{"type": "list", "id": "bujo-col-manage", "max_rows": 3,
		"actions": []any{rename, describe, del},
		"items": []any{
			row("rename", "Rename", editIcon, c.Name, c.Name),
			row("describe", "Edit description", editIcon, desc, c.Description),
			gone,
		}}
}

// recordKeysOf is a record's field names, sorted, with text first.
func recordKeysOf(r map[string]any) []string {
	keys := make([]string, 0, len(r))
	for k := range r {
		if k != store.RecordIDKey {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(a, b int) bool {
		if (keys[a] == "text") != (keys[b] == "text") {
			return keys[a] == "text"
		}
		return keys[a] < keys[b]
	})
	return keys
}

// recordLine is a record as plain text: key: value; key: value.
func recordLine(r map[string]any) string {
	keys := recordKeysOf(r)
	var parts []string
	for _, k := range keys {
		val := store.RecordText(r[k])
		if k == "text" && len(keys) == 1 {
			return val
		}
		parts = append(parts, k+": "+val)
	}
	return strings.Join(parts, "; ")
}

// mdEscape keeps a value's characters from being read as Markdown.
func mdEscape(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`", "[", "\\[", "]", "\\]", "#", "\\#", "<", "\\<").Replace(s)
}
