package server

// The bar of sponsors along the top of the stream (overlay.html's updateTopSponsors): the
// sponsors of our players in today's XI, from PlayCricket's team sheet, and the names that
// go beside the logos. In a junior match a player is the stream's label ("Patrick E"), and a
// logo's address is a hash of its file, never the player's name or ID.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var pictureExts = []string{"png", "jpg", "jpeg", "webp"} // as hasExt takes them

// pictureFiles are the pictures in a folder, sorted, with when each was saved.
func pictureFiles(dir string) ([]string, map[string]int64) {
	var out []string
	mt := map[string]int64{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if _, _, ok := hasExt(strings.ToLower(e.Name()), pictureExts); !ok {
			continue
		}
		out = append(out, e.Name())
		if info, err := e.Info(); err == nil {
			mt[e.Name()] = info.ModTime().Unix()
		}
	}
	sort.Strings(out)
	return out, mt
}

// ownPicture is the one of files that is p's: named by their ID, or by a name only they
// have among players. by is "id" or "name"; both are "" when there's none.
func ownPicture(files []string, players []pcPlayer, p pcPlayer) (file, by string) {
	if f := pictureByID(files, p.ID); f != "" {
		return f, "id"
	}
	if g := matchHeadshot(files, p.Name, "", false); g != "" {
		if stem, _, _ := hasExt(g, pictureExts); !isDigits(stem) {
			if q, ok := pickPlayer(players, stem, false); ok && q.ID == p.ID && q.Name == p.Name {
				return g, "name"
			}
		}
	}
	return "", ""
}

// pictureToken stands for a picture in an address. It changes when the picture does, so a
// replaced logo is fetched again.
func pictureToken(file string, mtime int64) string {
	sum := sha256.Sum256([]byte(file + "|" + strconv.FormatInt(mtime, 10)))
	return hex.EncodeToString(sum[:8])
}

// playerSponsor is one player's sponsor as the bar shows it.
type playerSponsor struct {
	player, name string // the player as the stream names them; the sponsor, "" if not typed in
	token, path  string // the logo, "" if there isn't one
}

// todaysPlayerSponsors are the sponsors of our players in today's XI, in the team sheet's
// order: those with a logo, a sponsor's name, or both. Empty until the XI's been fetched
// (todaysSides starts that in the background, so the overlay's next ask has it).
func todaysPlayerSponsors() []playerSponsor {
	st := LoadState()
	ours, theirs := todaysSides()
	if len(ours) == 0 {
		return nil
	}
	dir := playerSponsorsFolder(st)
	files, mt := pictureFiles(dir)
	names := gm(st, "player_sponsor_names")
	label := func(n string) string { return n }
	if juniorMode(st) {
		// Never a child's surname: the label the scorebar gives them, from the same names.
		var known []string
		for _, p := range append(append([]pcPlayer{}, ours...), theirs...) {
			known = append(known, p.Name)
		}
		label = juniorLabeller(CurrentMatchID(), known)
	}
	// The whole club is who a name could be, so a brother who isn't playing doesn't lend
	// his sponsor; plus anyone in the XI who isn't on the club's list yet.
	pool := append([]pcPlayer{}, ClubPlayers()...)
	listed := map[string]pcPlayer{}
	for _, p := range pool {
		listed[p.ID] = p
	}
	for _, p := range ours {
		if _, ok := listed[p.ID]; p.ID == "" || !ok {
			pool = append(pool, p)
		}
	}
	var out []playerSponsor
	seen := map[pcPlayer]bool{}
	for _, p := range ours {
		if seen[p] {
			continue // listed twice (a team sheet's 12th man)
		}
		seen[p] = true
		find := p
		if q, ok := listed[p.ID]; ok && p.ID != "" {
			find = q // the team sheet can spell them another way
		}
		s := playerSponsor{player: label(p.Name)}
		if p.ID != "" {
			s.name = trim(gs(names, p.ID, ""))
		}
		if f, _ := ownPicture(files, pool, find); f != "" {
			s.token, s.path = pictureToken(f, mt[f]), filepath.Join(dir, f)
		}
		if s.name != "" || s.token != "" {
			out = append(out, s)
		}
	}
	return out
}

// setPlayerSponsorName saves the name of a player's sponsor ("" takes it off), by the
// player's PlayCricket ID, as the logo is filed.
func setPlayerSponsorName(id, name string) M {
	if id = trim(id); !isDigits(id) {
		return M{"ok": false, "error": "Which player?"}
	}
	setNameIn("player_sponsor_names", id, name)
	return M{"ok": true}
}

// setNameIn sets one entry of a map of names in the state, or removes it.
func setNameIn(key, id, name string) {
	name = truncRunes(trim(name), 100)
	UpdateState(func(st M) {
		m := M{}
		for k, v := range gm(st, key) {
			m[k] = v
		}
		if name == "" {
			delete(m, id)
		} else {
			m[id] = name
		}
		st[key] = m
	})
}

// sponsorImageName is the name of the sponsor whose logo is image id: as typed in Fixtures
// ahead, else as it is on the Graphics tab for the same logo. "" when nobody's said.
func sponsorImageName(st M, id string) string {
	if n := trim(gs(gm(st, "sponsor_names"), id, "")); n != "" {
		return n
	}
	for _, k := range []string{"club_sponsor", "stream_sponsor", "youth_sponsor"} {
		if trim(gs(st, k+"_id", "")) == id && trim(gs(st, k+"_name", "")) != "" {
			return trim(gs(st, k+"_name", ""))
		}
	}
	for _, l := range clubSponsorLines(gs(st, "club_sponsors_other", "")) {
		if l[1] == id && l[0] != "" {
			return l[0]
		}
	}
	return ""
}

// FixtureSponsorName is the match sponsor's name to go with a fixture's own logo. The bar
// says the name beside the logo, so last week's name must never stay with this week's logo:
// a different logo with no known name has none.
func FixtureSponsorName(st M, id string) string {
	if n := sponsorImageName(st, id); n != "" {
		return n
	}
	if trim(gs(st, "sponsor_id", "")) == id {
		return gs(st, "sponsor_name", "")
	}
	return ""
}

// playerSponsorsToday answers GET /player-sponsors/today.
func (c *ctx) playerSponsorsToday() {
	list := []M{}
	for _, s := range todaysPlayerSponsors() {
		list = append(list, M{"player": s.player, "name": s.name, "logo": s.token})
	}
	c.json(M{"ok": true, "sponsors": list})
}

// playerSponsorLogo answers GET /player-sponsors/logo/<token>.
func (c *ctx) playerSponsorLogo() {
	mimes := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}
	tok := strings.TrimPrefix(c.path, "/player-sponsors/logo/")
	for _, s := range todaysPlayerSponsors() {
		if tok != "" && s.token == tok {
			c.file(s.path, mimes[strings.ToLower(filepath.Ext(s.path))], false)
			return
		}
	}
	c.notFoundEmpty()
}
