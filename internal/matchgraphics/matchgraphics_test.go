package matchgraphics

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A made-up match in PlayCricket's match_detail shape: Home CC (club 100) chase down
// Rival CC (club 200).
func sampleDetail(result, applied string, secondRuns int) M {
	bat := func(name, how, fielder, bowler, runs, balls, fours, sixes string) any {
		return map[string]any{"batsman_name": name, "how_out": how, "fielder_name": fielder, "bowler_name": bowler,
			"runs": runs, "balls": balls, "fours": fours, "sixes": sixes}
	}
	bowl := func(name, overs, maidens, runs, wkts string) any {
		return map[string]any{"bowler_name": name, "overs": overs, "maidens": maidens, "runs": runs, "wickets": wkts}
	}
	s := `{"match_details":[{"id":1,"match_date":"27/06/2026","match_time":"13:00","ground_name":"The Rec",
	"league_name":"County League","competition_name":"Premier Division","no_of_overs":"50",
	"home_club_name":"Home CC","home_club_id":100,"home_team_name":"1st XI","home_team_id":10,
	"away_club_name":"Rival CC, Shire","away_club_id":200,"away_team_name":"1st XI","away_team_id":20,
	"players":[{"home_team":[{"position":2,"player_name":"Al Brown","captain":false,"wicket_keeper":true},
	                         {"position":1,"player_name":"Sam Jones","captain":true,"wicket_keeper":false},
	                         {"position":3,"player_name":"Unsure","captain":false,"wicket_keeper":false}]},
	           {"away_team":[{"position":1,"player_name":"Zed Other","captain":true,"wicket_keeper":false}]}]}]}`
	var d M
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		panic(err)
	}
	md := d["match_details"].([]any)[0].(map[string]any)
	md["result"], md["result_applied_to"] = result, applied
	md["innings"] = []any{
		map[string]any{"team_batting_name": "Rival CC, Shire - 1st XI", "team_batting_id": "20", "runs": "208",
			"wickets": "9", "overs": "50.0", "revised_target_overs": "50.0",
			"bat": []any{
				bat("Ray One", "ct", "Al Brown", "Sam Jones", "12", "20", "1", "0"),
				bat("Ray Two", "ct", "Chris Patel", "Chris Patel", "3", "9", "0", "0"),
				bat("Ray Three", "st", "Al Brown", "Dan Hughes", "40", "50", "4", "0"),
				bat("Ray Four", "run out", "Chris Patel", "", "22", "30", "2", "0"),
				bat("Ray Five", "ct", "Unsure", "Sam Jones", "1", "2", "0", "0"),
			},
			"bowl": []any{
				bowl("Sam Jones", "10.0", "1", "40", "5"),
				bowl("Chris Patel", "8.0", "0", "31", "2"),
				bowl("Dan Hughes", "10.0", "2", "30", "2"),
			}},
		map[string]any{"team_batting_name": "Home CC - 1st XI", "team_batting_id": "10", "runs": secondRuns,
			"wickets": "4", "overs": "38.2", "revised_target_overs": "50.0",
			"bat": []any{
				bat("Al Brown", "not out", "", "", "88", "70", "9", "2"),
				bat("Ed Walsh", "b", "", "Zed Other", "88", "90", "8", "0"),
				bat("Sam Jones", "did not bat", "", "", "", "", "", ""),
			},
			"bowl": []any{bowl("Zed Other", "9.0", "0", "50", "3")}},
	}
	return d
}

func cardsByKind(cs []Card) map[string][]Card {
	out := map[string][]Card{}
	for _, c := range cs {
		out[c.Kind] = append(out[c.Kind], c)
	}
	return out
}

func TestAfterTheMatchFromOurSide(t *testing.T) {
	m, err := ReadMatch(sampleDetail("W", "10", 212), "100", nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := cardsByKind(m.After())
	res := cs["result"][0].Data
	if res["result_word"] != "WON" || res["result_line"] != "Home CC won by 6 wickets with 70 balls to spare" {
		t.Errorf("result %q / %q", res["result_word"], res["result_line"])
	}
	if res["first_team"] != "Rival CC" || res["first_score"] != "208/9" || res["our_score"] != "212/4" || res["opp_score"] != "208/9" {
		t.Errorf("scores %v", res)
	}
	// Top scorer: 88 each, the one with fewer balls; not out shows *.
	top := cs["top_scorer"][0]
	if top.Data["name"] != "Al Brown" || top.Data["runs"] != "88*" || top.Data["last_name"] != "Brown" || !top.Ours {
		t.Errorf("top scorer %v", top.Data)
	}
	if best := cs["best_bowling"][0].Data; best["name"] != "Sam Jones" || best["figures"] != "5-40" || best["economy"] != "4.00" {
		t.Errorf("best bowling %v", best)
	}
	// Two dismissals each: a catch and a stumping; a caught and bowled and a run out.
	// "Unsure" is nobody's.
	f := cs["fielding"]
	if len(f) != 2 {
		t.Fatalf("fielders: %v", f)
	}
	got := map[string]string{}
	for _, c := range f {
		got[c.Data["name"]] = c.Data["what"] + " / " + c.Data["dismissed"]
	}
	if got["Al Brown"] != "1 catch · 1 stumping / Ray One, Ray Three" || got["Chris Patel"] != "1 catch · 1 run out / Ray Two, Ray Four" {
		t.Errorf("fielding %v", got)
	}
	// Milestones: two fifties and a five-for, ours only.
	var ms []string
	for _, c := range cs["milestone"] {
		ms = append(ms, c.Data["milestone"]+" "+c.Data["name"]+" "+c.Data["figure"])
	}
	if strings.Join(ms, "; ") != "Fifty Al Brown 88*; Fifty Ed Walsh 88; Five-for Sam Jones 5-40" {
		t.Errorf("milestones %v", ms)
	}
	if res["opp_team"] != "Rival CC" || res["date"] != "Saturday 27 June 2026" || res["venue"] != "Home" {
		t.Errorf("common %v", res)
	}
}

func TestAfterTheMatchFromTheOtherSide(t *testing.T) {
	// The same match as Rival CC saw it: a defeat, and their players' cards.
	m, err := ReadMatch(sampleDetail("W", "10", 212), "200", nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := cardsByKind(m.After())
	if r := cs["result"][0].Data; r["result_word"] != "LOST" || r["our_team"] != "Rival CC" || r["venue"] != "Away" {
		t.Errorf("result %v", r)
	}
	if top := cs["top_scorer"][0].Data; top["name"] != "Ray Three" {
		t.Errorf("top scorer %v", top)
	}
	if best := cs["best_bowling"][0].Data; best["name"] != "Zed Other" || best["figures"] != "3-50" {
		t.Errorf("best bowling %v", best)
	}
	if len(cs["fielding"]) != 0 || len(cs["milestone"]) != 0 {
		t.Errorf("their fielding/milestones %v %v", cs["fielding"], cs["milestone"])
	}
}

func TestLostByRuns(t *testing.T) {
	m, _ := ReadMatch(sampleDetail("W", "20", 150), "100", nil)
	if r := m.After()[0].Data; r["result_word"] != "LOST" || r["result_line"] != "Rival CC won by 58 runs" {
		t.Errorf("%q %q", r["result_word"], r["result_line"])
	}
}

func TestAMatchTheClubDidntPlay(t *testing.T) {
	if _, err := ReadMatch(sampleDetail("W", "10", 212), "999", nil); err == nil || !strings.Contains(err.Error(), "didn't play") {
		t.Fatal(err)
	}
}

func TestJuniorIsReadFromTheNames(t *testing.T) {
	var saw []string
	m, _ := ReadMatch(sampleDetail("W", "10", 212), "100", func(n ...string) bool { saw = n; return true })
	if !m.Junior || len(saw) < 3 {
		t.Fatal(m.Junior, saw)
	}
}

// The team sheet: the captain, then the keeper, then everyone else by surname, whatever
// order PlayCricket has them in; nobody named "Unsure"; each with their PlayCricket ID.
func TestTeamSheetCaptainKeeperThenBySurname(t *testing.T) {
	det := sampleDetail("W", "100", 209)
	md := det["match_details"].([]any)[0].(map[string]any)
	home := md["players"].([]any)[0].(map[string]any)
	home["home_team"] = append(home["home_team"].([]any),
		map[string]any{"position": 4, "player_name": "Bob Young", "player_id": 44},
		map[string]any{"position": 5, "player_name": "Zak Adams", "player_id": 55},
		map[string]any{"position": 6, "player_name": "Amy Young", "player_id": 66})
	m, err := ReadMatch(det, "100", nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := cardsByKind(m.Before())
	d := cs["teamsheet"][0].Data
	if d["players"] != "Sam Jones (c)\nAl Brown (wk)\nZak Adams\nAmy Young\nBob Young" || d["captain"] != "Sam Jones" ||
		d["keeper"] != "Al Brown" || d["count"] != "5" || d["player_3"] != "Zak Adams" {
		t.Errorf("%q %v", d["players"], d)
	}
	sq := cs["teamsheet"][0].Squad
	if len(sq) != 5 || sq[2] != (Member{"Zak Adams", "55"}) {
		t.Errorf("%v", sq)
	}
}

// Words held at the top of their box never run out of its bottom: twelve names shrink to fit.
func TestTopHeldWordsStayInTheirBox(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	names := strings.TrimSuffix(strings.Repeat("Matthew Heuschneider\n", 12), "\n")
	tpl := Template{Width: 600, Height: 900, Colour: "#000000", Boxes: []Box{{Type: "text", Text: "{players}", X: 10, Y: 100,
		W: 580, H: 600, Size: 60, Colour: "#ffffff", VAlign: "top"}}}
	im := s.Render(tpl, nil, "#000000", Card{Data: map[string]string{"players": names}}, nil)
	for y := 700; y < 900; y++ {
		for x := 0; x < 600; x++ {
			if c := im.NRGBAAt(x, y); c.R > 200 && c.G > 200 {
				t.Fatalf("words below the box at y=%d", y)
			}
		}
	}
}

// A cut-out stands on the bottom of its box, and fades away there.
func TestCutoutStandsAndFades(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	solid := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := range solid.Pix {
		solid.Pix[i] = 255
	}
	tpl := Template{Width: 300, Height: 600, Colour: "#000000", Boxes: []Box{{Type: "image", Image: "cutout", X: 0, Y: 0,
		W: 300, H: 600, Fit: "contain", VAlign: "bottom", Fade: true}}}
	im := s.Render(tpl, nil, "#000000", Card{}, map[string]image.Image{"cutout": solid})
	if c := im.NRGBAAt(150, 200); c.R > 10 {
		t.Errorf("not standing on the bottom: %v at the top", c)
	}
	if c := im.NRGBAAt(150, 400); c.R < 245 {
		t.Errorf("body %v", c)
	}
	if c := im.NRGBAAt(150, 598); c.R > 20 {
		t.Errorf("not faded at the bottom: %v", c)
	}
}

// A marked line is drawn in the box's highlight colour, and the mark itself never shows.
func TestHighlightedLine(t *testing.T) {
	d := map[string]string{"players": "Sam Jones (c)\nAl Brown (wk)"}
	if !HighlightLine(d, "players", "Al Brown (wk)") || d["players"] != "Sam Jones (c)\n"+Highlight+"Al Brown (wk)" {
		t.Fatalf("%q", d["players"])
	}
	s := Store{Dir: t.TempDir()}
	tpl := Template{Width: 400, Height: 200, Colour: "#000000", Boxes: []Box{{Type: "text", Text: "{players}", X: 10, Y: 10,
		W: 380, H: 180, Size: 60, Colour: "#ffffff", HighlightColour: "#ff0000"}}}
	im := s.Render(tpl, nil, "#000000", Card{Data: d}, nil)
	red, white := 0, 0
	b := im.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := im.NRGBAAt(x, y)
			if c.R > 200 && c.G < 60 && c.B < 60 {
				if y < 100 {
					t.Fatal("red on the first line")
				}
				red++
			}
			if c.R > 200 && c.G > 200 && c.B > 200 {
				white++
			}
		}
	}
	if red < 100 || white < 100 {
		t.Fatalf("red %d white %d", red, white)
	}
}

func TestFill(t *testing.T) {
	if got := Fill("{runs} off {balls} {nope}", map[string]string{"runs": "50", "balls": "40"}); got != "50 off 40 " {
		t.Fatal(got)
	}
}

// Words shrink to fit their box: a long name never runs off it.
func TestTextStaysInItsBox(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	tp := Template{Kind: "top_scorer", Width: 400, Height: 200, Boxes: []Box{{Type: "text", Text: "{name}",
		X: 50, Y: 50, W: 120, H: 60, Size: 80, Font: "Barlow Condensed Black", Colour: "#ff0000", Align: "left"}}}
	bg := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	im := s.Render(tp, bg, "", Card{Data: map[string]string{"name": "Bartholomew Featherstonehaugh"}}, nil)
	red := 0
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			c := im.NRGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			red++
			if x < 50 || x >= 172 || y < 40 || y >= 120 {
				t.Fatalf("ink at %d,%d, outside the box", x, y)
			}
		}
	}
	if red < 200 {
		t.Fatalf("hardly anything drawn: %d", red)
	}
}

func TestPictureFitsItsBox(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	pic := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for i := range pic.Pix {
		pic.Pix[i] = 255
	}
	for _, fit := range []string{"contain", "cover"} {
		tp := Template{Kind: "result", Width: 300, Height: 300,
			Boxes: []Box{{Type: "image", Image: "our_badge", X: 100, Y: 100, W: 100, H: 100, Fit: fit, Round: fit == "cover"}}}
		im := s.Render(tp, image.NewNRGBA(image.Rect(0, 0, 300, 300)), "", Card{}, map[string]image.Image{"our_badge": pic})
		for y := 0; y < 300; y++ {
			for x := 0; x < 300; x++ {
				if im.NRGBAAt(x, y).A > 0 && (x < 100 || x >= 200 || y < 100 || y >= 200) {
					t.Fatalf("%s: picture at %d,%d, outside its box", fit, x, y)
				}
			}
		}
		// contain: the 2:1 picture is 100x50, centred; cover fills the box (in a circle).
		mid := im.NRGBAAt(150, 150)
		top := im.NRGBAAt(150, 110)
		if mid.A != 255 || (fit == "contain") != (top.A == 0) {
			t.Errorf("%s: middle %v, near the top %v", fit, mid, top)
		}
	}
}

func TestBackgroundKeepsTheLayoutInProportion(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	d := DefaultTemplate("result")
	tp, err := s.SetBackground("result", "png", []byte("x"), 2160, 2700) // twice the size
	if err != nil {
		t.Fatal(err)
	}
	if tp.Background != "background.png" || tp.Boxes[0].X != d.Boxes[0].X*2 || tp.Boxes[0].Size != d.Boxes[0].Size*2 {
		t.Errorf("%+v", tp.Boxes[0])
	}
	back, _ := s.Load("result")
	if back.Default || back.Width != 2160 || len(back.Boxes) != len(d.Boxes) || s.BackgroundPath(back) == "" {
		t.Errorf("%+v", back)
	}
	if err := s.Reset("result"); err != nil {
		t.Fatal(err)
	}
	if back, _ := s.Load("result"); !back.Default {
		t.Error("reset kept the template")
	}
	if _, err := s.Load("../etc"); err == nil {
		t.Error("a kind outside the folder")
	}
}

func TestAFontMustBeAFont(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if _, err := s.AddFont("x.ttf", []byte("not a font")); err == nil {
		t.Error("took a non-font")
	}
	if _, err := s.AddFont("x.exe", nil); err == nil {
		t.Error("took an .exe")
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "fonts", "BarlowCondensed-Bold.ttf"))
	if err != nil {
		t.Skip(err)
	}
	name, err := s.AddFont("../My Font!.ttf", data)
	if err != nil || name != "My Font.ttf" {
		t.Fatal(name, err)
	}
	if f := s.Fonts(); f[len(f)-1] != "My Font.ttf" {
		t.Error(f)
	}
}

func TestEveryKindHasABuiltInLook(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, k := range Kinds {
		tp, err := s.Load(k.Key)
		if err != nil || !tp.Default || len(tp.Boxes) == 0 {
			t.Errorf("%s: %v %v", k.Key, err, tp)
		}
		im := s.Render(tp, nil, "#1a3a5c", Sample(k.Key), nil)
		if im.Bounds().Dx() != tp.Width || im.NRGBAAt(5, 5) == (color.NRGBA{}) {
			t.Errorf("%s: blank", k.Key)
		}
		for _, b := range tp.Boxes {
			for _, f := range placeholder.FindAllStringSubmatch(b.Text, -1) {
				found := false
				for _, kf := range k.Fields {
					found = found || kf.Key == f[1]
				}
				if !found {
					t.Errorf("%s: {%s} isn't one of its fields", k.Key, f[1])
				}
			}
		}
	}
}

// A template's own background colour beats the club's.
func TestTheTemplatesColourBeatsTheClubs(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	tp := DefaultTemplate("result")
	tp.Boxes = nil
	club := s.Render(tp, nil, "#ff0000", Card{}, nil).NRGBAAt(2, 2)
	tp.Colour = "#00ff00"
	own := s.Render(tp, nil, "#ff0000", Card{}, nil).NRGBAAt(2, 2)
	if club.R <= club.G || own.G <= own.R {
		t.Errorf("club colour %v, template colour %v", club, own)
	}
}

// Every graphic about one player has room for their photo and their sponsor, and no
// words run under either picture.
func TestPlayerCardsHaveRoomForPhotoAndSponsor(t *testing.T) {
	for _, k := range Kinds {
		d := DefaultTemplate(k.Key)
		var pics []Box
		has := map[string]bool{}
		for _, b := range d.Boxes {
			if b.Type == "image" {
				pics = append(pics, b)
				has[b.Image] = true
			}
		}
		if k.Player && (!has["photo"] || !has["sponsor"]) {
			t.Errorf("%s: photo %v, sponsor %v", k.Key, has["photo"], has["sponsor"])
		}
		for _, b := range d.Boxes {
			if b.Type == "image" {
				continue
			}
			for _, p := range pics {
				if b.X < p.X+p.W && p.X < b.X+b.W && b.Y < p.Y+p.H && p.Y < b.Y+b.H {
					t.Errorf("%s: %q runs under the %s", k.Key, b.Text, p.Image)
				}
			}
		}
	}
}
