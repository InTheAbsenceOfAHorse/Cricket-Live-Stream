package server

import (
	"strings"
	"testing"
)

// As much of the first name as tells two of today's players with one surname apart.
func TestSameSurnameTags(t *testing.T) {
	tags := sameSurnameTags([]pcPlayer{
		{"101", "Max Nicholls"}, {"102", "Milo Nicholls"}, {"103", "Andy Nicholls"},
		{"201", "Evie Smith"}, {"900", "Ben Smith"},
		{"301", "Tom Braithwaite"}, {"302", "Ted Braithwaite"}, {"303", "H Braithwaite"},
		{"401", "Sam Lee"}, {"402", "Sam Lee"}, // the same man twice on a team sheet
		{"501", "Glen Meredith"},
		{"601", "Jo Ward"}, {"602", "Jo Ward-Jones"},
	})
	eqv(t, tags, map[string]string{
		"maxnicholls": "Nicholls Ma", "milonicholls": "Nicholls Mi", "andynicholls": "Nicholls A",
		"eviesmith": "Smith E", "bensmith": "Smith B",
		"tombraithwaite": "Braithwaite To", "tedbraithwaite": "Braithwaite Te", "hbraithwaite": "Braithwaite H",
	})
}

func TestShortNamesOnTheFrame(t *testing.T) {
	sandbox(t, "")
	todaysTeams(t, M{"name": "Max Nicholls", "id": "101"}, M{"name": "Milo Nicholls", "id": "102"},
		M{"name": "Glen Meredith", "id": "401"})
	setState(t, M{"roster": M{"7": "Max Nicholls"}})
	frame := M{
		"batter1":          M{"name": "NICHOLLS", "number": 7},
		"batter2":          M{"name": "Milo Nicholls"},
		"bowler":           M{"name": "Estlea"},
		"card":             M{"batters": []any{M{"name": "M Nicholls"}, M{"name": "G Meredith"}}},
		"lastWicketBatter": "MILO NICHOLLS 12",
	}
	addShortNames(frame)
	eqv(t, frame["short_names"], map[string]any{
		"NICHOLLS":      "NICHOLLS MA", // shirt 7, in the feed's own capitals
		"Milo Nicholls": "Nicholls Mi",
		"MILO NICHOLLS": "NICHOLLS MI",
	})
	// Nobody sharing a surname today: the frame is as it always was.
	todaysTeams(t, M{"name": "Glen Meredith", "id": "401"})
	plain := M{"batter1": M{"name": "MEREDITH"}}
	addShortNames(plain)
	if _, ok := plain["short_names"]; ok {
		t.Errorf("no clash, no short names: %v", plain)
	}
}

// The overlay's shortened names take the server's display name; nothing else changes.
func TestOverlayUsesTheDisplayNames(t *testing.T) {
	var got map[string]string
	runJS(t, overlayFunctions(t, "fmtSurname", "fmtInitial", "juniorShort", "shortName")+`
var cfg = { junior_mode: false }, _juniorLabelled = false, out = {};
var _shortNames = {"NICHOLLS": "NICHOLLS MA", "Milo Nicholls": "Nicholls Mi"};
out.bare  = fmtSurname('NICHOLLS');
out.full  = fmtSurname(' Milo Nicholls ');
out.init  = fmtInitial('Milo Nicholls');
out.other = fmtSurname('Glen Meredith');
out.oinit = fmtInitial('Glen Meredith');
process.stdout.write(JSON.stringify(out));`, &got)
	eqv(t, got, map[string]string{"bare": "NICHOLLS MA", "full": "Nicholls Mi", "init": "Nicholls Mi",
		"other": "Meredith", "oinit": "G. Meredith"})
	apply := extractFunction(t, page(t, "overlay.html"), "applyLiveFrame")
	if !strings.Contains(apply, "_shortNames = (liveData.state && liveData.state.short_names) || {};") {
		t.Error("the overlay doesn't take each frame's display names")
	}
}

// Team sheets on the stream name players in full; a junior match keeps its labels.
func TestOverlayLineupShowsFullNames(t *testing.T) {
	var got map[string]string
	runJS(t, overlayFunctions(t, "lineupName", "fmtSurname", "juniorShort", "shortName")+`
var cfg = { junior_mode: false }, _juniorLabelled = false, out = {};
out.full  = lineupName(' Max   Nicholls ');
out.none  = lineupName('');
cfg = { junior_mode: true }; _juniorLabelled = true;
out.junior = lineupName('Max N');
process.stdout.write(JSON.stringify(out));`, &got)
	eqv(t, got, map[string]string{"full": "Max Nicholls", "none": "—", "junior": "Max N"})
}
