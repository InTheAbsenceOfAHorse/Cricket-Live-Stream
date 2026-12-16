package server

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Social media mode: no overlay, so the server reads the feed itself, through the same
// /live, and everything that follows from a frame happens (here, the scorer's names). It
// isn't the overlay, and it stands back while a real overlay polls.
func TestSocialModePollsTheFeedItself(t *testing.T) {
	f := newPCSFixture(t)
	teamSheets(t, []string{"Max Nicholls", "Ben McKegg"}, []string{"Tom Jones", "Ed Harrison"})
	setState(t, M{"social_only": time.Now().Format("2006-01-02")})
	if !socialOnly(LoadState()) {
		t.Fatal("not social media mode")
	}
	overlayWatchMu.Lock()
	overlayLastPoll = 0
	overlayWatchMu.Unlock()
	f.write(0)
	socialPoll()
	issues := ScorerNameIssues()
	if len(issues) != 1 || gs(issues[0], "name", "") != "SMITH" {
		t.Fatalf("the frame wasn't read: %v", issues)
	}
	overlayWatchMu.Lock()
	last := overlayLastPoll
	overlayWatchMu.Unlock()
	if last != 0 {
		t.Fatal("the server's own poll counted as the overlay")
	}
	// A real overlay polling: exactly one caller may consume /live, so the server waits.
	overlayPolled()
	f.write(0, "batter2_name", "BIG AL")
	socialPoll()
	if len(ScorerNameIssues()) != 1 {
		t.Fatal("polled alongside a real overlay")
	}
	// Yesterday's date: a streaming day again, by itself.
	setState(t, M{"social_only": time.Now().AddDate(0, 0, -1).Format("2006-01-02")})
	if socialOnly(LoadState()) {
		t.Fatal("yesterday's social media mode is still on")
	}
}

// No OBS in social media mode: the checklist is the match, the team sheets, the feed and
// where the graphics go, and nothing starts OBS or goes live.
func TestSocialModeChecklist(t *testing.T) {
	f := newChecklistFake(t)
	f.up(true, false, playing)
	setState(t, M{"social_only": time.Now().Format("2006-01-02"), "live_graphics_post_x": true})
	var ids []string
	for _, x := range gl(ChecklistStatus(), "items") {
		ids = append(ids, gs(x.(M), "id", "")+"="+gs(x.(M), "state", ""))
	}
	mustEq(t, strings.Join(ids, " "), "mode=done match=todo teams=todo scorer=todo post_instagram=na post_x=todo")
	for _, a := range []string{"start_obs", "go_live", "start_replay", "add_camera"} {
		if _, out := ChecklistAction(a); out["ok"] != false {
			t.Fatalf("%s in social media mode: %v", a, out)
		}
	}
	if f.sentAny("StartStream") {
		t.Fatal("went live")
	}
}

// A practice match's live graphics are never posted, whatever the switches say.
func TestPracticeMatchGraphicsNeverPosted(t *testing.T) {
	b, err := os.ReadFile("livegraphics.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, `if !gb(st, "live_graphics_post_"+platform, false) {`)
	if i < 0 || !strings.Contains(src[i:i+400], "rehearsalMatchID() != \"\"") {
		t.Fatal("posting doesn't check for a practice match")
	}
}

// Instagram connected and no tunnel program: the pre-match check says so and fetches it.
func TestPrecheckFetchesTheTunnelForInstagram(t *testing.T) {
	sandbox(t, "")
	mustEq(t, pcTunnel(LoadState()).Status, "skip") // nothing needs it
	if err := os.WriteFile(ConfigFile, []byte("[Social]\ninstagram_token = IGTOKEN123456\ninstagram_user_id = 1784\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !gb(gm(SocialStatus(), "instagram"), "connected", false) {
		t.Fatal("Instagram not connected")
	}
	asked := make(chan bool, 1)
	ensureCloudflared = func(func(string)) (string, error) { asked <- true; return "", errors.New("offline") }
	if cloudflaredFound() {
		t.Skip("this machine has cloudflared installed")
	}
	if r := pcTunnel(LoadState()); r.Status != "warn" {
		t.Fatal(r)
	}
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the check didn't start fetching it")
	}
}
