// Package fetchtool downloads another project's official release from GitHub, checked
// against the SHA-256 the project published for it: cloudflared (Instagram posts and
// remote access need it) and OBS Studio's installer where Windows has no winget. Nothing
// is used that doesn't match its published checksum, and nothing is used that has none.
package fetchtool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Asset is one file of a release.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"` // "sha256:<hex>", where GitHub has one
}

// Release is a project's latest release.
type Release struct {
	Tag    string  `json:"tag_name"`
	Body   string  `json:"body"`
	Assets []Asset `json:"assets"`
}

// Swappable for tests: never point a test at the real GitHub.
var (
	APIBase = "https://api.github.com"
	Client  = &http.Client{Timeout: 30 * time.Minute}
)

// MaxBytes: no tool we fetch is anywhere near this.
const MaxBytes = 600 << 20

// Latest is repo's ("owner/name") latest release.
func Latest(repo string) (*Release, error) {
	req, _ := http.NewRequest("GET", APIBase+"/repos/"+repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "CricketStream")
	c := *Client
	c.Timeout = 20 * time.Second
	res, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub couldn't be reached: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub answered %d for %s's latest release", res.StatusCode, repo)
	}
	var r Release
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("GitHub's answer about %s couldn't be read: %v", repo, err)
	}
	return &r, nil
}

// Find is the asset whose name matches pattern, or nil.
func (r *Release) Find(pattern *regexp.Regexp) *Asset {
	for i := range r.Assets {
		if pattern.MatchString(r.Assets[i].Name) {
			return &r.Assets[i]
		}
	}
	return nil
}

var hex64 = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)

// SHA256 is the checksum published for a: GitHub's own digest, else the one on the same
// line as its name in the release notes (both projects list them there). "" if none.
func (r *Release) SHA256(a *Asset) string {
	if d, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && len(d) == 64 {
		return strings.ToLower(d)
	}
	for _, line := range strings.Split(r.Body, "\n") {
		if !strings.Contains(line, a.Name) {
			continue
		}
		// The name must stand alone, not as part of a longer one (".exe" vs ".exe.sig").
		rest := strings.SplitN(line, a.Name, 2)[1]
		if rest != "" && (rest[0] == '.' || rest[0] == '-' || rest[0] == '_') {
			continue
		}
		if m := hex64.FindString(line); m != "" {
			return strings.ToLower(m)
		}
	}
	return ""
}

// ErrNoChecksum: the project published no checksum for the file, so it isn't used.
var ErrNoChecksum = errors.New("no published checksum for it")

// Download fetches a into dest, checked against want (hex SHA-256). The file appears at
// dest only once it matches; a half download or a mismatch leaves nothing behind.
func Download(a *Asset, want, dest string, say func(string)) error {
	if want == "" {
		return ErrNoChecksum
	}
	if a.Size > MaxBytes {
		return fmt.Errorf("%s is too big (%d MB)", a.Name, a.Size>>20)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	req, _ := http.NewRequest("GET", a.URL, nil)
	req.Header.Set("User-Agent", "CricketStream")
	res, err := Client.Do(req)
	if err != nil {
		return fmt.Errorf("the download didn't start: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("the download answered %d", res.StatusCode)
	}
	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	var got int64
	buf := make([]byte, 256<<10)
	next := int64(20 << 20)
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			got += int64(n)
			if got > MaxBytes {
				f.Close()
				os.Remove(part)
				return fmt.Errorf("%s is bigger than it should be", a.Name)
			}
			h.Write(buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(part)
				return err
			}
			if say != nil && got >= next && a.Size > 0 {
				say(fmt.Sprintf("%d of %d MB", got>>20, a.Size>>20))
				next += 20 << 20
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(part)
			return fmt.Errorf("the download stopped: %v", rerr)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return err
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != strings.ToLower(want) {
		os.Remove(part)
		return fmt.Errorf("%s didn't match its published checksum, so it wasn't used", a.Name)
	}
	os.Remove(dest)
	return os.Rename(part, dest)
}
