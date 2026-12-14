package server

// Who scored the runs, ball by ball. The scorer's feed gives each batter at the crease his
// own runs and balls faced on every write, so a batter's tally after his nth ball is a fact
// that needs no striker flag and survives the ends swapping at the over: batter_balls keeps
// it, one row per ball he faced (match, innings, batter, ball_no), with the over it was in.
// His runs off one ball are the step from the row before. A ball between two polls only
// merges two rows; it can't move runs to the wrong man. The balls table can't say this
// (its batter column is whoever was batter1 at the over's last write).

import (
	"database/sql"
	"fmt"
	"sort"
)

// LogBatterBalls notes the batters' tallies on a /live frame. Never raises: a logging
// error must never touch the stream.
func LogBatterBalls(state M) {
	defer func() { recover() }()
	innings := gi(state, "innings", 1)
	if innings == 0 {
		innings = 1
	}
	total := oversToBalls(state["overs"])
	over := total / 6 // 0-based, as the balls table counts
	if total > 0 && total%6 == 0 {
		over-- // a write on a whole number of overs is the finished over's last ball
	}
	mid, ts := CurrentMatchID(), nowISO()
	withDB(func(tx *sql.Tx) error {
		for _, k := range []string{"batter1", "batter2"} {
			b := gm(state, k)
			name := trim(gs(b, "name", ""))
			balls, runs := gi(b, "balls", 0), gi(b, "runs", 0)
			if blankName(name) || balls <= 0 {
				continue
			}
			// The scorer took a ball back: forget the ones that never happened.
			if _, err := tx.Exec("DELETE FROM batter_balls WHERE match_id=? AND innings=? AND batter=? AND ball_no>?",
				mid, innings, name, balls); err != nil {
				return err
			}
			// The over is the one he first stood on that tally in; the runs follow a correction.
			if _, err := tx.Exec("INSERT INTO batter_balls (match_id,innings,batter,ball_no,runs,over,ts) "+
				"VALUES (?,?,?,?,?,?,?) ON CONFLICT(match_id,innings,batter,ball_no) DO UPDATE SET runs=excluded.runs",
				mid, innings, name, balls, runs, over, ts); err != nil {
				return err
			}
		}
		return nil
	})
}

type batterBall struct {
	innings     int
	batter      string
	ballNo      int
	runs, delta int
	over        int // 0-based
}

// batterBallsFor is the match's batter tallies with each one's runs off it (delta), in
// order of the batter's balls. Never raises.
func batterBallsFor(matchID string) []batterBall {
	var out []batterBall
	withDB(func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT innings,batter,ball_no,runs,over FROM batter_balls WHERE match_id=? "+
			"ORDER BY innings,batter,ball_no", matchID)
		if err != nil {
			return err
		}
		defer rows.Close()
		prev := map[[2]any]int{}
		for rows.Next() {
			var b batterBall
			if rows.Scan(&b.innings, &b.batter, &b.ballNo, &b.runs, &b.over) != nil {
				continue
			}
			k := [2]any{b.innings, b.batter}
			b.delta = b.runs - prev[k]
			prev[k] = b.runs
			out = append(out, b)
		}
		return rows.Err()
	})
	return out
}

// overScorers is who scored the runs in each over, by innings and 0-based over:
// [[name, runs], ...], most first.
func overScorers(bb []batterBall) map[[2]int][][2]any {
	sums := map[[2]int]map[string]int{}
	for _, b := range bb {
		if b.delta <= 0 {
			continue
		}
		k := [2]int{b.innings, b.over}
		if sums[k] == nil {
			sums[k] = map[string]int{}
		}
		sums[k][b.batter] += b.delta
	}
	out := map[[2]int][][2]any{}
	for k, m := range sums {
		var list [][2]any
		for n, r := range m {
			list = append(list, [2]any{n, r})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i][1].(int) != list[j][1].(int) {
				return list[i][1].(int) > list[j][1].(int)
			}
			return list[i][0].(string) < list[j][0].(string)
		})
		out[k] = list
	}
	return out
}

// batterLandmarks are each innings' fifties and hundreds, in the order they came: who, off
// how many balls, in which over (1-based).
func batterLandmarks(bb []batterBall) map[int][]string {
	type mark struct {
		over, ballNo int
		text         string
	}
	marks := map[int][]mark{}
	reached := map[[3]any]bool{}
	for _, b := range bb {
		for _, m := range []int{50, 100, 150, 200} {
			k := [3]any{b.innings, b.batter, m}
			if b.runs >= m && !reached[k] {
				reached[k] = true
				word := map[int]string{50: "50", 100: "100", 150: "150", 200: "200"}[m]
				marks[b.innings] = append(marks[b.innings], mark{b.over, b.ballNo,
					fmt.Sprintf("%s reached %s off %d balls, in the %s over", b.batter, word, b.ballNo, ordinal(b.over+1))})
			}
		}
	}
	out := map[int][]string{}
	for inn, ms := range marks {
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].over < ms[j].over })
		for _, m := range ms {
			out[inn] = append(out[inn], m.text)
		}
	}
	return out
}
