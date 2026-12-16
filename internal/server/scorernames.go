package server

// The names the scorer actually sends, checked during a match against today's two team
// sheets on PlayCricket. The feed carries each player's Scorecard Name and nothing else
// (NV Play's scoreboard fields have no PlayCricket ID), so a name that could be two
// players ("NICHOLLS" with Max and Milo playing), or that's on neither team sheet ("BIG
// AL"), leaves the app unsure who it is: no photo, sponsor or season stats for them. Each
// is said once in the activity log and shown on the Health bar (/health's scorer_names)
// and the Players tab, with the fix, so the scorer can change it there and then; and in
// a box on top of every window where the scorer is (tellScorer). The fielder named in a
// dismissal counts too: a catch or run out puts their name on screen.
//
// Before the match, Go live asks once about players sharing a surname in today's two
// teams (goLiveNamesQuestion): the feed only names the players on the field, so until
// they bat or bowl nothing can say whether the scorer has told them apart already.

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"cricketstream/internal/ontop"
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
	for _, k := range []string{"batter1", "batter2", "bowler", "lastWicketFielder"} {
		var name string
		if k == "lastWicketFielder" {
			name = cleanName(gs(state, k, ""))
			if notAFielder(name) {
				continue
			}
		} else {
			name = cleanName(gs(gm(state, k), "name", ""))
		}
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
		if issue != nil {
			tellScorer(st, *issue)
		}
	}
}

// notAFielder: a dismissal's fielder that isn't a player to look for: none named, the
// scorer unsure, or a substitute (who isn't on the team sheet, and fine).
func notAFielder(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "" || n == "unsure" || n == "unknown" || n == "sub" || strings.HasPrefix(n, "sub ") ||
		strings.HasPrefix(n, "substitute")
}

// showOnTop is ontop.Show; tests swap it (the sandbox records it).
var showOnTop = ontop.Show

// tellScorer puts the name in a box on top of every window where the scorer is: on the
// scorer's own laptop when it's the agent's (the next poll carries the names, and the
// agent builds the box from them), else on this one, where Play-Cricket Scorer runs (or
// whoever's at it can get word to the scorer).
func tellScorer(st M, i scorerNameIssue) {
	if gs(st, "pcs_source", "local") == "agent" {
		q := url.Values{"n": {i.Name}}
		for _, p := range i.Players {
			q.Add("w", p)
		}
		agentMu.Lock()
		if len(agentNames) < 20 {
			agentNames = append(agentNames, q)
		}
		agentMu.Unlock()
		return
	}
	showOnTop(ontop.NamesTitle, ontop.NamesText(i.Name, i.Players))
}

// nameClashes is every surname two or more of these players share, each as "A and B",
// leaving out any the old squad roster already tells apart.
func nameClashes(st M, players []pcPlayer) []string {
	bySurname := map[string][]string{}
	var order []string
	for _, p := range players {
		name := trim(p.Name)
		sur := nameKeys(name).surname
		if sur == "" {
			continue
		}
		if bySurname[sur] == nil {
			order = append(order, sur)
		}
		bySurname[sur] = append(bySurname[sur], name)
	}
	rostered := map[string]bool{}
	for _, v := range gm(st, "roster") { // the old squad roster, if a club still has one
		rostered[strings.ToLower(trim(fmt.Sprint(v)))] = true
	}
	var out []string
	for _, sur := range order {
		ns := uniqueStrings(bySurname[sur])
		if len(ns) < 2 {
			continue
		}
		all := true
		for _, n := range ns {
			all = all && rostered[strings.ToLower(n)]
		}
		if all {
			continue
		}
		sort.Strings(ns)
		out = append(out, strings.Join(ns[:len(ns)-1], ", ")+" and "+ns[len(ns)-1])
	}
	return out
}

// goLiveNamesQuestion is what Go live asks first ("" for nothing to ask): players sharing
// a surname in today's two teams, and any name the scorer has sent today that the stream
// couldn't place. Never in junior mode (its labels are told apart already), and only with
// today's teams on PlayCricket. It asks; it never stops the stream: team sheets can be
// late or wrong, and a stream lost over a name costs more than the name.
func goLiveNamesQuestion(st M) string {
	if juniorMode(st) {
		return ""
	}
	var lines []string
	ours, theirs := todaysSides()
	if c := nameClashes(st, append(append([]pcPlayer{}, ours...), theirs...)); len(c) > 0 {
		lines = append(lines, "Sharing a surname in today's match: "+strings.Join(c, "; ")+".")
	}
	for _, i := range ScorerNameIssues() {
		lines = append(lines, "From the scorer today: "+gs(i, "text", "")+".")
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n\nIf the scorer has any of them by surname alone, the " +
		"stream can't tell them apart: no photo, sponsor or stats, and the same name on the " +
		"scorebar. In Play-Cricket Scorer (Tools > Edit Database > Player) give each their own " +
		"Scorecard Name, as full name or initial and surname. Skip this if it's done already."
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
