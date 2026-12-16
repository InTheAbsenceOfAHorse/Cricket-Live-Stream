package server

// Posting the match graphics and the report to the club's Instagram and X, straight from
// the After the match tab. Nothing goes out without a person pressing Post on a preview of
// exactly what will go: a wrong result or name on a club's public account is hard to undo.
//
// The keys are the club's own, in config.ini [Social] (secrets: never in the state, never
// sent to a browser): an X developer app's four OAuth 1.0a keys for the club's account
// (socialx.go), and an Instagram professional account's long-lived token from a Meta app's
// dashboard, renewed by the app before its 60 days run out (socialig.go). Each post is noted
// in social_posts.json, so posting a match twice needs saying so.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cricketstream/internal/ini"
)

// socialKeys are config.ini [Social]'s secrets, by the panel's field names.
var socialKeys = []string{"x_api_key", "x_api_secret", "x_access_token", "x_access_secret", "instagram_token"}

// socialConfig is config.ini [Social]: the keys, the Instagram account found with them and
// when its token was last renewed.
func socialConfig() map[string]string {
	out := map[string]string{}
	f, err := ini.Load(ConfigFile)
	if err != nil {
		return out
	}
	for _, k := range append(socialKeys, "instagram_user_id", "instagram_username", "instagram_token_at", "x_username") {
		out[k] = strings.TrimSpace(f.Get("Social", k, ""))
	}
	return out
}

func xConfigured(c map[string]string) bool {
	return c["x_api_key"] != "" && c["x_api_secret"] != "" && c["x_access_token"] != "" && c["x_access_secret"] != ""
}

// configValueOK: a value config.ini can hold as it is (persistConfigValue): no line break,
// no '%', nothing that isn't printable.
func configValueOK(v string) bool {
	if v == "" || len(v) > 600 || strings.ContainsAny(v, "%\r\n") {
		return false
	}
	for _, r := range v {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

// xWeight is how X counts a post's length: most characters 1, anything past Latin and its
// neighbours (emoji, CJK) 2. The limit is 280.
func xWeight(s string) int {
	n := 0
	for _, r := range s {
		if r <= 0x10FF || (r >= 0x2000 && r <= 0x200D) || (r >= 0x2010 && r <= 0x201F) || (r >= 0x2032 && r <= 0x2037) {
			n++
		} else {
			n += 2
		}
	}
	return n
}

const (
	xMaxWeight     = 280
	xMaxImages     = 4
	igMaxCaption   = 2200
	igMaxHashtags  = 30
	igMaxImages    = 10
	socialMaxBytes = 5 << 20 // X's limit for an image; Instagram's is larger
)

// socialGraphicsDir is where the match graphics are made (matchgraphics.go).
func socialGraphicsDir() string { return graphicsOutRoot() }

// SocialGraphics lists the match graphics made so far, newest first: {folder, files}.
func SocialGraphics() []M {
	entries, err := os.ReadDir(socialGraphicsDir())
	if err != nil {
		return []M{}
	}
	type folder struct {
		name  string
		mod   time.Time
		files []string
	}
	var list []folder
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		inner, err := os.ReadDir(filepath.Join(socialGraphicsDir(), e.Name()))
		if err != nil {
			continue
		}
		var files []string
		for _, f := range inner {
			if ext := strings.ToLower(filepath.Ext(f.Name())); !f.IsDir() && (ext == ".png" || ext == ".jpg" || ext == ".jpeg") {
				files = append(files, f.Name())
			}
		}
		if len(files) == 0 {
			continue
		}
		sort.Strings(files)
		info, _ := e.Info()
		var mod time.Time
		if info != nil {
			mod = info.ModTime()
		}
		list = append(list, folder{e.Name(), mod, files})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	out := []M{}
	for _, f := range list {
		out = append(out, M{"folder": f.name, "files": f.files})
	}
	return out
}

// socialImages reads the chosen graphics as JPEGs (Instagram takes nothing else; X takes
// them too, and smaller), each under 5 MB. Only files in the graphics folder, by name.
func socialImages(folder string, files []string) ([][]byte, error) {
	if folder == "" || strings.ContainsAny(folder, `/\`) || folder == "." || folder == ".." {
		return nil, fmt.Errorf("choose the match's graphics")
	}
	var out [][]byte
	for _, name := range files {
		if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
			return nil, fmt.Errorf("%q isn't one of the match's graphics", name)
		}
		data, err := os.ReadFile(filepath.Join(socialGraphicsDir(), folder, name))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		j, err := asJPEG(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		out = append(out, j)
	}
	return out, nil
}

// asJPEG is the picture as a JPEG, on white where it was see-through, as small as it needs
// to be to stay under 5 MB.
func asJPEG(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Over)
	for _, q := range []int{92, 85, 75, 60} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= socialMaxBytes {
			return buf.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("too big to post, even as a small JPEG")
}

// ── What's been posted ────────────────────────────────────────────

func socialPostsFile() string { return filepath.Join(appDir, "social_posts.json") }

var socialPostsMu, socialPostMu sync.Mutex

type socialPost struct {
	Platform string   `json:"platform"`
	Folder   string   `json:"folder"`
	Files    []string `json:"files,omitempty"`
	URL      string   `json:"url"`
	At       string   `json:"at"`
}

func socialPosts() []socialPost {
	var out []socialPost
	if b, err := os.ReadFile(socialPostsFile()); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

// socialPostedBefore is an earlier post of any of these graphics to platform, if any:
// another wicket from the same match is a new post, the same graphic again isn't.
func socialPostedBefore(platform, folder string, files []string) *socialPost {
	socialPostsMu.Lock()
	defer socialPostsMu.Unlock()
	want := map[string]bool{}
	for _, f := range files {
		want[f] = true
	}
	for _, p := range socialPosts() {
		if p.Platform != platform || p.Folder != folder {
			continue
		}
		hit := len(files) == 0 && len(p.Files) == 0
		for _, f := range p.Files {
			hit = hit || want[f]
		}
		if hit {
			p := p
			return &p
		}
	}
	return nil
}

func noteSocialPost(p socialPost) {
	socialPostsMu.Lock()
	defer socialPostsMu.Unlock()
	list := append(socialPosts(), p)
	if len(list) > 500 {
		list = list[len(list)-500:]
	}
	if b, err := json.MarshalIndent(list, "", " "); err == nil {
		writeFileAtomic(socialPostsFile(), b)
	}
}

// ── The panel's requests ──────────────────────────────────────────

// SocialStatus is what the panel shows of the accounts: never a key.
func SocialStatus() M {
	c := socialConfig()
	ig := M{"connected": c["instagram_token"] != "" && c["instagram_user_id"] != "", "username": c["instagram_username"]}
	if t, err := time.Parse(time.RFC3339, c["instagram_token_at"]); err == nil {
		ig["expires"] = t.Add(60 * 24 * time.Hour).Format("2006-01-02")
	}
	return M{
		"x":         M{"connected": xConfigured(c), "username": c["x_username"]},
		"instagram": ig,
		"tunnel":    cloudflaredFound(),
	}
}

// SaveSocialSettings stores the keys the panel sent (blank fields keep what's there;
// clear "x" or "instagram" removes them) and checks each account with them.
func SaveSocialSettings(d M) (M, error) {
	if clear := str(d, "clear", ""); clear == "x" || clear == "instagram" {
		keys := []string{"x_api_key", "x_api_secret", "x_access_token", "x_access_secret", "x_username"}
		if clear == "instagram" {
			keys = []string{"instagram_token", "instagram_user_id", "instagram_username", "instagram_token_at"}
		}
		for _, k := range keys {
			if err := persistConfigValue("Social", k, ""); err != nil {
				return nil, err
			}
		}
		return SocialStatus(), nil
	}
	changedX, changedIG := false, false
	for _, k := range socialKeys {
		v := strings.TrimSpace(str(d, k, ""))
		if v == "" {
			continue
		}
		if !configValueOK(v) {
			return nil, fmt.Errorf("that %s doesn't look right: paste it exactly as given", strings.ReplaceAll(k, "_", " "))
		}
		if err := persistConfigValue("Social", k, v); err != nil {
			return nil, err
		}
		if strings.HasPrefix(k, "x_") {
			changedX = true
		} else {
			changedIG = true
		}
	}
	var problems []string
	if changedX {
		if name, err := xCheck(); err != nil {
			problems = append(problems, "X: "+err.Error())
		} else {
			persistConfigValue("Social", "x_username", name)
		}
	}
	if changedIG {
		persistConfigValue("Social", "instagram_token_at", time.Now().UTC().Format(time.RFC3339))
		if id, name, err := igCheck(); err != nil {
			problems = append(problems, "Instagram: "+err.Error())
		} else {
			persistConfigValue("Social", "instagram_user_id", id)
			persistConfigValue("Social", "instagram_username", name)
			prefetchCloudflared("Instagram posts need it")
		}
	}
	out := SocialStatus()
	if len(problems) > 0 {
		return out, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return out, nil
}

// PostSocial posts the chosen graphics with text to one platform, once a person has
// approved it in the panel. again must be true to post a match a second time.
func PostSocial(d M) (M, error) {
	platform, text, folder := str(d, "platform", ""), strings.TrimSpace(str(d, "text", "")), str(d, "folder", "")
	var files []string
	for _, x := range gl(d, "files") {
		if s, ok := x.(string); ok {
			files = append(files, s)
		}
	}
	return postSocialChecked(platform, text, folder, files, d["again"] == true)
}

// postSocial posts made graphics with text, unless those same pictures have been posted
// to that platform already (a live graphic is made once and posted once).
func postSocial(platform, text, folder string, files []string) (M, error) {
	socialPostMu.Lock()
	defer socialPostMu.Unlock()
	out, err := postSocialChecked(platform, text, folder, files, false)
	if err == nil && out["ok"] != true {
		return out, fmt.Errorf("already posted (%s)", gs(out, "posted_before", ""))
	}
	return out, err
}

func postSocialChecked(platform, text, folder string, files []string, again bool) (M, error) {
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) {
		return nil, fmt.Errorf("the text isn't valid")
	}
	switch platform {
	case "x":
		if w := xWeight(text); w > xMaxWeight {
			return nil, fmt.Errorf("the X post is %d characters long; X takes %d", w, xMaxWeight)
		}
		if len(files) > xMaxImages {
			return nil, fmt.Errorf("X takes up to %d pictures a post", xMaxImages)
		}
		if text == "" && len(files) == 0 {
			return nil, fmt.Errorf("nothing to post")
		}
	case "instagram":
		if n := utf8.RuneCountInString(text); n > igMaxCaption {
			return nil, fmt.Errorf("the caption is %d characters long; Instagram takes %d", n, igMaxCaption)
		}
		if strings.Count(text, "#") > igMaxHashtags {
			return nil, fmt.Errorf("Instagram takes up to %d hashtags", igMaxHashtags)
		}
		if len(files) == 0 || len(files) > igMaxImages {
			return nil, fmt.Errorf("Instagram needs 1 to %d pictures", igMaxImages)
		}
	default:
		return nil, fmt.Errorf("post to x or instagram")
	}
	if prev := socialPostedBefore(platform, folder, files); prev != nil && !again {
		return M{"ok": false, "posted_before": prev.URL, "at": prev.At}, nil
	}
	var images [][]byte
	if len(files) > 0 {
		var err error
		if images, err = socialImages(folder, files); err != nil {
			return nil, err
		}
	}
	var url string
	var err error
	if platform == "x" {
		url, err = xPost(text, images)
	} else {
		url, err = igPost(text, images)
	}
	if err != nil {
		return nil, err
	}
	noteSocialPost(socialPost{platform, folder, files, url, time.Now().Format("2006-01-02 15:04")})
	return M{"ok": true, "url": url}, nil
}
