package server

import (
	"strings"
	"testing"
)

// A 20-over innings: steady start, a 22-run over with two sixes, a collapse, a missing over.
func TestMatchFlowTellsHowTheInningsWent(t *testing.T) {
	sandbox(t, "")
	mid := CurrentMatchID()
	cum, wk := 0, 0
	add := func(over, ball int, bowler, outcome string, runs int, wicket bool) {
		cum += runs
		if wicket {
			wk++
		}
		withDBExec(t, "INSERT INTO balls (match_id,innings,over,ball,batting_team,batter,non_striker,bowler,"+
			"outcome,runs,extra,is_wicket,legal,cum_runs,cum_wkts,ts) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			mid, 1, over, ball, "Home CC", "X", "Y", bowler, outcome, runs, nil, wicket, 1, cum, wk, "")
	}
	for over := 0; over < 20; over++ {
		if over == 12 {
			continue // the server was restarting
		}
		bowler := []string{"Patel", "Khan"}[over%2]
		for b := 1; b <= 6; b++ {
			switch {
			case over == 7 && b <= 2:
				add(over, b, bowler, "6", 6, false)
			case over == 7:
				add(over, b, bowler, "2", 2, false)
			case over >= 15 && over <= 17 && b == 3:
				add(over, b, bowler, "W", 0, true)
			case over == 3:
				add(over, b, bowler, "dot", 0, false) // a maiden
			case b == 6 && over%4 == 0:
				add(over, b, bowler, "4", 4, false)
			default:
				add(over, b, bowler, "1", 1, false)
			}
		}
	}
	lines, source := matchFlow(mid, map[int]string{1: "Home CC"}, false)
	if source != "the live feed" {
		t.Errorf("source %q", source)
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{
		"Home CC's innings, ball by ball from the live feed (overs 1-20; 1 of them not logged):",
		"By stage: overs 1-5: 30 runs, 0 wickets (30-0); overs 6-10: 47 runs, 0 wickets (77-0)",
		"Biggest overs: 20 off the 8th over (bowled by Khan)",
		"Boundaries: 4 fours and 2 sixes, sixes in the 8th over (x2); 1 maiden",
		"Wickets together: 3 wickets for 30 runs in overs 16-20",
		"Slowest stretch: 27 runs in overs 2-6",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, " X") {
		t.Error("the balls table's batter column is never used")
	}
	// No ball by ball, no lines.
	if l, source := matchFlow("nothing", nil, false); len(l) != 0 || source != "" {
		t.Errorf("%v %q", l, source)
	}
}

// The match report is given the ball by ball's story, under the innings' own team name.
func TestReportGetsTheBallByBall(t *testing.T) {
	sandbox(t, "")
	LogLiveFigures(frame(31, 1, 5.1, bt{"Brown", 0, 0}, bt{"Jones", 5, 11}, quick0))
	mid := CurrentMatchID()
	for over := 0; over < 5; over++ {
		for b := 1; b <= 6; b++ {
			withDBExec(t, "INSERT INTO balls (match_id,innings,over,ball,bowler,outcome,runs,is_wicket,legal,cum_runs,cum_wkts)"+
				" VALUES (?,?,?,?,?,?,?,?,?,?,?)", mid, 1, over, b, "Patel", "1", 1, 0, 1, over*6+b, 0)
		}
	}
	summary, _ := buildMatchSummary(LoadState())
	if !strings.Contains(summary, "Home CC's innings, ball by ball from the live feed (overs 1-5):") ||
		!strings.Contains(summary, "By stage: overs 1-5: 30 runs, 0 wickets (30-0)") {
		t.Errorf("no ball by ball in:\n%s", summary)
	}
}
