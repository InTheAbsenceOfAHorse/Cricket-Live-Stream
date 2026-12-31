package clubsync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"cricketstream/internal/assets"
	"cricketstream/internal/server"
)

// fakeGitHub is the bits of GitHub's API the sync uses: releases, an asset upload, and the
// download that redirects to another host (which must not be sent the token).
type fakeGitHub struct {
	mu       sync.Mutex
	token    string // the token it takes ("" any)
	releases []map[string]any
	files    map[int64][]byte
	nextID   int64
	store    *httptest.Server
	leaked   bool // the file store was sent the token
}

func newFake(t *testing.T, token string) *fakeGitHub {
	f := &fakeGitHub{token: token, files: map[int64][]byte{}, nextID: 1}
	f.store = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			f.leaked = true
		}
		var id int64
		fmt.Sscan(strings.TrimPrefix(r.URL.Path, "/"), &id)
		f.mu.Lock()
		b := f.files[id]
		f.mu.Unlock()
		w.Write(b)
	}))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.token != "" && r.Header.Get("Authorization") != "Bearer "+f.token {
			w.WriteHeader(401)
			io.WriteString(w, `{"message":"Bad credentials"}`)
			return
		}
		p := r.URL.Path
		switch {
		case r.Method == "GET" && strings.HasSuffix(p, "/releases"):
			json.NewEncoder(w).Encode(f.releases)
		case r.Method == "POST" && strings.HasSuffix(p, "/releases"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			rel := map[string]any{"id": f.nextID, "tag_name": body["tag_name"], "name": body["name"], "body": body["body"], "assets": []any{}}
			f.nextID++
			f.releases = append(f.releases, rel)
			json.NewEncoder(w).Encode(rel)
		case r.Method == "POST" && strings.Contains(p, "/assets"):
			b, _ := io.ReadAll(r.Body)
			var relID int64
			fmt.Sscan(strings.Split(strings.Split(p, "/releases/")[1], "/")[0], &relID)
			aid := 1000 + f.nextID
			f.nextID++
			f.files[aid] = b
			for _, rel := range f.releases {
				if rel["id"] == relID {
					rel["assets"] = append(rel["assets"].([]any), map[string]any{"id": aid, "name": r.URL.Query().Get("name"), "size": len(b)})
				}
			}
			w.WriteHeader(201)
			io.WriteString(w, "{}")
		case r.Method == "GET" && strings.Contains(p, "/releases/assets/"):
			var aid int64
			fmt.Sscan(p[strings.LastIndex(p, "/")+1:], &aid)
			http.Redirect(w, r, f.store.URL+"/"+fmt.Sprint(aid), http.StatusFound)
		case r.Method == "DELETE" && strings.Contains(p, "/releases/"):
			var id int64
			fmt.Sscan(p[strings.LastIndex(p, "/")+1:], &id)
			var keep []map[string]any
			for _, rel := range f.releases {
				if rel["id"] != id {
					keep = append(keep, rel)
				}
			}
			f.releases = keep
			w.WriteHeader(204)
		case r.Method == "DELETE" && strings.Contains(p, "/git/refs/tags/"):
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"Not Found"}`)
		}
	}))
	t.Cleanup(func() { api.Close(); f.store.Close() })
	savedA, savedU := API, Uploads
	API, Uploads = api.URL+"/", api.URL+"/"
	t.Cleanup(func() { API, Uploads = savedA, savedU })
	return f
}

func laptop(t *testing.T, config string) string {
	t.Helper()
	d := t.TempDir()
	saved := assets.Dir()
	t.Cleanup(func() { assets.SetDir(saved); server.SetAppDir(saved) })
	assets.SetDir(d)
	server.SetAppDir(d)
	os.WriteFile(filepath.Join(d, "config.ini"), []byte(config), 0o600)
	return d
}

const masterINI = "[App]\nrole = streaming\n\n[Club]\nname = Old Buckenham CC\n\n[API]\nplaycricket_key = pc-SECRET\n\n" +
	"[Sync]\nrepo = obcc/setup\ntoken = tok-write\nmaster = yes\n"
const otherINI = "[App]\nrole = streaming\n\n[Stream]\nyoutube_stream_key = key-2nd\n\n[Sync]\nrepo = obcc/setup\ntoken = tok-write\n"

func TestPublishThenInstallOnAnotherLaptop(t *testing.T) {
	gh := newFake(t, "tok-write")
	m := laptop(t, masterINI)
	server.SaveState(server.M{"home_team": "Old Buckenham CC", "club_sponsor_name": "Griffin Hotel"})
	os.MkdirAll(filepath.Join(m, "player-batting"), 0o755)
	os.WriteFile(filepath.Join(m, "player-batting", "301.png"), []byte("\x89PNG\r\n\x1a\nbat"), 0o644)
	p, err := Publish("test", "New sponsor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.Tag, TagPrefix) || len(gh.releases) != 1 || Load().Installed != p.Tag {
		t.Fatalf("published %+v, releases %v", p, gh.releases)
	}
	if !strings.HasPrefix(gh.releases[0]["body"].(string), "New sponsor") {
		t.Error("the note goes on the release")
	}
	// The master never installs.
	if r, _ := Check(); r.Installed {
		t.Error("the master installed its own")
	}

	o := laptop(t, otherINI)
	r, err := Check()
	if err != nil || !r.Installed || r.Tag != p.Tag {
		t.Fatalf("%+v %v", r, err)
	}
	if gh.leaked {
		t.Error("the token was sent to the file store")
	}
	if _, err := os.Stat(filepath.Join(o, "player-batting", "301.png")); err != nil {
		t.Error("the player's picture didn't arrive")
	}
	if server.LoadState()["club_sponsor_name"] != "Griffin Hotel" {
		t.Error("the club's settings didn't arrive")
	}
	if Load().Installed != p.Tag {
		t.Error("not recorded as installed")
	}
	// Up to date: nothing to do.
	if r, _ := Check(); r.Installed || !r.UpToDate {
		t.Errorf("again: %+v", r)
	}
}

func TestRollBackAndKeepingTen(t *testing.T) {
	gh := newFake(t, "")
	m := laptop(t, masterINI)
	pub := func(sponsor string) string {
		server.SaveState(server.M{"club_sponsor_name": sponsor})
		if _, err := Publish("test", ""); err != nil {
			t.Fatal(err)
		}
		// Tags are by the second: make them differ.
		gh.mu.Lock()
		last := gh.releases[len(gh.releases)-1]
		last["tag_name"] = fmt.Sprintf("%s2026010%d-000000", TagPrefix, len(gh.releases))
		gh.mu.Unlock()
		return last["tag_name"].(string)
	}
	_ = m
	pub("First")
	laptop(t, otherINI)
	if _, err := Check(); err != nil {
		t.Fatal(err)
	}
	laptop2 := assets.Dir()
	// The master publishes again; this laptop installs it, then goes back.
	assets.SetDir(m)
	server.SetAppDir(m)
	pub("Second")
	assets.SetDir(laptop2)
	server.SetAppDir(laptop2)
	if r, err := Check(); err != nil || !r.Installed {
		t.Fatal(r, err)
	}
	if server.LoadState()["club_sponsor_name"] != "Second" {
		t.Fatal("second not installed")
	}
	if _, err := RollBack(); err != nil {
		t.Fatal(err)
	}
	if server.LoadState()["club_sponsor_name"] != "First" {
		t.Error("not rolled back")
	}
	if r, _ := Check(); r.Installed {
		t.Error("a roll back holds until the master publishes again")
	}
	// GitHub keeps the newest ten.
	assets.SetDir(m)
	server.SetAppDir(m)
	for i := 0; i < 11; i++ {
		pub(fmt.Sprint("Sponsor ", i))
	}
	gh.mu.Lock()
	n := len(gh.releases)
	var tags []string
	for _, r := range gh.releases {
		tags = append(tags, r["tag_name"].(string))
	}
	gh.mu.Unlock()
	sort.Strings(tags)
	if n != keepReleases {
		t.Errorf("%d releases kept: %v", n, tags)
	}
}

func TestSayWhatToDoAndNeverTheToken(t *testing.T) {
	newFake(t, "the-right-one")
	laptop(t, "[Sync]\nrepo = obcc/setup\ntoken = tok-WRONG\n")
	_, err := Check()
	if err == nil || !strings.Contains(err.Error(), "didn't accept the token") || strings.Contains(err.Error(), "tok-WRONG") {
		t.Errorf("%v", err)
	}
	laptop(t, "[Sync]\nrepo = obcc/setup\ntoken = tok\n")
	if _, err := Publish("x", ""); err == nil || !strings.Contains(err.Error(), "only the master") {
		t.Errorf("publish from a laptop that isn't the master: %v", err)
	}
	if err := Save("https://github.com/obcc/setup.git", "", true); err != nil || Load().Repo != "obcc/setup" || !Load().Master || Load().Token != "tok" {
		t.Errorf("save: %v %+v", err, Load())
	}
	if err := Save("not a repo", "", false); err == nil {
		t.Error("a bad repository name")
	}
}
