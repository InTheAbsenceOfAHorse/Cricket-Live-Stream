package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// colourPNG is a picture that can be told from another by its bytes.
func colourPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < 16; i++ {
		img.Set(i%4, i/4, c)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A club with brothers and sisters in it, as PlayCricket lists it.
func stubClubPlayers(t *testing.T) {
	t.Helper()
	saved := pcGetJSON
	t.Cleanup(func() { pcGetJSON = saved })
	pcGetJSON = func(u string, _ time.Duration) (M, error) {
		if !strings.Contains(u, "/sites/4772/players") {
			t.Fatalf("asked PlayCricket for %s", strings.Split(u, "?")[0])
		}
		return M{"players": []any{
			M{"member_id": 101, "name": "Max Nicholls"},
			M{"member_id": 102, "name": "Milo Nicholls"},
			M{"member_id": 103, "name": "Andy Nicholls"},
			M{"member_id": 201, "name": "Evie Smith"},
			M{"member_id": 301, "name": "Robert Thurley"},
			M{"member_id": 401, "name": "Glen  Meredith"},
			M{"member_id": 402, "name": "Joel Meredith"},
			M{"member_id": 0, "name": "No ID"},
			M{"member_id": 101, "name": "Max Nicholls"},
		}}, nil
	}
}

func todaysTeams(t *testing.T, home ...M) {
	t.Helper()
	savedOut, savedKey := lineupsOut, lineupsKey
	t.Cleanup(func() { lineupsOut, lineupsKey = savedOut, savedKey })
	ps := []any{}
	for _, p := range home {
		ps = append(ps, p)
	}
	lineupsKey = ""
	lineupsOut = M{"ok": true, "home": M{"players": ps}, "away": M{"players": []any{M{"name": "Craig Estlea", "id": "900"}}}}
}

func TestClubPlayersFetchedWithTheirIDs(t *testing.T) {
	sandbox(t, "")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	if !clubPlayersStale() {
		t.Error("never fetched, so it's due")
	}
	n, err := FetchClubPlayers()
	if err != nil || n != 7 {
		t.Fatalf("%d players, %v (no ID and the repeat are left out)", n, err)
	}
	ps := ClubPlayers()
	if ps[0].Name != "Andy Nicholls" || ps[2].Name != "Glen Meredith" {
		t.Errorf("sorted by name, spaces tidied: %v", ps)
	}
	if clubPlayersStale() {
		t.Error("just fetched")
	}
	// Another club's list is never used for ours.
	setState(t, M{"home_club_id": "29434"})
	if len(ClubPlayers()) != 0 {
		t.Error("the list is for club 4772")
	}
}

func TestPickPlayerOnlyWhenItCanBeOne(t *testing.T) {
	list := []pcPlayer{{"101", "Max Nicholls"}, {"102", "Milo Nicholls"}, {"201", "Evie Smith"},
		{"301", "Robert Thurley"}, {"401", "Glen Meredith"}}
	for _, c := range []struct {
		name    string
		surname bool
		want    string
	}{
		{"Milo Nicholls", false, "102"},
		{"MILO NICHOLLS", false, "102"},
		{"M Nicholls", true, ""}, // Max or Milo
		{"NICHOLLS", true, ""},
		{"Rob Thurley", false, "301"}, // R Thurley: only one
		{"THURLEY", true, "301"},
		{"THURLEY", false, ""}, // a bare surname only when allowed
		{"J Smith", true, ""},  // an initial that isn't Evie's
		{"Smith", true, "201"},
		{"Nobody", true, ""},
		{"", true, ""},
	} {
		p, ok := pickPlayer(list, c.name, c.surname)
		if ok != (c.want != "") || ok && p.ID != c.want {
			t.Errorf("%q (surname %v): %q %v, want %q", c.name, c.surname, p.ID, ok, c.want)
		}
	}
	// A team sheet with the same player twice is still one player.
	if p, ok := pickPlayer([]pcPlayer{{"5", "Ann Lee"}, {"5", "Ann Lee"}}, "LEE", true); !ok || p.ID != "5" {
		t.Error("listed twice is one player")
	}
}

// The scorebar says "NICHOLLS": today's team sheet says which one.
func TestWhoIsUsesTodaysTeamsThenTheClub(t *testing.T) {
	sandbox(t, "")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	if _, err := FetchClubPlayers(); err != nil {
		t.Fatal(err)
	}
	todaysTeams(t)
	lineupsOut = nil
	if id, _ := whoIs("NICHOLLS", ""); id != "" {
		t.Error("three Nicholls at the club and no team sheet: nobody can say")
	}
	if id, full := whoIs("THURLEY", ""); id != "301" || full != "Robert Thurley" {
		t.Errorf("one Thurley at the club: %q %q", id, full)
	}
	todaysTeams(t, M{"name": "Milo Nicholls", "id": "102"}, M{"name": "Robert Thurley", "id": "301"})
	if id, full := whoIs("NICHOLLS", ""); id != "102" || full != "Milo Nicholls" {
		t.Errorf("Milo's playing: %q %q", id, full)
	}
	if id, _ := whoIs("M Nicholls", ""); id != "102" {
		t.Error("and he's the only M Nicholls in the match")
	}
	if id, _ := whoIs("MEREDITH", ""); id != "" {
		t.Error("no Meredith in today's teams: a bare surname is the opposition's, not one of two at the club")
	}
	if id, _ := whoIs("Glen Meredith", ""); id != "401" {
		t.Error("a whole name is still his, team sheet or not")
	}
	if id, _ := whoIs("ESTLEA", ""); id != "900" {
		t.Error("the opposition are in today's teams too")
	}
	// Two brothers in one match: the roster's shirt number says which.
	todaysTeams(t, M{"name": "Milo Nicholls", "id": "102"}, M{"name": "Max Nicholls", "id": "101"})
	if id, _ := whoIs("NICHOLLS", "7"); id != "" {
		t.Error("both playing, no roster: nobody can say")
	}
	setState(t, M{"roster": M{"7": "Max Nicholls"}})
	if id, _ := whoIs("NICHOLLS", "7"); id != "101" {
		t.Error("shirt 7 is Max")
	}
}

// Photos and sponsors saved under a player's ID reach the scorebar for whatever the
// scorer calls him, and never his brother.
func TestPlayerPicturesByPlayCricketID(t *testing.T) {
	s := newTestServer(t, "")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	if st, d := s.postJSON("/players/fetch", M{}); st != 200 || d["ok"] != true || d["players"] != float64(7) {
		t.Fatalf("fetch: %d %v", st, d)
	}
	milo, max := colourPNG(t, color.RGBA{255, 0, 0, 255}), colourPNG(t, color.RGBA{0, 0, 255, 255})
	// From the list: the panel sends the ID.
	if st, d := s.addPicture("headshots", "102", milo, nil); st != 200 || d["file"] != "102.png" {
		t.Fatalf("Milo's photo: %d %v", st, d)
	}
	// Chosen in bulk and named after the player: saved under his ID all the same.
	if st, d := s.addPicture("headshots", "Max Nicholls", max, nil); st != 200 || d["file"] != "101.png" {
		t.Fatalf("Max's photo: %d %v", st, d)
	}
	// A name that could be two people stays a name.
	if st, d := s.addPicture("player_sponsors", "M Nicholls", max, nil); st != 200 || d["file"] != "M Nicholls.png" {
		t.Fatalf("an unclear name: %d %v", st, d)
	}
	if r := s.get("/headshot/NICHOLLS"); r.status != 404 {
		t.Error("no team sheet: a bare NICHOLLS is nobody's")
	}
	todaysTeams(t, M{"name": "Milo Nicholls", "id": "102"})
	if r := s.get("/headshot/NICHOLLS"); r.status != 200 || !bytes.Equal(r.body, milo) {
		t.Errorf("Milo's playing, so it's his photo: %d", r.status)
	}
	todaysTeams(t, M{"name": "Max Nicholls", "id": "101"})
	if r := s.get("/headshot/M%20NICHOLLS"); r.status != 200 || !bytes.Equal(r.body, max) {
		t.Errorf("Max's playing: %d", r.status)
	}

	// The list says who has one; the files named by ID show the player's name.
	_, list := s.getJSON("/library?kind=headshots")
	has := map[string]string{}
	for _, x := range list["players"].([]any) {
		p := x.(M)
		if p["has"] == true {
			has[p["name"].(string)] = p["by"].(string)
		}
	}
	if len(has) != 2 || has["Milo Nicholls"] != "id" || has["Max Nicholls"] != "id" {
		t.Errorf("who has a photo: %v", has)
	}
	for _, x := range list["items"].([]any) {
		if it := x.(M); it["name"] == "102" && it["player"] != "Milo Nicholls" {
			t.Errorf("102.png is Milo's: %v", it)
		}
	}
}

// Photos saved by name before: one button renames each to the player's ID.
func TestLinkPicturesNamedAfterPlayers(t *testing.T) {
	s := newTestServer(t, "")
	stubClubPlayers(t)
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	dir := headshotsFolder(LoadState())
	os.MkdirAll(dir, 0o755)
	pic := tinyPNG(t)
	for _, f := range []string{"Evie Smith.png", "R Thurley.jpg", "M Nicholls.png", "Someone Else.png"} {
		os.WriteFile(filepath.Join(dir, f), pic, 0o644)
	}
	if st, d := s.postJSON("/players/link", M{"kind": "headshots"}); st != 400 || d["ok"] != false {
		t.Errorf("no players yet: %d %v", st, d)
	}
	FetchClubPlayers()
	_, list := s.getJSON("/library?kind=headshots")
	by := map[string]string{}
	for _, x := range list["players"].([]any) {
		p := x.(M)
		by[p["name"].(string)] = p["by"].(string)
	}
	if by["Evie Smith"] != "name" || by["Robert Thurley"] != "name" || by["Max Nicholls"] != "" || by["Milo Nicholls"] != "" {
		t.Errorf("before linking: %v", by)
	}
	st, d := s.postJSON("/players/link", M{"kind": "headshots"})
	if st != 200 || d["linked"] != float64(2) {
		t.Fatalf("link: %d %v", st, d)
	}
	left := d["left"].([]any)
	if len(left) != 2 {
		t.Errorf("left as they were: %v", left)
	}
	for _, f := range []string{"201.png", "301.jpg", "M Nicholls.png", "Someone Else.png"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// A player's season figures come from his own ID's innings once whoIs knows him.
func TestSeasonStatsByPlayCricketID(t *testing.T) {
	det := func(rows ...M) M {
		bat := []any{}
		for _, r := range rows {
			bat = append(bat, r)
		}
		return M{"match_details": []any{M{"innings": []any{M{"team_batting_name": "Home CC - 1st XI", "bat": bat}}}}}
	}
	details := []M{
		det(M{"batsman_name": "Max Nicholls", "batsman_id": "101", "how_out": "b", "runs": "30"},
			M{"batsman_name": "Milo Nicholls", "batsman_id": "102", "how_out": "not out", "runs": "8"}),
		det(M{"batsman_name": "M Nicholls", "batsman_id": "101", "how_out": "ct", "runs": "50"},
			M{"batsman_name": "Milo Nicholls", "batsman_id": "102", "how_out": "did not bat", "runs": ""}),
	}
	by := seasonBatByID(details, []string{"home"})
	if r := gm(by, "101"); r["inn"] != "2" || r["avg"] != "40.00" || r["hs"] != "50" {
		t.Errorf("Max under both spellings: %v", r)
	}
	if r := gm(by, "102"); r["inn"] != "1" || r["avg"] != "—" || r["hs"] != "8*" {
		t.Errorf("Milo: %v", r)
	}

	s := newTestServer(t, "")
	setState(t, M{"home_club_id": "4772"})
	todaysTeams(t, M{"name": "Max Nicholls", "id": "101"})
	seasonStatsMu.Lock()
	saved := seasonStats
	seasonStats = M{"built": true, "date": time.Now().Format("2006-01-02"), "lookup": M{}, "by_id": by}
	seasonStatsMu.Unlock()
	t.Cleanup(func() { seasonStatsMu.Lock(); seasonStats = saved; seasonStatsMu.Unlock() })
	_, d := s.getJSON("/player/stats?name=NICHOLLS")
	if d["inn"] != "2" || d["avg"] != "40.00" || d["name"] != nil {
		t.Errorf("Max's figures: %v", d)
	}
}

// The pre-match check names only the clashes today's teams can't settle.
func TestSurnameCheckUsesTodaysTeams(t *testing.T) {
	sandbox(t, "")
	teams := func(names ...string) M {
		ps := []any{}
		for _, n := range names {
			ps = append(ps, M{"name": n})
		}
		return M{"ok": true, "home": M{"players": ps}, "away": M{"players": []any{M{"name": "Ben Smith"}}}}
	}
	if todaysSurnames(M{}, M{"ok": false}) != nil {
		t.Error("no teams: the season check answers")
	}
	if r := todaysSurnames(M{}, teams("Milo Nicholls", "Glen Meredith")); r.Status != "ok" {
		t.Errorf("no clash in this match: %v", r)
	}
	r := todaysSurnames(M{}, teams("Milo Nicholls", "Max Nicholls", "Evie Smith"))
	if r.Status != "warn" || !strings.Contains(r.Detail, "Max Nicholls, Milo Nicholls") || !strings.Contains(r.Detail, "Ben Smith, Evie Smith") {
		t.Errorf("both Nicholls, and a Smith each side: %v", r)
	}
	r = todaysSurnames(M{"roster": M{"7": "Max Nicholls", "9": "Milo Nicholls", "1": "Evie Smith", "2": "Ben Smith"}},
		teams("Milo Nicholls", "Max Nicholls", "Evie Smith"))
	if r.Status != "ok" {
		t.Errorf("all on the roster: %v", r)
	}
}

// New players: anyone not on the last list is marked new (for 7 days) and said in the
// log; the first list has nothing to compare with, so nobody on it is.
func TestNewPlayersMarkedAtEachRefresh(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	list := []any{M{"member_id": 101, "name": "Max Nicholls"}, M{"member_id": 201, "name": "Evie Smith"}}
	saved := pcGetJSON
	t.Cleanup(func() { pcGetJSON = saved })
	pcGetJSON = func(string, time.Duration) (M, error) { return M{"players": list}, nil }
	isNew := func() map[string]any {
		out := map[string]any{}
		ps, _ := PlayersSheet()["players"].([]M)
		if len(ps) == 0 {
			t.Fatal("no players on the sheet")
		}
		for _, x := range ps {
			if v, ok := x["new"]; ok {
				out[gs(x, "name", "")] = v
			}
		}
		return out
	}
	if _, err := FetchClubPlayers(); err != nil {
		t.Fatal(err)
	}
	if n := isNew(); len(n) != 0 {
		t.Fatalf("new on the first list: %v", n)
	}
	list = append(list, M{"member_id": 301, "name": "Robert Thurley"})
	FetchClubPlayers()
	if n := isNew(); len(n) != 1 || n["Robert Thurley"] != time.Now().Format("2006-01-02") {
		t.Fatalf("%v", n)
	}
	mustEq(t, gi(PlayersSheet(), "new", 0), 1)
	// Still new at the next refresh (the list is fetched every match day: the date they
	// first appeared is kept), six days on too; gone after a week.
	FetchClubPlayers()
	mustEq(t, len(isNew()), 1)
	age := func(days int) {
		s := clubPlayersRead()
		s.Added["301"] = time.Now().AddDate(0, 0, -days).Format("2006-01-02")
		b, _ := json.Marshal(s)
		os.WriteFile(clubPlayersFile(), b, 0o644)
		os.Chtimes(clubPlayersFile(), time.Now().Add(time.Second), time.Now().Add(time.Second))
	}
	age(6)
	FetchClubPlayers()
	mustEq(t, len(isNew()), 1)
	age(8)
	mustEq(t, len(isNew()), 0)
}

// The stream's highlight cards ask for the kind of picture the moment wants (a four: a
// batting one; a catch: a fielding one), a photo before a cut-out for the round frame,
// and get the headshot as always when there's none of that kind.
func TestHighlightCardAsksForTheRightPicture(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	stubClubPlayers(t)
	if _, err := FetchClubPlayers(); err != nil {
		t.Fatal(err)
	}
	write := func(dir, name string, c color.RGBA) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name), colourPNG(t, c), 0o644)
	}
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	write(headshotsFolder(LoadState()), "301.png", red)
	write(playerActionFolder("batting"), "301.png", blue)
	s := serve(t)
	colourOf := func(path string) color.RGBA {
		resp, err := http.Get(s.srv.URL + path)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, err, resp)
		}
		defer resp.Body.Close()
		im, _, err := image.Decode(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := im.At(0, 0).RGBA()
		return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
	}
	if c := colourOf("/headshot/THURLEY?for=batting"); c != blue {
		t.Errorf("a four: the batting picture, got %v", c)
	}
	if c := colourOf("/headshot/THURLEY?for=fielding"); c != red {
		t.Errorf("a catch with no fielding picture: the headshot, got %v", c)
	}
	if c := colourOf("/headshot/THURLEY"); c != red {
		t.Errorf("the scorebar: the headshot, got %v", c)
	}
}
