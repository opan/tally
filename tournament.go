package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Turnamen internal (RFC-009). A tournament has categories; a category has
// players, each with a level for this tournament, and teams. A pair is a team
// of two playing one partai, so one model covers both. PR 1 is the setup and
// the team draw; pools, ties and the knockout come after.

const (
	maxTournamentName  = 60
	maxTournamentVenue = 80
	maxTournamentNote  = 1000
	maxCategories      = 10
	maxCategoryName    = 40
	maxTeams           = 64
	maxTeamName        = 40
	maxTeamSize        = 10
	maxPools           = 8
	maxPoolName        = 20
	maxLevel           = 10
	maxQuotaLevels     = 6
	maxCategoryPlayers = maxTeams * maxTeamSize
)

// Category stages.
const (
	StageSetup    = "setup"
	StagePools    = "pools"
	StageKnockout = "knockout"
	StageDone     = "done"
)

type Tournament struct {
	ID        string
	TallyID   string
	Name      string
	StartsOn  time.Time
	EndsOn    time.Time
	Venue     string
	Note      string
	CreatedAt time.Time
}

// QuotaLevel is how many players of one level each team gets in the draw.
type QuotaLevel struct {
	Level string `json:"level"`
	N     int    `json:"n"`
}

type TCategory struct {
	ID           string
	TournamentID string
	Position     int
	Name         string
	TeamSize     int // 2 = pairs
	Partai       int // per tie: 1 for pairs
	Quota        []QuotaLevel
	Pools        []string
	Advance      int
	AllPartai    bool
	Kind         string
	Stage        string
	DrawnAt      *time.Time
	TeamsFixed   *time.Time
}

// Pairs reports whether the category is pairs (teams of two, one partai).
func (c TCategory) Pairs() bool { return c.TeamSize == 2 && c.Partai == 1 }

// Fixed reports whether the teams can't change any more.
func (c TCategory) Fixed() bool { return c.TeamsFixed != nil }

// QuotaTotal is how many players one team gets from the quota.
func (c TCategory) QuotaTotal() int {
	n := 0
	for _, q := range c.Quota {
		n += q.N
	}
	return n
}

// QuotaString writes the quota the way the form takes it: "A 1, B 3, C 2".
func (c TCategory) QuotaString() string { return quotaString(c.Quota) }

func quotaString(q []QuotaLevel) string {
	var parts []string
	for _, l := range q {
		parts = append(parts, l.Level+" "+strconv.Itoa(l.N))
	}
	return strings.Join(parts, ", ")
}

// QuotaLevels lists the quota's levels in order.
func (c TCategory) QuotaLevels() []string {
	var out []string
	for _, q := range c.Quota {
		out = append(out, q.Level)
	}
	return out
}

// PoolName names pool i, or "" when there's only one.
func (c TCategory) PoolName(i int) string {
	if i < 0 || i >= len(c.Pools) {
		return ""
	}
	return c.Pools[i]
}

type TTeam struct {
	ID        string
	Position  int
	Name      string
	Pool      int
	CaptainID string
	Players   []TPlayer // filled by the store, by level order then name
	Display   string    // filled by the handler: Label in the page's language
}

// TPlayer is one player of a category.
type TPlayer struct {
	ParticipantID string
	Name          string
	Level         string
	TeamID        string
	DrawOrder     int // 0 = not drawn
}

// cleanLevel-like tidy for a tournament level: trimmed, single spaces, upper case.
func cleanTLevel(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

// parseQuota reads "A 1, B 3, C 2" (or "A1 B3 C2", "A:1; B:3"). Empty is no quota.
func parseQuota(s string) ([]QuotaLevel, error) {
	s = strings.NewReplacer(";", ",", ":", " ", "\n", ",").Replace(strings.TrimSpace(s))
	if s == "" {
		return nil, nil
	}
	var out []QuotaLevel
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		var level, num string
		switch len(f) {
		case 1: // "A1"
			i := strings.IndexAny(f[0], "0123456789")
			if i <= 0 {
				return nil, fmt.Errorf("quota: %q", part)
			}
			level, num = f[0][:i], f[0][i:]
		case 2:
			level, num = f[0], f[1]
		default:
			return nil, fmt.Errorf("quota: %q", part)
		}
		n, err := strconv.Atoi(num)
		level = cleanTLevel(level)
		if err != nil || n < 1 || n > maxTeamSize || level == "" || utf8.RuneCountInString(level) > maxLevel || seen[level] {
			return nil, fmt.Errorf("quota: %q", part)
		}
		seen[level] = true
		out = append(out, QuotaLevel{Level: level, N: n})
	}
	if len(out) > maxQuotaLevels {
		return nil, fmt.Errorf("quota: too many levels")
	}
	return out, nil
}

// parsePools reads pool names, one per line or comma separated. Empty is one
// pool; a number n makes n pools named "Grup A", "Grup B", ...
func parsePools(s, prefix string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		if n < 1 || n > maxPools {
			return nil, false
		}
		var out []string
		for i := range n {
			out = append(out, prefix+" "+string(rune('A'+i)))
		}
		return out, true
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" {
			continue
		}
		k := strings.ToLower(p)
		if utf8.RuneCountInString(p) > maxPoolName || seen[k] {
			return nil, false
		}
		seen[k] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return []string{prefix + " A"}, true
	}
	return out, len(out) <= maxPools
}

// quotaProblem is one level whose numbers don't add up for the draw.
type quotaProblem struct {
	Level      string
	Have, Need int
}

// checkQuota compares the players of each level with what the teams need.
// Players whose level isn't in the quota are a problem too (Need 0).
func checkQuota(quota []QuotaLevel, teams int, players []TPlayer) []quotaProblem {
	have := map[string]int{}
	for _, p := range players {
		have[p.Level]++
	}
	var out []quotaProblem
	for _, q := range quota {
		if need := q.N * teams; have[q.Level] != need {
			out = append(out, quotaProblem{q.Level, have[q.Level], need})
		}
		delete(have, q.Level)
	}
	var rest []string
	for l := range have {
		rest = append(rest, l)
	}
	slices.Sort(rest)
	for _, l := range rest {
		out = append(out, quotaProblem{l, have[l], 0})
	}
	return out
}

// drawAssignment is where the draw put one player, and when the reveal shows it.
type drawAssignment struct {
	ParticipantID string
	TeamID        string
	Order         int // 1-based
}

// drawTeams spreads each level's players over the teams at random, q.N per
// team, level by level in the quota's order. The reveal order is level by
// level, team by team. checkQuota must pass first.
func drawTeams(quota []QuotaLevel, teams []TTeam, players []TPlayer, rng *rand.Rand) []drawAssignment {
	byLevel := map[string][]TPlayer{}
	for _, p := range players {
		byLevel[p.Level] = append(byLevel[p.Level], p)
	}
	var out []drawAssignment
	for _, q := range quota {
		ps := slices.Clone(byLevel[q.Level])
		slices.SortFunc(ps, func(a, b TPlayer) int { return strings.Compare(a.ParticipantID, b.ParticipantID) }) // the same input, whatever the store's order
		rng.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
		for k := 0; k < q.N; k++ {
			for t := range teams {
				i := t*q.N + k
				if i >= len(ps) {
					continue
				}
				out = append(out, drawAssignment{ParticipantID: ps[i].ParticipantID, TeamID: teams[t].ID, Order: len(out) + 1})
			}
		}
	}
	return out
}

// Label is a team's name, or its players' names for a pair with no name.
func (t TTeam) Label(fallback string) string {
	if t.Name != "" {
		return t.Name
	}
	var names []string
	for _, p := range t.Players {
		names = append(names, p.Name)
	}
	if len(names) > 0 && len(names) <= 2 { // a pair: its players; a bigger team: "Tim 3"
		return strings.Join(names, " / ")
	}
	return fallback
}

// Levels writes the team's levels, e.g. "A B B B C C".
func (t TTeam) Levels() string {
	var ls []string
	for _, p := range t.Players {
		if p.Level != "" {
			ls = append(ls, p.Level)
		}
	}
	return strings.Join(ls, " ")
}
