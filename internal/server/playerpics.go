package server

import (
	"encoding/json"
	"fmt"
	"image"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"cricketstream/internal/matchgraphics"
)

// A player's pictures, for the graphics: a headshot (the scorebar's round photo), and as
// many batting, bowling and fielding pictures as the club has, uploaded one at a time from
// the Players tab. A graphic about a batter wants a batting picture, a wicket a bowling one,
// a catch a fielding one; of several, the one used least recently, so a regular top scorer
// isn't the same picture every week. Any of them can be a cut-out (a PNG with the
// background taken out), told by its see-through edges: a template's "stand the player
// here" box takes a cut-out, its round photo box a photo. Short of the right kind, the app
// falls back on the player's other pictures, then the headshot, so a headshot alone still
// works everywhere.
//
// Files: player-batting/<id>.png, <id>-2.jpg, <id>-3.png… (and -bowling, -fielding), by
// PlayCricket ID. Uses: picture_uses.json (git-ignored), path -> when last on a graphic.

var playerActions = []string{"batting", "bowling", "fielding"}

func playerActionFolder(action string) string {
	return filepath.Join(appDir, "player-"+action)
}

var actionFile = regexp.MustCompile(`^(\d+)(?:-(\d+))?\.(?i:png|jpe?g|webp)$`)

// playerActionPictures is a player's pictures of one kind, oldest first.
func playerActionPictures(action, id string) []string {
	if id == "" {
		return nil
	}
	dir := playerActionFolder(action)
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if m := actionFile.FindStringSubmatch(e.Name()); m != nil && !e.IsDir() && m[1] == id {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Slice(out, func(i, j int) bool { return actionOrder(out[i]) < actionOrder(out[j]) })
	return out
}

func actionOrder(p string) int {
	m := actionFile.FindStringSubmatch(filepath.Base(p))
	if m == nil || m[2] == "" {
		return 1
	}
	n := 0
	for _, c := range m[2] {
		n = n*10 + int(c-'0')
	}
	return n
}

// nextActionStem is the name a new picture of this kind gets: <id>, then <id>-2, -3…
// (never replacing one: a player can have several).
func nextActionStem(dir, id string) string {
	taken := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		taken[strings.ToLower(stem)] = true
	}
	if !taken[id] {
		return id
	}
	for n := 2; ; n++ {
		if s := id + "-" + strconv.Itoa(n); !taken[s] {
			return s
		}
	}
}

// ── Cut-out or photo ──

var cutoutSeen = struct {
	sync.Mutex
	m map[string]cutoutMark
}{m: map[string]cutoutMark{}}

type cutoutMark struct {
	mod int64
	cut bool
}

// isCutoutPicture: over 4% see-through (as a cut-out badge is told), checked once per
// version of the file.
func isCutoutPicture(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	cutoutSeen.Lock()
	if c, ok := cutoutSeen.m[path]; ok && c.mod == info.ModTime().UnixNano() {
		cutoutSeen.Unlock()
		return c.cut
	}
	cutoutSeen.Unlock()
	cut := false
	if im := matchgraphics.DecodeImage(path); im != nil {
		b := im.Bounds()
		step := max(1, min(b.Dx(), b.Dy())/150)
		clear, all := 0, 0
		for y := b.Min.Y; y < b.Max.Y; y += step {
			for x := b.Min.X; x < b.Max.X; x += step {
				if _, _, _, a := im.At(x, y).RGBA(); a < 0x8000 {
					clear++
				}
				all++
			}
		}
		cut = all > 0 && clear*100 > all*4
	}
	cutoutSeen.Lock()
	cutoutSeen.m[path] = cutoutMark{info.ModTime().UnixNano(), cut}
	cutoutSeen.Unlock()
	return cut
}

// ── Which one ──

var pictureUses = struct{ sync.Mutex }{}

func pictureUsesFile() string { return filepath.Join(appDir, "picture_uses.json") }

// pictureUsesData: when each picture was last on a graphic, and which picture each graphic
// had ("<match>/<file>"), so making a match's graphics again (a template tweaked) keeps
// their pictures rather than moving on to the next.
type pictureUsesData struct {
	Used   map[string]int64  `json:"used"`
	Chosen map[string]string `json:"chosen"`
}

func readPictureUsesAll() pictureUsesData {
	var d pictureUsesData
	if b, err := os.ReadFile(pictureUsesFile()); err == nil {
		json.Unmarshal(b, &d)
	}
	if d.Used == nil {
		d.Used = map[string]int64{}
	}
	if d.Chosen == nil {
		d.Chosen = map[string]string{}
	}
	return d
}

func readPictureUses() map[string]int64 { return readPictureUsesAll().Used }

// usesKey is a picture's name in picture_uses.json: its folder and file, so a laptop
// that's given the club's pictures (another app folder) still knows them.
func usesKey(path string) string {
	return filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
}

// notePictureUsed: this picture went on a graphic now (graphic: "<match>/<file>", or "").
func notePictureUsed(path, graphic string) {
	pictureUses.Lock()
	defer pictureUses.Unlock()
	u := readPictureUsesAll()
	u.Used[usesKey(path)] = time.Now().Unix()
	if graphic != "" {
		u.Chosen[graphic] = usesKey(path)
	}
	if b, err := json.MarshalIndent(u, "", " "); err == nil {
		os.WriteFile(pictureUsesFile()+".tmp", b, 0o644)
		os.Rename(pictureUsesFile()+".tmp", pictureUsesFile())
	}
}

// pickPicture is a test seam: of equally-unused pictures, which.
var pickPicture = func(n int) int { return rand.Intn(n) }

// leastUsed is the picture used least recently (never used first), at random among ties.
func leastUsed(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	pictureUses.Lock()
	u := readPictureUses()
	pictureUses.Unlock()
	best, ties := int64(-1), []string(nil)
	for _, p := range paths {
		t := u[usesKey(p)]
		switch {
		case best < 0 || t < best:
			best, ties = t, []string{p}
		case t == best:
			ties = append(ties, p)
		}
	}
	return ties[pickPicture(len(ties))]
}

// cardAction is which kind of picture a graphic wants: "" for any (the team sheet).
func cardAction(c matchgraphics.Card) string {
	switch c.Kind {
	case "top_scorer", "wicket_lost":
		return "batting"
	case "best_bowling":
		return "bowling"
	case "wicket_taken":
		// The bowler's wicket is bowling; the keeper's and a run out are fielding.
		if c := c.Data["credit"]; c != "" && c != "bowler" {
			return "fielding"
		}
		return "bowling"
	case "fielding":
		return "fielding"
	case "milestone":
		if c.Data["figures"] != "" {
			return "bowling"
		}
		return "batting"
	}
	return ""
}

// choosePlayerPicture is the picture of a player for a graphic wanting action ("" = any of
// the three), as a cut-out (for a "stand the player here" box) or a photo (round box), and
// whether it's a cut-out. Best first: the right kind in the right form, the right kind in the
// other, then (for a photo) the headshot, then the other kinds, the old Cut-out column, the
// headshot; least recently used within each.
func choosePlayerPicture(st M, name, id, action string, wantCutout bool) (string, bool) {
	var mine, others []string
	for _, a := range playerActions {
		if action == "" || a == action {
			mine = append(mine, playerActionPictures(a, id)...)
		} else {
			others = append(others, playerActionPictures(a, id)...)
		}
	}
	split := func(ps []string) (cut, photo []string) {
		for _, p := range ps {
			if isCutoutPicture(p) {
				cut = append(cut, p)
			} else {
				photo = append(photo, p)
			}
		}
		return
	}
	mineCut, minePhoto := split(mine)
	otherCut, otherPhoto := split(others)
	var oldCut, head []string
	if p := playerPictureFile(playerCutoutsFolder(st), name, id); p != "" {
		oldCut = []string{p}
	}
	if p := playerPictureFile(headshotsFolder(st), name, id); p != "" {
		head = []string{p}
	}
	tiers := [][]string{minePhoto, mineCut, head, otherPhoto, otherCut, oldCut}
	if wantCutout {
		tiers = [][]string{mineCut, oldCut, minePhoto, otherCut, otherPhoto, head}
	}
	for _, t := range tiers {
		if p := leastUsed(t); p != "" {
			return p, len(t) > 0 && (inList(mineCut, p) || inList(otherCut, p) || inList(oldCut, p))
		}
	}
	return "", false
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// playerPictures puts one of our players' pictures into pics for a graphic about them:
// the right kind for the graphic (cardAction), as the "cutout" picture where the template
// has a box for one and the picture is a cut-out, else as the "photo"; and their sponsor.
// graphic names the graphic being made for real ("<match>/<file>"; "" for a preview): its
// picture's use is noted, and the same graphic made again keeps it.
func playerPictures(pics map[string]image.Image, st M, t matchgraphics.Template, c matchgraphics.Card, graphic string) {
	// ECB's photo, video and live-streaming guidance: a child's picture is never paired with
	// their name. A junior match's graphics may name a child (junior_player_graphics, the
	// club's choice: scorecard data) but never show one: no picture of the child is chosen
	// (their sponsor's logo, if the club added one, still goes on).
	if juniorMode(st) {
		if p := playerPictureFile(playerSponsorsFolder(st), c.Player, c.PlayerID); p != "" {
			pics["sponsor"] = matchgraphics.DecodeImage(p)
		}
		return
	}
	wantCutout := false
	for _, b := range t.Boxes {
		if b.Type == "image" && b.Image == "cutout" {
			wantCutout = true
		}
	}
	p, cut := choosePlayerPicture(st, c.Player, c.PlayerID, cardAction(c), wantCutout)
	// The same graphic made again keeps its picture, if that's still one of the player's.
	if graphic != "" {
		pictureUses.Lock()
		was := readPictureUsesAll().Chosen[graphic]
		pictureUses.Unlock()
		if was != "" {
			for _, q := range allPlayerPictures(st, c.Player, c.PlayerID) {
				if usesKey(q) == was {
					p, cut = q, isCutoutPicture(q)
				}
			}
		}
	}
	if p != "" {
		if im := matchgraphics.DecodeImage(p); im != nil {
			if cut && wantCutout {
				pics["cutout"] = im
			} else {
				pics["photo"] = im
			}
			if graphic != "" {
				notePictureUsed(p, graphic)
			}
		}
	}
	if p := playerPictureFile(playerSponsorsFolder(st), c.Player, c.PlayerID); p != "" {
		pics["sponsor"] = matchgraphics.DecodeImage(p)
	}
}

// allPlayerPictures is every picture of a player: the three kinds, the old cut-out, the headshot.
func allPlayerPictures(st M, name, id string) []string {
	var out []string
	for _, a := range playerActions {
		out = append(out, playerActionPictures(a, id)...)
	}
	for _, dir := range []string{playerCutoutsFolder(st), headshotsFolder(st)} {
		if p := playerPictureFile(dir, name, id); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// playerHasPicture: any picture of the player at all (the team sheet features those first).
func playerHasPicture(st M, name, id string) bool {
	p, _ := choosePlayerPicture(st, name, id, "", false)
	return p != ""
}

// MoveOldCutouts moves the Cut-out column's pictures (player-cutouts/<id>.png, from before a
// player could have batting, bowling and fielding pictures) in among the player's batting
// pictures, where a cut-out is still told by its see-through edges. One named by a name
// rather than an ID stays put, and is still used (choosePlayerPicture's old cut-out).
func MoveOldCutouts() {
	dir := playerCutoutsFolder(LoadState())
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	to := playerActionFolder("batting")
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		id := strings.TrimSuffix(e.Name(), ext)
		if e.IsDir() || !isDigits(id) {
			continue
		}
		if os.MkdirAll(to, 0o755) != nil {
			return
		}
		dest := filepath.Join(to, nextActionStem(to, id)+strings.ToLower(ext))
		if err := os.Rename(filepath.Join(dir, e.Name()), dest); err == nil {
			fmt.Printf("  Moved %s's cut-out in with their batting pictures.\n", id)
		}
	}
}
