package main

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Penghargaan (RFC-011): the menu page, an award's page, the form admins
// build awards with, and the small card on Ringkasan.

// awardRow is one place below the winner: one or more names sharing it.
type awardRow struct {
	Place int
	Names string
	Value string
}

// awardLine is one row of the breakdown table (RFC-015): one player or pair,
// the award's number and each tie-break value, bare (the headings name them).
type awardLine struct {
	Place int
	Name  string
	Value string
	Ties  []string
}

// awardView is one award's ranking as a page shows it.
type awardView struct {
	Award   *SeasonAward
	Path    string // the award's page
	Scope   string // "Setiap musim", "Mabar 4 Okt saja", ...
	Rule    string // the rule in words
	Winner  string // joint winners joined
	Value   string
	Rest    []awardRow  // places 2 and 3, the podium
	Notes   []string    // which tie-break decided a podium place
	Heads   []string    // the breakdown's number and tie-break headings
	Table   []awardLine // places 1 to 10 (RFC-015)
	Short   bool        // fixed before RFC-015: only the top three were kept
	Empty   bool        // nobody qualifies (yet)
	Fixed   bool
	Poster  string // the winner poster, once fixed (award page only)
	Preview string // admins: the stamped poster while it's live (RFC-014)
}

// dayWinner is a mabar award's winner on one play day.
type dayWinner struct {
	RoundID string
	Day     time.Time
	Names   string
	Value   string
	Fixed   bool
	Poster  string // the winner poster, once fixed
	Preview string // admins: the stamped poster while it's live (RFC-014)
	Path    string // the play day's breakdown (RFC-015)
}

// dayAwardView is a mabar award with its play days, newest first.
type dayAwardView struct {
	awardView
	Days []dayWinner
	More bool // more play days than shown
}

// awardLabels turns ids into what the scope chip names: a season's name, a
// play day's date.
type awardLabels struct {
	Periods map[string]string
	Rounds  map[string]time.Time
}

func (a *App) awardLabels(r *http.Request, tc tallyCtx, periods []Period, awards []SeasonAward) (awardLabels, error) {
	l := awardLabels{Periods: map[string]string{}, Rounds: map[string]time.Time{}}
	for _, p := range periods {
		l.Periods[p.ID] = p.Name
	}
	for _, aw := range awards {
		if aw.RoundID != "" {
			rd, err := a.store.RoundByID(r.Context(), tc.Tally.ID, aw.RoundID)
			if err != nil && !isNotFound(err) {
				return l, err
			}
			if rd != nil {
				l.Rounds[rd.ID] = rd.PlayedOn
			}
		}
	}
	return l, nil
}

func awardScope(r *http.Request, a *SeasonAward, l awardLabels) string {
	switch {
	case a.Scope == ScopeDay && a.RoundID != "":
		return tr(r, "award.one_day", dayMonth(requestLang(r), l.Rounds[a.RoundID]))
	case a.Scope == ScopeDay:
		return tr(r, "award.every_day")
	case a.PeriodID != "":
		return tr(r, "award.one_season", l.Periods[a.PeriodID])
	}
	return tr(r, "award.every_season")
}

// tbLabel is a tie-break in words: "lebih sedikit main".
func tbLabel(r *http.Request, t TieBreak) string {
	if t.More {
		return tr(r, "award.more."+t.Metric)
	}
	return tr(r, "award.less."+t.Metric)
}

// awardRule spells the rule out: "Menang, paling banyak · kalau seri: ...".
// dayKindList names day types: "Mabar dan Sparing".
func dayKindList(r *http.Request, kinds []string) string {
	var ls []string
	for _, k := range kinds {
		ls = append(ls, tr(r, "day.kind."+k))
	}
	if len(ls) < 2 {
		return strings.Join(ls, "")
	}
	return strings.Join(ls[:len(ls)-1], ", ") + tr(r, "award.and") + ls[len(ls)-1]
}

func awardRule(r *http.Request, a *SeasonAward) string {
	dir := "award.most"
	if !a.Most {
		dir = "award.least"
	}
	parts := []string{tr(r, "award.m."+a.Metric) + ", " + tr(r, dir)}
	if a.MinPlays > 0 {
		parts = append(parts, tr(r, "award.rule_min", a.MinPlays))
	}
	if a.RoundID == "" && !slices.Equal(a.DayKinds, []string{DayMabar}) && len(a.DayKinds) > 0 {
		parts = append(parts, tr(r, "award.rule_kinds", dayKindList(r, a.DayKinds)))
	}
	if len(a.TieBreaks) > 0 {
		var tbs []string
		for _, t := range a.TieBreaks {
			tbs = append(tbs, tbLabel(r, t))
		}
		parts = append(parts, tr(r, "award.rule_tb", strings.Join(tbs, tr(r, "award.then"))))
	} else {
		parts = append(parts, tr(r, "award.rule_joint"))
	}
	return strings.Join(parts, " · ")
}

// decimal writes n with one decimal in the viewer's language.
func decimal(r *http.Request, n float64) string {
	s := strconv.FormatFloat(n, 'f', 1, 64)
	if requestLang(r) == "id" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// awardValue is an entry's measure as a page shows it ("7 menang").
func awardValue(r *http.Request, metric string, e AwardEntry) string {
	v := e.Keys[0]
	n := int(math.Round(v))
	switch metric {
	case "wins", "pair_wins":
		return tr(r, "award.val_wins", n)
	case "losses":
		return tr(r, "award.val_losses", n)
	case "plays":
		return tr(r, "award.val_plays", n)
	case "days":
		return tr(r, "award.val_days", n)
	case "points":
		return tr(r, "award.val_points", n)
	case "win_rate":
		return tr(r, "award.val_rate", int(math.Round(v*100)))
	case "avg_points":
		return tr(r, "award.val_avg", decimal(r, v))
	case "best_day":
		return tr(r, "award.val_points", n) + " · " + dayMonth(requestLang(r), e.Day)
	case "streak":
		return tr(r, "award.val_streak", n)
	}
	return strconv.Itoa(n)
}

// tieValue is a tie-break value for a note: a number, a rate or a decimal.
func tieValue(r *http.Request, metric string, v float64) string {
	switch metric {
	case "win_rate":
		return strconv.Itoa(int(math.Round(v*100))) + "%"
	case "avg_points":
		return decimal(r, v)
	}
	return strconv.Itoa(int(math.Round(v)))
}

func entryName(e AwardEntry, names map[string]string) string {
	if e.PartnerID != "" {
		return names[e.PlayerID] + " & " + names[e.PartnerID]
	}
	return names[e.PlayerID]
}

// buildAwardView groups a ranking by place and writes the numbers and
// tie-break notes in the viewer's language.
func buildAwardView(r *http.Request, tc tallyCtx, a *SeasonAward, res *AwardResult, names map[string]string, l awardLabels) awardView {
	v := awardView{Award: a, Path: tallyPath(tc.Tally, "/penghargaan/"+a.ID), Scope: awardScope(r, a, l), Rule: awardRule(r, a)}
	if res == nil || len(res.Entries) == 0 {
		v.Empty = true
		v.Fixed = res != nil && res.FixedAt != nil
		return v
	}
	v.Fixed = res.FixedAt != nil
	v.Short = v.Fixed && res.Top < maxAwardPlace
	keys := a.keys()
	v.Heads = append(v.Heads, tr(r, "award.m."+a.Metric))
	for _, t := range a.TieBreaks {
		v.Heads = append(v.Heads, tr(r, "award.m."+t.Metric))
	}
	for _, e := range res.Entries {
		l := awardLine{Place: e.Place, Name: entryName(e, names), Value: tieValue(r, a.Metric, e.Keys[0])}
		if a.Metric == "best_day" {
			l.Value += " · " + dayMonth(requestLang(r), e.Day)
		}
		for j := 1; j < len(keys) && j < len(e.Keys); j++ {
			l.Ties = append(l.Ties, tieValue(r, keys[j], e.Keys[j]))
		}
		v.Table = append(v.Table, l)
	}
	type group struct {
		place int
		names []string
		value string
	}
	var groups []group
	for _, e := range res.Entries {
		if e.Place > maxPodiumPlace {
			break
		}
		if n := len(groups); n > 0 && groups[n-1].place == e.Place {
			groups[n-1].names = append(groups[n-1].names, entryName(e, names))
			continue
		}
		groups = append(groups, group{place: e.Place, names: []string{entryName(e, names)}, value: awardValue(r, a.Metric, e)})
	}
	join := func(ns []string) string {
		if len(ns) > 3 {
			return tr(r, "award.and_more", strings.Join(ns[:2], ", "), len(ns)-2)
		}
		return strings.Join(ns, ", ")
	}
	v.Winner, v.Value = join(groups[0].names), groups[0].value
	for _, g := range groups[1:] {
		v.Rest = append(v.Rest, awardRow{Place: g.place, Names: join(g.names), Value: g.value})
	}
	for i := 0; i+1 < len(res.Entries) && len(v.Notes) < 2; i++ {
		x, y := res.Entries[i], res.Entries[i+1]
		j := tieBreak(x.Keys, y.Keys)
		if y.Place > maxPodiumPlace {
			break
		}
		if j == 0 || x.Place == y.Place || j >= len(keys) {
			continue
		}
		t := a.TieBreaks[j-1]
		v.Notes = append(v.Notes, tr(r, "award.note", entryName(x, names), entryName(y, names), tbLabel(r, t),
			tieValue(r, keys[j], x.Keys[j]), tieValue(r, keys[j], y.Keys[j])))
	}
	return v
}

// buildDayAward lists a mabar award's winner per play day, newest first;
// limit 0 shows them all.
func buildDayAward(r *http.Request, tc tallyCtx, a *SeasonAward, res *SeasonAwardResults, l awardLabels, limit int) dayAwardView {
	v := dayAwardView{awardView: buildAwardView(r, tc, a, nil, nil, l)}
	v.Empty = false
	for _, rd := range res.Rounds {
		dr, ok := res.Days[a.ID][rd.ID]
		if !ok {
			continue
		}
		if limit > 0 && len(v.Days) == limit {
			v.More = true
			break
		}
		dw := dayWinner{RoundID: rd.ID, Day: rd.On, Fixed: dr.FixedAt != nil, Path: withQuery(v.Path, "day="+rd.ID)}
		if dw.Fixed && len(dr.Entries) > 0 {
			dw.Poster = v.Path + "/poster?day=" + rd.ID
		}
		var names []string
		for _, e := range dr.Entries {
			if e.Place == 1 {
				names = append(names, entryName(e, res.Names))
				if dw.Value == "" {
					dw.Value = awardValue(r, a.Metric, e)
				}
			}
		}
		dw.Names = strings.Join(names, ", ")
		v.Days = append(v.Days, dw)
	}
	v.Empty = len(v.Days) == 0
	return v
}

// ---- The menu page --------------------------------------------------------

type awardsVM struct {
	tallyCtx
	Periods  []Period
	Period   *Period
	Season   []awardView    // season awards covering the chosen season
	Days     []dayAwardView // mabar awards
	Upcoming []string       // names of the awards that will count, for a season not started
	Any      bool           // the board has awards
	Polls    []PollSummary
	NewPoll  string
	NewPath  string
}

// SeasonPath links the menu page for another season.
func (v awardsVM) SeasonPath(id string) string {
	return withQuery(v.BoardPath("/penghargaan"), "season="+id)
}

// Live reports whether the chosen season's awards can still change.
func (v awardsVM) Live() bool { return v.Period != nil && !seasonEnded(v.Period) }

// awardSeason picks the season for an awards page: ?season= on the board,
// else the board's current one. Archived seasons stay out of the picker
// unless chosen.
func (a *App) awardSeason(r *http.Request, tc tallyCtx, want string) ([]Period, *Period, error) {
	periods, err := a.store.ListPeriods(r.Context(), tc.Tally.ID, tc.Board.ID)
	if err != nil {
		return nil, nil, err
	}
	var p *Period
	for i := range periods {
		if periods[i].ID == want {
			p = &periods[i]
		}
	}
	if p == nil {
		cur, err := a.store.CurrentPeriod(r.Context(), tc.Tally.ID, tc.Board.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, err
		}
		p = cur
	}
	return periods, p, nil
}

func (a *App) handleSeasonAwards(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, "penghargaan")
	if !ok {
		return
	}
	if err := a.seasonBoard(r, &tc); err != nil {
		internalError(w, "season leaderboard", err)
		return
	}
	periods, p, err := a.awardSeason(r, tc, r.URL.Query().Get("season"))
	if err != nil {
		internalError(w, "award season", err)
		return
	}
	awards, err := a.store.ListSeasonAwards(r.Context(), tc.Tally.ID, tc.Board.ID)
	if err != nil {
		internalError(w, "list awards", err)
		return
	}
	vm := awardsVM{tallyCtx: tc, Periods: pickerPeriods(periods, p), Period: p, Any: len(awards) > 0, NewPath: tc.BoardPath("/penghargaan/new")}
	if p != nil {
		vm.NewPath = withQuery(vm.NewPath, "season="+p.ID)
		if vm.Polls, err = a.seasonPolls(r, tc, p.ID); err != nil {
			internalError(w, "season polls", err)
			return
		}
		if tc.IsAdmin() && !p.Archived() {
			vm.NewPoll = tallyPath(tc.Tally, "/periods/"+p.ID+"/polls/new")
		}
	}
	if p == nil || len(awards) == 0 {
		a.render(w, r, "penghargaan", vm)
		return
	}
	if p.Status() == SeasonUpcoming {
		for _, aw := range awards {
			if (aw.Scope == ScopeSeason && aw.Covers(p)) || (aw.Scope == ScopeDay && aw.RoundID == "") {
				vm.Upcoming = append(vm.Upcoming, aw.Name)
			}
		}
		a.render(w, r, "penghargaan", vm)
		return
	}
	res, err := a.store.SeasonAwardResults(r.Context(), tc.Board, p, awards)
	if err != nil {
		internalError(w, "season award results", err)
		return
	}
	recordAwardEvent(r.Context(), "fixed", res.Fixed)
	labels, err := a.awardLabels(r, tc, periods, awards)
	if err != nil {
		internalError(w, "award labels", err)
		return
	}
	for i := range awards {
		aw := &awards[i]
		switch {
		case aw.Scope == ScopeSeason && aw.Covers(p):
			vm.Season = append(vm.Season, buildAwardView(r, tc, aw, res.Season[aw.ID], res.Names, labels))
		case aw.Scope == ScopeDay:
			if dv := buildDayAward(r, tc, aw, res, labels, 2); !dv.Empty || aw.RoundID == "" {
				vm.Days = append(vm.Days, dv)
			}
		}
	}
	a.render(w, r, "penghargaan", vm)
}

// ---- An award's page --------------------------------------------------------

type awardVM struct {
	tallyCtx
	Award      *SeasonAward
	Periods    []Period
	Period     *Period
	View       awardView
	Day        dayAwardView
	CanRecount bool
	MenuPath   string
	OneDay     *awardView // ?day=: one play day's breakdown (RFC-015)
	OnDay      time.Time
	DaysPath   string // back from one play day to the list
	ShareURL   string // admins: the short link to this award and season (RFC-013)
}

func (v awardVM) SeasonPath(id string) string {
	return withQuery(tallyPath(v.Tally, "/penghargaan/"+v.Award.ID), "season="+id)
}

// loadSeasonAward resolves /t/{slug}/awards/{aid} and switches the page to the
// award's leaderboard.
func (a *App) loadSeasonAward(w http.ResponseWriter, r *http.Request, tc *tallyCtx) (*SeasonAward, bool) {
	aw, err := a.store.SeasonAwardByID(r.Context(), tc.Tally.ID, r.PathValue("aid"))
	if isNotFound(err) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		internalError(w, "load award", err)
		return nil, false
	}
	for i := range tc.Boards {
		if tc.Boards[i].ID == aw.LeaderboardID {
			tc.Board = &tc.Boards[i]
		}
	}
	return aw, true
}

func (a *App) handleSeasonAward(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, "penghargaan")
	if !ok {
		return
	}
	aw, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	a.renderSeasonAward(w, r, tc, aw, http.StatusOK)
}

func (a *App) renderSeasonAward(w http.ResponseWriter, r *http.Request, tc tallyCtx, aw *SeasonAward, status int) {
	want := r.URL.Query().Get("season")
	if r.Method == http.MethodPost {
		want = r.PostFormValue("season")
	}
	switch {
	case aw.PeriodID != "":
		want = aw.PeriodID
	case aw.RoundID != "":
		rd, err := a.store.RoundByID(r.Context(), tc.Tally.ID, aw.RoundID)
		if err != nil {
			internalError(w, "award round", err)
			return
		}
		want = rd.PeriodID
	}
	dayID := r.URL.Query().Get("day")
	if r.Method != http.MethodGet || aw.Scope != ScopeDay {
		dayID = ""
	}
	if dayID != "" {
		rd, err := a.store.RoundByID(r.Context(), tc.Tally.ID, dayID)
		if isNotFound(err) {
			a.notFound(w, r)
			return
		}
		if err != nil {
			internalError(w, "award day", err)
			return
		}
		want = rd.PeriodID
	}
	periods, p, err := a.awardSeason(r, tc, want)
	if err != nil {
		internalError(w, "award season", err)
		return
	}
	labels, err := a.awardLabels(r, tc, periods, []SeasonAward{*aw})
	if err != nil {
		internalError(w, "award labels", err)
		return
	}
	vm := awardVM{tallyCtx: tc, Award: aw, Periods: pickerPeriods(periods, p), Period: p, MenuPath: tc.BoardPath("/penghargaan")}
	if p != nil {
		vm.MenuPath = withQuery(vm.MenuPath, "season="+p.ID)
	}
	vm.View = buildAwardView(r, tc, aw, nil, nil, labels)
	if p != nil && p.Status() != SeasonUpcoming {
		res, err := a.store.SeasonAwardResults(r.Context(), tc.Board, p, []SeasonAward{*aw})
		if err != nil {
			internalError(w, "season award results", err)
			return
		}
		recordAwardEvent(r.Context(), "fixed", res.Fixed)
		if aw.Scope == ScopeDay {
			vm.Day = buildDayAward(r, tc, aw, res, labels, 0)
			for i, d := range vm.Day.Days {
				vm.CanRecount = vm.CanRecount || d.Fixed
				if tc.IsAdmin() && !d.Fixed && d.Names != "" {
					vm.Day.Days[i].Preview = vm.View.Path + "/poster?day=" + d.RoundID
				}
				if d.RoundID == dayID {
					ov := buildAwardView(r, tc, aw, res.Days[aw.ID][d.RoundID], res.Names, labels)
					ov.Poster, ov.Preview = vm.Day.Days[i].Poster, vm.Day.Days[i].Preview
					vm.OneDay, vm.OnDay = &ov, d.Day
				}
			}

		} else if aw.Covers(p) {
			vm.View = buildAwardView(r, tc, aw, res.Season[aw.ID], res.Names, labels)
			vm.CanRecount = vm.View.Fixed
			switch {
			case vm.View.Empty:
			case vm.View.Fixed:
				vm.View.Poster = withQuery(vm.View.Path+"/poster", "season="+p.ID)
			case tc.IsAdmin():
				vm.View.Preview = withQuery(vm.View.Path+"/poster", "season="+p.ID)
			}
		}
		vm.CanRecount = vm.CanRecount && tc.IsAdmin() && !p.Archived()
	}
	if dayID != "" {
		if vm.OneDay == nil || p.ID != want {
			a.notFound(w, r) // not a play day this award counts
			return
		}
		vm.DaysPath = withQuery(vm.View.Path, "season="+p.ID)
		recordAwardEvent(r.Context(), "breakdown_day", 1)
	}
	if p != nil && tc.IsAdmin() {
		vm.ShareURL = a.shareURL(r, tc, withQuery(vm.View.Path, "season="+p.ID))
	}
	a.renderStatus(w, r, "penghargaan_award", vm, status)
}

func (a *App) handleDeleteSeasonAward(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	aw, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	if err := a.store.DeleteSeasonAward(r.Context(), u.ID, aw); err != nil && !isNotFound(err) {
		internalError(w, "delete award", err)
		return
	}
	recordAwardEvent(r.Context(), "deleted", 1)
	redirectOK(w, r, tc.BoardPath("/penghargaan"), "season_award_deleted")
}

func (a *App) handleRecountSeasonAward(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	aw, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	back := tallyPath(tc.Tally, "/penghargaan/"+aw.ID)
	p, err := a.store.PeriodByID(r.Context(), tc.Tally.ID, r.PostFormValue("season"))
	if isNotFound(err) || (err == nil && p.LeaderboardID != aw.LeaderboardID) {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if err != nil {
		internalError(w, "recount season", err)
		return
	}
	back = withQuery(back, "season="+p.ID)
	done, ok := a.claimSubmit(w, r, back)
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	err = a.store.RecountSeasonAward(r.Context(), u.ID, tc.Board, p, aw)
	if errors.Is(err, ErrSeasonNotEnded) || errors.Is(err, ErrArchived) {
		tc.Err = tr(r, "err.season_not_ended")
		a.renderSeasonAward(w, r, tc, aw, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "recount award", err)
		return
	}
	saved = true
	recordAwardEvent(r.Context(), "recounted", 1)
	redirectOK(w, r, back, "season_award_recounted")
}

// ---- The form -------------------------------------------------------------------

type awardOption struct {
	Value string
	Label string
}

type awardExampleView struct {
	Name string
	Href string
}

// dayKindOption is a day type's checkbox on the award form (RFC-012).
type dayKindOption struct {
	Value, Label string
	Checked      bool
}

type awardFormVM struct {
	tallyCtx
	Award     SeasonAward
	Editing   bool
	Action    string
	Cancel    string
	Examples  []awardExampleView
	Metrics   []awardOption
	TieBreaks []awardOption
	TB        [2]string // the chosen tie-breaks, "+plays" etc.
	DayKinds  []dayKindOption
	Periods   []Period // the board's seasons that aren't archived
	Rounds    []awardOption
	Season    *Period // the season the preview counts
	Preview   *awardView
	PreviewOn string // the play day a mabar preview counts, as a date
	Counter   bool
	NewPoll   string
}

// formSeason is the season the form previews: ?season= (or the posted
// one), the award's own season, else the board's current one.
func (a *App) formSeason(r *http.Request, tc tallyCtx, aw *SeasonAward) ([]Period, *Period, error) {
	want := r.FormValue("season")
	if aw.PeriodID != "" {
		want = aw.PeriodID
	}
	if aw.RoundID != "" {
		if rd, err := a.store.RoundByID(r.Context(), tc.Tally.ID, aw.RoundID); err == nil {
			want = rd.PeriodID
		} else if !isNotFound(err) {
			return nil, nil, err
		}
	}
	periods, p, err := a.awardSeason(r, tc, want)
	if err != nil {
		return nil, nil, err
	}
	var open []Period
	for _, x := range periods {
		if !x.Archived() || x.ID == aw.PeriodID {
			open = append(open, x)
		}
	}
	return open, p, nil
}

func (a *App) renderAwardForm(w http.ResponseWriter, r *http.Request, tc tallyCtx, aw SeasonAward, editing, preview bool, status int) {
	ctx := r.Context()
	periods, season, err := a.formSeason(r, tc, &aw)
	if err != nil {
		internalError(w, "award form season", err)
		return
	}
	vm := awardFormVM{tallyCtx: tc, Award: aw, Editing: editing, Periods: periods, Season: season, Counter: tc.Board.Preset().IsCounter()}
	for i, t := range aw.TieBreaks {
		if i < len(vm.TB) {
			vm.TB[i] = t.String()
		}
	}
	for _, k := range dayKinds {
		checked := aw.countsKind(k)
		if aw.DayKinds != nil { // what was sent, even none
			checked = slices.Contains(aw.DayKinds, k)
		}
		vm.DayKinds = append(vm.DayKinds, dayKindOption{k, tr(r, "day.kind."+k), checked})
	}
	if editing {
		vm.Action = tallyPath(tc.Tally, "/penghargaan/"+aw.ID+"/edit")
		vm.Cancel = tallyPath(tc.Tally, "/penghargaan/"+aw.ID)
	} else {
		vm.Action = tc.BoardPath("/penghargaan")
		vm.Cancel = tc.BoardPath("/penghargaan")
		base := tc.BoardPath("/penghargaan/new")
		if season != nil {
			base = withQuery(base, "season="+season.ID)
		}
		for _, e := range boardExamples(tc.Board) {
			vm.Examples = append(vm.Examples, awardExampleView{Name: tr(r, "award.ex."+e.Key), Href: withQuery(base, "example="+e.Key)})
		}
		if season != nil && !season.Archived() {
			vm.NewPoll = tallyPath(tc.Tally, "/periods/"+season.ID+"/polls/new")
		}
	}
	for _, m := range awardMetrics {
		if !m.TBOnly && m.fits(tc.Board, ScopeSeason) {
			label := tr(r, "award.m."+m.Key)
			if m.SeasonOnly {
				label = tr(r, "award.season_only", label)
			}
			vm.Metrics = append(vm.Metrics, awardOption{m.Key, label})
		}
	}
	for _, m := range awardMetrics {
		if m.Key == "pair_wins" || !m.fits(tc.Board, ScopeSeason) {
			continue
		}
		vm.TieBreaks = append(vm.TieBreaks,
			awardOption{"+" + m.Key, tbLabel(r, TieBreak{m.Key, true})},
			awardOption{"-" + m.Key, tbLabel(r, TieBreak{m.Key, false})})
	}
	if season != nil {
		rounds, err := awardRounds(ctx, a.store.pool, season.ID)
		if err != nil {
			internalError(w, "award form rounds", err)
			return
		}
		lang := requestLang(r)
		for _, rd := range rounds {
			label := tr(r, "award.one_day", dayMonth(lang, rd.On))
			if rd.Kind != DayMabar {
				label += " · " + tr(r, "day.kind."+rd.Kind)
			}
			vm.Rounds = append(vm.Rounds, awardOption{rd.ID, label})
		}
		if aw.RoundID != "" && !hasOption(vm.Rounds, aw.RoundID) {
			if rd, err := a.store.RoundByID(ctx, tc.Tally.ID, aw.RoundID); err == nil {
				vm.Rounds = append(vm.Rounds, awardOption{rd.ID, tr(r, "award.one_day", dayMonth(lang, rd.PlayedOn))})
			}
		}
		if preview && tc.Err == "" {
			if err := a.awardPreview(r, tc, &vm, rounds); err != nil {
				internalError(w, "award preview", err)
				return
			}
		}
	}
	a.renderStatus(w, r, "penghargaan_form", vm, status)
}

func hasOption(opts []awardOption, v string) bool {
	for _, o := range opts {
		if o.Value == v {
			return true
		}
	}
	return false
}

// awardPreview counts the draft award on the season's data now, without
// storing anything: the season, or the latest (or chosen) play day.
func (a *App) awardPreview(r *http.Request, tc tallyCtx, vm *awardFormVM, rounds []AwardRound) error {
	aw := vm.Award
	d, err := loadAwardData(r.Context(), a.store.pool, tc.Board, vm.Season)
	if err != nil {
		return err
	}
	round := ""
	if aw.Scope == ScopeDay {
		round = aw.RoundID
		if round == "" && len(rounds) > 0 {
			round = rounds[0].ID
		}
		if round == "" {
			v := awardView{Award: &aw, Rule: awardRule(r, &aw), Empty: true}
			vm.Preview = &v
			return nil
		}
		vm.PreviewOn = dayMonth(requestLang(r), d.RoundDate[round])
	}
	v := buildAwardView(r, tc, &aw, &AwardResult{Entries: countAward(&aw, d, round)}, d.Names, awardLabels{})
	vm.Preview = &v
	return nil
}

// parseAwardForm reads the form into an award for the board.
func parseAwardForm(r *http.Request, tc tallyCtx) SeasonAward {
	aw := SeasonAward{TallyID: tc.Tally.ID, LeaderboardID: tc.Board.ID, Name: r.PostFormValue("name"), Scope: r.PostFormValue("scope"),
		PeriodID: r.PostFormValue("period"), RoundID: r.PostFormValue("round"), Metric: r.PostFormValue("metric"),
		Most: r.PostFormValue("dir") != "least"}
	aw.MinPlays, _ = strconv.Atoi(strings.TrimSpace(r.PostFormValue("min_plays")))
	// The form always sends day_kinds (a hidden empty one too), so none
	// ticked is an error; a request without it gets the default.
	if vals, sent := r.PostForm["day_kinds"]; sent {
		aw.DayKinds = []string{}
		for _, v := range vals {
			if v != "" {
				aw.DayKinds = append(aw.DayKinds, v)
			}
		}
	}
	for _, f := range []string{"tb1", "tb2"} {
		if t, ok := parseTieBreak(r.PostFormValue(f)); ok {
			aw.TieBreaks = append(aw.TieBreaks, t)
		}
	}
	return aw
}

func (a *App) handleNewSeasonAwardForm(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	if err := a.seasonBoard(r, &tc); err != nil {
		internalError(w, "season leaderboard", err)
		return
	}
	aw := SeasonAward{Scope: ScopeSeason, Metric: "wins", Most: true, TieBreaks: []TieBreak{{"plays", false}, {"points", true}}}
	if tc.Board.Preset().IsCounter() {
		aw.Metric, aw.TieBreaks = "days", []TieBreak{{"points", true}}
	}
	preview := false
	for _, e := range boardExamples(tc.Board) {
		if e.Key == r.URL.Query().Get("example") {
			aw = SeasonAward{Name: tr(r, "award.ex."+e.Key), Scope: e.Scope, Metric: e.Metric, Most: e.Most, MinPlays: e.MinPlays, TieBreaks: e.TieBreaks}
			preview = true
		}
	}
	a.renderAwardForm(w, r, tc, aw, false, preview, http.StatusOK)
}

func (a *App) handleCreateSeasonAward(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if err := a.seasonBoard(r, &tc); err != nil {
		internalError(w, "season leaderboard", err)
		return
	}
	aw := parseAwardForm(r, tc)
	a.saveAward(w, r, tc, u, aw, false)
}

func (a *App) handleEditSeasonAwardForm(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	aw, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	a.renderAwardForm(w, r, tc, *aw, true, true, http.StatusOK)
}

func (a *App) handleEditSeasonAward(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "penghargaan")
	if !ok {
		return
	}
	old, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	aw := parseAwardForm(r, tc)
	aw.ID, aw.CreatedAt = old.ID, old.CreatedAt
	a.saveAward(w, r, tc, u, aw, true)
}

// saveAward checks and stores an award, or shows the preview when the
// admin asked for it.
func (a *App) saveAward(w http.ResponseWriter, r *http.Request, tc tallyCtx, u *User, aw SeasonAward, editing bool) {
	preview := r.PostForm.Has("preview")
	unnamed := preview && strings.TrimSpace(aw.Name) == ""
	if unnamed {
		aw.Name = "-" // a preview doesn't need the name yet
	}
	msg := aw.check(tc.Board)
	if unnamed {
		aw.Name = ""
	}
	if msg != "" {
		tc.Err = tr(r, msg)
		a.renderAwardForm(w, r, tc, aw, editing, false, http.StatusUnprocessableEntity)
		return
	}
	if preview {
		a.renderAwardForm(w, r, tc, aw, editing, true, http.StatusOK)
		return
	}
	var err error
	if editing {
		err = a.store.UpdateSeasonAward(r.Context(), u.ID, &aw)
	} else {
		err = a.store.CreateSeasonAward(r.Context(), u.ID, &aw)
	}
	if errors.Is(err, errAwardTarget) {
		tc.Err = tr(r, "err.award_scope")
		a.renderAwardForm(w, r, tc, aw, editing, false, http.StatusUnprocessableEntity)
		return
	}
	if isNotFound(err) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		internalError(w, "save award", err)
		return
	}
	if editing {
		recordAwardEvent(r.Context(), "edited", 1)
	} else {
		recordAwardEvent(r.Context(), "created", 1)
	}
	dest := tallyPath(tc.Tally, "/penghargaan/"+aw.ID)
	if s := r.PostFormValue("season"); s != "" && aw.PeriodID == "" && aw.RoundID == "" {
		dest = withQuery(dest, "season="+s)
	}
	redirectOK(w, r, dest, "season_award_saved")
}

// ---- Ringkasan's card -------------------------------------------------------------

type awardMiniItem struct {
	Name  string
	Day   string // the play day, for mabar awards
	Names string
	Value string
}

type awardMini struct {
	Items []awardMiniItem
	Fixed bool // every season award shown is final
	Path  string
}

// awardMiniCard is the small Penghargaan card on Ringkasan for season p:
// each season award's winner, and each mabar award's latest play day.
func (a *App) awardMiniCard(r *http.Request, tc tallyCtx, p *Period) (*awardMini, error) {
	if tc.Board == nil || p == nil || p.Status() == SeasonUpcoming {
		return nil, nil
	}
	awards, err := a.store.ListSeasonAwards(r.Context(), tc.Tally.ID, tc.Board.ID)
	if err != nil || len(awards) == 0 {
		return nil, err
	}
	res, err := a.store.SeasonAwardResults(r.Context(), tc.Board, p, awards)
	if err != nil {
		return nil, err
	}
	recordAwardEvent(r.Context(), "fixed", res.Fixed)
	card := &awardMini{Fixed: seasonEnded(p), Path: withQuery(tc.BoardPath("/penghargaan"), "season="+p.ID)}
	top := func(aw *SeasonAward, ar *AwardResult) (string, string) {
		if ar == nil {
			return "", ""
		}
		var names []string
		value := ""
		for _, e := range ar.Entries {
			if e.Place == 1 {
				names = append(names, entryName(e, res.Names))
				if value == "" {
					value = awardValue(r, aw.Metric, e)
				}
			}
		}
		if len(names) > 3 {
			return tr(r, "award.and_more", strings.Join(names[:2], ", "), len(names)-2), value
		}
		return strings.Join(names, ", "), value
	}
	for i := range awards {
		aw := &awards[i]
		switch {
		case aw.Scope == ScopeSeason && aw.Covers(p):
			names, value := top(aw, res.Season[aw.ID])
			card.Items = append(card.Items, awardMiniItem{Name: aw.Name, Names: names, Value: value})
		case aw.Scope == ScopeDay:
			for _, rd := range res.Rounds {
				if ar, ok := res.Days[aw.ID][rd.ID]; ok {
					names, value := top(aw, ar)
					card.Items = append(card.Items, awardMiniItem{Name: aw.Name, Day: dayMonth(requestLang(r), rd.On), Names: names, Value: value})
					break
				}
			}
		}
	}
	if len(card.Items) == 0 {
		return nil, nil
	}
	return card, nil
}
