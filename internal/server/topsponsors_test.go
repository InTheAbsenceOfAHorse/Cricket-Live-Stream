package server

// The strip of sponsors along the top of the stream: whose player sponsors go on it, that
// nothing in the answer says whose they are, and what the real overlay draws.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func putSponsor(t *testing.T, name string) {
	t.Helper()
	dir := playerSponsorsFolder(LoadState())
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, name), tinyPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPlayerSponsorsAreTodaysXIsOnly(t *testing.T) {
	s := newTestServer(t, "secret") // open: the overlay has no login
	teamSheets(t, []string{"Alan Brown", "Milo Nicholls", "Carl Dent"}, []string{"Rob Vale"})
	// The club's list: the brother who isn't playing is on it.
	setState(t, M{"home_club_id": "4772"})
	list := `{"club":"4772","players":[{"id":"1","name":"Alan Brown"},{"id":"2","name":"Milo Nicholls"},{"id":"3","name":"Carl Dent"},{"id":"50","name":"Marcus Nicholls"}]}`
	if err := os.WriteFile(clubPlayersFile(), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	putSponsor(t, "1.png")               // Alan Brown, by his PlayCricket ID
	putSponsor(t, "Carl Dent.png")       // by name
	putSponsor(t, "Marcus Nicholls.png") // Milo's brother, not playing
	putSponsor(t, "99.png")              // a player who isn't in today's team
	putSponsor(t, "Rob Vale.png")        // the opposition's
	setPlayerSponsorName("3", " Dent & Son ")
	setPlayerSponsorName("2", "Name Only Ltd") // Milo's: a name, no logo
	setPlayerSponsorName("99", "Not Playing Ltd")
	got := func() string {
		st, d := s.getJSON("/player-sponsors/today")
		mustEq(t, st, 200)
		var out []string
		for _, x := range gl(d, "sponsors") {
			p := x.(M)
			tok := gs(p, "logo", "")
			if tok != "" {
				if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(tok) {
					t.Errorf("a logo's address says more than it should: %v", tok)
				}
				if r := s.get("/player-sponsors/logo/" + tok); r.status != 200 {
					t.Errorf("logo %v: %d", tok, r.status)
				}
				tok = "logo"
			}
			out = append(out, gs(p, "player", "")+"|"+gs(p, "name", "")+"|"+tok)
		}
		return strings.Join(out, "; ")
	}
	mustEq(t, got(), "Alan Brown||logo; Milo Nicholls|Name Only Ltd|; Carl Dent|Dent & Son|logo")
	// A junior match: the stream's labels, never a surname.
	setState(t, M{"junior_mode": true})
	mustEq(t, got(), "Alan B||logo; Milo N|Name Only Ltd|; Carl D|Dent & Son|logo")
	for _, bad := range []string{"1", "99", "..%2f1.png", ""} {
		if r := s.get("/player-sponsors/logo/" + bad); r.status != 404 {
			t.Errorf("/player-sponsors/logo/%s: %d, want 404", bad, r.status)
		}
	}
}

func TestPlayerSponsorsWithNoTeamSheet(t *testing.T) {
	s := newTestServer(t, "")
	teamSheets(t, nil, nil)
	putSponsor(t, "1.png")
	_, d := s.getJSON("/player-sponsors/today")
	if len(gl(d, "sponsors")) != 0 {
		t.Errorf("logos with no team sheet: %v", d)
	}
}

// The bar in the real overlay: what's on it a few seconds in, when only this is set.
func topSponsorShown(t *testing.T, state M) string {
	t.Helper()
	dom, _ := renderInBrowserWith(t, "/overlay", 6*time.Second, func(string) {
		teamSheets(t, []string{"Alan Brown"}, []string{"Rob Vale"})
		setState(t, state)
	})
	m := regexp.MustCompile(`id="top-sponsors"[^>]*>(.*?)</div>`).FindStringSubmatch(dom)
	if m == nil {
		t.Fatal("no #top-sponsors on the page")
	}
	return strings.TrimSpace(regexp.MustCompile(`(<[^>]*>)+`).ReplaceAllString(m[1], " "))
}

func TestTopSponsorsInTheOverlay(t *testing.T) {
	for _, c := range []struct {
		state M
		want  string
	}{
		{M{"club_sponsor_name": "Tamar Motors", "youth_sponsor_name": "Devon Dairies"}, "Main Sponsor Tamar Motors"},
		{M{"club_sponsor_name": "Tamar Motors", "youth_sponsor_name": "Devon Dairies", "junior_mode": true}, "Junior Sponsor Devon Dairies"},
		{M{"player_sponsor_names": M{"1": "Vale Bakery"}, "junior_mode": true}, "Alan B Sponsored By Vale Bakery"},
		// The main sponsor never stands in for a junior sponsor that isn't set.
		{M{"club_sponsor_name": "Tamar Motors", "junior_mode": true}, ""},
		{M{"club_sponsor_name": "Tamar Motors", "graphics_top_sponsors": false}, ""},
	} {
		if got := topSponsorShown(t, c.state); got != c.want {
			t.Errorf("%v: %q, want %q", c.state, got, c.want)
		}
	}
}

func TestTopSponsorsOrder(t *testing.T) {
	var got []string
	runJS(t, overlayFunctions(t, "topSponsorItem", "nextTopSponsor")+`
var TOP_SPONSOR_ORDER = ['club', 'stream', 'match', 'player'];
function round(c, players, n) {
  var out = [], at = 0, turn = 0;
  for (var i = 0; i < n; i++) {
    var x = nextTopSponsor(c, players, at, turn);
    if (!x) { out.push('-'); continue; }
    out.push(x.item.label + ': ' + x.item.name); at = x.place + 1; if (x.player) turn++;
  }
  return out.join(', ');
}
var c = {club_sponsor_name: 'A', stream_sponsor_name: 'B', sponsor_name: 'C'};
var p = [{player: 'Matt Heuschneider', name: 'D'}, {player: 'Carl Dent', name: 'E'}];
console.log(JSON.stringify([round(c, p, 8), round({sponsor_name: 'C'}, [], 2), round({}, [], 1)]));`, &got)
	want := []string{
		"Main Sponsor: A, Streaming Sponsor: B, Match Sponsor: C, Matt Heuschneider Sponsored By: D, " +
			"Main Sponsor: A, Streaming Sponsor: B, Match Sponsor: C, Carl Dent Sponsored By: E",
		"Match Sponsor: C, Match Sponsor: C", "-"}
	for i := range want {
		mustEq(t, got[i], want[i])
	}
}

// The name beside a match sponsor's logo is that logo's, never the last one's.
func TestFixtureSponsorNameGoesWithItsLogo(t *testing.T) {
	st := M{"sponsor_id": "3", "sponsor_name": "Last Week Ltd", "club_sponsors_other": "Smith & Sons | 4",
		"sponsor_names": M{"5": "The Plough"}}
	mustEq(t, FixtureSponsorName(st, "3"), "Last Week Ltd")
	mustEq(t, FixtureSponsorName(st, "4"), "Smith & Sons")
	mustEq(t, FixtureSponsorName(st, "5"), "The Plough")
	mustEq(t, FixtureSponsorName(st, "6"), "")
}
