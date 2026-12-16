package app

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"cricketstream/internal/assets"
	"cricketstream/internal/fetchtool"
	"cricketstream/internal/obs"
	"cricketstream/internal/proc"
)

// OBS missing on a new laptop used to surface on match morning ("Couldn't find OBS"). The
// match-day screen now says so beforehand and, on Windows, installs it with Windows' own
// package manager (winget) — OBS's official package, from Microsoft's catalogue. Where
// winget isn't there (older or trimmed-down Windows), it fetches OBS's own installer from
// OBS's GitHub release, checked against the SHA-256 OBS publishes for it (fetchtool), and
// runs it silently; Windows asks to allow it, as it does for winget. Elsewhere (a Mac),
// the link to obsproject.com.

const obsWingetID = "OBSProject.OBSStudio"

// Swappable for tests.
var (
	obsInstalled = func() bool { return obs.FindOBS() != "" }
	findWinget   = func() string {
		if runtime.GOOS != "windows" {
			return ""
		}
		p, _ := exec.LookPath("winget")
		return p
	}
	// canFetchOBS: OBS makes an installer for this computer (64-bit Windows on Intel/AMD).
	canFetchOBS = func() bool { return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" }
	// fetchOBSInstaller downloads OBS's installer, checked, and returns its path.
	fetchOBSInstaller = func(say func(string)) (string, error) {
		r, err := fetchtool.Latest("obsproject/obs-studio")
		if err != nil {
			return "", err
		}
		a := r.Find(regexp.MustCompile(`^OBS-Studio-[0-9.]+-Windows-x64-Installer\.exe$`))
		if a == nil {
			return "", fmt.Errorf("OBS's release %s has no Windows installer", r.Tag)
		}
		say(fmt.Sprintf("Fetching OBS Studio %s from OBS's own release (%d MB)...", r.Tag, a.Size>>20))
		dest := assets.Join("tools", a.Name)
		if err := fetchtool.Download(a, r.SHA256(a), dest, say); err != nil {
			return "", err
		}
		return dest, nil
	}
	// runInstaller runs OBS's installer silently (NSIS's /S), asking Windows for the
	// administrator rights it needs: Go can't start a program that needs them itself, and
	// PowerShell's RunAs is the prompt a person would see from a double-click.
	runInstaller = func(path string, say func(string)) error {
		q := "'" + strings.ReplaceAll(path, "'", "''") + "'"
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
			"$p = Start-Process -FilePath "+q+" -ArgumentList '/S' -Verb RunAs -Wait -PassThru; exit $p.ExitCode")
		proc.Hide(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			if s := strings.TrimSpace(string(out)); strings.Contains(s, "canceled") || strings.Contains(s, "cancelled") {
				return errors.New("Windows wasn't allowed to install it")
			}
			return err
		}
		return nil
	}
	// runInstall runs the install, passing each line it prints to say.
	runInstall = func(winget string, say func(string)) error {
		cmd := exec.Command(winget, "install", "--id", obsWingetID, "--exact", "--source", "winget",
			"--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
		proc.Hide(cmd)
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			return err
		}
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			// winget draws progress bars with carriage returns; keep words, not bars.
			line := strings.TrimSpace(sc.Text())
			if i := strings.LastIndex(line, "\r"); i >= 0 {
				line = strings.TrimSpace(line[i+1:])
			}
			if line != "" && strings.IndexFunc(line, func(r rune) bool { return r >= 'A' && r <= 'z' }) >= 0 {
				say(line)
			}
		}
		return cmd.Wait()
	}
)

type obsInstall struct {
	mu      sync.Mutex
	running bool
	result  string // "", "installed", or why it didn't
}

// obsStatus is the match-day screen's OBS line: installed, and if not, how it can be.
func (a *App) obsStatus() map[string]any {
	a.obsInst.mu.Lock()
	defer a.obsInst.mu.Unlock()
	out := map[string]any{"installed": obsInstalled(), "installing": a.obsInst.running, "result": a.obsInst.result,
		"can_install": findWinget() != "" || canFetchOBS(), "download": "https://obsproject.com/download"}
	return out
}

// installOBS starts the install in the background (output in the activity log).
func (a *App) installOBS() error {
	if obsInstalled() {
		return errors.New("OBS is already installed on this laptop.")
	}
	winget := findWinget()
	if winget == "" && !canFetchOBS() {
		return errors.New("This computer can't install OBS by itself — download it from obsproject.com.")
	}
	a.obsInst.mu.Lock()
	if a.obsInst.running {
		a.obsInst.mu.Unlock()
		return nil
	}
	a.obsInst.running, a.obsInst.result = true, ""
	a.obsInst.mu.Unlock()
	go func() {
		defer crashed()
		fmt.Println("  Installing OBS Studio (Windows may ask you to allow it)...")
		say := func(line string) { fmt.Println("    " + line) }
		var err error
		if winget != "" {
			err = runInstall(winget, say)
		} else {
			var installer string
			if installer, err = fetchOBSInstaller(say); err == nil {
				say("Running OBS's installer...")
				err = runInstaller(installer, say)
				os.Remove(installer) // 150 MB not worth keeping: an update fetches the newer one
			}
		}
		result := "installed"
		switch {
		case obsInstalled():
			fmt.Println("  ✓ OBS Studio is installed")
		case err != nil:
			result = "OBS didn't install (" + err.Error() + "). If Windows asked for permission, say Yes — or download it from obsproject.com."
			fmt.Println("  ✗ " + result)
		default:
			result = "The installer finished but OBS isn't there yet — try again, or download it from obsproject.com."
			fmt.Println("  ⚠ " + result)
		}
		a.obsInst.mu.Lock()
		a.obsInst.running, a.obsInst.result = false, result
		a.obsInst.mu.Unlock()
	}()
	return nil
}
