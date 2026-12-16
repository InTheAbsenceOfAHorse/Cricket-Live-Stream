package server

// Posting to Instagram: an Instagram professional (business or creator) account, through
// "Instagram API with Instagram Login" (graph.instagram.com). The club makes a Meta app,
// adds its Instagram account to it, and generates a token in the app's dashboard: that
// token is long-lived (60 days), and igRefreshIfDue renews it a week at a time so it never
// runs out while the app is used.
//
// Instagram never takes a picture upload: it fetches each one from a public address
// ("it must be on a public server" — the content publishing guide), and only JPEGs. The
// laptop has no public address, so for the minute a post takes, a tiny server serving only
// that post's pictures, at a random path, is put on the internet through a Cloudflare
// quick tunnel (the free cloudflared program, the same one the remote panel uses), and
// both are closed the moment Instagram has them. The control panel is never exposed.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"cricketstream/internal/cloudflared"
)

var (
	igAPI    = "https://graph.instagram.com" // tests point it at a fake Instagram
	igAPIVer = "v26.0"
	igClient = &http.Client{Timeout: 60 * time.Second}
	igWait   = 3 * time.Second // between asking Instagram whether a picture's ready
)

// igDo calls the Instagram API. The token travels in the form or query, so every error is
// cleaned of it before anyone sees it.
func igDo(method, path string, params url.Values) (M, error) {
	token := socialConfig()["instagram_token"]
	params.Set("access_token", token)
	u := igAPI + "/" + igAPIVer + path
	var req *http.Request
	var err error
	if method == "GET" {
		req, err = http.NewRequest("GET", u+"?"+params.Encode(), nil)
	} else {
		req, err = http.NewRequest(method, u, strings.NewReader(params.Encode()))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return nil, igClean(err, token)
	}
	res, err := igClient.Do(req)
	if err != nil {
		return nil, igClean(fmt.Errorf("couldn't reach Instagram (%v)", err), token)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out M
	json.Unmarshal(raw, &out)
	if res.StatusCode >= 300 || out["error"] != nil {
		e := gm(out, "error")
		msg := trim(gs(e, "error_user_msg", ""))
		if msg == "" {
			msg = trim(gs(e, "message", ""))
		}
		if gi(e, "code", 0) == 190 {
			msg = "the Instagram token has expired or was withdrawn: generate a new one in the Meta app's dashboard"
		}
		if msg == "" {
			msg = fmt.Sprintf("error %d", res.StatusCode)
		}
		return nil, igClean(fmt.Errorf("Instagram: %s", msg), token)
	}
	return out, nil
}

func igClean(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), token, "…"))
}

// igCheck is the Instagram account the token belongs to: its ID and username.
func igCheck() (string, string, error) {
	if socialConfig()["instagram_token"] == "" {
		return "", "", fmt.Errorf("no token yet")
	}
	out, err := igDo("GET", "/me", url.Values{"fields": {"user_id,username"}})
	if err != nil {
		return "", "", err
	}
	id := trim(anyStr(out, "user_id", ""))
	if id == "" {
		id = trim(anyStr(out, "id", ""))
	}
	if id == "" {
		return "", "", fmt.Errorf("Instagram didn't say whose account it is")
	}
	return id, trim(gs(out, "username", "")), nil
}

var igRefreshMu sync.Mutex

// igRefreshIfDue renews the long-lived token once it's a week old (Instagram renews a
// token at least a day old and not yet expired, for another 60 days). Never raises.
func igRefreshIfDue() {
	igRefreshMu.Lock()
	defer igRefreshMu.Unlock()
	c := socialConfig()
	if c["instagram_token"] == "" {
		return
	}
	at, err := time.Parse(time.RFC3339, c["instagram_token_at"])
	if err == nil && time.Since(at) < 7*24*time.Hour {
		return
	}
	req, _ := http.NewRequest("GET", igAPI+"/refresh_access_token?"+url.Values{
		"grant_type": {"ig_refresh_token"}, "access_token": {c["instagram_token"]}}.Encode(), nil)
	res, err := igClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	var out M
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out)
	if tok := trim(gs(out, "access_token", "")); res.StatusCode == 200 && configValueOK(tok) {
		persistConfigValue("Social", "instagram_token", tok)
		persistConfigValue("Social", "instagram_token_at", time.Now().UTC().Format(time.RFC3339))
		say("  ✓  Instagram: the app's token renewed for another 60 days")
	}
}

// startInstagramRefresh renews the token now and then once a day while the server runs.
// Not safeGo: that's for jobs that finish, and this never does.
func startInstagramRefresh() {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logServerError("instagram token", fmt.Errorf("%v", r))
			}
		}()
		for {
			igRefreshIfDue()
			time.Sleep(24 * time.Hour)
		}
	}()
}

// ── The pictures, briefly public ─────────────────────────────────

func cloudflaredFound() bool { return cloudflared.Find() != "" }

// ensureCloudflared is cloudflared.Ensure; the sandbox stubs it (no test downloads).
var ensureCloudflared = cloudflared.Ensure

// prefetchCloudflared fetches Cloudflare's tunnel program in the background if it isn't
// here, so a missing one is put right days before a post needs it, not at the first wicket.
func prefetchCloudflared(why string) {
	if cloudflaredFound() {
		return
	}
	go func() {
		defer func() { recover() }()
		say("  Cloudflare's tunnel program isn't on this laptop (%s): fetching it...", why)
		if _, err := ensureCloudflared(func(l string) { say("    %s", l) }); err != nil {
			say("  ⚠  Cloudflare's tunnel program didn't download: %v. It's tried again at the next start.", err)
		}
	}()
}

// startPostTunnel puts local (http://127.0.0.1:port) on the internet through a Cloudflare
// quick tunnel and returns its https address once it answers. Swappable for tests.
var startPostTunnel = func(local, probe string) (string, func(), error) {
	exe, err := ensureCloudflared(nil) // here already, or fetched now (a minute at most)
	if err != nil {
		return "", nil, fmt.Errorf("Instagram fetches the pictures from the internet, so the app needs Cloudflare's free "+
			"cloudflared program, and it couldn't be fetched (%v). It's tried again at the next start; or install it from "+
			"https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/", err)
	}
	cmd := exec.Command(exe, "tunnel", "--no-autoupdate", "--url", local)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err == nil {
		cmd.Stderr = cmd.Stdout
		err = cmd.Start()
	}
	if err != nil {
		return "", nil, fmt.Errorf("the tunnel for Instagram wouldn't start: %v", err)
	}
	stop := func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
	}
	found := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		var seen strings.Builder
		for {
			n, err := out.Read(buf)
			if n > 0 && seen.Len() < 1<<20 {
				seen.Write(buf[:n])
				if m := cfURLPattern.FindString(seen.String()); m != "" {
					select {
					case found <- m:
					default:
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go cmd.Wait()
	var public string
	select {
	case public = <-found:
	case <-time.After(45 * time.Second):
		stop()
		return "", nil, fmt.Errorf("the tunnel for Instagram didn't open in 45 seconds: is the internet up?")
	}
	// A new quick tunnel's name takes a few seconds to reach the internet's DNS.
	for i := 0; i < 20; i++ {
		if res, err := (&http.Client{Timeout: 5 * time.Second}).Get(public + probe); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return public, stop, nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	stop()
	return "", nil, fmt.Errorf("the tunnel for Instagram opened but couldn't be reached: try again in a minute")
}

// servePictures serves pics at /<key>/<n>.jpg (and /<key>/ping) on a loopback port, and
// nothing else, until stopped.
func servePictures(pics [][]byte) (base, key string, stop func(), err error) {
	b := make([]byte, 16)
	rand.Read(b)
	key = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/"+key+"/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/"+key+"/")
		if name == "ping" {
			w.Write([]byte("ok"))
			return
		}
		var n int
		if _, err := fmt.Sscanf(name, "%d.jpg", &n); err != nil || fmt.Sprintf("%d.jpg", n) != name || n < 1 || n > len(pics) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(pics[n-1])
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	return "http://" + ln.Addr().String(), key, func() { srv.Close() }, nil
}

// igPost posts pictures (JPEGs) with a caption to the club's Instagram, as one picture or
// a carousel, and returns its address.
func igPost(caption string, pics [][]byte) (string, error) {
	igRefreshIfDue()
	c := socialConfig()
	ig := c["instagram_user_id"]
	if c["instagram_token"] == "" || ig == "" {
		return "", fmt.Errorf("connect the club's Instagram account first")
	}
	local, key, stopServer, err := servePictures(pics)
	if err != nil {
		return "", err
	}
	defer stopServer()
	public, stopTunnel, err := startPostTunnel(local, "/"+key+"/ping")
	if err != nil {
		return "", err
	}
	defer stopTunnel()

	// One container per picture; Instagram fetches it there and then. A miss right after
	// the tunnel opens is tried again.
	container := func(params url.Values) (string, error) {
		var lastErr error
		for try := 0; try < 3; try++ {
			out, err := igDo("POST", "/"+ig+"/media", params)
			if err == nil {
				if id := trim(anyStr(out, "id", "")); id != "" {
					return id, nil
				}
				err = fmt.Errorf("Instagram didn't take the picture")
			}
			lastErr = err
			time.Sleep(igWait)
		}
		return "", lastErr
	}
	pic := func(n int) string { return fmt.Sprintf("%s/%s/%d.jpg", public, key, n) }
	var creation string
	if len(pics) == 1 {
		if creation, err = container(url.Values{"image_url": {pic(1)}, "caption": {caption}}); err != nil {
			return "", err
		}
	} else {
		var children []string
		for i := range pics {
			id, err := container(url.Values{"image_url": {pic(i + 1)}, "is_carousel_item": {"true"}})
			if err != nil {
				return "", fmt.Errorf("picture %d: %v", i+1, err)
			}
			children = append(children, id)
		}
		if creation, err = container(url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(children, ",")},
			"caption": {caption}}); err != nil {
			return "", err
		}
	}
	// Wait until Instagram has the post ready (pictures usually at once), then publish.
	for i := 0; i < 20; i++ {
		out, err := igDo("GET", "/"+creation, url.Values{"fields": {"status_code"}})
		if err != nil {
			return "", err
		}
		st := gs(out, "status_code", "")
		if st == "FINISHED" || st == "" {
			break
		}
		if st == "ERROR" || st == "EXPIRED" {
			return "", fmt.Errorf("Instagram couldn't use the pictures (%s)", strings.ToLower(st))
		}
		time.Sleep(igWait)
	}
	out, err := igDo("POST", "/"+ig+"/media_publish", url.Values{"creation_id": {creation}})
	if err != nil {
		return "", err
	}
	id := trim(anyStr(out, "id", ""))
	if id == "" {
		return "", fmt.Errorf("Instagram didn't say the post went up: check the account before trying again")
	}
	if p, err := igDo("GET", "/"+id, url.Values{"fields": {"permalink"}}); err == nil {
		if link := trim(gs(p, "permalink", "")); link != "" {
			return link, nil
		}
	}
	if name := c["instagram_username"]; name != "" {
		return "https://www.instagram.com/" + name + "/", nil
	}
	return "https://www.instagram.com/", nil
}
