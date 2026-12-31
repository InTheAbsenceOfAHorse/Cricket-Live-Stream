package server

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"cricketstream/internal/matchgraphics"
)

// ECB's photo, video and live-streaming guidance: a child's picture is never paired with
// their name. In junior match mode no picture of a player is served, whatever's uploaded.
func TestJuniorModeServesNoPlayerPicture(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"junior_mode": false})
	if st, d := s.addPicture("headshots", "Pat Smith", colourPNG(t, color.RGBA{255, 0, 0, 255}), nil); st != 200 {
		t.Fatalf("upload: %d %v", st, d)
	}
	if r := s.get("/headshot/Pat%20Smith"); r.status != 200 {
		t.Fatalf("an adult match shows the photo: %d", r.status)
	}
	setState(t, M{"junior_mode": true})
	for _, u := range []string{"/headshot/Pat%20Smith", "/headshot/Pat%20Smith?for=batting"} {
		if r := s.get(u); r.status != 404 {
			t.Errorf("%s in junior mode: %d, want 404", u, r.status)
		}
	}
}

// A junior match's graphics may name a child but never carry a picture of one.
func TestJuniorModeChoosesNoPlayerPicture(t *testing.T) {
	newTestServer(t, "")
	setState(t, M{"junior_mode": true})
	pics := map[string]image.Image{}
	playerPictures(pics, LoadState(), matchgraphics.Template{}, matchgraphics.Card{Player: "Pat Smith", PlayerID: "1"}, "")
	if pics["photo"] != nil || pics["cutout"] != nil {
		t.Errorf("a junior got a picture: %v", pics)
	}
}

// The highlight cards stay on in a junior match (the club's choice) but never ask for the
// child's photo.
func TestHighlightCardAsksForNoPhotoInJuniorMode(t *testing.T) {
	src := overlaySource(t)
	if !strings.Contains(src, "if (cfg && cfg.junior_mode) hs.style.display = 'none';") {
		t.Error("the highlight card must skip the photo in junior mode")
	}
}
