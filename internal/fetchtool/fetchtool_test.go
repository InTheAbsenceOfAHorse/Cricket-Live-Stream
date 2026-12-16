package fetchtool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A fake GitHub: one release, its notes listing checksums the way both projects do.
func fakeGitHub(t *testing.T, file []byte, notesSum string, digest string) *Release {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/tool/releases/latest":
			json.NewEncoder(w).Encode(Release{Tag: "1.2.3",
				Body: "SHA256 Checksums:\n```\ntool-windows-amd64.exe.sig: " + strings.Repeat("0", 64) +
					"\ntool-windows-amd64.exe: " + notesSum + "\n```",
				Assets: []Asset{{Name: "tool-windows-amd64.exe", URL: srv.URL + "/dl/tool.exe", Size: int64(len(file)), Digest: digest}}})
		case "/dl/tool.exe":
			w.Write(file)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	saved := APIBase
	APIBase = srv.URL
	t.Cleanup(func() { APIBase = saved })
	r, err := Latest("acme/tool")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestDownloadUsedOnlyWhenItMatchesItsChecksum(t *testing.T) {
	file := []byte("the real tool")
	r := fakeGitHub(t, file, sum(file), "")
	a := r.Find(regexp.MustCompile(`windows-amd64\.exe$`))
	if a == nil || r.SHA256(a) != sum(file) { // the notes' line for the file, not the .sig's
		t.Fatalf("%v %q", a, r.SHA256(a))
	}
	dest := filepath.Join(t.TempDir(), "tools", "tool.exe")
	if err := Download(a, r.SHA256(a), dest, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "the real tool" {
		t.Fatal(string(b))
	}
	// A file that doesn't match: nothing is left behind.
	dest2 := filepath.Join(t.TempDir(), "tool.exe")
	if err := Download(a, strings.Repeat("a", 64), dest2, nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest2); err == nil {
		t.Fatal("a file that failed its checksum was kept")
	}
	if _, err := os.Stat(dest2 + ".part"); err == nil {
		t.Fatal("a part file was left behind")
	}
	// No checksum published: not used at all.
	if err := Download(a, "", dest2, nil); err != ErrNoChecksum {
		t.Fatal(err)
	}
}

func TestGitHubsOwnDigestComesFirst(t *testing.T) {
	file := []byte("x")
	r := fakeGitHub(t, file, strings.Repeat("b", 64), "sha256:"+sum(file))
	if got := r.SHA256(&r.Assets[0]); got != sum(file) {
		t.Fatal(got)
	}
}
