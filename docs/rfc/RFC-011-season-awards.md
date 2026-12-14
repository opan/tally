# RFC-011: Penghargaan (awards counted from the data)

- **Status:** Accepted (opan, 2026-12-10, PR #50). Redesigned as custom awards in their own menu
  (opan, 2026-12-12, after the mock-up).
- **Author:** opan
- **Created:** 2026-12-10
- **Scope:** every tally, both login modes
- **Related:** RFC-010 (voting: the voted awards this sits next to), RFC-003 (seasons belong to
  a leaderboard), RFC-001 (points-only plays). RFC-007 to RFC-009 are reserved for the
  tournament steps (RFC-005). Deck card 376.

## Complexity score: **6 / 10**

Most of it is counting what tally already stores: match results, points-only plays and
attendance. On top of that: a table of the awards admins define, and two small tables that fix
the winners. Also a new menu page that lists the awards and the season's polls. The poster
reuses RFC-010's.

## 1. Problem

Some awards don't need a vote, because the data already decides them. The club wants to know who
**won the most** in a season. In a race to 42 that's the player who reached the full 42 points
most often. Today someone would have to count that by hand from the sheet or the play days.

Voting (RFC-010) can't do it: a poll is people's opinion, and here the answer is a number.

A fixed list of awards isn't enough either: every club has its own fun awards (*Paling sering
kalah*, the king of each play day). So admins build their own from the data tally has.

## 2. Decided (opan)

1. **Name:** **Penghargaan** (ID) / **Awards** (EN). *Voting* stays the name for awards players
   vote on. (2026-12-10)
2. **Wins:** a play with match data counts by its result. A play without match data (points
   only) counts as a win when its points reach the win mark (§4.1). (2026-12-10)
3. **Ties:** tie-breaks decide, then joint places (§4.3). (2026-12-10)
4. **Winners are fixed** when what the award covers is over (§5.3). A score corrected later
   doesn't change them; an admin can recount. (2026-12-10)
5. **Poster and badge:** one poster per award, and a badge on the winner's player page.
   (2026-12-10)
6. **Admins build the awards** from a list of things to count, instead of turning presets on
   or off. The old presets become examples. (2026-12-11)
7. **Its own menu**: **Penghargaan** is a top-level menu item. An award covers **every season,
   one season, every mabar or one mabar**. The season's **Voting** is listed in the same menu,
   and the season page no longer carries the poll card. (2026-12-11, mock-up approved
   2026-12-12)
8. **Nothing by default**: a board starts with no awards. (2026-12-10)

## 3. What an admin chooses

| Field | Choices |
|---|---|
| **Name** | free text, up to 40 characters, e.g. "Paling banyak menang" |
| **For** | *Musim* (season) or *Mabar* (one play day) |
| **Which** | *every* (carries on to new seasons or play days by itself) or one named season / play day |
| **Count** | one measure from §4.2 |
| **Winner** | most or least |
| **Minimum plays** | 0 to 99. Players (or pairs) with fewer plays in the period don't count. 0 = no minimum |
| **Tie-breaks** | up to two more measures from §4.2, each "more" or "less". Left empty = joint winners |

Awards belong to a **leaderboard** (a board's seasons share them). Only the measures that fit
the board and the choice of season or mabar are offered (§4.2).

**Examples** (*Mulai dari contoh*) fill the form; the admin can change anything before saving.

| Example | Counts | Tie-breaks | For |
|---|---|---|---|
| Paling banyak menang | wins, most | fewer plays, more points | every season |
| Paling rajin | days present, most | more plays, more points | every season |
| Paling banyak main | plays, most | more wins, more points | every season |
| Rasio menang terbaik | win rate, most, min 5 plays | more plays, more points | every season |
| Pasangan terbaik | wins together, most | fewer plays together, more points together | every season (doubles only) |
| Hari terbaik | most points in one day | more points | every season |
| Raja mabar | wins, most | fewer plays, more points | every mabar |
| Raja beruntun | longest winning streak | more wins | every season |
| Paling sering kalah | losses, most, min 3 plays | fewer plays | every season |

Top points in the season isn't an example: that's the leaderboard's #1.

## 4. Counting

### 4.1 What counts as a win

- **With match data:** the player's side has result `win`. A draw isn't a win. A match saved when
  court time ran out (e.g. 38–30) is a win for the side ahead.
- **Without match data** (Poin tab or sheet import, RFC-001): there's no result, only points. In a
  race to a target (continuous format, e.g. 42), a finished game's winner ends with the full
  target plus the season's win bonus. So a points-only play counts as a win when its points are
  at least `target + win bonus` (42 for the default badminton season), and a loss below that.
- Other formats (games to 21, points by result) can't enter points-only plays, so their wins
  come from matches only.
- Extra points (*Poin tambahan*) count as points but are never a play, win or loss.

### 4.2 Measures

| Measure (ID) | Key | What it is | Offered for |
|---|---|---|---|
| Menang | `wins` | §4.1 | boards with plays (not counter) |
| Kalah | `losses` | matches lost, plus points-only plays below the win mark | not counter |
| Main | `plays` | matches plus points-only plays | not counter |
| Hari hadir | `days` | play days ticked present, or with points that day | seasons only |
| Poin | `points` | leaderboard points, extra points included | every board |
| Rasio menang | `win_rate` | wins ÷ plays | not counter |
| Rata-rata poin per main | `avg_points` | points from plays ÷ plays | not counter |
| Poin terbanyak dalam satu hari | `best_day` | the player's best play day (shown with its date) | seasons only |
| Menang beruntun terpanjang | `streak` | most wins in a row, by play day then entry time | not counter |
| Menang bersama | `pair_wins` | per doubles pair: matches won together | doubles boards, not counter |
| Main bersama / Poin bersama | `pair_plays`, `pair_points` | per pair; tie-breaks only | with `pair_wins` |

Draws aren't a measure: badminton doesn't have them. Pair measures rank pairs, not players, so
an award counting `pair_wins` only offers pair tie-breaks, and the others never offer them.

### 4.3 Ranking, ties and empty awards

- Sort by the measure (most or least), then the tie-breaks in order. Rows level on every key
  share a place. Places 1 to 3 are kept (at most 50 rows, for many joint places).
- For **most**, a count of zero never places. For **least**, a player needs at least one play
  (and the minimum), so a no-show can't win *Paling sedikit kalah*.
- When a tie-break decided a place, a small note says which one: "Mbak Servis di atas Mas Gembul:
  lebih sedikit main (8 vs 9)". At most two notes per award.
- An award nobody qualifies for shows "Belum ada yang memenuhi syarat".

## 5. How it works

### 5.1 The Penghargaan menu

- A new menu item (side menu on wide screens, *Lainnya* on phones). The tally menu is only for
  admins, so members reach the page from the Ringkasan card; the page itself is open to everyone
  who can see the board. Page: `/t/{slug}/penghargaan` (`/awards` already means extra points),
  with a season picker (default: the season Ringkasan shows).
- **Musim ini:** each season award that covers the chosen season: winner, places 2 and 3, the
  tie-break note, and a *Sementara* or *Final* badge.
- **Tiap mabar:** each mabar award, with the winner of the latest two play days of that season;
  *Semua mabar* opens the award's page.
- **Voting:** the season's polls (RFC-010), linking to their pages; admins get *+ Voting baru*.
  Their pages, posters and rules don't change.
- Admins get **+ Buat penghargaan**. Members see the page read-only.
- **Award page** (`/t/{slug}/penghargaan/{id}`): the rule in words, the ranking (or every play day's
  winner), and for admins *Ubah*, *Hapus* (asks first) and *Hitung ulang*.

### 5.2 Other pages

- **Ringkasan:** a small Penghargaan card for the shown season, one line per award (the latest
  play day for mabar awards), linking to the menu. Hidden when no award covers the season.
  The poll card stays as it is, so voting stays one tap away.
- **Season page:** the poll card is replaced by one line linking to the menu for that season.
- **Player page:** badges for fixed winners (PR 2).

### 5.3 Sementara, fixing the winners, recount

- A **season award** is *Sementara* (*So far*) while the season runs, counted on every load. When
  the season ends (the day after its end date, WIB) or is archived, the first page load after
  that counts once more and stores the top places. A **mabar award** is fixed the same way the
  day after that play day.
- Nothing runs at midnight; it works like a poll's closing time in RFC-010.
- After that, the stored winners show. A score corrected later doesn't change them.
- **Hitung ulang** (admin): counts the award again for the chosen season (and every play day of
  it, for a mabar award) and replaces the stored winners. It asks first and goes in the audit
  log. A running season can't be recounted (it's still live).
- Moving a season's end (or a play day's date) into the future after fixing makes it live again:
  the stored winners are cleared.
- **Editing an award** clears its stored winners: they're counted again with the new rule, at
  once for what's already over. **Deleting** removes them.

### 5.4 Winner poster (PR 2)

The RFC-010 poster, with the award name instead of the poll title and the number instead of
votes ("7 menang", "4 hari"). Only once the winners are fixed. One per award and season (or
play day). File name `<tally>-<award>-<season>.png`.

## 6. Model

The counts come from what exists: `match_sides` and `match_players` of the season's finished
matches, `point_awards` (per match, `kind = 'score'` for points-only plays, the rest as extra
points), the season's `scoring` (`target`, `win_bonus`) and `round_attendance`. One read of the
season per page; a season has at most a few hundred plays.

```sql
-- Awards admins build for a leaderboard.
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

-- One fixed result: an award for one season (target = the period) or one play day (target = the round).
CREATE TABLE IF NOT EXISTS award_results (
    award_id  uuid        NOT NULL REFERENCES awards(id) ON DELETE CASCADE,
    target    uuid        NOT NULL,
    period_id uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    round_id  uuid        REFERENCES rounds(id) ON DELETE CASCADE,
    fixed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (award_id, target)
);

CREATE TABLE IF NOT EXISTS award_places (
    award_id       uuid     NOT NULL,
    target         uuid     NOT NULL,
    position       smallint NOT NULL,
    place          smallint NOT NULL CHECK (place BETWEEN 1 AND 3),
    participant_id uuid     NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    partner_id     uuid     REFERENCES participants(id) ON DELETE CASCADE, -- pair measures
    keys           float8[] NOT NULL, -- the measure, then the tie-break values
    day            date,              -- best_day only
    PRIMARY KEY (award_id, target, position),
    FOREIGN KEY (award_id, target) REFERENCES award_results (award_id, target) ON DELETE CASCADE
);
```

- Measure keys are stable in code; labels come from the locales.
- Deleting a player removes their places, as with poll votes.

## 7. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}/penghargaan` | who can see the board | The menu page (§5.1), `?season=` |
| `GET /t/{slug}/penghargaan/new` | admins | Form; `?example=` fills it, *Pratinjau* shows the ranking without saving |
| `POST /t/{slug}/penghargaan` | admins | Create (or preview) |
| `GET /t/{slug}/penghargaan/{id}` | who can see the board | Award page, `?season=` |
| `GET`/`POST /t/{slug}/penghargaan/{id}/edit` | admins | Change it |
| `POST /t/{slug}/penghargaan/{id}/delete` | admins | Delete it |
| `POST /t/{slug}/penghargaan/{id}/recount` | admins | Count a finished season again |
| `GET /t/{slug}/penghargaan/{id}/poster` | who can see the board | Winner poster once fixed, `?season=` or `?day=` |

- Forms use the existing `form_token` guard where a double submit would matter. Creating,
  editing, deleting, fixing and recounting go to the audit log.
- The guide (ID and EN) gets a **Penghargaan** section with fictional names.
- Metric: `tally.season_awards{action=created|edited|deleted|fixed|recounted}`.

## 8. Risks

- **A loser reaching 42 in a points-only play.** With deuce scores allowed and no win bonus, a
  loser could reach 42 (e.g. 44–42) and their points-only play would count as a win. Rare, and
  only for plays without match data. Setting a win bonus removes it.
- **Odd rules.** An admin can build a strange award ("least points, no minimum"). The preview
  shows who would win before saving, and the rule is spelled out on the award's page.
- **A score fixed after the winners are fixed.** They stay (decision 4) until an admin recounts.
- **Changing the season's scoring** after plays were entered changes which points-only plays
  count as wins, until the winners are fixed.
- **People reading *Sementara* as final.** The badge says *Sementara*; there's no poster or
  badge until the winners are fixed.

## 9. Not in this RFC

- Measures tally doesn't record (smashes, longest rally) and free-form formulas.
- Awards across several seasons or all time. Possible later with the same counting.

## 10. Plan

- [x] This RFC, with opan's answers (§2), and the mock-up of the menu (2026-12-12).
- [x] PR 1 (#51, reworked): awards table, counting and measures, the menu page, form with
      examples and preview, award page, Ringkasan card, season page link, fixing, recount,
      guide, tests.
- [x] PR 2 (#54): the poster (`GET /t/{slug}/penghargaan/{id}/poster`, `?season=` or `?day=`) and the player-page badges.
