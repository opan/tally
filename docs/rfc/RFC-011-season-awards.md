# RFC-011: Penghargaan (automatic season awards)

- **Status:** Accepted (opan, 2026-12-10, PR #50); poster and tie-break defaults in §3 for opan to confirm
- **Author:** opan
- **Created:** 2026-12-10
- **Scope:** every tally, both login modes
- **Related:** RFC-010 (voting: the voted awards this sits next to), RFC-003 (seasons belong to
  a leaderboard), RFC-001 (points-only plays). RFC-007 to RFC-009 are reserved for the
  tournament steps (RFC-005). Deck card 376.

## Complexity score: **4 / 10**

Most of it is counting what tally already stores: match results, points-only plays and
attendance. On top of that: two small tables, one for the awards an admin turned on and one
that fixes the winners when the season ends. The poster reuses RFC-010's.

## 1. Problem

Some awards don't need a vote, because the data already decides them. The club wants to know who
**won the most** in a season. In a race to 42 that's the player who reached the full 42 points
most often. Today someone would have to count that by hand from the sheet or the play days.

Voting (RFC-010) can't do it: a poll is people's opinion, and here the answer is a number.

## 2. Decided (opan, 2026-12-10)

1. **Name:** **Penghargaan** (ID) / **Awards** (EN). *Voting* stays the name for awards players
   vote on. A season can have both cards.
2. **Wins:** a play with match data counts by its result. A play without match data (points
   only) counts as a win when its points reach the win mark (§4.1).
3. **Ties:** a tie-break decides (§4.2).
4. **Winners are fixed** when the season ends (§5.2). A score corrected later doesn't change them.
5. **Poster and badge:** a winner poster, and a badge on the winner's player page.
6. **Adjustable by admin:** admins turn awards on or off per season. **All off by default**:
   an admin picks the ones the club wants (opan, 2026-12-10, after the first draft).

## 3. Defaults (proposed, opan to confirm)

opan's answers leave these open. Until opan says otherwise:

- **One poster per award**, like one poster per poll in RFC-010.
- **Tie-breaks** as in §4.2.
- **Admins can recount** a finished season by hand if a score was wrong (§5.2).

## 4. The awards

Each award is worked out from the season's data, for every player who played in it.

| Award (ID / EN) | Counts | Tie-break, in order | Works for |
|---|---|---|---|
| **Paling banyak menang** / Most wins | Wins (§4.1) | fewer plays, more season points | every type except counter |
| **Paling rajin** / Most present | Play days attended | more plays, more season points | every type |
| **Paling banyak main** / Most played | Matches plus points-only plays | more wins, more season points | every type except counter |
| **Rasio menang terbaik** / Best win rate | Wins ÷ plays, for players with at least half the plays of the busiest player | more plays, more season points | every type except counter |
| **Pasangan terbaik** / Best pair | Doubles matches won together, per pair | fewer matches together, more points together | doubles, matches only |
| **Hari terbaik** / Best day | Most points on one play day | more season points, earlier day | every type |

Top points in the season isn't an award: that's the leaderboard's #1, already on the leaderboard
and its poster.

### 4.1 What counts as a win

- **With match data:** the player's side has result `win`. A draw isn't a win. A match saved when
  court time ran out (e.g. 38–30) is a win for the side ahead.
- **Without match data** (Poin tab or sheet import, RFC-001): there's no result, only points. In a
  race to a target (continuous format, e.g. 42), a finished game's winner ends with the full
  target plus the season's win bonus. So a points-only play counts as a win when its points are
  at least `target + win bonus`: 42 for the default badminton season.
- Other formats (games to 21, points by result) can't enter points-only plays, so their wins
  come from matches only.
- Extra points (*Poin tambahan*) are never a play or a win.

### 4.2 Ties and empty awards

- A tie on the count goes to the tie-breaks in the table, in order. Players still level after
  every tie-break share the award (joint winners side by side, as in a tied poll). That's rare.
- Each award shows the winner and the next two places with their numbers, so a close race is
  visible. When a tie-break decided a place, a small note says which one ("lebih sedikit main").
- An award with no one above zero isn't shown. For example, a counter leaderboard has no wins,
  so *Paling banyak menang* doesn't appear there.

## 5. How it works

### 5.1 Where it shows

- **Ringkasan**, for the season it shows: a **Penghargaan** card above the Voting card. Players
  see it there (the season page is for admins, RFC-010 §11).
- **Season page** (admins): the same card, with **Atur penghargaan** to turn awards on or off.
- **Player page:** each award a player won in a finished season shows as a badge next to their
  stats, e.g. "🏆 Paling banyak menang · Musim #1". Only fixed winners get badges, not the
  current leaders.

### 5.2 While the season runs, and fixing the winners

- While the season is running, the card is titled **Sementara** (*So far*): the current
  leaders, counted from the data on every load. They can change after every play day.
- **When the season ends** (the day after its end date, in WIB) or is archived, the winners are
  fixed: the first page load after that counts once more and stores the result (§6). Nothing
  has to run at midnight; it works like a poll's closing time in RFC-010.
- After that, the card shows the stored winners. A score corrected later doesn't change them.
- **Hitung ulang** (*Recount*): an admin can count a finished season again, for when a score
  was wrong. It replaces the stored winners, goes in the audit log, and asks first.
- Moving a season's end date later, before the winners are fixed, just moves the moment. If an
  admin moves it into the future after they're fixed, the season is running again: the stored
  winners are cleared and the card shows *Sementara* until the new end.

### 5.3 Turning awards on or off

- **Atur penghargaan** on the season page: a checkbox per award that fits the leaderboard type.
  **All off by default** (§2, decision 6), so nothing changes for a club until an admin picks
  awards.
- With no award on, players see no Penghargaan card. Admins see a short card on the season page
  and on Ringkasan: "Belum ada penghargaan. Atur penghargaan", so they can find it.
- Turning an award on shows it on the card, and on the posters and badges once the season has
  ended. That works after the end too: the winners of every award are stored when the season
  ends (§6), on or off. Turning it off hides it again.
- Changes go in the audit log.

### 5.4 Winner poster

The RFC-010 poster, with the award name instead of the poll title and the number instead of
votes ("18 menang", "12 hari"). Same branding, winner large (joint winners side by side), next
two places below.

- **Only for a finished season**, so a leader is never announced early.
- One poster per award. **Unduh poster** next to each award on the card.
- **File name:** `<tally>-<award>-<season>.png`, e.g.
  `badminton-sampai-pingsan-paling-banyak-menang-musim-1.png`.

## 6. Model

The counts come from what exists:

- `match_sides` (`result`, `points`) joined to the season's `matches`, and who played each side.
- `point_awards` with `kind = 'score'` for points-only plays, against the season's `scoring`
  (`target`, `win_bonus`).
- `round_attendance` for play days present.

One query per season while it runs. A season has at most a few hundred plays, so this is cheap.

```sql
-- Awards an admin turned on for a season. No row = off.
CREATE TABLE IF NOT EXISTS season_awards_on (
    period_id uuid NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    award     text NOT NULL,
    PRIMARY KEY (period_id, award)
);

-- The fixed top three of each award, stored when the season ends. Every award that fits the
-- type is stored, on or off, so turning one back on later still has its winners.
CREATE TABLE IF NOT EXISTS season_award_places (
    period_id      uuid    NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    award          text    NOT NULL,
    place          smallint NOT NULL CHECK (place BETWEEN 1 AND 3), -- joint places share a number
    participant_id uuid    NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    partner_id     uuid    REFERENCES participants(id) ON DELETE CASCADE, -- best pair only
    value          numeric NOT NULL,     -- wins, days, plays, rate or points
    tie_break      text    NOT NULL DEFAULT '', -- which tie-break decided the place, if any
    PRIMARY KEY (period_id, award, participant_id)
);

ALTER TABLE periods ADD COLUMN IF NOT EXISTS awards_fixed_at timestamptz; -- NULL = not fixed yet
```

- Award names are stable keys in code (`most_wins`, `most_present`, `most_played`,
  `best_win_rate`, `best_pair`, `best_day`). Labels come from the locales.
- Deleting a player removes their places, as with poll votes.

## 7. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}` (Ringkasan) | who can see the board | **Penghargaan** card for the shown season |
| `GET /t/{slug}/periods/{id}` | admins | The same card, with **Atur penghargaan** and **Hitung ulang** |
| `POST /t/{slug}/periods/{id}/awards` | admins | Save which awards are on |
| `POST /t/{slug}/periods/{id}/awards/recount` | admins | Count a finished season again |
| `GET /t/{slug}/periods/{id}/awards/{award}/poster` | who can see the season, once it's over | The poster (§5.4) |
| `GET /t/{slug}/players/{pid}` | as today | Badges for fixed awards |

- Forms use the existing `form_token` guard. Turning awards on or off, fixing and recounting
  go to the audit log.
- The guide (ID and EN) gets a **Penghargaan** section with fictional names: what each award
  counts, the tie-breaks, *Sementara* versus fixed, and how it differs from Voting.
- Metrics: `tally.season_awards{action=fixed|recounted|settings}` and
  `tally.award_posters{award}`.

## 8. Risks

- **A loser reaching 42 in a points-only play.** With deuce scores allowed and no win bonus, a
  loser could reach 42 (e.g. 44–42) and their points-only play would count as a win. Rare, and
  only for plays without match data. Setting a win bonus removes it.
- **A score fixed after the season ends.** The winners stay as they were (decision 4). The admin
  can recount.
- **Changing the season's scoring** after plays were entered changes which points-only plays
  count as wins, until the winners are fixed.
- **Admins not finding it.** With everything off by default, a club only gets awards if an admin
  turns them on. The admin-only "Belum ada penghargaan" card (§5.3) and the guide point there.
- **People reading *Sementara* as final.** The card says *Sementara*, and there's no poster or
  badge until the season ends.

## 9. Not in this RFC

- Awards that need data tally doesn't have (most smashes, longest rally).
- Custom awards an admin defines with their own rule.
- Awards across seasons or the whole club (all-time most wins). Possible later from the same
  counting.

## 10. Plan

- [x] This RFC, with opan's answers (§2).
- [ ] PR 1: counting with tie-breaks, the Penghargaan card on Ringkasan and the season page,
      turning awards on or off, fixing at the season's end, recount, guide, tests.
- [ ] PR 2: the poster and the player-page badges.
