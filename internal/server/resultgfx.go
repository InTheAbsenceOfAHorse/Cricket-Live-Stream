package server

// The streamed match's result on the club's own templates (internal/matchgraphics): the
// match page's result graphic and the YouTube thumbnail, so every result picture the club
// puts out is its own design. The facts are GenerateSocialGraphicFacts' (PlayCricket's
// published scorecard when there is one, else the scorer's figures), laid into the result
// graphic's fields.

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"cricketstream/internal/matchgraphics"
)

// resultFields are the result graphic's fields from a match's facts (cards.go). With no
// facts (ok false) only the teams, the competition and the date.
func resultFields(facts, cfg M) map[string]string {
	now := time.Now()
	d := map[string]string{
		"our_team": gsOr(cfg, "home_team", "Home CC"), "opp_team": gsOr(cfg, "away_team", "Opposition"),
		"competition": strings.Split(gs(cfg, "competition_name", ""), " — ")[0],
		"date":        now.Format("Monday 2 January 2006"), "date_short": now.Format("02/01/2006"),
		"venue": "Home", "our_side": "", "opp_side": "", "league": "", "ground": "", "time": "",
	}
	sides := toMs(gl(facts, "sides"))
	won := ""
	for i, s := range sides {
		if i > 1 {
			break
		}
		score, overs := gs(s, "score", ""), gs(s, "overs", "")
		if overs != "" && !strings.Contains(overs, "over") {
			overs += " overs"
		}
		pos := []string{"first", "second"}[i]
		d[pos+"_team"], d[pos+"_score"], d[pos+"_overs"] = gs(s, "club", ""), score, overs
		who := "opp"
		if gb(s, "ours", false) {
			who = "our"
			d["our_team"] = orStr(gs(s, "club", ""), d["our_team"])
		} else {
			d["opp_team"] = orStr(gs(s, "club", ""), d["opp_team"])
		}
		d[who+"_score"], d[who+"_overs"] = score, overs
		if gb(s, "won", false) {
			won = who
		}
	}
	d["home_team"], d["away_team"] = d["our_team"], d["opp_team"]
	switch o := gs(facts, "outcome", ""); {
	case o == "tie":
		d["result_word"] = "TIED"
	case o == "draw":
		d["result_word"] = "DRAWN"
	case o == "abandoned" || o == "cancelled":
		d["result_word"] = strings.ToUpper(o)
	case won == "our":
		d["result_word"] = "WON"
	case won == "opp":
		d["result_word"] = "LOST"
	}
	d["margin"] = gs(facts, "margin", "")
	if r := resultSentence(facts); r != "Match in progress" {
		d["result_line"] = r
	}
	return d
}

// renderResultKind draws kind (the result, or the YouTube thumbnail) for the streamed
// match on the club's template, as a PNG.
func renderResultKind(kind string, extra map[string]string) ([]byte, error) {
	cfg := LoadState()
	facts := GenerateSocialGraphicFacts()
	data := resultFields(facts, cfg)
	for k, v := range extra {
		data[k] = v
	}
	s := graphicsStore()
	t, err := s.Load(kind)
	if err != nil {
		return nil, err
	}
	pics := map[string]image.Image{
		"our_badge": clubBadge(logosFolder(cfg), trim(gs(cfg, "home_club_id", "")), data["our_team"]),
		"opp_badge": clubBadge(logosFolder(cfg), trim(gs(cfg, "away_club_id", "")), data["opp_team"]),
	}
	matchSponsors(pics, cfg, juniorMode(cfg), "")
	title := strings.TrimSpace(data["result_word"] + ": " + data["result_line"])
	return renderGraphic(s, t, matchgraphics.Card{Kind: kind, File: kind, Data: data, Title: title}, pics)
}

// buildThumbnail renders the YouTube thumbnail from the club's template, as a JPEG beside
// the app (one per day and kind): kicker is "Live cricket" or "Highlights".
func buildThumbnail(kicker, name string) (string, error) {
	png, err := renderResultKind("youtube_thumbnail", map[string]string{"kicker": kicker})
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	// YouTube takes a thumbnail of 2 MB at most.
	for _, q := range []int{90, 80, 70, 60} {
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			return "", err
		}
		if buf.Len() < 2<<20 {
			break
		}
	}
	out := filepath.Join(appDir, fmt.Sprintf("youtube_%s_%s.jpg", name, time.Now().Format("2006-01-02")))
	return out, writeFileAtomic(out, buf.Bytes())
}

// ── The match report, kept: the match page uses the one the club wrote ──

var reportFileJunk = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func savedReportPath(matchID string) string {
	id := strings.Trim(reportFileJunk.ReplaceAllString(matchID, "-"), "-")
	if id == "" {
		return ""
	}
	return filepath.Join(matchFilesDir(), "report-"+id+".txt")
}

// saveReport keeps the latest match report written for a match. Never raises.
func saveReport(matchID, text string) {
	defer func() { recover() }()
	p := savedReportPath(matchID)
	if p == "" || strings.TrimSpace(text) == "" {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	writeFileAtomic(p, []byte(text))
}

// savedReport is the latest match report written for a match, or "".
func savedReport(matchID string) string {
	p := savedReportPath(matchID)
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
