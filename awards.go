package main

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Penghargaan (RFC-011): awards admins build from a season's data, no
// voting. An award counts one measure for every player (or doubles pair) in
// a season or on one play day, ranks by it (most or least), then by up to
// two tie-breaks; rows level on every key share a place. Places 1 to 10 are
// kept (RFC-015); the podium shows 1 to 3.

const (
	ScopeSeason = "season"
	ScopeDay    = "day"

	maxAwardRows      = 50 // rows kept per award; joint places can go past ten
	maxAwardPlace     = 10 // the breakdown's depth (RFC-015)
	maxPodiumPlace    = 3  // what the menu, poster and Ringkasan show
	maxAwardName      = 40
	maxAwardMinPlays  = 99
	maxAwardTieBreaks = 2
)

// awardMetric is one measure an award can count.
type awardMetric struct {
	Key        string
	Plays      bool // needs plays, so not on counter boards
	SeasonOnly bool // means nothing for one play day
	Pair       bool // ranks doubles pairs, not players
	TBOnly     bool // only as a tie-break
}

var awardMetrics = []awardMetric{
	{Key: "wins", Plays: true},
	{Key: "losses", Plays: true},
	{Key: "plays", Plays: true},
	{Key: "days", SeasonOnly: true},
	{Key: "points"},
	{Key: "win_rate", Plays: true},
	{Key: "avg_points", Plays: true},
	{Key: "best_day", SeasonOnly: true},
	{Key: "streak", Plays: true},
	{Key: "pair_wins", Plays: true, Pair: true},
	{Key: "pair_plays", Plays: true, Pair: true, TBOnly: true},
	{Key: "pair_points", Plays: true, Pair: true, TBOnly: true},
}

func awardMetricByKey(key string) (awardMetric, bool) {
	for _, m := range awardMetrics {
		if m.Key == key {
			return m, true
		}
	}
	return awardMetric{}, false
}

// fits reports whether the measure can be counted on the board for the scope.
func (m awardMetric) fits(b *Leaderboard, scope string) bool {
	counter := b.Preset().IsCounter()
	switch {
	case m.Plays && counter:
		return false
	case m.Pair && b.SideSize() != 2:
		return false
	case m.SeasonOnly && scope == ScopeDay:
		return false
	}
	return true
}

// TieBreak is one tie-break: a measure, and whether more of it ranks higher.
type TieBreak struct {
	Metric string
	More   bool
}

func (t TieBreak) String() string {
	if t.More {
		return "+" + t.Metric
	}
	return "-" + t.Metric
}

func parseTieBreak(s string) (TieBreak, bool) {
	if len(s) < 2 || (s[0] != '+' && s[0] != '-') {
		return TieBreak{}, false
	}
	if _, ok := awardMetricByKey(s[1:]); !ok {
		return TieBreak{}, false
	}
	return TieBreak{Metric: s[1:], More: s[0] == '+'}, true
}

// SeasonAward is one award an admin built for a leaderboard.
type SeasonAward struct {
	ID            string
	TallyID       string
	LeaderboardID string
	Name          string
	Scope         string // ScopeSeason or ScopeDay
	PeriodID      string // one season only; "" = every season
	RoundID       string // one play day only; "" = every play day
	Metric        string
	Most          bool
	MinPlays      int
	TieBreaks     []TieBreak
	DayKinds      []string // the day types it counts (RFC-012); Mabar only by default
	CreatedAt     time.Time
}

// countsKind says whether the award counts play days of type kind.
func (a *SeasonAward) countsKind(kind string) bool {
	if kind == "" {
		kind = DayMabar
	}
	if len(a.DayKinds) == 0 {
		return kind == DayMabar // not set: the default
	}
	return slices.Contains(a.DayKinds, kind)
}

// allKinds says whether the award counts every day type there is.
func (a *SeasonAward) allKinds() bool {
	for _, k := range dayKinds {
		if !a.countsKind(k) {
			return false
		}
	}
	return true
}

// Pair reports whether the award ranks doubles pairs.
func (a *SeasonAward) Pair() bool { m, _ := awardMetricByKey(a.Metric); return m.Pair }

// higher says, per key (the measure, then each tie-break), whether more is better.
func (a *SeasonAward) higher() []bool {
	h := []bool{a.Most}
	for _, t := range a.TieBreaks {
		h = append(h, t.More)
	}
	return h
}

func (a *SeasonAward) keys() []string {
	k := []string{a.Metric}
	for _, t := range a.TieBreaks {
		k = append(k, t.Metric)
	}
	return k
}

// Covers reports whether a season award counts in season p.
func (a *SeasonAward) Covers(p *Period) bool {
	return a.Scope == ScopeSeason && (a.PeriodID == "" || a.PeriodID == p.ID)
}

// check validates an award for its board and tidies it. It returns the i18n
// key of the first problem, or "".
func (a *SeasonAward) check(b *Leaderboard) string {
	a.Name = strings.Join(strings.Fields(a.Name), " ")
	if a.Name == "" || utf8.RuneCountInString(a.Name) > maxAwardName {
		return "err.award_name"
	}
	if a.Scope != ScopeSeason && a.Scope != ScopeDay {
		return "err.award_scope"
	}
	if a.Scope == ScopeSeason {
		a.RoundID = ""
	} else {
		a.PeriodID = ""
	}
	m, ok := awardMetricByKey(a.Metric)
	if !ok || m.TBOnly || !m.fits(b, a.Scope) {
		return "err.award_metric"
	}
	if b.Preset().IsCounter() {
		a.MinPlays = 0 // no plays to count
	}
	if a.MinPlays < 0 || a.MinPlays > maxAwardMinPlays {
		return "err.award_min"
	}
	if len(a.TieBreaks) > maxAwardTieBreaks {
		return "err.award_tiebreak"
	}
	if a.DayKinds == nil {
		a.DayKinds = []string{DayMabar} // not given: the default
	}
	var kinds []string
	for _, k := range dayKinds { // known types only, in list order, once each
		if slices.Contains(a.DayKinds, k) {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) == 0 {
		return "err.award_day_kinds"
	}
	a.DayKinds = kinds
	seen := map[string]bool{a.Metric: true}
	for _, t := range a.TieBreaks {
		tm, ok := awardMetricByKey(t.Metric)
		if !ok || seen[t.Metric] || !tm.fits(b, a.Scope) || tm.Pair != m.Pair || t.Metric == "pair_wins" {
			return "err.award_tiebreak"
		}
		seen[t.Metric] = true
	}
	return ""
}

// awardExample is one of the ready-made awards (Mulai dari contoh). Its
// name comes from the locales: award.ex_<key>.
type awardExample struct {
	Key       string
	Scope     string
	Metric    string
	Most      bool
	MinPlays  int
	TieBreaks []TieBreak
}

var awardExamples = []awardExample{
	{Key: "most_wins", Scope: ScopeSeason, Metric: "wins", Most: true, TieBreaks: []TieBreak{{"plays", false}, {"points", true}}},
	{Key: "most_present", Scope: ScopeSeason, Metric: "days", Most: true, TieBreaks: []TieBreak{{"plays", true}, {"points", true}}},
	{Key: "most_played", Scope: ScopeSeason, Metric: "plays", Most: true, TieBreaks: []TieBreak{{"wins", true}, {"points", true}}},
	{Key: "best_rate", Scope: ScopeSeason, Metric: "win_rate", Most: true, MinPlays: 5, TieBreaks: []TieBreak{{"plays", true}, {"points", true}}},
	{Key: "best_pair", Scope: ScopeSeason, Metric: "pair_wins", Most: true, TieBreaks: []TieBreak{{"pair_plays", false}, {"pair_points", true}}},
	{Key: "best_day", Scope: ScopeSeason, Metric: "best_day", Most: true, TieBreaks: []TieBreak{{"points", true}}},
	{Key: "day_king", Scope: ScopeDay, Metric: "wins", Most: true, TieBreaks: []TieBreak{{"plays", false}, {"points", true}}},
	{Key: "streak", Scope: ScopeSeason, Metric: "streak", Most: true, TieBreaks: []TieBreak{{"wins", true}}},
	{Key: "most_losses", Scope: ScopeSeason, Metric: "losses", Most: true, MinPlays: 3, TieBreaks: []TieBreak{{"plays", false}}},
}

// boardExamples are the examples whose measure fits the board, without
// the tie-breaks that don't (a counter board has no plays).
func boardExamples(b *Leaderboard) []awardExample {
	var out []awardExample
	for _, e := range awardExamples {
		var tbs []TieBreak
		for _, t := range e.TieBreaks {
			if m, ok := awardMetricByKey(t.Metric); ok && m.fits(b, e.Scope) {
				tbs = append(tbs, t)
			}
		}
		e.TieBreaks = tbs
		a := SeasonAward{Name: "x", Scope: e.Scope, Metric: e.Metric, Most: e.Most, MinPlays: e.MinPlays, TieBreaks: e.TieBreaks}
		if a.check(b) == "" {
			out = append(out, e)
		}
	}
	return out
}

// AwardEntry is one ranked player (or pair) of an award.
type AwardEntry struct {
	Place     int
	PlayerID  string
	PartnerID string    // pair measures only
	Keys      []float64 // the measure, then the tie-break values
	Day       time.Time // best_day only
}

// Play results.
const (
	resLoss int8 = 0
	resWin  int8 = 1
	resDraw int8 = 2
)

// awardPlay is one play of a player: a match side or a points-only entry.
type awardPlay struct {
	Player string
	Round  string
	Result int8
	Points int
	Side   string // "match/side" for match plays, "" for points-only
}

// awardPoints is points outside plays (extra points), on a play day or not.
type awardPoints struct {
	Player string
	Round  string
	Points int
}

// awardPresence is a player ticked present on a play day.
type awardPresence struct{ Player, Round string }

// seasonAwardData is what a season's awards are counted from.
type seasonAwardData struct {
	Names     map[string]string
	RoundDate map[string]time.Time
	RoundKind map[string]string // day type per play day (RFC-012)
	Plays     []awardPlay       // in play order: by play day, then entry time
	Extra     []awardPoints
	Present   []awardPresence
}

// only keeps the play days of the types the award counts; a play day's own
// target is picked by type already (awardTargets).
func (d *seasonAwardData) only(a *SeasonAward) *seasonAwardData {
	if a.allKinds() {
		return d
	}
	keep := func(round string) bool { return a.countsKind(d.RoundKind[round]) }
	out := *d
	out.Plays, out.Extra, out.Present = nil, nil, nil
	for _, p := range d.Plays {
		if keep(p.Round) {
			out.Plays = append(out.Plays, p)
		}
	}
	for _, e := range d.Extra {
		if keep(e.Round) {
			out.Extra = append(out.Extra, e)
		}
	}
	for _, p := range d.Present {
		if keep(p.Round) {
			out.Present = append(out.Present, p)
		}
	}
	return &out
}

// awardStat is one player's (or pair's) counts in a season or on a play day.
type awardStat struct {
	ID, Partner                string
	Plays, Wins, Losses        int
	Points, PlayPoints, Streak int
	run                        int
	Days                       map[string]bool
	DayPoints                  map[string]int
}

func (d *seasonAwardData) players(round string) []*awardStat {
	m := map[string]*awardStat{}
	get := func(id string) *awardStat {
		s := m[id]
		if s == nil {
			s = &awardStat{ID: id, Days: map[string]bool{}, DayPoints: map[string]int{}}
			m[id] = s
		}
		return s
	}
	for _, p := range d.Plays {
		if round != "" && p.Round != round {
			continue
		}
		s := get(p.Player)
		s.Plays++
		s.Points += p.Points
		s.PlayPoints += p.Points
		switch p.Result {
		case resWin:
			s.Wins++
			s.run++
			s.Streak = max(s.Streak, s.run)
		case resLoss:
			s.Losses++
			s.run = 0
		default:
			s.run = 0
		}
		if p.Round != "" {
			s.Days[p.Round] = true
			s.DayPoints[p.Round] += p.Points
		}
	}
	for _, x := range d.Extra {
		if round != "" && x.Round != round {
			continue
		}
		s := get(x.Player)
		s.Points += x.Points
		if x.Round != "" {
			s.Days[x.Round] = true
			s.DayPoints[x.Round] += x.Points
		}
	}
	for _, x := range d.Present {
		if round == "" || x.Round == round {
			get(x.Player).Days[x.Round] = true
		}
	}
	out := make([]*awardStat, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	return out
}

// pairs counts doubles sides of exactly two players, together.
func (d *seasonAwardData) pairs(round string) []*awardStat {
	type side struct {
		ids    []string
		win    bool
		points int
	}
	sides := map[string]*side{}
	var order []string
	for _, p := range d.Plays {
		if p.Side == "" || (round != "" && p.Round != round) {
			continue
		}
		s := sides[p.Side]
		if s == nil {
			s = &side{win: p.Result == resWin, points: p.Points}
			sides[p.Side] = s
			order = append(order, p.Side)
		}
		s.ids = append(s.ids, p.Player)
	}
	m := map[[2]string]*awardStat{}
	var out []*awardStat
	for _, k := range order {
		s := sides[k]
		if len(s.ids) != 2 {
			continue
		}
		a, b := s.ids[0], s.ids[1]
		if a > b {
			a, b = b, a
		}
		st := m[[2]string{a, b}]
		if st == nil {
			st = &awardStat{ID: a, Partner: b}
			m[[2]string{a, b}] = st
			out = append(out, st)
		}
		st.Plays++
		st.Points += s.points
		if s.win {
			st.Wins++
		}
	}
	return out
}

// bestDay is a player's best play day: most points, the earlier day on a tie.
func (s *awardStat) bestDay(d *seasonAwardData) (int, time.Time) {
	best, day := math.MinInt, time.Time{}
	for rid, n := range s.DayPoints {
		on := d.RoundDate[rid]
		if n > best || (n == best && on.Before(day)) {
			best, day = n, on
		}
	}
	if best == math.MinInt {
		return 0, time.Time{}
	}
	return best, day
}

func (s *awardStat) value(metric string, d *seasonAwardData) float64 {
	switch metric {
	case "wins", "pair_wins":
		return float64(s.Wins)
	case "losses":
		return float64(s.Losses)
	case "plays", "pair_plays":
		return float64(s.Plays)
	case "days":
		return float64(len(s.Days))
	case "points", "pair_points":
		return float64(s.Points)
	case "win_rate":
		if s.Plays == 0 {
			return 0
		}
		return float64(s.Wins) / float64(s.Plays)
	case "avg_points":
		if s.Plays == 0 {
			return 0
		}
		return float64(s.PlayPoints) / float64(s.Plays)
	case "best_day":
		n, _ := s.bestDay(d)
		return float64(n)
	case "streak":
		return float64(s.Streak)
	}
	return 0
}

// countAward ranks the season (round "") or one play day for an award.
func countAward(a *SeasonAward, d *seasonAwardData, round string) []AwardEntry {
	if round == "" {
		d = d.only(a)
	}
	var stats []*awardStat
	if a.Pair() {
		stats = d.pairs(round)
	} else {
		stats = d.players(round)
	}
	keys := a.keys()
	var c []AwardEntry
	for _, s := range stats {
		if a.MinPlays > 0 && s.Plays < a.MinPlays {
			continue
		}
		if s.Plays == 0 && len(s.Days) == 0 {
			continue // never there: can't win "least" anything
		}
		e := AwardEntry{PlayerID: s.ID, PartnerID: s.Partner}
		for _, k := range keys {
			e.Keys = append(e.Keys, s.value(k, d))
		}
		if a.Metric == "best_day" {
			_, e.Day = s.bestDay(d)
		}
		c = append(c, e)
	}
	return rankAward(a, c, d.Names)
}

// rankAward sorts the candidates, gives joint places to rows level on every
// key, and keeps places 1 to 10. For "most", a count of zero never places.
func rankAward(a *SeasonAward, c []AwardEntry, names map[string]string) []AwardEntry {
	higher := a.higher()
	if a.Most {
		c = slices.DeleteFunc(c, func(e AwardEntry) bool { return e.Keys[0] <= 0 })
	}
	label := func(e AwardEntry) string { return strings.ToLower(names[e.PlayerID] + " " + names[e.PartnerID]) }
	slices.SortFunc(c, func(x, y AwardEntry) int {
		if n := compareKeys(higher, x.Keys, y.Keys); n != 0 {
			return n
		}
		return strings.Compare(label(x), label(y)) // same place: by name, for a steady order
	})
	var out []AwardEntry
	for i := range c {
		c[i].Place = i + 1
		if i > 0 && compareKeys(higher, c[i-1].Keys, c[i].Keys) == 0 {
			c[i].Place = c[i-1].Place
		}
		if c[i].Place > maxAwardPlace || len(out) == maxAwardRows {
			break
		}
		out = append(out, c[i])
	}
	return out
}

// compareKeys orders a before b (negative) when a ranks higher.
func compareKeys(higher []bool, a, b []float64) int {
	for i := range a {
		if i >= len(b) || i >= len(higher) {
			break
		}
		if a[i] == b[i] {
			continue
		}
		better := a[i] > b[i]
		if !higher[i] {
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
	if len(a) == 0 || len(b) == 0 || a[0] != b[0] {
		return 0
	}
	for i := 1; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return 0
}
