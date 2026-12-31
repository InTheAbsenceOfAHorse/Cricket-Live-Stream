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
	st, d := s.getJSON("/player-sponsors/today")
	mustEq(t, st, 200)
	logos := gl(d, "logos")
	if len(logos) != 2 {
		t.Fatalf("logos %v, want Alan Brown's and Carl Dent's", logos)
	}
	for _, l := range logos {
		if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(l.(string)) {
			t.Errorf("a logo's address says more than it should: %v", l)
		}
		if r := s.get("/player-sponsors/logo/" + l.(string)); r.status != 200 {
			t.Errorf("logo %v: %d", l, r.status)
		}
	}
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
	if len(gl(d, "logos")) != 0 {
		t.Errorf("logos with no team sheet: %v", d)
	}
}

// What the strip's labels are in the real overlay, in an adult and a junior match.
func topSponsorLabels(t *testing.T, state M) string {
	t.Helper()
	dom, _ := renderInBrowserWith(t, "/overlay", 4*time.Second, func(string) {
		teamSheets(t, []string{"Alan Brown"}, []string{"Rob Vale"})
		putSponsor(t, "1.png")
		st := M{"club_sponsor_name": "Tamar Motors", "sponsor_name": "Acme Builders", "youth_sponsor_name": "Devon Dairies"}
		for k, v := range state {
			st[k] = v
		}
		setState(t, st)
	})
	var out []string
	for _, m := range regexp.MustCompile(`class="top-sponsor-label">([^<]*)</div><div class="top-sponsor-mark"[^>]*>(?:<span>([^<]*)|<img)`).FindAllStringSubmatch(dom, -1) {
		out = append(out, strings.TrimSpace(m[1]+" "+m[2]))
	}
	return strings.Join(out, ", ")
}

func TestTopSponsorsInTheOverlay(t *testing.T) {
	for _, c := range []struct {
		state M
		want  string
	}{
		{nil, "Main sponsor Tamar Motors, Match sponsor Acme Builders, Player sponsor"},
		{M{"junior_mode": true}, "Junior sponsor Devon Dairies, Match sponsor Acme Builders, Player sponsor"},
		// The main sponsor never stands in for a youth sponsor that isn't set.
		{M{"junior_mode": true, "youth_sponsor_name": ""}, "Match sponsor Acme Builders, Player sponsor"},
		{M{"graphics_top_sponsors": false}, ""},
	} {
		if got := topSponsorLabels(t, c.state); got != c.want {
			t.Errorf("%v: %q, want %q", c.state, got, c.want)
		}
	}
}
