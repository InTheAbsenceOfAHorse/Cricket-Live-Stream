// Package clubsync shares the club's set-up between its laptops through a private GitHub
// repository of the club's own. A club with a laptop at every match keeps one of them as
// the master: its settings, pictures and templates are the club's. "Publish" there makes
// the club file without secrets or anything about the laptop or today's match
// (clubpack.ExportShared) and puts it on the repo as a release. Every other laptop looks
// when the app opens (and when match day is started), and installs a newer one
// (clubpack.ImportShared): before match day, never during it, the previous set-up kept
// for a roll back.
//
// config.ini [Sync]: repo ("owner/name"), token (a fine-grained GitHub token for that one
// repository: Contents read on the other laptops, read and write on the master), master
// (yes on the master), installed (the release this laptop has). All per laptop: never in
// a club file. The token is never in the state, never in the browser, never in a log.
package clubsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"cricketstream/internal/assets"
	"cricketstream/internal/clubpack"
	"cricketstream/internal/ini"
)

// Test seams: GitHub's API and upload hosts.
var (
	API     = "https://api.github.com/"
	Uploads = "https://uploads.github.com/"
	client  = &http.Client{Timeout: 30 * time.Second} // asking GitHub
	// A club file (photos and all), up or down. GitHub hands a download on to its file
	// store with a signed link: the token goes nowhere but where it was sent.
	dl = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}}
)

// AssetName is the club file's name on each release; TagPrefix starts each release's tag.
const (
	AssetName    = "club-setup.zip"
	TagPrefix    = "club-"
	keepReleases = 10 // on GitHub
	keepLocal    = 3  // installed club files kept here, for a roll back
)

// Settings is this laptop's [Sync] section.
type Settings struct {
	Repo, Token, Installed string
	Master                 bool
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

func configFile() string { return assets.Join("config.ini") }

// Load reads this laptop's [Sync] settings.
func Load() Settings {
	f, err := ini.Load(configFile())
	if err != nil {
		return Settings{}
	}
	m := strings.ToLower(strings.TrimSpace(f.Get("Sync", "master", "")))
	return Settings{Repo: strings.TrimSpace(f.Get("Sync", "repo", "")), Token: strings.TrimSpace(f.Get("Sync", "token", "")),
		Installed: strings.TrimSpace(f.Get("Sync", "installed", "")), Master: m == "yes" || m == "true" || m == "1"}
}

// On: this laptop shares the club's set-up.
func (s Settings) On() bool { return s.Repo != "" && s.Token != "" }

// RepoOK: "owner/name", as GitHub spells a repository.
func RepoOK(repo string) bool { return repoName.MatchString(repo) }

var configMu sync.Mutex

// setConfig changes one [Sync] value in config.ini, keeping the rest of the file as it is.
func setConfig(key, value string) error {
	configMu.Lock()
	defer configMu.Unlock()
	f, err := ini.Load(configFile())
	if err != nil {
		return err
	}
	f.Set("Sync", key, value)
	p := configFile()
	if err := os.WriteFile(p+".tmp", f.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// Save writes this laptop's [Sync] settings (a blank token keeps the one it has).
func Save(repo, token string, master bool) error {
	repo = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(repo), "https://github.com/"), ".git"))
	if repo != "" && !RepoOK(repo) {
		return fmt.Errorf("the repository is its owner and name, like %q", "OurClubCC/cricketstream-setup")
	}
	if err := setConfig("repo", repo); err != nil {
		return err
	}
	if t := strings.TrimSpace(token); t != "" {
		if err := setConfig("token", t); err != nil {
			return err
		}
	}
	m := "no"
	if master {
		m = "yes"
	}
	return setConfig("master", m)
}

// ── GitHub ──

type ghError struct {
	status int
	msg    string
}

func (e *ghError) Error() string { return e.msg }

// call is one request to GitHub's API (or upload host) with the token. Never says the token.
func call(s Settings, method, u string, body io.Reader, ctype string, out any) error {
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	c := client
	if strings.HasPrefix(u, Uploads) {
		c = dl
	}
	resp, err := c.Do(req)
	if err != nil {
		return errors.New("couldn't reach GitHub (" + strings.ReplaceAll(err.Error(), s.Token, "…") + ")")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(b, &e)
		return &ghError{resp.StatusCode, explain(resp.StatusCode, e.Message, s)}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// explain turns GitHub's answer into what to do about it.
func explain(status int, msg string, s Settings) string {
	switch status {
	case 401:
		return "GitHub didn't accept the token: it may have expired. Make a new one and put it in Settings"
	case 403:
		if s.Master {
			return "the token can't change " + s.Repo + ": the master laptop's token needs Contents: Read and write on that repository"
		}
		return "the token can't read " + s.Repo + ": it needs Contents: Read on that repository"
	case 404:
		return "GitHub has no repository " + s.Repo + " that this token can see (check the name, and that the token is for that repository)"
	case 422:
		if strings.Contains(strings.ToLower(msg), "empty") {
			return "the repository " + s.Repo + " is empty: add a README on GitHub first (one click when making it), then publish"
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("GitHub answered %d", status)
	}
	return "GitHub: " + msg
}

type release struct {
	ID      int64  `json:"id"`
	Tag     string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	Created string `json:"created_at"`
	Assets  []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func (r release) asset() (int64, bool) {
	for _, a := range r.Assets {
		if a.Name == AssetName {
			return a.ID, true
		}
	}
	return 0, false
}

func repoURL(s Settings, rest string) string {
	return API + "repos/" + s.Repo + "/" + rest
}

// releases is the club set-up's releases on the repo, newest first.
func releases(s Settings) ([]release, error) {
	var all []release
	if err := call(s, "GET", repoURL(s, "releases?per_page=100"), nil, "", &all); err != nil {
		return nil, err
	}
	var out []release
	for _, r := range all {
		if _, ok := r.asset(); ok && strings.HasPrefix(r.Tag, TagPrefix) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tag > out[j].Tag })
	return out, nil
}

// ── Publishing (the master laptop) ──

// Published says what went up.
type Published struct {
	Tag     string           `json:"tag"`
	Summary clubpack.Summary `json:"summary"`
	Bytes   int              `json:"bytes"`
}

var busy sync.Mutex

// Publish puts this laptop's club set-up on the repo as a new release, for the others.
func Publish(version, note string) (Published, error) {
	busy.Lock()
	defer busy.Unlock()
	s := Load()
	if !s.On() {
		return Published{}, errors.New("set the club's GitHub repository and this laptop's token first (Settings, Sharing the club's set-up)")
	}
	if !s.Master {
		return Published{}, errors.New("only the master laptop publishes the club's set-up (Settings, Sharing the club's set-up)")
	}
	var buf bytes.Buffer
	sum, err := clubpack.ExportShared(&buf, version)
	if err != nil {
		return Published{}, fmt.Errorf("couldn't make the club file: %w", err)
	}
	tag := TagPrefix + time.Now().UTC().Format("20060102-150405")
	body := describe(sum)
	if strings.TrimSpace(note) != "" {
		body = strings.TrimSpace(note) + "\n\n" + body
	}
	var rel release
	err = call(s, "POST", repoURL(s, "releases"), jsonBody(map[string]any{"tag_name": tag,
		"name": "Club set-up " + time.Now().Format("Mon 2 Jan 2006 15:04"), "body": body}), "application/json", &rel)
	if err != nil {
		return Published{}, err
	}
	up := Uploads + "repos/" + s.Repo + "/releases/" + fmt.Sprint(rel.ID) + "/assets?name=" + url.QueryEscape(AssetName)
	if err := call(s, "POST", up, bytes.NewReader(buf.Bytes()), "application/zip", nil); err != nil {
		call(s, "DELETE", repoURL(s, "releases/"+fmt.Sprint(rel.ID)), nil, "", nil) // no half-made release
		return Published{}, err
	}
	prune(s)
	setConfig("installed", tag) // the master has it already
	return Published{Tag: tag, Summary: sum, Bytes: buf.Len()}, nil
}

// prune keeps the newest keepReleases club set-ups on GitHub (each with its tag).
func prune(s Settings) {
	rs, err := releases(s)
	if err != nil {
		return
	}
	for i, r := range rs {
		if i < keepReleases {
			continue
		}
		if call(s, "DELETE", repoURL(s, "releases/"+fmt.Sprint(r.ID)), nil, "", nil) == nil {
			call(s, "DELETE", repoURL(s, "git/refs/tags/"+url.PathEscape(r.Tag)), nil, "", nil)
		}
	}
}

func describe(sum clubpack.Summary) string {
	var kinds []string
	for k := range sum.Pictures {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	var parts []string
	for _, k := range kinds {
		parts = append(parts, fmt.Sprintf("%d %s", sum.Pictures[k], strings.ReplaceAll(k, "_", " ")))
	}
	out := "The club's settings"
	if len(parts) > 0 {
		out += ", and " + strings.Join(parts, ", ")
	}
	return out + ". Made by CricketStream for the club's other laptops."
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

// ── Installing (every other laptop) ──

// Result says what a check did.
type Result struct {
	Tag       string           `json:"tag,omitempty"`
	Installed bool             `json:"installed"`
	UpToDate  bool             `json:"up_to_date"`
	Summary   clubpack.Summary `json:"summary"`
	Message   string           `json:"message"`
}

func localDir() string { return assets.Join("club-setup") }

// Check installs the newest club set-up on the repo if this laptop hasn't got it. The
// master never installs (its set-up is the club's). Callers make sure match day isn't on.
func Check() (Result, error) {
	busy.Lock()
	defer busy.Unlock()
	s := Load()
	if !s.On() {
		return Result{Message: "Sharing the club's set-up is off on this laptop."}, nil
	}
	if s.Master {
		return Result{UpToDate: true, Message: "This is the master laptop: its set-up is the club's."}, nil
	}
	rs, err := releases(s)
	if err != nil {
		return Result{}, err
	}
	if len(rs) == 0 {
		return Result{UpToDate: true, Message: "Nothing published yet: publish from the master laptop."}, nil
	}
	newest := rs[0]
	if newest.Tag == s.Installed {
		return Result{Tag: newest.Tag, UpToDate: true, Message: "The club's set-up is up to date (" + when(newest.Tag) + ")."}, nil
	}
	data, err := download(s, newest)
	if err != nil {
		return Result{}, err
	}
	return install(s, newest.Tag, data)
}

func download(s Settings, r release) ([]byte, error) {
	id, _ := r.asset()
	req, err := http.NewRequest("GET", repoURL(s, "releases/assets/"+fmt.Sprint(id)), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Accept", "application/octet-stream")
	// GitHub answers with a redirect to its file store, which isn't sent the token (dl).
	resp, err := dl.Do(req)
	if err != nil {
		return nil, errors.New("couldn't download the club's set-up from GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, &ghError{resp.StatusCode, explain(resp.StatusCode, "", s)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, clubpack.MaxFileBytes+1))
	if err != nil {
		return nil, errors.New("the download of the club's set-up was cut off")
	}
	if len(b) > clubpack.MaxFileBytes {
		return nil, errors.New("the club's set-up is too big to install")
	}
	return b, nil
}

// install puts a club file on this laptop, keeping it (and the last few) for a roll back.
func install(s Settings, tag string, data []byte) (Result, error) {
	sum, err := clubpack.ImportShared(data)
	if err != nil {
		return Result{}, fmt.Errorf("couldn't install the club's set-up: %w", err)
	}
	if os.MkdirAll(localDir(), 0o755) == nil {
		os.WriteFile(filepath.Join(localDir(), tag+".zip"), data, 0o600)
		trimLocal()
	}
	setConfig("installed", tag)
	msg := "Installed the club's set-up from " + when(tag)
	if n := len(sum.Pictures); n > 0 {
		msg += " (" + strings.TrimSuffix(strings.TrimPrefix(describe(sum), "The club's settings, and "), ". Made by CricketStream for the club's other laptops.") + ")"
	}
	if sum.Removed > 0 {
		msg += fmt.Sprintf("; %d the master no longer has moved to %s", sum.Removed, sum.Backup)
	}
	return Result{Tag: tag, Installed: true, Summary: sum, Message: msg + "."}, nil
}

// localZips is the club files installed here, newest first.
func localZips() []string {
	entries, _ := os.ReadDir(localDir())
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), TagPrefix) && strings.HasSuffix(e.Name(), ".zip") {
			out = append(out, strings.TrimSuffix(e.Name(), ".zip"))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func trimLocal() {
	for i, t := range localZips() {
		if i >= keepLocal {
			os.Remove(filepath.Join(localDir(), t+".zip"))
		}
	}
}

// RollBack puts back the club set-up installed before this one (from this laptop's copy),
// and holds it until the master publishes something newer.
func RollBack() (Result, error) {
	busy.Lock()
	defer busy.Unlock()
	s := Load()
	tags := localZips()
	i := 0
	for i < len(tags) && tags[i] >= s.Installed && s.Installed != "" {
		i++
	}
	if i >= len(tags) {
		return Result{}, errors.New("there's no earlier club set-up on this laptop to go back to")
	}
	data, err := os.ReadFile(filepath.Join(localDir(), tags[i]+".zip"))
	if err != nil {
		return Result{}, err
	}
	r, err := install(s, tags[i], data)
	if err == nil {
		// Held back: the newer one on GitHub isn't wanted. The next publish moves it on.
		setConfig("installed", newestOnline(s, tags[i]))
		r.Message = "Went back to the club's set-up from " + when(tags[i]) + ". The next one the master publishes installs as usual."
	}
	return r, err
}

// newestOnline is the newest tag on GitHub (so a held-back laptop counts it as seen), or
// fallback when GitHub can't say.
func newestOnline(s Settings, fallback string) string {
	if rs, err := releases(s); err == nil && len(rs) > 0 {
		return rs[0].Tag
	}
	return fallback
}

// when is a tag's time in words: "Sat 8 May 13:05".
func when(tag string) string {
	t, err := time.ParseInLocation("20060102-150405", strings.TrimPrefix(tag, TagPrefix), time.UTC)
	if err != nil {
		return tag
	}
	return t.Local().Format("Mon 2 Jan 15:04")
}

// Status is what the panel and window show.
func Status() map[string]any {
	s := Load()
	out := map[string]any{"on": s.On(), "repo": s.Repo, "master": s.Master, "has_token": s.Token != "",
		"installed": s.Installed, "installed_when": "", "local": localZips()}
	if s.Installed != "" {
		out["installed_when"] = when(s.Installed)
	}
	return out
}
