package server

// The team sheet's featured player: one of our XI with their photo (and their sponsor) on
// the team sheet graphic and their name in the highlight colour. Everyone gets a turn: the
// choice is at random among the players featured fewest times so far, preferring those who
// have a photo. Kept in featured_players.json (git-ignored: player IDs), by PlayCricket ID,
// with the choice for each match, so making a match's team sheet again features the same
// player and doesn't count them twice.

import (
	"encoding/json"
	"image"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"cricketstream/internal/matchgraphics"
)

type featuredBook struct {
	Counts  map[string]int    `json:"counts"`  // player ID -> times featured
	Matches map[string]string `json:"matches"` // match ID -> the player ID featured
}

var featuredMu sync.Mutex

func featuredFile() string { return filepath.Join(appDir, "featured_players.json") }

// featuredPick is a swappable random choice among the tied (tests make it the first).
var featuredPick = func(n int) int { return rand.Intn(n) }

// featureTeamSheetPlayer chooses the team sheet card's featured player, marks them in the
// list, and makes the card theirs (so their photo and sponsor go on it). Nothing when no
// player on the sheet has a PlayCricket ID.
func featureTeamSheetPlayer(c *matchgraphics.Card, matchID string, st M) {
	featuredMu.Lock()
	defer featuredMu.Unlock()
	book := featuredBook{Counts: map[string]int{}, Matches: map[string]string{}}
	if b, err := os.ReadFile(featuredFile()); err == nil {
		json.Unmarshal(b, &book)
		if book.Counts == nil {
			book.Counts = map[string]int{}
		}
		if book.Matches == nil {
			book.Matches = map[string]string{}
		}
	}
	var withID, withPhoto []matchgraphics.Member
	var chosen *matchgraphics.Member
	for i, p := range c.Squad {
		if p.ID == "" {
			continue
		}
		withID = append(withID, p)
		if playerPictureFile(playerCutoutsFolder(st), p.Name, p.ID) != "" || playerPictureFile(headshotsFolder(st), p.Name, p.ID) != "" {
			withPhoto = append(withPhoto, p)
		}
		if matchID != "" && book.Matches[matchID] == p.ID {
			chosen = &c.Squad[i] // this match's sheet made before: the same player again
		}
	}
	if chosen == nil {
		pool := withPhoto
		if len(pool) == 0 {
			pool = withID
		}
		if len(pool) == 0 {
			return
		}
		least := -1
		var tied []matchgraphics.Member
		for _, p := range pool {
			switch n := book.Counts[p.ID]; {
			case least < 0 || n < least:
				least, tied = n, []matchgraphics.Member{p}
			case n == least:
				tied = append(tied, p)
			}
		}
		pick := tied[featuredPick(len(tied))]
		chosen = &pick
		book.Counts[pick.ID]++
		if matchID != "" {
			book.Matches[matchID] = pick.ID
		}
		if b, err := json.MarshalIndent(book, "", " "); err == nil {
			writeFileAtomic(featuredFile(), b)
		}
	}
	c.Player, c.PlayerID, c.Ours = chosen.Name, chosen.ID, true
	c.Data["featured"] = chosen.Name
	c.Title += ", featuring " + chosen.Name
	// Their line in the list, however it's labelled ("Al Brown (wk)").
	for k, v := range c.Data {
		if k != "players" && !strings.HasPrefix(k, "player_") {
			continue
		}
		for _, l := range strings.Split(v, "\n") {
			if l == chosen.Name || hasPrefixWord(l, chosen.Name) {
				matchgraphics.HighlightLine(c.Data, k, l)
			}
		}
	}
}

// hasPrefixWord: line is name followed by its marks, " (c)" or " (wk)".
func hasPrefixWord(line, name string) bool {
	return len(line) > len(name) && line[:len(name)] == name && line[len(name)] == ' '
}

// playerPictures puts one of our players' pictures into pics: their photo, their cut-out
// and their sponsor. Where the template has room for a cut-out and the player has one,
// the photo is left out, so the template's round photo (for players with none) stays empty.
func playerPictures(pics map[string]image.Image, st M, t matchgraphics.Template, name, id string) {
	if p := playerPictureFile(headshotsFolder(st), name, id); p != "" {
		pics["photo"] = matchgraphics.DecodeImage(p)
	}
	if p := playerPictureFile(playerCutoutsFolder(st), name, id); p != "" {
		if im := matchgraphics.DecodeImage(p); im != nil {
			pics["cutout"] = im
			for _, b := range t.Boxes {
				if b.Type == "image" && b.Image == "cutout" {
					delete(pics, "photo")
				}
			}
		}
	}
	if p := playerPictureFile(playerSponsorsFolder(st), name, id); p != "" {
		pics["sponsor"] = matchgraphics.DecodeImage(p)
	}
}

// juniorPlayerGraphics: the club's choice that junior matches get every graphic, the team
// sheet and the player cards too, not just the team ones. Off by default.
func juniorPlayerGraphics(st M) bool { return gb(st, "junior_player_graphics", false) }

// matchSponsors puts the club's sponsors for a match's graphics into pics: the main
// sponsor (the youth sponsor for a junior match) and, for today's match only, its own
// sponsor (the panel's sponsor for the match being streamed).
func matchSponsors(pics map[string]image.Image, st M, junior bool, matchID string) {
	id := trim(gs(st, "club_sponsor_id", ""))
	if junior {
		id = trim(gs(st, "youth_sponsor_id", ""))
	}
	if p := findSponsorImage(id); id != "" && p != "" {
		pics["club_sponsor"] = matchgraphics.DecodeImage(p)
	}
	// The match's own sponsor, set for it in Fixtures ahead (any match, any day); else
	// today's match sponsor, for today's match.
	today := trim(gs(st, "pc_match_id", ""))
	key := matchID
	if key == "" {
		key = today
	}
	sid := trim(gs(gm(st, "fixture_sponsors"), key, ""))
	if sid == "" && (matchID == "" || matchID == today) {
		sid = trim(gs(st, "sponsor_id", ""))
	}
	if p := findSponsorImage(sid); sid != "" && p != "" {
		pics["match_sponsor"] = matchgraphics.DecodeImage(p)
	}
}

// setFixtureSponsor gives a match its own sponsor ("" takes it off): the state's
// fixture_sponsors (match ID -> sponsor's picture name). Today's match's goes on the
// stream too, as today's match sponsor.
func setFixtureSponsor(match, sponsor string) M {
	if match == "" || strings.ContainsAny(match+sponsor, `/\`) {
		return M{"ok": false, "error": "Which match, and which sponsor?"}
	}
	if sponsor != "" && findSponsorImage(sponsor) == "" {
		return M{"ok": false, "error": "There's no sponsor logo called " + sponsor + " (Pictures, Sponsors)."}
	}
	UpdateState(func(st M) {
		fs := M{}
		for k, v := range gm(st, "fixture_sponsors") {
			fs[k] = v
		}
		if sponsor == "" {
			delete(fs, match)
		} else {
			fs[match] = sponsor
		}
		st["fixture_sponsors"] = fs
		if sponsor != "" && trim(gs(st, "pc_match_id", "")) == match {
			st["sponsor_id"] = sponsor
		}
	})
	return M{"ok": true}
}
