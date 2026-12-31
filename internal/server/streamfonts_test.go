package server

// The stream's fonts (font_overlays, font_cutscenes): off by default, offered in the panel,
// served whether built in or the club's own, and never on before they've loaded.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"cricketstream/internal/assets"
)

func TestStreamFontsPageAndPanelAgree(t *testing.T) {
	ov, panel := page(t, "overlay.html"), page(t, "control.html")
	for _, k := range []string{"font_overlays", "font_cutscenes"} {
		if DefaultState()[k] != "" {
			t.Errorf("%s must default to the style's own", k)
		}
		contains(t, panel, `<select id="`+k+`">`, "'"+k+"'")
	}
	for _, name := range []string{"Bebas Neue", "Playfair Display", "Barlow Condensed"} {
		contains(t, ov, "'"+name+"': 'CS "+name+"'")
		contains(t, panel, "'"+name+"'")
	}
	for _, m := range regexp.MustCompile(`url\('/(fonts/[^']+)'\)`).FindAllStringSubmatch(ov, -1) {
		if _, err := assets.Embedded(m[1]); err != nil {
			t.Errorf("%s isn't built in: %v", m[1], err)
		}
	}
	// The list of cut scenes is written out four times; each must be the same cards.
	lists := regexp.MustCompile(`(?s):is\((#prematch-panel[^)]*)\)`).FindAllStringSubmatch(ov, -1)
	if len(lists) != 4 {
		t.Fatalf("%d cut-scene lists, want 4", len(lists))
	}
	for _, l := range lists {
		if l[1] != lists[0][1] {
			t.Error("the cut-scene lists differ")
		}
	}
}

func TestAddedFontIsServed(t *testing.T) {
	s := newTestServer(t, "")
	font, err := assets.Embedded("fonts/BebasNeue-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphicsStore().AddFont("Our Font.ttf", font); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(graphicsStore().Dir, "secret.ttf"), []byte("no"), 0o644)
	for path, want := range map[string]int{
		"/fonts/added/Our%20Font.ttf": 200, "/fonts/BebasNeue-Regular.ttf": 200,
		"/fonts/added/Missing.ttf": 404, "/fonts/added/..%2Fsecret.ttf": 404, "/fonts/added/": 404,
	} {
		if st := s.get(path).status; st != want {
			t.Errorf("%s: %d, want %d", path, st, want)
		}
	}
}

func TestStreamFontsGoOnOnlyWhenLoaded(t *testing.T) {
	bodyTag := regexp.MustCompile(`<body [^>]*class[^>]*>`)
	for q, want := range map[string]struct{ has, not string }{
		"&font=Bebas+Neue&cutfont=Playfair+Display": {"font-overlays font-cutscenes", "zzz"},
		"&font=Gone.ttf&cutfont=":                   {"style-modern", "font-"},
	} {
		dom, reqs := renderInBrowser(t, "/overlay?preview=1&style=modern"+q, 5*time.Second)
		checkPreviewRequests(t, reqs)
		tag := bodyTag.FindString(dom)
		for _, c := range strings.Fields(want.has) {
			if !strings.Contains(tag, c) {
				t.Errorf("%s: no %s on %s", q, c, tag)
			}
		}
		if strings.Contains(tag, want.not) {
			t.Errorf("%s: %s on %s", q, want.not, tag)
		}
	}
}
