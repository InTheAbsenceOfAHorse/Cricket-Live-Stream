package server

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// criBall is one delivery for a test match file.
type criBall struct {
	over, no      int
	bat, bowl     string // player ids
	runs, extra   int
	flags         int
	wicketOf      string
	wicketType    int
	cumRuns, cumW int
}

// makeCRI writes a match file the way NV Play does: gzip around DataContract XML, defaults
// left out, each over defined at its first ball and referred to after.
func makeCRI(t *testing.T, pcMatch string, overs [][]criBall, extraEmptyOver int) []byte {
	t.Helper()
	var b strings.Builder
	b.WriteString(`<Match z:Id="1" xmlns="http://schemas.datacontract.org/2004/07/Cricket.PetaModel" ` +
		`xmlns:i="http://www.w3.org/2001/XMLSchema-instance" xmlns:z="http://schemas.microsoft.com/2003/10/Serialization/">`)
	b.WriteString(`<Innings z:Id="2" z:Size="1"><Inning z:Id="3"><Balls z:Id="4">`)
	id := 10
	for oi, over := range overs {
		for bi, x := range over {
			id++
			fmt.Fprintf(&b, `<Ball z:Id="%d"><BallNo>%d</BallNo><BatsmanId>%s</BatsmanId><BowlerId>%s</BowlerId>`, id, x.no, x.bat, x.bowl)
			if x.cumRuns != 0 {
				fmt.Fprintf(&b, `<CalcRuns>%d</CalcRuns>`, x.cumRuns)
			}
			if x.cumW != 0 {
				fmt.Fprintf(&b, `<CalcWickets>%d</CalcWickets>`, x.cumW)
			}
			if x.extra != 0 {
				fmt.Fprintf(&b, `<ExtraRuns>%d</ExtraRuns>`, x.extra)
			}
			oid := fmt.Sprintf("over-%d", oi)
			if bi == 0 {
				fmt.Fprintf(&b, `<Over z:Id="o%d"><InningsNo>1</InningsNo><OverId>%s</OverId><OverNo>%d</OverNo></Over>`, oi, oid, x.over)
			} else {
				fmt.Fprintf(&b, `<Over z:Ref="o%d" i:nil="true"/>`, oi)
			}
			fmt.Fprintf(&b, `<OverId>%s</OverId>`, oid)
			if x.runs != 0 {
				fmt.Fprintf(&b, `<Runs>%d</Runs>`, x.runs)
			}
			if x.flags != 0 {
				fmt.Fprintf(&b, `<ScoringFlags>%d</ScoringFlags>`, x.flags)
			}
			if x.wicketOf != "" {
				fmt.Fprintf(&b, `<Wickets z:Id="w%d" z:Size="1"><Wicket z:Id="x%d"><PlayerId>%s</PlayerId><WicketTypeId>%d</WicketTypeId></Wicket></Wickets>`,
					id, id, x.wicketOf, x.wicketType)
			}
			b.WriteString(`</Ball>`)
		}
	}
	b.WriteString(`</Balls><BattingTeamId>team-a</BattingTeamId><InningsNo>1</InningsNo><Overs z:Id="5">`)
	if extraEmptyOver > 0 {
		fmt.Fprintf(&b, `<Over z:Id="e1"><InningsNo>1</InningsNo><OverId>empty</OverId><OverNo>%d</OverNo></Over>`, extraEmptyOver)
	}
	b.WriteString(`</Overs></Inning></Innings>`)
	b.WriteString(`<MatchTeamPlayers z:Id="6">`)
	for _, p := range [][3]string{{"p1", "Ann Opener", "1001"}, {"p2", "Bea Second", "1002"}, {"q1", "Cal Bowler", "2001"}} {
		fmt.Fprintf(&b, `<MatchTeamPlayer><Player><Name>%s</Name><PlayerId>%s</PlayerId><SourceSystemId>%s</SourceSystemId></Player>`+
			`<PlayerId>%s</PlayerId><TeamId>team-a</TeamId></MatchTeamPlayer>`, p[1], p[0], p[2], p[0])
	}
	b.WriteString(`</MatchTeamPlayers>`)
	fmt.Fprintf(&b, `<SourceSystemId>%s</SourceSystemId>`, pcMatch)
	b.WriteString(`<Team1><Club><Name>Home CC</Name><SourceSystemId>100</SourceSystemId></Club><Name>Home CC 1st XI</Name><TeamId>team-a</TeamId></Team1>`)
	b.WriteString(`<Team2><Club><Name>Rival CC, Shire</Name><SourceSystemId>200</SourceSystemId></Club><Name>Rival CC 1st XI</Name><TeamId>team-b</TeamId></Team2>`)
	b.WriteString(`</Match>`)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write([]byte(b.String()))
	w.Close()
	return z.Bytes()
}

// Three overs, the second numbered 3 after an empty over record: a wide, a no-ball hit for
// four, sixes, byes and a wicket.
func sampleCRI(t *testing.T) []byte {
	cum := 0
	ball := func(over, no int, bat string, runs, extra, flags int) criBall {
		cum += runs + extra
		return criBall{over: over, no: no, bat: bat, bowl: "q1", runs: runs, extra: extra, flags: flags, cumRuns: cum}
	}
	o1 := []criBall{ball(1, 1, "p1", 4, 0, 32), ball(1, 2, "p1", 0, 1, 3), ball(1, 3, "p1", 1, 0, 0),
		ball(1, 4, "p2", 0, 0, 0), ball(1, 5, "p2", 0, 0, 0), ball(1, 6, "p2", 0, 0, 0), ball(1, 7, "p2", 2, 0, 0)}
	o2 := []criBall{ball(3, 1, "p1", 6, 0, 32), ball(3, 2, "p1", 4, 2, 37), ball(3, 3, "p1", 6, 0, 32),
		ball(3, 4, "p1", 0, 2, 17), ball(3, 5, "p1", 1, 0, 0), ball(3, 6, "p2", 0, 0, 0), ball(3, 7, "p2", 0, 0, 0)}
	o2[6].wicketOf, o2[6].wicketType, o2[6].cumW = "p2", 2, 1
	var o3 []criBall
	for i := 1; i <= 6; i++ {
		b := ball(4, i, "p1", 6, 0, 32)
		b.cumW = 1
		o3 = append(o3, b)
	}
	return makeCRI(t, "7000001", [][]criBall{o1, o2, o3}, 2)
}

func TestParseCRI(t *testing.T) {
	m, err := ParseCRI(sampleCRI(t))
	if err != nil {
		t.Fatal(err)
	}
	if m.PCMatchID != "7000001" || m.Teams[1] != "Home CC" || m.Players["Ann Opener"] != "1001" {
		t.Fatalf("%+v", m)
	}
	var legal, faced, bat, total, fours, sixes, wkts int
	overs := map[int]bool{}
	for _, b := range m.Balls {
		overs[b.over] = true
		if b.legal {
			legal++
		}
		if b.faced && b.batter == "Ann Opener" {
			faced++
		}
		if b.batter == "Ann Opener" {
			bat += b.batRuns
		}
		total += b.runs
		switch b.outcome {
		case "4":
			fours++
		case "6":
			sixes++
		}
		if b.wicket {
			wkts++
		}
	}
	// The empty over record doesn't count: the overs are the 1st, 2nd and 3rd.
	eqv(t, overs, map[int]bool{0: true, 1: true, 2: true})
	// Ann: 4, a wide (not faced), 1; 6, a no-ball hit for 4, 6, two byes (faced), 1; six sixes.
	eqv(t, []int{legal, faced, bat, total, fours, sixes, wkts}, []int{18, 13, 58, 65, 2, 8, 1})
	if _, err := ParseCRI([]byte("<html>nope</html>")); err == nil {
		t.Error("not a match file")
	}
}

// The report reads who scored the runs from the match file, uploaded or in NV Play's folder.
func TestMatchFileFeedsTheReport(t *testing.T) {
	s := newTestServer(t, "")
	data := sampleCRI(t)
	r := s.raw("POST", "/report/matchfile", data, map[string]string{"Content-Type": "application/octet-stream"})
	d := r.json(t)
	if d["ok"] != true || d["match"] != "7000001" || d["balls"] != float64(20) {
		t.Fatalf("%v", d)
	}
	flow, source := matchFlow("7000001", nil, false)
	if source != "NV Play's match file" {
		t.Errorf("source %q", source)
	}
	lines := strings.Join(flow, "\n")
	for _, want := range []string{
		"Home CC's innings, ball by ball from NV Play's match file (overs 1-3):",
		"Biggest overs: 36 off the 3rd over (bowled by Cal Bowler; Ann Opener 36 off the bat); 21 off the 2nd over (bowled by Cal Bowler; Ann Opener 17 off the bat)",
		"Landmarks: Ann Opener reached 50 off 12 balls, in the 3rd over",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("missing %q in:\n%s", want, lines)
		}
	}
	// A shorter save of the same match doesn't replace the fuller one.
	short := makeCRI(t, "7000001", [][]criBall{{{over: 1, no: 1, bat: "p1", bowl: "q1", runs: 1, cumRuns: 1}}}, 0)
	if d := s.raw("POST", "/report/matchfile", short, map[string]string{"Content-Type": "application/octet-stream"}).json(t); d["ok"] != false {
		t.Errorf("a shorter save replaced it: %v", d)
	}
	// A junior match: the file's full names become the stream's labels.
	jf, _ := matchFlow("7000001", nil, true)
	if l := strings.Join(jf, "\n"); strings.Contains(l, "Opener") || strings.Contains(l, "Bowler") ||
		!strings.Contains(l, "bowled by Cal B; Ann O 36 off the bat") || !strings.Contains(l, "Ann O reached 50 off 12 balls") {
		t.Errorf("a junior report's names:\n%s", l)
	}

	// Found in NV Play's folder instead, the newest save winning.
	os.RemoveAll(matchFilesDir())
	folder := filepath.Join(t.TempDir(), "Cricket Matches", "2026")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "guid_20260627_150000.cri"), short, 0o644)
	if findCRI("7000001") != nil {
		t.Error("no folder set yet")
	}
	setState(t, M{"nvplay_matches_folder": filepath.Dir(folder)})
	os.WriteFile(filepath.Join(folder, "guid_20260627_191043.cri"), data, 0o644)
	if m := findCRI("7000001"); m == nil || len(m.Balls) != 20 {
		t.Errorf("the fullest save from the folder: %+v", m)
	}
	if findCRI("7999999") != nil {
		t.Error("another match")
	}
}

// Today's junior match: the report uses the very labels the stream showed, extra letters too.
func TestJuniorReportUsesTheStreamsLabels(t *testing.T) {
	s := newTestServer(t, "")
	setState(t, M{"pc_match_id": "7000001", "junior_mode": true})
	if CurrentMatchID() != "7000001" {
		t.Skipf("today's match id is %q", CurrentMatchID())
	}
	if _, err := SaveCRI(sampleCRI(t)); err != nil {
		t.Fatal(err)
	}
	juniorMu.Lock()
	juniorBookFor("7000001").Labels["full:"+nameKeys("Ann Opener").full] = "Ann Op" // a clash on the day
	juniorMu.Unlock()
	flow, _ := matchFlow("7000001", nil, true)
	if l := strings.Join(flow, "\n"); !strings.Contains(l, "Ann Op 36 off the bat") {
		t.Errorf("not the stream's label:\n%s", l)
	}
	// The panel asks first whether there's a file.
	_, d := s.getJSON("/report/matchfile")
	if d["has"] != true || d["match"] != "7000001" {
		t.Errorf("%v", d)
	}
	_, d = s.getJSON("/report/matchfile?match=7999999")
	if d["has"] != false {
		t.Errorf("%v", d)
	}
}
