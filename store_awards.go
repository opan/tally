package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrSeasonNotEnded: winners can only be recounted once what the award
// covers is over.
var ErrSeasonNotEnded = errors.New("season has not ended")

// errAwardTarget: the season or play day an award names isn't the board's.
var errAwardTarget = errors.New("award season or play day not on this board")

const awardCols = `id, tally_id, leaderboard_id, name, scope, coalesce(period_id::text, ''), coalesce(round_id::text, ''),
	metric, most, min_plays, tiebreaks, day_kinds, created_at`

func scanAward(row pgx.Row) (*SeasonAward, error) {
	var a SeasonAward
	var tbs []string
	if err := row.Scan(&a.ID, &a.TallyID, &a.LeaderboardID, &a.Name, &a.Scope, &a.PeriodID, &a.RoundID,
		&a.Metric, &a.Most, &a.MinPlays, &tbs, &a.DayKinds, &a.CreatedAt); err != nil {
		return nil, err
	}
	for _, s := range tbs {
		if t, ok := parseTieBreak(s); ok {
			a.TieBreaks = append(a.TieBreaks, t)
		}
	}
	return &a, nil
}

func tieBreakStrings(tbs []TieBreak) []string {
	out := []string{}
	for _, t := range tbs {
		out = append(out, t.String())
	}
	return out
}

// awardSnapshot is an award as the audit log stores it.
func awardSnapshot(a *SeasonAward) map[string]any {
	return map[string]any{"name": a.Name, "scope": a.Scope, "period_id": a.PeriodID, "round_id": a.RoundID,
		"metric": a.Metric, "most": a.Most, "min_plays": a.MinPlays, "tiebreaks": tieBreakStrings(a.TieBreaks), "day_kinds": a.DayKinds}
}

// ListSeasonAwards lists a leaderboard's awards, oldest first.
func (s *Store) ListSeasonAwards(ctx context.Context, tallyID, boardID string) ([]SeasonAward, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+awardCols+` FROM awards WHERE tally_id = $1 AND leaderboard_id = $2 ORDER BY created_at, id`,
		tallyID, boardID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SeasonAward, error) {
		a, err := scanAward(row)
		if err != nil {
			return SeasonAward{}, err
		}
		return *a, nil
	})
}

func (s *Store) SeasonAwardByID(ctx context.Context, tallyID, id string) (*SeasonAward, error) {
	return scanAward(s.pool.QueryRow(ctx, `SELECT `+awardCols+` FROM awards WHERE tally_id = $1 AND id = $2`, tallyID, id))
}

// checkAwardTarget makes sure a one-season or one-play-day award names a
// season (or play day) of its own leaderboard.
func checkAwardTarget(ctx context.Context, tx pgx.Tx, a *SeasonAward) error {
	var ok bool
	var err error
	switch {
	case a.PeriodID != "":
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM periods WHERE id = $1 AND tally_id = $2 AND leaderboard_id = $3)`,
			a.PeriodID, a.TallyID, a.LeaderboardID).Scan(&ok)
	case a.RoundID != "":
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rounds r JOIN periods p ON p.id = r.period_id
			 WHERE r.id = $1 AND p.tally_id = $2 AND p.leaderboard_id = $3)`, a.RoundID, a.TallyID, a.LeaderboardID).Scan(&ok)
	default:
		return nil
	}
	if isNotFound(err) || (err == nil && !ok) {
		return errAwardTarget
	}
	return err
}

func nullID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// CreateSeasonAward stores a checked award and fills in its id.
func (s *Store) CreateSeasonAward(ctx context.Context, actorID string, a *SeasonAward) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkAwardTarget(ctx, tx, a); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO awards (tally_id, leaderboard_id, name, scope, period_id, round_id, metric, most, min_plays, tiebreaks, day_kinds)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id, created_at`,
			a.TallyID, a.LeaderboardID, a.Name, a.Scope, nullID(a.PeriodID), nullID(a.RoundID), a.Metric, a.Most, a.MinPlays,
			tieBreakStrings(a.TieBreaks), a.DayKinds).Scan(&a.ID, &a.CreatedAt); err != nil {
			return err
		}
		return audit(ctx, tx, a.TallyID, actorID, "create", "award", a.ID, nil, awardSnapshot(a))
	})
}

// UpdateSeasonAward saves a changed award. Its stored winners go: they're counted
// again with the new rule.
func (s *Store) UpdateSeasonAward(ctx context.Context, actorID string, a *SeasonAward) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := scanAward(tx.QueryRow(ctx, `SELECT `+awardCols+` FROM awards WHERE tally_id = $1 AND id = $2 FOR UPDATE`, a.TallyID, a.ID))
		if err != nil {
			return err
		}
		if err := checkAwardTarget(ctx, tx, a); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE awards SET name = $2, scope = $3, period_id = $4, round_id = $5, metric = $6, most = $7, min_plays = $8, tiebreaks = $9,
			 day_kinds = $10 WHERE id = $1`,
			a.ID, a.Name, a.Scope, nullID(a.PeriodID), nullID(a.RoundID), a.Metric, a.Most, a.MinPlays, tieBreakStrings(a.TieBreaks), a.DayKinds); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM award_results WHERE award_id = $1`, a.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a.TallyID, actorID, "update", "award", a.ID, awardSnapshot(before), awardSnapshot(a))
	})
}

// DeleteSeasonAward removes an award with its stored winners.
func (s *Store) DeleteSeasonAward(ctx context.Context, actorID string, a *SeasonAward) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM awards WHERE tally_id = $1 AND id = $2`, a.TallyID, a.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return audit(ctx, tx, a.TallyID, actorID, "delete", "award", a.ID, awardSnapshot(a), nil)
	})
}

// seasonEnded is when a season award's winners are fixed: after the end
// date, or archived.
func seasonEnded(p *Period) bool {
	s := p.Status()
	return s == SeasonEnded || s == SeasonArchived
}

// AwardRound is a play day of the season with something recorded.
type AwardRound struct {
	ID   string
	On   time.Time
	Kind string // day type (RFC-012)
}

// over: a play day's winners are fixed the day after.
func (r AwardRound) over() bool { return r.On.Before(today()) }

// AwardResult is one award's ranking for a season or one play day.
type AwardResult struct {
	Entries []AwardEntry
	FixedAt *time.Time // nil while it's live (Sementara)
	Top     int        // places kept when fixed: 3 before RFC-015, then 10
}

// SeasonAwardResults are a season's awards: the season ranking of each
// season award, and per play day for each mabar award.
type SeasonAwardResults struct {
	Names  map[string]string
	Rounds []AwardRound                       // play days with something recorded, newest first
	Season map[string]*AwardResult            // award id → the season's result
	Days   map[string]map[string]*AwardResult // award id → round id → result
	Fixed  int                                // results fixed by this call
}

// awardTarget is one thing an award ranks: a season, or one play day of it.
type awardTarget struct {
	Award *SeasonAward
	ID    string // the period's id, or the round's
	Round string // "" for the season
	Over  bool
}

func (t awardTarget) key() string { return t.Award.ID + "/" + t.ID }

// awardTargets lists what each award ranks in season p.
func awardTargets(p *Period, rounds []AwardRound, awards []SeasonAward) []awardTarget {
	var out []awardTarget
	for i := range awards {
		a := &awards[i]
		if a.Scope == ScopeSeason {
			if a.Covers(p) {
				out = append(out, awardTarget{Award: a, ID: p.ID, Over: seasonEnded(p)})
			}
			continue
		}
		for _, r := range rounds {
			// One chosen play day counts whatever its type; every play day
			// means those of the award's types.
			if a.RoundID == r.ID || (a.RoundID == "" && a.countsKind(r.Kind)) {
				out = append(out, awardTarget{Award: a, ID: r.ID, Round: r.ID, Over: r.over()})
			}
		}
	}
	return out
}

// awardRounds lists a season's play days with a play, points or attendance.
func awardRounds(ctx context.Context, q querier, periodID string) ([]AwardRound, error) {
	rows, err := q.Query(ctx,
		`SELECT r.id, r.played_on, r.kind FROM rounds r WHERE r.period_id = $1 AND (
		   EXISTS (SELECT 1 FROM point_awards pa WHERE pa.round_id = r.id)
		   OR EXISTS (SELECT 1 FROM round_attendance ra WHERE ra.round_id = r.id)
		   OR EXISTS (SELECT 1 FROM matches m WHERE m.round_id = r.id AND m.status = 'done'))
		 ORDER BY r.played_on DESC`, periodID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AwardRound, error) {
		var r AwardRound
		err := row.Scan(&r.ID, &r.On, &r.Kind)
		return r, err
	})
}

// SeasonAwardResults ranks season p for the given awards of its board.
// What is over and not fixed yet gets fixed first (stored, with an audit
// row); what runs again (an end date moved later) loses its stored winners.
// So nothing has to run at midnight.
func (s *Store) SeasonAwardResults(ctx context.Context, board *Leaderboard, p *Period, awards []SeasonAward) (*SeasonAwardResults, error) {
	res := &SeasonAwardResults{Season: map[string]*AwardResult{}, Days: map[string]map[string]*AwardResult{}}
	if len(awards) == 0 {
		return res, nil
	}
	var err error
	if res.Rounds, err = awardRounds(ctx, s.pool, p.ID); err != nil {
		return nil, err
	}
	targets := awardTargets(p, res.Rounds, awards)
	ids := make([]string, len(awards))
	for i := range awards {
		ids[i] = awards[i].ID
	}
	fixed, err := loadAwardResults(ctx, s.pool, ids, p.ID)
	if err != nil {
		return nil, err
	}

	// A play day whose type the award no longer counts (RFC-012) loses its
	// stored winner.
	isTarget := map[string]bool{}
	for _, t := range targets {
		isTarget[t.key()] = true
	}
	for key := range fixed {
		if isTarget[key] {
			continue
		}
		aid, target, _ := strings.Cut(key, "/")
		if target == p.ID {
			continue // a season result stays; it isn't a target only when the award doesn't cover p
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM award_results WHERE award_id = $1 AND target = $2`, aid, target); err != nil {
			return nil, err
		}
		delete(fixed, key)
	}
	if len(targets) == 0 {
		return res, nil
	}

	var stale []awardTarget
	var toFix, live []awardTarget
	for _, t := range targets {
		_, isFixed := fixed[t.key()]
		switch {
		case t.Over && !isFixed:
			toFix = append(toFix, t)
		case !t.Over && isFixed:
			stale = append(stale, t)
			live = append(live, t)
		case !t.Over:
			live = append(live, t)
		}
	}
	for _, t := range stale {
		if _, err := s.pool.Exec(ctx, `DELETE FROM award_results WHERE award_id = $1 AND target = $2`, t.Award.ID, t.ID); err != nil {
			return nil, err
		}
		delete(fixed, t.key())
	}

	var d *seasonAwardData
	if len(toFix) > 0 || len(live) > 0 {
		if d, err = loadAwardData(ctx, s.pool, board, p); err != nil {
			return nil, err
		}
		res.Names = d.Names
	}
	if len(toFix) > 0 {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			n, err := storeAwardResults(ctx, tx, p, toFix, d, "", false)
			res.Fixed = n
			return err
		}); err != nil {
			return nil, err
		}
		if fixed, err = loadAwardResults(ctx, s.pool, ids, p.ID); err != nil {
			return nil, err
		}
	}
	if res.Names == nil {
		if res.Names, err = participantNames(ctx, s.pool, p.TallyID); err != nil {
			return nil, err
		}
	}

	put := func(t awardTarget, r *AwardResult) {
		if t.Round == "" {
			res.Season[t.Award.ID] = r
			return
		}
		if res.Days[t.Award.ID] == nil {
			res.Days[t.Award.ID] = map[string]*AwardResult{}
		}
		res.Days[t.Award.ID][t.Round] = r
	}
	for _, t := range targets {
		if r, ok := fixed[t.key()]; ok {
			put(t, r)
		} else if !t.Over {
			put(t, &AwardResult{Entries: countAward(t.Award, d, t.Round), Top: maxAwardPlace})
		}
	}
	return res, nil
}

// storeAwardResults counts and stores the targets' winners inside tx. When
// replace is false, a target someone fixed meanwhile is left alone. actorID
// "" is the automatic fix; a recount passes the admin. It returns how many
// it stored.
func storeAwardResults(ctx context.Context, tx pgx.Tx, p *Period, targets []awardTarget, d *seasonAwardData, actorID string, replace bool) (int, error) {
	n := 0
	for _, t := range targets {
		if replace {
			if _, err := tx.Exec(ctx, `DELETE FROM award_results WHERE award_id = $1 AND target = $2`, t.Award.ID, t.ID); err != nil {
				return n, err
			}
		}
		tag, err := tx.Exec(ctx,
			`INSERT INTO award_results (award_id, target, period_id, round_id, top) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
			t.Award.ID, t.ID, p.ID, nullID(t.Round), maxAwardPlace)
		if err != nil {
			return n, err
		}
		if tag.RowsAffected() == 0 {
			continue // fixed meanwhile
		}
		var winners []string
		for i, e := range countAward(t.Award, d, t.Round) {
			var day any
			if !e.Day.IsZero() {
				day = e.Day
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO award_places (award_id, target, position, place, participant_id, partner_id, keys, day)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				t.Award.ID, t.ID, i, e.Place, e.PlayerID, nullID(e.PartnerID), e.Keys, day); err != nil {
				return n, err
			}
			if e.Place == 1 {
				name := d.Names[e.PlayerID]
				if e.PartnerID != "" {
					name += " & " + d.Names[e.PartnerID]
				}
				winners = append(winners, name)
			}
		}
		after := map[string]any{"period_id": p.ID, "round_id": t.Round, "winners": winners}
		if actorID == "" {
			// The automatic fix has no actor; audit() takes one, so insert directly.
			if _, err := tx.Exec(ctx,
				`INSERT INTO audit_log (tally_id, action, entity, entity_id, after) VALUES ($1, 'fix', 'award', $2, $3)`,
				p.TallyID, t.Award.ID, after); err != nil {
				return n, err
			}
		} else if err := audit(ctx, tx, p.TallyID, actorID, "recount", "award", t.Award.ID, nil, after); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RecountSeasonAward counts an award again for season p (every play day of it
// that's over, for a mabar award) from the data as it is now, replacing the
// stored winners.
func (s *Store) RecountSeasonAward(ctx context.Context, actorID string, board *Leaderboard, p *Period, a *SeasonAward) error {
	if p.Archived() {
		return ErrArchived
	}
	rounds, err := awardRounds(ctx, s.pool, p.ID)
	if err != nil {
		return err
	}
	targets := slices.DeleteFunc(awardTargets(p, rounds, []SeasonAward{*a}), func(t awardTarget) bool { return !t.Over })
	if len(targets) == 0 {
		return ErrSeasonNotEnded
	}
	d, err := loadAwardData(ctx, s.pool, board, p)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := storeAwardResults(ctx, tx, p, targets, d, actorID, true)
		return err
	})
}

// loadAwardResults reads the stored results of the awards in season p,
// keyed award id/target, with their places.
func loadAwardResults(ctx context.Context, q querier, awardIDs []string, periodID string) (map[string]*AwardResult, error) {
	out := map[string]*AwardResult{}
	rows, err := q.Query(ctx, `SELECT award_id, target, fixed_at, top FROM award_results WHERE award_id = ANY($1) AND period_id = $2`,
		awardIDs, periodID)
	if err != nil {
		return nil, err
	}
	var aid, target string
	var at time.Time
	var top int
	if _, err := pgx.ForEachRow(rows, []any{&aid, &target, &at, &top}, func() error {
		t := at
		out[aid+"/"+target] = &AwardResult{FixedAt: &t, Top: top}
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx,
		`SELECT pl.award_id, pl.target, pl.place, pl.participant_id, coalesce(pl.partner_id::text, ''), pl.keys, pl.day
		 FROM award_places pl JOIN award_results r ON r.award_id = pl.award_id AND r.target = pl.target
		 WHERE pl.award_id = ANY($1) AND r.period_id = $2 ORDER BY pl.award_id, pl.target, pl.position`, awardIDs, periodID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e AwardEntry
		var day *time.Time
		if err := rows.Scan(&aid, &target, &e.Place, &e.PlayerID, &e.PartnerID, &e.Keys, &day); err != nil {
			return nil, err
		}
		if day != nil {
			e.Day = *day
		}
		if r := out[aid+"/"+target]; r != nil {
			r.Entries = append(r.Entries, e)
		}
	}
	return out, rows.Err()
}

func participantNames(ctx context.Context, q querier, tallyID string) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT id, display_name FROM participants WHERE tally_id = $1`, tallyID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		names[id] = name
		return nil
	})
	return names, err
}

// loadAwardData reads what a season's awards count: finished matches,
// points-only plays (a win when they reach the season's target plus win
// bonus, else a loss), extra points, and who was present on which play day.
func loadAwardData(ctx context.Context, q querier, board *Leaderboard, p *Period) (*seasonAwardData, error) {
	d := &seasonAwardData{RoundDate: map[string]time.Time{}, RoundKind: map[string]string{}}
	var err error
	if d.Names, err = participantNames(ctx, q, p.TallyID); err != nil {
		return nil, err
	}

	rows, err := q.Query(ctx, `SELECT id, played_on, kind FROM rounds WHERE period_id = $1`, p.ID)
	if err != nil {
		return nil, err
	}
	var rid, kind string
	var on time.Time
	if _, err := pgx.ForEachRow(rows, []any{&rid, &on, &kind}, func() error { d.RoundDate[rid], d.RoundKind[rid] = on, kind; return nil }); err != nil {
		return nil, err
	}

	type timed struct {
		play awardPlay
		at   time.Time
	}
	var plays []timed
	var pid, side, result string
	var n int
	var at time.Time

	// Finished matches: one play per player, with their points from it.
	rows, err = q.Query(ctx,
		`SELECT m.id::text || '/' || ms.side, coalesce(m.round_id::text, ''), coalesce(ms.result, ''), mp.participant_id,
		   coalesce((SELECT sum(pa.points) FROM point_awards pa WHERE pa.match_id = m.id AND pa.participant_id = mp.participant_id), 0)::int,
		   m.created_at
		 FROM matches m JOIN match_sides ms ON ms.match_id = m.id
		 JOIN match_players mp ON mp.match_id = m.id AND mp.side = ms.side
		 WHERE m.period_id = $1 AND m.status = 'done'`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&side, &rid, &result, &pid, &n, &at}, func() error {
		res := resLoss
		switch result {
		case "win":
			res = resWin
		case "draw":
			res = resDraw
		}
		plays = append(plays, timed{awardPlay{Player: pid, Round: rid, Result: res, Points: n, Side: side}, at})
		return nil
	}); err != nil {
		return nil, err
	}

	// Points-only plays: a win when they reach the full score.
	mark, canWin := scoreLimit(board, p)
	rows, err = q.Query(ctx,
		`SELECT participant_id, coalesce(round_id::text, ''), points, created_at FROM point_awards WHERE period_id = $1 AND kind = 'score'`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid, &n, &at}, func() error {
		res := resLoss
		if canWin && n >= mark {
			res = resWin
		}
		plays = append(plays, timed{awardPlay{Player: pid, Round: rid, Result: res, Points: n}, at})
		return nil
	}); err != nil {
		return nil, err
	}
	slices.SortStableFunc(plays, func(a, b timed) int {
		if c := d.RoundDate[a.play.Round].Compare(d.RoundDate[b.play.Round]); c != 0 {
			return c
		}
		return a.at.Compare(b.at)
	})
	for _, t := range plays {
		d.Plays = append(d.Plays, t.play)
	}

	// Extra points: points, never a play.
	rows, err = q.Query(ctx,
		`SELECT participant_id, coalesce(round_id::text, ''), sum(points)::int FROM point_awards
		 WHERE period_id = $1 AND kind NOT IN ('score', 'match') GROUP BY 1, 2`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid, &n}, func() error {
		d.Extra = append(d.Extra, awardPoints{Player: pid, Round: rid, Points: n})
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx,
		`SELECT ra.participant_id, ra.round_id FROM round_attendance ra JOIN rounds r ON r.id = ra.round_id WHERE r.period_id = $1`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid}, func() error {
		d.Present = append(d.Present, awardPresence{Player: pid, Round: rid})
		return nil
	}); err != nil {
		return nil, err
	}
	return d, nil
}

// AwardWin is a fixed first place of one player in a season: Partner is
// the other half's name for pair awards.
type AwardWin struct {
	AwardID string
	Entry   AwardEntry
	Partner string
}

// PlayerAwardWins lists the stored first places (joint ones too) of a player
// in a season, season results first, then play days newest first.
func (s *Store) PlayerAwardWins(ctx context.Context, tallyID, periodID, playerID string) ([]AwardWin, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT pl.award_id, pl.participant_id, coalesce(pl.partner_id::text, ''), pl.keys, pl.day,
		        coalesce(CASE WHEN pl.participant_id = $3 THEN pp.display_name ELSE p1.display_name END, '')
		 FROM award_places pl
		 JOIN award_results r ON r.award_id = pl.award_id AND r.target = pl.target
		 JOIN awards a ON a.id = pl.award_id
		 JOIN participants p1 ON p1.id = pl.participant_id
		 LEFT JOIN participants pp ON pp.id = pl.partner_id
		 LEFT JOIN rounds rd ON rd.id = r.round_id
		 WHERE a.tally_id = $1 AND r.period_id = $2 AND pl.place = 1
		   AND (pl.participant_id = $3 OR pl.partner_id = $3)
		 ORDER BY rd.played_on DESC NULLS FIRST, pl.award_id`, tallyID, periodID, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AwardWin
	for rows.Next() {
		w := AwardWin{Entry: AwardEntry{Place: 1}}
		var day *time.Time
		if err := rows.Scan(&w.AwardID, &w.Entry.PlayerID, &w.Entry.PartnerID, &w.Entry.Keys, &day, &w.Partner); err != nil {
			return nil, err
		}
		if w.Entry.PartnerID == "" {
			w.Partner = ""
		}
		if day != nil {
			w.Entry.Day = *day
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
