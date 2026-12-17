package server

import (
	"bytes"
	"image"
	pngenc "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cricketstream/internal/matchgraphics"
)

func sheet() matchgraphics.Card {
	return matchgraphics.Card{Kind: "teamsheet", Title: "Team sheet: 4 players",
		Data: map[string]string{"players": "Sam Jones (c)\nAl Brown (wk)\nTom Gostling\nJoe Smith",
			"player_1": "Sam Jones (c)", "player_2": "Al Brown (wk)", "player_3": "Tom Gostling", "player_4": "Joe Smith"},
		Squad: []matchgraphics.Member{{Name: "Sam Jones", ID: "1"}, {Name: "Al Brown", ID: "2"}, {Name: "Tom Gostling", ID: "3"}, {Name: "Joe Smith", ID: "4"}}}
}

// Everyone gets a turn: the featured player is chosen among those featured fewest times,
// preferring a player with a photo; a match made again features the same player, counted
// once; and their line is marked for the highlight colour.
func TestTeamSheetFeaturesEveryoneInTurn(t *testing.T) {
	sandbox(t, "")
	saved := featuredPick
	featuredPick = func(int) int { return 0 }
	t.Cleanup(func() { featuredPick = saved })
	dir := headshotsFolder(LoadState())
	os.MkdirAll(dir, 0o755)
	for _, id := range []string{"2", "3", "4"} { // Sam Jones has no photo
		os.WriteFile(filepath.Join(dir, id+".png"), []byte("x"), 0o644)
	}
	var got []string
	for i, match := range []string{"m1", "m2", "m3", "m1", "m4"} {
		c := sheet()
		featureTeamSheetPlayer(&c, match, LoadState())
		got = append(got, c.PlayerID)
		if i == 0 {
			if c.Data["featured"] != "Al Brown" || !strings.Contains(c.Data["players"], matchgraphics.Highlight+"Al Brown (wk)") ||
				c.Data["player_2"] != matchgraphics.Highlight+"Al Brown (wk)" || !strings.HasSuffix(c.Title, "featuring Al Brown") {
				t.Fatalf("%q", c.Data)
			}
		}
	}
	// 2, 3, 4 in turn (photos only), m1 again is 2 again, then round to 2 for m4.
	mustEq(t, strings.Join(got, ","), "2,3,4,2,2")
	// With no photos at all, anyone with an ID can be featured.
	os.RemoveAll(dir)
	c := sheet()
	featureTeamSheetPlayer(&c, "m5", LoadState())
	mustEq(t, c.PlayerID, "1") // Sam Jones: never featured
}

// Each player's batting, bowling and fielding pictures: the right kind for the graphic,
// a cut-out where the template stands the player (else a photo), taking turns (least
// recently used first), the same graphic made again keeping its picture; short of the
// right kind, the headshot for a round photo, else the other kinds.
func TestPlayerPicturesTakeTurns(t *testing.T) {
	sandbox(t, "")
	st := LoadState()
	pic := func(dir, name string, cut bool) {
		os.MkdirAll(dir, 0o755)
		im := image.NewNRGBA(image.Rect(0, 0, 20, 20))
		for i := range im.Pix {
			im.Pix[i] = 255
		}
		if cut {
			for y := 0; y < 20; y++ {
				for x := 0; x < 5; x++ {
					im.Pix[im.PixOffset(x, y)+3] = 0 // see-through edge
				}
			}
		}
		var buf bytes.Buffer
		pngenc.Encode(&buf, im)
		os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644)
	}
	bat := playerActionFolder("batting")
	pic(bat, "2.png", false)
	pic(bat, "2-2.png", false)
	pic(bat, "2-3.png", true)
	pic(playerActionFolder("bowling"), "2.png", true)
	pic(headshotsFolder(st), "2.png", false)
	if !isCutoutPicture(filepath.Join(bat, "2-3.png")) || isCutoutPicture(filepath.Join(bat, "2.png")) {
		t.Fatal("cut-outs are told by their see-through edges")
	}
	saved := pickPicture
	pickPicture = func(int) int { return 0 }
	t.Cleanup(func() { pickPicture = saved })
	top := matchgraphics.Card{Kind: "top_scorer", Player: "Al Brown", PlayerID: "2"}
	round := matchgraphics.DefaultTemplate("top_scorer")
	which := func(c matchgraphics.Card, tpl matchgraphics.Template, graphic string) string {
		p, _ := choosePlayerPicture(st, c.Player, c.PlayerID, cardAction(c), hasCutoutBox(tpl))
		pics := map[string]image.Image{}
		playerPictures(pics, st, tpl, c, graphic)
		if graphic != "" {
			pictureUses.Lock()
			p = readPictureUsesAll().Chosen[graphic]
			pictureUses.Unlock()
		}
		return filepath.Base(p)
	}
	// Round photo: the batting photos take turns; never the cut-out while there are photos.
	got := []string{which(top, round, "m1/a"), which(top, round, "m2/a"), which(top, round, "m3/a")}
	mustEq(t, strings.Join(got, ","), "2.png,2-2.png,2.png")
	mustEq(t, which(top, round, "m1/a"), "2.png") // made again: the same picture
	// A template that stands the player: the batting cut-out.
	mustEq(t, which(top, matchgraphics.DefaultTemplate("teamsheet"), "m4/b"), "2-3.png")
	// A wicket: bowling. No bowling photo, so for a round photo the headshot comes first.
	wkt := matchgraphics.Card{Kind: "wicket_taken", Player: "Al Brown", PlayerID: "2"}
	p, cut := choosePlayerPicture(st, "Al Brown", "2", "bowling", true)
	if filepath.Base(p) != "2.png" || !cut || !strings.Contains(p, "bowling") {
		t.Errorf("standing, bowling: %s %v", p, cut)
	}
	p, _ = choosePlayerPicture(st, "Al Brown", "2", cardAction(wkt), false)
	if !strings.Contains(p, "bowling") {
		t.Errorf("round, bowling: the bowling cut-out beats the headshot: %s", p)
	}
	// A catch: no fielding pictures, so the headshot for a round photo, a cut-out to stand.
	ct := matchgraphics.Card{Kind: "wicket_taken", Player: "Al Brown", PlayerID: "2", Data: map[string]string{"credit": "keeper"}}
	if p, _ = choosePlayerPicture(st, "Al Brown", "2", cardAction(ct), false); !strings.Contains(p, "headshots") {
		t.Errorf("round, fielding: %s", p)
	}
	if p, cut = choosePlayerPicture(st, "Al Brown", "2", cardAction(ct), true); !cut {
		t.Errorf("standing, fielding: one of the other cut-outs: %s", p)
	}
	// Nobody's pictures but their own; and a headshot alone still works everywhere.
	if p, _ := choosePlayerPicture(st, "Tom Gostling", "3", "fielding", true); p != "" {
		t.Errorf("player 3 has none: %s", p)
	}
	pic(headshotsFolder(st), "3.png", false)
	if p, _ := choosePlayerPicture(st, "Tom Gostling", "3", "fielding", true); !strings.Contains(p, "headshots") {
		t.Errorf("headshot only: %s", p)
	}
	// Uploads: another picture each time, never in place of one.
	var buf bytes.Buffer
	pngenc.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	f, err := LibrarySave("player_fielding", "3", buf.Bytes())
	g, _ := LibrarySave("player_fielding", "3", buf.Bytes())
	if err != nil || f != "3.png" || g != "3-2.png" {
		t.Fatalf("saved %q %q %v", f, g, err)
	}
	if _, err := LibrarySave("player_fielding", "Nobody Atall", buf.Bytes()); err == nil {
		t.Error("a picture with no player's ID")
	}
	// The old Cut-out column moves in with the batting pictures.
	pic(playerCutoutsFolder(st), "5.png", true)
	MoveOldCutouts()
	if !fileExists(filepath.Join(bat, "5.png")) || fileExists(filepath.Join(playerCutoutsFolder(st), "5.png")) {
		t.Error("old cut-out not moved")
	}
}

func hasCutoutBox(t matchgraphics.Template) bool {
	for _, b := range t.Boxes {
		if b.Type == "image" && b.Image == "cutout" {
			return true
		}
	}
	return false
}

// Each fixture can have its own match sponsor (Fixtures ahead), for its graphics on any
// day; today's match without one keeps today's match sponsor; and today's match's is put
// on the stream as today's match sponsor.
func TestEachFixtureItsOwnSponsor(t *testing.T) {
	sandbox(t, "")
	os.MkdirAll(SponsorDir, 0o755)
	var buf bytes.Buffer
	pngenc.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	for _, n := range []string{"bakery", "garage", "pub"} {
		os.WriteFile(filepath.Join(SponsorDir, n+".png"), buf.Bytes(), 0o644)
	}
	setState(t, M{"pc_match_id": "100", "sponsor_id": "pub"})
	if r := setFixtureSponsor("200", "nobody"); gb(r, "ok", false) {
		t.Fatal("a sponsor with no logo")
	}
	if r := setFixtureSponsor("200", "bakery"); !gb(r, "ok", false) {
		t.Fatal(r)
	}
	has := func(matchID string) bool {
		pics := map[string]image.Image{}
		matchSponsors(pics, LoadState(), false, matchID)
		return pics["match_sponsor"] != nil
	}
	if !has("200") || has("300") || !has("100") || !has("") {
		t.Error("match sponsors: 200 its own, 300 none, today's today's")
	}
	mustEq(t, gs(LoadState(), "sponsor_id", ""), "pub") // not today's match: the stream's sponsor stays
	setFixtureSponsor("100", "garage")
	mustEq(t, gs(LoadState(), "sponsor_id", ""), "garage") // today's: on the stream too
	setFixtureSponsor("200", "")
	if has("200") {
		t.Error("taken off")
	}
}
