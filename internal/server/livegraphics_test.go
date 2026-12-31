package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// liveSandbox: a sandbox where the live graphics are made there and then, and each one
// made is kept for the test to read.
func liveSandbox(t *testing.T, kv M) *[]liveCard {
	sandbox(t, "")
	base := M{"home_team": "Old Buckenham CC", "away_team": "Garboldisham CC"}
	for k, v := range kv {
		base[k] = v
	}
	setState(t, base)
	made := &[]liveCard{}
	savedRun, savedMade, savedNow, savedPrev := liveGfxRun, liveGfxMade, liveGfxNow, liveGfxPrev
	liveGfxRun = func(fn func()) { fn() }
	liveGfxMade = func(c liveCard) { *made = append(*made, c) }
	liveGfxNow = func() time.Time { return time.Date(2026, 8, 1, 15, 0, 0, 0, time.UTC) }
	liveGfxPrev = liveGfxPrevT{}
	t.Cleanup(func() { liveGfxRun, liveGfxMade, liveGfxNow, liveGfxPrev = savedRun, savedMade, savedNow, savedPrev })
	return made
}

func liveFrame(innings int, batting, bowling string, score, wkts int, overs string, b1, b2, bowler M) M {
	return M{"innings": innings, "battingTeamName": batting, "bowlingTeamName": bowling, "score": score,
		"wickets": wkts, "overs": overs, "batter1": b1, "batter2": b2, "bowler": bowler, "ballsRemaining": 60}
}

func lbat(name string, runs, balls int) M { return M{"name": name, "runs": runs, "balls": balls} }
func lbowl(name, overs string, m, r, w int) M {
	return M{"name": name, "overs": overs, "maidens": m, "runs": r, "wickets": w}
}

const ob, garb = "Old Buckenham CC", "Garboldisham CC"

// out is a frame with the feed's last-wicket fields saying how it fell.
func out(f M, how, batter, fielder, typ string) M {
	f["lastWicketHowOut"], f["lastWicketBatter"], f["lastWicketFielder"], f["lastWicketType"] = how, batter, fielder, typ
	return f
}

func liveFolderFiles(t *testing.T) []string {
	dir := filepath.Join(graphicsOutRoot(), "2026-08-01 Old Buckenham CC v Garboldisham CC live")
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestWicketWeTake(t *testing.T) {
	made := liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.2", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.2", 1, 18, 1)))
	MakeLiveGraphics(out(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, 2)),
		"C JONES B MCKEGG", "SMITH 20", "JONES", "Caught"))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	c := (*made)[0]
	mustEq(t, c.card.Data["how_out"], "c Jones b Mckegg")
	d := c.card.Data
	mustEq(t, c.card.Kind, "wicket_taken")
	mustEq(t, d["figures"], "4.3-1-18-2")
	mustEq(t, d["opp_score"], "40/2")
	mustEq(t, d["opp_team"], garb)
	mustEq(t, d["last_name"], "Mckegg")
	mustEq(t, d["batter_out"], "Smith 20")
	mustEq(t, strings.Join(liveFolderFiles(t), ","), "i1-w02-taken.png")
	// The same wicket seen again (a restart that missed nothing) makes nothing new.
	liveGfxPrev = liveGfxPrevT{}
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.2", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.2", 1, 18, 1)))
	MakeLiveGraphics(out(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, 2)),
		"C JONES B MCKEGG", "SMITH 20", "JONES", "Caught"))
	mustEq(t, len(*made), 1)
}

// A wicket with the over's last ball: the feed has already moved on to the next bowler.
func TestWicketWithTheOversLastBall(t *testing.T) {
	made := liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.5", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.5", 0, 18, 1)))
	MakeLiveGraphics(liveFrame(1, garb, ob, 44, 2, "11", lbat("BROWN", 0, 0), lbat("JONES", 9, 10), lbowl("ESTLEA", "3", 1, 10, 0)))
	mustEq(t, len(*made), 0, "made before the feed said how")
	MakeLiveGraphics(out(liveFrame(1, garb, ob, 44, 2, "11.1", lbat("BROWN", 0, 1), lbat("JONES", 9, 10), lbowl("ESTLEA", "3.1", 1, 10, 0)),
		"LBW B MCKEGG", "SMITH 20", "", "LBW"))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	mustEq(t, (*made)[0].card.Data["figures"], "5-0-22-2")
	mustEq(t, (*made)[0].card.Data["last_name"], "Mckegg")
	mustEq(t, (*made)[0].card.Data["how_out"], "lbw b Mckegg")
}

func TestWicketWeLose(t *testing.T) {
	made := liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(2, ob, garb, 120, 3, "25.1", lbat("MCKEGG", 64, 70), lbat("ESTLEA", 31, 28), lbowl("SMITH", "6.1", 0, 30, 1)))
	MakeLiveGraphics(out(liveFrame(2, ob, garb, 120, 4, "25.2", lbat("NICHOLLS", 0, 0), lbat("ESTLEA", 31, 28), lbowl("SMITH", "6.2", 0, 30, 2)),
		"ST WHITE B SMITH", "MCKEGG 64", "WHITE", "Stumped"))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	d := (*made)[0].card.Data
	mustEq(t, (*made)[0].card.Kind, "wicket_lost")
	mustEq(t, d["last_name"], "Mckegg")
	mustEq(t, d["score_line"], "64 (70)")
	mustEq(t, d["our_score"], "120/4")
	mustEq(t, d["our_overs"], "25.2 overs")
	mustEq(t, d["how_out"], "st White b Smith")
	mustEq(t, strings.Join(liveFolderFiles(t), ","), "i2-w04-lost.png")
}

func TestInningsBreak(t *testing.T) {
	made := liveSandbox(t, M{"club_sponsor_id": "1", "youth_sponsor_id": "6"})
	// We bat first and are bowled out: the card carries our sponsor.
	MakeLiveGraphics(liveFrame(1, ob, garb, 249, 9, "44.3", lbat("A", 10, 9), lbat("B", 2, 3), lbowl("X", "8.3", 0, 40, 3)))
	MakeLiveGraphics(liveFrame(1, ob, garb, 251, 10, "44.4", lbat("C", 0, 0), lbat("B", 2, 3), lbowl("X", "8.4", 0, 40, 4)))
	var inn *liveCard
	for i := range *made {
		if (*made)[i].card.Kind == "innings_break" {
			inn = &(*made)[i]
		}
	}
	if inn == nil {
		t.Fatalf("no innings card: %v", *made)
	}
	mustEq(t, inn.card.Data["score"], "251")
	mustEq(t, inn.card.Data["needs"], "Garboldisham CC need 252 to win")
	mustEq(t, inn.sponsor, true)
	// The second innings starting makes no second one.
	n := len(*made)
	MakeLiveGraphics(liveFrame(2, garb, ob, 0, 0, "0.1", lbat("D", 0, 1), lbat("E", 0, 0), lbowl("Y", "0.1", 0, 0, 0)))
	mustEq(t, len(*made), n)
}

// Out of overs, or (if the end wasn't seen) the second innings under way.
func TestInningsBreakWhenTheOversRunOut(t *testing.T) {
	made := liveSandbox(t, nil)
	f := liveFrame(1, garb, ob, 210, 6, "44.5", lbat("A", 10, 9), lbat("B", 2, 3), lbowl("X", "8.5", 0, 40, 3))
	f["ballsRemaining"] = 1
	MakeLiveGraphics(f)
	f = liveFrame(1, garb, ob, 212, 6, "45", lbat("A", 12, 10), lbat("B", 2, 3), lbowl("X", "9", 0, 42, 3))
	f["ballsRemaining"] = 0
	MakeLiveGraphics(f)
	if len(*made) != 1 || (*made)[0].card.Data["score"] != "212/6" || (*made)[0].sponsor {
		t.Fatalf("%+v", *made)
	}

	made = liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(1, garb, ob, 180, 5, "40.3", lbat("A", 10, 9), lbat("B", 2, 3), lbowl("X", "8.3", 0, 40, 3)))
	MakeLiveGraphics(liveFrame(2, ob, garb, 0, 0, "0.1", lbat("D", 0, 1), lbat("E", 0, 0), lbowl("Y", "0.1", 0, 0, 0)))
	if len(*made) != 1 || (*made)[0].card.Data["team"] != garb || (*made)[0].card.Data["target"] != "181" {
		t.Fatalf("%+v", *made)
	}
}

// Junior match mode: the change of innings only, never a card about one child.
func TestJuniorLiveGraphics(t *testing.T) {
	made := liveSandbox(t, M{"junior_mode": true})
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.2", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("Patrick E", "4.2", 1, 18, 1)))
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("Patrick E", "4.3", 1, 18, 2)))
	MakeLiveGraphics(liveFrame(1, garb, ob, 80, 10, "18.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("Patrick E", "6.3", 1, 18, 4)))
	if len(*made) != 1 || (*made)[0].card.Kind != "innings_break" {
		t.Fatalf("%+v", *made)
	}
}

// The club's choice: junior matches get the wicket graphics too, with the stream's labels.
func TestJuniorLiveGraphicsWhenChosen(t *testing.T) {
	made := liveSandbox(t, M{"junior_mode": true, "junior_player_graphics": true})
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.2", lbat("Sam S", 20, 30), lbat("Jo J", 5, 9), lbowl("Patrick E", "4.2", 1, 18, 1)))
	MakeLiveGraphics(out(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("Ben B", 0, 0), lbat("Jo J", 5, 9), lbowl("Patrick E", "4.3", 1, 18, 2)),
		"C JO J B PATRICK E", "Sam S 20", "Jo J", "Caught"))
	if len(*made) != 1 || (*made)[0].card.Kind == "innings_break" {
		t.Fatalf("%+v", *made)
	}
}

// Posted automatically when switched on, once each, and never when it's off.
func TestLiveGraphicsPostedAutomatically(t *testing.T) {
	made := liveSandbox(t, nil)
	os.WriteFile(ConfigFile, []byte("[Social]\n"), 0o644)
	fx := &fakeX{}
	fx.start(t)
	writeSocialConfig(t, map[string]string{"x_api_key": "ak", "x_api_secret": "as", "x_access_token": "at",
		"x_access_secret": "ts", "x_username": "OldBuckCC"})
	wicket := func(n int) {
		MakeLiveGraphics(liveFrame(1, garb, ob, 40, n-1, "10.2", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.2", 1, 18, n-1)))
		MakeLiveGraphics(out(liveFrame(1, garb, ob, 40, n, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, n)),
			"C JONES B MCKEGG", "SMITH 20", "JONES", "Caught"))
	}
	wicket(2)
	if len(*made) != 1 || len(fx.tweets) != 0 {
		t.Fatalf("off, yet posted: %d", len(fx.tweets))
	}
	setState(t, M{"live_graphics_post_x": true})
	wicket(3)
	if len(fx.tweets) != 1 || len(fx.media) != 1 {
		t.Fatalf("posts %d, pictures %d", len(fx.tweets), len(fx.media))
	}
	if txt := gs(fx.tweets[0], "text", ""); !strings.Contains(txt, "WICKET! Smith caught by Jones, bowled by Mckegg for 20. Figures 4.3-1-18-3.") || !strings.Contains(txt, "Garboldisham CC 40/3") {
		t.Fatalf("text: %s", txt)
	}
	// The same wicket again (the file's gone, so it's made again): never posted twice.
	os.Remove(filepath.Join(graphicsOutRoot(), "2026-08-01 Old Buckenham CC v Garboldisham CC live", "i1-w03-taken.png"))
	liveGfxPrev = liveGfxPrevT{}
	wicket(3)
	mustEq(t, len(fx.tweets), 1)
}

// A wicket we take is about the player who took it: the bowler, the keeper for a catch
// behind or a stumping, the fielder for a run out; full names from today's team sheets.
func TestWicketTakenIsAboutWhoTookIt(t *testing.T) {
	for _, c := range []struct {
		name, how, fielder, typ, batter        string
		who, role, credit, full, caption, file string
	}{
		{"run out", "RUN OUT (HEUSCHNEIDER)", "HEUSCHNEIDER", "Run Out", "ESTLEA 27",
			"Matt Heuschneider", "Run out", "fielder", "Run out by Matt Heuschneider",
			"WICKET! Craig Estlea run out by Matt Heuschneider for 27. Garboldisham CC 127/4", ""},
		{"bowled", "B HEUSCHNEIDER", "", "Bowled", "CASH 27",
			"Matt Heuschneider", "Bowled", "bowler", "Bowled by Matt Heuschneider",
			"WICKET! Danny Cash bowled by Matt Heuschneider for 27. Figures 4.3-1-18-2.", ""},
		{"caught", "C MEREDITH B HEUSCHNEIDER", "MEREDITH", "Caught", "KING 27",
			"Matt Heuschneider", "Caught", "bowler", "Caught by Joel Meredith, bowled by Matt Heuschneider", "", ""},
		{"caught behind", "C GOODWIN B HEUSCHNEIDER", "GOODWIN", "Caught", "ALLIN 27",
			"Rob Goodwin", "Caught behind", "keeper", "Caught by Rob Goodwin (wk), bowled by Matt Heuschneider",
			"WICKET! Matty Allin caught by Rob Goodwin (wk), bowled by Matt Heuschneider for 27.", ""},
		{"keeper marked on the card", "C †GOODWIN B HEUSCHNEIDER", "", "Caught", "ALLIN 27",
			"Rob Goodwin", "Caught behind", "keeper", "Caught by Rob Goodwin (wk), bowled by Matt Heuschneider", "", ""},
		{"stumped", "ST GOODWIN B HEUSCHNEIDER", "GOODWIN", "Stumped", "ALLIN 27",
			"Rob Goodwin", "Stumped", "keeper", "Stumped by Rob Goodwin (wk), bowled by Matt Heuschneider", "", ""},
		{"lbw", "LBW B HEUSCHNEIDER", "", "LBW", "CASH 27",
			"Matt Heuschneider", "Lbw", "bowler", "Lbw, bowled by Matt Heuschneider", "", ""},
		{"caught and bowled", "C & B HEUSCHNEIDER", "", "Caught", "CASH 27",
			"Matt Heuschneider", "Caught and bowled", "bowler", "Caught and bowled by Matt Heuschneider", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			made := liveSandbox(t, M{"pc_match_id": "7435038"})
			saved, savedKey := lineupsOut, lineupsKey
			t.Cleanup(func() { lineupsOut, lineupsKey = saved, savedKey; ourSideNames = nil })
			lineupsMu.Lock()
			lineupsKey = "7435038"
			lineupsOut = M{"ok": true, "ours": "home",
				"home": M{"players": []any{M{"name": "Matt Heuschneider", "id": "1"}, M{"name": "Joel Meredith", "id": "2"},
					M{"name": "Rob Goodwin", "id": "3", "keeper": true}}},
				"away": M{"players": []any{M{"name": "Craig Estlea", "id": "9"}, M{"name": "Danny Cash", "id": "8"},
					M{"name": "Phil King", "id": "7"}, M{"name": "Matty Allin", "id": "6"}}}}
			lineupsMu.Unlock()
			bat := strings.Fields(c.batter)[0]
			MakeLiveGraphics(liveFrame(1, garb, ob, 127, 3, "10.2", lbat(bat, 27, 30), lbat("ZED", 5, 9), lbowl("HEUSCHNEIDER", "4.2", 1, 18, 1)))
			MakeLiveGraphics(out(liveFrame(1, garb, ob, 127, 4, "10.3", lbat("NEW", 0, 0), lbat("ZED", 5, 9), lbowl("HEUSCHNEIDER", "4.3", 1, 18, 2)),
				c.how, c.batter, c.fielder, c.typ))
			if len(*made) != 1 {
				t.Fatalf("made %d", len(*made))
			}
			g := (*made)[0]
			d := g.card.Data
			mustEq(t, g.card.Kind, "wicket_taken")
			mustEq(t, g.card.Player, c.who)
			mustEq(t, d["role"], c.role)
			mustEq(t, d["credit"], c.credit)
			mustEq(t, d["how_out_full"], c.full)
			mustEq(t, d["how_out_lines"], strings.Replace(c.full, ", ", "\n", 1))
			mustEq(t, d["batter_runs"], "27")
			mustEq(t, d["opp_score"], "127/4")
			mustEq(t, d["bowler"], "Matt Heuschneider")
			if c.caption != "" && !strings.Contains(g.caption, c.caption) {
				t.Errorf("caption: %s", g.caption)
			}
			mustEq(t, strings.Join(liveFolderFiles(t), ","), "i1-w04-taken.png")
		})
	}
}

// The feed never says how it fell: the graphic still comes, without it, after a wait.
func TestWicketMadeWithoutHowOutAfterAWait(t *testing.T) {
	made := liveSandbox(t, nil)
	start := liveGfxNow()
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.2", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.2", 1, 18, 1)))
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, 2)))
	liveGfxNow = func() time.Time { return start.Add(30 * time.Second) }
	MakeLiveGraphics(liveFrame(1, garb, ob, 41, 2, "10.4", lbat("BROWN", 1, 1), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.4", 1, 19, 2)))
	mustEq(t, len(*made), 0)
	liveGfxNow = func() time.Time { return start.Add(46 * time.Second) }
	MakeLiveGraphics(liveFrame(1, garb, ob, 41, 2, "10.5", lbat("BROWN", 1, 2), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.5", 1, 19, 2)))
	if len(*made) != 1 || (*made)[0].card.Data["figures"] != "4.3-1-18-2" || (*made)[0].card.Data["how_out"] != "" {
		t.Fatalf("%+v", *made)
	}
}

// Whose innings it is comes from today's team sheets on PlayCricket, whatever the scorer
// called the teams; without them, from the club names.
func TestOurSideFromTodaysTeamSheets(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"home_team": "Old Buckenham CC", "away_team": "Garboldisham CC", "pc_match_id": "7435038"})
	saved, savedKey := lineupsOut, lineupsKey
	t.Cleanup(func() { lineupsOut, lineupsKey = saved, savedKey; ourSideNames = nil })
	lineupsMu.Lock()
	lineupsKey = "7435038"
	lineupsOut = M{"ok": true, "ours": "home",
		"home": M{"players": []any{M{"name": "Ben McKegg", "id": "1"}, M{"name": "Craig Estlea", "id": "2"}, M{"name": "Tom Nicholls", "id": "3"}}},
		"away": M{"players": []any{M{"name": "John Smith", "id": "9"}, M{"name": "Ali Jones", "id": "8"}}}}
	lineupsMu.Unlock()

	// By the names alone: shared words with our club or theirs, never "old" in "Garboldisham".
	st := LoadState()
	mustEq(t, isOurTeam("Garboldisham CC 1st XI", st), false)
	mustEq(t, isOurTeam("Old Buckenham 2nd XI", st), true)
	mustEq(t, isOurTeam("OBCC", st), false) // nothing to go on yet

	// The scorer calls us "OBCC": our batters and their bowler say it's us.
	LearnOurSide(M{"battingTeamName": "OBCC", "bowlingTeamName": "GCC",
		"batter1": M{"name": "MCKEGG"}, "batter2": M{"name": "ESTLEA"}, "bowler": M{"name": "SMITH"}})
	st = LoadState()
	mustEq(t, isOurTeam("OBCC", st), true)
	mustEq(t, isOurTeam("GCC", st), false)

	// And the other way round, from a different spelling.
	LearnOurSide(M{"battingTeamName": "Garbo", "bowlingTeamName": "Old Buck",
		"batter1": M{"name": "J SMITH"}, "batter2": M{"name": "JONES"}, "bowler": M{"name": "NICHOLLS"}})
	mustEq(t, isOurTeam("Garbo", LoadState()), false)
	mustEq(t, isOurTeam("Old Buck", LoadState()), true)
}
