package server

// The sponsor strap's club sponsors: which sponsors a strap's slots name, the airtime
// each of them is credited with, and a player's own sponsor's logo.

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClubSponsorLinesReadLikeTheOverlay(t *testing.T) {
	got := clubSponsorLines("Smith & Sons | 4\r\n\n  The Plough Inn  \n| 7\nNo Logo Ltd |\n")
	want := [][2]string{{"Smith & Sons", "4"}, {"The Plough Inn", ""}, {"", "7"}, {"No Logo Ltd", ""}}
	eqv(t, len(got), len(want))
	for i := range want {
		eqv(t, got[i], want[i], i)
	}
}

func TestSponsorSlotsNameSponsorsFromState(t *testing.T) {
	st := M{"club_sponsor_name": "Tamar Motors", "sponsor_name": "Acme Builders",
		"youth_sponsor_name": "Devon Dairies", "club_sponsors_other": "Smith & Sons | 4\nThe Plough Inn | 5"}
	eqv(t, sponsorsForSlots(st, []string{"main", "match", "other:1"}), []string{"Tamar Motors", "Acme Builders", "The Plough Inn"})
	eqv(t, sponsorsForSlots(st, []string{"main", "match", "youth"}), []string{"Tamar Motors", "Acme Builders", "Devon Dairies"})
	// An overlay from before the club sponsors names no slots: the match sponsor alone.
	eqv(t, sponsorsForSlots(st, nil), []string{"Acme Builders"})
	// Nothing the request says becomes a name: unknown and out-of-range slots are dropped.
	eqv(t, len(sponsorsForSlots(st, []string{"other:9", "other:-1", "Evil Corp", "other:x"})), 0)
	// The same sponsor in two slots is credited once.
	eqv(t, sponsorsForSlots(M{"club_sponsor_name": "Acme Builders", "sponsor_name": "Acme Builders"},
		[]string{"main", "match"}), []string{"Acme Builders"})
}

func TestAirtimeCreditsEverySponsorOnTheStrap(t *testing.T) {
	airSandbox(t)
	setState(t, M{"club_sponsor_name": "Tamar Motors", "sponsor_name": "Acme Builders",
		"club_sponsors_other": "Smith & Sons | 4\nThe Plough Inn | 5"})
	SponsorAirtimeEventFor("show", airT0, []string{"main", "match", "other:0"})
	SponsorAirtimeEventFor("hide", airT0+7, nil)
	SponsorAirtimeEventFor("show", airT0+60, []string{"main", "match", "other:1"})
	SponsorAirtimeEventFor("hide", airT0+65, nil)
	secs := map[string]any{}
	for _, s := range gl(SponsorAirtimeSummary(airDay), "sponsors") {
		secs[gs(s.(M), "sponsor", "")] = s.(M)["on_air_sec"]
	}
	eqv(t, len(secs), 4)
	eqv(t, secs["Tamar Motors"], 12)
	eqv(t, secs["Acme Builders"], 12)
	eqv(t, secs["Smith & Sons"], 7)
	eqv(t, secs["The Plough Inn"], 5)
}

func TestThePostedSlotsReachTheAirtime(t *testing.T) {
	airSandbox(t)
	setState(t, M{"club_sponsor_name": "Tamar Motors", "sponsor_name": "Acme Builders"})
	s := &testServer{t: t}
	srv := httptest.NewServer(Handler{})
	t.Cleanup(srv.Close)
	s.srv, s.addr = srv, strings.TrimPrefix(srv.URL, "http://")
	st, _ := s.postJSON("/sponsor/airtime", M{"event": "show", "slots": []any{"main", "match"}},
		map[string]string{"Origin": srv.URL})
	mustEq(t, st, 200)
	sponsorAirMu.Lock()
	open := sponsorAirOpen
	sponsorAirMu.Unlock()
	if open == nil {
		t.Fatal("no appearance open")
	}
	eqv(t, open.sponsors, []string{"Tamar Motors", "Acme Builders"})
}

// A player's sponsor's logo, named after the player like their photo, is found by the
// scorebar's name for them, and the Pictures tab says which players still need one.
func TestPlayerSponsorFoundLikeAHeadshot(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"roster": M{"7": "John Walker", "11": "Sam Penberthy"}})
	pic := tinyPNG(t)
	if st, d := s.addPicture("player_sponsors", "John Walker", pic, nil); st != 200 || d["file"] != "John Walker.png" {
		t.Fatalf("player sponsor: %d %v", st, d)
	}
	if r := s.get("/player-sponsor/WALKER"); r.status != 200 || !bytes.Equal(r.body, pic) {
		t.Errorf("the overlay doesn't find J Walker's sponsor: %d", r.status)
	}
	if r := s.get("/player-sponsor/PENBERTHY"); r.status != 404 {
		t.Errorf("a player with no sponsor: %d, want 404", r.status)
	}
	if r := s.get("/headshot/WALKER"); r.status == 200 {
		t.Error("a sponsor's logo was served as the player's photo")
	}
	_, list := s.getJSON("/library?kind=player_sponsors")
	has := map[string]bool{}
	for _, p := range list["squad"].([]any) {
		has[p.(M)["name"].(string)] = p.(M)["has"].(bool)
	}
	if !has["John Walker"] || has["Sam Penberthy"] {
		t.Errorf("squad sponsor status %v", has)
	}
}
