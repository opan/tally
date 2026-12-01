package main

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Voting on a season (RFC-010).

const (
	PollDraft  = "draft"
	PollOpen   = "open"
	PollClosed = "closed"

	maxPollTitleLen = 80
	maxPollDescLen  = 500
)

var (
	ErrPollClosed     = errors.New("poll is not open")
	ErrPollState      = errors.New("poll already in that state")
	ErrNotVoter       = errors.New("account can't vote in this poll")
	ErrBadNominee     = errors.New("not a nominee of this poll")
	ErrFewNominees    = errors.New("a poll needs at least two nominees")
	ErrNomineeVoted   = errors.New("nominee has votes")
	ErrPollClosesPast = errors.New("closing time has passed")
)

type Poll struct {
	ID          string
	TallyID     string
	PeriodID    string
	Title       string
	Description string
	Status      string
	LiveResults bool
	PublicVotes bool
	ClosesAt    *time.Time
	OpenedAt    *time.Time
	ClosedAt    *time.Time
	CreatedAt   time.Time
}

func (p Poll) Draft() bool { return p.Status == PollDraft }
func (p Poll) Open() bool {
	return p.Status == PollOpen && (p.ClosesAt == nil || p.ClosesAt.After(time.Now()))
}
func (p Poll) Closed() bool { return !p.Draft() && !p.Open() }

const pollCols = `id, tally_id, period_id, title, description, status, live_results, public_votes, closes_at, opened_at, closed_at, created_at`

func scanPoll(row pgx.Row) (*Poll, error) {
	p := &Poll{}
	err := row.Scan(&p.ID, &p.TallyID, &p.PeriodID, &p.Title, &p.Description, &p.Status, &p.LiveResults, &p.PublicVotes,
		&p.ClosesAt, &p.OpenedAt, &p.ClosedAt, &p.CreatedAt)
	return p, err
}

// PollInput is what the poll form sets.
type PollInput struct {
	Title       string
	Description string
	LiveResults bool
	PublicVotes bool
	ClosesAt    *time.Time
	Nominees    []string // participant ids
	Blocked     []string // participant ids
}

// SettlePolls stores the polls of a tally whose closing time has passed as
// closed, and returns how many it closed. Reads call it first, so nothing
// has to run at the closing time; Poll.Open already treats them as closed.
func (s *Store) SettlePolls(ctx context.Context, tallyID string) (int, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE polls SET status = 'closed', closed_at = closes_at
		 WHERE tally_id = $1 AND status = 'open' AND closes_at <= now()`, tallyID)
	return int(tag.RowsAffected()), err
}

// SeasonPlayers are the players who played in a season: they have points in
// it, or were at one of its play days. Nominees come from this list.
func (s *Store) SeasonPlayers(ctx context.Context, periodID string) ([]Participant, error) {
	return seasonPlayers(ctx, s.pool, periodID)
}

func seasonPlayers(ctx context.Context, q querier, periodID string) ([]Participant, error) {
	rows, err := q.Query(ctx,
		`SELECT p.id, p.display_name, p.active FROM participants p
		 WHERE p.id IN (SELECT participant_id FROM point_awards WHERE period_id = $1
		                UNION
		                SELECT ra.participant_id FROM round_attendance ra JOIN rounds r ON r.id = ra.round_id
		                WHERE r.period_id = $1)
		 ORDER BY lower(p.display_name)`, periodID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Participant, error) {
		var p Participant
		err := row.Scan(&p.ID, &p.Name, &p.Active)
		return p, err
	})
}

// idSet turns ids into a set; duplicates and blanks drop out.
func idSet(ids []string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			m[id] = true
		}
	}
	return m
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// checkPollPeople validates the nominees (players of the season, or already
// nominees of this poll) and the blocked voters (players of the tally).
func checkPollPeople(ctx context.Context, tx pgx.Tx, tallyID, periodID, pollID string, nominees, blocked map[string]bool) error {
	if len(nominees) < 2 {
		return ErrFewNominees
	}
	season, err := seasonPlayers(ctx, tx, periodID)
	if err != nil {
		return err
	}
	ok := map[string]bool{}
	for _, p := range season {
		ok[p.ID] = true
	}
	if pollID != "" {
		rows, err := tx.Query(ctx, `SELECT participant_id FROM poll_nominees WHERE poll_id = $1`, pollID)
		if err != nil {
			return err
		}
		cur, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range cur {
			ok[id] = true
		}
	}
	for id := range nominees {
		if !ok[id] {
			return ErrBadNominee
		}
	}
	if len(blocked) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM participants WHERE tally_id = $1 AND id::text = ANY($2)`,
			tallyID, keys(blocked)).Scan(&n); err != nil {
			return err
		}
		if n != len(blocked) {
			return ErrBadNominee
		}
	}
	return nil
}

func setPollPeople(ctx context.Context, tx pgx.Tx, pollID string, nominees, blocked map[string]bool) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO poll_nominees (poll_id, participant_id) SELECT $1, unnest($2::uuid[]) ON CONFLICT DO NOTHING`,
		pollID, keys(nominees)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM poll_nominees WHERE poll_id = $1 AND NOT (participant_id = ANY($2::uuid[]))`, pollID, keys(nominees)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM poll_blocked_voters WHERE poll_id = $1`, pollID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO poll_blocked_voters (poll_id, participant_id) SELECT $1, unnest($2::uuid[])`, pollID, keys(blocked))
	return err
}

// pollAudit is a poll's shape in the audit log.
func pollAudit(p *Poll, in *PollInput) map[string]any {
	if in == nil {
		return map[string]any{"title": p.Title, "status": p.Status}
	}
	return map[string]any{"title": in.Title, "description": in.Description, "live_results": in.LiveResults,
		"public_votes": in.PublicVotes, "closes_at": in.ClosesAt, "nominees": len(in.Nominees), "blocked": keys(idSet(in.Blocked))}
}

// CreatePoll adds a draft poll to a season that isn't archived.
func (s *Store) CreatePoll(ctx context.Context, tallyID, actorID, periodID string, in PollInput) (string, error) {
	var id string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM periods WHERE tally_id = $1 AND id = $2 FOR SHARE`,
			tallyID, periodID).Scan(&archived); err != nil {
			return err
		}
		if archived {
			return ErrArchived
		}
		if in.ClosesAt != nil && !in.ClosesAt.After(time.Now()) {
			return ErrPollClosesPast
		}
		nominees, blocked := idSet(in.Nominees), idSet(in.Blocked)
		if err := checkPollPeople(ctx, tx, tallyID, periodID, "", nominees, blocked); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO polls (tally_id, period_id, title, description, live_results, public_votes, closes_at, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			tallyID, periodID, in.Title, in.Description, in.LiveResults, in.PublicVotes, in.ClosesAt, actorID).Scan(&id); err != nil {
			return err
		}
		if err := setPollPeople(ctx, tx, id, nominees, blocked); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "create", "poll", id, nil, pollAudit(nil, &in))
	})
	return id, err
}

// lockPoll loads a poll for a change, first storing it as closed if its
// closing time has passed.
func lockPoll(ctx context.Context, tx pgx.Tx, tallyID, pollID string) (*Poll, error) {
	p, err := scanPoll(tx.QueryRow(ctx, `SELECT `+pollCols+` FROM polls WHERE tally_id = $1 AND id = $2 FOR UPDATE`, tallyID, pollID))
	if err != nil {
		return nil, err
	}
	if p.Status == PollOpen && !p.Open() {
		if _, err := tx.Exec(ctx, `UPDATE polls SET status = 'closed', closed_at = closes_at WHERE id = $1`, p.ID); err != nil {
			return nil, err
		}
		p.Status, p.ClosedAt = PollClosed, p.ClosesAt
	}
	return p, nil
}

// UpdatePoll saves the poll form. A nominee with votes can't be taken off,
// and blocking a player who voted removes their vote; it returns how many
// votes that removed.
func (s *Store) UpdatePoll(ctx context.Context, tallyID, actorID, pollID string, in PollInput) (removed int, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		p, err := lockPoll(ctx, tx, tallyID, pollID)
		if err != nil {
			return err
		}
		if !p.Closed() && in.ClosesAt != nil && !in.ClosesAt.After(time.Now()) &&
			(p.ClosesAt == nil || !p.ClosesAt.Equal(*in.ClosesAt)) {
			return ErrPollClosesPast
		}
		nominees, blocked := idSet(in.Nominees), idSet(in.Blocked)
		if err := checkPollPeople(ctx, tx, tallyID, p.PeriodID, p.ID, nominees, blocked); err != nil {
			return err
		}
		var voted int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM poll_votes WHERE poll_id = $1 AND NOT (nominee_id = ANY($2::uuid[]))`,
			p.ID, keys(nominees)).Scan(&voted); err != nil {
			return err
		}
		if voted > 0 {
			return ErrNomineeVoted
		}
		rows, err := tx.Query(ctx,
			`DELETE FROM poll_votes v USING participants voter, participants nominee
			 WHERE v.poll_id = $1 AND v.voter_id = ANY($2::uuid[]) AND voter.id = v.voter_id AND nominee.id = v.nominee_id
			 RETURNING voter.display_name, nominee.display_name`, p.ID, keys(blocked))
		if err != nil {
			return err
		}
		gone, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
			var v [2]string
			err := row.Scan(&v[0], &v[1])
			return v, err
		})
		if err != nil {
			return err
		}
		removed = len(gone)
		closes := in.ClosesAt
		if p.Closed() {
			closes = p.ClosesAt // a closed poll keeps its time; reopening sets a new one
		}
		if _, err := tx.Exec(ctx,
			`UPDATE polls SET title = $2, description = $3, live_results = $4, public_votes = $5, closes_at = $6 WHERE id = $1`,
			p.ID, in.Title, in.Description, in.LiveResults, in.PublicVotes, closes); err != nil {
			return err
		}
		if err := setPollPeople(ctx, tx, p.ID, nominees, blocked); err != nil {
			return err
		}
		before := pollAudit(p, nil)
		if removed > 0 {
			before["removed_votes"] = gone
		}
		return audit(ctx, tx, tallyID, actorID, "update", "poll", p.ID, before, pollAudit(nil, &in))
	})
	return removed, err
}

// SetPollStatus opens a draft ("open"), closes an open poll ("close") or
// reopens a closed one ("reopen", with a new closing time or none).
// ErrPollState when the poll is already past that step, e.g. a second tap.
func (s *Store) SetPollStatus(ctx context.Context, tallyID, actorID, pollID, action string, closesAt *time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		p, err := lockPoll(ctx, tx, tallyID, pollID)
		if err != nil {
			return err
		}
		var q string
		args := []any{p.ID}
		switch {
		case action == "open" && p.Draft():
			if p.ClosesAt != nil && !p.ClosesAt.After(time.Now()) {
				return ErrPollClosesPast
			}
			q = `UPDATE polls SET status = 'open', opened_at = now() WHERE id = $1`
		case action == "close" && p.Open():
			q = `UPDATE polls SET status = 'closed', closed_at = now() WHERE id = $1`
		case action == "reopen" && p.Closed():
			var archived bool
			if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM periods WHERE id = $1`, p.PeriodID).Scan(&archived); err != nil {
				return err
			}
			if archived {
				return ErrArchived
			}
			if closesAt != nil && !closesAt.After(time.Now()) {
				return ErrPollClosesPast
			}
			q, args = `UPDATE polls SET status = 'open', closed_at = NULL, closes_at = $2 WHERE id = $1`, append(args, closesAt)
		default:
			return ErrPollState
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
		after := map[string]any{"title": p.Title}
		if action == "reopen" {
			after["closes_at"] = closesAt
		}
		return audit(ctx, tx, tallyID, actorID, action, "poll", p.ID, map[string]any{"status": p.Status}, after)
	})
}

// DeletePoll removes a poll and its votes.
func (s *Store) DeletePoll(ctx context.Context, tallyID, actorID, pollID string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		p, err := lockPoll(ctx, tx, tallyID, pollID)
		if err != nil {
			return err
		}
		var votes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM poll_votes WHERE poll_id = $1`, p.ID).Scan(&votes); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM polls WHERE id = $1`, p.ID); err != nil {
			return err
		}
		return audit(ctx, tx, tallyID, actorID, "delete", "poll", p.ID,
			map[string]any{"title": p.Title, "status": p.Status, "votes": votes}, nil)
	})
}

func (s *Store) PollByID(ctx context.Context, tallyID, pollID string) (*Poll, error) {
	return scanPoll(s.pool.QueryRow(ctx, `SELECT `+pollCols+` FROM polls WHERE tally_id = $1 AND id = $2`, tallyID, pollID))
}

// PollSummary is a poll in a season's list.
type PollSummary struct {
	Poll
	Votes    int
	Winners  []string // closed polls with votes: the top nominee(s)
	WinVotes int
	CanVote  bool // the viewer's player may vote in it (see CanVote)
	Voted    bool // ...and already has
}

// SeasonPolls lists a season's polls, oldest first; drafts only for admins.
// meID is the viewer's linked player, or "".
func (s *Store) SeasonPolls(ctx context.Context, tallyID, periodID string, drafts bool, meID string) ([]PollSummary, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+pollCols+`, (SELECT count(*) FROM poll_votes v WHERE v.poll_id = polls.id),
		   EXISTS (SELECT 1 FROM participants p WHERE p.id::text = $4 AND p.active AND p.user_id IS NOT NULL
		     AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = polls.id AND b.participant_id = p.id)),
		   EXISTS (SELECT 1 FROM poll_votes v WHERE v.poll_id = polls.id AND v.voter_id::text = $4)
		 FROM polls WHERE tally_id = $1 AND period_id = $2 AND ($3 OR status <> 'draft')
		 ORDER BY created_at`, tallyID, periodID, drafts, meID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PollSummary, error) {
		var p PollSummary
		err := row.Scan(&p.ID, &p.TallyID, &p.PeriodID, &p.Title, &p.Description, &p.Status, &p.LiveResults, &p.PublicVotes,
			&p.ClosesAt, &p.OpenedAt, &p.ClosedAt, &p.CreatedAt, &p.Votes, &p.CanVote, &p.Voted)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if !out[i].Closed() || out[i].Votes == 0 {
			continue
		}
		tally, err := pollTally(ctx, s.pool, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Winners, out[i].WinVotes = winners(tally)
	}
	return out, nil
}

// PollNominee is a nominee with their votes.
type PollNominee struct {
	ID    string
	Name  string
	Votes int
	Rank  int // 1 for the most votes; ties share a rank
}

// pollTally is a poll's nominees, most votes first, then by name.
func pollTally(ctx context.Context, q querier, pollID string) ([]PollNominee, error) {
	rows, err := q.Query(ctx,
		`SELECT p.id, p.display_name, (SELECT count(*) FROM poll_votes v WHERE v.poll_id = n.poll_id AND v.nominee_id = n.participant_id) AS votes
		 FROM poll_nominees n JOIN participants p ON p.id = n.participant_id
		 WHERE n.poll_id = $1
		 ORDER BY votes DESC, lower(p.display_name)`, pollID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PollNominee, error) {
		var n PollNominee
		err := row.Scan(&n.ID, &n.Name, &n.Votes)
		return n, err
	})
	for i := range out {
		out[i].Rank = i + 1
		if i > 0 && out[i].Votes == out[i-1].Votes {
			out[i].Rank = out[i-1].Rank
		}
	}
	return out, err
}

// winners are the nominees with the most votes (several on a tie).
func winners(t []PollNominee) ([]string, int) {
	if len(t) == 0 || t[0].Votes == 0 {
		return nil, 0
	}
	var names []string
	for _, n := range t {
		if n.Votes == t[0].Votes {
			names = append(names, n.Name)
		}
	}
	return names, t[0].Votes
}

// PollVote is one player's vote.
type PollVote struct {
	VoterID, VoterName     string
	NomineeID, NomineeName string
}

// PollDetail is everything the poll page may show; the handler decides what
// the viewer sees.
type PollDetail struct {
	Poll     *Poll
	Period   *Period
	Nominees []PollNominee
	Votes    []PollVote // by voter name
	Blocked  []Participant
	Voters   int      // active linked players who aren't blocked
	NotVoted []string // ...those of them who haven't voted, by name
	Unlinked []string // active players without an account, who can't vote yet
}

func (s *Store) PollDetail(ctx context.Context, tallyID, pollID string) (*PollDetail, error) {
	p, err := s.PollByID(ctx, tallyID, pollID)
	if err != nil {
		return nil, err
	}
	d := &PollDetail{Poll: p}
	if d.Period, err = s.PeriodByID(ctx, tallyID, p.PeriodID); err != nil {
		return nil, err
	}
	if d.Nominees, err = pollTally(ctx, s.pool, p.ID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT v.voter_id, voter.display_name, v.nominee_id, nominee.display_name
		 FROM poll_votes v JOIN participants voter ON voter.id = v.voter_id JOIN participants nominee ON nominee.id = v.nominee_id
		 WHERE v.poll_id = $1 ORDER BY lower(voter.display_name)`, p.ID)
	if err != nil {
		return nil, err
	}
	if d.Votes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (PollVote, error) {
		var v PollVote
		err := row.Scan(&v.VoterID, &v.VoterName, &v.NomineeID, &v.NomineeName)
		return v, err
	}); err != nil {
		return nil, err
	}
	rows, err = s.pool.Query(ctx,
		`SELECT p.id, p.display_name, p.active FROM poll_blocked_voters b JOIN participants p ON p.id = b.participant_id
		 WHERE b.poll_id = $1 ORDER BY lower(p.display_name)`, p.ID)
	if err != nil {
		return nil, err
	}
	if d.Blocked, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Participant, error) {
		var b Participant
		err := row.Scan(&b.ID, &b.Name, &b.Active)
		return b, err
	}); err != nil {
		return nil, err
	}
	rows, err = s.pool.Query(ctx,
		`SELECT p.display_name, EXISTS (SELECT 1 FROM poll_votes v WHERE v.poll_id = $2 AND v.voter_id = p.id)
		 FROM participants p WHERE p.tally_id = $1 AND p.active AND p.user_id IS NOT NULL
		 AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = $2 AND b.participant_id = p.id)
		 ORDER BY lower(p.display_name)`, tallyID, p.ID)
	if err != nil {
		return nil, err
	}
	var name string
	var voted bool
	if _, err := pgx.ForEachRow(rows, []any{&name, &voted}, func() error {
		d.Voters++
		if !voted {
			d.NotVoted = append(d.NotVoted, name)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = s.pool.Query(ctx,
		`SELECT display_name FROM participants WHERE tally_id = $1 AND active AND user_id IS NULL ORDER BY lower(display_name)`, tallyID)
	if err != nil {
		return nil, err
	}
	d.Unlinked, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return d, err
}

// CastVote records the vote of the user's player in the tally, replacing an
// earlier one. changed is true when it replaced a vote.
func (s *Store) CastVote(ctx context.Context, tallyID, pollID, userID, nomineeID string) (changed bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		p, err := scanPoll(tx.QueryRow(ctx, `SELECT `+pollCols+` FROM polls WHERE tally_id = $1 AND id = $2 FOR SHARE`, tallyID, pollID))
		if err != nil {
			return err
		}
		if !p.Open() {
			return ErrPollClosed
		}
		var voter string
		err = tx.QueryRow(ctx,
			`SELECT p.id FROM participants p WHERE p.tally_id = $1 AND p.user_id = $2 AND p.active
			 AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = $3 AND b.participant_id = p.id)`,
			tallyID, userID, p.ID).Scan(&voter)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotVoter
		}
		if err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM poll_nominees WHERE poll_id = $1 AND participant_id::text = $2)`,
			p.ID, nomineeID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrBadNominee
		}
		return tx.QueryRow(ctx,
			`INSERT INTO poll_votes (poll_id, voter_id, nominee_id, cast_by) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (poll_id, voter_id) DO UPDATE SET nominee_id = EXCLUDED.nominee_id, cast_by = EXCLUDED.cast_by, updated_at = now()
			 RETURNING xmax <> 0`, p.ID, voter, nomineeID, userID).Scan(&changed)
	})
	return changed, err
}

// MyVote is the nominee the player voted for in a poll, or "".
func (s *Store) MyVote(ctx context.Context, pollID, playerID string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `SELECT nominee_id FROM poll_votes WHERE poll_id = $1 AND voter_id = $2`, pollID, playerID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// CanVote reports whether the player may vote in the poll: active and not
// blocked. It doesn't check that the poll is open.
func (s *Store) CanVote(ctx context.Context, pollID, playerID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM participants p WHERE p.id = $2 AND p.active AND p.user_id IS NOT NULL
		 AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = $1 AND b.participant_id = p.id))`,
		pollID, playerID).Scan(&ok)
	return ok, err
}

// QueuedPoll is an open poll the viewer's player may vote in.
type QueuedPoll struct {
	ID, Title string
	Voted     bool
}

// VoteQueue lists the open polls in the tally that the player may vote in,
// oldest first, so a player with several can go from one to the next.
func (s *Store) VoteQueue(ctx context.Context, tallyID, playerID string) ([]QueuedPoll, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT po.id, po.title, EXISTS (SELECT 1 FROM poll_votes v WHERE v.poll_id = po.id AND v.voter_id = p.id)
		 FROM participants p JOIN polls po ON po.tally_id = p.tally_id
		 WHERE p.tally_id = $1 AND p.id::text = $2 AND p.active AND p.user_id IS NOT NULL
		   AND po.status = 'open' AND (po.closes_at IS NULL OR po.closes_at > now())
		   AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = po.id AND b.participant_id = p.id)
		 ORDER BY po.created_at`, tallyID, playerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (QueuedPoll, error) {
		var q QueuedPoll
		err := row.Scan(&q.ID, &q.Title, &q.Voted)
		return q, err
	})
}

// nextUnvoted is the first poll after pollID (wrapping round) that the
// player hasn't voted in, or "".
func nextUnvoted(queue []QueuedPoll, pollID string) string {
	at := -1
	for i, q := range queue {
		if q.ID == pollID {
			at = i
		}
	}
	for k := 1; k <= len(queue); k++ {
		q := queue[(at+k+len(queue))%len(queue)]
		if q.ID != pollID && !q.Voted {
			return q.ID
		}
	}
	return ""
}

// OpenPoll is a poll waiting for the user's vote, for the home page.
type OpenPoll struct {
	TallySlug, TallyName string
	PollID, Title        string
	ClosesAt             *time.Time
}

// PollsToVote lists the open polls where the user's players can vote and
// haven't yet.
func (s *Store) PollsToVote(ctx context.Context, userID string) ([]OpenPoll, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT t.slug, t.name, po.id, po.title, po.closes_at
		 FROM participants p JOIN tallies t ON t.id = p.tally_id JOIN polls po ON po.tally_id = p.tally_id
		 WHERE p.user_id = $1 AND p.active AND po.status = 'open' AND (po.closes_at IS NULL OR po.closes_at > now())
		   AND NOT EXISTS (SELECT 1 FROM poll_blocked_voters b WHERE b.poll_id = po.id AND b.participant_id = p.id)
		   AND NOT EXISTS (SELECT 1 FROM poll_votes v WHERE v.poll_id = po.id AND v.voter_id = p.id)
		 ORDER BY po.closes_at NULLS LAST, po.opened_at`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (OpenPoll, error) {
		var o OpenPoll
		err := row.Scan(&o.TallySlug, &o.TallyName, &o.PollID, &o.Title, &o.ClosesAt)
		return o, err
	})
}
