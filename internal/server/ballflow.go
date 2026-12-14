package server

// How each innings went, from the ball by ball the scorer's feed gave us (the balls table,
// LogBallData). PlayCricket's API has no ball by ball, so this is the only place a match
// report can learn when the runs came and when the wickets fell: the score at each stage,
// the biggest overs, when the sixes were hit, a collapse.
//
// Only what the balls table holds firmly: runs, extras, wickets, the over and its bowler.
// Never its batter column: that's whoever was batter1 at the over's last write, not who
// faced each ball (CLAUDE.md, "Post-match facts"). Who scored the runs comes from
// batter_balls (batterballs.go), each batter's own tally after every ball he faced.

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type flowBall struct {
	innings, over, ball int
	bowler, outcome     string
	runs                int
	wicket, legal       bool
	cumRuns, cumWkts    int
}

type flowOver struct {
	n            int // 1-based, as people count them
	runs, wkts   int
	fours, sixes int
	legal        int
	bowler       string
	endRuns      int
	endWkts      int
}

// matchFlowBalls is the match's deliveries, in order. Never raises.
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

// matchFlow is the report's "how it went" lines for each innings (team names from the
// scorer's figures, by innings number), or nil with no ball by ball. Never raises.
func matchFlow(matchID string, teams map[int]string) (lines []string) {
	defer func() {
		if recover() != nil {
			lines = nil
		}
	}()
	byInnings := map[int][]flowOver{}
	var order []int
	for _, b := range matchFlowBalls(matchID) {
		overs := byInnings[b.innings]
		if overs == nil {
			order = append(order, b.innings)
		}
		if len(overs) == 0 || overs[len(overs)-1].n != b.over+1 {
			overs = append(overs, flowOver{n: b.over + 1})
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
		if trim(b.bowler) != "" && !blankName(b.bowler) {
			if o.bowler == "" {
				o.bowler = trim(b.bowler) // the over's first ball: the bowler hasn't rotated yet
			}
		}
		o.endRuns, o.endWkts = b.cumRuns, b.cumWkts
		byInnings[b.innings] = overs
	}
	sort.Ints(order)
	bb := batterBallsFor(matchID)
	scorers, landmarks := overScorers(bb), batterLandmarks(bb)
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
		head := fmt.Sprintf("%s's innings, from the ball by ball (overs %d-%d", team, overs[0].n, overs[len(overs)-1].n)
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

		// The biggest overs.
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
			if sc := scorers[[2]int{inn, o.n - 1}]; len(sc) > 0 {
				var bits []string
				for _, x := range sc {
					bits = append(bits, fmt.Sprintf("%s %d", x[0], x[1]))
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
