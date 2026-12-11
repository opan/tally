package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Penghargaan (RFC-011): awards a season gives from its own data, no voting.
// Each award ranks the season's players by a count, then by tie-breaks in
// order; players level on every key share a place. Only places 1 to 3 are
// kept.

const (
	AwardMostWins    = "most_wins"
	AwardMostPresent = "most_present"
	AwardMostPlayed  = "most_played"
	AwardBestRate    = "best_rate"
	AwardBestPair    = "best_pair"
	AwardBestDay     = "best_day"

	maxAwardRows = 50 // rows kept per award; joint places can go past three
)

// awardDef describes one award. Keys[0] is the count; the rest are the
// tie-breaks, in order. Higher says, per key, whether more is better.
type awardDef struct {
	Key    string
	Higher []bool
	TB     []string // i18n keys naming each tie-break (for Keys[1:])
	Fits   func(b *Leaderboard) bool
}

func fitsAll(*Leaderboard) bool       { return true }
func fitsMatches(b *Leaderboard) bool { return !b.Preset().IsCounter() }
func fitsDoubles(b *Leaderboard) bool { return !b.Preset().IsCounter() && b.SideSize() == 2 }

var awardDefs = []awardDef{
	{Key: AwardMostWins, Higher: []bool{true, false, true}, TB: []string{"award.tb_fewer_plays", "award.tb_more_points"}, Fits: fitsMatches},
	{Key: AwardMostPresent, Higher: []bool{true, true, true}, TB: []string{"award.tb_more_plays", "award.tb_more_points"}, Fits: fitsAll},
	{Key: AwardMostPlayed, Higher: []bool{true, true, true}, TB: []string{"award.tb_more_wins", "award.tb_more_points"}, Fits: fitsMatches},
	{Key: AwardBestRate, Higher: []bool{true, true, true}, TB: []string{"award.tb_more_plays", "award.tb_more_points"}, Fits: fitsMatches},
	{Key: AwardBestPair, Higher: []bool{true, false, true}, TB: []string{"award.tb_fewer_together", "award.tb_more_points_together"}, Fits: fitsDoubles},
	{Key: AwardBestDay, Higher: []bool{true, true, false}, TB: []string{"award.tb_more_points", "award.tb_earlier_day"}, Fits: fitsAll},
}

func awardDefByKey(key string) (awardDef, bool) {
	for _, d := range awardDefs {
		if d.Key == key {
			return d, true
		}
	}
	return awardDef{}, false
}

// boardAwards are the awards that fit a leaderboard, in display order.
func boardAwards(b *Leaderboard) []awardDef {
	var out []awardDef
	for _, d := range awardDefs {
		if d.Fits(b) {
			out = append(out, d)
		}
	}
	return out
}

// AwardEntry is one ranked player (or pair) of an award.
type AwardEntry struct {
	Place     int
	PlayerID  string
	PartnerID string    // best pair only
	Keys      []float64 // the count, then the tie-break values
	Day       time.Time // best day only
}

// awardPlay is one play of a player: a match side or a points-only entry.
type awardPlay struct {
	Player string
	Round  string
	Win    bool
}

// awardPairPlay is one doubles side: its two players and how it went.
type awardPairPlay struct {
	A, B   string
	Win    bool
	Points int
}

// seasonAwardData is what the awards are counted from.
type seasonAwardData struct {
	Names     map[string]string          // every player who appears
	Points    map[string]int             // season points (the leaderboard's)
	Plays     []awardPlay                // finished matches and points-only plays
	Present   map[string]map[string]bool // player → play days present (ticked, or with points)
	DayPoints map[string]map[string]int  // player → play day → points that day
	RoundDate map[string]time.Time
	Pairs     []awardPairPlay
}

// countAward ranks the season for one award.
func countAward(def awardDef, d *seasonAwardData) []AwardEntry {
	plays, wins := map[string]int{}, map[string]int{}
	for _, p := range d.Plays {
		plays[p.Player]++
		if p.Win {
			wins[p.Player]++
		}
	}
	pts := func(id string) float64 { return float64(d.Points[id]) }
	var c []AwardEntry
	switch def.Key {
	case AwardMostWins:
		for id, w := range wins {
			c = append(c, AwardEntry{PlayerID: id, Keys: []float64{float64(w), float64(plays[id]), pts(id)}})
		}
	case AwardMostPresent:
		for id, days := range d.Present {
			c = append(c, AwardEntry{PlayerID: id, Keys: []float64{float64(len(days)), float64(plays[id]), pts(id)}})
		}
	case AwardMostPlayed:
		for id, n := range plays {
			c = append(c, AwardEntry{PlayerID: id, Keys: []float64{float64(n), float64(wins[id]), pts(id)}})
		}
	case AwardBestRate:
		most := 0
		for _, n := range plays {
			most = max(most, n)
		}
		least := (most + 1) / 2 // at least half the plays of the busiest player
		for id, n := range plays {
			if n >= least && wins[id] > 0 {
				c = append(c, AwardEntry{PlayerID: id, Keys: []float64{float64(wins[id]) / float64(n), float64(n), pts(id)}})
			}
		}
	case AwardBestPair:
		type tally struct{ wins, n, pts int }
		pairs := map[[2]string]*tally{}
		for _, p := range d.Pairs {
			a, b := p.A, p.B
			if a > b {
				a, b = b, a
			}
			t := pairs[[2]string{a, b}]
			if t == nil {
				t = &tally{}
				pairs[[2]string{a, b}] = t
			}
			t.n++
			t.pts += p.Points
			if p.Win {
				t.wins++
			}
		}
		for k, t := range pairs {
			c = append(c, AwardEntry{PlayerID: k[0], PartnerID: k[1], Keys: []float64{float64(t.wins), float64(t.n), float64(t.pts)}})
		}
	case AwardBestDay:
		for id, days := range d.DayPoints {
			best, bestRound := math.MinInt, ""
			for rid, n := range days {
				if n > best || (n == best && d.RoundDate[rid].Before(d.RoundDate[bestRound])) {
					best, bestRound = n, rid
				}
			}
			day := d.RoundDate[bestRound]
			c = append(c, AwardEntry{PlayerID: id, Day: day, Keys: []float64{float64(best), pts(id), float64(day.Unix() / 86400)}})
		}
	}
	return rankAward(def, c, d.Names)
}

// rankAward sorts the candidates, gives joint places to rows level on every
// key, and keeps places 1 to 3. A count of zero or less never places.
func rankAward(def awardDef, c []AwardEntry, names map[string]string) []AwardEntry {
	c = slices.DeleteFunc(c, func(e AwardEntry) bool { return e.Keys[0] <= 0 })
	label := func(e AwardEntry) string { return strings.ToLower(names[e.PlayerID] + " " + names[e.PartnerID]) }
	slices.SortFunc(c, func(a, b AwardEntry) int {
		if n := compareKeys(def, a.Keys, b.Keys); n != 0 {
			return n
		}
		return strings.Compare(label(a), label(b)) // same place: by name, for a steady order
	})
	var out []AwardEntry
	for i := range c {
		c[i].Place = i + 1
		if i > 0 && compareKeys(def, c[i-1].Keys, c[i].Keys) == 0 {
			c[i].Place = c[i-1].Place
		}
		if c[i].Place > 3 || len(out) == maxAwardRows {
			break
		}
		out = append(out, c[i])
	}
	return out
}

// compareKeys orders a before b (negative) when a ranks higher.
func compareKeys(def awardDef, a, b []float64) int {
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		better := a[i] > b[i]
		if !def.Higher[i] {
			better = !better
		}
		if better {
			return -1
		}
		return 1
	}
	return 0
}

// tieBreak is the index of the first key that tells two rows apart, or 0
// when their counts already differ (or they're level on everything).
func tieBreak(a, b []float64) int {
	if a[0] != b[0] {
		return 0
	}
	for i := 1; i < len(a); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return 0
}
