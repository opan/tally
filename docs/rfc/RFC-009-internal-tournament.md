# RFC-009: Turnamen internal (teams or pairs, groups then knockout)

- **Status:** Accepted (opan, 2027-01-02, PR #69)
- **Author:** opan
- **Created:** 2027-01-02
- **Scope:** every tally, both login modes
- **Related:** RFC-005 step 6 (this plan), RFC-006 (level and gender on players), RFC-013 (short
  links), RFC-010 (the poster layout). RFC-007 (Turnamen eksternal) and RFC-008 (Sparing) stay
  reserved; this one goes first because a club needs it now.

## Complexity score: **8 / 10**

New tables for tournaments, categories, teams, ties and their partai; a team draw with level
quotas; round robin in pools; standings with badminton's tie rules; a knockout filled from the
pools; line-ups per tie; and a public page people follow during the day. Nothing touches the
points league.

## 1. Problem

A club wants to run its own tournament, in the style of the Thomas and Uber Cup: players sign up
alone, an assessor gives each a level, and a live draw spreads them over teams so every team has
the same mix of levels. Teams play ties of several doubles *partai* in pools, then a knockout.
Today that's a spreadsheet, a spinner on an Instagram live, and photos of a whiteboard in the
WhatsApp group.

Other clubs run the plain kind: pairs in groups, then a knockout. Both are the same thing with
different numbers: a pair is a team of two playing one partai.

The aim: the organizer sets it up beforehand, runs the draw from tally on the live, enters
line-ups and scores on a phone during the day, and everyone follows one link.

## 2. Decided (opan, 2027-01-02)

1. **Format:** round robin in groups (pools), then a knockout.
2. **Scoring:** best of 3 games to 21, rally point, deuce to 30 (win by two, 30 wins at 29–29).
3. **Entrants:** players from the tally's list, or a new name typed in, which is added to the list
   as a guest (RFC-006 `membership = 'guest'`).
4. **The draw happens in tally**, on 9 January 2027 for the first tournament, which is played on
   17 January 2027. The draw ships first (§10), then ties and scores, then the knockout.

The first tournament's rules (from its organizer): 48 players, 8 teams of 6 (1 level A, 3 level B,
2 level C), each team named after a country and led by a captain; two pools of four (Eropa: Denmark,
England, France, Spain; Asia: Indonesia, China, Korea, Malaysia); a tie is 3 doubles partai, the
strongest pair first, and a player plays once per tie at most; then a knockout for 1st and 2nd.

## 3. How it works

### 3.1 A tournament and its categories

- The **Turnamen** menu item sits after Penghargaan for admins. It lists the tally's tournaments
  and has *+ Buat turnamen*.
- A **tournament** has a name ("Piala Beregu 2027"), a date (or first and last day), a venue and
  a note. It's *Persiapan* (setup) until the first category starts, then *Berjalan*, and
  *Selesai* when every category has its final.
- A tournament has one or more **categories**. A category is one competition with its own
  entries, pools and bracket. Its settings:
  - **Format:** *Beregu* (teams) or *Pasangan* (pairs). Pairs is a team of 2 with one partai, with
    the line-up always the pair itself, so everything below works for both.
  - **Team size** (beregu: 2 to 10 players) and **partai per tie** (beregu: 1, 3 or 5, all
    doubles in the first version).
  - **Level quota** for the draw (optional): how many players of each level a team gets, e.g.
    *A 1 · B 3 · C 2*.
  - **Pools:** how many, their names (*Eropa*, *Asia*; default *Grup A, B, ...*), and how many go
    through from each pool to the knockout.
  - **Play all partai** (default on): in the pools every partai is played even after a tie is
    decided (it counts for the standings); in the knockout a tie stops once decided, unless the
    admin turns this on for the knockout too.
- An optional **kind** (MD, WD, XD, open) only adds a warning when a player's gender doesn't fit
  (RFC-006 gender is optional, so it never blocks).

### 3.2 Players and teams

- **Players of the category:** the admin adds players from the tally's list, or types new names
  (added as guests), each with a **level** for this tournament (A, B, C, ...; it starts from the
  player's RFC-006 level when set, and changing it here doesn't touch the player). This is the
  assessor's level.
- **Teams:** the admin names them (*Indonesia*, *Denmark*, ...) or lets tally number them, and
  picks which pool each team is in. For pairs, teams are named after their players and don't need
  naming.
- Players go into teams either by hand (the admin picks), or by the **draw** (§3.3).
- Each team can have a **captain**, one of its players, shown next to the team name.
- A player is in one team per category. Teams and players can change until the category starts.

### 3.3 The team draw (Undi tim)

For a category with a level quota:

- Tally checks the numbers first: 8 teams × (A 1, B 3, C 2) needs 8 A, 24 B and 16 C, and says
  what doesn't add up ("Level B: 23 pemain, butuh 24").
- **Undi tim** (draw) puts each level's players into the teams at random, filling every team to
  its quota.
- **Live mode** for the stream: the draw page can reveal one player at a time (*Tampilkan
  berikutnya*), level A first, with each name landing in its team, big enough to read on a phone
  screen recording. The full result is fixed the moment the draw is made, so revealing slowly
  doesn't change it; the reveal is only the show.
- Before fixing, the admin can **Undi ulang** (redraw) or swap two players of the same level.
  **Tetapkan tim** fixes the teams. The draw and any redraw or swap go in `audit_log`.
- The public page's *Tim* tab shows the teams as soon as they're fixed.
- For pairs with a quota (e.g. *A 1 · C 1*) it's the same draw with teams of 2.

### 3.4 Pools and ties

- Pools are set by the admin (§3.2), or drawn (*Undi grup*, seeds spread over pools, as for pairs).
- **Mulai kategori** (start) fixes pools and teams and creates the round-robin **ties** in each
  pool, ordered so no team plays twice in a row where the pool size allows (circle method). The
  order is a suggestion; any tie can be played in any order.
- A **tie** is between two teams and has the category's number of **partai**, numbered 1, 2, 3.

### 3.5 Line-ups

- Before a tie, each team's line-up is entered: which two players play partai 1, 2 and 3. The
  captain gives it to the organizer, who enters it (admins only, §4).
- Tally checks: a player plays at most once in a tie; the pair is from that team.
- Partai 1 is meant to be the strongest pair and partai 3 the weakest (the first club's rule).
  Tally shows each pair's levels ("A + C", "B + B") next to it so the organizer can check, but
  doesn't judge strength itself.
- A line-up stays hidden from the public page until both teams' line-ups are in, so neither
  captain sees the other's first.

### 3.6 Scoring a partai

- The admin opens a partai and types the games: 21–17, 19–21, 21–15. Tally checks each game (21
  with a two-point lead, or 22–20 up to 30–29) and that the partai ended at two games won.
- **W.O.** (walkover) and **retired**: the admin picks the winner; the games so far are kept for a
  retirement, none for a walkover.
- The **tie** is won by the team that wins more partai (2–1, 3–0). With *play all partai* off, the
  tie is decided at 2 and the last partai isn't played.
- A score can be corrected. In the pools that's allowed until the knockout is made. In the
  knockout a correction that changes a tie's winner is only allowed while that winner's next tie
  hasn't started.
- Two admins scoring at once: the save checks `updated_at` and refuses a stale form with the new
  score ("Skor sudah diubah admin lain").
- Every line-up, score, correction and walkover goes in `audit_log`.
- Tournament matches **never change the points league** (RFC-005 §3). They don't appear on play
  days, seasons or awards.

### 3.7 Pool standings

Each pool shows a table: ties played, won, lost; partai won–lost; games won–lost; points won–lost.
The order, as in Thomas and Uber Cup groups:

1. Ties won.
2. If two teams are level: the tie between them.
3. If three or more are level: partai difference, then game difference, then point difference,
   over all of the pool's ties; once only two are left level, the tie between them.
4. Still level: the admin decides (*Tentukan urutan*, a lot drawn on the day), audited.

For pairs (one partai a tie) the same rule reads as the usual one: matches won, head-to-head, game
and point difference.

### 3.8 Knockout

- When every pool tie is done, **Buat bagan** (make bracket) fills the knockout with the top teams
  of each pool (the category's *go through* setting).
- The bracket size is the next power of two (6 through → 8, with 2 byes). Byes go to the best
  pool winners. Pool winners are spread out; teams from the same pool go to opposite halves where
  the numbers allow (so with two pools, A1 meets B2 or B3, not A2).
- The admin sees the bracket first and can swap two teams; *Mulai babak gugur* fixes it.
- Each knockout tie has line-ups and partai like a pool tie. The winner moves on by itself.
- The final's winner is **Juara 1**, the loser **Juara 2**. No third-place tie (semifinal losers
  are joint third), unless a later version needs one (§9).
- At the end each team's result is stored: *Juara 1*, *Juara 2*, *Semifinal*, *Perempat final*,
  *Babak gugur*, *Grup*, and each player's through their team. These are what RFC-005 step 4's
  achievements wall and bonus points read later.

### 3.9 The public page

- One page per tournament, tabs per category: **Tim** (teams, captains, levels), **Grup** (pool
  tables and tie results), **Bagan** (the bracket), **Jadwal** (ties not played yet, in order).
  A tie opens to its partai: line-ups (once both are in), games, winner.
- Follows the tally's visibility: anyone with the link for a link tally, admins only for a private
  one. The share card gives a short link (RFC-013).
- While a category is running the open tab refreshes every 30 seconds (a small fetch, only while
  the tab is visible; backs off to 2 minutes after a failure), so people at the hall see scores
  come in.
- The champion team gets a poster (RFC-010 layout: tournament, category, team name, its players).

### 3.10 A tally that's only for a tournament

An organizing group may make a tally just for the tournament. It has no season, so its Ringkasan
would be empty. When a tally has a tournament and no season, its home page opens the tournament
list instead.

## 4. Who can do what

| | Admin | Player / viewer |
|---|---|---|
| Create and edit tournaments, categories, players, teams | yes | no |
| Draw teams and pools, start, make the bracket | yes | no |
| Enter line-ups and scores, W.O., order ties | yes | no |
| See teams, pools, bracket, schedule, line-ups (once both are in), poster | yes | if they can see the tally |

Helpers who enter scores on the day are made admins of the tally (today's invite). Captains enter
nothing themselves in this version (§9).

## 5. Model

```sql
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

CREATE TABLE IF NOT EXISTS tournament_categories (
    id            uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    tournament_id uuid     NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    position      smallint NOT NULL,
    name          text     NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    team_size     smallint NOT NULL CHECK (team_size BETWEEN 2 AND 10),  -- 2 = pairs
    partai        smallint NOT NULL CHECK (partai IN (1, 3, 5)),          -- per tie
    quota         jsonb    NOT NULL DEFAULT '{}',   -- {"A":1,"B":3,"C":2}; {} = no draw by level
    pools         text[]   NOT NULL,                -- {"Eropa","Asia"}
    advance       smallint NOT NULL DEFAULT 2 CHECK (advance BETWEEN 1 AND 4), -- per pool
    all_partai    boolean  NOT NULL DEFAULT true,   -- pools; the knockout stops when decided
    scoring       jsonb    NOT NULL,                -- {"games":3,"game_target":21,"cap":30}
    kind          text     NOT NULL DEFAULT '' CHECK (kind IN ('', 'md', 'wd', 'xd', 'open')),
    stage         text     NOT NULL DEFAULT 'setup' CHECK (stage IN ('setup', 'pools', 'knockout', 'done'))
);

CREATE TABLE IF NOT EXISTS tournament_teams (
    id          uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    name        text     NOT NULL DEFAULT '' CHECK (char_length(name) <= 40), -- '' = its players' names
    pool        smallint,          -- index into pools
    seed        smallint,
    captain_id  uuid REFERENCES participants(id) ON DELETE SET NULL,
    pool_rank   smallint,          -- final place in the pool
    tie_order   smallint,          -- set by the admin when §3.7 step 4 is needed
    result      text CHECK (result IN ('champion', 'final', 'semi', 'quarter', 'knockout', 'pool'))
);

-- A category's players and their level for this tournament.
CREATE TABLE IF NOT EXISTS tournament_players (
    category_id    uuid NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE RESTRICT,
    level          text NOT NULL DEFAULT '' CHECK (char_length(level) <= 10),
    team_id        uuid REFERENCES tournament_teams(id) ON DELETE SET NULL, -- NULL = not drawn yet
    PRIMARY KEY (category_id, participant_id)
);

-- A tie between two teams (a pool round-robin tie, or a knockout tie).
CREATE TABLE IF NOT EXISTS tournament_ties (
    id          uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    stage       text     NOT NULL CHECK (stage IN ('pool', 'knockout')),
    pool        smallint,
    round       smallint NOT NULL, -- pool: the round-robin round; knockout: 1 = first round
    slot        smallint NOT NULL, -- order in the round; knockout: position in the bracket
    team_a      uuid REFERENCES tournament_teams(id) ON DELETE CASCADE,
    team_b      uuid REFERENCES tournament_teams(id) ON DELETE CASCADE, -- NULL = bye / not known yet
    winner      uuid REFERENCES tournament_teams(id) ON DELETE SET NULL,
    UNIQUE (category_id, stage, pool, round, slot)
);

-- One partai of a tie: each side's pair and the games.
CREATE TABLE IF NOT EXISTS tournament_partai (
    tie_id     uuid     NOT NULL REFERENCES tournament_ties(id) ON DELETE CASCADE,
    n          smallint NOT NULL, -- 1, 2, 3, ...
    a1 uuid REFERENCES participants(id), a2 uuid REFERENCES participants(id),
    b1 uuid REFERENCES participants(id), b2 uuid REFERENCES participants(id),
    games      smallint[] NOT NULL DEFAULT '{}', -- a1,b1,a2,b2[,a3,b3]
    winner     char(1) CHECK (winner IN ('a', 'b')),
    finish     text CHECK (finish IN ('played', 'walkover', 'retired')),
    updated_by uuid REFERENCES users(id) ON DELETE SET NULL,
    updated_at timestamptz,
    PRIMARY KEY (tie_id, n)
);
```

- A player with tournament rows can't be deleted (`RESTRICT`), like a player with matches; they can
  be set inactive.
- Game checks go in `scoring.go` as `ValidGame(a, b, target, cap)`, so RFC-008 (Sparing) and best
  of 3 on play days (Deck 327) can use them later.
- Sizes: up to 10 categories a tournament, 64 teams a category, 10 players a team. The first
  tournament: 8 teams, 12 pool ties and up to 7 knockout ties, 3 partai each, so under 60 partai.

## 6. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}/turnamen` | who can see the tally | the list; admins get *+ Buat turnamen* |
| `GET/POST /t/{slug}/turnamen/new`, `/{tid}/edit`, `POST /{tid}/delete` | admin | the tournament form; delete asks first and only while nothing is scored |
| `GET /t/{slug}/turnamen/{tid}` | who can see the tally | the public page; `?k={cid}&tab=tim\|grup\|bagan\|jadwal` |
| `GET /t/{slug}/turnamen/{tid}/live?k={cid}&tab=…` | who can see the tally | the same content without the page frame, for the refresh |
| `GET/POST /t/{slug}/turnamen/{tid}/k/new`, `/k/{cid}/edit` | admin | a category's settings |
| `GET/POST …/k/{cid}/pemain` | admin | players and their levels |
| `GET/POST …/k/{cid}/tim` | admin | teams, names, pools, captains, players by hand |
| `GET/POST …/k/{cid}/undi` | admin | the team draw with the live reveal, redraw, swap, fix |
| `POST …/k/{cid}/mulai` | admin | start: fix pools, make the ties |
| `GET/POST /t/{slug}/turnamen/{tid}/tie/{id}` | admin (view: everyone) | line-ups and partai scores |
| `POST …/k/{cid}/urutan` | admin | order a level that §3.7 can't split |
| `POST …/k/{cid}/bagan`, `…/bagan/mulai`, `…/bagan/tukar` | admin | make, start, swap in the bracket |
| `GET …/k/{cid}/poster` | who can see the tally | the champion poster |

- Metrics: `tally.tournaments` (created, drawn, started, partai scored, corrected, bracket made,
  champion) and the README table. A Grafana panel in homelab as usual.
- Guide (ID and EN): a *Turnamen* section with screenshots.

## 7. Questions for opan

Defaults are in bold; the build follows them unless changed.

1. **Who enters line-ups and scores:** **admins only** (helpers invited as admins for the day), or a
   *captain* or *scorer* role.
2. **Ties in a pool:** **the order in §3.7**, or simpler.
3. **Third place:** **none, joint third**, or a third-place tie.
4. **Tournament-only tally:** **home opens Turnamen when there's no season** (§3.10).
5. **Player pages:** **nothing yet**; "Turnamen: juara 1×" comes with RFC-007's achievements wall.

### 7.1 For the first club's organizer

1. **Who goes through:** the rules say "3 team terbaik" from the pools, then "2 grup terbaik".
   Is that the top 3 of each pool of 4 (6 teams), then a second round? Or the top 2 of each pool
   into semifinals (A1–B2, B1–A2), then the final? Tally's default would be the semifinals.
2. **All 3 partai** in a pool tie even when it's 2–0? And in the knockout?
3. **Scoring:** best of 3 to 21 for every partai, or one game (e.g. to 21 or 30) to fit the day?
4. **Line-ups:** given before each tie, or once for the whole day? Is the rule "a player plays
   once per tie" (so everyone of the 6 plays every tie), or can a team rest players?
5. **The draw:** teams are countries; is the country (and so the pool) of each team fixed before
   the draw, with players drawn into it? And does the draw also pick the captain, or the team
   after?

## 8. Risks

- **A short timeline.** The draw has to work by 9 January; everything needed for it is in PR 1,
  with a day spare to try it with the organizer.
- **The live draw on a phone.** The reveal page is one column, large type, no menus, and works in
  portrait for a screen recording. The result is stored before the first reveal, so a dropped
  connection mid-stream loses nothing.
- **Scoring at the venue.** One partai per screen with big number fields, the check on save. Tested
  at 390px.
- **A correction after the bracket moved on.** §3.6 only allows it while the next tie hasn't
  started; otherwise the admin corrects the later tie first.
- **Odd numbers.** Uneven pools and byes are handled; a pool of 3 isn't at a disadvantage because
  standings compare ties won.

## 9. Not in this RFC

- Captains or players entering line-ups or scores themselves.
- Singles partai in a team tie (a *Thomas Cup* has singles; this version is doubles only).
- Courts and times; the *Jadwal* tab is the order only.
- A third-place tie; knockout only or round robin only as formats (both fall out of this later).
- Sign-up by players, entry fees, tournaments for other clubs (RFC-005 step 8).
- Bonus points to the league and the achievements wall (RFC-007).
- Checking eligibility from attendance (e.g. "played at least twice in December and January"):
  possible when the club's mabar is on tally; not needed for the first tournament.

## 10. Plan

Dates are for the first tournament (draw 9 January, play 17 January 2027).

- [x] This RFC (#69), §7 defaults accepted 2027-01-02; §7.1 waits for the organizer.
- [ ] **PR 1, setup and draw, live by 7 January:** tables, the Turnamen menu and list, tournament
  and category forms, players with levels (new guests), teams with names, pools and captains, the
  team draw with quota check, live reveal, redraw, swap and fix, the public page with *Tim*,
  tournament-only home (§3.10), guide, tests. 8 January for the organizer to try it.
- [ ] **PR 2, pools, live by 13 January:** start, round-robin ties, line-ups with their checks,
  the partai score form with `ValidGame`, W.O. and retired, pool standings (§3.7), tie ordering,
  *Grup* and *Jadwal* tabs, the 30 s refresh, audit, metrics.
- [ ] **PR 3, knockout, live by 15 January:** the bracket from the pools with byes and spread,
  swap, start, winners moving on, corrections, results per team and player, *Bagan* tab, champion
  poster, share card. 16 January for a dry run with the organizer.
