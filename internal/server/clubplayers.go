package server

// The club's players as PlayCricket knows them, and which of them a name on the scorebar
// is. Photos and player sponsors are saved under the player's PlayCricket ID (12345.png),
// so they follow the person, not a spelling: the scorer's feed gives "NICHOLLS" or
// "M Nicholls", and the club has a Max and a Milo.
//
// A name is matched against today's two teams first (PlayCricket's team sheet, with IDs),
// where a surname is nearly always enough, then against the club's whole list, where it
// needs the full name or an initial no one else shares. The squad roster's shirt numbers
// still come first: they're the only way to tell two brothers apart in the same XI when
// the feed shows surnames.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// pcPlayer is one player on a PlayCricket list.
type pcPlayer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func clubPlayersFile() string { return filepath.Join(appDir, "club_players.json") }

// clubPlayersSaved is the file: which club, when, the players, and when each player who
// wasn't on the last list first appeared (Added: id -> date), so the Players tab can say
// who's new and needs a photo.
type clubPlayersSaved struct {
	Club    string            `json:"club"`
	Fetched string            `json:"fetched"`
	Players []pcPlayer        `json:"players"`
	Added   map[string]string `json:"added,omitempty"`
}

// newPlayerDays: how long a player counts as new on the Players tab (a week: long enough to
// see them, add their photos, and check their Scorecard Name before they play twice).
const newPlayerDays = 7

// clubPlayersNew: is this player new (first seen in the last newPlayerDays)?
func clubPlayersNew(saved clubPlayersSaved, id string, now time.Time) bool {
	d, ok := saved.Added[id]
	if !ok {
		return false
	}
	t, err := time.Parse("2006-01-02", d)
	return err == nil && now.Sub(t) < newPlayerDays*24*time.Hour
}

var (
	clubPlayersMu    sync.Mutex
	clubPlayersCache clubPlayersSaved
	clubPlayersMtime time.Time
	clubPlayersSize  int64
	clubPlayersPath  string
)

// clubPlayersRead is the saved list, read again only when the file changes. Never raises.
func clubPlayersRead() clubPlayersSaved {
	clubPlayersMu.Lock()
	defer clubPlayersMu.Unlock()
	p := clubPlayersFile()
	info, err := os.Stat(p)
	if err != nil {
		clubPlayersCache, clubPlayersMtime, clubPlayersPath = clubPlayersSaved{}, time.Time{}, p
		return clubPlayersCache
	}
	// Size too: two saves in one clock tick (a refresh straight after another) share a time.
	if p == clubPlayersPath && info.ModTime().Equal(clubPlayersMtime) && info.Size() == clubPlayersSize {
		return clubPlayersCache
	}
	var saved clubPlayersSaved
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &saved) == nil {
		clubPlayersCache = saved
	} else {
		clubPlayersCache = clubPlayersSaved{}
	}
	clubPlayersMtime, clubPlayersSize, clubPlayersPath = info.ModTime(), info.Size(), p
	return clubPlayersCache
}

// ClubPlayers is the club's list, if it's been fetched for the club in the settings (a
// list from another club would put our photos on their players).
func ClubPlayers() []pcPlayer {
	saved := clubPlayersRead()
	if club := trim(gs(LoadState(), "home_club_id", "")); club == "" || saved.Club != club {
		return nil
	}
	return saved.Players
}

// FetchClubPlayers asks PlayCricket for every player at the club and saves the list.
func FetchClubPlayers() (int, error) {
	st := LoadState()
	key, club := trim(gs(st, "playcricket_api_key", "")), trim(gs(st, "home_club_id", ""))
	if key == "" || club == "" {
		return 0, fmt.Errorf("add the PlayCricket API key and the club's PlayCricket ID in Setup first")
	}
	data, err := pcGetJSON(fmt.Sprintf("https://play-cricket.com/api/v2/sites/%s/players?api_token=%s", club, key), 30*time.Second)
	if err != nil {
		return 0, fmt.Errorf("PlayCricket: %v", err)
	}
	seen := map[string]bool{}
	var players []pcPlayer
	for _, x := range gl(data, "players") {
		p, _ := x.(map[string]any)
		id, name := trim(anyStr(p, "member_id", "")), strings.Join(strings.Fields(gs(p, "name", "")), " ")
		if id == "" || !isDigits(id) || strings.Trim(id, "0") == "" || name == "" || seen[id] {
			continue
		}
		seen[id] = true
		players = append(players, pcPlayer{ID: id, Name: name})
	}
	if len(players) == 0 {
		return 0, fmt.Errorf("PlayCricket sent no players for club %s — is that the club's PlayCricket ID?", club)
	}
	sort.SliceStable(players, func(i, j int) bool {
		return strings.ToLower(players[i].Name) < strings.ToLower(players[j].Name)
	})
	// Who's new: anyone not on this club's last list. The first list has nothing to
	// compare with, so nobody on it is new; a player keeps the date they first appeared.
	now := time.Now()
	today := now.Format("2006-01-02")
	prev := clubPlayersRead()
	added := map[string]string{}
	var fresh []string
	if prev.Club == club && len(prev.Players) > 0 {
		was := map[string]bool{}
		for _, p := range prev.Players {
			was[p.ID] = true
		}
		for _, p := range players {
			switch {
			case !was[p.ID]:
				added[p.ID] = today
				fresh = append(fresh, p.Name)
			case clubPlayersNew(prev, p.ID, now):
				added[p.ID] = prev.Added[p.ID]
			}
		}
	}
	b, err := json.MarshalIndent(clubPlayersSaved{Club: club, Fetched: today, Players: players, Added: added}, "", " ")
	if err != nil {
		return 0, err
	}
	if err := writeFileAtomic(clubPlayersFile(), b); err != nil {
		return 0, err
	}
	if len(fresh) > 0 {
		s := "s"
		if len(fresh) == 1 {
			s = ""
		}
		shown := fresh
		if len(shown) > 8 {
			shown = append(append([]string{}, shown[:8]...), fmt.Sprintf("and %d more", len(fresh)-8))
		}
		say("  New on PlayCricket: %d player%s (%s). Add their photo and sponsor on the Players tab.",
			len(fresh), s, strings.Join(shown, ", "))
	}
	return len(players), nil
}

// RefreshClubPlayers fetches the club's list in the background at every server start (so
// every match day) and every "Fetch today's match", so a new player turns up the same day
// without anyone pressing Update. Quiet without a key or club ID; a failed fetch keeps the
// list it had.
func RefreshClubPlayers() {
	st := LoadState()
	if trim(gs(st, "playcricket_api_key", "")) == "" || trim(gs(st, "home_club_id", "")) == "" {
		return
	}
	safeGo("club players", func() {
		if _, err := FetchClubPlayers(); err != nil {
			say("  Club players: %v", err)
		}
	})
}

// clubPlayersStale: never fetched, or over a week old (new members join all season).
func clubPlayersStale() bool {
	saved := clubPlayersRead()
	if saved.Club != trim(gs(LoadState(), "home_club_id", "")) {
		return true
	}
	t, err := time.Parse("2006-01-02", saved.Fetched)
	return err != nil || time.Since(t) > 7*24*time.Hour
}

var lineupsAskedAt time.Time // the last background fetch of today's teams whoIs started

// todaysPlayers are both of today's XIs from PlayCricket, if they've been fetched. Never
// fetches itself (it's asked for every new face on the scorebar): it starts a fetch in the
// background, at most once a minute, for the next time.
func todaysPlayers() []pcPlayer {
	st := LoadState()
	mid := trim(gs(st, "pc_match_id", ""))
	lineupsMu.Lock()
	var out []pcPlayer
	if lineupsKey == "" || lineupsKey == mid {
		for _, side := range []string{"home", "away"} {
			for _, x := range gl(gm(lineupsOut, side), "players") {
				if p, ok := x.(M); ok {
					if n := trim(gs(p, "name", "")); n != "" {
						out = append(out, pcPlayer{ID: trim(anyStr(p, "id", "")), Name: n})
					}
				}
			}
		}
	}
	fetch := len(out) == 0 && mid != "" && trim(gs(st, "playcricket_api_key", "")) != "" &&
		time.Since(lineupsAskedAt) > time.Minute
	if fetch {
		lineupsAskedAt = time.Now()
	}
	lineupsMu.Unlock()
	if fetch {
		safeGo("today's teams", func() { TodaysLineups() })
	}
	return out
}

// pickPlayer is the one player on list a name can be: the whole name; else the first
// initial and surname, if only one player has them; else (surname true) the surname, if
// only one player has it. ok is false when it's nobody, or could be more than one.
func pickPlayer(list []pcPlayer, name string, surname bool) (pcPlayer, bool) {
	want := nameKeys(name)
	if want.full == "" {
		return pcPlayer{}, false
	}
	one := func(match func(k keys) bool) (pcPlayer, bool, bool) {
		var hit pcPlayer
		n := 0
		for _, p := range list {
			if match(nameKeys(p.Name)) {
				if n == 1 && p.ID != "" && p.ID == hit.ID {
					continue // listed twice (a team sheet's 12th man)
				}
				hit, n = p, n+1
			}
		}
		return hit, n == 1, n > 1
	}
	if p, ok, many := one(func(k keys) bool { return k.full == want.full }); ok || many {
		return p, ok
	}
	// "M Nicholls" is an initial and a surname; "Nicholls" alone is only a surname.
	if want.initsur != want.surname {
		if p, ok, many := one(func(k keys) bool { return k.initsur == want.initsur }); ok || many {
			return p, ok
		}
		return pcPlayer{}, false
	}
	if surname {
		if p, ok, _ := one(func(k keys) bool { return k.surname == want.surname }); ok {
			return p, true
		}
	}
	return pcPlayer{}, false
}

// juniorFullKey is the person behind a junior match's label ("Patrick E"): the name key
// the label was made from, if it was made from a whole name. Highlight cards ask for a
// junior's photo by the label they were shown.
func juniorFullKey(label string) string {
	juniorMu.Lock()
	defer juniorMu.Unlock()
	if !jBook.loaded {
		return ""
	}
	for k, l := range jBook.Labels {
		if l == label && strings.HasPrefix(k, "full:") {
			return strings.TrimPrefix(k, "full:")
		}
	}
	return ""
}

// whoIs is the PlayCricket player a scorebar name (and shirt number) means: their ID and
// full name, or "" and the best name there is when nobody can say. Everything that shows
// a player's photo, sponsor or season figures asks it.
func whoIs(name, num string) (id, full string) {
	resolved, _ := resolvePlayer(name, num)
	if juniorMode(LoadState()) {
		if k := juniorFullKey(trim(name)); k != "" {
			for _, list := range [][]pcPlayer{todaysPlayers(), ClubPlayers()} {
				for _, p := range list {
					if nameKeys(p.Name).full == k {
						return p.ID, p.Name
					}
				}
			}
		}
	}
	today := todaysPlayers()
	if p, ok := pickPlayer(today, resolved, true); ok && p.ID != "" {
		return p.ID, p.Name
	}
	// Then the whole club: a bare surname only while today's teams aren't known (once they
	// are, a surname that isn't in them is the opposition's, or a late change).
	if p, ok := pickPlayer(ClubPlayers(), resolved, len(today) == 0); ok {
		return p.ID, p.Name
	}
	return "", resolved
}

// pictureByID is the file in files named by a player's ID ("12345.png"), or "".
func pictureByID(files []string, id string) string {
	if id == "" {
		return ""
	}
	for _, f := range files {
		if i := strings.LastIndex(f, "."); i > 0 && f[:i] == id {
			return f
		}
	}
	return ""
}

// playerIDForUpload is the ID to save a picture under when it's given a player's name
// ("John Walker.jpg" chosen in bulk): only a name that can be one club player.
func playerIDForUpload(name string) string {
	if isDigits(trim(name)) {
		return trim(name)
	}
	if p, ok := pickPlayer(ClubPlayers(), name, false); ok {
		return p.ID
	}
	return ""
}

// LinkPlayerPictures renames the pictures of kind still named by a player's name to the
// player's ID, where the name can be only one club player and the player has none by ID
// yet. Returns how many were renamed and the names that couldn't be matched.
func LinkPlayerPictures(kind string) (int, []string, error) {
	if kind != "headshots" && kind != "player_sponsors" && kind != "player_cutouts" {
		return 0, nil, fmt.Errorf("only player photos and player sponsors are linked to players")
	}
	players := ClubPlayers()
	if len(players) == 0 {
		return 0, nil, fmt.Errorf("get the club's players from PlayCricket first")
	}
	k, _ := libraryKindFor(kind)
	dir := k.dir(LoadState())
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil, nil
	}
	taken := map[string]bool{}
	for _, e := range entries {
		if stem, _, ok := hasExt(e.Name(), k.exts); ok && isDigits(stem) {
			taken[stem] = true
		}
	}
	n := 0
	var left []string
	for _, e := range entries {
		stem, ext, ok := hasExt(e.Name(), k.exts)
		if e.IsDir() || !ok || isDigits(stem) {
			continue
		}
		p, ok := pickPlayer(players, stem, false)
		if !ok || taken[p.ID] {
			left = append(left, stem)
			continue
		}
		if os.Rename(filepath.Join(dir, e.Name()), filepath.Join(dir, p.ID+"."+ext)) == nil {
			taken[p.ID] = true
			n++
		}
	}
	return n, left, nil
}
