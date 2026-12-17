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

// A player with a cut-out stands on the team sheet (the photo's left out where the
// template has room for the cut-out); a player with only a photo keeps the round photo.
func TestCutoutTakesThePhotosPlaceWhereThereIsRoom(t *testing.T) {
	sandbox(t, "")
	st := LoadState()
	png := func(dir, id string) {
		os.MkdirAll(dir, 0o755)
		var buf bytes.Buffer
		pngenc.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
		os.WriteFile(filepath.Join(dir, id+".png"), buf.Bytes(), 0o644)
	}
	png(headshotsFolder(st), "2")
	png(playerCutoutsFolder(st), "2")
	png(headshotsFolder(st), "3")
	sheetT := matchgraphics.DefaultTemplate("teamsheet")
	pics := map[string]image.Image{}
	playerPictures(pics, st, sheetT, "Al Brown", "2")
	if pics["cutout"] == nil || pics["photo"] != nil {
		t.Fatalf("with a cut-out: %v", pics)
	}
	pics = map[string]image.Image{}
	playerPictures(pics, st, sheetT, "Tom Gostling", "3")
	if pics["cutout"] != nil || pics["photo"] == nil {
		t.Fatalf("photo only: %v", pics)
	}
	// A template with no room for a cut-out keeps the photo.
	pics = map[string]image.Image{}
	playerPictures(pics, st, matchgraphics.DefaultTemplate("top_scorer"), "Al Brown", "2")
	if pics["photo"] == nil {
		t.Fatal("top scorer lost its photo")
	}
	// The cut-outs are a library kind of their own, saved under the player's ID.
	if _, err := libraryKindFor("player_cutouts"); err != nil {
		t.Fatal("no player_cutouts library kind")
	}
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
