package server

// Social media mode: a match we can't stream (away, or no camera), with the live graphics
// still made and posted from the scorer's feed. Match day starts it (launcher: "Social
// media only"), which writes today's date into the state's social_only: a date, not a
// switch, so a server started next week, by hand or after a crash a day later, is a
// streaming one again without anyone remembering to turn it off.
//
// There's no OBS, so no overlay polling /live, and /live is where everything follows from
// a frame: the ball log, the live figures, which side is ours, the scorer's names and the
// live graphics. So the server polls itself: the same request the overlay makes, through
// the same handler, from this machine (socialPoll). If a real overlay is polling after all
// (someone opened OBS), the server's own poll stands back, because exactly one caller
// may consume /live.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"
)

// socialOnly: today is a social-media-mode match day.
func socialOnly(st M) bool {
	d := trim(gs(st, "social_only", ""))
	return d != "" && d == time.Now().Format("2006-01-02")
}

type socialPollKey struct{}

// isSocialPoll: the request is the server's own poll (a context value: nothing from the
// network can set it).
func isSocialPoll(r *http.Request) bool {
	v, _ := r.Context().Value(socialPollKey{}).(bool)
	return v
}

// socialPollEvery is the overlay's own pace.
var socialPollEvery = 2500 * time.Millisecond

// socialPoll makes one /live request as the overlay would, unless the real overlay has
// polled in the last 10s.
func socialPoll() {
	overlayWatchMu.Lock()
	last := overlayLastPoll
	overlayWatchMu.Unlock()
	if last != 0 && now()-last < 10 {
		return
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(Port)+"/live", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r = r.WithContext(context.WithValue(r.Context(), socialPollKey{}, true))
	Handler{}.ServeHTTP(httptest.NewRecorder(), r)
}

// startSocialMode is Start's part in social media mode: the server's own poll.
func startSocialMode() {
	say("  Social media mode: no OBS or YouTube today. The scorer's feed still makes the live")
	say("  graphics, and posts them where the Social Media tab says.")
	loop("Social media mode's poll", socialPollEvery, socialPoll)
}

// socialChecklist is the match-day checklist with no OBS: today's match, the team sheets
// (they say which side is ours and who each name is), the scorer's feed, and where the
// graphics go.
func socialChecklist(st M, t float64, job M) M {
	items := []any{}
	item := func(id, label, state, detail, action, actionLabel string) {
		var a, al any
		if action != "" {
			a, al = action, actionLabel
		}
		items = append(items, M{"id": id, "label": label, "state": state, "detail": detail, "action": a, "action_label": al})
	}
	item("mode", "Social media mode", "done", "No OBS or YouTube today: the scorer's feed makes the live graphics.", "", "")
	away := trim(gs(st, "away_team", ""))
	switch {
	case away != "" && away != "Opposition CC":
		item("match", "Today's match", "done", "vs "+away+".", "", "")
	case trim(gs(st, "playcricket_api_key", "")) != "":
		item("match", "Today's match", "todo", "Opposition not set yet.", "fetch_match", "Select Match for Streaming")
	default:
		item("match", "Today's match", "todo", "Opposition not set — type it in Match day → Match.", "", "")
	}
	if ours, theirs := todaysSides(); len(ours) > 0 && len(theirs) > 0 {
		item("teams", "Team sheets", "done", "Both teams are on PlayCricket.", "", "")
	} else {
		item("teams", "Team sheets", "todo", "Not on PlayCricket yet. They say which side is ours and who each "+
			"player is; ask both captains to enter their teams.", "", "")
	}
	fresh, detail := false, ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				fresh, detail = false, "Couldn't check the score feed."
			}
		}()
		fresh, detail = checklistFeed(st, t)
	}()
	switch {
	case fresh:
		item("scorer", "Scorer feed", "done", detail, "", "")
	case gs(st, "pcs_source", "") == "agent":
		item("scorer", "Scorer feed", "todo", detail, "find_agent", "Find scorer laptop")
	default:
		item("scorer", "Scorer feed", "todo", detail, "", "")
	}
	acc := SocialStatus()
	for _, p := range [][2]string{{"instagram", "Instagram"}, {"x", "X"}} {
		on := gb(st, "live_graphics_post_"+p[0], false)
		connected := gb(gm(acc, p[0]), "connected", false)
		switch {
		case on && connected && p[0] == "instagram" && !cloudflaredFound():
			item("post_"+p[0], p[1], "todo", "Waiting for Cloudflare's tunnel program (Instagram collects the "+
				"pictures through it): it's being fetched. See Setup → Run pre-match check if it doesn't arrive.", "", "")
		case on && connected:
			item("post_"+p[0], p[1], "done", "Each live graphic is posted as it's made.", "", "")
		case on:
			item("post_"+p[0], p[1], "todo", "Switched on, but not connected: Social Media → Post to Instagram and X.", "", "")
		default:
			item("post_"+p[0], p[1], "na", "Not posting there (switch it on in Social Media → Live graphics). The graphics are still made.", "", "")
		}
	}
	return M{"items": items, "job": job, "social": true}
}
