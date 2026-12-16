package server

// The Players tab: every player at the club from PlayCricket (clubplayers.go), each with
// their photo, their sponsor and their Scorecard Name, in one place.
//
// The Scorecard Name is what Play-Cricket Scorer / NV Play calls a player, and so what
// reaches the scorebar ("MCKEGG"): the feed has no PlayCricket ID. Two players with the
// same one can't be told apart there (brothers, a father and son), so the tab shows each
// player's (the club's own entry, else the surname the scorer shows by default) and flags
// the ones shared. A name entered here that the scorer uses too makes whoIs exact.
// Kept in player_names.json (git-ignored: real names, children's too).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var scorecardMu sync.Mutex

func scorecardFile() string { return filepath.Join(appDir, "player_names.json") }

// scorecardNames is the club's own Scorecard Names, by PlayCricket ID.
func scorecardNames() map[string]string {
	scorecardMu.Lock()
	defer scorecardMu.Unlock()
	out := map[string]string{}
	if b, err := os.ReadFile(scorecardFile()); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

// SetScorecardName saves (or, blank, clears) a player's Scorecard Name.
func SetScorecardName(id, name string) error {
	id, name = trim(id), strings.Join(strings.Fields(name), " ")
	if !isDigits(id) {
		return fmt.Errorf("that isn't a PlayCricket player")
	}
	known := false
	for _, p := range ClubPlayers() {
		known = known || p.ID == id
	}
	if !known {
		return fmt.Errorf("that player isn't in the club's list from PlayCricket")
	}
	if len([]rune(name)) > 40 {
		return fmt.Errorf("a Scorecard Name is 40 characters at most")
	}
	scorecardMu.Lock()
	defer scorecardMu.Unlock()
	names := map[string]string{}
	if b, err := os.ReadFile(scorecardFile()); err == nil {
		json.Unmarshal(b, &names)
	}
	if name == "" {
		delete(names, id)
	} else {
		names[id] = name
	}
	b, _ := json.MarshalIndent(names, "", " ")
	return writeFileAtomic(scorecardFile(), b)
}

// defaultScorecard is what the scorer shows for a player nobody has named: the surname.
func defaultScorecard(full string) string {
	w := strings.Fields(full)
	if len(w) == 0 {
		return ""
	}
	return strings.ToUpper(w[len(w)-1])
}

func scorecardKey(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

// scorecardPlayer is the club player the club has given this Scorecard Name, if one has it.
func scorecardPlayer(feedName string) (pcPlayer, bool) {
	k := scorecardKey(feedName)
	if k == "" {
		return pcPlayer{}, false
	}
	names := scorecardNames()
	var hit pcPlayer
	n := 0
	for _, p := range ClubPlayers() {
		if sc := names[p.ID]; sc != "" && scorecardKey(sc) == k {
			hit, n = p, n+1
		}
	}
	return hit, n == 1
}

// PlayersSheet is the Players tab: each player, their pictures and Scorecard Name, and who
// shares it.
func PlayersSheet() M {
	st := LoadState()
	players := ClubPlayers()
	names := scorecardNames()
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
	byName := map[string][]string{}
	effective := map[string]string{}
	for _, p := range players {
		sc := names[p.ID]
		if sc == "" {
			sc = defaultScorecard(p.Name)
		}
		effective[p.ID] = sc
		k := scorecardKey(sc)
		byName[k] = append(byName[k], p.Name)
	}
	list := []M{}
	clashes := 0
	for _, p := range players {
		var others []string
		for _, n := range byName[scorecardKey(effective[p.ID])] {
			if n != p.Name {
				others = append(others, n)
			}
		}
		if others == nil {
			others = []string{}
		} else {
			clashes++
		}
		row := M{"id": p.ID, "name": p.Name, "scorecard": names[p.ID], "default": defaultScorecard(p.Name),
			"clash": others}
		if ph := picture(photos, photoT, p); ph != nil {
			row["photo"] = ph
		}
		if sp := picture(sponsors, sponsorT, p); sp != nil {
			row["sponsor"] = sp
		}
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := gs(list[i], "name", ""), gs(list[j], "name", "")
		sa, sb := defaultScorecard(a), defaultScorecard(b)
		if sa != sb {
			return sa < sb
		}
		return a < b
	})
	return M{"club": trim(gs(st, "home_club_id", "")), "players": list, "clashes": clashes,
		"fetched": clubPlayersRead().Fetched, "stale": clubPlayersStale(),
		"can_fetch": trim(gs(st, "playcricket_api_key", "")) != "" && trim(gs(st, "home_club_id", "")) != ""}
}

// namedOnPlayersTab are the club players (full names, lower case) the club has given a
// Scorecard Name: told apart on the scorebar however many share their surname.
func namedOnPlayersTab() map[string]bool {
	out := map[string]bool{}
	names := scorecardNames()
	for _, p := range ClubPlayers() {
		if names[p.ID] != "" {
			out[strings.ToLower(p.Name)] = true
		}
	}
	return out
}
