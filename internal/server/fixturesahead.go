package server

// Fixtures ahead (the Social Media tab's Before the game): the club's coming matches from
// PlayCricket's fixture list, every side, so the pre-match graphics (the fixture, the team
// sheet) are made days ahead from a list rather than a pasted link, and a fixture list
// graphic shows several matches at once (a weekend's, across the club's sides). The rest
// of the app only ever looks at today's match.

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cricketstream/internal/matchgraphics"
)

// fixturesMax: the most matches on one fixture list graphic (more don't read on a phone).
const fixturesMax = matchgraphics.FixtureListMax

var fixturesCache struct {
	sync.Mutex
	key  string
	at   time.Time
	list []M
}

// fixturesAll is the club's fixtures from a week ago on (a Monday-to-Monday week asked for
// on a Thursday still has its Monday), this season and (late in the year)
// next season's too, kept 30 minutes: PlayCricket's list is a whole season per request.
func fixturesAll(force bool) ([]M, error) {
	st := LoadState()
	key, club := trim(gs(st, "playcricket_api_key", "")), trim(gs(st, "home_club_id", ""))
	if key == "" {
		return nil, fmt.Errorf("add the club's PlayCricket API key first (Setup)")
	}
	if club == "" {
		return nil, fmt.Errorf("add the club's PlayCricket ID first (Setup)")
	}
	now := time.Now()
	fixturesCache.Lock()
	defer fixturesCache.Unlock()
	if !force && fixturesCache.key == club && now.Sub(fixturesCache.at) < 30*time.Minute {
		return fixturesCache.list, nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	years := []int{now.Year()}
	if now.Month() >= time.October {
		years = append(years, now.Year()+1) // next season's fixtures appear over the winter
	}
	var list []M
	var lastErr error
	got := false
	seen := map[string]bool{} // a match in both seasons' lists is one match
	for _, y := range years {
		data, err := pcGetJSON(fmt.Sprintf("https://play-cricket.com/api/v2/matches.json?api_token=%s&site_id=%s&season=%d",
			key, club, y), 20*time.Second)
		if err != nil {
			lastErr = err // pcGetJSON's errors never carry the key (scrubURLError)
			continue
		}
		got = true
		for _, m := range toMs(gl(data, "matches")) {
			if f := fixtureAhead(m, club, today.AddDate(0, 0, -7)); f != nil && !seen[gs(f, "id", "")] {
				seen[gs(f, "id", "")] = true
				list = append(list, f)
			}
		}
	}
	if !got {
		return nil, fmt.Errorf("PlayCricket didn't answer: %v", lastErr)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := gs(list[i], "iso", "")+gs(list[i], "time", ""), gs(list[j], "iso", "")+gs(list[j], "time", "")
		if a != b {
			return a < b
		}
		return gs(list[i], "team", "") < gs(list[j], "team", "")
	})
	fixturesCache.key, fixturesCache.at, fixturesCache.list = club, now, list
	return list, nil
}

// fixtureAhead is one of PlayCricket's matches as the panel lists it, or nil (another
// club's, before today, or with no date).
func fixtureAhead(m M, club string, today time.Time) M {
	d, err := time.ParseInLocation("02/01/2006", gs(m, "match_date", ""), time.Local)
	if err != nil || d.Before(today) {
		return nil
	}
	home := anyStr(m, "home_club_id", "") == club
	if !home && anyStr(m, "away_club_id", "") != club {
		return nil
	}
	us, them := "home", "away"
	if !home {
		us, them = "away", "home"
	}
	team := trim(gs(m, us+"_team_name", ""))
	if team == "" {
		team = trim(gs(m, us+"_club_name", ""))
	}
	// PlayCricket names some clubs with their county ("Garboldisham CC, Norfolk"); a
	// poster doesn't. Their side only where it isn't the same as ours ("Diss CC" for our
	// Under 11 v theirs, "Halstead CC High Street Rangers" for our Twenty20).
	opp, _, _ := strings.Cut(trim(gs(m, them+"_club_name", "")), ",")
	opp = trim(opp)
	if t := trim(gs(m, them+"_team_name", "")); opp == "" || (t != "" && !strings.EqualFold(t, team) && !strings.EqualFold(t, "1st XI")) {
		opp = strings.TrimSpace(opp + " " + t)
	}
	venue := "Home"
	if !home {
		venue = "Away"
	}
	return M{"id": anyStr(m, "id", ""), "date": d.Format("02/01/2006"), "iso": d.Format("2006-01-02"),
		"day": d.Format("Mon 2 Jan"), "time": trim(gs(m, "match_time", "")), "time_label": fixtureTime(gs(m, "match_time", "")),
		"team": team, "opp": opp, "opp_club_id": anyStr(m, them+"_club_id", ""),
		// For fetching a missing badge from the match's PlayCricket page.
		"home_id": anyStr(m, "home_club_id", ""), "away_id": anyStr(m, "away_club_id", ""),
		"home_name": trim(gs(m, "home_club_name", "")), "away_name": trim(gs(m, "away_club_name", "")),
		"venue": venue, "competition": trim(gs(m, "competition_name", "")), "ground": trim(gs(m, "ground_name", "")),
		"junior": LooksJunior(team, gs(m, us+"_club_name", "")+" "+team)}
}

// upcomingFixtures is GET /fixtures/upcoming?days=&force=: the club's matches in the next
// days (14 if not said, 1 to 120).
func upcomingFixtures(days int, force bool) (M, int) {
	if days < 1 || days > 120 {
		days = 14
	}
	now := time.Now()
	return fixturesBetween(now.Format("2006-01-02"), now.AddDate(0, 0, days).Format("2006-01-02"), force)
}

// fixturesBetween is GET /fixtures/upcoming?from=&to=: the club's matches on those dates,
// both included (the panel's week is Monday to Sunday). From goes back a week at
// most: the list holds nothing older.
func fixturesBetween(from, to string, force bool) (M, int) {
	f0, err1 := time.Parse("2006-01-02", from)
	t0, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil || t0.Before(f0) || t0.Sub(f0) > 366*24*time.Hour {
		return M{"ok": false, "error": "Choose a from date and a to date after it."}, 400
	}
	list, err := fixturesAll(force)
	if err != nil {
		return M{"ok": false, "error": capitalise(err.Error()) + "."}, 400
	}
	out, later := []M{}, 0
	st := LoadState()
	sponsors := gm(st, "fixture_sponsors")
	for _, f := range list {
		switch iso := gs(f, "iso", ""); {
		case iso > to:
			later++
		case iso >= from:
			f = shallow(f) // the list is kept for 30 minutes: never change its maps
			f["sponsor"] = gs(sponsors, gs(f, "id", ""), "")
			f["sponsor_name"] = ""
			if id := gs(f, "sponsor", ""); id != "" {
				f["sponsor_name"] = sponsorImageName(st, id)
			}
			out = append(out, f)
		}
	}
	return M{"ok": true, "fixtures": out, "from": from, "to": to, "later": later}, 200
}

// fixtureTime is PlayCricket's "13:30" as a poster says it: "1.30pm" ("" when unset).
func fixtureTime(t string) string {
	if p, err := time.Parse("15:04", trim(t)); err != nil || (p.Hour() == 0 && p.Minute() == 0) {
		return ""
	}
	return matchgraphics.PosterTime(t)
}

// fixtureListCard is the fixture_list graphic's words for these fixtures, in order: the
// dates once at the top when they share a day, else each line names its day.
func fixtureListCard(fs []M, club string) matchgraphics.Card {
	days := map[string]bool{}
	for _, f := range fs {
		days[gs(f, "iso", "")] = true
	}
	first, _ := time.Parse("2006-01-02", gs(fs[0], "iso", ""))
	last, _ := time.Parse("2006-01-02", gs(fs[len(fs)-1], "iso", ""))
	dates := first.Format("Monday 2 January")
	switch {
	case len(days) == 1:
	case first.Month() == last.Month():
		dates = first.Format("Mon 2") + " – " + last.Format("Mon 2 January")
	default:
		dates = first.Format("Mon 2 Jan") + " – " + last.Format("Mon 2 Jan")
	}
	d := map[string]string{"club": club, "title": "Fixtures", "dates": dates, "count": fmt.Sprint(len(fs))}
	var lines []string
	for i, f := range fs {
		match := fmt.Sprintf("%s v %s (%s)", gs(f, "team", ""), gs(f, "opp", ""), gs(f, "venue", "")[:1])
		when := gs(f, "day", "")
		if t := fixtureTime(gs(f, "time", "")); t != "" {
			when += " · " + t
		}
		l := match
		if len(days) > 1 {
			l = gs(f, "day", "") + " · " + l
		}
		if t := fixtureTime(gs(f, "time", "")); t != "" {
			l += " · " + t
		}
		lines = append(lines, l)
		n := i + 1
		d[fmt.Sprintf("line_%d", n)], d[fmt.Sprintf("match_%d", n)], d[fmt.Sprintf("when_%d", n)] = l, match, when
	}
	d["lines"] = strings.Join(lines, "\n")
	return matchgraphics.Card{Kind: "fixture_list", File: "fixture-list", Data: d, Ours: true,
		Title: "Fixture list: " + dates}
}

// makeFixtureList is POST /graphics/fixture_list {ids}: one graphic listing those fixtures
// (PlayCricket match IDs from /fixtures/upcoming), saved like the other match graphics.
func makeFixtureList(d M) (M, int) {
	var ids []string
	for _, v := range gl(d, "ids") {
		if s := trim(fmt.Sprint(v)); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) == 0 {
		return M{"ok": false, "error": "Tick the fixtures to put on it."}, 400
	}
	if len(ids) > fixturesMax {
		return M{"ok": false, "error": fmt.Sprintf("At most %d fixtures fit on one graphic: untick some, or make two.", fixturesMax)}, 400
	}
	all, err := fixturesAll(false)
	if err != nil {
		return M{"ok": false, "error": capitalise(err.Error()) + "."}, 400
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var fs []M
	for _, f := range all {
		if want[gs(f, "id", "")] {
			fs = append(fs, f)
		}
	}
	if len(fs) != len(want) {
		return M{"ok": false, "error": "Some of those fixtures aren't on PlayCricket's list any more: refresh the list."}, 409
	}
	st := LoadState()
	club := gsOr(st, "home_team", gs(st, "name", ""))
	card := fixtureListCard(fs, club)
	s := graphicsStore()
	t, err := s.Load("fixture_list")
	if err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	pics := map[string]image.Image{"our_badge": clubBadge(logosFolder(st), trim(gs(st, "home_club_id", "")), club)}
	// Each line's opposition badge: one the laptop hasn't got yet is fetched from that
	// match's PlayCricket page first (badgefetch.go: only ever adds a missing badge).
	for i, f := range fs {
		opp := gs(f, "opp_club_id", "")
		if badgeFile(logosFolder(st), opp) == "" && opp != "" {
			for _, r := range fetchMatchBadges(gs(f, "id", ""), gs(f, "home_id", ""), gs(f, "away_id", ""),
				gs(f, "home_name", ""), gs(f, "away_name", "")) {
				if r.Saved {
					say("  Club badge for %s (club %s) fetched from PlayCricket.", orDash(r.Club), r.ClubID)
				}
			}
		}
		if im := clubBadge(logosFolder(st), opp, gs(f, "opp", "")); im != nil {
			pics[fmt.Sprintf("opp_badge_%d", i+1)] = im
		}
	}
	// The main sponsor, or the youth sponsor when every match on it is a junior one.
	junior := true
	for _, f := range fs {
		junior = junior && gb(f, "junior", false)
	}
	sid := trim(gs(st, "club_sponsor_id", ""))
	if junior {
		sid = trim(gs(st, "youth_sponsor_id", ""))
	}
	if p := findSponsorImage(sid); sid != "" && p != "" {
		pics["club_sponsor"] = matchgraphics.DecodeImage(p)
	}
	png, err := renderGraphic(s, t, card, pics)
	if err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	folder := strings.TrimSpace(outNameJunk.Replace(gs(fs[0], "iso", "") + " Fixtures"))
	if gs(fs[0], "iso", "") != gs(fs[len(fs)-1], "iso", "") {
		folder = strings.TrimSpace(outNameJunk.Replace(gs(fs[0], "iso", "") + " to " + gs(fs[len(fs)-1], "iso", "") + " Fixtures"))
	}
	dir := filepath.Join(graphicsOutRoot(), folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	if err := os.WriteFile(filepath.Join(dir, card.File+".png"), png, 0o644); err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	say("  ✓  Fixture list graphic: %d fixtures, %s", len(fs), card.Data["dates"])
	return M{"ok": true, "folder": folder, "path": dir, "warnings": []string{},
		"files": []M{{"file": card.File + ".png", "kind": card.Kind, "title": card.Title,
			"template": map[bool]string{true: "built-in", false: "club"}[t.Default]}}}, 200
}
