package main

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Penghargaan (RFC-011): the card on Ringkasan and the season page, and the
// admins' page to turn awards on or off and recount.

// awardRow is one place below the winner: one or more names sharing it.
type awardRow struct {
	Place int
	Names string
	Value string
}

// awardView is one award as the card shows it.
type awardView struct {
	Key    string
	Winner string // joint winners joined
	Value  string
	Rest   []awardRow
	Notes  []string // which tie-break decided a place
	Empty  bool     // on, but nobody counts yet
}

// awardCard is the Penghargaan card for one season.
type awardCard struct {
	Period   *Period
	Awards   []awardView
	AnyOn    bool
	Fixed    bool
	Admin    bool   // the viewer runs the tally: sees the card even with nothing on
	Settings string // the admins' Atur penghargaan page
}

// Show reports whether the card appears: something is on, or an admin
// should be told it can be.
func (c *awardCard) Show() bool { return c != nil && (c.AnyOn || c.Admin) }

// seasonAwardCard loads a season's awards for the card, fixing the winners
// first when the season has just ended.
func (a *App) seasonAwardCard(r *http.Request, tc tallyCtx, p *Period) (*awardCard, error) {
	if tc.Board == nil || p.Status() == SeasonUpcoming {
		return nil, nil
	}
	aw, fixedNow, err := a.store.SeasonAwards(r.Context(), tc.Board, p)
	if err != nil {
		return nil, err
	}
	if fixedNow {
		recordAwardEvent(r.Context(), "fixed")
	}
	card := &awardCard{Period: p, AnyOn: aw.AnyOn(), Fixed: aw.FixedAt != nil, Admin: tc.IsAdmin(),
		Settings: tallyPath(tc.Tally, "/periods/"+p.ID+"/awards")}
	for _, def := range boardAwards(tc.Board) {
		if aw.On[def.Key] {
			card.Awards = append(card.Awards, buildAwardView(r, def, aw.Results[def.Key], aw.Names))
		}
	}
	return card, nil
}

func entryName(e AwardEntry, names map[string]string) string {
	if e.PartnerID != "" {
		return names[e.PlayerID] + " & " + names[e.PartnerID]
	}
	return names[e.PlayerID]
}

// buildAwardView groups the ranking by place and writes the numbers and
// tie-break notes in the viewer's language.
func buildAwardView(r *http.Request, def awardDef, entries []AwardEntry, names map[string]string) awardView {
	v := awardView{Key: def.Key}
	if len(entries) == 0 {
		v.Empty = true
		return v
	}
	type group struct {
		place int
		names []string
		value string
	}
	var groups []group
	for _, e := range entries {
		if n := len(groups); n > 0 && groups[n-1].place == e.Place {
			groups[n-1].names = append(groups[n-1].names, entryName(e, names))
			continue
		}
		groups = append(groups, group{place: e.Place, names: []string{entryName(e, names)}, value: awardValue(r, def.Key, e)})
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
	for i := 0; i+1 < len(entries) && len(v.Notes) < 2; i++ {
		x, y := entries[i], entries[i+1]
		j := tieBreak(x.Keys, y.Keys)
		if j == 0 || x.Place == y.Place {
			continue
		}
		v.Notes = append(v.Notes, tr(r, "award.note", entryName(x, names), entryName(y, names), tr(r, def.TB[j-1]),
			tieValue(r, def, j, x), tieValue(r, def, j, y)))
	}
	return v
}

// awardValue is an entry's count as the card shows it ("7 menang").
func awardValue(r *http.Request, key string, e AwardEntry) string {
	n := int(math.Round(e.Keys[0]))
	switch key {
	case AwardMostWins, AwardBestPair:
		return tr(r, "award.val_wins", n)
	case AwardMostPresent:
		return tr(r, "award.val_days", n)
	case AwardMostPlayed:
		return tr(r, "award.val_plays", n)
	case AwardBestRate:
		return tr(r, "award.val_rate", int(math.Round(e.Keys[0]*100)))
	case AwardBestDay:
		return tr(r, "award.val_points", n) + " · " + dayMonth(requestLang(r), e.Day)
	}
	return strconv.Itoa(n)
}

// tieValue is the tie-break value j of an entry: a number, or a date for
// the best day's "earlier day".
func tieValue(r *http.Request, def awardDef, j int, e AwardEntry) string {
	if def.Key == AwardBestDay && j == 2 {
		return dayMonth(requestLang(r), time.Unix(int64(e.Keys[j])*86400, 0).UTC())
	}
	return strconv.Itoa(int(math.Round(e.Keys[j])))
}

// awardsVM is the admins' Atur penghargaan page.
type awardsVM struct {
	tallyCtx
	Period  *Period
	Choices []awardDef
	On      map[string]bool
	Fixed   bool
	FixedAt time.Time
	Ended   bool
}

func (a *App) handleAwardsForm(w http.ResponseWriter, r *http.Request) {
	tc, _, p, ok := a.editablePeriod(w, r)
	if !ok {
		return
	}
	a.renderAwardsForm(w, r, tc, p, http.StatusOK)
}

func (a *App) renderAwardsForm(w http.ResponseWriter, r *http.Request, tc tallyCtx, p *Period, status int) {
	aw, fixedNow, err := a.store.SeasonAwards(r.Context(), tc.Board, p)
	if err != nil {
		internalError(w, "season awards", err)
		return
	}
	if fixedNow {
		recordAwardEvent(r.Context(), "fixed")
	}
	vm := awardsVM{tallyCtx: tc, Period: p, Choices: boardAwards(tc.Board), On: aw.On, Ended: seasonEnded(p)}
	if aw.FixedAt != nil {
		vm.Fixed, vm.FixedAt = true, *aw.FixedAt
	}
	a.renderStatus(w, r, "season_awards", vm, status)
}

func (a *App) handleSaveAwards(w http.ResponseWriter, r *http.Request) {
	tc, u, p, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if err := a.store.SetSeasonAwards(r.Context(), tc.Tally.ID, u.ID, tc.Board, p.ID, r.PostForm["award"]); err != nil {
		if errors.Is(err, ErrArchived) {
			http.Redirect(w, r, tallyPath(tc.Tally, "/periods/"+p.ID+"/awards"), http.StatusSeeOther)
			return
		}
		internalError(w, "save season awards", err)
		return
	}
	recordAwardEvent(r.Context(), "settings")
	redirectOK(w, r, tallyPath(tc.Tally, "/periods/"+p.ID), "season_awards_saved")
}

func (a *App) handleRecountAwards(w http.ResponseWriter, r *http.Request) {
	tc, u, p, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	back := tallyPath(tc.Tally, "/periods/"+p.ID+"/awards")
	done, ok := a.claimSubmit(w, r, back)
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	err := a.store.RecountAwards(r.Context(), u.ID, tc.Board, p)
	if errors.Is(err, ErrSeasonNotEnded) {
		tc.Err = tr(r, "err.season_not_ended")
		a.renderAwardsForm(w, r, tc, p, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "recount awards", err)
		return
	}
	saved = true
	recordAwardEvent(r.Context(), "recounted")
	redirectOK(w, r, back, "season_awards_recounted")
}
