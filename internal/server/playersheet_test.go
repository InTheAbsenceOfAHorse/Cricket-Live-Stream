package server

import (
	"bytes"
	"image/color"
	"os"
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
	mustEq(t, gs(max, "default", ""), "NICHOLLS")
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

	// Scorecard Names for the brothers: the clash goes, and the scorebar's name finds each.
	for id, sc := range map[string]string{"101": "MAX NICHOLLS", "102": "Milo Nicholls"} {
		if _, r := s.postJSON("/players/scorecard", M{"id": id, "scorecard": sc}, auth); r["ok"] != true {
			t.Fatalf("save: %v", r)
		}
	}
	_, d = s.getJSON("/players", auth)
	mustEq(t, len(gl(sheetRow(t, d, "Max Nicholls"), "clash")), 0)
	mustEq(t, len(gl(sheetRow(t, d, "Andy Nicholls"), "clash")), 0) // the only NICHOLLS left
	mustEq(t, gs(sheetRow(t, d, "Milo Nicholls"), "scorecard", ""), "Milo Nicholls")
	if id, full := whoIs("MILO NICHOLLS", ""); id != "102" || full != "Milo Nicholls" {
		t.Fatalf("whoIs: %s %s", id, full)
	}
	if r := s.get("/headshot/MAX%20NICHOLLS"); r.status != 200 || !bytes.Equal(r.body, colourPNG(t, color.RGBA{255, 0, 0, 255})) {
		t.Fatalf("Max's photo by his Scorecard Name: %d", r.status)
	}
	// A new clash made on purpose is flagged.
	s.postJSON("/players/scorecard", M{"id": "103", "scorecard": "max nicholls"}, auth)
	_, d = s.getJSON("/players", auth)
	mustEq(t, strings.Join(toStrings(gl(sheetRow(t, d, "Andy Nicholls"), "clash")), ","), "Max Nicholls")
	// Blank puts it back to the surname.
	s.postJSON("/players/scorecard", M{"id": "103", "scorecard": ""}, auth)
	_, d = s.getJSON("/players", auth)
	mustEq(t, gs(sheetRow(t, d, "Andy Nicholls"), "scorecard", ""), "")

	// Only the club's own players, and only with a login.
	if _, r := s.postJSON("/players/scorecard", M{"id": "999", "scorecard": "X"}, auth); r["ok"] != false {
		t.Fatalf("a stranger: %v", r)
	}
	if code, _ := s.getJSON("/players"); code != 401 && code != 403 {
		t.Fatalf("no login: %d", code)
	}
	if b, err := os.ReadFile(scorecardFile()); err != nil || !strings.Contains(string(b), `"102": "Milo Nicholls"`) {
		t.Fatalf("player_names.json: %s %v", b, err)
	}
}

// Scorecard Names do what the squad roster's shirt numbers did: the scorebar name finds
// the full name everywhere (photos, stats, milestones), and settles a surname clash.
func TestScorecardNamesReplaceTheRoster(t *testing.T) {
	newTestServer(t, "pw")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	if _, err := FetchClubPlayers(); err != nil {
		t.Fatal(err)
	}
	if full, byName := resolvePlayer("MAX NICHOLLS", ""); byName {
		t.Fatalf("resolved before any Scorecard Name: %s", full)
	}
	SetScorecardName("101", "MAX NICHOLLS")
	SetScorecardName("102", "MILO NICHOLLS")
	if full, byName := resolvePlayer("MAX NICHOLLS", ""); !byName || full != "Max Nicholls" {
		t.Fatalf("resolvePlayer: %s %v", full, byName)
	}
	teams := M{"ok": true, "home": M{"players": []any{M{"name": "Max Nicholls"}, M{"name": "Milo Nicholls"}}},
		"away": M{"players": []any{}}}
	if r := todaysSurnames(LoadState(), teams); r == nil || r.Status != "ok" {
		t.Fatalf("named on the Players tab, yet a clash: %v", r)
	}
	SetScorecardName("102", "")
	if r := todaysSurnames(LoadState(), teams); r == nil || r.Status != "warn" || !strings.Contains(r.Fix, "Players tab") {
		t.Fatalf("one unnamed: %v", r)
	}
}
