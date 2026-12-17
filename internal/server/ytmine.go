package server

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"cricketstream/internal/obs"
)

// This laptop's own YouTube broadcast. A club with a laptop at every match streams them
// all at once to one channel, each laptop on its own stream key, so "the channel's live
// broadcast" is several: the first one YouTube lists could be another laptop's, and its
// title, chapters, viewer count (sponsor airtime) and match page link with it. A broadcast
// says which stream it's bound to (contentDetails.boundStreamId), and a stream says its
// key (cdn.ingestionInfo.streamName), so each laptop keeps to the broadcasts on its key.
// With the key unknown (or YouTube not saying), it's one laptop, as before: all of them.

// ytStreamKey is the key this laptop streams on: the one OBS sends (its profile's
// service.json; OBS signed in to YouTube keeps its broadcast's key there too), else the one
// from Settings. A test seam.
var ytStreamKey = func() string {
	if p := obs.ActiveProfileINI(obs.ConfigDir()); p != "" {
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(p), "service.json")); err == nil {
			var sv struct {
				Settings struct {
					Key string `json:"key"`
				} `json:"settings"`
			}
			if json.Unmarshal(b, &sv) == nil && trim(sv.Settings.Key) != "" {
				return trim(sv.Settings.Key)
			}
		}
	}
	return trim(gs(LoadState(), "youtube_stream_key", ""))
}

var ytOwn struct {
	sync.Mutex
	key, id string
	at      time.Time
}

// ytOwnStreamID is the YouTube stream this laptop sends to ("" when unknown), kept 15
// minutes: a key's stream doesn't change during a match.
func ytOwnStreamID(yt *YTClient) string {
	key := ytStreamKey()
	if key == "" {
		return ""
	}
	ytOwn.Lock()
	defer ytOwn.Unlock()
	if ytOwn.key == key && time.Since(ytOwn.at) < 15*time.Minute {
		return ytOwn.id
	}
	r, err := yt.Get("liveStreams", url.Values{"part": {"id,cdn"}, "mine": {"true"}, "maxResults": {"50"}})
	if err != nil {
		return "" // not cached: ask again next time
	}
	id := ""
	for _, s := range items(r) {
		if gs(gm(gm(s, "cdn"), "ingestionInfo"), "streamName", "") == key {
			id = gs(s, "id", "")
			break
		}
	}
	ytOwn.key, ytOwn.id, ytOwn.at = key, id, time.Now()
	return id
}

// ytOnlyOurs keeps the broadcasts bound to this laptop's stream. They must have been asked
// for with part contentDetails. With this laptop's stream unknown, all of them (one laptop);
// with it known, never another laptop's, even when that leaves none.
func ytOnlyOurs(yt *YTClient, bs []M) []M {
	id := ytOwnStreamID(yt)
	if id == "" {
		return bs
	}
	var out []M
	for _, b := range bs {
		if gs(gm(b, "contentDetails"), "boundStreamId", "") == id {
			out = append(out, b)
		}
	}
	return out
}
