package app

import (
	"strings"
	"testing"
	"time"

	"cricketstream/internal/assets"
	"cricketstream/internal/clubsync"
	"cricketstream/internal/console"
	"cricketstream/internal/server"
)

var _ console.Chooser = (*asker)(nil) // the window offers a list, not a typed number

// "Which match is this laptop for?" in the window: a button per option, the answer its
// number; an answer the page couldn't make sense of is the one offered first.
func TestChooseInTheWindow(t *testing.T) {
	a := newAsker()
	for _, c := range []struct {
		text string
		want int
	}{{"0", 0}, {"", 1}, {"7", 1}} {
		done := make(chan int, 1)
		go func() { n, _ := a.Choose("Which match?", []string{"1st XI", "2nd XI"}, 1); done <- n }()
		var q *question
		for deadline := time.Now().Add(2 * time.Second); q == nil && time.Now().Before(deadline); {
			q = a.Current()
			time.Sleep(time.Millisecond)
		}
		if q == nil || q.Kind != "choose" || len(q.Options) != 2 || q.Choice != 1 {
			t.Fatalf("question %+v", q)
		}
		a.Answer(q.ID, answer{Text: c.text})
		if got := <-done; got != c.want {
			t.Errorf("answer %q: %d, want %d", c.text, got, c.want)
		}
	}
}

// Sharing the club's set-up from the window's settings page: only the page itself (its
// key, its origin), and never installing during match day; match day's start looks first.
func TestShareTheClubsSetUp(t *testing.T) {
	ta := newTestApp(t)
	server.SetAppDir(ta.dir)
	t.Cleanup(func() { server.SetAppDir(assets.Dir()) })
	ta.saveSetup(M{"role": "streaming", "name": "Test Town CC", "pc_id": "4242"})
	h := map[string]string{"Origin": ta.srv.URL, "X-App-Key": ta.key}
	if r := ta.do("POST", "/setup/sync", M{"action": "status"}, map[string]string{"Origin": ta.srv.URL}); r.status != 403 {
		t.Errorf("without the page's key: %d", r.status)
	}
	if r := ta.do("POST", "/setup/sync", M{"action": "status"}, map[string]string{"Origin": "http://evil.example", "X-App-Key": ta.key}); r.status != 403 {
		t.Errorf("from another site: %d", r.status)
	}
	if r := ta.do("POST", "/setup/sync", M{"action": "save", "repo": "testtown/setup", "token": "github_pat_X"}, h); r.status != 200 {
		t.Fatalf("save: %d %s", r.status, r.body)
	}
	r := ta.do("POST", "/setup/sync", M{"action": "status"}, h)
	if !strings.Contains(r.body, `"repo":"testtown/setup"`) || strings.Contains(r.body, "github_pat_X") || !strings.Contains(r.body, `"has_token":true`) {
		t.Errorf("status shows the token, or not the repo: %s", r.body)
	}
	checks := 0
	saved := syncCheck
	syncCheck = func() (clubsync.Result, error) { checks++; return clubsync.Result{Message: "up to date"}, nil }
	t.Cleanup(func() { syncCheck = saved })
	ta.App.mu.Lock()
	ta.App.phase = phRunning
	ta.App.mu.Unlock()
	if r := ta.do("POST", "/setup/sync", M{"action": "check"}, h); r.status != 409 || checks != 0 {
		t.Errorf("installing during match day: %d (%d checks)", r.status, checks)
	}
	ta.App.mu.Lock()
	ta.App.phase = phHome
	ta.App.mu.Unlock()
	syncNow(" before match day")
	if checks != 1 {
		t.Errorf("match day's start didn't look: %d", checks)
	}
}
