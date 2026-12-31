package server

// The player sponsors on the strip along the top of the stream (overlay.html's
// updateTopSponsors): the sponsors' logos of our players in today's XI, from PlayCricket's
// team sheet. The answer says nothing about whose each one is, so the strip can run in a
// junior match: a logo's address is a hash of its file, never the player's name or ID.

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

// todaysPlayerSponsors are the sponsors' logos of our players in today's XI, in the team
// sheet's order, as token -> path. Empty until the XI's been fetched (todaysSides starts
// that in the background, so the overlay's next ask has it).
func todaysPlayerSponsors() (tokens []string, paths map[string]string) {
	tokens, paths = []string{}, map[string]string{}
	ours, _ := todaysSides()
	dir := playerSponsorsFolder(LoadState())
	files, mt := pictureFiles(dir)
	if len(ours) == 0 || len(files) == 0 {
		return tokens, paths
	}
	// The whole club is who a name could be, so a brother who isn't playing doesn't lend
	// his sponsor; plus anyone in the XI who isn't on the club's list yet.
	pool := append([]pcPlayer{}, ClubPlayers()...)
	known := map[string]bool{}
	for _, p := range pool {
		known[p.ID] = true
	}
	for _, p := range ours {
		if p.ID == "" || !known[p.ID] {
			pool = append(pool, p)
		}
	}
	for _, p := range ours {
		for _, q := range pool {
			if p.ID != "" && q.ID == p.ID {
				p.Name = q.Name // the team sheet can spell them another way
				break
			}
		}
		f, _ := ownPicture(files, pool, p)
		if f == "" {
			continue
		}
		tok := pictureToken(f, mt[f])
		if _, dup := paths[tok]; dup {
			continue
		}
		tokens = append(tokens, tok)
		paths[tok] = filepath.Join(dir, f)
	}
	return tokens, paths
}

// playerSponsorsToday answers GET /player-sponsors/today: the logos' addresses.
func (c *ctx) playerSponsorsToday() {
	tokens, _ := todaysPlayerSponsors()
	c.json(M{"ok": true, "logos": tokens})
}

// playerSponsorLogo answers GET /player-sponsors/logo/<token>.
func (c *ctx) playerSponsorLogo() {
	_, paths := todaysPlayerSponsors()
	p := paths[strings.TrimPrefix(c.path, "/player-sponsors/logo/")]
	if p == "" {
		c.notFoundEmpty()
		return
	}
	mimes := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}
	c.file(p, mimes[strings.ToLower(filepath.Ext(p))], false)
}
