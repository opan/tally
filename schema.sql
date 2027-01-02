-- Tally schema. Applied automatically at startup (idempotent).

CREATE TABLE IF NOT EXISTS users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    username      text        NOT NULL UNIQUE,
    password_hash text,                          -- NULL for accounts that log in through aio
    aio_user_id   text        UNIQUE,            -- set when linked to an all-in-one account
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
    id         text        PRIMARY KEY,          -- random session token
    user_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id_token   text,                             -- aio ID token (logout hint); NULL for local logins
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_user_idx ON sessions (user_id);

-- A tally is a club or group, e.g. "Badminton Sampai Pingsan"; its leaderboards
-- are below (RFC-003). template and side_size moved there.
CREATE TABLE IF NOT EXISTS tallies (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id    uuid        NOT NULL REFERENCES users(id),
    slug        text        NOT NULL UNIQUE,
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    template    text        NOT NULL DEFAULT 'badminton_doubles',
    visibility  text        NOT NULL DEFAULT 'link' CHECK (visibility IN ('public', 'link', 'private')),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS tally_admins (
    tally_id uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role     text        NOT NULL DEFAULT 'admin' CHECK (role IN ('owner', 'admin')),
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tally_id, user_id)
);
CREATE INDEX IF NOT EXISTS tally_admins_user_idx ON tally_admins (user_id);

-- Players are names an admin types in; user_id links one to an account later.
CREATE TABLE IF NOT EXISTS participants (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id     uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    display_name text        NOT NULL,
    active       boolean     NOT NULL DEFAULT true,
    user_id      uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS participants_name_uniq ON participants (tally_id, lower(display_name));

-- A period is a season with its own points rule (see ScoringConfig).
CREATE TABLE IF NOT EXISTS periods (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id   uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    name       text        NOT NULL,
    starts_on  date        NOT NULL,
    ends_on    date        NOT NULL,
    scoring    jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on >= starts_on)
);
CREATE INDEX IF NOT EXISTS periods_tally_idx ON periods (tally_id, starts_on DESC);
-- An archived season is read-only and out of the pickers; NULL = active.
ALTER TABLE periods ADD COLUMN IF NOT EXISTS archived_at timestamptz;

-- A round is one play day ("Week #2 - 11 Oct"); its number is its position by
-- date within the period, computed on read. Rank movement arrows compare
-- standings after consecutive rounds.
CREATE TABLE IF NOT EXISTS rounds (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    period_id  uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    played_on  date        NOT NULL,
    courts     smallint    NOT NULL DEFAULT 1 CHECK (courts BETWEEN 1 AND 3),
    created_at timestamptz NOT NULL DEFAULT now()
);
-- Upgrades from the P0/P1 shape of rounds.
ALTER TABLE rounds DROP COLUMN IF EXISTS number;
ALTER TABLE rounds DROP COLUMN IF EXISTS label;
ALTER TABLE rounds ADD COLUMN IF NOT EXISTS courts smallint NOT NULL DEFAULT 1 CHECK (courts BETWEEN 1 AND 3);
ALTER TABLE rounds ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
CREATE UNIQUE INDEX IF NOT EXISTS rounds_period_date_uniq ON rounds (period_id, played_on);
-- RFC-012: the day's type; points count on every type, awards pick which.
ALTER TABLE rounds ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'mabar' CHECK (kind IN ('mabar', 'sparing'));

-- Who showed up on a play day; the shuffle picks from these.
CREATE TABLE IF NOT EXISTS round_attendance (
    round_id       uuid NOT NULL REFERENCES rounds(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    PRIMARY KEY (round_id, participant_id)
);
-- Upgrade: attendance used to block deleting a player who never played.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint
               WHERE conname = 'round_attendance_participant_id_fkey' AND confdeltype <> 'c') THEN
        ALTER TABLE round_attendance DROP CONSTRAINT round_attendance_participant_id_fkey;
        ALTER TABLE round_attendance ADD CONSTRAINT round_attendance_participant_id_fkey
            FOREIGN KEY (participant_id) REFERENCES participants(id) ON DELETE CASCADE;
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS matches (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    period_id  uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    round_id   uuid        NOT NULL REFERENCES rounds(id) ON DELETE CASCADE,
    played_on  date        NOT NULL,
    notes      text        NOT NULL DEFAULT '',
    created_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    updated_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
-- scheduled = on court (players picked, no score yet); done = scored, points awarded.
ALTER TABLE matches ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'done' CHECK (status IN ('scheduled', 'done'));
CREATE INDEX IF NOT EXISTS matches_round_idx ON matches (round_id, created_at);

CREATE TABLE IF NOT EXISTS match_sides (
    match_id uuid     NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    side     smallint NOT NULL CHECK (side IN (1, 2)),
    games    int[]    NOT NULL,                  -- one entry per game; continuous format has one
    total    int      NOT NULL,
    result   text     NOT NULL CHECK (result IN ('win', 'draw', 'loss')),
    points   int      NOT NULL DEFAULT 0,         -- what each player on this side earned
    PRIMARY KEY (match_id, side)
);
ALTER TABLE match_sides ADD COLUMN IF NOT EXISTS points int NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS match_players (
    match_id       uuid     NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    side           smallint NOT NULL CHECK (side IN (1, 2)),
    participant_id uuid     NOT NULL REFERENCES participants(id),
    PRIMARY KEY (match_id, participant_id)
);
CREATE INDEX IF NOT EXISTS match_players_participant_idx ON match_players (participant_id);

-- Points ledger. Leaderboard = SUM(points) per participant per period.
-- match_id is NULL for manual adjustments.
CREATE TABLE IF NOT EXISTS point_awards (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    period_id      uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    participant_id uuid        NOT NULL REFERENCES participants(id),
    match_id       uuid        REFERENCES matches(id) ON DELETE CASCADE,
    points         int         NOT NULL,
    reason         text        NOT NULL DEFAULT '',
    created_by     uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS point_awards_period_idx ON point_awards (period_id, participant_id);
CREATE INDEX IF NOT EXISTS point_awards_match_idx ON point_awards (match_id);

-- Who changed what. before/after are JSON snapshots of the entity.
CREATE TABLE IF NOT EXISTS audit_log (
    id        bigserial   PRIMARY KEY,
    tally_id  uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    actor_id  uuid        REFERENCES users(id) ON DELETE SET NULL,
    action    text        NOT NULL,              -- create | update | delete
    entity    text        NOT NULL,              -- match | participant | period | award ...
    entity_id text        NOT NULL,
    before    jsonb,
    after     jsonb,
    at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS audit_log_tally_idx ON audit_log (tally_id, at DESC);

-- Poster branding: optional texts on the tally, optional logo image.
ALTER TABLE tallies ADD COLUMN IF NOT EXISTS branding jsonb NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS tally_logos (
    tally_id     uuid        PRIMARY KEY REFERENCES tallies(id) ON DELETE CASCADE,
    content_type text        NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg', 'image/webp')),
    data         bytea       NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Team presets choose players per side at creation; NULL = the preset's size.
ALTER TABLE tallies ADD COLUMN IF NOT EXISTS side_size smallint CHECK (side_size BETWEEN 1 AND 11);

-- Every award belongs to a play day, so manual points (match_id NULL) show up
-- in "as of" standings too. Backfill awards that came from matches.
ALTER TABLE point_awards ADD COLUMN IF NOT EXISTS round_id uuid REFERENCES rounds(id) ON DELETE CASCADE;
UPDATE point_awards pa SET round_id = m.round_id FROM matches m WHERE pa.match_id = m.id AND pa.round_id IS NULL;
CREATE INDEX IF NOT EXISTS point_awards_round_idx ON point_awards (round_id);

-- Site admin pages (RFC-002 in all-in-one): aio decides who is an admin on
-- every admin request. is_admin_hint is the status at login, used only to show
-- the link. admin_views records every admin page view (who looked at whose data).
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS is_admin_hint boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS admin_views (
    id              bigserial   PRIMARY KEY,
    admin_id        uuid        NOT NULL REFERENCES users(id),
    page            text        NOT NULL,
    subject_user_id uuid        REFERENCES users(id),  -- NULL for the overview
    viewed_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS admin_views_admin_idx ON admin_views (admin_id, viewed_at DESC);
-- Read-only tally pages for site admins: which tally, and the season, player
-- or play day id within it.
ALTER TABLE admin_views ADD COLUMN IF NOT EXISTS tally_id uuid REFERENCES tallies(id) ON DELETE SET NULL;
ALTER TABLE admin_views ADD COLUMN IF NOT EXISTS detail text NOT NULL DEFAULT '';

-- RFC-001: points entered per player without match details ('score', counts
-- as one match played), next to points from matches ('match') and bonuses or
-- penalties ('extra'). Backfill: rows with a match_id came from matches.
ALTER TABLE point_awards ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'extra' CHECK (kind IN ('match', 'score', 'extra'));
UPDATE point_awards SET kind = 'match' WHERE match_id IS NOT NULL AND kind <> 'match';
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'point_awards_kind_match') THEN
        ALTER TABLE point_awards ADD CONSTRAINT point_awards_kind_match CHECK ((kind = 'match') = (match_id IS NOT NULL));
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS point_awards_round_player_idx ON point_awards (round_id, participant_id);

-- RFC-002: an admin invites a player's account by username. The username is
-- stored as typed (normalized) and never looked up on submit, so the form
-- can't tell whether an account exists; the user sees invites for their own
-- username on the home page. A pending invite past expires_at is expired.
CREATE TABLE IF NOT EXISTS player_invites (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id       uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    participant_id uuid        NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    username       text        NOT NULL,
    invited_by     uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    status         text        NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending', 'accepted', 'declined', 'cancelled'))
);
CREATE UNIQUE INDEX IF NOT EXISTS player_invites_pending_uniq ON player_invites (participant_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS player_invites_username_idx ON player_invites (username) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS player_invites_tally_idx ON player_invites (tally_id, created_at);
-- One player per account per tally.
CREATE UNIQUE INDEX IF NOT EXISTS participants_user_uniq ON participants (tally_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS participants_user_idx ON participants (user_id) WHERE user_id IS NOT NULL;
-- "Abaikan tally ini": invites from these tallies aren't shown to the user.
CREATE TABLE IF NOT EXISTS tally_mutes (
    user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tally_id uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    muted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, tally_id)
);

-- RFC-003: a tally is the club; its leaderboards (papan) are one per sport or
-- game, each with its own type and seasons. Seasons keep tally_id, so every
-- "does this belong to the tally in the URL" check stays as it is; the
-- composite key keeps a season's leaderboard inside the same tally. The
-- default leaderboard is the lowest position (oldest first on a tie).
CREATE TABLE IF NOT EXISTS leaderboards (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id   uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    slug       text        NOT NULL,             -- unique in the tally, used in ?board=
    name       text        NOT NULL DEFAULT '',  -- '' = the type's translated name
    template   text        NOT NULL,             -- a preset id
    side_size  smallint    CHECK (side_size BETWEEN 1 AND 11), -- team presets; NULL = the preset's
    position   smallint    NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tally_id, slug),
    UNIQUE (id, tally_id)
);
-- Upgrade: every tally gets one leaderboard with the type it had (the slug
-- mirrors boardSlug in Go), and its seasons move onto it.
-- tallies.template and side_size stay one release for rollbacks, then go.
INSERT INTO leaderboards (tally_id, slug, template, side_size, created_at)
SELECT t.id, CASE WHEN t.template LIKE 'badminton%' THEN 'badminton' ELSE replace(t.template, '_', '-') END,
       t.template, t.side_size, t.created_at
FROM tallies t WHERE NOT EXISTS (SELECT 1 FROM leaderboards b WHERE b.tally_id = t.id);
ALTER TABLE periods ADD COLUMN IF NOT EXISTS leaderboard_id uuid;
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'periods_leaderboard_fkey') THEN
        ALTER TABLE periods ADD CONSTRAINT periods_leaderboard_fkey FOREIGN KEY (leaderboard_id, tally_id)
            REFERENCES leaderboards (id, tally_id) ON DELETE CASCADE;
    END IF;
END $$;
UPDATE periods p SET leaderboard_id = (SELECT b.id FROM leaderboards b WHERE b.tally_id = p.tally_id
                                       ORDER BY b.position, b.created_at LIMIT 1)
WHERE p.leaderboard_id IS NULL;
ALTER TABLE periods ALTER COLUMN leaderboard_id SET NOT NULL;
CREATE INDEX IF NOT EXISTS periods_leaderboard_idx ON periods (leaderboard_id, starts_on DESC);

-- RFC-004: Iuran. Each play day has its own fee per player (whole rupiah;
-- 0 = not set), and admins record who paid it, one row per player and play
-- day. A payment is always the full fee, so it stores no amount: Tunai and
-- Transfer count as the day's fee, Gratis as nothing.
ALTER TABLE rounds ADD COLUMN IF NOT EXISTS fee bigint NOT NULL DEFAULT 0 CHECK (fee >= 0);
CREATE TABLE IF NOT EXISTS payments (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    round_id       uuid        NOT NULL REFERENCES rounds(id) ON DELETE CASCADE,
    participant_id uuid        NOT NULL REFERENCES participants(id), -- a player who paid can't be deleted
    method         text        NOT NULL CHECK (method IN ('cash', 'transfer', 'free')),
    note           text        NOT NULL DEFAULT '',
    recorded_by    uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (round_id, participant_id)
);
CREATE INDEX IF NOT EXISTS payments_participant_idx ON payments (participant_id, round_id);

-- RFC-006: what the tally's admins know about each player. All optional
-- ('' = not set) and shown only on admin pages. level is one of the tally's
-- levels (ordered, strongest first; empty = none set up); renaming or removing
-- a level updates its players in the same transaction.
ALTER TABLE participants ADD COLUMN IF NOT EXISTS level text NOT NULL DEFAULT '' CHECK (char_length(level) <= 10);
ALTER TABLE participants ADD COLUMN IF NOT EXISTS gender text NOT NULL DEFAULT '' CHECK (gender IN ('', 'm', 'f'));
ALTER TABLE participants ADD COLUMN IF NOT EXISTS membership text NOT NULL DEFAULT '' CHECK (membership IN ('', 'member', 'guest'));
ALTER TABLE tallies ADD COLUMN IF NOT EXISTS levels text[] NOT NULL DEFAULT '{}' CHECK (cardinality(levels) <= 10);

-- RFC-010: voting on a season. A poll is a draft (admins only), open or
-- closed; one with closes_at past counts as closed and is stored as closed the
-- next time the tally's polls are read. One vote per poll and player: voting
-- again updates the row. Voters are active players with a linked account,
-- minus the poll's blocked ones; nominees played in the season.
CREATE TABLE IF NOT EXISTS polls (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id     uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    period_id    uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    title        text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
    description  text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'open', 'closed')),
    live_results boolean     NOT NULL DEFAULT false, -- the count shows while open
    public_votes boolean     NOT NULL DEFAULT false, -- who voted for whom shows to viewers
    closes_at    timestamptz,                         -- NULL = closed by hand only
    created_by   uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    opened_at    timestamptz,
    closed_at    timestamptz
);
CREATE INDEX IF NOT EXISTS polls_period_idx ON polls (period_id, created_at);
CREATE INDEX IF NOT EXISTS polls_open_idx ON polls (tally_id) WHERE status = 'open';

CREATE TABLE IF NOT EXISTS poll_nominees (
    poll_id        uuid NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    PRIMARY KEY (poll_id, participant_id)
);

CREATE TABLE IF NOT EXISTS poll_blocked_voters (
    poll_id        uuid NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    PRIMARY KEY (poll_id, participant_id)
);

CREATE TABLE IF NOT EXISTS poll_votes (
    poll_id    uuid        NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    voter_id   uuid        NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    nominee_id uuid        NOT NULL,
    cast_by    uuid        REFERENCES users(id) ON DELETE SET NULL, -- the account that voted
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (poll_id, voter_id),
    FOREIGN KEY (poll_id, nominee_id) REFERENCES poll_nominees (poll_id, participant_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS poll_votes_nominee_idx ON poll_votes (poll_id, nominee_id);
CREATE INDEX IF NOT EXISTS poll_votes_voter_idx ON poll_votes (voter_id);

-- RFC-011 Penghargaan: awards admins build from a leaderboard's data, no voting.
CREATE TABLE IF NOT EXISTS awards (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id       uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    leaderboard_id uuid        NOT NULL REFERENCES leaderboards(id) ON DELETE CASCADE,
    name           text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    scope          text        NOT NULL CHECK (scope IN ('season', 'day')),
    period_id      uuid        REFERENCES periods(id) ON DELETE CASCADE, -- one season only; NULL = every
    round_id       uuid        REFERENCES rounds(id) ON DELETE CASCADE,  -- one play day only; NULL = every
    metric         text        NOT NULL,
    most           boolean     NOT NULL DEFAULT true,
    min_plays      smallint    NOT NULL DEFAULT 0 CHECK (min_plays BETWEEN 0 AND 99),
    tiebreaks      text[]      NOT NULL DEFAULT '{}', -- e.g. {"-plays","+points"}
    created_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE awards ADD COLUMN IF NOT EXISTS day_kinds text[] NOT NULL DEFAULT '{mabar}'; -- RFC-012: the day types it counts
CREATE INDEX IF NOT EXISTS awards_board_idx ON awards (leaderboard_id, created_at);
-- A fixed result: an award for one season (target = the period) or one
-- play day (target = the round), stored once it's over.
CREATE TABLE IF NOT EXISTS award_results (
    award_id  uuid        NOT NULL REFERENCES awards(id) ON DELETE CASCADE,
    target    uuid        NOT NULL,
    period_id uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    round_id  uuid        REFERENCES rounds(id) ON DELETE CASCADE,
    fixed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (award_id, target)
);
CREATE INDEX IF NOT EXISTS award_results_period_idx ON award_results (period_id);
-- RFC-015: how many places were kept when it was fixed (3 before the breakdown).
ALTER TABLE award_results ADD COLUMN IF NOT EXISTS top smallint NOT NULL DEFAULT 3;
-- Its top ten (RFC-015). Joint places share a number; position orders the rows.
CREATE TABLE IF NOT EXISTS award_places (
    award_id       uuid     NOT NULL,
    target         uuid     NOT NULL,
    position       smallint NOT NULL,
    place          smallint NOT NULL CHECK (place BETWEEN 1 AND 10),
    participant_id uuid     NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    partner_id     uuid     REFERENCES participants(id) ON DELETE CASCADE, -- pair measures only
    keys           float8[] NOT NULL, -- the measure, then each tie-break value, in order
    day            date,              -- best_day only
    PRIMARY KEY (award_id, target, position),
    FOREIGN KEY (award_id, target) REFERENCES award_results (award_id, target) ON DELETE CASCADE
);
-- Upgrade (RFC-015): places used to stop at 3.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint
               WHERE conname = 'award_places_place_check'
                 AND pg_get_constraintdef(oid) LIKE '%<= 3%') THEN
        ALTER TABLE award_places DROP CONSTRAINT award_places_place_check;
        ALTER TABLE award_places ADD CONSTRAINT award_places_place_check CHECK (place BETWEEN 1 AND 10);
    END IF;
END $$;

-- RFC-013: short links (/s/{code}) to pages of one tally. path is inside that
-- tally (/t/{slug}...), never a full URL; one code per page.
CREATE TABLE IF NOT EXISTS short_links (
    code       text        PRIMARY KEY,
    tally_id   uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    path       text        NOT NULL,
    created_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tally_id, path)
);

-- RFC-009: Turnamen internal. A tournament has categories; a category has its
-- players (with a level for this tournament) and teams (a pair is a team of 2).
CREATE TABLE IF NOT EXISTS tournaments (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id   uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    starts_on  date        NOT NULL,
    ends_on    date        NOT NULL,
    venue      text        NOT NULL DEFAULT '' CHECK (char_length(venue) <= 80),
    note       text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 1000),
    created_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on >= starts_on)
);
CREATE INDEX IF NOT EXISTS tournaments_tally_idx ON tournaments (tally_id, starts_on DESC);
CREATE TABLE IF NOT EXISTS tournament_categories (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tournament_id uuid        NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    position      smallint    NOT NULL,
    name          text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    team_size     smallint    NOT NULL CHECK (team_size BETWEEN 2 AND 10), -- 2 = pairs
    partai        smallint    NOT NULL CHECK (partai IN (1, 3, 5)),         -- per tie
    quota         jsonb       NOT NULL DEFAULT '[]', -- [{"level":"A","n":1},...]; [] = no draw by level
    pools         text[]      NOT NULL,
    advance       smallint    NOT NULL DEFAULT 2 CHECK (advance BETWEEN 1 AND 4),
    all_partai    boolean     NOT NULL DEFAULT true,
    scoring       jsonb       NOT NULL DEFAULT '{"games":3,"game_target":21,"cap":30}',
    kind          text        NOT NULL DEFAULT '' CHECK (kind IN ('', 'md', 'wd', 'xd', 'open')),
    stage         text        NOT NULL DEFAULT 'setup' CHECK (stage IN ('setup', 'pools', 'knockout', 'done')),
    drawn_at      timestamptz, -- the last team draw
    teams_fixed   timestamptz, -- Tetapkan tim: teams can't change any more
    CHECK (cardinality(pools) BETWEEN 1 AND 8)
);
CREATE INDEX IF NOT EXISTS tournament_categories_idx ON tournament_categories (tournament_id, position);
CREATE TABLE IF NOT EXISTS tournament_teams (
    id          uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    position    smallint NOT NULL,
    name        text     NOT NULL DEFAULT '' CHECK (char_length(name) <= 40), -- '' = its players' names
    pool        smallint NOT NULL DEFAULT 0,
    seed        smallint,
    captain_id  uuid     REFERENCES participants(id) ON DELETE SET NULL,
    pool_rank   smallint,
    tie_order   smallint,
    result      text     CHECK (result IN ('champion', 'final', 'semi', 'quarter', 'knockout', 'pool'))
);
CREATE INDEX IF NOT EXISTS tournament_teams_idx ON tournament_teams (category_id, position);
CREATE TABLE IF NOT EXISTS tournament_players (
    category_id    uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    participant_id uuid     NOT NULL REFERENCES participants(id), -- NO ACTION: a player in a tournament is kept (deleting the tally still cascades)
    level          text     NOT NULL DEFAULT '' CHECK (char_length(level) <= 10),
    team_id        uuid     REFERENCES tournament_teams(id) ON DELETE SET NULL,
    draw_order     smallint, -- the live reveal's order, set by the draw
    PRIMARY KEY (category_id, participant_id)
);
