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
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, 2)))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	c := (*made)[0]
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
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 2, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, 2)))
	mustEq(t, len(*made), 1)
}

// A wicket with the over's last ball: the feed has already moved on to the next bowler.
func TestWicketWithTheOversLastBall(t *testing.T) {
	made := liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(1, garb, ob, 40, 1, "10.5", lbat("SMITH", 20, 30), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.5", 0, 18, 1)))
	MakeLiveGraphics(liveFrame(1, garb, ob, 44, 2, "11", lbat("BROWN", 0, 0), lbat("JONES", 9, 10), lbowl("ESTLEA", "3", 1, 10, 0)))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	mustEq(t, (*made)[0].card.Data["figures"], "5-0-22-2")
	mustEq(t, (*made)[0].card.Data["last_name"], "Mckegg")
}

func TestWicketWeLose(t *testing.T) {
	made := liveSandbox(t, nil)
	MakeLiveGraphics(liveFrame(2, ob, garb, 120, 3, "25.1", lbat("MCKEGG", 64, 70), lbat("ESTLEA", 31, 28), lbowl("SMITH", "6.1", 0, 30, 1)))
	MakeLiveGraphics(liveFrame(2, ob, garb, 120, 4, "25.2", lbat("NICHOLLS", 0, 0), lbat("ESTLEA", 31, 28), lbowl("SMITH", "6.2", 0, 30, 2)))
	if len(*made) != 1 {
		t.Fatalf("made %d", len(*made))
	}
	d := (*made)[0].card.Data
	mustEq(t, (*made)[0].card.Kind, "wicket_lost")
	mustEq(t, d["last_name"], "Mckegg")
	mustEq(t, d["score_line"], "64 (70)")
	mustEq(t, d["our_score"], "120/4")
	mustEq(t, d["our_overs"], "25.2 overs")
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
		MakeLiveGraphics(liveFrame(1, garb, ob, 40, n, "10.3", lbat("BROWN", 0, 0), lbat("JONES", 5, 9), lbowl("MCKEGG", "4.3", 1, 18, n)))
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
	if txt := gs(fx.tweets[0], "text", ""); !strings.Contains(txt, "WICKET! Mckegg strikes. Figures 4.3-1-18-3") || !strings.Contains(txt, "Garboldisham CC 40/3") {
		t.Fatalf("text: %s", txt)
	}
	// The same wicket again (the file's gone, so it's made again): never posted twice.
	os.Remove(filepath.Join(graphicsOutRoot(), "2026-08-01 Old Buckenham CC v Garboldisham CC live", "i1-w03-taken.png"))
	liveGfxPrev = liveGfxPrevT{}
	wicket(3)
	mustEq(t, len(fx.tweets), 1)
}
