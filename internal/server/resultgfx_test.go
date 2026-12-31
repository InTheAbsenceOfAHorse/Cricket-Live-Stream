package server

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"
)

func TestResultFieldsFromTheMatch(t *testing.T) {
	cfg := M{"home_team": "Old Buckenham CC", "away_team": "Garboldisham CC", "competition_name": "Norfolk League — Div 1"}
	facts := M{"ok": true, "outcome": "win", "margin": "by 9 wickets", "sides": []any{
		M{"club": "Garboldisham CC", "score": "251/9", "overs": "45", "ours": false},
		M{"club": "Old Buckenham CC", "score": "252/1", "overs": "41.2", "ours": true, "won": true}}}
	d := resultFields(facts, cfg)
	for k, want := range map[string]string{"result_word": "WON", "result_line": "Old Buckenham CC won by 9 wickets",
		"first_team": "Garboldisham CC", "first_score": "251/9", "first_overs": "45 overs", "our_score": "252/1",
		"opp_score": "251/9", "our_team": "Old Buckenham CC", "competition": "Norfolk League"} {
		if d[k] != want {
			t.Errorf("%s = %q, want %q", k, d[k], want)
		}
	}
	// Lost, and before there's a result: no word claimed.
	facts["sides"].([]any)[0].(M)["won"], facts["sides"].([]any)[1].(M)["won"] = true, false
	mustEq(t, resultFields(facts, cfg)["result_word"], "LOST")
	mustEq(t, resultFields(M{"ok": false}, cfg)["result_word"], "")
	mustEq(t, resultFields(M{"ok": false}, cfg)["opp_team"], "Garboldisham CC")
}

// The YouTube thumbnail is the club's template: 16:9, a JPEG under YouTube's 2 MB.
func TestThumbnailFromTheTemplate(t *testing.T) {
	sandbox(t, "")
	setState(t, M{"home_team": "Old Buckenham CC", "away_team": "Garboldisham CC"})
	saved := GenerateSocialGraphicFacts
	t.Cleanup(func() { GenerateSocialGraphicFacts = saved })
	GenerateSocialGraphicFacts = func() M { return M{"ok": false} }
	path, err := buildThumbnail("Live cricket", "thumbnail")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || len(b) >= 2<<20 {
		t.Fatalf("not a small JPEG: %v (%d bytes)", err, len(b))
	}
	if r := im.Bounds(); r.Dx() != 1280 || r.Dy() != 720 {
		t.Fatalf("size %v", r)
	}
}

// The match page tells the report the club wrote, and draws the result on the club's template.
func TestMatchPageUsesTheReportAlreadyWritten(t *testing.T) {
	matchPageSandbox(t)
	calls := 0
	GenerateMatchReport = func(string) M { calls++; return M{"ok": true, "text": "A report written now."} }
	saveReport(CurrentMatchID(), "The report the club posted.")
	pageCard = func() ([]byte, error) { return renderResultKind("result", nil) }
	_, page := buildPage(t)
	if !strings.Contains(page, "The report the club posted.") || calls != 0 {
		t.Fatalf("report: called %d times", calls)
	}
	if !strings.Contains(page, "data:image/png;base64,") {
		t.Fatal("no result graphic on the page")
	}
	// None written yet: one's written, and kept for next time.
	os.Remove(savedReportPath(CurrentMatchID()))
	_, page = buildPage(t)
	if !strings.Contains(page, "A report written now.") || calls != 1 || savedReport(CurrentMatchID()) != "A report written now." {
		t.Fatalf("calls %d, kept %q", calls, savedReport(CurrentMatchID()))
	}
	_ = image.Point{}
}
