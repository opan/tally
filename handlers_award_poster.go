package main

import (
	"net/http"
	"slices"
	"strings"
	"time"
)

// handleSeasonAwardPoster draws a fixed award's winner poster (RFC-011 §5.4):
// ?season= for a season award, ?day= (a play day) for a mabar award. Live
// results have none for viewers, so a winner is never announced early;
// admins get a preview stamped Sementara (RFC-014).
func (a *App) handleSeasonAwardPoster(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, "penghargaan")
	if !ok {
		return
	}
	aw, ok := a.loadSeasonAward(w, r, &tc)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	periodID, roundID := q.Get("season"), ""
	var day time.Time
	if aw.Scope == ScopeDay {
		roundID = q.Get("day")
		if aw.RoundID != "" {
			roundID = aw.RoundID
		}
		if roundID == "" {
			a.notFound(w, r)
			return
		}
		rd, err := a.store.RoundByID(ctx, tc.Tally.ID, roundID)
		if isNotFound(err) {
			a.notFound(w, r)
			return
		}
		if err != nil {
			internalError(w, "award round", err)
			return
		}
		periodID, day = rd.PeriodID, rd.PlayedOn
	} else if aw.PeriodID != "" {
		periodID = aw.PeriodID
	}
	if periodID == "" {
		a.notFound(w, r)
		return
	}
	p, err := a.store.PeriodByID(ctx, tc.Tally.ID, periodID)
	if isNotFound(err) || (err == nil && p.LeaderboardID != aw.LeaderboardID) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		internalError(w, "award season", err)
		return
	}
	res, err := a.store.SeasonAwardResults(ctx, tc.Board, p, []SeasonAward{*aw})
	if err != nil {
		internalError(w, "season award results", err)
		return
	}
	recordAwardEvent(ctx, "fixed", res.Fixed)
	ar := res.Season[aw.ID]
	if aw.Scope == ScopeDay {
		ar = res.Days[aw.ID][roundID]
	}
	if ar == nil || len(ar.Entries) == 0 || (ar.FixedAt == nil && !tc.IsAdmin()) {
		a.notFound(w, r)
		return
	}
	provisional := ar.FixedAt == nil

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
	parts := []string{aw.Name, p.Name}
	if !day.IsZero() {
		parts = append(parts, day.Format(dateLayout))
	}
	if provisional {
		parts = append(parts, "sementara")
	}
	vm := newWinPoster(tc, p, aw.Name, names, parts...)
	vm.WinValue = value
	if provisional {
		asOf := day
		for _, rd := range res.Rounds {
			if day.IsZero() && rd.On.After(asOf) {
				asOf = rd.On
			}
		}
		vm.Provisional = true
		if !asOf.IsZero() {
			vm.AsOf = tr(r, "award.poster_as_of", formatDate(requestLang(r), asOf))
		}
		recordAwardEvent(ctx, "poster_preview", 1)
	}
	vm.BackURL, vm.BackLabel = withQuery(tallyPath(tc.Tally, "/penghargaan/"+aw.ID), "season="+p.ID), aw.Name
	if !day.IsZero() {
		vm.DayLabel = tr(r, "award.poster_day", dayMonth(requestLang(r), day))
	}
	for _, e := range ar.Entries {
		if e.Place > 1 && e.Place <= maxPodiumPlace && len(vm.Runners) < maxPollPosterRunners {
			vm.Runners = append(vm.Runners, posterRunner{Rank: e.Place, Name: entryName(e, res.Names), Value: awardValue(r, aw.Metric, e)})
		}
	}
	a.render(w, r, "poll_poster", vm)
}

// awardBadge is one award a player won in the shown season: a season award,
// or a mabar award with the number of play days won.
type awardBadge struct {
	Name    string
	Path    string
	Value   string // a season award's number ("7 menang")
	Days    int    // a mabar award's play days won
	Partner string // pair awards
}

// playerAwardBadges lists the fixed awards player won (first place, joint
// included) in season p. fix counts what's over first, as the menu would;
// the site admin's read-only view passes false and shows what's stored.
func (a *App) playerAwardBadges(r *http.Request, tc tallyCtx, p *Period, playerID string, fix bool) ([]awardBadge, error) {
	if tc.Board == nil || p == nil || p.Status() == SeasonUpcoming {
		return nil, nil
	}
	ctx := r.Context()
	awards, err := a.store.ListSeasonAwards(ctx, tc.Tally.ID, tc.Board.ID)
	if err != nil || len(awards) == 0 {
		return nil, err
	}
	if fix {
		res, err := a.store.SeasonAwardResults(ctx, tc.Board, p, awards)
		if err != nil {
			return nil, err
		}
		recordAwardEvent(ctx, "fixed", res.Fixed)
	}
	wins, err := a.store.PlayerAwardWins(ctx, tc.Tally.ID, p.ID, playerID)
	if err != nil {
		return nil, err
	}
	var out []awardBadge
	for i := range awards {
		aw := &awards[i]
		b := awardBadge{Name: aw.Name, Path: withQuery(tallyPath(tc.Tally, "/penghargaan/"+aw.ID), "season="+p.ID)}
		var partners []string
		for _, w := range wins {
			if w.AwardID != aw.ID {
				continue
			}
			if aw.Scope == ScopeDay {
				b.Days++
			} else {
				b.Value = awardValue(r, aw.Metric, w.Entry)
			}
			if w.Partner != "" && !slices.Contains(partners, w.Partner) {
				partners = append(partners, w.Partner)
			}
		}
		if b.Days == 0 && b.Value == "" {
			continue
		}
		b.Partner = strings.Join(partners, ", ")
		out = append(out, b)
	}
	return out, nil
}
