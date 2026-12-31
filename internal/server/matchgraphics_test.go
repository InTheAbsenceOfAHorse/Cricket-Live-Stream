package server

// The match graphics' routes: made from PlayCricket's scorecard (stubbed here), on a
// template whose background was uploaded and whose boxes were saved from the panel.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func graphicsMatch(junior bool) M {
	team := "1st XI"
	if junior {
		team = "Under 13"
	}
	bat := func(name, how, fielder, runs, balls string) M {
		return M{"batsman_name": name, "how_out": how, "fielder_name": fielder, "runs": runs, "balls": balls, "fours": "1", "sixes": "0"}
	}
	return M{"match_details": []any{M{"id": 7000001, "match_date": "27/06/2026", "match_time": "13:00",
		"ground_name": "The Rec", "competition_name": "Premier Division", "no_of_overs": "40",
		"home_club_name": "Home CC", "home_club_id": "100", "home_team_name": team, "home_team_id": "10",
		"away_club_name": "Rival CC", "away_club_id": "200", "away_team_name": team, "away_team_id": "20",
		"result": "W", "result_applied_to": "10",
		"innings": []any{
			M{"team_batting_name": "Rival CC - " + team, "team_batting_id": "20", "runs": "150", "wickets": "10", "overs": "38.0",
				"bat":  []any{bat("Ray One", "ct", "Jo Smith", "40", "50"), bat("Ray Two", "ct", "Jo Smith", "10", "20")},
				"bowl": []any{M{"bowler_name": "Sam Hatton", "overs": "8.0", "maidens": "1", "runs": "22", "wickets": "5"}}},
			M{"team_batting_name": "Home CC - " + team, "team_batting_id": "10", "runs": "151", "wickets": "2", "overs": "30.1",
				"bat":  []any{bat("Jo Smith", "not out", "", "77", "80")},
				"bowl": []any{M{"bowler_name": "Zed Other", "overs": "6.0", "maidens": "0", "runs": "40", "wickets": "2"}}},
		}}}}
}

func stubMatchDetail(t *testing.T, det M, asked *string) {
	t.Helper()
	saved := pcGetJSON
	t.Cleanup(func() { pcGetJSON = saved })
	pcGetJSON = func(u string, _ time.Duration) (M, error) {
		*asked = u
		return det, nil
	}
}

func pngOf(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, im)
	return buf.Bytes()
}

func TestMatchGraphicsFromALink(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"playcricket_api_key": "KEY", "home_club_id": "100", "home_colour": "#123456"})
	var asked string
	stubMatchDetail(t, graphicsMatch(false), &asked)

	// The club's background for the result, from Canva: the built-in layout comes with it.
	bg := pngOf(t, 540, 675, color.NRGBA{200, 0, 0, 255})
	r := s.raw("POST", "/graphics/upload?kind=result&what=background", bg, map[string]string{"Content-Type": "application/octet-stream"})
	if r.status != 200 {
		t.Fatalf("upload: %d %s", r.status, r.body)
	}
	if got := s.get("/graphics/background?kind=result"); got.status != 200 || !bytes.Equal(got.body, bg) {
		t.Fatalf("background: %d", got.status)
	}
	// Its boxes saved from the panel: one line of words.
	st, out := s.postJSON("/graphics/save", M{"kind": "result", "boxes": []any{
		M{"type": "text", "text": "{result_word} {result_line}", "x": 10, "y": 10, "w": 500, "h": 60, "size": 40, "colour": "#ffffff"},
	}})
	if st != 200 || out["ok"] != true {
		t.Fatalf("save: %d %v", st, out)
	}
	if st, _ := s.postJSON("/graphics/save", M{"kind": "result", "boxes": []any{M{"type": "image", "image": "secrets"}}}); st != 400 {
		t.Errorf("an unknown picture was saved: %d", st)
	}
	if p := s.post("/graphics/preview", M{"kind": "result"}); p.status != 200 || !bytes.HasPrefix(p.body, []byte("\x89PNG")) {
		t.Fatalf("preview: %d", p.status)
	}

	st, out = s.postJSON("/graphics/make", M{"match": "https://homecc.play-cricket.com/website/results/7000001", "when": "after"})
	if st != 200 || out["ok"] != true {
		t.Fatalf("make: %d %v", st, out)
	}
	if !strings.Contains(asked, "match_id=7000001") {
		t.Errorf("asked PlayCricket for %s", asked)
	}
	kinds := map[string]bool{}
	for _, f := range out["files"].([]any) {
		kinds[f.(M)["kind"].(string)] = true
	}
	for _, k := range []string{"result", "top_scorer", "best_bowling", "fielding", "milestone"} {
		if !kinds[k] {
			t.Errorf("no %s graphic: %v", k, out["files"])
		}
	}
	folder := out["folder"].(string)
	if folder != "2026-06-27 Home CC v Rival CC result" {
		t.Errorf("folder %q", folder)
	}
	// The result is on the club's background, at its size.
	res := s.get("/graphics/file?folder=" + strings.ReplaceAll(folder, " ", "%20") + "&file=01-result.png")
	if res.status != 200 {
		t.Fatalf("file: %d", res.status)
	}
	im, err := png.Decode(bytes.NewReader(res.body))
	if err != nil || im.Bounds().Dx() != 540 {
		t.Fatalf("result graphic: %v %v", err, im.Bounds())
	}
	if r, g, _, _ := im.At(530, 660).RGBA(); r>>8 != 200 || g>>8 != 0 {
		t.Errorf("not on the uploaded background: %v", im.At(530, 660))
	}
	// Nothing outside match-graphics.
	for _, bad := range []string{"folder=..&file=match_state.json", "folder=" + folder + "&file=..%2F..%2Fconfig.ini", "folder=x&file=a.txt"} {
		if r := s.get("/graphics/file?" + bad); r.status == 200 {
			t.Errorf("%s served", bad)
		}
	}
}

func TestMatchGraphicsBeforeAndJunior(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"playcricket_api_key": "KEY", "home_club_id": "100", "pc_match_id": "7000001"})
	var asked string
	stubMatchDetail(t, graphicsMatch(true), &asked)
	// Blank: today's match. A junior match: the result only, nothing about one child.
	st, out := s.postJSON("/graphics/make", M{"when": "after"})
	if st != 200 {
		t.Fatalf("%d %v", st, out)
	}
	if files := out["files"].([]any); len(files) != 1 || files[0].(M)["kind"] != "result" || out["junior"] != true {
		t.Errorf("junior files %v", files)
	}
	rateLimitMu.Lock()
	rateLimitTS = map[string]float64{}
	rateLimitMu.Unlock()
	// The club's choice: junior matches get every graphic.
	setState(t, M{"junior_player_graphics": true})
	if _, out := s.postJSON("/graphics/make", M{"when": "after"}); len(out["files"].([]any)) < 2 {
		t.Errorf("junior with every graphic: %v", out["files"])
	}
	rateLimitMu.Lock()
	rateLimitTS = map[string]float64{}
	rateLimitMu.Unlock()
	// A match the club isn't in.
	setState(t, M{"home_club_id": "999"})
	if st, out := s.postJSON("/graphics/make", M{"when": "after"}); st != 400 || !strings.Contains(out["error"].(string), "didn't play") {
		t.Errorf("%d %v", st, out)
	}
}

func TestMatchGraphicsNeedTheKey(t *testing.T) {
	s := newTestServer(t, "")
	if st, out := s.postJSON("/graphics/make", M{"match": "7000001"}); st != 400 || !strings.Contains(out["error"].(string), "API key") {
		t.Errorf("%d %v", st, out)
	}
	if st, _ := s.getJSON("/graphics/templates"); st != 200 {
		t.Errorf("templates: %d", st)
	}
	r := s.raw("POST", "/graphics/upload?kind=result&what=background", []byte("not a picture"), nil)
	if r.status != 400 {
		t.Errorf("a non-picture background: %d", r.status)
	}
	if _, err := os.Stat(filepath.Join(appDir, "graphics-templates", "result")); err == nil {
		t.Error("a refused upload left a template")
	}
}

// A player graphic carries the player's photo (Pictures → Player photos) and their
// sponsor (Player sponsors), found by the name PlayCricket gives.
func TestMatchGraphicsCarryThePlayersPhotoAndSponsor(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"playcricket_api_key": "KEY", "home_club_id": "100"})
	var asked string
	stubMatchDetail(t, graphicsMatch(false), &asked)
	st := LoadState()
	magenta, cyan := color.NRGBA{255, 0, 255, 255}, color.NRGBA{0, 255, 255, 255}
	for dir, c := range map[string]color.NRGBA{headshotsFolder(st): magenta, playerSponsorsFolder(st): cyan} {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "Jo Smith.png"), pngOf(t, 200, 200, c), 0o644)
	}
	_, out := s.postJSON("/graphics/make", M{"match": "7000001", "when": "after"})
	if out["ok"] != true {
		t.Fatal(out)
	}
	res := s.get("/graphics/file?folder=" + strings.ReplaceAll(out["folder"].(string), " ", "%20") + "&file=02-top-scorer.png")
	im, err := png.Decode(bytes.NewReader(res.body))
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA) }
	// The built-in layout: the photo in a circle top right, the sponsor bottom right.
	if got := at(820, 410); got != magenta {
		t.Errorf("no photo on the top scorer's graphic: %v", got)
	}
	if got := at(870, 1080); got != cyan {
		t.Errorf("no sponsor on the top scorer's graphic: %v", got)
	}
	// The best bowler has neither: the boxes stay empty rather than show someone else's.
	res = s.get("/graphics/file?folder=" + strings.ReplaceAll(out["folder"].(string), " ", "%20") + "&file=03-best-bowling.png")
	im, _ = png.Decode(bytes.NewReader(res.body))
	if got := at(820, 410); got == magenta {
		t.Error("the top scorer's photo on the bowler's graphic")
	}
}

func TestMatchGraphicsBackgroundColour(t *testing.T) {
	s := newTestServer(t, "")
	if st, out := s.postJSON("/graphics/save", M{"kind": "fixture", "boxes": []any{}, "colour": "#225533"}); st != 200 || out["template"].(M)["colour"] != "#225533" {
		t.Fatalf("%d %v", st, out)
	}
	if st, _ := s.postJSON("/graphics/save", M{"kind": "fixture", "boxes": []any{}, "colour": "red; x"}); st != 400 {
		t.Errorf("a bad colour was saved: %d", st)
	}
}

// The scorecard gives every player's PlayCricket ID: a photo saved under it wins over one
// by name (two Jo Smiths at a club), and needs no spelling to match.
func TestMatchGraphicsFindPhotosByPlayCricketID(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"playcricket_api_key": "KEY", "home_club_id": "100"})
	det := graphicsMatch(false)
	for _, ri := range gl(firstDetail(det), "innings") {
		for _, rb := range gl(ri.(M), "bat") {
			if b := rb.(M); b["batsman_name"] == "Jo Smith" {
				b["batsman_id"] = "555"
			}
		}
		for _, rb := range gl(ri.(M), "bowl") {
			if b := rb.(M); b["bowler_name"] == "Sam Hatton" {
				b["bowler_id"] = "777"
			}
		}
	}
	var asked string
	stubMatchDetail(t, det, &asked)
	dir := headshotsFolder(LoadState())
	os.MkdirAll(dir, 0o755)
	green, red, blue := color.NRGBA{0, 200, 0, 255}, color.NRGBA{200, 0, 0, 255}, color.NRGBA{0, 0, 200, 255}
	os.WriteFile(filepath.Join(dir, "555.png"), pngOf(t, 200, 200, green), 0o644)
	os.WriteFile(filepath.Join(dir, "Jo Smith.png"), pngOf(t, 200, 200, red), 0o644) // the other Jo Smith
	os.WriteFile(filepath.Join(dir, "777.png"), pngOf(t, 200, 200, blue), 0o644)
	_, out := s.postJSON("/graphics/make", M{"match": "7000001", "when": "after"})
	if out["ok"] != true {
		t.Fatal(out)
	}
	photoOn := func(file string) color.NRGBA {
		res := s.get("/graphics/file?folder=" + strings.ReplaceAll(out["folder"].(string), " ", "%20") + "&file=" + file)
		im, err := png.Decode(bytes.NewReader(res.body))
		if err != nil {
			t.Fatal(err)
		}
		return color.NRGBAModel.Convert(im.At(820, 410)).(color.NRGBA)
	}
	if got := photoOn("02-top-scorer.png"); got != green {
		t.Errorf("the top scorer's photo isn't the one under his ID: %v", got)
	}
	if got := photoOn("03-best-bowling.png"); got != blue {
		t.Errorf("the bowler's photo by ID alone: %v", got)
	}
}
