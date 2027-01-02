# RFC-009: Turnamen internal (groups, then knockout)

- **Status:** Draft
- **Author:** opan
- **Created:** 2027-01-02
- **Scope:** every tally, both login modes
- **Related:** RFC-005 step 6 (this plan), RFC-006 (gender and level on players), RFC-013 (short
  links), RFC-010 (the poster layout). RFC-007 (Turnamen eksternal) and RFC-008 (Sparing) stay
  reserved; this one goes first because a club needs it now.

## Complexity score: **7 / 10**

New tables for tournaments, categories, entries and matches; a group draw and round-robin
schedule; group standings with badminton's tie rules; a knockout bracket filled from the groups;
and a public page people follow during the day. Nothing touches the points league.

## 1. Problem

A group wants to run its own tournament: a few categories (Ganda Putra, Ganda Campuran, ...),
round-robin groups in the morning, a knockout in the afternoon. Today they do it on paper or a
spreadsheet and post photos of it in the WhatsApp group. Tally has the players, the login and the
share links, but nothing for a draw, group tables or a bracket.

The aim is that an organizer can set it up the evening before, enter scores on a phone during the
day, and everyone follows one link.

## 2. Decided (opan, 2027-01-02)

1. **Format:** round-robin groups, then a knockout of the best of each group.
2. **Scoring:** best of 3 games to 21, rally point, deuce to 30 (win by two, 30 wins at 29–29).
3. **Entrants:** players from the tally's list, or a new name typed in, which is added to the list
   as a guest (RFC-006 `membership = 'guest'`).
4. **Timing:** the first tournament on tally has its draw on **9 January 2027** and is played on
   **17 January 2027**, so the draw ships first (§10), and scores and the knockout follow.
5. **The draw happens in tally** (pairs and groups), in front of everyone, with the public page
   showing the result.

The first club to use it signs players up alone by level (A, B, C), draws pairs, then plays groups
of 3 pairs. What the pair rule is and how many go through from a group are still to be confirmed
with its organizer (§7), so both are settings, not fixed rules.

## 3. How it works

### 3.1 A tournament and its categories

- The **Turnamen** menu item sits after Penghargaan for admins. It shows a list of the tally's
  tournaments and *+ Buat turnamen*.
- A **tournament** has a name ("Turnamen HUT Klub 2027"), a date (or first and last day), a venue
  and a note. It starts as *Persiapan* (setup), becomes *Berjalan* when the first category starts,
  and *Selesai* when every category has a champion.
- A tournament has one or more **categories**: a name ("Ganda Putra"), singles or doubles, and
  an optional kind (MD, WD, XD, MS, WS, open). The kind only adds a warning when a player's gender
  doesn't fit it (RFC-006 gender is optional, so it never blocks).
- Per category the admin sets: **group size** (3 to 6, default 4) and **how many go through**
  from each group (1 or 2, default 2).

### 3.2 Entries

- An **entry** is one player (singles) or a pair (doubles). The admin picks from the tally's
  players, or types a new name; a new name becomes a guest player on the list, so their matches
  show on their player page like anyone's.
- A player can be in several categories, but only once per category.
- An admin can mark entries as **seeds** (1, 2, 3, ...). Seeds are spread over the groups.
- Entries can be added, removed or edited until the category's draw is made.

### 3.2a Drawing the pairs (optional)

For a doubles category whose players sign up alone, the admin chooses **Pasangan diundi** (pairs
drawn) instead of entering pairs.

- The admin adds **players**, not pairs, each with a **level** for this category (A, B, C ...; it
  starts from the player's RFC-006 level when set, and can be changed here without touching the
  player).
- The admin sets the **pair rule**: a list of level combinations and how many of each, e.g.
  *A + C × 8, B + C × 8, B + B × 8*. Tally checks the rule uses every player exactly once and says
  what doesn't add up ("Level C: 16 pemain, aturan memakai 16").
- A shortcut fills the rule: **Kuat dengan lemah** (the strongest level with the weakest, then
  inwards), or **Sesama level** (same level together).
- **Undi pasangan**: tally draws at random within the rule. As with groups, the admin sees the
  pairs first, can **Undi ulang** or swap two players, and **Tetapkan pasangan** fixes them. The
  pairs then are ordinary entries, and the group draw (§3.3) follows.
- The draw is shown as it happens on the public page (*Peserta* tab), so people watching the
  draw on a phone see the same result.

### 3.3 Group draw and round robin

- **Undi grup** (draw): seeds go first, one per group (seed 1 to A, seed 2 to B, ...), the rest at
  random. Groups fill as evenly as the numbers allow (14 entries at size 4: 4, 4, 3, 3).
- The admin sees the draw before it's final: **Undi ulang** (redraw) or move an entry to another
  group. **Mulai kategori** (start) fixes the groups and creates the round-robin matches.
- Matches are ordered so nobody plays twice in a row where the group size allows (circle method).
  The order is a suggestion; any match can be scored in any order.

### 3.4 Scoring a match

- An admin opens a match and types the games: 21–17, 19–21, 21–15. Tally checks each game (21 with
  a two-point lead, or 22–20 up to 30–29) and that the match ended at two games won.
- **W.O.** (walkover) and **retired**: the admin picks the winner; the games played so far are
  kept for a retirement, none for a walkover. These count as a win 2–0 in games for standings, with
  the points actually played.
- A score can be corrected. In the groups that's always allowed until the knockout is drawn. In the
  knockout a correction that changes the winner is only allowed while the next match isn't
  scored yet; the next match's entry changes with it.
- Every score, correction, walkover and draw goes in `audit_log`.
- Tournament matches **never change the points league** (RFC-005 §3). They don't appear on play
  days, seasons or awards.

### 3.5 Group standings

Each group shows a table: matches played, won, lost, games won–lost, points won–lost. The order is
the usual badminton rule for group play (as in BWF round-robin events):

1. Matches won.
2. If two entries are level: the match between them.
3. If three or more are level: game difference, then point difference among all of the group's
   matches; once only two are left level, the match between them.
4. Still level: the admin decides (*Tentukan urutan*, a lot drawn on the day), audited.

An entry that withdraws during the groups: its played matches stay, the rest count as walkovers.

### 3.6 Knockout

- When every group match is scored, **Buat bagan** (make bracket) fills the knockout with the top
  1 or 2 of each group.
- The bracket size is the next power of two (6 through → 8, with 2 byes). Byes go to the best
  group winners.
- Group winners are spread out (A1 top, B1 bottom, ...); a runner-up never meets the winner of its
  own group before the final where the numbers allow, and entries from the same group go to
  opposite halves.
- The admin sees the bracket before it's final and can swap two entries; *Mulai babak gugur*
  fixes it.
- A winner moves on by itself. The final's winner is the **champion**; no third-place match (both
  semifinal losers are joint third, as is usual in badminton).
- At the end each entry's result is stored: *Juara*, *Final*, *Semifinal*, *Perempat final*,
  *Babak gugur* (an earlier knockout round), *Grup*. These are the results RFC-005 step 4's
  achievements wall and bonus points read later.

### 3.7 The public page

- One page per tournament, tabs per category: **Grup** (tables and results), **Bagan** (the
  bracket), **Jadwal** (matches not yet played, in order) and **Peserta**.
- Follows the tally's visibility: anyone with the link for a link tally, admins only for a
  private one. The share card gives a short link (RFC-013), so one link goes in the group chat.
- While a category is running the page refreshes its content every 30 seconds (a small fetch, only
  while the tab is visible), so people at the venue see scores come in without reloading.
- The champion of each category gets a poster (RFC-010 layout, the tournament and category name,
  the pair's names).

### 3.8 A tally that's only for a tournament

An organizing group may make a tally just for the tournament. Such a tally has no season yet, so
its Ringkasan would be empty. When a tally has a tournament and no season, its home page opens the
tournament list instead; everything else stays as it is.

## 4. Who can do what

| | Admin | Player / viewer |
|---|---|---|
| Create and edit a tournament, categories, entries | yes | no |
| Draw, redraw, start, make the bracket | yes | no |
| Enter or correct scores, W.O., order ties | yes | no |
| See groups, bracket, schedule, entries, poster | yes | if they can see the tally |

Helpers who enter scores on the day are made admins of the tally (today's invite). A separate
*scorer* role is in §9.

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
    scoring    jsonb       NOT NULL, -- {"games":3,"game_target":21,"cap":30}
    created_by uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on >= starts_on)
);

CREATE TABLE IF NOT EXISTS tournament_categories (
    id            uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    tournament_id uuid     NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    position      smallint NOT NULL,
    name          text     NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    doubles       boolean  NOT NULL,
    kind          text     NOT NULL DEFAULT '' CHECK (kind IN ('', 'md', 'wd', 'xd', 'ms', 'ws', 'open')),
    group_size    smallint NOT NULL DEFAULT 4 CHECK (group_size BETWEEN 3 AND 6),
    advance       smallint NOT NULL DEFAULT 2 CHECK (advance IN (1, 2)),
    stage         text     NOT NULL DEFAULT 'setup' CHECK (stage IN ('setup', 'groups', 'knockout', 'done'))
);

CREATE TABLE IF NOT EXISTS tournament_entries (
    id          uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    seed        smallint CHECK (seed BETWEEN 1 AND 32),
    group_no    smallint,          -- 0 = A, 1 = B, ... once drawn
    group_rank  smallint,          -- final place in the group, once the groups are done
    tie_order   smallint,          -- set by the admin when §3.5 step 4 is needed
    result      text CHECK (result IN ('champion', 'final', 'semi', 'quarter', 'knockout', 'group')),
    withdrawn   boolean  NOT NULL DEFAULT false,
    UNIQUE (category_id, seed)
);

CREATE TABLE IF NOT EXISTS tournament_entry_players (
    entry_id       uuid NOT NULL REFERENCES tournament_entries(id) ON DELETE CASCADE,
    category_id    uuid NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE RESTRICT,
    PRIMARY KEY (entry_id, participant_id),
    UNIQUE (category_id, participant_id) -- once per category
);

-- Pasangan diundi (§3.2a): the players and their level before the pairs are drawn.
CREATE TABLE IF NOT EXISTS tournament_pool (
    category_id    uuid NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE RESTRICT,
    level          text NOT NULL CHECK (char_length(level) BETWEEN 1 AND 10),
    PRIMARY KEY (category_id, participant_id)
);
-- tournament_categories also gets: pair_draw boolean NOT NULL DEFAULT false,
--                                  pair_rule jsonb   NOT NULL DEFAULT '[]' -- [{"a":"A","b":"C","n":8}, ...]

CREATE TABLE IF NOT EXISTS tournament_matches (
    id          uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid     NOT NULL REFERENCES tournament_categories(id) ON DELETE CASCADE,
    stage       text     NOT NULL CHECK (stage IN ('group', 'knockout')),
    group_no    smallint,          -- group matches
    round       smallint NOT NULL, -- group: the round-robin round; knockout: 1 = first round
    slot        smallint NOT NULL, -- order within the round; knockout: position in the bracket
    entry_a     uuid REFERENCES tournament_entries(id) ON DELETE CASCADE,
    entry_b     uuid REFERENCES tournament_entries(id) ON DELETE CASCADE, -- NULL = bye / not known yet
    games       smallint[] NOT NULL DEFAULT '{}', -- a1,b1,a2,b2[,a3,b3]
    winner      uuid REFERENCES tournament_entries(id) ON DELETE SET NULL,
    finish      text CHECK (finish IN ('played', 'walkover', 'retired')),
    updated_by  uuid REFERENCES users(id) ON DELETE SET NULL,
    updated_at  timestamptz,
    UNIQUE (category_id, stage, group_no, round, slot)
);
```

- A player with tournament entries can't be deleted (`RESTRICT`), the same way a player with
  matches is kept; they can be set inactive.
- Game checks go in `scoring.go` as `ValidGame(a, b, target, cap)`, so RFC-008 (Sparing) and
  best-of-3 matches on play days (Deck 327) can use them later.
- Sizes: up to 10 categories a tournament, 64 entries a category; a 64-entry category in groups
  of 4 is 96 group matches plus 31 knockout matches.

## 6. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}/turnamen` | who can see the tally | the list; admins get *+ Buat turnamen* |
| `GET/POST /t/{slug}/turnamen/new`, `/{tid}/edit`, `POST /{tid}/delete` | admin | the tournament form; delete asks first and only while nothing is scored |
| `GET /t/{slug}/turnamen/{tid}` | who can see the tally | the public page, first category; `?k={cid}&tab=grup\|bagan\|jadwal\|peserta` |
| `GET /t/{slug}/turnamen/{tid}/live?k={cid}&tab=…` | who can see the tally | the same content without the page frame, for the 30 s refresh |
| `GET/POST /t/{slug}/turnamen/{tid}/k/new`, `/k/{cid}/edit` | admin | a category's settings |
| `GET/POST /t/{slug}/turnamen/{tid}/k/{cid}/peserta` | admin | entries and seeds |
| `POST …/k/{cid}/undi`, `…/k/{cid}/mulai`, `…/k/{cid}/pindah` | admin | draw, start, move an entry between groups |
| `POST …/k/{cid}/bagan`, `…/k/{cid}/bagan/mulai`, `…/k/{cid}/bagan/tukar` | admin | make, start, swap in the bracket |
| `GET/POST /t/{slug}/turnamen/{tid}/m/{mid}` | admin | score a match, W.O., retired |
| `POST …/k/{cid}/urutan` | admin | order a tie that §3.5 can't split |
| `GET /t/{slug}/turnamen/{tid}/k/{cid}/poster` | who can see the tally | the champion poster, once there is one |

- Metrics: `tally.tournaments` (created, category started, match scored, corrected, bracket made,
  champion) and the README table. A Grafana panel in homelab as usual.
- Guide (ID and EN): a *Turnamen* section with screenshots.

## 7. Questions for opan

Defaults are in bold; the build follows them unless changed.

1. **Who enters scores:** **admins only** (helpers are invited as admins for the day), or a
   *scorer* role that can only enter scores.
2. **Ties in a group:** **the BWF order in §3.5**, or simpler (matches won, then point difference).
3. **Third place:** **no match, joint third**, or a third-place match.
4. **Tournament-only tally:** **home opens Turnamen when there's no season** (§3.8), or leave the
   home page as it is.
5. **Player pages:** **nothing in PR 1–3**; the "Turnamen: juara 1×" line comes with RFC-007's
   achievements wall. Or add the line now.

### 7.1 For the first club's organizer

Asked through opan; each has a setting, so the build doesn't wait on them.

1. **How are pairs made?** Drawn across levels (which combinations, how many each), or chosen by
   the organizer?
2. **"Super Team":** pairs playing as pairs, or teams of several pairs playing team ties? Team ties
   are a different format (a tie of several *partai*); if that's it, this RFC needs a team stage
   before PR 2.
3. **How many go through** from each group of 3: the winner only (8 groups → quarterfinals) or the
   top two (→ round of 16)?
4. **Scoring:** best of 3 to 21 for every match, or one game for the groups to save time?

## 8. Risks

- **Scoring on a phone at the venue.** The score form is one match per screen, three pairs of
  number fields with big inputs, and the check happens on save, not while typing. Tested at 390px.
- **Two admins scoring the same match.** The save checks `updated_at` and refuses a stale form
  with "Skor sudah diubah admin lain" and the new score, so nobody overwrites the other.
- **A correction after the bracket moved on.** §3.4 only allows changing a knockout winner while
  the next match isn't scored; otherwise the admin corrects the later match first.
- **Odd numbers.** Uneven groups (3 and 4) are normal; standings compare matches won, so a group
  of 3 isn't at a disadvantage for going through. Byes only happen in the first knockout round.
- **The live refresh on slow venue Wi-Fi.** It fetches only the open tab's HTML fragment, stops in
  background tabs, and backs off to 2 minutes after a failed fetch.

## 9. Not in this RFC

- A scorer role or player self-reporting of scores.
- Courts and times (a court assignment and "on court now"); the *Jadwal* tab is the order only.
- Knockout only or round robin only as formats (both fall out of this later: groups of all entries,
  or a bracket without groups).
- Sign-up by players, entry fees, tournaments for other clubs (RFC-005 step 8).
- Bonus points to the league and the achievements wall (RFC-007).
- Best of 3 for play day matches (Deck 327).

## 10. Plan

Dates are for the first tournament (draw 9 January, play 17 January 2027).

- [ ] This RFC, with opan's answers to §7 (and §7.1 from the organizer).
- [ ] **PR 1, setup and draw, live by 7 January:** tables, the Turnamen menu and list, tournament
  and category forms, entries with seeds and new guest players, *Pasangan diundi* with levels and
  the pair rule (§3.2a), the group draw (§3.3) with redraw, move and fix, the public page with
  *Peserta* and *Grup* (groups only, no scores yet), tournament-only home (§3.8), guide, tests.
  A day spare for the organizer to try it before the draw.
- [ ] **PR 2, groups, live by 13 January:** round-robin matches, the score form with `ValidGame`,
  W.O. and retired, standings with §3.5, tie ordering, *Jadwal* tab, the 30 s refresh, audit,
  metrics.
- [ ] **PR 3, knockout, live by 15 January:** make the bracket from the groups with byes and
  spread, swap, start, winners moving on, corrections, results per entry, *Bagan* tab, champion
  poster, share card. 16 January for a dry run with the organizer.
