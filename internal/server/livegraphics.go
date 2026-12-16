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
	lastW              wicketFields    // the feed's last-wicket fields as last seen
	pending            []pendingWicket // wickets waiting for those fields to describe them
}

// wicketFields are the feed's description of the last wicket. They lag the wicket count
// (CLAUDE.md, highlight cards), so a wicket's graphic waits for them to change.
type wicketFields struct{ how, batter, fielder, typ string }

func wicketFieldsOf(state M) wicketFields {
	return wicketFields{trim(gs(state, "lastWicketHowOut", "")), trim(gs(state, "lastWicketBatter", "")),
		trim(gs(state, "lastWicketFielder", "")), trim(gs(state, "lastWicketType", ""))}
}

// pendingWicket is a wicket seen in the count, its graphic not made yet.
type pendingWicket struct {
	at                       time.Time
	snap                     wicketFields // the fields before the wicket
	ours                     bool         // we lost it
	innings, w, score, balls int
	wkts                     int
	out                      string // the batter, as the feed names them ("" if unseen)
	outNum                   string
	outRuns, outBalls        int
	bowler                   string
	figures                  M
}

// wicketWait is how long a wicket's graphic waits for the feed to say how it fell; then
// it's made without.
const wicketWait = 45 * time.Second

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

	pending := p.pending
	if !same || p.innings != innings {
		pending = nil
	}
	if same && p.innings == innings && wkts > p.wkts && !junior {
		ours := isOurTeam(batting, st)
		name, b := cleanName(gs(bowler, "name", "")), bowler
		if prevName := cleanName(gs(p.bowler, "name", "")); prevName != "" && prevName != name && balls%6 == 0 && balls > p.balls {
			// The over's last ball: the feed has already moved on to the next bowler.
			// Finish the last one's figures from the score, as LogLiveFigures does.
			name = prevName
			b = M{"overs": ballsToOvers((oversToBalls(valOr(p.bowler, "overs", 0))/6 + 1) * 6),
				"maidens": gi(p.bowler, "maidens", 0), "runs": gi(p.bowler, "runs", 0) + max(score-p.score, 0),
				"wickets": gi(p.bowler, "wickets", 0) + (wkts - p.wkts), "number": gs(p.bowler, "number", "")}
		}
		// Each batter who left the pair is a wicket, with their score as last seen.
		w := p.wkts
		for _, n := range sortedKeys(p.pair) {
			if _, still := pair[n]; still || w >= wkts {
				continue
			}
			w++
			pb := p.pair[n]
			pending = append(pending, pendingWicket{at: liveGfxNow(), snap: p.lastW, ours: ours, innings: innings, w: w,
				score: score, wkts: wkts, balls: balls, out: n, outNum: gs(pb, "number", ""), outRuns: gi(pb, "runs", 0),
				outBalls: gi(pb, "balls", 0), bowler: name, figures: b})
		}
		for ; w < wkts; w++ { // a wicket with nobody seen leaving
			pending = append(pending, pendingWicket{at: liveGfxNow(), snap: p.lastW, ours: ours, innings: innings, w: w + 1,
				score: score, wkts: wkts, balls: balls, bowler: name, figures: b})
		}
	}
	// A wicket's graphic once the feed says how it fell (or it's waited long enough).
	cur := wicketFieldsOf(state)
	var still []pendingWicket
	for _, pw := range pending {
		said := cur != pw.snap && (cur.how != "" || cur.batter != "") && aboutBatter(cur.batter, pw.out)
		switch {
		case said:
			if c, ok := wicketCard(common, pw, cur); ok {
				due = append(due, c)
			}
		case liveGfxNow().Sub(pw.at) >= wicketWait:
			if c, ok := wicketCard(common, pw, wicketFields{}); ok {
				due = append(due, c)
			}
		default:
			still = append(still, pw)
		}
	}

	liveGfxPrev = liveGfxPrevT{set: true, mid: mid, innings: innings, wkts: wkts, score: score, balls: balls,
		remaining: remaining, batting: batting, bowling: bowling, pair: pair, bowler: bowler,
		inningsDone: done, lastW: cur, pending: still}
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
	case isOurTeam(batting, st):
		our, opp = orStr(batting, our), bowling
	case isOurTeam(bowling, st):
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

// aboutBatter: the feed's last-wicket batter ("MARTY 12") is this one, or can't be told.
func aboutBatter(fieldBatter, out string) bool {
	if fieldBatter == "" || out == "" {
		return true
	}
	w := strings.Fields(strings.ToUpper(out))
	return strings.Contains(strings.ToUpper(fieldBatter), w[len(w)-1])
}

// howOutWords is how it fell as a scorecard writes it: "C JONES B HOGGARD" -> "c Jones b
// Hoggard", "RUN OUT (GILCHRIST)" -> "run out (Gilchrist)".
func howOutWords(f wicketFields) string {
	how := f.how
	if how == "" {
		how = f.typ
	}
	var out []string
	for _, t := range strings.Fields(how) {
		switch strings.ToLower(t) {
		case "c", "ct", "b", "lbw", "st", "run", "out", "hit", "wicket", "caught", "bowled", "stumped", "retired",
			"hurt", "not", "obstructing", "the", "field", "handled", "ball", "timed", "&", "c&b", "and":
			out = append(out, strings.ToLower(t))
		default:
			out = append(out, pyTitle(t))
		}
	}
	return strings.Join(out, " ")
}

func isRunOut(f wicketFields) bool {
	return fieldingHow(f.typ) == "ro" || strings.Contains(strings.ToUpper(f.how), "RUN OUT")
}

// runOutBy is the fielder who ran the batter out: the feed's fielder, else the name in
// "RUN OUT (GILCHRIST)".
func runOutBy(f wicketFields) string {
	if f.fielder != "" {
		return f.fielder
	}
	if i, j := strings.Index(f.how, "("), strings.LastIndex(f.how, ")"); i >= 0 && j > i {
		return trim(f.how[i+1 : j])
	}
	return ""
}

// wicketCard is a wicket's graphic: the batter's when we lost it, the bowler's when we
// took it, or the fielder's for a run out.
func wicketCard(common map[string]string, pw pendingWicket, f wicketFields) (liveCard, bool) {
	how := howOutWords(f)
	if pw.ours {
		if pw.out == "" {
			return liveCard{}, false
		}
		return wicketLostCard(common, pw, how), true
	}
	out := ""
	if pw.out != "" {
		out = fmt.Sprintf("%s %d", pyTitle(pw.out), pw.outRuns)
	}
	if isRunOut(f) {
		if by := runOutBy(f); by != "" {
			return runOutCard(common, pw, by, out, how), true
		}
	}
	if pw.bowler == "" {
		return liveCard{}, false
	}
	return wicketTakenCard(common, pw, out, how), true
}

func wicketTakenCard(common map[string]string, pw pendingWicket, out, how string) liveCard {
	b := pw.figures
	id, full, first, last := livePlayer(pw.bowler, gs(b, "number", ""))
	overs := trim(fmt.Sprint(valOr(b, "overs", "0")))
	fig := fmt.Sprintf("%s-%d-%d-%d", overs, gi(b, "maidens", 0), gi(b, "runs", 0), gi(b, "wickets", 0))
	opp := fmt.Sprintf("%d/%d", pw.score, pw.wkts)
	data := withCommon(common, map[string]string{"name": full, "first_name": first, "last_name": last,
		"figures": fig, "overs": overs, "maidens": fmt.Sprint(gi(b, "maidens", 0)), "runs": fmt.Sprint(gi(b, "runs", 0)),
		"wickets": fmt.Sprint(gi(b, "wickets", 0)), "opp_score": opp, "opp_overs": ballsToOvers(pw.balls) + " overs",
		"batter_out": out, "how_out": how})
	what := ""
	if out != "" {
		what = strings.TrimSpace(fmt.Sprintf(" %s %s.", out, how))
	}
	return liveCard{card: matchgraphics.Card{Kind: "wicket_taken", File: fmt.Sprintf("i%d-w%02d-taken", pw.innings, pw.w),
		Title: fmt.Sprintf("Wicket: %s %s", full, fig), Data: data, Player: full, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("WICKET! %s strikes. %sFigures %s. %s %s (%s ov)", full, spaced(what), fig,
			common["opp_team"], opp, ballsToOvers(pw.balls))}
}

func runOutCard(common map[string]string, pw pendingWicket, by, out, how string) liveCard {
	id, full, first, last := livePlayer(by, "")
	opp := fmt.Sprintf("%d/%d", pw.score, pw.wkts)
	data := withCommon(common, map[string]string{"name": full, "first_name": first, "last_name": last,
		"how_out": how, "batter_out": out, "opp_score": opp, "opp_overs": ballsToOvers(pw.balls) + " overs"})
	who := "a batter"
	if pw.out != "" {
		who = fmt.Sprintf("%s for %d", pyTitle(pw.out), pw.outRuns)
	}
	return liveCard{card: matchgraphics.Card{Kind: "wicket_fielder", File: fmt.Sprintf("i%d-w%02d-runout", pw.innings, pw.w),
		Title: fmt.Sprintf("Run out: %s", full), Data: data, Player: full, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("RUN OUT! %s runs out %s. %s %s (%s ov)", full, who, common["opp_team"], opp, ballsToOvers(pw.balls))}
}

func wicketLostCard(common map[string]string, pw pendingWicket, how string) liveCard {
	id, full, first, last := livePlayer(pw.out, pw.outNum)
	ours := fmt.Sprintf("%d/%d", pw.score, pw.wkts)
	data := withCommon(common, map[string]string{"name": full, "first_name": first, "last_name": last,
		"runs": fmt.Sprint(pw.outRuns), "balls": fmt.Sprint(pw.outBalls), "score_line": fmt.Sprintf("%d (%d)", pw.outRuns, pw.outBalls),
		"our_score": ours, "our_overs": ballsToOvers(pw.balls) + " overs", "how_out": how})
	return liveCard{card: matchgraphics.Card{Kind: "wicket_lost", File: fmt.Sprintf("i%d-w%02d-lost", pw.innings, pw.w),
		Title: fmt.Sprintf("Wicket: %s %d", full, pw.outRuns), Data: data, Player: full, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("Wicket. %s %sgoes for %d (%d balls). %s %s (%s ov)", full, spaced(how), pw.outRuns, pw.outBalls,
			common["our_team"], ours, ballsToOvers(pw.balls))}
}

// spaced is s and a space, or nothing.
func spaced(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return ""
	}
	return s + " "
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
		sponsor: isOurTeam(batting, st)}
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
		if rehearsalMatchID() != "" { // a practice match's made-up players never go out
			say("  Live graphic not posted: it's a practice match")
			break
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
