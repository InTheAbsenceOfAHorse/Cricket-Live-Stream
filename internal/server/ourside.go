package server

// Which team in the scorer's feed is ours. The feed has only the names the scorer typed
// ("OBCC", "Old Buckenham 1st XI"), so the players decide: today's two team sheets on
// PlayCricket (the fixture's team IDs, our XI told from theirs by our club's PlayCricket
// ID, lineups.go), or failing those the club's own player list (home_club_id,
// clubplayers.go). Once a frame's batters and bowler say whose innings it is, that team
// name is remembered as ours or theirs for the match. Before any frame has said, the
// names decide: the one sharing more words with our club's name than the opposition's
// (from today's PlayCricket fixture), and last the club name's first word as a whole word.

import (
	"strings"
	"sync"
	"unicode"
)

var (
	ourSideMu    sync.Mutex
	ourSideMatch string          // the PlayCricket match the names below are for
	ourSideNames map[string]bool // a team name, lower case -> ours
)

// todaysSides are today's two XIs from PlayCricket, ours first, if they've been fetched
// (todaysPlayers starts a fetch in the background when they haven't).
func todaysSides() (ours, theirs []pcPlayer) {
	todaysPlayers()
	lineupsMu.Lock()
	defer lineupsMu.Unlock()
	if lineupsKey != trim(gs(LoadState(), "pc_match_id", "")) {
		return nil, nil
	}
	oursKey := gsOr(lineupsOut, "ours", "home")
	for _, side := range []string{"home", "away"} {
		for _, x := range gl(gm(lineupsOut, side), "players") {
			p, ok := x.(M)
			if !ok || trim(gs(p, "name", "")) == "" {
				continue
			}
			pl := pcPlayer{ID: trim(anyStr(p, "id", "")), Name: trim(gs(p, "name", ""))}
			if side == oursKey {
				ours = append(ours, pl)
			} else {
				theirs = append(theirs, pl)
			}
		}
	}
	return ours, theirs
}

// inSide: the feed's name is one of list (a junior label through its full name).
func inSide(list []pcPlayer, name string, junior bool) bool {
	if len(list) == 0 || trim(name) == "" {
		return false
	}
	if p, ok := scorecardPlayer(name); ok {
		for _, q := range list {
			if q.ID != "" && q.ID == p.ID {
				return true
			}
		}
		name = p.Name
	}
	if junior {
		k := juniorFullKey(trim(name))
		for _, p := range list {
			if k != "" && nameKeys(p.Name).full == k {
				return true
			}
		}
		return false
	}
	_, ok := pickPlayer(list, name, true)
	return ok
}

// LearnOurSide reads one /live frame's players for whose innings it is. Never raises.
func LearnOurSide(state M) {
	defer func() { recover() }()
	batting, bowling := trim(gs(state, "battingTeamName", "")), trim(gs(state, "bowlingTeamName", ""))
	if batting == "" {
		return
	}
	st := LoadState()
	junior := juniorMode(st)
	ours, theirs := todaysSides()
	club := false
	if len(ours) == 0 || len(theirs) == 0 {
		ours, theirs, club = ClubPlayers(), nil, true
	}
	if len(ours) == 0 {
		return
	}
	// +1 for each sign we're batting, -1 for each that they are.
	score := 0
	for _, k := range []string{"batter1", "batter2"} {
		n := cleanName(gs(gm(state, k), "name", ""))
		o, t := inSide(ours, n, junior), inSide(theirs, n, junior)
		switch {
		case o && !t:
			score++
		case t && !o:
			score--
		}
	}
	if n := cleanName(gs(gm(state, "bowler"), "name", "")); n != "" {
		o, t := inSide(ours, n, junior), inSide(theirs, n, junior)
		switch {
		case o && !t:
			score--
		case t && !o:
			score++
		}
	}
	// The club's whole list holds many surnames an opposition shares: it takes two signs.
	need := 1
	if club {
		need = 2
	}
	if score >= need || score <= -need {
		rememberSide(st, batting, score > 0)
		if bowling != "" {
			rememberSide(st, bowling, score < 0)
		}
	}
}

func rememberSide(st M, team string, ours bool) {
	ourSideMu.Lock()
	defer ourSideMu.Unlock()
	mid := trim(gs(st, "pc_match_id", ""))
	if ourSideNames == nil || ourSideMatch != mid {
		ourSideNames, ourSideMatch = map[string]bool{}, mid
	}
	ourSideNames[strings.ToLower(trim(team))] = ours
}

// teamIsOurs: is this team name ours? What today's players showed, else the names.
func teamIsOurs(team string, cfg M) bool {
	t := strings.ToLower(trim(team))
	if t == "" {
		return false
	}
	ourSideMu.Lock()
	v, known := ourSideNames[t]
	if ourSideMatch != trim(gs(cfg, "pc_match_id", "")) {
		known = false
	}
	ourSideMu.Unlock()
	if known {
		return v
	}
	o, th := nameWordsShared(team, gs(cfg, "home_team", "")), nameWordsShared(team, gs(cfg, "away_team", ""))
	if o != th {
		return o > th
	}
	return clubWordIn(team, cfg)
}

// nameWords are a team name's own words: not "CC", "Cricket Club", "1st XI" or "U13".
func nameWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch w {
		case "cc", "cricket", "club", "xi", "the", "and", "1st", "2nd", "3rd", "4th", "5th", "first", "second",
			"third", "fourth", "sunday", "saturday", "midweek", "ladies", "women", "girls", "colts", "juniors", "u":
			continue
		}
		if len(w) >= 2 && (w[0] == 'u' && strings.Trim(w[1:], "0123456789") == "") {
			continue // U13
		}
		out[w] = true
	}
	return out
}

func nameWordsShared(a, b string) int {
	n := 0
	bw := nameWords(b)
	for w := range nameWords(a) {
		if bw[w] {
			n++
		}
	}
	return n
}

// clubWordIn: the club name's first word is one of the team name's words ("Old
// Buckenham CC 2nd XI" yes, "Garboldisham CC" no).
func clubWordIn(team string, cfg M) bool {
	frag := clubFragment(cfg)
	for _, w := range strings.FieldsFunc(strings.ToLower(team), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if w == frag {
			return true
		}
	}
	return false
}
