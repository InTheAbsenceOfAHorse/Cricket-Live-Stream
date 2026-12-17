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
	junior := juniorMode(st) && !juniorPlayerGraphics(st)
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

// dismissal is how a wicket fell, read from the feed: "caught", "caught and bowled",
// "stumped", "run out", "bowled", "lbw", "hit wicket", or "" when it can't be told; the
// fielder as the feed names them, and whether the scorecard marked them as the keeper (†).
type dismissal struct {
	kind, fielder string
	keeper        bool
}

func dismissalOf(f wicketFields) dismissal {
	how := strings.Join(strings.Fields(strings.ToUpper(f.how)), " ")
	typ := strings.ToLower(trim(f.typ))
	d := dismissal{fielder: trim(f.fielder)}
	// The name between a leading word and " B " (the bowler): "C JONES B HOGGARD".
	between := func(after string) string {
		rest := strings.TrimPrefix(how, after)
		if i := strings.LastIndex(rest, " B "); i >= 0 {
			rest = rest[:i]
		} else if strings.HasPrefix(rest, "B ") {
			rest = ""
		}
		return trim(rest)
	}
	switch {
	case isRunOut(f):
		d.kind, d.fielder = "run out", runOutBy(f)
	case strings.HasPrefix(how, "C & B ") || strings.HasPrefix(how, "C&B ") || strings.HasPrefix(how, "C AND B ") ||
		typ == "caught and bowled" || typ == "c&b" || typ == "c & b":
		d.kind, d.fielder = "caught and bowled", ""
	case strings.HasPrefix(how, "ST "):
		d.kind = "stumped"
		if d.fielder == "" {
			d.fielder = between("ST ")
		}
	case strings.HasPrefix(how, "C "):
		d.kind = "caught"
		if d.fielder == "" {
			d.fielder = between("C ")
		}
	case strings.HasPrefix(how, "LBW"):
		d.kind = "lbw"
	case strings.HasPrefix(how, "HIT WICKET") || strings.HasPrefix(how, "HW "):
		d.kind = "hit wicket"
	case strings.HasPrefix(how, "B "):
		d.kind = "bowled"
	default:
		switch fieldingHow(typ) {
		case "ct":
			d.kind = "caught"
		case "st":
			d.kind = "stumped"
		default:
			for _, k := range []string{"bowled", "lbw", "hit wicket"} {
				if strings.HasPrefix(typ, k) {
					d.kind = k
				}
			}
		}
	}
	if strings.ContainsAny(d.fielder, "†+") || strings.HasPrefix(strings.ToUpper(d.fielder), "WK ") {
		d.keeper = true
		d.fielder = trim(strings.TrimPrefix(strings.Trim(strings.NewReplacer("†", "", "+", "").Replace(d.fielder), " "), "WK "))
	}
	if strings.EqualFold(d.fielder, "unsure") || strings.EqualFold(d.fielder, "sub") {
		d.fielder = ""
	}
	return d
}

// ourKeeper is our wicketkeeper from today's team sheet on PlayCricket, if it's been
// fetched and marks one: never fetched here (this runs on a /live poll).
func ourKeeper() (name string) {
	lineupsMu.Lock()
	defer lineupsMu.Unlock()
	for _, x := range gl(gm(lineupsOut, gs(lineupsOut, "ours", "home")), "players") {
		if p, ok := x.(M); ok && gb(p, "keeper", false) {
			return trim(gs(p, "name", ""))
		}
	}
	return ""
}

// sameSurname: a feed's fielder ("GOODWIN", "R GOODWIN") is the named player.
func sameSurname(a, b string) bool {
	wa, wb := strings.Fields(a), strings.Fields(b)
	return len(wa) > 0 && len(wb) > 0 && strings.EqualFold(wa[len(wa)-1], wb[len(wb)-1])
}

// wicketCard is a wicket's graphic: the batter's when we lost it; when we took it, the
// player who took it (wicketTakenCard).
func wicketCard(common map[string]string, pw pendingWicket, f wicketFields) (liveCard, bool) {
	how := howOutWords(f)
	if pw.ours {
		if pw.out == "" {
			return liveCard{}, false
		}
		return wicketLostCard(common, pw, how), true
	}
	return wicketTakenCard(common, pw, dismissalOf(f), how)
}

// wicketTakenCard is about the player who took the wicket: the bowler (bowled, lbw, caught
// by anyone but the keeper, hit wicket), the keeper (caught by them, or stumped), the
// fielder (run out). A run out with no fielder named is the bowler's, as before.
func wicketTakenCard(common map[string]string, pw pendingWicket, d dismissal, how string) (liveCard, bool) {
	b := pw.figures
	_, bowler, _, _ := livePlayer(pw.bowler, gs(b, "number", ""))
	fielder, wk := "", false
	if d.fielder != "" {
		_, fielder, _, _ = livePlayer(d.fielder, "")
		if keeper := ourKeeper(); d.keeper || (keeper != "" && sameSurname(d.fielder, keeper)) {
			wk = true
			if keeper != "" && sameSurname(d.fielder, keeper) {
				fielder = keeper
			}
		}
	} else if d.kind == "stumped" {
		fielder, wk = ourKeeper(), true // a stumping is the keeper's, named or not
	}
	if d.kind == "stumped" {
		wk = true
	}
	fielderSaid := fielder
	if wk && fielder != "" {
		fielderSaid += " (wk)"
	}
	by := func(s string) string {
		if s == "" {
			return ""
		}
		return " by " + s
	}
	credit, role, full := "bowler", "", ""
	switch d.kind {
	case "bowled":
		role, full = "Bowled", "Bowled"+by(bowler)
	case "lbw":
		role, full = "Lbw", "Lbw, bowled"+by(bowler)
	case "hit wicket":
		role, full = "Hit wicket", "Hit wicket, bowled"+by(bowler)
	case "caught and bowled":
		role, full = "Caught and bowled", "Caught and bowled"+by(bowler)
	case "caught":
		role, full = "Caught", "Caught"+by(fielderSaid)+", bowled"+by(bowler)
		if wk && fielder != "" {
			credit, role = "keeper", "Caught behind"
		}
	case "stumped":
		role, full = "Stumped", "Stumped"+by(fielderSaid)+", bowled"+by(bowler)
		if fielder != "" {
			credit = "keeper"
		}
	case "run out":
		role, full = "Run out", "Run out"+by(fielderSaid)
		if fielder != "" {
			credit = "fielder"
		}
	}
	if fielder == "" && d.kind == "caught" {
		full = "Caught, bowled" + by(bowler)
	}
	who, num := pw.bowler, gs(b, "number", "")
	if credit != "bowler" {
		who, num = fielder, ""
	}
	if who == "" {
		return liveCard{}, false // nobody to put on it
	}
	id, name, first, last := livePlayer(who, num)
	batter, bFirst, bLast := "", "", ""
	if pw.out != "" {
		_, batter, bFirst, bLast = livePlayer(pw.out, pw.outNum)
	}
	out := ""
	if pw.out != "" {
		out = fmt.Sprintf("%s %d", pyTitle(pw.out), pw.outRuns)
	}
	overs := trim(fmt.Sprint(valOr(b, "overs", "0")))
	fig := fmt.Sprintf("%s-%d-%d-%d", overs, gi(b, "maidens", 0), gi(b, "runs", 0), gi(b, "wickets", 0))
	opp := fmt.Sprintf("%d/%d", pw.score, pw.wkts)
	runs := ""
	if pw.out != "" {
		runs = fmt.Sprint(pw.outRuns)
	}
	data := withCommon(common, map[string]string{"name": name, "first_name": first, "last_name": last,
		"role": role, "credit": credit, "batter": batter, "batter_first": bFirst, "batter_last": bLast, "batter_runs": runs,
		"how_out_full": full, "how_out_lines": strings.Replace(full, ", ", "\n", 1),
		"bowler": bowler, "figures": fig, "overs": overs, "maidens": fmt.Sprint(gi(b, "maidens", 0)), "runs": fmt.Sprint(gi(b, "runs", 0)),
		"wickets": fmt.Sprint(gi(b, "wickets", 0)), "opp_score": opp, "opp_overs": ballsToOvers(pw.balls) + " overs",
		"batter_out": out, "how_out": how})
	// The post's words: who did what to whom.
	said := name + " strikes."
	if batter != "" && full != "" {
		said = fmt.Sprintf("%s %s%s for %d.", batter, strings.ToLower(full[:1]), full[1:], pw.outRuns)
	} else if batter != "" {
		said = fmt.Sprintf("%s strikes: %s goes for %d.", name, batter, pw.outRuns)
	}
	if credit == "bowler" && pw.bowler != "" {
		said += " Figures " + fig + "."
	}
	title := "Wicket: " + name
	if role != "" {
		title += " (" + strings.ToLower(role) + ")"
	}
	return liveCard{card: matchgraphics.Card{Kind: "wicket_taken", File: fmt.Sprintf("i%d-w%02d-taken", pw.innings, pw.w),
		Title: title, Data: data, Player: name, Ours: true, PlayerID: id},
		caption: fmt.Sprintf("WICKET! %s %s %s (%s ov)", said, common["opp_team"], opp, ballsToOvers(pw.balls))}, true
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
		playerPictures(pics, st, t, c.card, folder+"/"+c.card.File)
	}
	matchSponsors(pics, st, juniorMode(st), "") // today's match: its sponsor too
	if !c.sponsor {
		delete(pics, "club_sponsor") // the change of innings: only when we batted first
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
