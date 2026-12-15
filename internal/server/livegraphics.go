package server

// Graphics made during the match from the scorer's live feed, on the club's own templates
// (internal/matchgraphics, the "live" kinds): a wicket we take (the bowler, their figures
// O-M-R-W as they stood, the opposition's score, the bowler's sponsor), a wicket we lose
// (the batter, their score, ours) and the change of innings (who set the target and
// their score, with our main or youth sponsor when it was us). Saved in
// socials/match-graphics/<date> <us> v <them> live/, where the posting card finds them,
// and posted to the club's Instagram and X as they're made when the club has switched
// that on (live_graphics_post_instagram / _x; off by default: a public post nobody
// checked).
//
// Each graphic's file is its record: one that exists is never made (or posted) again, so
// a server restarted mid-match doesn't repeat a wicket. Junior match mode makes only the
// change of innings: the wicket graphics are about one named child (CLAUDE.md).

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"cricketstream/internal/matchgraphics"
)

type liveGfxPrevT struct {
	set                bool
	mid                string
	innings            int
	wkts, score, balls int
	remaining          int
	batting, bowling   string
	pair               map[string]M // name -> batter as last seen
	bowler             M
	inningsDone        bool
}

var (
	liveGfxMu   sync.Mutex
	liveGfxPrev liveGfxPrevT
	// liveGfxRun runs a graphic's making (and posting) off the /live request: a seam
	// tests swap to run it there and then.
	liveGfxRun   = func(fn func()) { liveGfxQueue <- fn }
	liveGfxQueue = make(chan func(), 64)
	liveGfxOnce  sync.Once
	liveGfxNow   = time.Now
	liveGfxMade  = func(liveCard) {} // a test's look at each graphic made
)

// startLiveGraphics works through the graphics one at a time, in order: two wickets in
// a ball are posted in the order they fell, and Instagram's minute-long post never
// overlaps another.
func startLiveGraphics() {
	liveGfxOnce.Do(func() {
		go func() {
			for fn := range liveGfxQueue {
				func() {
					defer func() {
						if r := recover(); r != nil {
							logServerError("live graphics", fmt.Errorf("%v", r))
						}
					}()
					fn()
				}()
			}
		}()
	})
}

// liveCard is one graphic due: its kind, file name, words and pictures' owners.
type liveCard struct {
	card    matchgraphics.Card
	caption string
	sponsor bool // the club's sponsor goes on it (our innings set the target)
}

// MakeLiveGraphics looks at one /live frame for a wicket or the end of the first innings.
// Never raises: it sits in the match-day loop.
func MakeLiveGraphics(state M) {
	defer func() { recover() }()
	innings := gi(state, "innings", 1)
	if innings == 0 {
		innings = 1
	}
	score, wkts := gi(state, "score", 0), gi(state, "wickets", 0)
	balls := oversToBalls(state["overs"])
	remaining := gi(state, "ballsRemaining", 0)
	mid := CurrentMatchID()
	batting, bowling := trim(gs(state, "battingTeamName", "")), trim(gs(state, "bowlingTeamName", ""))
	pair := map[string]M{}
	for _, k := range []string{"batter1", "batter2"} {
		b := gm(state, k)
		if n := cleanName(gs(b, "name", "")); n != "" {
			pair[n] = b
		}
	}
	bowler := gm(state, "bowler")

	liveGfxMu.Lock()
	defer liveGfxMu.Unlock()
	p := liveGfxPrev
	same := p.set && p.mid == mid
	done := same && p.innings == innings && p.inningsDone
	var due []liveCard
	st := LoadState()
	junior := juniorMode(st)
	common := liveCommon(st, batting, bowling)

	// The first innings over: all out, or its last ball bowled — or, if neither was seen,
	// the second innings under way.
	if innings == 1 && !done && (balls > 0 || score > 0) &&
		(wkts >= 10 || (remaining == 0 && same && p.innings == 1 && p.remaining > 0 && balls > p.balls)) {
		due = append(due, inningsCard(st, common, batting, bowling, score, wkts, balls))
		done = true
	}
	if same && innings == 2 && p.innings == 1 && !p.inningsDone {
		due = append(due, inningsCard(st, common, p.batting, p.bowling, p.score, p.wkts, p.balls))
	}

	if same && p.innings == innings && wkts > p.wkts && !junior {
		ours := liveOurs(batting, st)
		if ours {
			// Each batter who left the pair, with their score as last seen.
			w := p.wkts
			for n, b := range p.pair {
				if _, still := pair[n]; still || w >= wkts {
					continue
				}
				w++
				due = append(due, wicketLostCard(common, n, gs(b, "number", ""), gi(b, "runs", 0), gi(b, "balls", 0), innings, w, score, wkts, balls))
			}
		} else {
			name, b := cleanName(gs(bowler, "name", "")), bowler
			if prevName := cleanName(gs(p.bowler, "name", "")); prevName != "" && prevName != name && balls%6 == 0 && balls > p.balls {
				// The over's last ball: the feed has already moved on to the next bowler.
				// Finish the last one's figures from the score, as LogLiveFigures does.
				name = prevName
				b = M{"overs": ballsToOvers((oversToBalls(valOr(p.bowler, "overs", 0))/6 + 1) * 6),
					"maidens": gi(p.bowler, "maidens", 0), "runs": gi(p.bowler, "runs", 0) + max(score-p.score, 0),
					"wickets": gi(p.bowler, "wickets", 0) + (wkts - p.wkts), "number": gs(p.bowler, "number", "")}
			}
			out := ""
			for n, pb := range p.pair {
				if _, still := pair[n]; !still {
					out = strings.TrimSpace(fmt.Sprintf("%s %d", pyTitle(n), gi(pb, "runs", 0)))
				}
			}
			if name != "" {
				due = append(due, wicketTakenCard(common, name, b, out, innings, wkts, score, balls))
			}
		}
	}

	liveGfxPrev = liveGfxPrevT{set: true, mid: mid, innings: innings, wkts: wkts, score: score, balls: balls,
		remaining: remaining, batting: batting, bowling: bowling, pair: pair, bowler: bowler,
		inningsDone: done}
	if len(due) == 0 {
		return
	}
	folder := liveGraphicsFolder(common)
	for _, c := range due {
		c := c
		liveGfxRun(func() { makeLiveGraphic(st, folder, common, c) })
	}
}

// liveCommon is the fields every live graphic has, from the panel's settings and the
// feed's team names.
func liveCommon(st M, batting, bowling string) map[string]string {
	our, opp := trim(gs(st, "home_team", "")), ""
	switch {
	case liveOurs(batting, st):
		our, opp = orStr(batting, our), bowling
	case liveOurs(bowling, st):
		our, opp = orStr(bowling, our), batting
	default:
		opp = orStr(trim(gs(st, "away_team", "")), bowling)
	}
	now := liveGfxNow()
	c := map[string]string{"our_team": our, "opp_team": opp, "home_team": our, "away_team": opp,
		"competition": trim(gs(st, "competition_name", "")), "date": now.Format("Monday 2 January 2006"),
		"date_short": now.Format("02/01/2006"), "venue": "", "ground": "", "league": "", "our_side": "",
		"opp_side": "", "time": ""}
	return c
}

func withCommon(common map[string]string, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range common {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// livePlayer is a feed name as a full name where the club's lists know it.
func livePlayer(name, num string) (id, full, first, last string) {
	id, full = whoIs(name, num)
	if full == "" {
		full = name
	}
	if full == strings.ToUpper(full) {
		full = pyTitle(full) // the feed's capitals, as a name is written
	}
	first, last = matchgraphics.NameParts(full)
	return id, full, first, last
}

func wicketTakenCard(common map[string]string, name string, b M, out string, innings, wkts, score, balls int) liveCard {
	id, full, first, last := livePlayer(name, gs(b, "number", ""))
	overs := trim(fmt.Sprint(valOr(b, "overs", "0")))
	fig := fmt.Sprintf("%s-%d-%d-%d", overs, gi(b, "maidens", 0), gi(b, "runs", 0), gi(b, "wickets", 0))
	opp := fmt.Sprintf("%d/%d", score, wkts)
	data := withCommon(common, map[string]string{"name": full, "first_name": first, "last_name": last,
		"figures": fig, "overs": overs, "maidens": fmt.Sprint(gi(b, "maidens", 0)), "runs": fmt.Sprint(gi(b, "runs", 0)),
		"wickets": fmt.Sprint(gi(b, "wickets", 0)), "opp_score": opp, "opp_overs": ballsToOvers(balls) + " overs",
		"batter_out": out})
	return liveCard{card: matchgraphics.Card{Kind: "wicket_taken", File: fmt.Sprintf("i%d-w%02d-taken", innings, wkts),
		Title: fmt.Sprintf("Wicket: %s %s", full, fig), Data: data, Player: full, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("WICKET! %s strikes. Figures %s. %s %s (%s ov)", full, fig, common["opp_team"], opp, ballsToOvers(balls))}
}

func wicketLostCard(common map[string]string, name, num string, runs, faced, innings, w, score, wkts, balls int) liveCard {
	id, full, first, last := livePlayer(name, num)
	ours := fmt.Sprintf("%d/%d", score, wkts)
	data := withCommon(common, map[string]string{"name": full, "first_name": first, "last_name": last,
		"runs": fmt.Sprint(runs), "balls": fmt.Sprint(faced), "score_line": fmt.Sprintf("%d (%d)", runs, faced),
		"our_score": ours, "our_overs": ballsToOvers(balls) + " overs"})
	return liveCard{card: matchgraphics.Card{Kind: "wicket_lost", File: fmt.Sprintf("i%d-w%02d-lost", innings, w),
		Title: fmt.Sprintf("Wicket: %s %d", full, runs), Data: data, Player: full, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("Wicket. %s goes for %d (%d balls). %s %s (%s ov)", full, runs, faced, common["our_team"], ours, ballsToOvers(balls))}
}

func inningsCard(st M, common map[string]string, batting, bowling string, score, wkts, balls int) liveCard {
	sc := fmt.Sprint(score)
	if wkts < 10 {
		sc = fmt.Sprintf("%d/%d", score, wkts)
	}
	team, chasing := orStr(batting, common["our_team"]), orStr(bowling, common["opp_team"])
	needs := fmt.Sprintf("%s need %d to win", chasing, score+1)
	data := withCommon(common, map[string]string{"team": team, "score": sc, "overs": ballsToOvers(balls) + " overs",
		"target": fmt.Sprint(score + 1), "chasing": chasing, "needs": needs})
	return liveCard{card: matchgraphics.Card{Kind: "innings_break", File: "innings-1", Title: fmt.Sprintf("Innings break: %s %s", team, sc), Data: data},
		caption: fmt.Sprintf("Innings break. %s %s (%s ov). %s.", team, sc, ballsToOvers(balls), needs),
		sponsor: liveOurs(batting, st)}
}

func liveGraphicsFolder(common map[string]string) string {
	return strings.TrimSpace(outNameJunk.Replace(fmt.Sprintf("%s %s v %s live", liveGfxNow().Format("2006-01-02"),
		common["our_team"], common["opp_team"])))
}

// makeLiveGraphic draws one graphic (once: an existing file means it's been made) and
// posts it if the club has switched that on.
func makeLiveGraphic(st M, folder string, common map[string]string, c liveCard) {
	dir := filepath.Join(graphicsOutRoot(), folder)
	name := c.card.File + ".png"
	path := filepath.Join(dir, name)
	if fileExists(path) {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	s := graphicsStore()
	t, err := s.Load(c.card.Kind)
	if err != nil {
		return
	}
	pics := map[string]image.Image{
		"our_badge": clubBadge(logosFolder(st), trim(gs(st, "home_club_id", "")), common["our_team"]),
		"opp_badge": clubBadge(logosFolder(st), "", common["opp_team"]),
	}
	if c.card.Player != "" {
		if p := playerPictureFile(headshotsFolder(st), c.card.Player, c.card.PlayerID); p != "" {
			pics["photo"] = matchgraphics.DecodeImage(p)
		}
		if p := playerPictureFile(playerSponsorsFolder(st), c.card.Player, c.card.PlayerID); p != "" {
			pics["sponsor"] = matchgraphics.DecodeImage(p)
		}
	}
	if c.sponsor {
		id := trim(gs(st, "club_sponsor_id", ""))
		if juniorMode(st) {
			id = trim(gs(st, "youth_sponsor_id", ""))
		}
		if p := findSponsorImage(id); id != "" && p != "" {
			pics["club_sponsor"] = matchgraphics.DecodeImage(p)
		}
	}
	png, err := renderGraphic(s, t, c.card, pics)
	if err != nil {
		say("  ⚠  Live graphic %s: %v", c.card.Title, err)
		return
	}
	if err := writeFileAtomic(path, png); err != nil {
		return
	}
	say("  ✓  Live graphic made: %s", c.card.Title)
	liveGfxMade(c)
	for _, platform := range []string{"instagram", "x"} {
		if !gb(st, "live_graphics_post_"+platform, false) {
			continue
		}
		label := map[string]string{"instagram": "Instagram", "x": "X"}[platform]
		out, err := postSocial(platform, c.caption, folder, []string{name})
		if err != nil {
			say("  ⚠  %s: the live graphic wasn't posted: %v", label, err)
			continue
		}
		say("  ✓  Posted to %s: %s", label, gs(out, "url", ""))
	}
}

// liveOurs: the feed's team name is our club's — its first word as a whole word, so
// "Old Buckenham CC 2nd XI" is ours and "Garboldisham CC" isn't. (isOurTeam, the
// Python original's test, looks for it anywhere: "Garb-old-isham".)
func liveOurs(team string, st M) bool {
	frag := clubFragment(st)
	for _, w := range strings.FieldsFunc(strings.ToLower(team), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if w == frag {
			return true
		}
	}
	return false
}
