package server

// The Players tab: every player at the club from PlayCricket (clubplayers.go), each with
// their photo and their sponsor, in one place, and the ones who share a surname.
//
// What reaches the scorebar is the scorer's Scorecard Name for a player (Play-Cricket
// Scorer / NV Play): the feed has no PlayCricket ID. Left as a bare surname, two players
// who share one can't be told apart, so the tab flags them, with the fix: give each their
// own Scorecard Name in Play-Cricket Scorer, as a full name or initial and surname, which
// whoIs then matches to the team sheets. During a match, scorernames.go checks the names
// that actually arrive.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// surnameOf is the last word of a full name, upper case: what the scorer shows unless
// told otherwise.
func surnameOf(full string) string {
	w := strings.Fields(full)
	if len(w) == 0 {
		return ""
	}
	return strings.ToUpper(w[len(w)-1])
}

// PlayersSheet is the Players tab: each player, their pictures, and who shares their surname.
func PlayersSheet() M {
	st := LoadState()
	players := ClubPlayers()
	files := func(dir string) ([]string, map[string]int64) {
		var out []string
		mt := map[string]int64{}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := strings.ToLower(e.Name())
			for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp"} {
				if strings.HasSuffix(n, ext) {
					out = append(out, e.Name())
					if info, err := e.Info(); err == nil {
						mt[e.Name()] = info.ModTime().Unix()
					}
				}
			}
		}
		sort.Strings(out)
		return out, mt
	}
	photos, photoT := files(headshotsFolder(st))
	sponsors, sponsorT := files(playerSponsorsFolder(st))
	// Several each: batting, bowling and fielding pictures, by ID only (playerpics.go).
	actionPics := func(p pcPlayer) M {
		out := M{}
		for _, a := range playerActions {
			list := []M{}
			for _, path := range playerActionPictures(a, p.ID) {
				var mt int64
				if info, err := os.Stat(path); err == nil {
					mt = info.ModTime().Unix()
				}
				list = append(list, M{"file": filepath.Base(path), "mtime": mt, "cutout": isCutoutPicture(path)})
			}
			out[a] = list
		}
		return out
	}
	// A picture is the player's if it's named by their ID, or by a name only they have.
	picture := func(list []string, mt map[string]int64, p pcPlayer) M {
		f := pictureByID(list, p.ID)
		by := "id"
		if f == "" {
			if g := matchHeadshot(list, p.Name, "", false); g != "" {
				if stem, _, _ := hasExt(g, []string{".png", ".jpg", ".jpeg", ".webp"}); !isDigits(stem) {
					if q, ok := pickPlayer(players, stem, false); ok && q.ID == p.ID {
						f, by = g, "name"
					}
				}
			}
		}
		if f == "" {
			return nil
		}
		return M{"file": f, "mtime": mt[f], "by": by}
	}
	bySurname := map[string][]string{}
	for _, p := range players {
		k := surnameOf(p.Name)
		bySurname[k] = append(bySurname[k], p.Name)
	}
	list := []M{}
	clashes, fresh := 0, 0
	saved, now := clubPlayersRead(), time.Now()
	for _, p := range players {
		others := []string{}
		for _, n := range bySurname[surnameOf(p.Name)] {
			if n != p.Name {
				others = append(others, n)
			}
		}
		if len(others) > 0 {
			clashes++
		}
		row := M{"id": p.ID, "name": p.Name, "clash": others}
		if clubPlayersNew(saved, p.ID, now) {
			row["new"] = saved.Added[p.ID]
			fresh++
		}
		if ph := picture(photos, photoT, p); ph != nil {
			row["photo"] = ph
		}
		for k, v := range actionPics(p) {
			row[k] = v
		}
		if sp := picture(sponsors, sponsorT, p); sp != nil {
			row["sponsor"] = sp
		}
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := gs(list[i], "name", ""), gs(list[j], "name", "")
		if sa, sb := surnameOf(a), surnameOf(b); sa != sb {
			return sa < sb
		}
		return a < b
	})
	return M{"club": trim(gs(st, "home_club_id", "")), "players": list, "clashes": clashes, "new": fresh,
		"scorer_names": ScorerNameIssues(),
		"fetched":      clubPlayersRead().Fetched, "stale": clubPlayersStale(),
		"can_fetch": trim(gs(st, "playcricket_api_key", "")) != "" && trim(gs(st, "home_club_id", "")) != ""}
}
