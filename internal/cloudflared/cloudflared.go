// Package cloudflared finds Cloudflare's tunnel program, and fetches it when it isn't
// there: Instagram collects a post's pictures from a web address (the server's post
// tunnel), and remote access can use a quick tunnel. Someone had to install it by hand,
// and the first a club heard of it missing was a wicket graphic that didn't post.
//
// It's fetched from Cloudflare's own GitHub releases, checked against the SHA-256 they
// publish (fetchtool), into tools/ in the CricketStream folder: nothing is installed, and
// "Move to another laptop" needn't carry it (it fetches again there).
package cloudflared

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"

	"cricketstream/internal/assets"
	"cricketstream/internal/fetchtool"
)

const repo = "cloudflare/cloudflared"

func exeName() string {
	if runtime.GOOS == "windows" {
		return "cloudflared.exe"
	}
	return "cloudflared"
}

// Own is where a fetched copy lives.
func Own() string { return assets.Join("tools", exeName()) }

// places it's often installed: Cloudflare's Windows installer, Homebrew.
var places = func() []string {
	switch runtime.GOOS {
	case "windows":
		var out []string
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if d := os.Getenv(env); d != "" {
				out = append(out, filepath.Join(d, "cloudflared", "cloudflared.exe"))
			}
		}
		return out
	case "darwin":
		return []string{"/opt/homebrew/bin/cloudflared", "/usr/local/bin/cloudflared"}
	}
	return []string{"/usr/local/bin/cloudflared", "/usr/bin/cloudflared"}
}

// Find is the program's path, or "": our own copy, then the PATH, then where installers
// put it, and beside the app (someone who downloaded the .exe and dropped it there).
func Find() string {
	cands := []string{Own(), assets.Join(exeName())}
	if p, err := exec.LookPath("cloudflared"); err == nil {
		cands = append(cands, p)
	}
	cands = append(cands, places()...)
	for _, p := range cands {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	return ""
}

var (
	mu      sync.Mutex
	running bool
	lastErr string
)

// Status is (fetching now, why the last fetch failed).
func Status() (bool, string) {
	mu.Lock()
	defer mu.Unlock()
	return running, lastErr
}

// assetName is the release file for this computer ("" where Cloudflare makes none).
func assetName() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64", "windows/arm64": // no arm64 build: Windows on Arm runs the amd64 one
		return "cloudflared-windows-amd64.exe"
	case "windows/386":
		return "cloudflared-windows-386.exe"
	case "darwin/amd64":
		return "cloudflared-darwin-amd64.tgz"
	case "darwin/arm64":
		return "cloudflared-darwin-arm64.tgz"
	case "linux/amd64":
		return "cloudflared-linux-amd64"
	case "linux/arm64":
		return "cloudflared-linux-arm64"
	case "linux/arm":
		return "cloudflared-linux-arm"
	}
	return ""
}

// Ensure is the program's path, fetching it first if it isn't here. One fetch at a time:
// a second caller waits for the first's. say gets progress lines (may be nil). Tests swap it.
var Ensure = func(say func(string)) (string, error) {
	if p := Find(); p != "" {
		return p, nil
	}
	mu.Lock()
	for running {
		mu.Unlock()
		waitAWhile()
		mu.Lock()
	}
	if p := Find(); p != "" {
		mu.Unlock()
		return p, nil
	}
	running, lastErr = true, ""
	mu.Unlock()
	err := fetch(say)
	mu.Lock()
	running = false
	if err != nil {
		lastErr = err.Error()
	}
	mu.Unlock()
	if err != nil {
		return "", err
	}
	return Own(), nil
}

func fetch(say func(string)) error {
	if say == nil {
		say = func(string) {}
	}
	name := assetName()
	if name == "" {
		return errors.New("Cloudflare makes no cloudflared for this computer")
	}
	r, err := fetchtool.Latest(repo)
	if err != nil {
		return err
	}
	a := r.Find(regexp.MustCompile("^" + regexp.QuoteMeta(name) + "$"))
	if a == nil {
		return fmt.Errorf("Cloudflare's release %s has no %s", r.Tag, name)
	}
	say(fmt.Sprintf("Fetching Cloudflare's tunnel program (cloudflared %s, %d MB)...", r.Tag, a.Size>>20))
	dest := Own()
	if filepath.Ext(name) == ".tgz" {
		dest += ".tgz"
	}
	if err := fetchtool.Download(a, r.SHA256(a), dest, say); err != nil {
		return err
	}
	if dest != Own() {
		err := untar(dest, Own())
		os.Remove(dest)
		if err != nil {
			return err
		}
	}
	if err := os.Chmod(Own(), 0o755); err != nil {
		return err
	}
	say("Cloudflare's tunnel program is ready.")
	return nil
}

// untar takes the one program out of Cloudflare's macOS archive.
func untar(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return fmt.Errorf("cloudflared wasn't in Cloudflare's archive: %v", err)
		}
		if filepath.Base(h.Name) != "cloudflared" || h.Typeflag != tar.TypeReg {
			continue
		}
		out, err := os.Create(dest + ".part")
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(tr, fetchtool.MaxBytes))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dest + ".part")
			return err
		}
		return os.Rename(dest+".part", dest)
	}
}
