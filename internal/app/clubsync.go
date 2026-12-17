package app

import (
	"fmt"
	"net/http"
	"strings"

	"cricketstream/internal/clubsync"
)

// Sharing the club's set-up between laptops (internal/clubsync): every laptop but the master
// looks for a newer set-up when the window opens and again as match day starts (never during
// it: the server would be using the settings), and installs it. The settings page sets it up
// and publishes from the master. Test seams.
var (
	syncCheck   = clubsync.Check
	syncPublish = clubsync.Publish
)

// syncShares: this laptop takes the club's set-up from the master.
func syncShares() bool {
	s := clubsync.Load()
	return s.On() && !s.Master
}

// syncNow looks for a newer club set-up and installs it, saying what happened in the
// activity log. Waits for one already looking (clubsync holds a lock).
func syncNow(when string) {
	if !syncShares() {
		return
	}
	fmt.Println("  Looking for a newer club set-up from the master laptop" + when + "…")
	r, err := syncCheck()
	switch {
	case err != nil:
		fmt.Println("  ⚠ Couldn't check the club's set-up: " + err.Error() + ". This laptop carries on with what it has.")
	default:
		fmt.Println("  ✓ " + r.Message)
	}
}

// syncAtOpen is the look when the window opens (the streaming laptop only), in the background.
func (a *App) syncAtOpen() {
	if syncShares() {
		go func() {
			defer crashed()
			syncNow("")
		}()
	}
}

// syncSetup is the settings page's "Share the club's set-up": POST /setup/sync with an
// action: status, save {repo, token, master}, publish {note}, check, rollback.
func (a *App) syncSetup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action, Repo, Token, Note string
		Master                    bool
	}
	readBody(r, &body)
	busy := false
	switch a.currentPhase() {
	case phStarting, phRunning:
		busy = true
	}
	fail := func(msg string, code int) {
		writeJSON(w, map[string]any{"ok": false, "error": msg, "status": clubsync.Status()}, code)
	}
	switch body.Action {
	case "status":
	case "save":
		if err := clubsync.Save(body.Repo, body.Token, body.Master); err != nil {
			fail(capital(err.Error())+".", 400)
			return
		}
		fmt.Println("  ✓ Saved how this laptop shares the club's set-up.")
	case "publish":
		p, err := syncPublish(a.opts.Version, body.Note)
		if err != nil {
			fail(capital(err.Error())+".", 400)
			return
		}
		fmt.Printf("  ✓ Published the club's set-up for the other laptops (%.1f MB)\n", float64(p.Bytes)/(1<<20))
		writeJSON(w, map[string]any{"ok": true, "published": p, "status": clubsync.Status()}, 200)
		return
	case "check", "rollback":
		if busy {
			fail("Not during match day: the set-up is installed before match day starts.", 409)
			return
		}
		do := syncCheck
		if body.Action == "rollback" {
			do = clubsync.RollBack
		}
		res, err := do()
		if err != nil {
			fail(capital(err.Error())+".", 400)
			return
		}
		fmt.Println("  ✓ " + res.Message)
		writeJSON(w, map[string]any{"ok": true, "result": res, "status": clubsync.Status()}, 200)
		return
	default:
		fail("Unknown action", 400)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": clubsync.Status()}, 200)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
