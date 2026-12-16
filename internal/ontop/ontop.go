// Package ontop puts a warning on top of every other window on this computer: for the
// one thing the scorer has to fix at the scorer's laptop during a match (a Scorecard
// Name the stream can't pin to one player), where a line in the activity log or the
// Health bar would go unseen behind Play-Cricket Scorer.
//
// It's an ordinary Windows message box marked topmost, and never asked to take the
// keyboard (no MB_SETFOREGROUND): Windows doesn't hand the keyboard to a program in the
// background, so a scorer typing into Play-Cricket Scorer keeps typing there, and an
// Enter or a space meant for the next ball can't close the box unread. The stream never
// shows it: OBS sends its own picture, not the screen.
package ontop

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Show puts the box up and returns at once (false where there's no such box: not
// Windows, or a headless run). A box already open gets the new text added to the next
// one, so a run of names is one box after another, never a pile of them. Tests swap it.
var Show = func(title, text string) bool {
	if os.Getenv("CRICKETSTREAM_NO_WINDOW") == "1" || !supported {
		return false
	}
	mu.Lock()
	if open {
		pending = append(pending, text)
		mu.Unlock()
		return true
	}
	open = true
	mu.Unlock()
	go func() {
		for {
			box(title, text)
			mu.Lock()
			if len(pending) == 0 {
				open = false
				mu.Unlock()
				return
			}
			text = strings.Join(pending, "\n\n— — —\n\n")
			pending = nil
			mu.Unlock()
		}
	}()
	return true
}

var (
	mu      sync.Mutex
	open    bool
	pending []string
)

// NamesTitle is the box's title.
const NamesTitle = "CricketStream: a name the scorer needs to fix"

var unsafeChars = regexp.MustCompile(`[^\p{L}' \-]`)

// CleanName keeps a name to letters, spaces, apostrophes and hyphens, 40 at most (no
// digits or dots, so no phone number or web address): the scorer's laptop shows only
// names it was sent, never text, so a box there can never say anything but names.
func CleanName(s string) string {
	s = strings.Join(strings.Fields(unsafeChars.ReplaceAllString(s, " ")), " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// NamesText is what the box says about one name the scorer sent: who it could be (two
// or more), or nobody on either team sheet (none). The streaming laptop and the scorer's
// laptop both build it from the names alone.
func NamesText(name string, could []string) string {
	name = CleanName(name)
	var ns []string
	for _, c := range could {
		if c = CleanName(c); c != "" {
			ns = append(ns, c)
		}
	}
	if len(ns) == 0 {
		return fmt.Sprintf("The scorer has a player down as \"%s\", and that isn't on either team "+
			"sheet on PlayCricket, so the stream can't tell who it is: no photo, sponsor or "+
			"stats for them.\n\nTo fix it, in Play-Cricket Scorer: Tools > Edit Database > "+
			"Player, set their Scorecard Name to their name as it is on PlayCricket (full name, "+
			"or initial and surname).", name)
	}
	who := strings.Join(ns[:len(ns)-1], ", ") + " or " + ns[len(ns)-1]
	return fmt.Sprintf("The scorer has a player down as \"%s\", which could be %s, so the stream "+
		"can't tell them apart: no photo, sponsor or stats for them, and the scorebar shows them "+
		"all the same.\n\nTo fix it, in Play-Cricket Scorer: Tools > Edit Database > Player, give "+
		"each their own Scorecard Name, as full name or initial and surname (\"MAX NICHOLLS\" or "+
		"\"M NICHOLLS\"). The stream matches it to the team on PlayCricket.", name, who)
}
