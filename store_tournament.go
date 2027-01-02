package main

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Store side of RFC-009 (Turnamen internal), PR 1: tournaments, categories,
// their players and teams, and the team draw.

var (
	ErrTeamsFixed   = errors.New("teams are fixed")
	ErrQuota        = errors.New("players don't fit the quota")
	ErrNoQuota      = errors.New("the category has no quota")
	ErrTeamsUneven  = errors.New("a team isn't full")
	ErrNotSetup     = errors.New("the category has started")
	ErrSwapLevel    = errors.New("swap needs two players of one level in different teams")
	ErrTooMany      = errors.New("too many")
	ErrCategoryUsed = errors.New("category has players or teams")
)

const tournamentCols = `id, tally_id, name, starts_on, ends_on, venue, note, created_at`

func scanTournament(row pgx.Row) (*Tournament, error) {
	var t Tournament
	err := row.Scan(&t.ID, &t.TallyID, &t.Name, &t.StartsOn, &t.EndsOn, &t.Venue, &t.Note, &t.CreatedAt)
	return &t, err
}

func (s *Store) ListTournaments(ctx context.Context, tallyID string) ([]Tournament, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+tournamentCols+` FROM tournaments WHERE tally_id = $1 ORDER BY starts_on DESC, created_at DESC`, tallyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tournament
	for rows.Next() {
		t, err := scanTournament(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// TournamentOnlyTally reports whether the tally has a tournament and never had
// a season (RFC-009 §3.10).
func (s *Store) TournamentOnlyTally(ctx context.Context, tallyID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tournaments WHERE tally_id = $1)
		    AND NOT EXISTS (SELECT 1 FROM periods WHERE tally_id = $1)`, tallyID).Scan(&ok)
	return ok, err
}

func (s *Store) TournamentByID(ctx context.Context, tallyID, id string) (*Tournament, error) {
	return scanTournament(s.pool.QueryRow(ctx, `SELECT `+tournamentCols+` FROM tournaments WHERE tally_id = $1 AND id = $2`, tallyID, id))
}

func (s *Store) CreateTournament(ctx context.Context, actorID string, t *Tournament) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO tournaments (tally_id, name, starts_on, ends_on, venue, note, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at`,
			t.TallyID, t.Name, t.StartsOn, t.EndsOn, t.Venue, t.Note, nullID(actorID)).Scan(&t.ID, &t.CreatedAt); err != nil {
			return err
		}
		return audit(ctx, tx, t.TallyID, actorID, "create", "tournament", t.ID, nil, t)
	})
}

func (s *Store) UpdateTournament(ctx context.Context, actorID string, t *Tournament) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := scanTournament(tx.QueryRow(ctx, `SELECT `+tournamentCols+` FROM tournaments WHERE tally_id = $1 AND id = $2 FOR UPDATE`, t.TallyID, t.ID))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournaments SET name = $2, starts_on = $3, ends_on = $4, venue = $5, note = $6 WHERE id = $1`,
			t.ID, t.Name, t.StartsOn, t.EndsOn, t.Venue, t.Note); err != nil {
			return err
		}
		return audit(ctx, tx, t.TallyID, actorID, "update", "tournament", t.ID, before, t)
	})
}

// DeleteTournament removes a tournament whose categories haven't started.
func (s *Store) DeleteTournament(ctx context.Context, actorID string, t *Tournament) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var started bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tournament_categories WHERE tournament_id = $1 AND stage <> 'setup')`, t.ID).Scan(&started); err != nil {
			return err
		}
		if started {
			return ErrNotSetup
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tournaments WHERE tally_id = $1 AND id = $2`, t.TallyID, t.ID); err != nil {
			return err
		}
		return audit(ctx, tx, t.TallyID, actorID, "delete", "tournament", t.ID, t, nil)
	})
}

// ---- Categories -------------------------------------------------------------

const categoryCols = `c.id, c.tournament_id, c.position, c.name, c.team_size, c.partai, c.quota, c.pools, c.advance,
	c.all_partai, c.kind, c.stage, c.drawn_at, c.teams_fixed`

func scanCategory(row pgx.Row) (*TCategory, error) {
	var c TCategory
	var quota []byte
	if err := row.Scan(&c.ID, &c.TournamentID, &c.Position, &c.Name, &c.TeamSize, &c.Partai, &quota, &c.Pools, &c.Advance,
		&c.AllPartai, &c.Kind, &c.Stage, &c.DrawnAt, &c.TeamsFixed); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(quota, &c.Quota); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) ListCategories(ctx context.Context, tournamentID string) ([]TCategory, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+categoryCols+` FROM tournament_categories c WHERE c.tournament_id = $1 ORDER BY c.position, c.name`, tournamentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TCategory
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) CategoryByID(ctx context.Context, tournamentID, id string) (*TCategory, error) {
	return scanCategory(s.pool.QueryRow(ctx, `SELECT `+categoryCols+` FROM tournament_categories c WHERE c.tournament_id = $1 AND c.id = $2`, tournamentID, id))
}

func lockCategory(ctx context.Context, tx pgx.Tx, tournamentID, id string) (*TCategory, error) {
	return scanCategory(tx.QueryRow(ctx, `SELECT `+categoryCols+` FROM tournament_categories c WHERE c.tournament_id = $1 AND c.id = $2 FOR UPDATE`, tournamentID, id))
}

func quotaJSON(q []QuotaLevel) string {
	if q == nil {
		q = []QuotaLevel{}
	}
	b, _ := json.Marshal(q)
	return string(b)
}

func (s *Store) CreateCategory(ctx context.Context, tallyID, actorID string, c *TCategory) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tournament_categories WHERE tournament_id = $1`, c.TournamentID).Scan(&n); err != nil {
			return err
		}
		if n >= maxCategories {
			return ErrTooMany
		}
		c.Position, c.Stage = n, StageSetup
		if err := tx.QueryRow(ctx,
			`INSERT INTO tournament_categories (tournament_id, position, name, team_size, partai, quota, pools, advance, all_partai, kind)
			 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10) RETURNING id`,
			c.TournamentID, c.Position, c.Name, c.TeamSize, c.Partai, quotaJSON(c.Quota), c.Pools, c.Advance, c.AllPartai, c.Kind).Scan(&c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "create", "tournament_category", c.ID, nil, c)
	})
}

// UpdateCategory saves a category's settings. Once teams are fixed the team
// size, partai and quota stay; teams in a pool that no longer exists move to
// the first.
func (s *Store) UpdateCategory(ctx context.Context, tallyID, actorID string, c *TCategory) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if before.Stage != StageSetup {
			return ErrNotSetup
		}
		if before.Fixed() && (c.TeamSize != before.TeamSize || c.Partai != before.Partai || quotaString(c.Quota) != quotaString(before.Quota)) {
			return ErrTeamsFixed
		}
		if _, err := tx.Exec(ctx,
			`UPDATE tournament_categories SET name = $2, team_size = $3, partai = $4, quota = $5::jsonb, pools = $6, advance = $7,
			 all_partai = $8, kind = $9 WHERE id = $1`,
			c.ID, c.Name, c.TeamSize, c.Partai, quotaJSON(c.Quota), c.Pools, c.Advance, c.AllPartai, c.Kind); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_teams SET pool = 0 WHERE category_id = $1 AND pool >= $2`, c.ID, len(c.Pools)); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "update", "tournament_category", c.ID, before, c)
	})
}

func (s *Store) DeleteCategory(ctx context.Context, tallyID, actorID string, c *TCategory) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if before.Stage != StageSetup {
			return ErrNotSetup
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tournament_categories WHERE id = $1`, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "delete", "tournament_category", c.ID, before, nil)
	})
}

// ---- Players and teams ------------------------------------------------------

// CategoryPlayers lists a category's players, by level (the quota's order
// first) then name.
func (s *Store) CategoryPlayers(ctx context.Context, c *TCategory) ([]TPlayer, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT tp.participant_id, p.display_name, tp.level, coalesce(tp.team_id::text, ''), coalesce(tp.draw_order, 0)
		 FROM tournament_players tp JOIN participants p ON p.id = tp.participant_id
		 WHERE tp.category_id = $1 ORDER BY lower(p.display_name)`, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TPlayer
	for rows.Next() {
		var p TPlayer
		if err := rows.Scan(&p.ParticipantID, &p.Name, &p.Level, &p.TeamID, &p.DrawOrder); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortByLevel(c, out)
	return out, nil
}

// sortByLevel orders players by the quota's levels (others after, by name),
// keeping the name order within a level.
func sortByLevel(c *TCategory, ps []TPlayer) {
	rank := map[string]int{}
	for i, q := range c.Quota {
		rank[q.Level] = i
	}
	r := func(l string) int {
		if i, ok := rank[l]; ok {
			return i
		}
		return len(rank)
	}
	slices.SortStableFunc(ps, func(a, b TPlayer) int {
		if x, y := r(a.Level), r(b.Level); x != y {
			return x - y
		}
		if a.Level != b.Level {
			return strings.Compare(a.Level, b.Level)
		}
		return 0
	})
}

// CategoryTeams lists the teams with their players.
func (s *Store) CategoryTeams(ctx context.Context, c *TCategory, players []TPlayer) ([]TTeam, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, position, name, pool, coalesce(captain_id::text, '') FROM tournament_teams WHERE category_id = $1 ORDER BY position`, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TTeam
	idx := map[string]int{}
	for rows.Next() {
		var t TTeam
		if err := rows.Scan(&t.ID, &t.Position, &t.Name, &t.Pool, &t.CaptainID); err != nil {
			return nil, err
		}
		idx[t.ID] = len(out)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range players {
		if i, ok := idx[p.TeamID]; ok {
			out[i].Players = append(out[i].Players, p)
		}
	}
	return out, nil
}

// PlayerEntry is one line of the add-players form: a name and a level.
type PlayerEntry struct {
	Name  string
	Level string
}

// AddCategoryPlayers adds players by name. A name on the tally's list
// (case-insensitive) is that player; a new name becomes a guest. A player
// already in the category gets the new level. It returns how many were new
// to the tally.
func (s *Store) AddCategoryPlayers(ctx context.Context, tallyID, actorID string, c *TCategory, entries []PlayerEntry) (guests int, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		guests = 0
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Fixed() {
			return ErrTeamsFixed
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tournament_players WHERE category_id = $1`, c.ID).Scan(&n); err != nil {
			return err
		}
		for _, e := range entries {
			var pid string
			err := tx.QueryRow(ctx, `SELECT id FROM participants WHERE tally_id = $1 AND lower(display_name) = lower($2)`, tallyID, e.Name).Scan(&pid)
			if errors.Is(err, pgx.ErrNoRows) {
				if err := tx.QueryRow(ctx,
					`INSERT INTO participants (tally_id, display_name, membership) VALUES ($1, $2, $3) RETURNING id`,
					tallyID, e.Name, Guest).Scan(&pid); err != nil {
					return err
				}
				if err := audit(ctx, tx, tallyID, actorID, "create", "participant", pid, nil,
					Participant{ID: pid, Name: e.Name, Active: true, Profile: Profile{Membership: Guest}}); err != nil {
					return err
				}
				guests++
			} else if err != nil {
				return err
			}
			var inserted bool
			if err := tx.QueryRow(ctx,
				`INSERT INTO tournament_players (category_id, participant_id, level) VALUES ($1, $2, $3)
				 ON CONFLICT (category_id, participant_id) DO UPDATE SET level = EXCLUDED.level
				 RETURNING xmax = 0`, c.ID, pid, e.Level).Scan(&inserted); err != nil {
				return err
			}
			if inserted {
				n++
			}
			if n > maxCategoryPlayers {
				return ErrTooMany
			}
		}
		return audit(ctx, tx, tallyID, actorID, "add_players", "tournament_category", c.ID, nil, entries)
	})
	return guests, err
}

// PlayerEdit is one row of the players table: the level, the team ("" = none)
// and whether to take the player out.
type PlayerEdit struct {
	ParticipantID string
	Level         string
	TeamID        string
	Remove        bool
}

// SaveCategoryPlayers applies the players table. Teams must belong to the
// category, and a team can't get more players than the category's team size.
func (s *Store) SaveCategoryPlayers(ctx context.Context, tallyID, actorID string, c *TCategory, edits []PlayerEdit) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Fixed() {
			return ErrTeamsFixed
		}
		for _, e := range edits {
			if e.Remove {
				if _, err := tx.Exec(ctx, `DELETE FROM tournament_players WHERE category_id = $1 AND participant_id = $2`, c.ID, e.ParticipantID); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx,
				`UPDATE tournament_players SET level = $3, team_id = (SELECT id FROM tournament_teams WHERE category_id = $1 AND id::text = $4),
				        draw_order = CASE WHEN team_id::text IS NOT DISTINCT FROM nullif($4, '') THEN draw_order END
				 WHERE category_id = $1 AND participant_id = $2`, c.ID, e.ParticipantID, e.Level, e.TeamID); err != nil {
				return err
			}
		}
		var over bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM tournament_players WHERE category_id = $1 AND team_id IS NOT NULL
			                GROUP BY team_id HAVING count(*) > $2)`, c.ID, cur.TeamSize).Scan(&over); err != nil {
			return err
		}
		if over {
			return ErrTeamsUneven
		}
		return audit(ctx, tx, tallyID, actorID, "save_players", "tournament_category", c.ID, nil, edits)
	})
}

// SetTeamCount adds empty teams, or removes the last ones (their players go
// back to no team), until the category has n.
func (s *Store) SetTeamCount(ctx context.Context, tallyID, actorID string, c *TCategory, n int) error {
	if n < 0 || n > maxTeams {
		return ErrTooMany
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Fixed() {
			return ErrTeamsFixed
		}
		var have int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tournament_teams WHERE category_id = $1`, c.ID).Scan(&have); err != nil {
			return err
		}
		for i := have; i < n; i++ {
			// New teams fill the pools in turn: A, B, A, B, ...
			if _, err := tx.Exec(ctx, `INSERT INTO tournament_teams (category_id, position, pool) VALUES ($1, $2, $3)`,
				c.ID, i, i%len(cur.Pools)); err != nil {
				return err
			}
		}
		if n < have {
			if _, err := tx.Exec(ctx, `DELETE FROM tournament_teams WHERE category_id = $1 AND position >= $2`, c.ID, n); err != nil {
				return err
			}
		}
		return audit(ctx, tx, tallyID, actorID, "team_count", "tournament_category", c.ID, have, n)
	})
}

// TeamEdit is one row of the teams table.
type TeamEdit struct {
	ID        string
	Name      string
	Pool      int
	CaptainID string
}

// SaveTeams saves team names, pools and captains. These can change until the
// category starts, also after the teams are fixed. A captain must be in the team.
func (s *Store) SaveTeams(ctx context.Context, tallyID, actorID string, c *TCategory, edits []TeamEdit) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Stage != StageSetup {
			return ErrNotSetup
		}
		for _, e := range edits {
			if e.Pool < 0 || e.Pool >= len(cur.Pools) {
				e.Pool = 0
			}
			if _, err := tx.Exec(ctx,
				`UPDATE tournament_teams SET name = $3, pool = $4,
				        captain_id = (SELECT participant_id FROM tournament_players WHERE category_id = $1 AND team_id = $2 AND participant_id::text = $5)
				 WHERE category_id = $1 AND id = $2`, c.ID, e.ID, e.Name, e.Pool, e.CaptainID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, tallyID, actorID, "save_teams", "tournament_category", c.ID, nil, edits)
	})
}

// DrawTeams runs the team draw (Undi tim): every player whose level is in the
// quota goes into a team at random, filling each team to its quota. A redraw
// replaces the last draw. Captains go, since teams change.
func (s *Store) DrawTeams(ctx context.Context, tallyID, actorID string, c *TCategory, rng *rand.Rand) ([]quotaProblem, error) {
	var problems []quotaProblem
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Fixed() {
			return ErrTeamsFixed
		}
		if len(cur.Quota) == 0 {
			return ErrNoQuota
		}
		players, teams, err := drawInputs(ctx, tx, cur)
		if err != nil {
			return err
		}
		if problems = checkQuota(cur.Quota, len(teams), players); len(problems) > 0 || len(teams) == 0 {
			return ErrQuota
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_players SET team_id = NULL, draw_order = NULL WHERE category_id = $1`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_teams SET captain_id = NULL WHERE category_id = $1`, c.ID); err != nil {
			return err
		}
		as := drawTeams(cur.Quota, teams, players, rng)
		for _, a := range as {
			if _, err := tx.Exec(ctx, `UPDATE tournament_players SET team_id = $3, draw_order = $4 WHERE category_id = $1 AND participant_id = $2`,
				c.ID, a.ParticipantID, a.TeamID, a.Order); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_categories SET drawn_at = now() WHERE id = $1`, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "draw", "tournament_category", c.ID, nil, as)
	})
	return problems, err
}

func drawInputs(ctx context.Context, tx pgx.Tx, c *TCategory) ([]TPlayer, []TTeam, error) {
	rows, err := tx.Query(ctx, `SELECT participant_id, level FROM tournament_players WHERE category_id = $1`, c.ID)
	if err != nil {
		return nil, nil, err
	}
	var players []TPlayer
	var p TPlayer
	if _, err := pgx.ForEachRow(rows, []any{&p.ParticipantID, &p.Level}, func() error {
		players = append(players, p)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(ctx, `SELECT id FROM tournament_teams WHERE category_id = $1 ORDER BY position`, c.ID)
	if err != nil {
		return nil, nil, err
	}
	var teams []TTeam
	var id string
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error {
		teams = append(teams, TTeam{ID: id})
		return nil
	}); err != nil {
		return nil, nil, err
	}
	return players, teams, nil
}

// SwapPlayers swaps two players of the same level between their teams.
func (s *Store) SwapPlayers(ctx context.Context, tallyID, actorID string, c *TCategory, a, b string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Fixed() {
			return ErrTeamsFixed
		}
		type pl struct{ level, team string }
		get := func(id string) (pl, error) {
			var p pl
			err := tx.QueryRow(ctx, `SELECT level, coalesce(team_id::text, '') FROM tournament_players WHERE category_id = $1 AND participant_id::text = $2`,
				c.ID, id).Scan(&p.level, &p.team)
			return p, err
		}
		pa, err := get(a)
		if err != nil {
			return err
		}
		pb, err := get(b)
		if err != nil {
			return err
		}
		if a == b || pa.level != pb.level || pa.team == pb.team {
			return ErrSwapLevel
		}
		if _, err := tx.Exec(ctx,
			`UPDATE tournament_players SET team_id = CASE participant_id WHEN $2::uuid THEN nullif($5, '')::uuid ELSE nullif($4, '')::uuid END,
			        draw_order = CASE participant_id WHEN $2::uuid THEN (SELECT draw_order FROM tournament_players WHERE category_id = $1 AND participant_id = $3::uuid)
			                                          ELSE (SELECT draw_order FROM tournament_players WHERE category_id = $1 AND participant_id = $2::uuid) END
			 WHERE category_id = $1 AND participant_id IN ($2::uuid, $3::uuid)`, c.ID, a, b, pa.team, pb.team); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_teams SET captain_id = NULL WHERE category_id = $1 AND captain_id IN ($2::uuid, $3::uuid)`, c.ID, a, b); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "swap", "tournament_category", c.ID, nil, map[string]string{"a": a, "b": b})
	})
}

// FixTeams (Tetapkan tim) fixes the teams: every team is full, and every
// player is in a team. UnfixTeams opens them again until the category starts.
func (s *Store) FixTeams(ctx context.Context, tallyID, actorID string, c *TCategory, fixed bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		cur, err := lockCategory(ctx, tx, c.TournamentID, c.ID)
		if err != nil {
			return err
		}
		if cur.Stage != StageSetup {
			return ErrNotSetup
		}
		if fixed {
			var teams, bad int
			if err := tx.QueryRow(ctx,
				`SELECT (SELECT count(*) FROM tournament_teams WHERE category_id = $1),
				        (SELECT count(*) FROM tournament_teams t WHERE t.category_id = $1
				           AND (SELECT count(*) FROM tournament_players p WHERE p.team_id = t.id) <> $2)
				      + (SELECT count(*) FROM tournament_players WHERE category_id = $1 AND team_id IS NULL)`,
				c.ID, cur.TeamSize).Scan(&teams, &bad); err != nil {
				return err
			}
			if teams < 2 || bad > 0 {
				return ErrTeamsUneven
			}
		}
		var at *time.Time
		if fixed {
			now := time.Now()
			at = &now
		}
		if _, err := tx.Exec(ctx, `UPDATE tournament_categories SET teams_fixed = $2 WHERE id = $1`, c.ID, at); err != nil {
			return err
		}
		action := "fix_teams"
		if !fixed {
			action = "unfix_teams"
		}
		return audit(ctx, tx, tallyID, actorID, action, "tournament_category", c.ID, nil, nil)
	})
}
