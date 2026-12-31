package cloudflared

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"cricketstream/internal/assets"
	"cricketstream/internal/fetchtool"
)

// Missing: fetched from Cloudflare's release, checked, into tools/, and found there after.
func TestFetchedWhenMissing(t *testing.T) {
	name := assetName()
	if name == "" || strings.HasSuffix(name, ".tgz") {
		t.Skip("this test's fake release has a plain program")
	}
	dir := t.TempDir()
	saved := assets.Dir()
	assets.SetDir(dir)
	t.Cleanup(func() { assets.SetDir(saved) })
	savedPlaces := places
	places = func() []string { return nil }
	t.Cleanup(func() { places = savedPlaces })
	t.Setenv("PATH", dir) // nothing installed
	prog := []byte("#!/bin/sh\necho tunnel\n")
	s := sha256.Sum256(prog)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl" {
			w.Write(prog)
			return
		}
		json.NewEncoder(w).Encode(fetchtool.Release{Tag: "2026.10.4", Body: name + ": " + hex.EncodeToString(s[:]),
			Assets: []fetchtool.Asset{{Name: name, URL: srv.URL + "/dl", Size: int64(len(prog))}}})
	}))
	defer srv.Close()
	savedAPI := fetchtool.APIBase
	fetchtool.APIBase = srv.URL
	t.Cleanup(func() { fetchtool.APIBase = savedAPI })
	if Find() != "" {
		t.Fatal("found before it was fetched")
	}
	p, err := Ensure(nil)
	if err != nil || p != Own() || Find() != Own() {
		t.Fatalf("%q %v %q", p, err, Find())
	}
	if b, _ := os.ReadFile(Own()); string(b) != string(prog) {
		t.Fatal("not the program")
	}
}
