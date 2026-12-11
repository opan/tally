package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrSeasonNotEnded: winners can only be recounted once the season is over.
var ErrSeasonNotEnded = errors.New("season has not ended")

// SeasonAwards is a season's Penghargaan: which awards are on, and the
// ranking of every award that fits the board, fixed or counted live.
type SeasonAwards struct {
	On      map[string]bool
	FixedAt *time.Time // set once the winners are stored (season ended)
	Results map[string][]AwardEntry
	Names   map[string]string
}

// AnyOn reports whether an admin turned at least one award on.
func (a *SeasonAwards) AnyOn() bool { return len(a.On) > 0 }

// seasonEnded is when the winners are fixed: after the end date, or archived.
func seasonEnded(p *Period) bool {
	s := p.Status()
	return s == SeasonEnded || s == SeasonArchived
}

// SeasonAwards loads a season's awards. When the season has ended and the
// winners aren't stored yet, it stores them first; when the season runs
// again (end date moved later, or unarchived) it drops stored winners. So
// nothing has to run at midnight. Live rankings are only counted when an
// award is on.
func (s *Store) SeasonAwards(ctx context.Context, board *Leaderboard, p *Period) (aw *SeasonAwards, fixedNow bool, err error) {
	aw = &SeasonAwards{On: map[string]bool{}, Results: map[string][]AwardEntry{}}
	if err := s.pool.QueryRow(ctx, `SELECT awards_fixed_at FROM periods WHERE id = $1`, p.ID).Scan(&aw.FixedAt); err != nil {
		return nil, false, err
	}
	ended := seasonEnded(p)
	switch {
	case ended && aw.FixedAt == nil:
		if fixedNow, err = s.fixAwards(ctx, board, p, ""); err != nil {
			return nil, false, err
		}
		if err := s.pool.QueryRow(ctx, `SELECT awards_fixed_at FROM periods WHERE id = $1`, p.ID).Scan(&aw.FixedAt); err != nil {
			return nil, false, err
		}
	case !ended && aw.FixedAt != nil:
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM season_award_places WHERE period_id = $1`, p.ID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE periods SET awards_fixed_at = NULL WHERE id = $1`, p.ID)
			return err
		}); err != nil {
			return nil, false, err
		}
		aw.FixedAt = nil
	}

	rows, err := s.pool.Query(ctx, `SELECT award FROM season_awards_on WHERE period_id = $1`, p.ID)
	if err != nil {
		return nil, false, err
	}
	on, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, err
	}
	for _, k := range on {
		if d, ok := awardDefByKey(k); ok && d.Fits(board) {
			aw.On[k] = true
		}
	}

	if aw.FixedAt != nil {
		aw.Results, aw.Names, err = loadAwardPlaces(ctx, s.pool, p.TallyID, p.ID)
		return aw, fixedNow, err
	}
	if !aw.AnyOn() {
		return aw, false, nil
	}
	d, err := loadAwardData(ctx, s.pool, board, p)
	if err != nil {
		return nil, false, err
	}
	aw.Names = d.Names
	for _, def := range boardAwards(board) {
		if aw.On[def.Key] {
			aw.Results[def.Key] = countAward(def, d)
		}
	}
	return aw, false, nil
}

// fixAwards counts every award that fits the board and stores the winners.
// actorID "" is the automatic fix at the season's end; an admin's recount
// passes their id. It reports false when another request fixed them first.
func (s *Store) fixAwards(ctx context.Context, board *Leaderboard, p *Period, actorID string) (bool, error) {
	done := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var fixed *time.Time
		if err := tx.QueryRow(ctx, `SELECT awards_fixed_at FROM periods WHERE id = $1 FOR UPDATE`, p.ID).Scan(&fixed); err != nil {
			return err
		}
		if fixed != nil && actorID == "" {
			return nil // fixed meanwhile
		}
		if _, err := tx.Exec(ctx, `DELETE FROM season_award_places WHERE period_id = $1`, p.ID); err != nil {
			return err
		}
		d, err := loadAwardData(ctx, tx, board, p)
		if err != nil {
			return err
		}
		summary := map[string][]string{}
		for _, def := range boardAwards(board) {
			for i, e := range countAward(def, d) {
				var partner, day any
				if e.PartnerID != "" {
					partner = e.PartnerID
				}
				if def.Key == AwardBestDay {
					day = e.Day
				}
				if _, err := tx.Exec(ctx,
					`INSERT INTO season_award_places (period_id, award, position, place, participant_id, partner_id, keys, day)
					 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
					p.ID, def.Key, i, e.Place, e.PlayerID, partner, e.Keys, day); err != nil {
					return err
				}
				if e.Place == 1 {
					summary[def.Key] = append(summary[def.Key], d.Names[e.PlayerID])
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE periods SET awards_fixed_at = now() WHERE id = $1`, p.ID); err != nil {
			return err
		}
		done = true
		action := "recount"
		if actorID == "" {
			// The automatic fix has no actor; audit() takes one, so insert directly.
			_, err := tx.Exec(ctx,
				`INSERT INTO audit_log (tally_id, action, entity, entity_id, after) VALUES ($1, 'fix', 'season_awards', $2, $3)`,
				p.TallyID, p.ID, map[string]any{"winners": summary})
			return err
		}
		return audit(ctx, tx, p.TallyID, actorID, action, "season_awards", p.ID, nil, map[string]any{"winners": summary})
	})
	return done, err
}

// RecountAwards counts an ended season's awards again from the data as it
// is now, replacing the stored winners.
func (s *Store) RecountAwards(ctx context.Context, actorID string, board *Leaderboard, p *Period) error {
	if !seasonEnded(p) {
		return ErrSeasonNotEnded
	}
	_, err := s.fixAwards(ctx, board, p, actorID)
	return err
}

// SetSeasonAwards stores which awards are on for a season that isn't
// archived. Keys that don't fit the board are dropped.
func (s *Store) SetSeasonAwards(ctx context.Context, tallyID, actorID string, board *Leaderboard, periodID string, keys []string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM periods WHERE tally_id = $1 AND id = $2 FOR UPDATE`,
			tallyID, periodID).Scan(&archived); err != nil {
			return err
		}
		if archived {
			return ErrArchived
		}
		rows, err := tx.Query(ctx, `SELECT award FROM season_awards_on WHERE period_id = $1 ORDER BY award`, periodID)
		if err != nil {
			return err
		}
		before, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		var after []string
		for _, def := range boardAwards(board) {
			for _, k := range keys {
				if k == def.Key {
					after = append(after, k)
					break
				}
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM season_awards_on WHERE period_id = $1`, periodID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO season_awards_on (period_id, award) SELECT $1, unnest($2::text[])`, periodID, after); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "update", "season_awards", periodID, map[string]any{"on": before}, map[string]any{"on": after})
	})
}

// loadAwardPlaces reads a season's stored winners, with today's names.
func loadAwardPlaces(ctx context.Context, q querier, tallyID, periodID string) (map[string][]AwardEntry, map[string]string, error) {
	rows, err := q.Query(ctx,
		`SELECT award, place, participant_id, coalesce(partner_id::text, ''), keys, day FROM season_award_places
		 WHERE period_id = $1 ORDER BY award, position`, periodID)
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]AwardEntry{}
	for rows.Next() {
		var key string
		var e AwardEntry
		var day *time.Time
		if err := rows.Scan(&key, &e.Place, &e.PlayerID, &e.PartnerID, &e.Keys, &day); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if day != nil {
			e.Day = *day
		}
		out[key] = append(out[key], e)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	names, err := participantNames(ctx, q, tallyID)
	return out, names, err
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

// loadAwardData reads what the awards count: finished matches, points-only
// plays (a win when they reach the season's target plus win bonus), points,
// and who was present on which play day.
func loadAwardData(ctx context.Context, q querier, board *Leaderboard, p *Period) (*seasonAwardData, error) {
	d := &seasonAwardData{Points: map[string]int{}, Present: map[string]map[string]bool{},
		DayPoints: map[string]map[string]int{}, RoundDate: map[string]time.Time{}}
	var err error
	if d.Names, err = participantNames(ctx, q, p.TallyID); err != nil {
		return nil, err
	}
	present := func(player, round string) {
		if d.Present[player] == nil {
			d.Present[player] = map[string]bool{}
		}
		d.Present[player][round] = true
	}

	rows, err := q.Query(ctx, `SELECT id, played_on FROM rounds WHERE period_id = $1`, p.ID)
	if err != nil {
		return nil, err
	}
	var rid string
	var on time.Time
	if _, err := pgx.ForEachRow(rows, []any{&rid, &on}, func() error { d.RoundDate[rid] = on; return nil }); err != nil {
		return nil, err
	}

	// Points: the season total, and per play day.
	rows, err = q.Query(ctx,
		`SELECT participant_id, coalesce(round_id::text, ''), sum(points) FROM point_awards WHERE period_id = $1 GROUP BY 1, 2`, p.ID)
	if err != nil {
		return nil, err
	}
	var pid string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid, &n}, func() error {
		d.Points[pid] += n
		if rid != "" {
			if d.DayPoints[pid] == nil {
				d.DayPoints[pid] = map[string]int{}
			}
			d.DayPoints[pid][rid] += n
			present(pid, rid)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx,
		`SELECT ra.participant_id, ra.round_id FROM round_attendance ra JOIN rounds r ON r.id = ra.round_id WHERE r.period_id = $1`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid}, func() error { present(pid, rid); return nil }); err != nil {
		return nil, err
	}

	// Finished matches: one play per player, and one pair per doubles side.
	rows, err = q.Query(ctx,
		`SELECT m.id, m.round_id, ms.side, ms.result = 'win', ms.points, mp.participant_id
		 FROM matches m JOIN match_sides ms ON ms.match_id = m.id
		 JOIN match_players mp ON mp.match_id = m.id AND mp.side = ms.side
		 WHERE m.period_id = $1 AND m.status = 'done' ORDER BY m.id, ms.side, mp.participant_id`, p.ID)
	if err != nil {
		return nil, err
	}
	type sideKey struct {
		match string
		side  int16
	}
	sides := map[sideKey]*awardPairPlay{}
	var order []sideKey
	var mid string
	var side int16
	var win bool
	if _, err := pgx.ForEachRow(rows, []any{&mid, &rid, &side, &win, &n, &pid}, func() error {
		d.Plays = append(d.Plays, awardPlay{Player: pid, Round: rid, Win: win})
		k := sideKey{mid, side}
		sp := sides[k]
		if sp == nil {
			sp = &awardPairPlay{Win: win, Points: n}
			sides[k] = sp
			order = append(order, k)
		}
		if sp.A == "" {
			sp.A = pid
		} else if sp.B == "" {
			sp.B = pid
		} else {
			sp.A = "-" // more than two on a side: not a pair
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, k := range order {
		if sp := sides[k]; sp.A != "-" && sp.B != "" {
			d.Pairs = append(d.Pairs, *sp)
		}
	}

	// Points-only plays: a win when they reach the full score.
	mark, canWin := scoreLimit(board, p)
	rows, err = q.Query(ctx,
		`SELECT participant_id, coalesce(round_id::text, ''), points FROM point_awards WHERE period_id = $1 AND kind = 'score'`, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&pid, &rid, &n}, func() error {
		d.Plays = append(d.Plays, awardPlay{Player: pid, Round: rid, Win: canWin && n >= mark})
		return nil
	}); err != nil {
		return nil, err
	}
	return d, nil
}
