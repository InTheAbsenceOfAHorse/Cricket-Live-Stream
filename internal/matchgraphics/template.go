package matchgraphics

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Kind is one kind of graphic: what it's for, and the fields its template can use.
type Kind struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	When   string  `json:"when"`   // "after" or "before" the match
	Player bool    `json:"player"` // about one player (a photo and sponsor can go on it)
	Fields []Field `json:"fields"`
}

// Field is one value a text box can show, as {key}.
type Field struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Example string `json:"example"`
}

var commonFields = []Field{
	{"our_team", "Our club", "Home CC"}, {"opp_team", "Opposition", "Rival CC"},
	{"our_side", "Our side", "1st XI"}, {"opp_side", "Their side", "1st XI"},
	{"home_team", "Home club", "Home CC"}, {"away_team", "Away club", "Rival CC"},
	{"venue", "Home or Away", "Home"}, {"competition", "Competition", "Premier Division"},
	{"league", "League", "County League"}, {"ground", "Ground", "The Rec"},
	{"date", "Date", "Saturday 27 June 2026"}, {"date_short", "Date (short)", "27/06/2026"},
	{"time", "Start time", "13:00"},
}

var playerName = []Field{
	{"name", "Player's name", "Sam Jones"}, {"first_name", "First name", "Sam"}, {"last_name", "Surname", "Jones"},
}

var batFields = []Field{
	{"runs", "Runs (147* if not out)", "112*"}, {"runs_plain", "Runs (no *)", "112"},
	{"balls", "Balls", "98"}, {"fours", "Fours", "12"}, {"sixes", "Sixes", "4"},
	{"strike_rate", "Strike rate", "114"}, {"how_out", "How out", "not out"},
	{"detail", "Balls · fours · sixes", "98 balls · 12 fours · 4 sixes"},
}

var bowlFields = []Field{
	{"figures", "Figures", "4-27"}, {"wickets", "Wickets", "4"}, {"runs", "Runs", "27"},
	{"overs", "Overs", "9.0"}, {"maidens", "Maidens", "2"}, {"economy", "Economy", "3.00"},
	{"detail", "Overs · maidens · economy", "9.0 overs · 2 maidens · Econ 3.00"},
}

func fields(groups ...[]Field) []Field {
	var out []Field
	seen := map[string]bool{}
	for _, g := range groups {
		for _, f := range g {
			if !seen[f.Key] {
				seen[f.Key] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// Kinds are the graphics, in the order they're made.
var Kinds = []Kind{
	{"result", "Match result", "after", false, fields([]Field{
		{"result_word", "WON / LOST / TIED...", "WON"}, {"result_line", "Who won how", "Home CC won by 6 wickets"},
		{"margin", "Margin", "by 6 wickets"},
		{"our_score", "Our score", "212/4"}, {"our_overs", "Our overs", "38.2 overs"},
		{"opp_score", "Their score", "208/9"}, {"opp_overs", "Their overs", "45.0 overs"},
		{"first_team", "Batted first", "Rival CC"}, {"first_score", "First score", "208/9"},
		{"first_overs", "First overs", "45.0 overs"}, {"second_team", "Batted second", "Home CC"},
		{"second_score", "Second score", "212/4"}, {"second_overs", "Second overs", "38.2 overs"},
	}, commonFields)},
	{"youtube_thumbnail", "YouTube thumbnail (1280×720)", "after", false, fields([]Field{
		{"kicker", "Live cricket / Highlights", "Live cricket"},
		{"result_word", "WON / LOST / TIED...", "WON"}, {"result_line", "Who won how", "Home CC won by 6 wickets"},
		{"our_score", "Our score", "212/4"}, {"opp_score", "Their score", "208/9"},
		{"first_team", "Batted first", "Rival CC"}, {"first_score", "First score", "208/9"},
		{"second_team", "Batted second", "Home CC"}, {"second_score", "Second score", "212/4"},
	}, commonFields)},
	{"top_scorer", "Top scorer", "after", true, fields(playerName, batFields, commonFields)},
	{"best_bowling", "Best bowling", "after", true, fields(playerName, bowlFields, commonFields)},
	{"fielding", "Fielder with 2+ dismissals", "after", true, fields(playerName, []Field{
		{"count", "Dismissals", "3"}, {"what", "What (catches...)", "catches"},
		{"what_full", "What, counted", "2 catches, 1 run out"},
		{"dismissed", "Who they dismissed", "A Smith, B Brown"},
		{"dismissed_lines", "Who, one a line", "A Smith\nB Brown"},
	}, commonFields)},
	{"milestone", "Milestone (50, 100, five-for)", "after", true, fields(playerName, []Field{
		{"milestone", "Milestone", "Hundred"}, {"figure", "The figure", "112*"},
		{"detail", "The detail", "98 balls · 12 fours · 4 sixes"},
	}, batFields, commonFields)},
	// One graphic for every wicket we take, about the player who took it: the bowler, the
	// keeper for a catch behind or a stumping, the fielder for a run out.
	{"wicket_taken", "Wicket: we take one (live)", "live", true, fields(playerName, []Field{
		{"role", "What they did", "Caught behind"},
		{"batter", "Batter out", "Craig Estlea"}, {"batter_first", "Batter's first name", "Craig"},
		{"batter_last", "Batter's surname", "Estlea"}, {"batter_runs", "Batter's runs", "27"},
		{"how_out_full", "How out, in full", "Caught by Rob Goodwin (wk), bowled by Matt Heuschneider"},
		{"how_out_lines", "How out, in full, a line each", "Caught by Rob Goodwin (wk)\nbowled by Matt Heuschneider"},
		{"how_out", "How out (scorecard)", "c Goodwin b Heuschneider"}, {"batter_out", "Batter and runs (scorecard)", "Estlea 27"},
		{"opp_score", "Their score", "87/4"}, {"opp_overs", "Their overs", "23.4 overs"},
		{"bowler", "The bowler", "Matt Heuschneider"}, {"figures", "Bowler's figures (O-M-R-W)", "6-1-24-2"},
		{"overs", "Bowler's overs", "6"}, {"maidens", "Bowler's maidens", "1"},
		{"runs", "Bowler's runs", "24"}, {"wickets", "Bowler's wickets", "2"},
	}, commonFields)},
	{"wicket_lost", "Wicket: we lose one (live)", "live", true, fields(playerName, []Field{
		{"runs", "Runs", "34"}, {"balls", "Balls", "41"}, {"score_line", "Runs (balls)", "34 (41)"},
		{"our_score", "Our score", "87/4"}, {"our_overs", "Our overs", "23.4 overs"},
		{"how_out", "How out", "c Brown b Jones"},
	}, commonFields)},
	{"innings_break", "Change of innings (live)", "live", false, fields([]Field{
		{"team", "Team batting first", "Home CC"}, {"score", "Their score", "212/8"},
		{"overs", "Overs", "45.0 overs"}, {"target", "Target", "213"},
		{"chasing", "Team chasing", "Rival CC"}, {"needs", "What's needed", "Rival CC need 213 to win"},
	}, commonFields)},
	{"fixture", "Fixture (pre-match)", "before", false, fields(commonFields, []Field{
		{"overs_limit", "Overs", "50"}, {"toss", "Toss", ""},
	})},
	{"teamsheet", "Team sheet (pre-match)", "before", false, fields([]Field{
		{"players", "The XI, one a line", "Sam Jones (c)\nAl Brown (wk)\n..."},
		{"player_1", "Player 1", "Sam Jones (c)"}, {"player_2", "Player 2", "Al Brown (wk)"},
		{"player_3", "Player 3", "..."}, {"player_4", "Player 4", ""}, {"player_5", "Player 5", ""},
		{"player_6", "Player 6", ""}, {"player_7", "Player 7", ""}, {"player_8", "Player 8", ""},
		{"player_9", "Player 9", ""}, {"player_10", "Player 10", ""}, {"player_11", "Player 11", ""},
		{"player_12", "Player 12", ""}, {"captain", "Captain", "Sam Jones"}, {"keeper", "Keeper", "Al Brown"},
		{"count", "How many", "11"},
		{"featured", "The featured player (in the highlight colour in the list)", "Al Brown"},
	}, commonFields)},
	// Several matches on one graphic (a weekend's, across the club's sides), from
	// PlayCricket's fixture list: no one match's details, so none of the common fields.
	{"fixture_list", "Fixture list (pre-match)", "before", false, fixtureListFields()},
}

// FixtureListMax: the most matches on one fixture list (more don't read on a phone).
const FixtureListMax = 10

// fixtureListFields: several matches on one graphic (a weekend's, across the club's sides),
// from PlayCricket's fixture list: no one match's details, so none of the common fields.
// Each match three ways: match_N "1st XI v Rival CC (H)", when_N "Sat 4 Apr · 1.30pm",
// line_N both; lines is every line_N.
func fixtureListFields() []Field {
	f := []Field{
		{"club", "Our club", "Home CC"}, {"title", "Title", "Fixtures"},
		{"dates", "The dates", "Sat 4 – Sun 5 April"},
		{"lines", "Every fixture, one a line", "Sat 4 Apr · 1st XI v Rival CC (H) · 1.30pm\nSun 5 Apr · 2nd XI v Town CC (A) · 1pm"},
		{"count", "How many", "2"},
	}
	ex := [][3]string{{"1st XI v Rival CC (H)", "Sat 4 Apr · 1.30pm"}, {"2nd XI v Town CC (A)", "Sun 5 Apr · 1pm"}}
	for i := 1; i <= FixtureListMax; i++ {
		m, w := "", ""
		if i <= len(ex) {
			m, w = ex[i-1][0], ex[i-1][1]
		}
		f = append(f, Field{fmt.Sprintf("match_%d", i), fmt.Sprintf("Fixture %d: the match", i), m},
			Field{fmt.Sprintf("when_%d", i), fmt.Sprintf("Fixture %d: day and time", i), w},
			Field{fmt.Sprintf("line_%d", i), fmt.Sprintf("Fixture %d: all on one line", i), strings.TrimSuffix(w+" · "+m, " · ")})
	}
	return f
}

func fixtureListPictures() []Field {
	var p []Field
	for i := 1; i <= FixtureListMax; i++ {
		p = append(p, Field{fmt.Sprintf("opp_badge_%d", i), fmt.Sprintf("Fixture %d: the opposition's badge", i), ""})
	}
	return p
}

// KindByKey is a kind, or nil.
func KindByKey(key string) *Kind {
	for i := range Kinds {
		if Kinds[i].Key == key {
			return &Kinds[i]
		}
	}
	return nil
}

// kindPictures are pictures only one kind has, beside the shared ones: the fixture list's
// opposition badges, one a line.
var kindPictures = map[string][]Field{"fixture_list": fixtureListPictures()}

// PicturesFor is every picture a box on this kind can show.
func PicturesFor(kind string) []Field {
	return append(append([]Field{}, Pictures...), kindPictures[kind]...)
}

// Pictures a box can show. Only a player graphic has a photo or a sponsor.
var Pictures = []Field{
	{"photo", "Player's photo (their batting, bowling or fielding one to suit the graphic, else the headshot)", ""},
	{"cutout", "Player standing (a cut-out of the right kind; where there's one, the photo isn't used)", ""}, {"sponsor", "Player's sponsor", ""},
	{"our_badge", "Our badge", ""}, {"opp_badge", "Their badge", ""},
	{"club_sponsor", "Our main sponsor (the youth sponsor in a junior game; on the change of innings, only when we batted first)", ""},
	{"match_sponsor", "This match's sponsor (only for today's match, when one's set)", ""},
}

// Box is one thing placed on the background: words, or a picture. Positions and sizes
// are in the background's own pixels.
type Box struct {
	Type   string  `json:"type"`            // "text" or "image"
	Text   string  `json:"text,omitempty"`  // words with {field}s
	Image  string  `json:"image,omitempty"` // a Pictures key
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Font   string  `json:"font,omitempty"`   // a built-in font's name, or an added font's file name
	Size   float64 `json:"size,omitempty"`   // the largest size; the words shrink to fit the box
	Colour string  `json:"colour,omitempty"` // #rrggbb
	Align  string  `json:"align,omitempty"`  // left, centre, right
	// VAlign "top" holds the words at the top of their box rather than centred down it:
	// a list that's sometimes three lines and sometimes ten stays under its heading.
	// "bottom" stands a picture on the bottom of its box (a cut-out player).
	VAlign string `json:"valign,omitempty"`
	// HighlightColour is for a marked line (the team sheet's featured player); "" is gold.
	HighlightColour string `json:"highlight,omitempty"`
	Upper           bool   `json:"upper,omitempty"`
	Fit             string `json:"fit,omitempty"` // a picture: "contain" (all of it) or "cover" (fills the box)
	Round           bool   `json:"round,omitempty"`
	// Fade melts the bottom of a picture into the background, so a cut-out player
	// doesn't end on a hard line at the waist.
	Fade bool `json:"fade,omitempty"`
}

// Template is one kind's look: its background and what's placed on it.
type Template struct {
	Kind       string `json:"kind"`
	Background string `json:"background,omitempty"` // file name in the kind's folder; "" = plain
	Colour     string `json:"colour,omitempty"`     // the plain background's colour ("" = the club's)
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Boxes      []Box  `json:"boxes"`
	Default    bool   `json:"default,omitempty"` // the built-in one: nothing saved yet
}

// Store keeps the templates in a folder: <dir>/<kind>/template.json with its background
// beside it, and added fonts in <dir>/fonts.
type Store struct{ Dir string }

var kindDirOK = regexp.MustCompile(`^[a-z_]+$`)

func (s Store) kindDir(kind string) (string, error) {
	if !kindDirOK.MatchString(kind) || KindByKey(kind) == nil {
		return "", fmt.Errorf("unknown kind of graphic %q", kind)
	}
	return filepath.Join(s.Dir, kind), nil
}

// Load is a kind's template: the club's, or the built-in one.
func (s Store) Load(kind string) (Template, error) {
	dir, err := s.kindDir(kind)
	if err != nil {
		return Template{}, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "template.json"))
	if err != nil {
		return DefaultTemplate(kind), nil
	}
	var t Template
	if err := json.Unmarshal(b, &t); err != nil {
		return Template{}, fmt.Errorf("the %s template can't be read: %v", kind, err)
	}
	t.Kind, t.Default = kind, false
	if t.Width <= 0 || t.Height <= 0 {
		d := DefaultTemplate(kind) // the graphic's own size: the thumbnail is 16:9
		t.Width, t.Height = d.Width, d.Height
	}
	return t, nil
}

// BackgroundPath is the template's background file, or "".
func (s Store) BackgroundPath(t Template) string {
	if t.Background == "" || t.Background != filepath.Base(t.Background) {
		return ""
	}
	dir, err := s.kindDir(t.Kind)
	if err != nil {
		return ""
	}
	p := filepath.Join(dir, t.Background)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// Save writes a template. The size and background stay what the stored one says: only the
// boxes come from the panel.
func (s Store) Save(t Template) error {
	dir, err := s.kindDir(t.Kind)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	t.Default = false
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "template.json")
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// SetBackground makes data (a PNG or JPEG of width x height) the kind's background,
// keeping the boxes. A first background starts from the built-in layout scaled to it.
func (s Store) SetBackground(kind, ext string, data []byte, width, height int) (Template, error) {
	t, err := s.Load(kind)
	if err != nil {
		return t, err
	}
	dir, _ := s.kindDir(kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return t, err
	}
	for _, e := range []string{"png", "jpg", "jpeg"} {
		os.Remove(filepath.Join(dir, "background."+e))
	}
	name := "background." + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return t, err
	}
	if t.Width > 0 && (t.Width != width || t.Height != height) {
		sx, sy := float64(width)/float64(t.Width), float64(height)/float64(t.Height)
		for i := range t.Boxes {
			b := &t.Boxes[i]
			b.X, b.Y, b.W, b.H = b.X*sx, b.Y*sy, b.W*sx, b.H*sy
			b.Size *= sy
		}
	}
	t.Background, t.Width, t.Height = name, width, height
	return t, s.Save(t)
}

// Reset removes a kind's template: it goes back to the built-in one.
func (s Store) Reset(kind string) error {
	dir, err := s.kindDir(kind)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// FontDir holds the fonts added for templates (TTF or OTF, as Google Fonts gives them).
func (s Store) FontDir() string { return filepath.Join(s.Dir, "fonts") }

var fontNameJunk = regexp.MustCompile(`[^A-Za-z0-9 ._-]+`)

// AddFont saves a font file; its name is what a box's Font says.
func (s Store) AddFont(name string, data []byte) (string, error) {
	name = strings.TrimSpace(fontNameJunk.ReplaceAllString(filepath.Base(name), ""))
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".ttf" && ext != ".otf" {
		return "", fmt.Errorf("a font must be a .ttf or .otf file")
	}
	if strings.HasPrefix(name, ".") || len(name) > 80 {
		return "", fmt.Errorf("that font's file name won't do")
	}
	if _, err := parseFont(data); err != nil {
		return "", fmt.Errorf("that isn't a font this can use: %v", err)
	}
	if err := os.MkdirAll(s.FontDir(), 0o755); err != nil {
		return "", err
	}
	return name, os.WriteFile(filepath.Join(s.FontDir(), name), data, 0o644)
}

// Fonts are the built-in fonts' names, then the added ones'.
func (s Store) Fonts() []string {
	out := append([]string{}, BuiltinFonts...)
	entries, _ := os.ReadDir(s.FontDir())
	var added []string
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.IsDir() && (ext == ".ttf" || ext == ".otf") {
			added = append(added, e.Name())
		}
	}
	sort.Strings(added)
	return append(out, added...)
}

// FontPath is the file of a font the club added, by the name Fonts gives it; "" if there's
// no such font. It's matched against the folder's own list, so a name can't reach outside it.
func (s Store) FontPath(name string) string {
	if slices.Contains(s.Fonts()[len(BuiltinFonts):], name) {
		return filepath.Join(s.FontDir(), name)
	}
	return ""
}

// Sample is made-up data for a kind's preview, from its fields' examples.
func Sample(kind string) Card {
	k := KindByKey(kind)
	c := Card{Kind: kind, Data: map[string]string{}}
	if k == nil {
		return c
	}
	for _, f := range k.Fields {
		c.Data[f.Key] = f.Example
	}
	if kind == "teamsheet" {
		names := []string{"Sam Jones (c)", "Al Brown (wk)", "Chris Patel", "Dan Hughes", "Ed Walsh", "Finn Taylor",
			"George Khan", "Harry Moore", "Ian Clarke", "Jack Evans", "Kit Lewis"}
		for i, n := range names {
			c.Data[fmt.Sprintf("player_%d", i+1)] = n
		}
		c.Data["players"] = strings.Join(names, "\n")
	}
	if k.Player {
		c.Player, c.Ours = c.Data["name"], true
	}
	return c
}

// DefaultTemplate is the built-in look for a kind: a plain dark background in the club's
// colour (render.go) with the usual words. It's what the club starts from.
func DefaultTemplate(kind string) Template {
	t := Template{Kind: kind, Width: 1080, Height: 1350, Default: true}
	text := func(s string, x, y, w, h, size float64, font, colour, align string, upper bool) Box {
		return Box{Type: "text", Text: s, X: x, Y: y, W: w, H: h, Size: size, Font: font, Colour: colour, Align: align, Upper: upper}
	}
	const gold, white, soft = "#e3b23c", "#ffffff", "#c9d3e0"
	head := []Box{
		text("{our_team} v {opp_team}", 80, 70, 920, 60, 46, "Barlow Condensed Bold", gold, "left", true),
		text("{competition}", 80, 132, 920, 44, 32, "Barlow Condensed Medium", soft, "left", false),
		text("{ground}", 80, 1250, 620, 44, 30, "Barlow Condensed SemiBold", soft, "left", true),
		text("{date_short}", 700, 1250, 300, 44, 30, "Barlow Condensed Bold", gold, "right", false),
	}
	player := func(label, figure, sub, detail string) []Box {
		return append(head,
			Box{Type: "image", Image: "photo", X: 640, Y: 230, W: 360, H: 360, Fit: "cover", Round: true},
			text(label, 80, 250, 540, 60, 48, "Barlow Condensed Bold", gold, "left", true),
			text("{first_name}", 80, 320, 560, 110, 100, "Barlow Condensed Bold", soft, "left", true),
			text("{last_name}", 80, 420, 560, 170, 170, "Barlow Condensed Black", white, "left", true),
			text(figure, 80, 640, 920, 300, 300, "Barlow Condensed Black", gold, "left", false),
			text(sub, 84, 950, 900, 60, 48, "Barlow Condensed Bold", white, "left", true),
			text(detail, 84, 1020, 620, 50, 40, "Barlow Condensed SemiBold", soft, "left", false),
			Box{Type: "image", Image: "sponsor", X: 740, Y: 1010, W: 260, H: 180, Fit: "contain"},
		)
	}
	switch kind {
	case "youtube_thumbnail":
		// YouTube's own size: 16:9. Before the result's known only the teams show.
		t.Width, t.Height = 1280, 720
		t.Boxes = []Box{
			text("{kicker}", 60, 40, 700, 60, 48, "Barlow Condensed Bold", gold, "left", true),
			text("{competition}", 60, 100, 900, 44, 34, "Barlow Condensed Medium", soft, "left", false),
			{Type: "image", Image: "our_badge", X: 90, Y: 180, W: 300, H: 300, Fit: "contain"},
			{Type: "image", Image: "opp_badge", X: 890, Y: 180, W: 300, H: 300, Fit: "contain"},
			text("v", 560, 270, 160, 120, 110, "Barlow Condensed Black", white, "center", false),
			text("{our_team}", 40, 500, 400, 70, 52, "Barlow Condensed Bold", white, "center", true),
			text("{opp_team}", 840, 500, 400, 70, 52, "Barlow Condensed Bold", white, "center", true),
			text("{our_score}", 40, 570, 400, 70, 60, "Barlow Condensed Black", gold, "center", false),
			text("{opp_score}", 840, 570, 400, 70, 60, "Barlow Condensed Black", gold, "center", false),
			text("{result_line}", 60, 650, 1160, 56, 46, "Barlow Condensed Bold", white, "center", false),
		}
	case "result":
		t.Boxes = append(head,
			Box{Type: "image", Image: "our_badge", X: 760, Y: 230, W: 240, H: 240, Fit: "contain"},
			text("{result_word}", 70, 230, 680, 260, 260, "Barlow Condensed Black", white, "left", true),
			text("{result_line}", 80, 500, 920, 140, 60, "Barlow Condensed Bold", gold, "left", false),
			text("{first_team}", 80, 720, 560, 90, 56, "Barlow Condensed Bold", white, "left", true),
			text("{first_score}", 640, 700, 360, 110, 100, "Barlow Condensed Black", white, "right", false),
			text("{first_overs}", 640, 810, 360, 40, 32, "Barlow Condensed Medium", soft, "right", false),
			text("{second_team}", 80, 920, 560, 90, 56, "Barlow Condensed Bold", white, "left", true),
			text("{second_score}", 640, 900, 360, 110, 100, "Barlow Condensed Black", white, "right", false),
			text("{second_overs}", 640, 1010, 360, 40, 32, "Barlow Condensed Medium", soft, "right", false),
			Box{Type: "image", Image: "club_sponsor", X: 80, Y: 1080, W: 280, H: 140, Fit: "contain"},
			Box{Type: "image", Image: "match_sponsor", X: 720, Y: 1080, W: 280, H: 140, Fit: "contain"},
		)
	case "top_scorer":
		t.Boxes = player("Top scorer", "{runs}", "{how_out}", "{detail}")
	case "best_bowling":
		t.Boxes = player("Best bowling", "{figures}", "{wickets} wickets for {runs} runs", "{detail}")
	case "fielding":
		t.Boxes = player("In the field", "{count}", "{what}", "{dismissed}")
	case "milestone":
		t.Boxes = player("{milestone}", "{figure}", "{milestone}", "{detail}")
	case "wicket_taken":
		// Our player first: their name, big, and what they did; the batter and their score
		// smaller beneath. A cut-out stands on the right; with only a photo, it's round.
		t.Boxes = append(head[:2],
			Box{Type: "image", Image: "cutout", X: 560, Y: 250, W: 520, H: 990, Fit: "contain", VAlign: "bottom", Fade: true},
			Box{Type: "image", Image: "photo", X: 620, Y: 300, W: 380, H: 380, Fit: "cover", Round: true},
			text("Wicket!", 76, 190, 484, 160, 160, "Barlow Condensed Black", gold, "left", true),
			text("{first_name}", 80, 380, 480, 110, 100, "Barlow Condensed Bold", soft, "left", true),
			text("{last_name}", 80, 480, 480, 180, 170, "Barlow Condensed Black", white, "left", true),
			text("{role}", 84, 680, 476, 56, 46, "Barlow Condensed Bold", gold, "left", true),
			text("{batter} {batter_runs}", 84, 860, 476, 64, 54, "Barlow Condensed Bold", white, "left", true),
			text("{how_out_lines}", 84, 930, 476, 110, 44, "Barlow Condensed SemiBold", soft, "left", false),
			text("{opp_team} {opp_score}", 84, 1060, 476, 50, 40, "Barlow Condensed SemiBold", soft, "left", true),
			Box{Type: "image", Image: "sponsor", X: 780, Y: 1100, W: 230, H: 125, Fit: "contain"},
			text("{ground}", 80, 1250, 476, 44, 30, "Barlow Condensed SemiBold", soft, "left", true), head[3],
		)
	case "wicket_lost":
		t.Boxes = append(head,
			Box{Type: "image", Image: "photo", X: 640, Y: 230, W: 360, H: 360, Fit: "cover", Round: true},
			text("Wicket", 80, 250, 540, 60, 48, "Barlow Condensed Bold", gold, "left", true),
			text("{first_name}", 80, 320, 560, 110, 100, "Barlow Condensed Bold", soft, "left", true),
			text("{last_name}", 80, 420, 560, 170, 170, "Barlow Condensed Black", white, "left", true),
			text("{runs}", 80, 640, 920, 300, 300, "Barlow Condensed Black", gold, "left", false),
			text("{balls} balls", 84, 940, 900, 60, 48, "Barlow Condensed Bold", white, "left", true),
			text("{how_out}", 84, 1010, 620, 60, 48, "Barlow Condensed SemiBold", gold, "left", false),
			text("{our_team} {our_score} · {our_overs}", 84, 1080, 620, 60, 48, "Barlow Condensed SemiBold", soft, "left", false),
			// The batter's sponsor, where every other player card has it.
			Box{Type: "image", Image: "sponsor", X: 740, Y: 1010, W: 260, H: 180, Fit: "contain"},
		)
	case "innings_break":
		t.Boxes = append(head,
			text("Innings break", 80, 230, 920, 80, 72, "Barlow Condensed Bold", gold, "left", true),
			text("{team}", 80, 340, 920, 120, 100, "Barlow Condensed Black", white, "left", true),
			text("{score}", 70, 470, 920, 300, 280, "Barlow Condensed Black", white, "left", false),
			text("{overs}", 84, 780, 900, 60, 48, "Barlow Condensed SemiBold", soft, "left", false),
			text("{needs}", 84, 880, 900, 70, 56, "Barlow Condensed Bold", gold, "left", true),
			Box{Type: "image", Image: "club_sponsor", X: 640, Y: 990, W: 360, H: 220, Fit: "contain"},
			Box{Type: "image", Image: "match_sponsor", X: 80, Y: 1050, W: 300, H: 150, Fit: "contain"},
		)
	case "fixture":
		t.Boxes = append(head[:2],
			Box{Type: "image", Image: "our_badge", X: 120, Y: 300, W: 340, H: 340, Fit: "contain"},
			Box{Type: "image", Image: "opp_badge", X: 620, Y: 300, W: 340, H: 340, Fit: "contain"},
			text("Match day", 80, 220, 920, 70, 56, "Barlow Condensed Bold", gold, "centre", true),
			text("v", 460, 420, 160, 120, 110, "Barlow Condensed Black", white, "centre", false),
			text("{our_team}", 80, 680, 460, 80, 64, "Barlow Condensed Black", white, "centre", true),
			text("{opp_team}", 540, 680, 460, 80, 64, "Barlow Condensed Black", white, "centre", true),
			text("{date}", 80, 860, 920, 80, 64, "Barlow Condensed Bold", gold, "centre", true),
			text("{time} · {ground}", 80, 950, 920, 60, 48, "Barlow Condensed SemiBold", white, "centre", false),
			text("{venue}", 80, 1040, 920, 50, 40, "Barlow Condensed SemiBold", soft, "centre", true),
			Box{Type: "image", Image: "club_sponsor", X: 80, Y: 1130, W: 300, H: 150, Fit: "contain"},
			Box{Type: "image", Image: "match_sponsor", X: 700, Y: 1130, W: 300, H: 150, Fit: "contain"},
		)
	case "fixture_list":
		// One row a match, top down: their badge, the match, its day and time. Rows with no
		// match stay empty, so three fixtures sit under the heading, not spread down it.
		t.Boxes = []Box{
			{Type: "image", Image: "our_badge", X: 800, Y: 70, W: 200, H: 200, Fit: "contain"},
			text("{title}", 80, 90, 700, 110, 100, "Barlow Condensed Black", white, "left", true),
			text("{dates}", 80, 205, 700, 60, 48, "Barlow Condensed Bold", gold, "left", true),
			text("{club}", 80, 270, 700, 50, 38, "Barlow Condensed SemiBold", soft, "left", true),
		}
		for i := 1; i <= FixtureListMax; i++ {
			y := 360 + float64(i-1)*78
			t.Boxes = append(t.Boxes,
				Box{Type: "image", Image: fmt.Sprintf("opp_badge_%d", i), X: 80, Y: y + 2, W: 70, H: 70, Fit: "contain"},
				text(fmt.Sprintf("{match_%d}", i), 170, y, 830, 44, 44, "Barlow Condensed Bold", white, "left", false),
				text(fmt.Sprintf("{when_%d}", i), 170, y+44, 830, 30, 30, "Barlow Condensed SemiBold", gold, "left", false),
			)
		}
		// The main sponsor (the youth sponsor when every match on it is a junior one).
		t.Boxes = append(t.Boxes, Box{Type: "image", Image: "club_sponsor", X: 390, Y: 1160, W: 300, H: 140, Fit: "contain"})
	case "teamsheet":
		// The XI down the left (the featured player in the highlight colour, which names
		// them: no second label); the featured player standing on the right, cut out (or their round photo when there's no
		// cut-out); the sponsors along the bottom: the club's, the player's, the match's.
		t.Boxes = append(head[:2],
			Box{Type: "image", Image: "our_badge", X: 690, Y: 220, W: 140, H: 140, Fit: "contain"},
			Box{Type: "image", Image: "opp_badge", X: 860, Y: 220, W: 140, H: 140, Fit: "contain"},
			text("Team news", 80, 220, 590, 90, 80, "Barlow Condensed Black", white, "left", true),
			text("{date} · {opp_team} ({venue})", 80, 315, 590, 50, 38, "Barlow Condensed SemiBold", gold, "left", false),
			Box{Type: "image", Image: "cutout", X: 600, Y: 390, W: 480, H: 780, Fit: "contain", VAlign: "bottom", Fade: true},
			Box{Type: "image", Image: "photo", X: 630, Y: 420, W: 400, H: 400, Fit: "cover", Round: true},
			Box{Type: "text", Text: "{players}", X: 80, Y: 400, W: 520, H: 740, Size: 54, Font: "Barlow Condensed Bold",
				Colour: white, Align: "left", Upper: true, VAlign: "top", HighlightColour: gold},
			Box{Type: "image", Image: "club_sponsor", X: 80, Y: 1185, W: 280, H: 130, Fit: "contain"},
			Box{Type: "image", Image: "sponsor", X: 400, Y: 1185, W: 280, H: 130, Fit: "contain"},
			Box{Type: "image", Image: "match_sponsor", X: 720, Y: 1185, W: 280, H: 130, Fit: "contain"},
		)
	}
	return t
}
