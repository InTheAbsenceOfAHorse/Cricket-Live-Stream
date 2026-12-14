package server

// A match report for any of the club's matches, from PlayCricket's scorecard: the full
// names, every batting and bowling figure, the toss, the result and the points, with the
// partnerships worked out from the fall of wickets. With NV Play's match file for it, or if
// the app streamed it, the ball by ball (ballflow.go) is added: how each innings went.
// NV Play's match file (crifile.go) gives the best of it: every ball's batter by PlayCricket ID.
// The After the match tab's report button takes the match's link; blank keeps the old
// report of the match being streamed (buildMatchSummary).

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"cricketstream/internal/matchgraphics"
)

// fetchPCMatch is the match_detail for a PlayCricket link or match ID (today's match when
// in is blank), or a message for the panel and its status code.
func fetchPCMatch(in string) (det M, id string, msg string, code int) {
	st := LoadState()
	key := trim(gs(st, "playcricket_api_key", ""))
	if key == "" {
		return nil, "", "Add the club's PlayCricket API key first (Setup).", 400
	}
	if trim(gs(st, "home_club_id", "")) == "" {
		return nil, "", "Add the club's PlayCricket ID first (Setup).", 400
	}
	if in = trim(in); in != "" {
		for _, re := range []*regexp.Regexp{pcIDInPath, pcIDAny} {
			if m := re.FindStringSubmatch(in); m != nil {
				id = m[1]
				break
			}
		}
		if id == "" {
			return nil, "", "That isn't a PlayCricket match link or match ID.", 400
		}
	} else if id = trim(gs(st, "pc_match_id", "")); id == "" {
		return nil, "", "No match today yet: paste the match's PlayCricket link (or Fetch today's match on Match day).", 400
	}
	det, err := pcGetJSON(fmt.Sprintf("https://play-cricket.com/api/v2/match_detail.json?api_token=%s&match_id=%s", key, id), 20*time.Second)
	if err != nil {
		return nil, id, "PlayCricket didn't answer: " + err.Error(), 502
	}
	return det, id, "", 0
}

// pcHowOut is a dismissal the way a scorecard prints it.
func pcHowOut(b M) string {
	f, w := trim(gs(b, "fielder_name", "")), trim(gs(b, "bowler_name", ""))
	switch how := strings.ToLower(trim(gs(b, "how_out", ""))); how {
	case "ct", "c", "caught":
		if f == "" || f == w {
			return "c & b " + w
		}
		return "c " + f + " b " + w
	case "b", "bowled":
		return "b " + w
	case "lbw":
		return "lbw b " + w
	case "st", "stumped":
		return "st " + f + " b " + w
	case "run out", "ro":
		if f != "" && !strings.EqualFold(f, "unsure") {
			return "run out (" + f + ")"
		}
		return "run out"
	case "not out", "no":
		return "not out"
	default:
		return how
	}
}

// pcMatchSummary is the facts for the report, from one PlayCricket scorecard: which side is
// ours, the scorecard in words, and the ball by ball if the app has it (matchID). ok is
// false with a reason for a match that can't have one.
func pcMatchSummary(det M, club string) (summary, ours string, err error) {
	m, err := matchgraphics.ReadMatch(det, club, LooksJunior)
	if err != nil {
		return "", "", err
	}
	if m.Junior {
		return "", "", fmt.Errorf("this is an age-group match: match reports aren't written about named children")
	}
	if !m.Played {
		return "", "", fmt.Errorf("PlayCricket doesn't have this match's scorecard yet; try again once the scorer has finished")
	}
	md := firstDetail(det)
	c := m.Common
	ours = c["our_team"]
	clubOf := map[string]string{ // team id -> club name
		anyStr(md, "home_team_id", ""): c["home_team"],
		anyStr(md, "away_team_id", ""): c["away_team"],
	}
	head := fmt.Sprintf("Match: %s v %s", c["home_team"], c["away_team"])
	var about []string
	for _, x := range []string{c["competition"], c["league"]} {
		if x != "" {
			about = append(about, x)
		}
	}
	if len(about) > 0 {
		head += " (" + strings.Join(about, ", ") + ")"
	}
	lines := []string{head,
		fmt.Sprintf("We are %s: this report is for our club's website.", ours),
		"Date: " + c["date"]}
	if c["ground"] != "" {
		lines = append(lines, "Ground: "+c["ground"])
	}
	if c["overs_limit"] != "" {
		lines = append(lines, "Overs per side: "+c["overs_limit"])
	}
	if c["toss"] != "" {
		lines = append(lines, "Toss: "+c["toss"])
	}
	if r := trim(gs(md, "result_description", "")); r != "" {
		lines = append(lines, "Result: "+r)
	}
	var pts []string
	for _, x := range gl(md, "points") {
		p, _ := x.(map[string]any)
		total := pcParseFloat(p["game_points"]) + pcParseFloat(p["bonus_points_together"]) - pcParseFloat(p["penalty_points"])
		if name := clubOf[anyStr(p, "team_id", "")]; name != "" {
			pts = append(pts, fmt.Sprintf("%s %s", name, strings.TrimSuffix(fmt.Sprintf("%.1f", total), ".0")))
		}
	}
	if len(pts) > 0 {
		lines = append(lines, "Points: "+strings.Join(pts, ", "))
	}

	teams := map[int]string{}
	for i, x := range gl(md, "innings") {
		in, _ := x.(map[string]any)
		team := clubOf[anyStr(in, "team_batting_id", "")]
		if team == "" {
			team = gs(in, "team_batting_name", "?")
		}
		teams[i+1] = team
		total := anyStr(in, "runs", "0")
		wk := anyStr(in, "wickets", "0")
		lines = append(lines, fmt.Sprintf("Innings %d: %s %s for %s (%s overs; extras %s)", i+1, team, total,
			wk, anyStr(in, "overs", "?"), anyStr(in, "total_extras", "0")))
		var bat, dnb []string
		for _, rb := range gl(in, "bat") {
			b, _ := rb.(map[string]any)
			name := trim(gs(b, "batsman_name", ""))
			if name == "" || strings.EqualFold(name, "unsure") {
				continue
			}
			how := strings.ToLower(trim(gs(b, "how_out", "")))
			if how == "" || how == "did not bat" || how == "dnb" {
				dnb = append(dnb, name)
				continue
			}
			s := fmt.Sprintf("  %s %s", name, anyStr(b, "runs", "0"))
			var det []string
			if v := anyStr(b, "balls", ""); v != "" && v != "0" {
				det = append(det, v+" balls")
			}
			if v := anyStr(b, "fours", ""); v != "" && v != "0" {
				det = append(det, v+"x4")
			}
			if v := anyStr(b, "sixes", ""); v != "" && v != "0" {
				det = append(det, v+"x6")
			}
			if len(det) > 0 {
				s += " (" + strings.Join(det, ", ") + ")"
			}
			bat = append(bat, s+", "+pcHowOut(b))
		}
		lines = append(lines, "  Batting:")
		lines = append(lines, bat...)
		if len(dnb) > 0 {
			lines = append(lines, "  Did not bat: "+strings.Join(dnb, ", "))
		}
		var bowl []string
		for _, rw := range gl(in, "bowl") {
			w, _ := rw.(map[string]any)
			if name := trim(gs(w, "bowler_name", "")); name != "" {
				bowl = append(bowl, fmt.Sprintf("%s %s-%s-%s-%s", name, anyStr(w, "overs", "0"),
					anyStr(w, "maidens", "0"), anyStr(w, "runs", "0"), anyStr(w, "wickets", "0")))
			}
		}
		if len(bowl) > 0 {
			// PlayCricket files an innings' bowling under it: it's the FIELDING side's.
			fielding := ""
			for id, name := range clubOf {
				if id != anyStr(in, "team_batting_id", "") {
					fielding = name
				}
			}
			lines = append(lines, fmt.Sprintf("  %s's bowling (overs-maidens-runs-wickets): %s", fielding, strings.Join(bowl, "; ")))
		}
		// The fall of wickets, and the partnerships between them.
		var fow, parts []string
		prev := 0
		for _, rf := range gl(in, "fow") {
			f, _ := rf.(map[string]any)
			runs, w := pcParseIntOr0(f["runs"]), pcParseIntOr0(f["wickets"])
			out := trim(gs(f, "batsman_out_name", ""))
			fow = append(fow, fmt.Sprintf("%d-%d (%s)", runs, w, out))
			parts = append(parts, fmt.Sprintf("%s wicket %d", ordinal(w), runs-prev))
			prev = runs
		}
		if t := pcParseIntOr0(in["runs"]); len(fow) > 0 && t > prev && pcParseIntOr0(in["wickets"]) < 10 {
			parts = append(parts, fmt.Sprintf("%s wicket %d unbroken", ordinal(len(fow)+1), t-prev))
		} else if len(fow) == 0 && t > 0 {
			parts = append(parts, fmt.Sprintf("first wicket %d unbroken", t))
		}
		if len(fow) > 0 {
			lines = append(lines, "  Fall of wickets: "+strings.Join(fow, ", "))
		}
		if len(parts) > 0 {
			lines = append(lines, "  Partnerships: "+strings.Join(parts, ", "))
		}
	}
	if flow := matchFlow(m.ID, teams); len(flow) > 0 {
		lines = append(lines, flow...)
	} else {
		lines = append(lines, "There is no ball by ball for this match: say nothing about how the innings "+
			"unfolded beyond what the scorecard shows.")
	}
	return strings.Join(lines, "\n"), ours, nil
}

func pcParseFloat(v any) float64 {
	var f float64
	fmt.Sscan(strings.TrimSpace(anyStr(M{"v": v}, "v", "0")), &f)
	return f
}

// GeneratePCReport writes the AI match report ("report") or social post ("social") of a
// PlayCricket match. Swappable for tests.
var GeneratePCReport = func(reportType, match string) M {
	cfg := LoadState()
	key := anthropicKey(cfg)
	if key == "" {
		return M{"ok": false, "error": "No Anthropic API key set"}
	}
	det, _, msg, _ := fetchPCMatch(match)
	if msg != "" {
		return M{"ok": false, "error": msg}
	}
	summary, ours, err := pcMatchSummary(det, trim(gs(cfg, "home_club_id", "")))
	if err != nil {
		return M{"ok": false, "error": capitalise(err.Error()) + "."}
	}
	return writeMatchReport(reportType, summary, ours, key)
}
