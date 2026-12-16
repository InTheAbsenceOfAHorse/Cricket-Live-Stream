package server

// The names the scorer actually sends, checked during a match against today's two team
// sheets on PlayCricket. The feed carries each player's Scorecard Name and nothing else
// (NV Play's scoreboard fields have no PlayCricket ID), so a name that could be two
// players ("NICHOLLS" with Max and Milo playing), or that's on neither team sheet ("BIG
// AL"), leaves the app unsure who it is: no photo, sponsor or season stats for them. Each
// is said once in the activity log and shown on the Health bar (/health's scorer_names)
// and the Players tab, with the fix, so the scorer can change it there and then.

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

type scorerNameIssue struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"` // "two" (could be more than one) or "none" (on neither team sheet)
	Players []string `json:"players,omitempty"`
}

var (
	scorerNamesMu    sync.Mutex
	scorerNamesMatch string
	scorerNames      = map[string]scorerNameIssue{} // feed name -> what's wrong with it
	scorerNamesOK    = map[string]bool{}
)

// whoCouldItBe is every player on today's team sheets a feed name could be: the full
// name, else initial and surname, else the surname (an initial or a first name that
// matches nobody isn't stretched to a surname).
func whoCouldItBe(players []pcPlayer, feed string) []string {
	want := nameKeys(feed)
	if want.full == "" {
		return nil
	}
	tiers := []func(k keys) bool{func(k keys) bool { return k.full == want.full }}
	if want.initsur != want.surname {
		tiers = append(tiers, func(k keys) bool { return k.initsur == want.initsur })
	} else {
		tiers = append(tiers, func(k keys) bool { return k.surname == want.surname })
	}
	for _, match := range tiers {
		seen := map[string]bool{}
		var out []string
		for _, p := range players {
			if match(nameKeys(p.Name)) && !seen[p.Name] {
				seen[p.Name] = true
				out = append(out, p.Name)
			}
		}
		if len(out) > 0 {
			sort.Strings(out)
			return out
		}
	}
	return nil
}

// CheckScorerNames reads one /live frame's names against today's team sheets. Never raises.
func CheckScorerNames(state M) {
	defer func() { recover() }()
	st := LoadState()
	if juniorMode(st) { // the frame holds the stream's labels, not the scorer's names
		return
	}
	ours, theirs := todaysSides()
	if len(ours) == 0 || len(theirs) == 0 {
		return
	}
	all := append(append([]pcPlayer{}, ours...), theirs...)
	mid := CurrentMatchID()
	for _, k := range []string{"batter1", "batter2", "bowler"} {
		name := cleanName(gs(gm(state, k), "name", ""))
		if name == "" {
			continue
		}
		scorerNamesMu.Lock()
		if scorerNamesMatch != mid {
			scorerNamesMatch, scorerNames, scorerNamesOK = mid, map[string]scorerNameIssue{}, map[string]bool{}
		}
		_, known := scorerNames[name]
		checked := known || scorerNamesOK[name]
		scorerNamesMu.Unlock()
		if checked {
			continue
		}
		who := whoCouldItBe(all, name)
		var issue *scorerNameIssue
		switch {
		case len(who) == 0:
			issue = &scorerNameIssue{Name: name, Kind: "none"}
			say("  ⚠  Scorer's names: %q isn't on either team sheet on PlayCricket — no photo, sponsor "+
				"or stats for them. Ask the scorer to set their Scorecard Name to their name as on "+
				"PlayCricket (Play-Cricket Scorer: Tools > Edit Database > Player).", name)
		case len(who) > 1:
			issue = &scorerNameIssue{Name: name, Kind: "two", Players: who}
			say("  ⚠  Scorer's names: %q could be %s — no photo, sponsor or stats for them. Ask the "+
				"scorer to give each their own Scorecard Name, as full name or initial and surname "+
				"(Play-Cricket Scorer: Tools > Edit Database > Player).", name, strings.Join(who, " or "))
		}
		scorerNamesMu.Lock()
		if issue != nil {
			scorerNames[name] = *issue
		} else {
			scorerNamesOK[name] = true
		}
		scorerNamesMu.Unlock()
	}
}

// ScorerNameIssues are today's names the app couldn't pin to one player.
func ScorerNameIssues() []M {
	scorerNamesMu.Lock()
	defer scorerNamesMu.Unlock()
	out := []M{}
	if scorerNamesMatch != CurrentMatchID() {
		return out
	}
	names := make([]string, 0, len(scorerNames))
	for n := range scorerNames {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		i := scorerNames[n]
		text := fmt.Sprintf("%s isn't on either team sheet", n)
		if i.Kind == "two" {
			text = fmt.Sprintf("%s could be %s", n, strings.Join(i.Players, " or "))
		}
		out = append(out, M{"name": n, "kind": i.Kind, "players": i.Players, "text": text})
	}
	return out
}
