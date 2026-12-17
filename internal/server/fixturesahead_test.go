package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The club's coming matches, every side, from PlayCricket's season list: today's and
// later only, ours only, home or away, with the times a poster would say.
func TestFixturesAheadAndTheFixtureListGraphic(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772", "home_team": "Old Buckenham CC"})
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format("02/01/2006") }
	asked := 0
	saved := pcGetJSON
	t.Cleanup(func() { pcGetJSON = saved; fixturesCache.key = "" })
	pcGetJSON = func(u string, _ time.Duration) (M, error) {
		asked++
		if !strings.Contains(u, "matches.json") || !strings.Contains(u, "site_id=4772") {
			t.Errorf("asked %s", u)
		}
		return M{"matches": []any{
			M{"id": 1, "match_date": day(-1), "home_club_id": "4772", "away_club_id": "9", "home_team_name": "1st XI"},
			M{"id": 2, "match_date": day(3), "match_time": "13:30", "home_club_id": "4772", "away_club_id": "9",
				"home_team_name": "1st XI", "away_club_name": "Garboldisham CC", "away_team_name": "1st XI", "competition_name": "Premier Division"},
			M{"id": 3, "match_date": day(3), "match_time": "13:00", "home_club_id": "50", "away_club_id": "4772",
				"away_team_name": "2nd XI", "home_club_name": "Attleborough CC, Norfolk", "home_team_name": "2nd XI"},
			M{"id": 4, "match_date": day(4), "match_time": "10:00", "home_club_id": "4772", "away_club_id": "60",
				"home_team_name": "Under 11", "away_club_name": "Diss CC", "away_team_name": "Under 11"},
			M{"id": 7, "match_date": day(5), "home_club_id": "4772", "away_club_id": "61", "home_team_name": "Twenty20",
				"away_club_name": "Halstead CC, Essex", "away_team_name": "High Street Rangers"},
			M{"id": 5, "match_date": day(3), "home_club_id": "70", "away_club_id": "80"},
			M{"id": 6, "match_date": day(40), "home_club_id": "4772", "away_club_id": "9", "home_team_name": "1st XI"},
		}}, nil
	}
	out, status := upcomingFixtures(14, false)
	if status != 200 {
		t.Fatal(out)
	}
	fs := out["fixtures"].([]M)
	var got []string
	for _, f := range fs {
		got = append(got, gs(f, "id", "")+" "+gs(f, "team", "")+" v "+gs(f, "opp", "")+" "+gs(f, "venue", ""))
	}
	mustEq(t, strings.Join(got, " | "), "3 2nd XI v Attleborough CC Away | 2 1st XI v Garboldisham CC Home | "+
		"4 Under 11 v Diss CC Home | 7 Twenty20 v Halstead CC High Street Rangers Home")
	mustEq(t, gi(out, "later", 0), 1)
	if !gb(fs[2], "junior", false) || gb(fs[0], "junior", false) {
		t.Error("junior side not marked")
	}
	// A chosen week: from and to both included, and a match earlier this week (yesterday's)
	// still there; nothing from further back.
	iso := func(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }
	wk, status := fixturesBetween(iso(-1), iso(4), false)
	if status != 200 {
		t.Fatal(wk)
	}
	got = nil
	for _, f := range wk["fixtures"].([]M) {
		got = append(got, gs(f, "id", ""))
	}
	mustEq(t, strings.Join(got, ","), "1,3,2,4")
	mustEq(t, gi(wk, "later", 0), 2)
	if _, status := fixturesBetween(iso(4), iso(1), false); status != 400 {
		t.Error("a to date before the from date")
	}
	upcomingFixtures(30, false)
	if asked != 1 && !(time.Now().Month() >= time.October && asked == 2) {
		t.Errorf("asked PlayCricket %d times: the list is kept", asked)
	}

	// The graphic: one day's two matches, the date once at the top. Their badges aren't
	// on the laptop, so each match's PlayCricket page is asked for them first.
	var pages []string
	badgePageGet = func(id string) (string, error) { pages = append(pages, id); return "", errors.New("offline") }
	r, status := makeFixtureList(M{"ids": []any{"2", "3"}})
	mustEq(t, strings.Join(pages, ","), "3,2")
	if status != 200 {
		t.Fatal(r)
	}
	card := fixtureListCard([]M{fs[0], fs[1]}, "Old Buckenham CC")
	mustEq(t, card.Data["lines"], "2nd XI v Attleborough CC (A) · 1pm\n1st XI v Garboldisham CC (H) · 1.30pm")
	mustEq(t, card.Data["dates"], time.Now().AddDate(0, 0, 3).Format("Monday 2 January"))
	mustEq(t, card.Data["match_2"], "1st XI v Garboldisham CC (H)")
	mustEq(t, card.Data["when_2"], time.Now().AddDate(0, 0, 3).Format("Mon 2 Jan")+" · 1.30pm")
	if _, err := os.Stat(filepath.Join(graphicsOutRoot(), gs(r, "folder", ""), "fixture-list.png")); err != nil {
		t.Fatal(err)
	}
	// Two days: each line names its day.
	card = fixtureListCard(fs, "Old Buckenham CC")
	if !strings.HasPrefix(card.Data["line_3"], time.Now().AddDate(0, 0, 4).Format("Mon 2 Jan")+" · Under 11 v Diss CC") {
		t.Error(card.Data["line_3"])
	}
	// Refused: nothing ticked, too many, or one PlayCricket no longer lists.
	if _, st := makeFixtureList(M{"ids": []any{}}); st != 400 {
		t.Error("nothing ticked")
	}
	many := []any{}
	for i := 0; i < fixturesMax+1; i++ {
		many = append(many, i)
	}
	if _, st := makeFixtureList(M{"ids": many}); st != 400 {
		t.Error("too many")
	}
	if _, st := makeFixtureList(M{"ids": []any{"2", "99"}}); st != 409 {
		t.Error("an unknown fixture")
	}
}

// A laptop at every match: which of today's matches this one follows. The only match is
// settled; of several, today's choice is, and otherwise the best guess is offered first
// (the side followed last time, then a home match to stream, an away one in social media
// mode, the ground filter's), never settled.
func TestPickTodaysMatch(t *testing.T) {
	first := M{"id": 1, "home_club_id": "4772", "home_team_name": "1st XI", "away_club_name": "Diss CC", "ground_name": "Main"}
	second := M{"id": 2, "home_club_id": "60", "home_club_name": "Attleborough CC", "away_club_id": "4772", "away_team_name": "2nd XI"}
	u13 := M{"id": 3, "home_club_id": "4772", "home_team_name": "Under 13", "away_club_name": "Dereham CC", "ground_name": "Second ground"}
	all := []M{first, second, u13}
	pick := func(st M, social bool) string {
		m, settled := PickTodaysMatch(all, "4772", st, social)
		return anyStr(m, "id", "") + map[bool]string{true: " settled", false: ""}[settled]
	}
	if m, settled := PickTodaysMatch([]M{second}, "4772", M{}, false); anyStr(m, "id", "") != "2" || !settled {
		t.Error("the only match is this laptop's, home or away")
	}
	mustEq(t, pick(M{}, false), "1")
	mustEq(t, pick(M{}, true), "2")
	mustEq(t, pick(M{"ground_filter": "second"}, false), "3")
	mustEq(t, pick(M{"follow_team": "2nd XI"}, false), "2")
	mustEq(t, pick(M{"follow_match": time.Now().Format("2006-01-02") + ":3"}, false), "3 settled")
	mustEq(t, pick(M{"follow_match": "2000-01-01:3"}, false), "1")
	mustEq(t, TodaysMatchLabel(second, "4772"), "2nd XI v Attleborough CC (away)")

	// The panel's choice is kept for the day, with the side for next time.
	sandbox(t, "")
	setState(t, M{"playcricket_api_key": "k", "home_club_id": "4772"})
	saved := pcGetJSON
	t.Cleanup(func() { pcGetJSON = saved })
	today := time.Now().Format("02/01/2006")
	pcGetJSON = func(string, time.Duration) (M, error) {
		var ms []any
		for _, m := range all {
			c := shallow(m)
			c["match_date"] = today
			ms = append(ms, c)
		}
		return M{"matches": ms}, nil
	}
	r := FetchTodaysMatch("k", "4772")
	if anyStr(r, "match_id", "") != "1" || gb(r, "settled", true) || len(r["choices"].([]M)) != 3 {
		t.Fatalf("%v", r)
	}
	s := serve(t)
	if _, out := s.getJSON("/match/fetch?choose=2"); !gb(out, "ok", false) {
		t.Fatalf("%v", out)
	}
	st := LoadState()
	mustEq(t, gs(st, "follow_match", ""), time.Now().Format("2006-01-02")+":2")
	mustEq(t, gs(st, "follow_team", ""), "2nd XI")
	mustEq(t, gs(st, "pc_match_id", ""), "2")
}
