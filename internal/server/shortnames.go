package server

// Display names for two players sharing a surname in today's match. The scorebar shows a
// surname, so Max and Milo Nicholls both read "NICHOLLS"; here each gets as much of his
// first name as tells him apart from everyone else with that surname today: "NICHOLLS MA"
// and "NICHOLLS MI". Only the overlay uses them (short_names on the /live frame, a lookup
// in its fmtSurname): the names in the frame, and so the ball log, the scorecard, the
// report and the match graphics, stay as they were. Junior mode has its own labels.

import (
	"strings"
	"sync"
	"time"
	"unicode"

	"cricketstream/internal/pyval"
)

// sameSurnameTags is today's players who share a surname with someone else in either XI,
// by name key ("milonicholls"): "Nicholls Mi". Empty until today's teams are on PlayCricket.
func sameSurnameTags(players []pcPlayer) map[string]string {
	type person struct{ first, surname, key string }
	groups := map[string][]person{}
	seen := map[string]bool{}
	for _, p := range players {
		toks := strings.Fields(nonAlnumRun.ReplaceAllString(strings.ToLower(p.Name), " "))
		k := nameKeys(p.Name)
		if len(toks) < 2 || seen[k.full] {
			continue // one player listed twice is one player; a bare surname can't be told apart
		}
		seen[k.full] = true
		groups[k.surname] = append(groups[k.surname], person{toks[0], toks[len(toks)-1], k.full})
	}
	tags := map[string]string{}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		for _, me := range g {
			mine := []rune(strings.ToLower(me.first))
			n := len(mine) // two of one first name: the whole of it is all there is
			for k := 1; k <= len(mine); k++ {
				unique := true
				for _, other := range g {
					theirs := []rune(strings.ToLower(other.first))
					if other.key != me.key && len(theirs) >= k && string(theirs[:k]) == string(mine[:k]) {
						unique = false
						break
					}
				}
				if unique {
					n = k
					break
				}
			}
			bit := []rune(me.first)[:n]
			bit[0] = unicode.ToUpper(bit[0])
			for i := 1; i < len(bit); i++ {
				bit[i] = unicode.ToLower(bit[i])
			}
			tags[me.key] = pyTitle(strings.ToLower(me.surname)) + " " + string(bit)
		}
	}
	return tags
}

var (
	shortNamesMu    sync.Mutex
	shortNamesStamp string
	shortNamesAt    time.Time
	shortNamesTags  map[string]string
	shortNamesWho   map[string]string // "name|num" -> the tag ("" for none)
)

// shortNameFor is the display name for a name on the frame, or "". The frame is polled every
// few seconds, so the answers are kept until today's players change (or a minute passes:
// the roster or the club's list may have).
func shortNameFor(name, num string) string {
	if blankName(name) {
		return ""
	}
	today := todaysPlayers()
	var sb strings.Builder // who's playing today, not when that was fetched: a late change counts
	for _, p := range today {
		sb.WriteString(p.ID + ":" + p.Name + "|")
	}
	stamp := sb.String()
	shortNamesMu.Lock()
	if stamp != shortNamesStamp || time.Since(shortNamesAt) > time.Minute || shortNamesTags == nil {
		shortNamesStamp, shortNamesAt = stamp, time.Now()
		shortNamesTags, shortNamesWho = sameSurnameTags(today), map[string]string{}
	}
	tags := shortNamesTags
	key := trim(name) + "|" + trim(num)
	if tag, ok := shortNamesWho[key]; ok {
		shortNamesMu.Unlock()
		return tag
	}
	shortNamesMu.Unlock()
	tag := ""
	if len(tags) > 0 {
		if _, full := whoIs(name, num); full != "" {
			tag = tags[nameKeys(full).full]
		}
		// The feed's own capitals: "NICHOLLS" beside "NICHOLLS MI", not "Nicholls Mi".
		if tag != "" && upperName(name) {
			tag = strings.ToUpper(tag)
		}
	}
	shortNamesMu.Lock()
	if shortNamesWho != nil {
		shortNamesWho[key] = tag
	}
	shortNamesMu.Unlock()
	return tag
}

// upperName: the name has letters and they're all capitals.
func upperName(s string) bool {
	return strings.ToUpper(s) == s && strings.ToLower(s) != s
}

// addShortNames puts the display names for the frame's players on it as short_names
// ({"NICHOLLS": "NICHOLLS MI"}), only when there are any: a frame without them is the
// same bytes as ever.
func addShortNames(state M) {
	defer func() { recover() }() // a display nicety: never at the cost of the frame
	out := map[string]any{}
	add := func(name, num string) {
		if tag := shortNameFor(name, num); tag != "" {
			out[trim(name)] = tag
		}
	}
	for _, key := range []string{"batter1", "batter2", "bowler"} {
		if p, ok := state[key].(map[string]any); ok {
			add(gs(p, "name", ""), pyval.Str(orNil(p["number"])))
		}
	}
	for _, list := range []string{"batters", "bowlers"} {
		for _, r := range gl(gm(state, "card"), list) {
			if row, ok := r.(map[string]any); ok {
				add(gs(row, "name", ""), "")
			}
		}
	}
	for _, key := range []string{"lastWicketBatter", "lastWicketBowler", "lastWicketFielder"} {
		v := gs(state, key, "")
		if m := trailingScore.FindStringSubmatch(v); m != nil { // "MARTY 12"
			v = m[1]
		}
		add(v, "")
	}
	if len(out) > 0 {
		state["short_names"] = out
	}
}
