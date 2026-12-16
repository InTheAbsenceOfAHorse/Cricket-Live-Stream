package ontop

import (
	"strings"
	"testing"
)

func TestNamesTextSaysOnlyNames(t *testing.T) {
	two := NamesText("NICHOLLS", []string{"Max Nicholls", "Milo Nicholls"})
	if !strings.Contains(two, `"NICHOLLS", which could be Max Nicholls or Milo Nicholls`) ||
		!strings.Contains(two, "Tools > Edit Database > Player") {
		t.Fatal(two)
	}
	none := NamesText("BIG AL", nil)
	if !strings.Contains(none, `"BIG AL", and that isn't on either team sheet`) {
		t.Fatal(none)
	}
	// Whatever arrives, the box only ever holds a name's letters.
	if got := CleanName("Call 0800 123 <b>now</b>: www.x.com/" + strings.Repeat("a", 60)); strings.ContainsAny(got, "0123456789<>:/") || len([]rune(got)) > 40 {
		t.Fatal(got)
	}
	if got := CleanName("  O'Brien-Smith  Jr. "); got != "O'Brien-Smith Jr" {
		t.Fatal(got)
	}
}

func TestNoBoxHeadless(t *testing.T) {
	t.Setenv("CRICKETSTREAM_NO_WINDOW", "1")
	if Show("t", "x") {
		t.Fatal("a headless run put a box up")
	}
}
