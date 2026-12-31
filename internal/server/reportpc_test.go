package server

import (
	"context"
	"strings"
	"testing"

	"cricketstream/internal/ai"
)

// A match with toss, points and fall of wickets, on top of the graphics tests' match.
func reportMatch(junior bool) M {
	det := graphicsMatch(junior)
	md := firstDetail(det)
	md["toss"] = "Rival CC - 1st XI won the toss and elected to bat"
	md["result_description"] = "Home CC - 1st XI - Won"
	md["points"] = []any{M{"team_id": 10, "game_points": "25", "bonus_points_together": "0.0", "penalty_points": "0.0"},
		M{"team_id": 20, "game_points": "0", "bonus_points_together": "5.0", "penalty_points": "0.0"}}
	inns := gl(md, "innings")
	inns[0].(M)["fow"] = []any{M{"runs": "60", "wickets": 1, "batsman_out_name": "Ray Two"},
		M{"runs": "150", "wickets": 10, "batsman_out_name": "Ray One"}}
	inns[0].(M)["total_extras"] = "12"
	inns[1].(M)["fow"] = []any{M{"runs": "20", "wickets": 1, "batsman_out_name": "Al Pha"},
		M{"runs": "74", "wickets": 2, "batsman_out_name": "Bo Bee"}}
	return det
}

func TestPlayCricketReportFacts(t *testing.T) {
	sandbox(t, "")
	summary, ours, _, err := pcMatchSummary(reportMatch(false), "100")
	if err != nil {
		t.Fatal(err)
	}
	if ours != "Home CC" {
		t.Errorf("ours: %q", ours)
	}
	for _, want := range []string{
		"Match: Home CC v Rival CC (Premier Division)",
		"We are Home CC: this report is for our club's website.",
		"Date: Saturday 27 June 2026", "Ground: The Rec", "Overs per side: 40",
		"Toss: Rival CC - 1st XI won the toss and elected to bat",
		"Result: Home CC - 1st XI - Won", "Points: Home CC 25, Rival CC 5",
		"Innings 1: Rival CC 150 for 10 (38.0 overs; extras 12)",
		"  Ray One 40 (50 balls, 1x4), c Jo Smith b ",
		"Home CC's bowling (overs-maidens-runs-wickets): Sam Hatton 8.0-1-22-5",
		"Fall of wickets: 60-1 (Ray Two), 150-10 (Ray One)",
		"Partnerships: first wicket 60, 10th wicket 90",
		"Innings 2: Home CC 151 for 2 (30.1 overs",
		"  Jo Smith 77 (80 balls, 1x4), not out",
		"Partnerships: first wicket 20, 2nd wicket 54, 3rd wicket 77 unbroken",
		"There is no ball by ball for this match",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in:\n%s", want, summary)
		}
	}
	// A junior match is written with the stream's labels: first name and initial, no surname.
	jr, _, _, err := pcMatchSummary(reportMatch(true), "100")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{juniorReportNote, "  Jo S 77 (80 balls, 1x4), not out", "  Ray O 40 (50 balls, 1x4), c Jo S b ",
		"Home CC's bowling (overs-maidens-runs-wickets): Sam H 8.0-1-22-5", "150-10 (Ray O)"} {
		if !strings.Contains(jr, want) {
			t.Errorf("junior: missing %q in:\n%s", want, jr)
		}
	}
	for _, surname := range []string{"Smith", "Hatton", "Other", "One", "Two"} {
		if strings.Contains(jr, surname) {
			t.Errorf("junior: %q in:\n%s", surname, jr)
		}
	}
	// Not our match.
	if _, _, _, err := pcMatchSummary(reportMatch(false), "999"); err == nil {
		t.Error("not our match")
	}
}

// The app streamed this match: its ball by ball goes in, under PlayCricket's match ID.
func TestPlayCricketReportAddsTheBallByBall(t *testing.T) {
	sandbox(t, "")
	cum := 0
	for over := 0; over < 4; over++ {
		for b := 1; b <= 6; b++ {
			cum++
			withDBExec(t, "INSERT INTO balls (match_id,innings,over,ball,bowler,outcome,runs,is_wicket,legal,cum_runs,cum_wkts)"+
				" VALUES (?,?,?,?,?,?,?,?,?,?,?)", "7000001", 1, over, b, "Sam Hatton", "1", 1, 0, 1, cum, 0)
		}
	}
	summary, _, source, err := pcMatchSummary(reportMatch(false), "100")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "Rival CC's innings, ball by ball from the live feed (overs 1-4):") ||
		strings.Contains(summary, "There is no ball by ball") || source != "the live feed" {
		t.Errorf("no ball by ball in:\n%s", summary)
	}
}

// The panel's report button with a PlayCricket link.
func TestReportFromAPlayCricketLink(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"anthropic_api_key": "sk-test", "playcricket_api_key": "KEY", "home_club_id": "100"})
	var asked string
	stubMatchDetail(t, reportMatch(false), &asked)
	var prompt string
	saved := ai.Ask
	t.Cleanup(func() { ai.Ask = saved })
	ai.Ask = func(_ context.Context, r ai.Request) (string, error) { prompt = r.Prompt; return " A fine win. ", nil }
	_, d := s.postJSON("/report/generate", M{"match": "https://example.play-cricket.com/website/results/7000001"})
	if d["ok"] != true || d["text"] != "A fine win." || d["ball_by_ball"] != "" {
		t.Fatalf("%v", d)
	}
	if !strings.Contains(asked, "match_id=7000001") || !strings.Contains(prompt, "Home CC's club website") ||
		!strings.Contains(prompt, reportNoSources) ||
		!strings.Contains(prompt, "Points: Home CC 25, Rival CC 5") {
		t.Errorf("asked %q, prompt:\n%s", asked, prompt)
	}
	// The social post is told the same.
	_, d = s.postJSON("/report/generate?type=social", M{"match": "7000001"})
	if d["ok"] != true || !strings.Contains(prompt, "Post:") || !strings.Contains(prompt, reportNoSources) {
		t.Errorf("social post prompt:\n%s", prompt)
	}
}

func TestReportFromABadLink(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"anthropic_api_key": "sk-test", "playcricket_api_key": "KEY", "home_club_id": "100"})
	noModel(t)
	_, d := s.postJSON("/report/generate?type=social", M{"match": "not a match"})
	if d["ok"] != false || !strings.Contains(gs(d, "error", ""), "isn't a PlayCricket match") {
		t.Errorf("%v", d)
	}
}
