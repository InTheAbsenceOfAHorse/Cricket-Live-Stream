package server

import (
	"fmt"
	"strings"
	"time"
)

// Which of today's matches this laptop follows. A club with a laptop at every match (two
// or more every Saturday, home and away) runs one copy of the app per match, each
// streaming its own: so each laptop is asked which match it's for, the answer is kept for
// the day in the state's `follow_match` ("2026-06-27:7435038"), and the side it followed
// (`follow_team`, "2nd XI") is offered first next time. With one match today there's
// nothing to ask.

// ourSideOf is the club's team label in a match ("1st XI") and whether it's at home.
func ourSideOf(m M, club string) (team string, home bool) {
	if anyStr(m, "home_club_id", "") == club {
		return gs(m, "home_team_name", ""), true
	}
	return gs(m, "away_team_name", ""), false
}

// TodaysMatchLabel is one of today's matches as the question lists it:
// "1st XI v Garboldisham CC (home, 1.30pm)".
func TodaysMatchLabel(m M, club string) string {
	team, home := ourSideOf(m, club)
	opp := gsOr(m, "away_club_name", gs(m, "away_team_name", ""))
	if !home {
		opp = gsOr(m, "home_club_name", gs(m, "home_team_name", ""))
	}
	where := "away"
	if home {
		where = "home"
		if g := trim(gs(m, "ground_name", "")); g != "" {
			where = "home, " + g
		}
	}
	if t := fixtureTime(gs(m, "match_time", "")); t != "" {
		where += ", " + t
	}
	return fmt.Sprintf("%s v %s (%s)", orStr(team, "Our side"), orStr(opp, "the opposition"), where)
}

// PickTodaysMatch is the match this laptop follows among today's (all the club's), and
// whether that's settled (chosen today, or the only one) rather than a best guess to offer
// first: the side this laptop followed last time, then the old rules (social media mode:
// an away match; streaming: a home one, the ground filter's if several); else the first.
func PickTodaysMatch(todays []M, club string, st M, social bool) (M, bool) {
	if len(todays) == 0 {
		return nil, false
	}
	if len(todays) == 1 {
		return todays[0], true
	}
	if day, id, ok := strings.Cut(gs(st, "follow_match", ""), ":"); ok && day == time.Now().Format("2006-01-02") {
		for _, m := range todays {
			if anyStr(m, "id", "") == id {
				return m, true
			}
		}
	}
	if side := strings.ToLower(trim(gs(st, "follow_team", ""))); side != "" {
		var same []M
		for _, m := range todays {
			if t, _ := ourSideOf(m, club); strings.ToLower(trim(t)) == side {
				same = append(same, m)
			}
		}
		if len(same) == 1 {
			return same[0], false
		}
	}
	var pick []M
	for _, wantHome := range []bool{!social, social} {
		for _, m := range todays {
			if _, home := ourSideOf(m, club); home == wantHome {
				pick = append(pick, m)
			}
		}
		if len(pick) > 0 {
			break
		}
	}
	if len(pick) == 0 {
		pick = todays
	}
	if filt := strings.ToLower(trim(gs(st, "ground_filter", ""))); filt != "" {
		for _, m := range pick {
			if strings.Contains(strings.ToLower(gs(m, "ground_name", "")), filt) {
				return m, false
			}
		}
	}
	return pick[0], false
}

// RememberTodaysMatch puts the choice in a state: today's match, and its side for next time.
func RememberTodaysMatch(st M, m M, club string) {
	st["follow_match"] = time.Now().Format("2006-01-02") + ":" + anyStr(m, "id", "")
	if team, _ := ourSideOf(m, club); trim(team) != "" {
		st["follow_team"] = team
	}
}

// todaysChoices is the list the panel offers: each of today's matches with its label.
func todaysChoices(todays []M, club string) []M {
	var out []M
	for _, m := range todays {
		out = append(out, M{"id": anyStr(m, "id", ""), "label": TodaysMatchLabel(m, club)})
	}
	return out
}
