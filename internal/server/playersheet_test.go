package server

import (
	"image/color"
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
