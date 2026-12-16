package server

import (
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sheetRow(t *testing.T, d M, name string) M {
	t.Helper()
	for _, x := range gl(d, "players") {
		if p, ok := x.(map[string]any); ok && gs(p, "name", "") == name {
			return p
		}
	}
	t.Fatalf("%s isn't on the sheet: %v", name, d)
	return nil
}

func TestPlayersTab(t *testing.T) {
	s := newTestServer(t, "pw")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	auth := s.bearer("pw")
	if _, d := s.postJSON("/players/fetch", M{}, auth); d["ok"] != true {
		t.Fatalf("fetch: %v", d)
	}

	// Everyone, each surname shared flagged: three Nicholls and two Merediths.
	_, d := s.getJSON("/players", auth)
	mustEq(t, len(gl(d, "players")), 7)
	mustEq(t, gi(d, "clashes", 0), 5)
	max := sheetRow(t, d, "Max Nicholls")
	mustEq(t, strings.Join(toStrings(gl(max, "clash")), ","), "Andy Nicholls,Milo Nicholls")
	mustEq(t, len(gl(sheetRow(t, d, "Evie Smith"), "clash")), 0)

	// A photo and a sponsor, saved under the ID, show on the player's row.
	s.addPicture("headshots", "101", colourPNG(t, color.RGBA{255, 0, 0, 255}), auth)
	s.addPicture("player_sponsors", "101", colourPNG(t, color.RGBA{0, 0, 255, 255}), auth)
	_, d = s.getJSON("/players", auth)
	max = sheetRow(t, d, "Max Nicholls")
	mustEq(t, gs(gm(max, "photo"), "file", ""), "101.png")
	mustEq(t, gs(gm(max, "sponsor"), "file", ""), "101.png")
	if len(gm(sheetRow(t, d, "Milo Nicholls"), "photo")) != 0 {
		t.Fatal("Max's photo given to Milo")
	}

	// Only the club's own players, and only with a login.
	if code, _ := s.getJSON("/players"); code != 401 && code != 403 {
		t.Fatalf("no login: %d", code)
	}
}

// During a match, a name the scorer sends that could be two players, or nobody, is said
// once and shown on the Health bar and the Players tab; one that's clear isn't.
func TestScorerNamesCheckedAgainstTodaysTeams(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"home_team": "Old Buckenham CC", "pc_match_id": "7435038"})
	saved, savedKey := lineupsOut, lineupsKey
	t.Cleanup(func() { lineupsOut, lineupsKey = saved, savedKey; scorerNamesMatch = "" })
	lineupsMu.Lock()
	lineupsKey = "7435038"
	lineupsOut = M{"ok": true, "ours": "home",
		"home": M{"players": []any{M{"name": "Max Nicholls", "id": "1"}, M{"name": "Milo Nicholls", "id": "2"}, M{"name": "Ben McKegg", "id": "3"}}},
		"away": M{"players": []any{M{"name": "John Smith", "id": "9"}}}}
	lineupsMu.Unlock()
	frame := func(b1, b2, bowler string) M {
		return M{"batter1": M{"name": b1}, "batter2": M{"name": b2}, "bowler": M{"name": bowler}}
	}
	CheckScorerNames(frame("NICHOLLS", "MCKEGG", "SMITH"))
	CheckScorerNames(frame("NICHOLLS", "M NICHOLLS", "BIG AL"))
	CheckScorerNames(frame("MAX NICHOLLS", "MCKEGG", "SMITH"))
	var texts []string
	for _, i := range ScorerNameIssues() {
		texts = append(texts, gs(i, "text", ""))
	}
	mustEq(t, strings.Join(texts, " | "), "BIG AL isn't on either team sheet | M NICHOLLS could be Max Nicholls or Milo Nicholls | NICHOLLS could be Max Nicholls or Milo Nicholls")
	// Junior mode: the frame holds the stream's labels, so nothing's checked.
	scorerNamesMatch = ""
	setState(t, M{"junior_mode": true})
	CheckScorerNames(frame("NICHOLLS", "MCKEGG", "SMITH"))
	mustEq(t, len(ScorerNameIssues()), 0)
}

// teamSheets puts today's two team sheets in place, as PlayCricket would.
func teamSheets(t *testing.T, home, away []string) {
	t.Helper()
	setState(t, M{"home_team": "Old Buckenham CC", "pc_match_id": "7435038"})
	saved, savedKey := lineupsOut, lineupsKey
	t.Cleanup(func() { lineupsOut, lineupsKey = saved, savedKey; scorerNamesMatch = "" })
	side := func(ns []string) M {
		var ps []any
		for i, n := range ns {
			ps = append(ps, M{"name": n, "id": fmt.Sprint(i + 1)})
		}
		return M{"players": ps}
	}
	lineupsMu.Lock()
	lineupsKey, lineupsOut = "7435038", M{"ok": true, "ours": "home", "home": side(home), "away": side(away)}
	lineupsMu.Unlock()
}

// A name the stream can't place goes in a box on top, once, with the fix: here, or on the
// scorer's laptop in two-laptop mode. The fielder named in a dismissal is checked too.
func TestScorerNamesBoxedWhereTheScorerIs(t *testing.T) {
	sandbox(t, "")
	teamSheets(t, []string{"Max Nicholls", "Milo Nicholls", "Ben McKegg"}, []string{"John Smith"})
	frame := func(bowler, fielder string) M {
		return M{"batter1": M{"name": "SMITH"}, "bowler": M{"name": bowler}, "lastWicketFielder": fielder}
	}
	CheckScorerNames(frame("NICHOLLS", "Unsure"))
	CheckScorerNames(frame("NICHOLLS", "sub (Jones)")) // a substitute isn't on the team sheet, and fine
	CheckScorerNames(frame("MCKEGG", "JONES"))
	if len(onTopShown) != 2 || !strings.Contains(onTopShown[0], `"NICHOLLS", which could be Max Nicholls or Milo Nicholls`) ||
		!strings.Contains(onTopShown[1], `"JONES", and that isn't on either team sheet`) {
		t.Fatalf("%q", onTopShown)
	}
	// Two-laptop mode: the box goes up on the scorer's laptop instead, carried by the next poll.
	agentMu.Lock()
	agentNames = nil
	agentMu.Unlock()
	t.Cleanup(func() { agentMu.Lock(); agentNames = nil; agentMu.Unlock() })
	setState(t, M{"pcs_source": "agent"})
	CheckScorerNames(frame("BIG AL", ""))
	mustEq(t, len(onTopShown), 2)
	var asked string
	agentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		w.Write([]byte(`{"ok": true, "unchanged": true}`))
	}))
	defer agentSrv.Close()
	setState(t, M{"agent_host": strings.TrimPrefix(agentSrv.URL, "http://")})
	ReadAgentFile(LoadState())
	if !strings.Contains(asked, "n=BIG+AL") {
		t.Fatal(asked)
	}
	ReadAgentFile(LoadState()) // said once: the next poll is just a poll
	if strings.Contains(asked, "n=") {
		t.Fatal(asked)
	}
}

// Go live asks about players sharing a surname in today's teams, and goes live when told
// to anyway: it never stops the stream over a name.
func TestGoLiveAsksAboutSharedSurnames(t *testing.T) {
	f := newChecklistFake(t)
	f.up(true, false, playing)
	f.obs["StartStream"] = M{}
	teamSheets(t, []string{"Max Nicholls", "Milo Nicholls", "Ben McKegg"}, []string{"John Smith", "Sam McKegg"})
	_, out := ChecklistAction("go_live")
	q := gs(out, "question", "")
	if out["confirm"] != "names" || f.sentAny("StartStream") ||
		!strings.Contains(q, "Sharing a surname in today's match: Max Nicholls and Milo Nicholls; Ben McKegg and Sam McKegg.") {
		t.Fatalf("%v", out)
	}
	if _, out = checklistAction("go_live", true); out["ok"] != true || !f.sentAny("StartStream") {
		t.Fatalf("%v", out)
	}
	// Junior mode: its labels tell them apart already.
	setState(t, M{"junior_mode": true})
	mustEq(t, goLiveNamesQuestion(LoadState()), "")
}
