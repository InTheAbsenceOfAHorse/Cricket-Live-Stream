package server

// NV Play's match file (.cri): the scorer's own complete record of a match, which NV Play
// saves on the scorer's computer at the end of every over (<match guid>_<yyyymmdd_hhmmss>.cri,
// the newest one the fullest). It's gzip around one XML document, .NET's DataContract
// serialiser's: every ball with its batter and bowler by player, the runs off the bat, the
// extras, the dismissal and its fielders, and every player with their PlayCricket ID
// (SourceSystemId). The match itself carries its PlayCricket match ID too, so a file finds
// its match with nobody saying which it is.
//
// Measured on a real file (Old Buckenham v Garboldisham, 2026-06-27): rebuilt from the
// balls, both totals, every batter's runs, balls, fours and sixes and all ten dismissals
// match PlayCricket's scorecard. ScoringFlags: 2 wide, 4 no-ball, 8 leg byes, 16 byes,
// 32 boundary, 128 a ball that doesn't count (the innings had 301 deliveries without it in
// 300); 1 marks any extra. WicketTypeId: 1 caught, 2 bowled, 3 run out, 4 lbw. Values left
// at their default (0, false) are left out of the XML altogether.
//
// Files reach the app two ways: uploaded on the report card (saved in match-files/ as
// <PlayCricket match id>.cri), or found in NV Play's folder when the setting names one.

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cricketstream/internal/matchgraphics"
)

type xCRIOver struct {
	OverId    string `xml:"OverId"`
	OverNo    int    `xml:"OverNo"`
	InningsNo int    `xml:"InningsNo"`
}

type xCRIBall struct {
	BallNo       int      `xml:"BallNo"`
	BatsmanId    string   `xml:"BatsmanId"`
	BowlerId     string   `xml:"BowlerId"`
	Runs         int      `xml:"Runs"`
	ExtraRuns    int      `xml:"ExtraRuns"`
	ScoringFlags int      `xml:"ScoringFlags"`
	CalcRuns     int      `xml:"CalcRuns"`
	CalcWickets  int      `xml:"CalcWickets"`
	OverId       string   `xml:"OverId"`
	Over         xCRIOver `xml:"Over"`
	Wickets      []struct {
		PlayerId     string `xml:"PlayerId"`
		WicketTypeId int    `xml:"WicketTypeId"`
	} `xml:"Wickets>Wicket"`
}

type xCRI struct {
	SourceSystemId string `xml:"SourceSystemId"`
	Innings        []struct {
		InningsNo     int        `xml:"InningsNo"`
		BattingTeamId string     `xml:"BattingTeamId"`
		Overs         []xCRIOver `xml:"Overs>Over"`
		Balls         []xCRIBall `xml:"Balls>Ball"`
	} `xml:"Innings>Inning"`
	Players []struct {
		PlayerId string `xml:"PlayerId"`
		TeamId   string `xml:"TeamId"`
		Player   struct {
			Name           string `xml:"Name"`
			SourceSystemId string `xml:"SourceSystemId"`
		} `xml:"Player"`
	} `xml:"MatchTeamPlayers>MatchTeamPlayer"`
	Team1, Team2 struct {
		TeamId string `xml:"TeamId"`
		Name   string `xml:"Name"`
		Club   struct {
			Name           string `xml:"Name"`
			SourceSystemId string `xml:"SourceSystemId"`
		} `xml:"Club"`
	}
}

// CRIMatch is what the report uses from a match file.
type CRIMatch struct {
	PCMatchID string
	Teams     map[int]string // innings number -> batting club
	Balls     []flowBall
	Players   map[string]string // name -> PlayCricket ID
}

const (
	criWide     = 2
	criNoBall   = 4
	criBoundary = 32
	criDead     = 128
)

// ParseCRI reads a match file's bytes (gzip, or the XML itself).
func ParseCRI(data []byte) (*CRIMatch, error) {
	var r io.Reader = bytes.NewReader(data)
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = io.LimitReader(gz, 64<<20) // a whole match is about 1 MB
	}
	var x xCRI
	if err := xml.NewDecoder(r).Decode(&x); err != nil {
		return nil, fmt.Errorf("that isn't an NV Play match file: %v", err)
	}
	m := &CRIMatch{PCMatchID: trim(x.SourceSystemId), Teams: map[int]string{}, Players: map[string]string{}}
	if m.PCMatchID == "" || !isDigits(m.PCMatchID) {
		return nil, fmt.Errorf("this match file isn't linked to a PlayCricket match")
	}
	names := map[string]string{}
	for _, p := range x.Players {
		n := strings.Join(strings.Fields(p.Player.Name), " ")
		names[p.PlayerId] = n
		if id := trim(p.Player.SourceSystemId); n != "" && isDigits(id) {
			m.Players[n] = id
		}
	}
	clubs := map[string]string{}
	for _, t := range []struct {
		id, club, team string
	}{{x.Team1.TeamId, x.Team1.Club.Name, x.Team1.Name}, {x.Team2.TeamId, x.Team2.Club.Name, x.Team2.Name}} {
		name := t.club
		if name == "" {
			name = t.team
		}
		clubs[t.id] = matchgraphics.ShortClub(name)
	}
	for i, inn := range x.Innings {
		no := inn.InningsNo
		if no == 0 {
			no = i + 1
		}
		m.Teams[no] = clubs[inn.BattingTeamId]
		overNo := map[string]int{}
		for _, o := range inn.Overs {
			if o.OverId != "" && o.OverNo > 0 {
				overNo[o.OverId] = o.OverNo
			}
		}
		for _, b := range inn.Balls {
			if b.Over.OverId != "" && b.Over.OverNo > 0 {
				overNo[b.Over.OverId] = b.Over.OverNo
			}
		}
		type ordered struct {
			over int
			b    xCRIBall
		}
		var list []ordered
		for _, b := range inn.Balls {
			if n := overNo[b.OverId]; n > 0 {
				list = append(list, ordered{n, b})
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].over != list[j].over {
				return list[i].over < list[j].over
			}
			return list[i].b.BallNo < list[j].b.BallNo
		})
		// Overs are counted from the ones with balls in: NV Play can leave an empty over
		// record (one started and undone), and its numbers then run one ahead of the
		// scorebook's for the rest of the innings (seen in the real file: over 28 of 43).
		seq, last := 0, -1
		for _, o := range list {
			if o.over != last {
				seq, last = seq+1, o.over
			}
			b, f := o.b, o.b.ScoringFlags
			fb := flowBall{innings: no, over: seq - 1, ball: b.BallNo, bowler: names[b.BowlerId],
				runs: b.Runs + b.ExtraRuns, wicket: len(b.Wickets) > 0, legal: f&(criWide|criNoBall|criDead) == 0,
				cumRuns: b.CalcRuns, cumWkts: b.CalcWickets, batter: names[b.BatsmanId], batRuns: b.Runs,
				faced: f&(criWide|criDead) == 0}
			if f&criBoundary != 0 && (b.Runs == 4 || b.Runs == 6) {
				fb.outcome = fmt.Sprint(b.Runs)
			}
			m.Balls = append(m.Balls, fb)
		}
	}
	if len(m.Balls) == 0 {
		return nil, fmt.Errorf("this match file has no balls in it yet")
	}
	return m, nil
}

// matchFilesDir is where uploaded match files are kept, one per PlayCricket match.
func matchFilesDir() string { return filepath.Join(appDir, "match-files") }

// SaveCRI keeps an uploaded match file for its match, replacing an older one only with one
// that has at least as many balls (the scorer's last save is the fullest).
func SaveCRI(data []byte) (*CRIMatch, error) {
	m, err := ParseCRI(data)
	if err != nil {
		return nil, err
	}
	dir := matchFilesDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, m.PCMatchID+".cri")
	if old, err := os.ReadFile(p); err == nil {
		if prev, err := ParseCRI(old); err == nil && len(prev.Balls) > len(m.Balls) {
			return prev, fmt.Errorf("the app already has a later save of this match (%d balls, this one %d)", len(prev.Balls), len(m.Balls))
		}
	}
	if err := writeFileAtomic(p, data); err != nil {
		return nil, err
	}
	return m, nil
}

var (
	criCacheMu sync.Mutex
	criCache   = map[string]criCached{} // path -> what it held at that time
)

type criCached struct {
	mod   time.Time
	match *CRIMatch
}

// readCRIFile is a match file read once per change. nil when it can't be read.
func readCRIFile(p string, info fs.FileInfo) *CRIMatch {
	criCacheMu.Lock()
	c, ok := criCache[p]
	criCacheMu.Unlock()
	if ok && c.mod.Equal(info.ModTime()) {
		return c.match
	}
	var m *CRIMatch
	if data, err := os.ReadFile(p); err == nil {
		m, _ = ParseCRI(data)
	}
	criCacheMu.Lock()
	criCache[p] = criCached{info.ModTime(), m}
	criCacheMu.Unlock()
	return m
}

// findCRI is the fullest match file for a PlayCricket match: an uploaded one, or the newest
// save of it in NV Play's folder (nvplay_matches_folder, searched three folders deep, the
// 300 newest .cri files). nil when there's none. Never raises.
func findCRI(pcMatchID string) (found *CRIMatch) {
	defer func() {
		if recover() != nil {
			found = nil
		}
	}()
	if !isDigits(pcMatchID) {
		return nil
	}
	consider := func(m *CRIMatch) {
		if m != nil && m.PCMatchID == pcMatchID && (found == nil || len(m.Balls) > len(found.Balls)) {
			found = m
		}
	}
	p := filepath.Join(matchFilesDir(), pcMatchID+".cri")
	if info, err := os.Stat(p); err == nil {
		consider(readCRIFile(p, info))
	}
	folder := expandUser(trim(gs(LoadState(), "nvplay_matches_folder", "")))
	if folder == "" {
		return found
	}
	type file struct {
		path string
		info fs.FileInfo
	}
	var files []file
	root := filepath.Clean(folder)
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(root, path); rel != "." && strings.Count(rel, string(filepath.Separator)) >= 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".cri") {
			if info, err := d.Info(); err == nil {
				files = append(files, file{path, info})
			}
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].info.ModTime().After(files[j].info.ModTime()) })
	if len(files) > 300 {
		files = files[:300]
	}
	for _, f := range files {
		consider(readCRIFile(f.path, f.info))
	}
	return found
}
