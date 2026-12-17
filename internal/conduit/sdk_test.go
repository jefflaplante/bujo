package conduit

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/plugintest"
)

// The plugin as the gateway loads it, with nothing in the journal and with
// a little of everything: the manifest, and every tile for a current
// gateway, one without the rich additions and one from before view
// requests. Then every sheet, for each collection.
func TestPluginChecks(t *testing.T) {
	f := newFixture(t)
	plugintest.CheckPlugin(t, f.p)
	f.drawSheets(t)

	f.seed(t)
	f.call(t, "collection_add", map[string]any{"name": "Birthdays", "line": "name: Rex; date: January 1"})
	plugintest.CheckPlugin(t, f.p)
	f.drawSheets(t)
	f.now = evening
	plugintest.CheckPlugin(t, f.p)
}

// drawSheets draws the collection sheet for every collection, and with no
// arguments, for each kind of gateway.
func (f *fixture) drawSheets(t *testing.T) {
	t.Helper()
	for _, supports := range plugintest.Gateways {
		plugintest.Draw(t, f.p, "collection", nil, supports...)
		for _, slug := range f.slugs(t) {
			plugintest.Draw(t, f.p, "collection", map[string]any{"name": slug}, supports...)
		}
	}
}

// The main tiles and a sheet of each kind, drawn for a current gateway on
// the tests' fixed morning, as golden files. UPDATE_GOLDEN=1 writes them.
func TestGoldenTiles(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	f.call(t, "collection_add", map[string]any{"name": "Birthdays", "line": "name: Rex; date: January 1"})
	for _, v := range f.p.Views {
		if v.Sheet {
			continue
		}
		f.golden(t, v.Name, plugintest.Draw(t, f.p, v.Name, nil, plugin.AllCapabilities...))
	}
	for _, slug := range []string{"home-projects", "birthdays", "walk-rex"} {
		f.golden(t, "collection-"+slug, plugintest.Draw(t, f.p, "collection", map[string]any{"name": slug}, plugin.AllCapabilities...))
	}
}

// idRe matches an entry's or a record's id: the first 8 characters of a
// random UUID.
var idRe = regexp.MustCompile(`\b[0-9a-f]{8}\b`)

// golden writes v with every id replaced by a name in the order the ids
// first appear, so a golden file does not change with the random ids.
func (f *fixture) golden(t *testing.T, name string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	raw = idRe.ReplaceAllFunc(raw, func(id []byte) []byte {
		if _, ok := names[string(id)]; !ok {
			names[string(id)] = fmt.Sprintf("id%06d", len(names)+1)
		}
		return []byte(names[string(id)])
	})
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	plugintest.Golden(t, name, out)
}
