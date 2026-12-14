package server

import (
	"strings"
	"testing"
)

func pairFrame(overs float64, b1 string, r1, f1 int, b2 string, r2, f2 int) M {
	return M{"innings": 1, "score": r1 + r2, "wickets": 0, "overs": overs,
		"batter1": M{"name": b1, "runs": r1, "balls": f1}, "batter2": M{"name": b2, "runs": r2, "balls": f2}}
}

// Each batter's own tally after every ball he faced: the runs land on the right man
// whichever end he's at, a missed poll only merges two balls, and an undone ball goes.
func TestBatterBallsFollowEachBatter(t *testing.T) {
	sandbox(t, "")
	for _, f := range []M{
		pairFrame(0.1, "McKegg", 4, 1, "Blyth", 0, 0),
		pairFrame(0.1, "McKegg", 4, 1, "Blyth", 0, 0), // the same write polled twice
		pairFrame(0.2, "McKegg", 5, 2, "Blyth", 0, 0),
		pairFrame(0.3, "Blyth", 0, 1, "McKegg", 5, 2),  // NV Play swapped them round
		pairFrame(0.5, "Blyth", 1, 2, "McKegg", 11, 3), // a poll missed: Blyth 1, McKegg 6
		pairFrame(1.0, "McKegg", 11, 3, "Blyth", 2, 3), // the over's last ball, on a whole number
		pairFrame(1.1, "McKegg", 15, 4, "Blyth", 2, 3),
		pairFrame(1.0, "McKegg", 11, 3, "Blyth", 2, 3), // the scorer took it back
	} {
		LogBatterBalls(f)
	}
	got := map[string][]int{}
	for _, b := range batterBallsFor(CurrentMatchID()) {
		got[b.batter] = append(got[b.batter], b.ballNo, b.delta, b.over)
	}
	eqv(t, got["McKegg"], []int{1, 4, 0, 2, 1, 0, 3, 6, 0})
	eqv(t, got["Blyth"], []int{1, 0, 0, 2, 1, 0, 3, 1, 0})
}

func TestBigOversNameWhoScoredThem(t *testing.T) {
	sandbox(t, "")
	mid := CurrentMatchID()
	cum := 0
	mck, bal, mckB, balB := 0, 0, 0, 0
	for over := 0; over < 12; over++ {
		for b := 1; b <= 6; b++ {
			runs := 1
			if over == 9 {
				runs = []int{6, 6, 4, 1, 1, 0}[b-1]
			}
			cum += runs
			withDBExec(t, "INSERT INTO balls (match_id,innings,over,ball,bowler,outcome,runs,is_wicket,legal,cum_runs,cum_wkts)"+
				" VALUES (?,?,?,?,?,?,?,?,?,?,?)", mid, 1, over, b, "Chirwa", map[int]string{6: "6", 4: "4"}[runs], runs, 0, 1, cum, 0)
			// McKegg faces the 10th over's first four balls, Baldwin the rest.
			if over == 9 && b > 4 || over != 9 && b%2 == 0 {
				bal += runs
				balB++
			} else {
				mck += runs
				mckB++
			}
			LogBatterBalls(M{"innings": 1, "score": cum, "overs": float64(over) + float64(b%6)/10 + float64(b/6),
				"batter1": M{"name": "McKegg", "runs": mck, "balls": mckB}, "batter2": M{"name": "Baldwin", "runs": bal, "balls": balB}})
		}
	}
	got := strings.Join(matchFlow(mid, map[int]string{1: "Old Buckenham CC"}), "\n")
	for _, want := range []string{
		"Biggest overs: 18 off the 10th over (bowled by Chirwa; McKegg 17, Baldwin 1 off the bat)",
		"Landmarks: McKegg reached 50 off 37 balls, in the 12th over",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
