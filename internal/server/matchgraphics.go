package server

// Match graphics for social media (internal/matchgraphics): the result, our top scorer,
// best bowling, fielders, milestones, and before the match the fixture and team sheet,
// made from PlayCricket's scorecard on the club's own templates (a background picture with
// the words and pictures placed on it in the panel). Made from a button in the After the
// match tab, for today's match or any match by its PlayCricket link; saved in
// socials/match-graphics/ for the club to post.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"cricketstream/internal/matchgraphics"
)

var hexColourOK = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// GraphicsUploadMaxBytes: a Canva PNG at 4K is a few MB; a font well under one.
const GraphicsUploadMaxBytes = 25 << 20

func graphicsStore() matchgraphics.Store {
	return matchgraphics.Store{Dir: filepath.Join(appDir, "graphics-templates")}
}

// GraphicsTemplatesDir is where the club's templates and their fonts live (the club file carries it).
func GraphicsTemplatesDir() string { return graphicsStore().Dir }

func graphicsOutRoot() string { return filepath.Join(socialsRoot(), "match-graphics") }

// graphicsTemplates is GET /graphics/templates: every kind with its template (the club's
// or the built-in one), its fields, and the fonts and pictures a box can use.
func graphicsTemplates() M {
	s := graphicsStore()
	kinds := []M{}
	for _, k := range matchgraphics.Kinds {
		t, err := s.Load(k.Key)
		e := ""
		if err != nil {
			e = err.Error()
			t = matchgraphics.DefaultTemplate(k.Key)
		}
		kinds = append(kinds, M{"key": k.Key, "label": k.Label, "when": k.When, "player": k.Player,
			"fields": k.Fields, "pictures": matchgraphics.PicturesFor(k.Key), "template": t, "has_background": s.BackgroundPath(t) != "", "error": e})
	}
	return M{"kinds": kinds, "fonts": s.Fonts(), "pictures": matchgraphics.Pictures,
		"colour": gsOr(LoadState(), "home_colour", "#1a3a5c")}
}

// graphicsSave is POST /graphics/save {kind, boxes}: only the boxes come from the panel;
// the background and its size stay as stored.
func graphicsSave(d M) (M, int) {
	kind := str(d, "kind", "")
	s := graphicsStore()
	t, err := s.Load(kind)
	if err != nil {
		return M{"ok": false, "error": err.Error()}, 400
	}
	boxes, err := boxesFrom(d["boxes"], t)
	if err != nil {
		return M{"ok": false, "error": err.Error()}, 400
	}
	t.Boxes = boxes
	if v, ok := d["colour"].(string); ok {
		if v = trim(v); v != "" && !hexColourOK.MatchString(v) {
			return M{"ok": false, "error": "a colour is #rrggbb"}, 400
		}
		t.Colour = trim(v)
	}
	if err := s.Save(t); err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	return M{"ok": true, "template": t}, 200
}

// boxesFrom reads the panel's boxes: known kinds of box and pictures only, sizes kept
// inside the background, at most 60.
func boxesFrom(v any, t matchgraphics.Template) ([]matchgraphics.Box, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("no boxes")
	}
	if len(list) > 60 {
		return nil, fmt.Errorf("too many boxes (60 at most)")
	}
	pics := map[string]bool{}
	for _, p := range matchgraphics.PicturesFor(t.Kind) {
		pics[p.Key] = true
	}
	clamp := func(x, lo, hi float64) float64 { return max(lo, min(hi, x)) }
	W, H := float64(t.Width), float64(t.Height)
	var out []matchgraphics.Box
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("a box isn't an object")
		}
		b := matchgraphics.Box{Type: str(m, "type", "text"), Text: truncRunes(str(m, "text", ""), 400),
			Image: str(m, "image", ""), Font: truncRunes(str(m, "font", ""), 80), Colour: str(m, "colour", ""),
			Align: str(m, "align", "left"), Upper: gb(m, "upper", false), Fit: str(m, "fit", "contain"),
			Round: gb(m, "round", false)}
		if v := str(m, "valign", ""); v == "top" || v == "bottom" { // anything else is the middle, as before
			b.VAlign = v
		}
		b.Fade = gb(m, "fade", false)
		if h := trim(str(m, "highlight", "")); hexColourOK.MatchString(h) {
			b.HighlightColour = h // the team sheet's featured player
		}
		if b.Type != "text" && b.Type != "image" {
			return nil, fmt.Errorf("unknown kind of box %q", b.Type)
		}
		if b.Type == "image" && !pics[b.Image] {
			return nil, fmt.Errorf("unknown picture %q", b.Image)
		}
		b.X, b.Y = clamp(gf(m, "x", 0), -W, 2*W), clamp(gf(m, "y", 0), -H, 2*H)
		b.W, b.H = clamp(gf(m, "w", 100), 4, 2*W), clamp(gf(m, "h", 50), 4, 2*H)
		b.Size = clamp(gf(m, "size", 0), 0, H)
		out = append(out, b)
	}
	return out, nil
}

// placeholderPicture stands in for a photo, a sponsor or a badge in a preview.
func placeholderPicture() image.Image {
	im := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			c := color.NRGBA{200, 205, 212, 230}
			if (x/40+y/40)%2 == 0 {
				c = color.NRGBA{165, 172, 182, 230}
			}
			im.SetNRGBA(x, y, c)
		}
	}
	return im
}

// graphicsPreview is POST /graphics/preview {kind, boxes?}: the template (with the boxes
// being edited, if sent) on made-up data, as a PNG.
func graphicsPreview(d M) ([]byte, M, int) {
	kind := str(d, "kind", "")
	s := graphicsStore()
	t, err := s.Load(kind)
	if err != nil {
		return nil, M{"ok": false, "error": err.Error()}, 400
	}
	if v, ok := d["boxes"]; ok {
		if t.Boxes, err = boxesFrom(v, t); err != nil {
			return nil, M{"ok": false, "error": err.Error()}, 400
		}
	}
	if v, ok := d["colour"].(string); ok && (v == "" || hexColourOK.MatchString(trim(v))) {
		t.Colour = trim(v)
	}
	ph := placeholderPicture()
	pics := map[string]image.Image{}
	for _, p := range matchgraphics.PicturesFor(kind) {
		pics[p.Key] = ph
	}
	png, err := renderGraphic(s, t, matchgraphics.Sample(kind), pics)
	if err != nil {
		return nil, M{"ok": false, "error": err.Error()}, 500
	}
	return png, nil, 200
}

func renderGraphic(s matchgraphics.Store, t matchgraphics.Template, c matchgraphics.Card, pics map[string]image.Image) ([]byte, error) {
	var bg image.Image
	if p := s.BackgroundPath(t); p != "" {
		if bg = matchgraphics.DecodeImage(p); bg == nil {
			return nil, fmt.Errorf("the %s background can't be read: upload it again", t.Kind)
		}
	}
	return matchgraphics.PNG(s.Render(t, bg, gsOr(LoadState(), "home_colour", "#1a3a5c"), c, pics))
}

// playerPictureFile is a player's photo or sponsor's logo in dir, found by the same rules
// as the scorebar's (matchHeadshot): a full name, initial and surname, or a surname only
// one file has. A file named by the player's PlayCricket ID (from the scorecard) comes first.
func playerPictureFile(dir, name, id string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || (strings.TrimSpace(name) == "" && id == "") {
		return ""
	}
	var files []string
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp"} {
			if !e.IsDir() && strings.HasSuffix(n, ext) {
				files = append(files, e.Name())
			}
		}
	}
	sort.Strings(files)
	if f := pictureByID(files, id); f != "" {
		return filepath.Join(dir, f)
	}
	if strings.TrimSpace(name) == "" {
		return ""
	}
	resolved, byNum := resolvePlayer(name, "")
	if f := matchHeadshot(files, resolved, "", byNum); f != "" {
		return filepath.Join(dir, f)
	}
	return ""
}

func clubBadge(folder, clubID, clubName string) image.Image {
	for _, key := range []string{clubID, libraryName(clubName)} {
		if p := badgeFile(folder, key); p != "" {
			if im := matchgraphics.DecodeImage(p); im != nil {
				return im
			}
		}
	}
	return nil
}

var outNameJunk = strings.NewReplacer("/", "", `\`, "", ":", "", "*", "", "?", "", `"`, "", "<", "", ">", "", "|", "")

// makeMatchGraphics is POST /graphics/make {match, when}: the PlayCricket match (a link
// or its ID; today's when blank), its after- or pre-match graphics, saved as PNGs.
func makeMatchGraphics(d M) (M, int) {
	when := str(d, "when", "after")
	if when != "after" && when != "before" {
		return M{"ok": false, "error": "when must be after or before"}, 400
	}
	det, _, msg, code := fetchPCMatch(str(d, "match", ""))
	if msg != "" {
		return M{"ok": false, "error": msg}, code
	}
	st := LoadState()
	club := trim(gs(st, "home_club_id", ""))
	m, err := matchgraphics.ReadMatch(det, club, LooksJunior)
	if err == nil {
		// Both badges for the graphics: a missing one (a match weeks away, an opposition
		// never played) is fetched from the match's PlayCricket page first.
		if l := gl(det, "match_details"); len(l) > 0 {
			md, _ := l[0].(map[string]any)
			for _, r := range fetchMatchBadges(m.ID, anyStr(md, "home_club_id", ""), anyStr(md, "away_club_id", ""),
				gs(md, "home_club_name", ""), gs(md, "away_club_name", "")) {
				if r.Saved {
					say("  Club badge for %s (club %s) fetched from PlayCricket.", orDash(r.Club), r.ClubID)
				}
			}
		}
	}
	if err != nil {
		return M{"ok": false, "error": capitalise(err.Error()) + "."}, 400
	}
	var warnings []string
	var cards []matchgraphics.Card
	if when == "after" {
		if !m.Played {
			return M{"ok": false, "error": "PlayCricket doesn't have this match's scorecard yet. Try again once the scorer has finished."}, 409
		}
		cards = m.After()
		warnings = append(warnings, "A hat-trick can't be found from PlayCricket's scorecard (it has no ball by ball), so it gets no milestone graphic.")
	} else {
		cards = m.Before()
		if len(cards) < 2 {
			warnings = append(warnings, "PlayCricket has no team sheet for this match yet, so only the fixture was made.")
		}
	}
	// Junior: only the team graphics. Anything about one named child stays off, as on the
	// stream (junior mode, CLAUDE.md), unless the club has chosen otherwise: a junior
	// match's scorecard, names and all, is public on PlayCricket anyway.
	if m.Junior && !juniorPlayerGraphics(st) {
		var keep []matchgraphics.Card
		for _, c := range cards {
			if c.Kind == "result" || c.Kind == "fixture" {
				keep = append(keep, c)
			}
		}
		if len(keep) < len(cards) {
			warnings = append(warnings, "A junior match: only the team graphics are made, none about one player. To make the team sheet and player graphics too, switch on \"Junior matches get every graphic\" (Social Media, Set-up).")
		}
		cards = keep
	}

	date, _ := time.Parse("02/01/2006", m.Common["date_short"])
	label := map[string]string{"after": "result", "before": "pre-match"}[when]
	folder := strings.TrimSpace(outNameJunk.Replace(fmt.Sprintf("%s %s v %s %s", date.Format("2006-01-02"),
		m.Common["our_team"], m.Common["opp_team"], label)))
	dir := filepath.Join(graphicsOutRoot(), folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return M{"ok": false, "error": err.Error()}, 500
	}
	s := graphicsStore()
	ourBadge := clubBadge(logosFolder(st), m.OurClubID, m.Common["our_team"])
	oppBadge := clubBadge(logosFolder(st), m.OppClubID, m.Common["opp_team"])
	files := []M{}
	for _, c := range cards {
		t, err := s.Load(c.Kind)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		// A junior match never features a child or shows a picture of one (ECB guidance:
		// a child's picture isn't paired with their name); the names stay, as on PlayCricket.
		if c.Kind == "teamsheet" && !m.Junior {
			featureTeamSheetPlayer(&c, m.ID, st)
		}
		pics := map[string]image.Image{"our_badge": ourBadge, "opp_badge": oppBadge}
		matchSponsors(pics, st, m.Junior, m.ID)
		if c.Player != "" && c.Ours && !m.Junior {
			playerPictures(pics, st, t, c, m.ID+"/"+c.File)
		}
		png, err := renderGraphic(s, t, c, pics)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		name := c.File + ".png"
		if err := os.WriteFile(filepath.Join(dir, name), png, 0o644); err != nil {
			return M{"ok": false, "error": err.Error()}, 500
		}
		files = append(files, M{"file": name, "kind": c.Kind, "title": c.Title,
			"template": map[bool]string{true: "built-in", false: "club"}[t.Default]})
	}
	say("  ✓  Match graphics: %d made for %s v %s (%s)", len(files), m.Common["our_team"], m.Common["opp_team"], label)
	return M{"ok": true, "folder": folder, "path": dir, "files": files, "warnings": warnings, "junior": m.Junior,
		"match": M{"id": m.ID, "our_team": m.Common["our_team"], "opp_team": m.Common["opp_team"], "date": m.Common["date"]}}, 200
}

// graphicsFile is GET /graphics/file?folder=&file=: one made graphic, for the panel to
// show and download. Only a plain file name in a plain folder under match-graphics/.
func (c *ctx) graphicsFile() {
	folder, file := c.q("folder"), c.q("file")
	ok := func(n string) bool {
		return n != "" && n == filepath.Base(n) && !strings.HasPrefix(n, ".") && !strings.ContainsAny(n, `/\:`)
	}
	if !ok(folder) || !ok(file) || !strings.HasSuffix(strings.ToLower(file), ".png") {
		c.json(M{"ok": false, "error": "not a graphic"}, 400)
		return
	}
	c.file(filepath.Join(graphicsOutRoot(), folder, file), "image/png", true)
}

// graphicsBackground is GET /graphics/background?kind=: a template's background.
func (c *ctx) graphicsBackground() {
	s := graphicsStore()
	t, err := s.Load(c.q("kind"))
	p := ""
	if err == nil {
		p = s.BackgroundPath(t)
	}
	if p == "" {
		c.notFoundEmpty()
		return
	}
	mime := "image/png"
	if !strings.HasSuffix(p, ".png") {
		mime = "image/jpeg"
	}
	c.file(p, mime, true)
}

// graphicsUpload is POST /graphics/upload?kind=&what=background|font&name=: a template's
// background (a PNG or JPEG, as Canva downloads it) or a font, as the raw file (logged in
// before megabytes are read, like /library/upload).
func (c *ctx) graphicsUpload() {
	if !c.originOK() {
		c.json(M{"ok": false, "error": "Cross-origin request rejected"}, 403)
		return
	}
	if !c.checkToken() {
		return
	}
	n := c.r.ContentLength
	if n <= 0 || n > GraphicsUploadMaxBytes {
		c.json(M{"ok": false, "error": fmt.Sprintf("Files must be under %d MB.", GraphicsUploadMaxBytes>>20)}, 413)
		return
	}
	data := make([]byte, n)
	done := c.bodyDeadline(uploadReadTimeout)
	_, err := io.ReadFull(c.r.Body, data)
	done()
	if err != nil {
		c.json(M{"ok": false, "error": "Upload interrupted: " + err.Error()}, 400)
		return
	}
	s := graphicsStore()
	switch c.q("what") {
	case "font":
		name, err := s.AddFont(c.q("name"), data)
		if err != nil {
			c.json(M{"ok": false, "error": capitalise(err.Error()) + "."}, 400)
			return
		}
		c.json(M{"ok": true, "font": name, "fonts": s.Fonts()})
	case "background":
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || (format != "png" && format != "jpeg") {
			c.json(M{"ok": false, "error": "A background is a PNG or JPG picture: save it as one of those, and upload that."}, 400)
			return
		}
		if cfg.Width < 200 || cfg.Height < 200 || cfg.Width > 8000 || cfg.Height > 8000 {
			c.json(M{"ok": false, "error": fmt.Sprintf("That picture is %d x %d: a background must be between 200 and 8000 pixels each way.", cfg.Width, cfg.Height)}, 400)
			return
		}
		ext := map[string]string{"png": "png", "jpeg": "jpg"}[format]
		t, err := s.SetBackground(c.q("kind"), ext, data, cfg.Width, cfg.Height)
		if err != nil {
			c.json(M{"ok": false, "error": capitalise(err.Error())}, 400)
			return
		}
		c.json(M{"ok": true, "template": t})
	default:
		c.json(M{"ok": false, "error": "what must be background or font"}, 400)
	}
}
