package store

import (
	"regexp"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
)

var (
	timeToken = regexp.MustCompile(`^@([01]?\d|2[0-3]):[0-5]\d$`)
	tagToken  = regexp.MustCompile(`^#[\p{L}][\p{L}\p{N}_.-]*$`)
)

// bulletOf maps the rapid-logging bullet characters to entry types.
var bulletOf = map[string]model.EntryType{
	".": model.TypeTask, "•": model.TypeTask,
	"o": model.TypeEvent, "O": model.TypeEvent, "○": model.TypeEvent,
	"-": model.TypeNote, "–": model.TypeNote, "—": model.TypeNote,
}

var signifierOf = map[rune]string{'*': model.SigPriority, '!': model.SigInspiration, '?': model.SigExplore}

// ParseRapid reads one line of rapid logging:
//
//	. call the roofer        a task (the default, so the dot may be left out)
//	o standup @09:30         an event, with a time
//	- paint is in the shed   a note
//	* . renew the cert #ops  signifiers before the bullet (* priority,
//	                         ! inspiration, ? explore), #tags anywhere
//
// A bullet or signifier counts only as a word of its own at the start of
// the line ("*!" is two signifiers), so "order paper" is a task and not an
// event. @HH:MM and #tag words are taken out of the text.
func ParseRapid(line string) AddSpec {
	a := AddSpec{}
	var words []string
	a.Type, a.Signifiers, words = lead(strings.Fields(line), "")
	kept := words[:0]
	for _, w := range words {
		switch {
		case timeToken.MatchString(w) && a.Time == "":
			if t, err := time.Parse("15:04", w[1:]); err == nil {
				a.Time = t.Format("15:04")
			} else if t, err := time.Parse("3:04", w[1:]); err == nil {
				a.Time = t.Format("15:04")
			}
		case tagToken.MatchString(w):
			a.Tags = append(a.Tags, w[1:])
		default:
			kept = append(kept, w)
		}
	}
	a.Text = strings.Join(kept, " ")
	return a
}

// ParseMarked reads a line whose bullet is already decided, such as the
// evening's line about the day, which is a note whatever it starts with.
// Signifiers at its start are read as in ParseRapid, and so is the bullet
// of its own type ("- " before a note); any other bullet, and every @time
// and #tag, stays in the text as written.
func ParseMarked(line string, typ model.EntryType) AddSpec {
	a := AddSpec{}
	var words []string
	a.Type, a.Signifiers, words = lead(strings.Fields(line), typ)
	a.Text = strings.Join(words, " ")
	return a
}

// lead takes the bullet and the signifiers off the start of a line's
// words. fixed is the type of a line that has one already: only that
// type's bullet is read as a bullet. The last word is always text.
func lead(words []string, fixed model.EntryType) (model.EntryType, []string, []string) {
	typ := fixed
	if typ == "" {
		typ = model.TypeTask
	}
	var marks []string
	bullet := false
	for len(words) > 1 {
		w := words[0]
		if t, ok := bulletOf[w]; ok && !bullet && (fixed == "" || t == fixed) {
			typ, bullet = t, true
			words = words[1:]
			continue
		}
		sigs, ok := marksOf(w)
		if !ok {
			break
		}
		marks = append(marks, sigs...)
		words = words[1:]
	}
	return typ, marks, words
}

// marksOf reads a word made of signifier characters only ("*", "*!").
func marksOf(w string) ([]string, bool) {
	var sigs []string
	for _, r := range w {
		sig, ok := signifierOf[r]
		if !ok {
			return nil, false
		}
		sigs = append(sigs, sig)
	}
	return sigs, len(sigs) > 0
}

// tidyText takes off the start of an entry's text the bullet of the
// entry's own type ("o" before an event's words, "." before a task's), and
// drops an @HH:MM word equal to its time: both say again what the entry
// already says. A text of one word is kept whole, and so is a text with
// nothing to take off.
func tidyText(text string, typ model.EntryType, at string) string {
	words := strings.Fields(text)
	if len(words) < 2 {
		return text
	}
	kept, cut := make([]string, 0, len(words)), false
	for i, w := range words {
		switch {
		case i == 0 && bulletOf[w] == typ:
			cut = true
		case at != "" && timeToken.MatchString(w) && sameTime(w[1:], at):
			cut = true
		default:
			kept = append(kept, w)
		}
	}
	if !cut || len(kept) == 0 {
		return text
	}
	return strings.Join(kept, " ")
}

// sameTime reports whether a typed H:MM or HH:MM is the HH:MM at.
func sameTime(typed, at string) bool {
	t, err := time.Parse("15:04", typed)
	if err != nil {
		if t, err = time.Parse("3:04", typed); err != nil {
			return false
		}
	}
	return t.Format("15:04") == at
}

// Reflection is the spec of one line about a day or a month: a note
// tagged `reflection`, with the signifiers its line starts with.
func Reflection(line string) AddSpec {
	a := ParseMarked(line, model.TypeNote)
	a.Tags = []string{"reflection"}
	return a
}
