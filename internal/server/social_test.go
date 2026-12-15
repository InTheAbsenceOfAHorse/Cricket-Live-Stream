package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// X's own worked example of signing a request ("Creating a signature", developer docs).
func TestOAuthSignatureMatchesXsExample(t *testing.T) {
	keys := map[string]string{
		"x_api_key":       "xvz1evFS4wEEPTGEFPHBog",
		"x_api_secret":    "kAcSOqF21Fu85e7zjz7ZN2U4ZRhfV3WpwPAoE3Z7kBw",
		"x_access_token":  "370773112-GmHxMAgYyLbNEtIKZeRNFsMKPR9EyMZeS9weJAEb",
		"x_access_secret": "LswwdoUaIvS8ltyTt5jkRh4J50vUPVVHtR2YPi5kE",
	}
	h := oauthHeader("POST", "https://api.twitter.com/1.1/statuses/update.json",
		url.Values{"include_entities": {"true"}, "status": {"Hello Ladies + Gentlemen, a signed OAuth request!"}},
		keys, "kYjzVBB8Y0ZFabxSWbWovY3uYSQ2pTgmZeNu2VS4cg", 1318622958)
	if !strings.Contains(h, `oauth_signature="hCtSmYh%2BiHYCEqBWrE7C7hYmtUk%3D"`) {
		t.Fatalf("wrong signature: %s", h)
	}
}

func TestXWeight(t *testing.T) {
	mustEq(t, xWeight("Old Buckenham won by 9 wickets"), 30)
	mustEq(t, xWeight("Won 🏏"), 6) // the emoji counts 2
	mustEq(t, xWeight("café — “quoted”"), 15)
}

// socialSandbox: a sandbox with one folder of match graphics (two PNGs, one see-through).
func socialSandbox(t *testing.T) *testServer {
	s := newTestServer(t, "pw")
	os.WriteFile(ConfigFile, []byte("[Club]\nname = Old Buckenham CC\n"), 0o644)
	dir := filepath.Join(graphicsOutRoot(), "2026-08-01 Old Buckenham v Garboldisham")
	os.MkdirAll(dir, 0o755)
	for i, name := range []string{"1-result.png", "2-top-scorer.png"} {
		img := image.NewNRGBA(image.Rect(0, 0, 60, 75))
		for y := 0; y < 75; y++ {
			for x := 0; x < 60; x++ {
				img.Set(x, y, color.NRGBA{uint8(40 * i), 90, 160, uint8(255 * (1 - i))})
			}
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
	}
	return s
}

func writeSocialConfig(t *testing.T, kv map[string]string) {
	for k, v := range kv {
		if err := persistConfigValue("Social", k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPersistConfigValueKeepsTheRest(t *testing.T) {
	sandbox(t, "")
	os.WriteFile(ConfigFile, []byte("; the club's settings\n[Auth]\nclub_password = x\n\n[Social]\n; keys\nx_api_key = old\n"), 0o644)
	persistConfigValue("Social", "x_api_key", "new")
	persistConfigValue("Social", "instagram_token", "tok")
	persistConfigValue("Alerts", "discord_webhook", "hook")
	b, _ := os.ReadFile(ConfigFile)
	got := string(b)
	for _, want := range []string{"; the club's settings", "[Auth]\nclub_password = x", "; keys", "x_api_key = new", "instagram_token = tok", "[Alerts]\ndiscord_webhook = hook"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "old") || strings.Count(got, "[Social]") != 1 {
		t.Fatalf("not edited in place:\n%s", got)
	}
}

// fakeX answers like X's API and keeps what it was sent.
type fakeX struct {
	mu     sync.Mutex
	media  [][]byte
	tweets []M
	auth   []string
	status int
}

func (f *fakeX) start(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if f.status != 0 {
			w.WriteHeader(f.status)
			w.Write([]byte(`{"title":"Unauthorized","detail":"Unauthorized"}`))
			return
		}
		switch r.URL.Path {
		case "/2/users/me":
			w.Write([]byte(`{"data":{"id":"99","username":"OldBuckCC"}}`))
		case "/2/media/upload":
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			var data []byte
			cat := ""
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(p)
				if p.FormName() == "media" {
					data = b
				} else if p.FormName() == "media_category" {
					cat = string(b)
				}
			}
			if cat != "tweet_image" || len(data) == 0 {
				w.WriteHeader(400)
				return
			}
			f.media = append(f.media, data)
			w.Write([]byte(`{"data":{"id":"` + string(rune('0'+len(f.media))) + `00","media_key":"3_1"}}`))
		case "/2/tweets":
			var m M
			json.NewDecoder(r.Body).Decode(&m)
			f.tweets = append(f.tweets, m)
			w.WriteHeader(201)
			w.Write([]byte(`{"data":{"id":"1800000000000000001","text":"x"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	saved := xAPI
	xAPI = srv.URL
	t.Cleanup(func() { xAPI = saved })
}

func TestPostToX(t *testing.T) {
	s := socialSandbox(t)
	fx := &fakeX{}
	fx.start(t)
	auth := s.bearer("pw")

	// Connecting: the keys go to config.ini, the account's name comes back, never a key.
	_, d := s.postJSON("/socials/accounts", M{"x_api_key": "ak", "x_api_secret": "as", "x_access_token": "at", "x_access_secret": "ts"}, auth)
	if d["ok"] != true {
		t.Fatalf("connect: %v", d)
	}
	_, st := s.getJSON("/socials/accounts", auth)
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), `"ak"`) || strings.Contains(string(raw), `"at"`) || !strings.Contains(string(raw), "OldBuckCC") {
		t.Fatalf("status: %s", raw)
	}
	cfg, _ := os.ReadFile(ConfigFile)
	if !strings.Contains(string(cfg), "x_access_secret = ts") {
		t.Fatalf("keys not saved: %s", cfg)
	}
	_, g := s.getJSON("/socials/graphics", auth)
	folders := gl(g, "folders")
	if len(folders) != 1 {
		t.Fatalf("graphics: %v", g)
	}
	folder := gs(folders[0].(map[string]any), "folder", "")

	text := "Old Buckenham beat Garboldisham by 9 wickets 🏏"
	_, d = s.postJSON("/socials/post", M{"platform": "x", "folder": folder, "files": []string{"2-top-scorer.png", "1-result.png"}, "text": text}, auth)
	if d["ok"] != true || gs(d, "url", "") != "https://x.com/OldBuckCC/status/1800000000000000001" {
		t.Fatalf("post: %v", d)
	}
	if len(fx.media) != 2 || len(fx.tweets) != 1 {
		t.Fatalf("sent %d pictures, %d posts", len(fx.media), len(fx.tweets))
	}
	for _, m := range fx.media {
		if _, err := jpeg.Decode(bytes.NewReader(m)); err != nil {
			t.Fatalf("picture isn't a JPEG: %v", err)
		}
	}
	tw := fx.tweets[0]
	ids := gl(gm(tw, "media"), "media_ids")
	if gs(tw, "text", "") != text || len(ids) != 2 || ids[0] != "100" || ids[1] != "200" {
		t.Fatalf("post sent: %v", tw)
	}
	for _, a := range fx.auth {
		if !strings.HasPrefix(a, "OAuth ") || !strings.Contains(a, `oauth_consumer_key="ak"`) || !strings.Contains(a, `oauth_token="at"`) {
			t.Fatalf("not signed: %s", a)
		}
	}

	// The same match again asks first, and posts only when told to.
	_, d = s.postJSON("/socials/post", M{"platform": "x", "folder": folder, "files": []string{"1-result.png"}, "text": "again"}, auth)
	if d["ok"] != false || gs(d, "posted_before", "") == "" || len(fx.tweets) != 1 {
		t.Fatalf("second post: %v (%d posts)", d, len(fx.tweets))
	}
	_, d = s.postJSON("/socials/post", M{"platform": "x", "folder": folder, "files": []string{"1-result.png"}, "text": "again", "again": true}, auth)
	if d["ok"] != true || len(fx.tweets) != 2 {
		t.Fatalf("post again: %v", d)
	}

	// Too long, too many pictures, a file from outside the graphics: refused, nothing sent.
	for _, bad := range []M{
		{"platform": "x", "folder": folder, "text": strings.Repeat("a", 281)},
		{"platform": "x", "folder": folder, "files": []string{"1-result.png", "1-result.png", "1-result.png", "1-result.png", "1-result.png"}},
		{"platform": "x", "folder": folder, "files": []string{"../../config.ini"}, "again": true},
		{"platform": "x", "folder": "..", "files": []string{"config.ini"}, "again": true},
		{"platform": "facebook", "folder": folder, "text": "hi"},
	} {
		_, d = s.postJSON("/socials/post", bad, auth)
		if d["ok"] != false || gs(d, "error", "") == "" {
			t.Fatalf("%v: %v", bad, d)
		}
	}
	if len(fx.tweets) != 2 {
		t.Fatalf("a refused post reached X")
	}

	// Without a login: nothing.
	if code, _ := s.postJSON("/socials/post", M{"platform": "x", "text": "hi"}); code != 401 && code != 403 {
		t.Fatalf("no login: %d", code)
	}
	if code, _ := s.getJSON("/socials/accounts"); code != 401 && code != 403 {
		t.Fatalf("no login: %d", code)
	}
}

func TestXRefusalInPlainWords(t *testing.T) {
	s := socialSandbox(t)
	fx := &fakeX{status: 401}
	fx.start(t)
	_, d := s.postJSON("/socials/accounts", M{"x_api_key": "ak", "x_api_secret": "as", "x_access_token": "at", "x_access_secret": "ts"}, s.bearer("pw"))
	if d["ok"] != false || !strings.Contains(gs(d, "error", ""), "check all four") {
		t.Fatalf("%v", d)
	}
}

// fakeIG answers like graph.instagram.com, fetching each image_url as Instagram does.
type fakeIG struct {
	mu        sync.Mutex
	fetched   [][]byte
	creates   []url.Values
	published []string
	refreshed int
	tokens    []string
}

func (f *fakeIG) start(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.mu.Lock()
		f.tokens = append(f.tokens, r.Form.Get("access_token"))
		f.mu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/refresh_access_token":
			f.mu.Lock()
			f.refreshed++
			f.mu.Unlock()
			w.Write([]byte(`{"access_token":"renewed-token","token_type":"bearer","expires_in":5184000}`))
		case p == "/v26.0/me":
			if r.Form.Get("access_token") == "bad" {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"message":"Invalid OAuth access token","code":190}}`))
				return
			}
			w.Write([]byte(`{"user_id":"17841400000000000","username":"oldbuckcc","id":"9"}`))
		case p == "/v26.0/17841400000000000/media" && r.Method == "POST":
			f.mu.Lock()
			f.creates = append(f.creates, r.PostForm)
			n := len(f.creates)
			f.mu.Unlock()
			if u := r.PostForm.Get("image_url"); u != "" {
				res, err := http.Get(u)
				if err != nil || res.StatusCode != 200 {
					w.WriteHeader(400)
					w.Write([]byte(`{"error":{"message":"Only photo or video can be accepted as media type.","code":9004}}`))
					return
				}
				b, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
					w.WriteHeader(400)
					return
				}
				f.mu.Lock()
				f.fetched = append(f.fetched, b)
				f.mu.Unlock()
			}
			w.Write([]byte(`{"id":"c` + string(rune('0'+n)) + `"}`))
		case p == "/v26.0/17841400000000000/media_publish":
			f.mu.Lock()
			f.published = append(f.published, r.PostForm.Get("creation_id"))
			f.mu.Unlock()
			w.Write([]byte(`{"id":"18000000000000001"}`))
		case p == "/v26.0/18000000000000001":
			w.Write([]byte(`{"permalink":"https://www.instagram.com/p/ABC123/","id":"18000000000000001"}`))
		case strings.HasPrefix(p, "/v26.0/c"):
			w.Write([]byte(`{"status_code":"FINISHED","id":"` + strings.TrimPrefix(p, "/v26.0/") + `"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	savedAPI, savedTunnel, savedWait := igAPI, startPostTunnel, igWait
	igAPI, igWait = srv.URL, time.Millisecond
	// The tunnel: the pictures' own loopback server stands in for the public address.
	startPostTunnel = func(local, probe string) (string, func(), error) { return local, func() {}, nil }
	t.Cleanup(func() { igAPI, startPostTunnel, igWait = savedAPI, savedTunnel, savedWait })
}

func TestPostToInstagram(t *testing.T) {
	s := socialSandbox(t)
	fi := &fakeIG{}
	fi.start(t)
	auth := s.bearer("pw")

	_, d := s.postJSON("/socials/accounts", M{"instagram_token": "IGAAtoken123"}, auth)
	if d["ok"] != true || gs(gm(gm(d, "accounts"), "instagram"), "username", "") != "oldbuckcc" {
		t.Fatalf("connect: %v", d)
	}
	_, g := s.getJSON("/socials/graphics", auth)
	folder := gs(gl(g, "folders")[0].(map[string]any), "folder", "")

	report := "Old Buckenham chased down 252 with nine wickets to spare. #cricket"
	_, d = s.postJSON("/socials/post", M{"platform": "instagram", "folder": folder, "files": []string{"1-result.png", "2-top-scorer.png"}, "text": report}, auth)
	if d["ok"] != true || gs(d, "url", "") != "https://www.instagram.com/p/ABC123/" {
		t.Fatalf("post: %v", d)
	}
	if len(fi.fetched) != 2 || len(fi.creates) != 3 || len(fi.published) != 1 {
		t.Fatalf("fetched %d, created %d, published %d", len(fi.fetched), len(fi.creates), len(fi.published))
	}
	for i := 0; i < 2; i++ {
		if fi.creates[i].Get("is_carousel_item") != "true" || fi.creates[i].Get("caption") != "" {
			t.Fatalf("child %d: %v", i, fi.creates[i])
		}
	}
	car := fi.creates[2]
	if car.Get("media_type") != "CAROUSEL" || car.Get("children") != "c1,c2" || car.Get("caption") != report || fi.published[0] != "c3" {
		t.Fatalf("carousel: %v, published %v", car, fi.published)
	}
	// The see-through picture went as a JPEG on white.
	im, _ := jpeg.Decode(bytes.NewReader(fi.fetched[1]))
	if r, g, b, _ := im.At(5, 5).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("see-through not on white: %d %d %d", r>>8, g>>8, b>>8)
	}

	// One picture: no carousel.
	fi.creates = nil
	_, d = s.postJSON("/socials/post", M{"platform": "instagram", "folder": folder, "files": []string{"1-result.png"}, "text": "One", "again": true}, auth)
	if d["ok"] != true || len(fi.creates) != 1 || fi.creates[0].Get("caption") != "One" || fi.creates[0].Get("media_type") != "" {
		t.Fatalf("single: %v %v", d, fi.creates)
	}

	// Instagram needs a picture, and a caption within its limits.
	for _, bad := range []M{
		{"platform": "instagram", "folder": folder, "text": "no pictures", "again": true},
		{"platform": "instagram", "folder": folder, "files": []string{"1-result.png"}, "text": strings.Repeat("#a ", 31), "again": true},
		{"platform": "instagram", "folder": folder, "files": []string{"1-result.png"}, "text": strings.Repeat("a", 2201), "again": true},
	} {
		if _, d = s.postJSON("/socials/post", bad, auth); d["ok"] != false {
			t.Fatalf("%v: %v", bad, d)
		}
	}
}

func TestInstagramTokenRenewsWeekly(t *testing.T) {
	socialSandbox(t)
	fi := &fakeIG{}
	fi.start(t)
	writeSocialConfig(t, map[string]string{"instagram_token": "IGold", "instagram_token_at": time.Now().Add(-2 * 24 * time.Hour).UTC().Format(time.RFC3339)})
	igRefreshIfDue()
	mustEq(t, fi.refreshed, 0, "renewed a 2-day-old token")
	writeSocialConfig(t, map[string]string{"instagram_token_at": time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339)})
	igRefreshIfDue()
	mustEq(t, fi.refreshed, 1)
	c := socialConfig()
	mustEq(t, c["instagram_token"], "renewed-token")
	if at, _ := time.Parse(time.RFC3339, c["instagram_token_at"]); time.Since(at) > time.Minute {
		t.Fatalf("renewal time not kept: %v", c["instagram_token_at"])
	}
}

func TestInstagramErrorsNeverShowTheToken(t *testing.T) {
	s := socialSandbox(t)
	fi := &fakeIG{}
	fi.start(t)
	_, d := s.postJSON("/socials/accounts", M{"instagram_token": "bad"}, s.bearer("pw"))
	if d["ok"] != false || !strings.Contains(gs(d, "error", ""), "expired") {
		t.Fatalf("%v", d)
	}
	saved := igAPI
	igAPI = "http://127.0.0.1:1" // nothing there: the error would quote the URL
	defer func() { igAPI = saved }()
	writeSocialConfig(t, map[string]string{"instagram_token": "IGsecretvalue"})
	_, _, err := igCheck()
	if err == nil || strings.Contains(err.Error(), "IGsecretvalue") {
		t.Fatalf("%v", err)
	}
}

func TestPicturesServerServesOnlyThePost(t *testing.T) {
	base, key, stop, err := servePictures([][]byte{[]byte("one"), []byte("two")})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	get := func(p string) int {
		res, err := http.Get(base + p)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	mustEq(t, get("/"+key+"/1.jpg"), 200)
	mustEq(t, get("/"+key+"/2.jpg"), 200)
	mustEq(t, get("/"+key+"/ping"), 200)
	for _, p := range []string{"/" + key + "/3.jpg", "/" + key + "/0.jpg", "/" + key + "/01.jpg", "/1.jpg", "/control", "/" + key + "/../config.ini"} {
		if c := get(p); c == 200 {
			t.Fatalf("%s answered", p)
		}
	}
}
