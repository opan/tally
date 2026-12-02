package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// RFC-006: what a tally's admins know about each player (level, gender,
// member or guest), and the tally's own level scale. Only admin pages load
// these: ListParticipants and ParticipantByID leave Profile empty, so a
// public page can't show it by mistake.

const (
	maxLevels   = 10
	maxLevelLen = 10

	GenderMale   = "m"
	GenderFemale = "f"

	Member = "member"
	Guest  = "guest"
)

// defaultLevels is what "Pakai A+, A, B+, B, C" sets up, strongest first.
var defaultLevels = []string{"A+", "A", "B+", "B", "C"}

var (
	ErrBadProfile    = errors.New("unknown gender or status")
	ErrUnknownLevel  = errors.New("level not in the tally's list")
	ErrLevelExists   = errors.New("level exists")
	ErrTooManyLevels = errors.New("too many levels")
)

// Profile is a player's optional details; "" means not set.
type Profile struct {
	Level      string `json:",omitempty"`
	Gender     string `json:",omitempty"` // GenderMale, GenderFemale
	Membership string `json:",omitempty"` // Member, Guest
}

func validGender(g string) bool     { return g == "" || g == GenderMale || g == GenderFemale }
func validMembership(m string) bool { return m == "" || m == Member || m == Guest }

// cleanLevel trims and collapses spaces in a level name typed in Setelan.
func cleanLevel(s string) string { return strings.Join(strings.Fields(s), " ") }

func levelIndex(levels []string, name string) int {
	return slices.IndexFunc(levels, func(l string) bool { return strings.EqualFold(l, name) })
}

// ListRoster is ListParticipants with each player's Profile, for the Pemain
// page.
func (s *Store) ListRoster(ctx context.Context, tallyID string) ([]Participant, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, display_name, active, level, gender, membership FROM participants
		 WHERE tally_id = $1 ORDER BY active DESC, lower(display_name)`, tallyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Participant, error) {
		var p Participant
		err := row.Scan(&p.ID, &p.Name, &p.Active, &p.Level, &p.Gender, &p.Membership)
		return p, err
	})
}

// TallyLevels is the tally's level scale, strongest first; nil when none is
// set up.
func (s *Store) TallyLevels(ctx context.Context, tallyID string) ([]string, error) {
	var levels []string
	err := s.pool.QueryRow(ctx, `SELECT levels FROM tallies WHERE id = $1`, tallyID).Scan(&levels)
	return levels, err
}

// LevelRow is a level in Setelan with how many players have it.
type LevelRow struct {
	Name    string
	Players int
}

func (s *Store) LevelRows(ctx context.Context, tallyID string) ([]LevelRow, error) {
	levels, err := s.TallyLevels(ctx, tallyID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT level, count(*) FROM participants WHERE tally_id = $1 AND level <> '' GROUP BY level`, tallyID)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	var name string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&name, &n}, func() error { counts[name] = n; return nil }); err != nil {
		return nil, err
	}
	out := make([]LevelRow, len(levels))
	for i, l := range levels {
		out[i] = LevelRow{Name: l, Players: counts[l]}
	}
	return out, nil
}

// SetParticipantProfile saves a player's level, gender and status. The level
// must be one of the tally's (ErrUnknownLevel) or "".
func (s *Store) SetParticipantProfile(ctx context.Context, tallyID, actorID, id string, p Profile) error {
	if !validGender(p.Gender) || !validMembership(p.Membership) {
		return ErrBadProfile
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		levels, err := lockLevels(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		if p.Level != "" && !slices.Contains(levels, p.Level) {
			return ErrUnknownLevel
		}
		before, err := s.participant(ctx, tx, tallyID, id)
		if err != nil {
			return err
		}
		if before.Profile == p {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`UPDATE participants SET level = $3, gender = $4, membership = $5 WHERE tally_id = $1 AND id = $2`,
			tallyID, id, p.Level, p.Gender, p.Membership); err != nil {
			return err
		}
		after := *before
		after.Profile = p
		return audit(ctx, tx, tallyID, actorID, "update", "participant", id, before, after)
	})
}

// lockLevels reads the tally's levels and locks the tally row, so level edits
// and players being given a level don't race.
func lockLevels(ctx context.Context, tx pgx.Tx, tallyID string) ([]string, error) {
	var levels []string
	err := tx.QueryRow(ctx, `SELECT levels FROM tallies WHERE id = $1 FOR UPDATE`, tallyID).Scan(&levels)
	return levels, err
}

// levelsAudit is the audit snapshot of a level change: the list, and on the
// after side how many players were renamed or cleared with it.
type levelsAudit struct {
	Levels  []string `json:"levels"`
	Level   string   `json:"level,omitempty"`
	Players int      `json:"players,omitempty"`
}

// editLevels runs change on the tally's locked levels and saves the result.
// change returns the new list and, for a rename or removal, the level and its
// new name ("" clears it from players).
func (s *Store) editLevels(ctx context.Context, tallyID, actorID string,
	change func(levels []string) (next []string, from, to string, err error)) (players int, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		levels, err := lockLevels(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		next, from, to, err := change(slices.Clone(levels))
		if err != nil {
			return err
		}
		if len(next) > maxLevels {
			return ErrTooManyLevels
		}
		if next == nil {
			next = []string{}
		}
		if _, err := tx.Exec(ctx, `UPDATE tallies SET levels = $2 WHERE id = $1`, tallyID, next); err != nil {
			return err
		}
		if from != "" {
			tag, err := tx.Exec(ctx, `UPDATE participants SET level = $3 WHERE tally_id = $1 AND level = $2`, tallyID, from, to)
			if err != nil {
				return err
			}
			players = int(tag.RowsAffected())
		}
		return audit(ctx, tx, tallyID, actorID, "update", "levels", tallyID,
			levelsAudit{Levels: levels}, levelsAudit{Levels: next, Level: from, Players: players})
	})
	return players, err
}

// AddLevel adds a level at the end of the list (the weakest).
func (s *Store) AddLevel(ctx context.Context, tallyID, actorID, name string) error {
	_, err := s.editLevels(ctx, tallyID, actorID, func(levels []string) ([]string, string, string, error) {
		if levelIndex(levels, name) >= 0 {
			return nil, "", "", ErrLevelExists
		}
		return append(levels, name), "", "", nil
	})
	return err
}

// UseDefaultLevels sets up A+, A, B+, B, C on a tally with no levels yet.
func (s *Store) UseDefaultLevels(ctx context.Context, tallyID, actorID string) error {
	_, err := s.editLevels(ctx, tallyID, actorID, func(levels []string) ([]string, string, string, error) {
		if len(levels) > 0 {
			return nil, "", "", ErrLevelExists
		}
		return slices.Clone(defaultLevels), "", "", nil
	})
	return err
}

// RenameLevel renames a level on the list and on every player who has it.
func (s *Store) RenameLevel(ctx context.Context, tallyID, actorID, old, name string) (int, error) {
	return s.editLevels(ctx, tallyID, actorID, func(levels []string) ([]string, string, string, error) {
		i := slices.Index(levels, old)
		if i < 0 {
			return nil, "", "", pgx.ErrNoRows
		}
		if j := levelIndex(levels, name); j >= 0 && j != i {
			return nil, "", "", ErrLevelExists
		}
		if levels[i] == name {
			return levels, "", "", nil
		}
		levels[i] = name
		return levels, old, name, nil
	})
}

// MoveLevel moves a level one place up (stronger) or down.
func (s *Store) MoveLevel(ctx context.Context, tallyID, actorID, name string, up bool) error {
	_, err := s.editLevels(ctx, tallyID, actorID, func(levels []string) ([]string, string, string, error) {
		i := slices.Index(levels, name)
		if i < 0 {
			return nil, "", "", pgx.ErrNoRows
		}
		j := i + 1
		if up {
			j = i - 1
		}
		if j >= 0 && j < len(levels) {
			levels[i], levels[j] = levels[j], levels[i]
		}
		return levels, "", "", nil
	})
	return err
}

// DeleteLevel removes a level and clears it from the players who had it;
// it returns how many.
func (s *Store) DeleteLevel(ctx context.Context, tallyID, actorID, name string) (int, error) {
	return s.editLevels(ctx, tallyID, actorID, func(levels []string) ([]string, string, string, error) {
		i := slices.Index(levels, name)
		if i < 0 {
			return nil, "", "", pgx.ErrNoRows
		}
		return slices.Delete(levels, i, i+1), name, "", nil
	})
}

// --- RFC-006 PR 2: many players at once ---

// maxRosterBatch caps a bulk edit and the rows of a member list import.
const maxRosterBatch = 1000

// noLevel is the "not set" choice in the Pemain filters and the bulk bar; a
// level can't be named "-".
const noLevel = "-"

// ProfileChange is a bulk edit: a nil field stays as each player has it.
type ProfileChange struct {
	Level      *string
	Gender     *string
	Membership *string
}

func (c ProfileChange) empty() bool { return c.Level == nil && c.Gender == nil && c.Membership == nil }

func (c ProfileChange) apply(p Profile) Profile {
	if c.Level != nil {
		p.Level = *c.Level
	}
	if c.Gender != nil {
		p.Gender = *c.Gender
	}
	if c.Membership != nil {
		p.Membership = *c.Membership
	}
	return p
}

// rosterEntry is one player in a bulk change's audit entry.
type rosterEntry struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Profile `json:"profile"`
}

// rosterLocked loads the tally's players with their profiles and locks them.
func rosterLocked(ctx context.Context, tx pgx.Tx, tallyID string) ([]Participant, error) {
	rows, err := tx.Query(ctx,
		`SELECT id, display_name, active, level, gender, membership FROM participants
		 WHERE tally_id = $1 ORDER BY lower(display_name) FOR UPDATE`, tallyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Participant, error) {
		var p Participant
		err := row.Scan(&p.ID, &p.Name, &p.Active, &p.Level, &p.Gender, &p.Membership)
		return p, err
	})
}

func setProfile(ctx context.Context, tx pgx.Tx, tallyID, id string, p Profile) error {
	_, err := tx.Exec(ctx,
		`UPDATE participants SET level = $3, gender = $4, membership = $5 WHERE tally_id = $1 AND id = $2`,
		tallyID, id, p.Level, p.Gender, p.Membership)
	return err
}

// BulkSetProfile applies c to the given players of the tally (ids from other
// tallies are ignored) and returns how many changed. The change is audited as
// one entry listing each player before and after.
func (s *Store) BulkSetProfile(ctx context.Context, tallyID, actorID string, ids []string, c ProfileChange) (int, error) {
	if (c.Gender != nil && !validGender(*c.Gender)) || (c.Membership != nil && !validMembership(*c.Membership)) {
		return 0, ErrBadProfile
	}
	pick := map[string]bool{}
	for _, id := range ids {
		pick[id] = true
	}
	changed := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		levels, err := lockLevels(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		if c.Level != nil && *c.Level != "" && !slices.Contains(levels, *c.Level) {
			return ErrUnknownLevel
		}
		players, err := rosterLocked(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		var before, after []rosterEntry
		for _, p := range players {
			if !pick[p.ID] {
				continue
			}
			next := c.apply(p.Profile)
			if next == p.Profile {
				continue
			}
			if err := setProfile(ctx, tx, tallyID, p.ID, next); err != nil {
				return err
			}
			before = append(before, rosterEntry{ID: p.ID, Name: p.Name, Profile: p.Profile})
			after = append(after, rosterEntry{ID: p.ID, Name: p.Name, Profile: next})
		}
		changed = len(after)
		if changed == 0 {
			return nil
		}
		return audit(ctx, tx, tallyID, actorID, "update", "players", tallyID, before, after)
	})
	return changed, err
}

// RosterRow is one row of a member list import. An empty field leaves the
// player's value as it is.
type RosterRow struct {
	Name string
	Profile
}

// rosterItem is a player the import adds or changes.
type rosterItem struct {
	ID     string // "" for a new player
	Name   string // the player's name in tally (an existing player keeps theirs)
	Before Profile
	After  Profile
}

// rosterPlan is what a member list import will do.
type rosterPlan struct {
	New     []rosterItem
	Changed []rosterItem
	Same    int // rows that match a player and change nothing
}

// planRoster matches rows to players by name (case and spaces ignored, as
// adding players does) and works out each change. Every level must already be
// one of levels (ErrUnknownLevel).
func planRoster(players []Participant, levels []string, rows []RosterRow) (rosterPlan, error) {
	var plan rosterPlan
	byName := map[string]Participant{}
	for _, p := range players {
		byName[strings.ToLower(normName(p.Name))] = p
	}
	merge := func(p Profile, row Profile) Profile {
		if row.Level != "" {
			p.Level = row.Level
		}
		if row.Gender != "" {
			p.Gender = row.Gender
		}
		if row.Membership != "" {
			p.Membership = row.Membership
		}
		return p
	}
	for _, row := range rows {
		if !validGender(row.Gender) || !validMembership(row.Membership) {
			return rosterPlan{}, ErrBadProfile
		}
		if row.Level != "" && !slices.Contains(levels, row.Level) {
			return rosterPlan{}, ErrUnknownLevel
		}
		p, ok := byName[strings.ToLower(row.Name)]
		if !ok {
			plan.New = append(plan.New, rosterItem{Name: row.Name, After: row.Profile})
			continue
		}
		next := merge(p.Profile, row.Profile)
		if next == p.Profile {
			plan.Same++
			continue
		}
		plan.Changed = append(plan.Changed, rosterItem{ID: p.ID, Name: p.Name, Before: p.Profile, After: next})
	}
	return plan, nil
}

// PlanRoster is planRoster against the tally as it is now, for the preview.
func (s *Store) PlanRoster(ctx context.Context, tallyID string, rows []RosterRow) (rosterPlan, error) {
	players, err := s.ListRoster(ctx, tallyID)
	if err != nil {
		return rosterPlan{}, err
	}
	levels, err := s.TallyLevels(ctx, tallyID)
	if err != nil {
		return rosterPlan{}, err
	}
	return planRoster(players, levels, rows)
}

// ImportRoster adds and updates players from a member list in one
// transaction, planned again against the locked tally, and audits it as one
// entry. A name added by someone else meanwhile gives ErrNameTaken.
func (s *Store) ImportRoster(ctx context.Context, tallyID, actorID string, rows []RosterRow, file string) (rosterPlan, error) {
	var plan rosterPlan
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		levels, err := lockLevels(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		players, err := rosterLocked(ctx, tx, tallyID)
		if err != nil {
			return err
		}
		if plan, err = planRoster(players, levels, rows); err != nil {
			return err
		}
		added := make([]rosterEntry, 0, len(plan.New))
		for i, it := range plan.New {
			var id string
			err := tx.QueryRow(ctx,
				`INSERT INTO participants (tally_id, display_name, level, gender, membership) VALUES ($1, $2, $3, $4, $5)
				 ON CONFLICT (tally_id, lower(display_name)) DO NOTHING RETURNING id`,
				tallyID, it.Name, it.After.Level, it.After.Gender, it.After.Membership).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNameTaken
			}
			if err != nil {
				return err
			}
			plan.New[i].ID = id
			added = append(added, rosterEntry{ID: id, Name: it.Name, Profile: it.After})
		}
		var before, after []rosterEntry
		for _, it := range plan.Changed {
			if err := setProfile(ctx, tx, tallyID, it.ID, it.After); err != nil {
				return err
			}
			before = append(before, rosterEntry{ID: it.ID, Name: it.Name, Profile: it.Before})
			after = append(after, rosterEntry{ID: it.ID, Name: it.Name, Profile: it.After})
		}
		if len(added) == 0 && len(after) == 0 {
			return nil
		}
		return audit(ctx, tx, tallyID, actorID, "import", "players", tallyID,
			map[string]any{"changed": before},
			map[string]any{"file": file, "added": added, "changed": after})
	})
	return plan, err
}
