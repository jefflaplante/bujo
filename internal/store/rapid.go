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
	a := AddSpec{Type: model.TypeTask}
	words := strings.Fields(line)
	bullet := false
lead:
	for len(words) > 0 {
		w := words[0]
		if t, ok := bulletOf[w]; ok && !bullet && len(words) > 1 {
			a.Type, bullet = t, true
			words = words[1:]
			continue
		}
		var sigs []string
		for _, r := range w {
			sig, ok := signifierOf[r]
			if !ok {
				break lead
			}
			sigs = append(sigs, sig)
		}
		if len(words) == 1 {
			break
		}
		a.Signifiers = append(a.Signifiers, sigs...)
		words = words[1:]
	}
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
