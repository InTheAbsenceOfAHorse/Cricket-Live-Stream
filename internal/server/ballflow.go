package server

// How each innings went, ball by ball, for the match report: the score at each stage, the
// biggest overs, when the sixes were hit, wickets that fell together, the slowest stretch,
// and (when the balls say who faced them) who scored the big overs and how quickly the
// fifties came. PlayCricket's API has no ball by ball, so it comes from one of two places:
//
//   - NV Play's own match file (crifile.go), which names every ball's batter and bowler by
//     their PlayCricket ID. The best there is: exact, and it doesn't need the app to have
//     been running.
//   - Failing that, the balls table the live feed filled (LogBallData). Never its batter
//     column: that's whoever was batter1 at the over's last write, not who faced each ball
//     (CLAUDE.md, "Post-match facts"), so these balls carry no batter.

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type flowBall struct {
	innings, over, ball int // over is 0-based
	bowler, outcome     string
	runs                int // everything off the ball, extras too
	wicket, legal       bool
	cumRuns, cumWkts    int
	batter              string // who faced it; "" when the source can't say
	batRuns             int    // off the bat
	faced               bool   // counts as a ball faced (not a wide)
}

type flowOver struct {
	n            int // 1-based, as people count them
	runs, wkts   int
	fours, sixes int
	legal        int
	bowler       string
	endRuns      int
	endWkts      int
	scorers      map[string]int
}

// matchFlowBalls is the deliveries the live feed logged, in order, with no batter. Never raises.
func matchFlowBalls(matchID string) []flowBall {
	var out []flowBall
	withDB(func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT innings,over,ball,COALESCE(bowler,''),COALESCE(outcome,''),COALESCE(runs,0),"+
			"COALESCE(is_wicket,0),COALESCE(legal,0),COALESCE(cum_runs,0),COALESCE(cum_wkts,0) FROM balls "+
			"WHERE match_id=? ORDER BY innings,over,ball", matchID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b flowBall
			var w, l int
			if rows.Scan(&b.innings, &b.over, &b.ball, &b.bowler, &b.outcome, &b.runs, &w, &l, &b.cumRuns, &b.cumWkts) == nil {
				b.wicket, b.legal = w != 0, l != 0
				out = append(out, b)
			}
		}
		return rows.Err()
	})
	return out
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// matchFlow is the report's "how it went" lines for a match: from NV Play's match file
// when there is one for it (team names from the file), else from the live feed's balls
// table (team names from teams, by innings number). nil with no ball by ball. source says
// which: "NV Play's match file", "the live feed" or "". In a junior match (junior) the file's
// full names become the labels the stream showed ("Patrick E"); the balls table already
// holds them. Never raises.
func matchFlow(matchID string, teams map[int]string, junior bool) (lines []string, source string) {
	if cri := findCRI(matchID); cri != nil {
		balls := cri.Balls
		if junior {
			var known []string
			for n := range cri.Players {
				known = append(known, n)
			}
			label := juniorLabeller(matchID, known)
			balls = make([]flowBall, len(cri.Balls))
			for i, b := range cri.Balls {
				b.batter, b.bowler = label(b.batter), label(b.bowler)
				balls[i] = b
			}
		}
		if lines = matchFlowFrom(balls, cri.Teams, "NV Play's match file"); len(lines) > 0 {
			return lines, "NV Play's match file"
		}
	}
	if lines = matchFlowFrom(matchFlowBalls(matchID), teams, "the live feed"); len(lines) > 0 {
		return lines, "the live feed"
	}
	return nil, ""
}

// matchFlowFrom is the lines for these balls, in order. Never raises.
func matchFlowFrom(balls []flowBall, teams map[int]string, source string) (lines []string) {
	defer func() {
		if recover() != nil {
			lines = nil
		}
	}()
	byInnings := map[int][]flowOver{}
	var order []int
	type tally struct{ runs, faced int }
	running := map[[2]any]*tally{} // innings, batter
	landmarks := map[int][]string{}
	for _, b := range balls {
		overs := byInnings[b.innings]
		if overs == nil {
			order = append(order, b.innings)
		}
		if len(overs) == 0 || overs[len(overs)-1].n != b.over+1 {
			overs = append(overs, flowOver{n: b.over + 1, scorers: map[string]int{}})
		}
		o := &overs[len(overs)-1]
		o.runs += b.runs
		if b.wicket {
			o.wkts++
		}
		if b.legal {
			o.legal++
		}
		switch b.outcome {
		case "4":
			o.fours++
		case "6":
			o.sixes++
		}
		if o.bowler == "" && trim(b.bowler) != "" && !blankName(b.bowler) {
			o.bowler = trim(b.bowler) // the over's first ball: the live feed's bowler hasn't rotated yet
		}
		o.endRuns, o.endWkts = b.cumRuns, b.cumWkts
		if b.batter != "" {
			if b.batRuns > 0 {
				o.scorers[b.batter] += b.batRuns
			}
			k := [2]any{b.innings, b.batter}
			t := running[k]
			if t == nil {
				t = &tally{}
				running[k] = t
			}
			before := t.runs
			t.runs += b.batRuns
			if b.faced {
				t.faced++
			}
			for _, mark := range []int{50, 100, 150, 200} {
				if before < mark && t.runs >= mark {
					landmarks[b.innings] = append(landmarks[b.innings], fmt.Sprintf("%s reached %d off %d balls, in the %s over",
						b.batter, mark, t.faced, ordinal(b.over+1)))
				}
			}
		}
		byInnings[b.innings] = overs
	}
	sort.Ints(order)
	for _, inn := range order {
		overs := byInnings[inn]
		if len(overs) < 3 {
			continue // a few balls aren't a story
		}
		team := teams[inn]
		if team == "" {
			team = "Innings " + fmt.Sprint(inn)
		}
		span := overs[len(overs)-1].n - overs[0].n + 1
		head := fmt.Sprintf("%s's innings, ball by ball from %s (overs %d-%d", team, source, overs[0].n, overs[len(overs)-1].n)
		if len(overs) < span {
			head += fmt.Sprintf("; %d of them not logged", span-len(overs))
		}
		lines = append(lines, head+"):")

		// The score at each stage: tens of overs in a long match, fives in a short one.
		step := 10
		if last := overs[len(overs)-1].n; last <= 25 {
			step = 5
		}
		var stages []string
		prevRuns, prevWkts, from := 0, 0, 1
		for i, o := range overs {
			if o.n%step == 0 || i == len(overs)-1 {
				stages = append(stages, fmt.Sprintf("overs %d-%d: %d runs, %s (%d-%d)", from, o.n,
					o.endRuns-prevRuns, countOf(o.endWkts-prevWkts, "wicket", "wickets"), o.endRuns, o.endWkts))
				prevRuns, prevWkts, from = o.endRuns, o.endWkts, o.n+1
			}
		}
		lines = append(lines, "  By stage: "+strings.Join(stages, "; "))

		// The biggest overs, who bowled them and who scored them.
		big := append([]flowOver(nil), overs...)
		sort.SliceStable(big, func(i, j int) bool { return big[i].runs > big[j].runs })
		var bigs []string
		for _, o := range big {
			if len(bigs) == 3 || o.runs < 12 {
				break
			}
			s := fmt.Sprintf("%d off the %s over", o.runs, ordinal(o.n))
			var who []string
			if o.bowler != "" {
				who = append(who, "bowled by "+o.bowler)
			}
			if len(o.scorers) > 0 {
				names := make([]string, 0, len(o.scorers))
				for n := range o.scorers {
					names = append(names, n)
				}
				sort.Slice(names, func(i, j int) bool {
					if o.scorers[names[i]] != o.scorers[names[j]] {
						return o.scorers[names[i]] > o.scorers[names[j]]
					}
					return names[i] < names[j]
				})
				var bits []string
				for _, n := range names {
					bits = append(bits, fmt.Sprintf("%s %d", n, o.scorers[n]))
				}
				who = append(who, strings.Join(bits, ", ")+" off the bat")
			}
			if len(who) > 0 {
				s += " (" + strings.Join(who, "; ") + ")"
			}
			bigs = append(bigs, s)
		}
		if len(bigs) > 0 {
			lines = append(lines, "  Biggest overs: "+strings.Join(bigs, "; "))
		}

		// Boundaries, and when the sixes came.
		fours, sixes, maidens := 0, 0, 0
		var sixOvers []string
		for _, o := range overs {
			fours += o.fours
			sixes += o.sixes
			if o.sixes > 0 {
				s := ordinal(o.n) + " over"
				if o.sixes > 1 {
					s += fmt.Sprintf(" (x%d)", o.sixes)
				}
				sixOvers = append(sixOvers, s)
			}
			if o.runs == 0 && o.legal >= 6 {
				maidens++
			}
		}
		b := fmt.Sprintf("  Boundaries: %s and %s", countOf(fours, "four", "fours"), countOf(sixes, "six", "sixes"))
		if len(sixOvers) > 0 && len(sixOvers) <= 8 {
			b += ", sixes in the " + strings.Join(sixOvers, ", ")
		}
		if maidens > 0 {
			b += "; " + countOf(maidens, "maiden", "maidens")
		}
		lines = append(lines, b)
		if l := landmarks[inn]; len(l) > 0 {
			lines = append(lines, "  Landmarks: "+strings.Join(l, "; "))
		}

		// Wickets that fell together: three or more within five overs.
		for i := 0; i < len(overs); i++ {
			w, r := 0, 0
			j := i
			for ; j < len(overs) && overs[j].n < overs[i].n+5; j++ {
				w += overs[j].wkts
				r += overs[j].runs
			}
			if w >= 3 && overs[i].wkts > 0 {
				lines = append(lines, fmt.Sprintf("  Wickets together: %s for %d runs in overs %d-%d",
					countOf(w, "wicket", "wickets"), r, overs[i].n, overs[j-1].n))
				i = j - 1
			}
		}

		// The slowest stretch: ten overs (five in a short match) with the fewest runs.
		if len(overs) >= 2*step {
			best, at := -1, 0
			for i := 0; i+step <= len(overs); i++ {
				if overs[i+step-1].n-overs[i].n != step-1 {
					continue // a stretch with overs missing would read slow
				}
				r := 0
				for _, o := range overs[i : i+step] {
					r += o.runs
				}
				if best < 0 || r < best {
					best, at = r, i
				}
			}
			if best >= 0 {
				lines = append(lines, fmt.Sprintf("  Slowest stretch: %d runs in overs %d-%d", best, overs[at].n, overs[at+step-1].n))
			}
		}
	}
	return lines
}
