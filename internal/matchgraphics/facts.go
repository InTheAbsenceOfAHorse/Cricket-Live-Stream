// Package matchgraphics makes a match's social media graphics from PlayCricket: the
// result, our top scorer, our best bowling, any of our fielders with more than one
// dismissal, our milestones (fifties, hundreds, five-fors), and before the match the
// fixture and our team sheet.
//
// The look is the club's own: each kind of graphic has a template, a background designed
// in Canva (or anything else) with the words and pictures placed on it in the control
// panel (template.go, render.go). With no template, a plain built-in one is used.
//
// Everything here comes from PlayCricket's scorecard (match_detail.json), never the live
// scorer's feed, so a graphic can be made for any match once it's on PlayCricket, home or
// away, with or without the stream.
package matchgraphics

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// M is a decoded JSON object.
type M = map[string]any

// Card is one graphic to make: which template, the words for its fields, and whose
// photo and sponsor go on it.
type Card struct {
	Kind   string            `json:"kind"`  // a Kinds entry
	File   string            `json:"file"`  // its file name, without .png
	Title  string            `json:"title"` // a line for the panel ("Top scorer: J Smith 112")
	Data   map[string]string `json:"data"`
	Player string            `json:"player,omitempty"` // whose photo and sponsor; "" for a team card
	Ours   bool              `json:"ours,omitempty"`   // the player is one of ours (only ours get a sponsor)

	// PlayerID is Player's PlayCricket ID from the scorecard: a photo or sponsor saved under
	// it is theirs whatever the spelling, and tells two of a family apart.
	PlayerID string `json:"player_id,omitempty"`

	// Squad is the team sheet's players, in its order, for choosing one to feature.
	Squad []Member `json:"squad,omitempty"`
}

// Member is one player on a team sheet.
type Member struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
}

// Highlight starts a line of a text field that's drawn in its box's highlight colour (the
// team sheet's featured player). It's never shown.
const Highlight = "\x01"

// HighlightLine marks the line of field that is exactly line (the featured player), and
// says whether it found it.
func HighlightLine(data map[string]string, field, line string) bool {
	ls := strings.Split(data[field], "\n")
	for i, l := range ls {
		if l == line {
			ls[i] = Highlight + l
			data[field] = strings.Join(ls, "\n")
			return true
		}
	}
	return false
}

// Match is what the cards are made from, read once from the scorecard.
type Match struct {
	ID              string
	Common          map[string]string // fields every card has (teams, date, ground...)
	OurClubID       string
	OppClubID       string
	OurTeamID       string
	Junior          bool // an age-group side's match (LooksJunior on the team and competition names)
	Played          bool // PlayCricket has both innings, or a result
	Result          string
	d               M
	ourHome         bool
	inningsOrdered  []M
	ourInns, oppInn []M
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func num(v any) int {
	n, err := strconv.Atoi(strings.TrimSpace(str(v)))
	if err != nil {
		return 0
	}
	return n
}

func list(m M, k string) []M {
	var out []M
	if l, ok := m[k].([]any); ok {
		for _, v := range l {
			if o, ok := v.(map[string]any); ok {
				out = append(out, o)
			}
		}
	}
	return out
}

// ballsOf counts the balls in an overs figure ("41.5" -> 251).
func ballsOf(overs string) int {
	whole, part, _ := strings.Cut(strings.TrimSpace(overs), ".")
	return num(whole)*6 + num(part)
}

// ShortClub is a club's name as people say it: "Garboldisham CC, Norfolk" -> "Garboldisham CC".
func ShortClub(name string) string {
	name = strings.TrimSpace(strings.Split(name, " - ")[0])
	if i := strings.Index(name, ","); i > 0 {
		name = strings.TrimSpace(name[:i])
	}
	return name
}

// NameParts splits a player's name for a template that sets the surname big.
func NameParts(name string) (first, last string) {
	name = strings.Join(strings.Fields(name), " ")
	i := strings.LastIndex(name, " ")
	if i < 0 {
		return "", name
	}
	return name[:i], name[i+1:]
}

func unknownName(n string) bool {
	n = strings.ToLower(strings.TrimSpace(n))
	return n == "" || n == "unsure" || n == "unknown" || n == "—"
}

// prettyDate turns PlayCricket's "27/06/2026" into "Saturday 27 June 2026".
func prettyDate(d string) string {
	t, err := time.Parse("02/01/2006", strings.TrimSpace(d))
	if err != nil {
		return d
	}
	return t.Format("Monday 2 January 2006")
}

// ReadMatch reads a match_detail.json answer. ourClub is the club's PlayCricket ID; a match
// it didn't play in is refused, as which side is ours decides every card. looksJunior says
// whether a team or competition name is an age-group side's (the server's LooksJunior).
func ReadMatch(det M, ourClub string, looksJunior func(...string) bool) (*Match, error) {
	md := list(det, "match_details")
	if len(md) == 0 {
		return nil, fmt.Errorf("PlayCricket has no details for that match")
	}
	d := md[0]
	ourClub = strings.TrimSpace(ourClub)
	m := &Match{ID: str(d["id"]), d: d}
	switch ourClub {
	case "":
		return nil, fmt.Errorf("set the club's PlayCricket ID first (Setup)")
	case str(d["home_club_id"]):
		m.ourHome = true
	case str(d["away_club_id"]):
	default:
		return nil, fmt.Errorf("that match is %s v %s: the club (PlayCricket ID %s) didn't play in it",
			ShortClub(str(d["home_club_name"])), ShortClub(str(d["away_club_name"])), ourClub)
	}
	side := func(home bool) (club, clubID, team, teamID string) {
		if home {
			return str(d["home_club_name"]), str(d["home_club_id"]), str(d["home_team_name"]), str(d["home_team_id"])
		}
		return str(d["away_club_name"]), str(d["away_club_id"]), str(d["away_team_name"]), str(d["away_team_id"])
	}
	ourClubName, ourID, ourTeam, ourTeamID := side(m.ourHome)
	oppClubName, oppID, oppTeam, _ := side(!m.ourHome)
	m.OurClubID, m.OppClubID, m.OurTeamID = ourID, oppID, ourTeamID
	m.Result = str(d["result"])
	if looksJunior != nil {
		m.Junior = looksJunior(ourTeam, oppTeam, str(d["competition_name"]), str(d["league_name"]))
	}
	venue := "Away"
	if m.ourHome {
		venue = "Home"
	}
	comp := strings.TrimSpace(str(d["competition_name"]))
	league := strings.TrimSpace(str(d["league_name"]))
	m.Common = map[string]string{
		"our_team": ShortClub(ourClubName), "our_side": ourTeam,
		"opp_team": ShortClub(oppClubName), "opp_side": oppTeam,
		"home_team": ShortClub(str(d["home_club_name"])), "away_team": ShortClub(str(d["away_club_name"])),
		"venue": venue, "competition": comp, "league": league,
		"ground": str(d["ground_name"]), "date": prettyDate(str(d["match_date"])),
		"date_short": str(d["match_date"]), "time": PosterTime(str(d["match_time"])),
		"overs_limit": str(d["no_of_overs"]), "toss": str(d["toss"]),
	}
	m.inningsOrdered = list(d, "innings")
	for _, in := range m.inningsOrdered {
		if str(in["team_batting_id"]) == ourTeamID {
			m.ourInns = append(m.ourInns, in)
		} else {
			m.oppInn = append(m.oppInn, in)
		}
	}
	played := 0
	for _, in := range m.inningsOrdered {
		if num(in["runs"]) > 0 || ballsOf(str(in["overs"])) > 0 {
			played++
		}
	}
	m.Played = played >= 2 || (m.Result != "" && m.Result != "N")
	return m, nil
}

func (m *Match) with(extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m.Common {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func scoreText(in M) (score, overs string) {
	w := num(in["wickets"])
	score = strconv.Itoa(num(in["runs"]))
	if w < 10 {
		score += "/" + strconv.Itoa(w)
	}
	if str(in["declared"]) == "true" {
		score += "d"
	}
	ov := str(in["overs"])
	if ov != "" {
		overs = ov + " overs"
	}
	return score, overs
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// resultWords: the headline word from our point of view, and the line saying who won how.
func (m *Match) resultWords() (word, line, margin string) {
	d := m.d
	applied := str(d["result_applied_to"])
	in := m.inningsOrdered
	if len(in) >= 2 {
		first, second := in[0], in[1]
		r1, r2 := num(first["runs"]), num(second["runs"])
		if r2 > r1 {
			wl := 10 - num(second["wickets"])
			limit := str(second["revised_target_overs"])
			if limit == "" {
				limit = str(d["no_of_overs"])
			}
			margin = "by " + plural(wl, "wicket", "wickets")
			if left := ballsOf(limit) - ballsOf(str(second["overs"])); left > 0 && limit != "" {
				margin += " with " + plural(left, "ball", "balls") + " to spare"
			}
		} else if r1 > r2 {
			margin = "by " + plural(r1-r2, "run", "runs")
		}
	}
	us, them := m.Common["our_team"], m.Common["opp_team"]
	switch m.Result {
	case "W", "L":
		weWon := (m.Result == "W") == (applied == m.OurTeamID)
		if weWon {
			return "WON", strings.TrimSpace(us + " won " + margin), margin
		}
		return "LOST", strings.TrimSpace(them + " won " + margin), margin
	case "T":
		return "TIED", "Match tied", ""
	case "D":
		return "DRAWN", "Match drawn", ""
	case "A":
		return "ABANDONED", "Match abandoned", ""
	case "C":
		return "CANCELLED", "Match cancelled", ""
	}
	if desc := str(d["result_description"]); desc != "" {
		return "RESULT", desc, margin
	}
	return "RESULT", "", margin
}

// After makes the after-match cards. A player graphic is only ever about one of ours.
func (m *Match) After() []Card {
	var cards []Card
	word, line, margin := m.resultWords()
	res := map[string]string{"result_word": word, "result_line": line, "margin": margin,
		"result_description": str(m.d["result_description"])}
	for i, in := range m.inningsOrdered {
		if i > 1 {
			break
		}
		sc, ov := scoreText(in)
		team := ShortClub(str(in["team_batting_name"]))
		p := []string{"first", "second"}[i]
		res[p+"_team"], res[p+"_score"], res[p+"_overs"] = team, sc, ov
	}
	if len(m.ourInns) > 0 {
		res["our_score"], res["our_overs"] = scoreText(m.ourInns[0])
	}
	if len(m.oppInn) > 0 {
		res["opp_score"], res["opp_overs"] = scoreText(m.oppInn[0])
	}
	cards = append(cards, Card{Kind: "result", File: "01-result", Data: m.with(res),
		Title: strings.TrimSpace(word + ": " + line)})

	// Our batters and bowlers, as the scorecard has them.
	type bat struct {
		M
		runs, balls int
		out         bool
	}
	var bats []bat
	for _, in := range m.ourInns {
		for _, b := range list(in, "bat") {
			how := strings.ToLower(str(b["how_out"]))
			if unknownName(str(b["batsman_name"])) || str(b["runs"]) == "" || how == "did not bat" {
				continue
			}
			bats = append(bats, bat{b, num(b["runs"]), num(b["balls"]), how != "not out" && how != "retired not out"})
		}
	}
	var bowls []M
	for _, in := range m.oppInn {
		for _, b := range list(in, "bowl") {
			if !unknownName(str(b["bowler_name"])) {
				bowls = append(bowls, b)
			}
		}
	}

	batData := func(b bat) map[string]string {
		first, last := NameParts(str(b.M["batsman_name"]))
		runs := strconv.Itoa(b.runs)
		if !b.out {
			runs += "*"
		}
		sr := ""
		if b.balls > 0 {
			sr = strconv.Itoa(int(math.Round(100 * float64(b.runs) / float64(b.balls))))
		}
		howOut := "not out"
		if b.out {
			howOut = str(b.M["how_out"])
		}
		return map[string]string{"name": str(b.M["batsman_name"]), "first_name": first, "last_name": last,
			"runs": runs, "runs_plain": strconv.Itoa(b.runs), "balls": str(b.M["balls"]),
			"fours": str(b.M["fours"]), "sixes": str(b.M["sixes"]), "strike_rate": sr, "how_out": howOut,
			"detail": strings.Join(nonEmpty(withUnit(str(b.M["balls"]), "ball", "balls"),
				withUnit(str(b.M["fours"]), "four", "fours"), withUnit(str(b.M["sixes"]), "six", "sixes")), " · ")}
	}
	bowlData := func(b M) map[string]string {
		first, last := NameParts(str(b["bowler_name"]))
		w, r := num(b["wickets"]), num(b["runs"])
		econ := ""
		if balls := ballsOf(str(b["overs"])); balls > 0 {
			econ = strconv.FormatFloat(float64(r)*6/float64(balls), 'f', 2, 64)
		}
		return map[string]string{"name": str(b["bowler_name"]), "first_name": first, "last_name": last,
			"figures": fmt.Sprintf("%d-%d", w, r), "wickets": strconv.Itoa(w), "runs": strconv.Itoa(r),
			"overs": str(b["overs"]), "maidens": str(b["maidens"]), "economy": econ,
			"detail": strings.Join(nonEmpty(str(b["overs"])+" overs", withUnit(str(b["maidens"]), "maiden", "maidens"),
				prefixed("Econ ", econ)), " · ")}
	}

	if len(bats) > 0 {
		top := bats[0]
		for _, b := range bats[1:] {
			if b.runs > top.runs || (b.runs == top.runs && b.balls < top.balls) {
				top = b
			}
		}
		d := batData(top)
		cards = append(cards, Card{Kind: "top_scorer", File: "02-top-scorer", Data: m.with(d),
			Player: d["name"], PlayerID: str(top.M["batsman_id"]), Ours: true, Title: "Top scorer: " + d["name"] + " " + d["runs"]})
	}
	if len(bowls) > 0 {
		best := bowls[0]
		for _, b := range bowls[1:] {
			if num(b["wickets"]) > num(best["wickets"]) ||
				(num(b["wickets"]) == num(best["wickets"]) && num(b["runs"]) < num(best["runs"])) {
				best = b
			}
		}
		if num(best["wickets"]) > 0 {
			d := bowlData(best)
			cards = append(cards, Card{Kind: "best_bowling", File: "03-best-bowling", Data: m.with(d),
				Player: d["name"], PlayerID: str(best["bowler_id"]), Ours: true, Title: "Best bowling: " + d["name"] + " " + d["figures"]})
		}
	}

	// Our fielders: catches (a caught and bowled is the bowler's catch), stumpings, run outs.
	type dis struct{ kind, batter string }
	field := map[string][]dis{}
	fieldID := map[string]string{}
	var order []string
	for _, in := range m.oppInn {
		for _, b := range list(in, "bat") {
			kind := map[string]string{"ct": "catch", "c": "catch", "caught": "catch", "st": "stumping",
				"stumped": "stumping", "run out": "run out", "ro": "run out"}[strings.ToLower(str(b["how_out"]))]
			f := str(b["fielder_name"])
			if kind == "" || unknownName(f) {
				continue
			}
			if _, ok := field[f]; !ok {
				order = append(order, f)
			}
			if id := str(b["fielder_id"]); id != "" {
				fieldID[f] = id
			} else if fieldID[f] == "" && f == str(b["bowler_name"]) {
				fieldID[f] = str(b["bowler_id"]) // a caught and bowled may name only the bowler
			}
			field[f] = append(field[f], dis{kind, str(b["batsman_name"])})
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return len(field[order[i]]) > len(field[order[j]]) })
	n := 0
	for _, f := range order {
		ds := field[f]
		if len(ds) < 2 {
			continue
		}
		n++
		counts := map[string]int{}
		var kinds, batters []string
		for _, x := range ds {
			if counts[x.kind] == 0 {
				kinds = append(kinds, x.kind)
			}
			counts[x.kind]++
			batters = append(batters, x.batter)
		}
		many := map[string]string{"catch": "catches", "stumping": "stumpings", "run out": "run outs"}
		var what []string
		for _, k := range kinds {
			what = append(what, plural(counts[k], k, many[k]))
		}
		label := strings.Join(what, " · ")
		if len(kinds) == 1 {
			label = many[kinds[0]]
		}
		first, last := NameParts(f)
		d := map[string]string{"name": f, "first_name": first, "last_name": last, "count": strconv.Itoa(len(ds)),
			"what": label, "what_full": strings.Join(what, ", "), "dismissed": strings.Join(batters, ", "),
			"dismissed_lines": strings.Join(batters, "\n")}
		cards = append(cards, Card{Kind: "fielding", File: fmt.Sprintf("04-fielding-%d", n), Data: m.with(d),
			Player: f, PlayerID: fieldID[f], Ours: true, Title: "In the field: " + f + ", " + strings.Join(what, ", ")})
	}

	// Milestones: our fifties and hundreds, and five-fors. (A hat-trick needs the ball by
	// ball, which PlayCricket's API doesn't give.)
	k := 0
	for _, b := range bats {
		var ms string
		switch {
		case b.runs >= 200:
			ms = "Double hundred"
		case b.runs >= 150:
			ms = "150"
		case b.runs >= 100:
			ms = "Hundred"
		case b.runs >= 50:
			ms = "Fifty"
		default:
			continue
		}
		k++
		d := batData(b)
		d["milestone"], d["figure"] = ms, d["runs"]
		cards = append(cards, Card{Kind: "milestone", File: fmt.Sprintf("05-milestone-%d", k), Data: m.with(d),
			Player: d["name"], PlayerID: str(b.M["batsman_id"]), Ours: true, Title: ms + ": " + d["name"] + " " + d["runs"]})
	}
	for _, b := range bowls {
		w := num(b["wickets"])
		if w < 5 {
			continue
		}
		k++
		d := bowlData(b)
		d["milestone"] = map[int]string{5: "Five-for", 6: "Six-for", 7: "Seven-for", 8: "Eight-for", 9: "Nine-for", 10: "All ten"}[min(w, 10)]
		d["figure"] = d["figures"]
		cards = append(cards, Card{Kind: "milestone", File: fmt.Sprintf("05-milestone-%d", k), Data: m.with(d),
			Player: d["name"], PlayerID: str(b["bowler_id"]), Ours: true, Title: d["milestone"] + ": " + d["name"] + " " + d["figures"]})
	}
	return cards
}

// Before makes the pre-match cards: the fixture, and our team sheet once PlayCricket has it.
func (m *Match) Before() []Card {
	cards := []Card{{Kind: "fixture", File: "01-fixture", Data: m.with(nil),
		Title: "Fixture: " + m.Common["our_team"] + " v " + m.Common["opp_team"]}}
	side := "away_team"
	if m.ourHome {
		side = "home_team"
	}
	var players []M
	for _, group := range list(m.d, "players") {
		if l, ok := group[side].([]any); ok {
			for _, v := range l {
				if p, ok := v.(map[string]any); ok {
					players = append(players, p)
				}
			}
		}
	}
	// The captain, then the keeper, then everyone else by surname (first name after).
	rank := func(p M) int {
		switch {
		case str(p["captain"]) == "true":
			return 0
		case str(p["wicket_keeper"]) == "true":
			return 1
		}
		return 2
	}
	sortKey := func(p M) string {
		ws := strings.Fields(strings.ToLower(str(p["player_name"])))
		if len(ws) == 0 {
			return ""
		}
		return ws[len(ws)-1] + " " + strings.Join(ws[:len(ws)-1], " ")
	}
	sort.SliceStable(players, func(i, j int) bool {
		if a, b := rank(players[i]), rank(players[j]); a != b {
			return a < b
		}
		return sortKey(players[i]) < sortKey(players[j])
	})
	d := map[string]string{}
	var lines []string
	var squad []Member
	n := 0
	for _, p := range players {
		name := str(p["player_name"])
		if unknownName(name) {
			continue
		}
		squad = append(squad, Member{Name: name, ID: str(p["player_id"])})
		n++
		label := name
		var marks []string
		if str(p["captain"]) == "true" {
			marks = append(marks, "c")
			d["captain"] = name
		}
		if str(p["wicket_keeper"]) == "true" {
			marks = append(marks, "wk")
			d["keeper"] = name
		}
		if len(marks) > 0 {
			label += " (" + strings.Join(marks, ", ") + ")"
		}
		d[fmt.Sprintf("player_%d", n)] = label
		lines = append(lines, label)
	}
	if n > 0 {
		d["players"] = strings.Join(lines, "\n")
		d["count"] = strconv.Itoa(n)
		cards = append(cards, Card{Kind: "teamsheet", File: "02-team-sheet", Data: m.with(d), Squad: squad,
			Ours: true, Title: fmt.Sprintf("Team sheet: %d players", n)})
	}
	return cards
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

func withUnit(n, one, many string) string {
	if strings.TrimSpace(n) == "" {
		return ""
	}
	if n == "1" {
		return "1 " + one
	}
	return n + " " + many
}

func prefixed(p, v string) string {
	if v == "" {
		return ""
	}
	return p + v
}

// PosterTime is PlayCricket's "13:30" as a poster says it, "1.30pm" (12:00 is "12pm"),
// or what PlayCricket gave when it isn't a time.
func PosterTime(t string) string {
	p, err := time.Parse("15:04", strings.TrimSpace(t))
	if err != nil {
		return t
	}
	return strings.Replace(p.Format("3.04pm"), ".00", "", 1)
}
