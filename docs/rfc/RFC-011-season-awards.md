# RFC-011: Automatic season awards

- **Status:** Draft, questions for opan in §9
- **Author:** opan
- **Created:** 2026-12-10
- **Scope:** every tally, both login modes
- **Related:** RFC-010 (voting: the voted awards this sits next to), RFC-003 (seasons belong to
  a leaderboard), RFC-001 (points-only plays). RFC-007 to RFC-009 are reserved for the
  tournament steps (RFC-005). Deck card 376.

## Complexity score: **3 / 10**

Most of it is counting what tally already stores: match results, points-only plays and
attendance. With no settings (§9, question 6), it needs no new table. The winner poster can
reuse RFC-010's.

## 1. Problem

Some awards don't need a vote, because the data already decides them. The club wants to know who
**won the most** in a season. In a race to 42 that's the player who reached the full 42 points
most often. Today someone would have to count that by hand from the sheet or the play days.

Voting (RFC-010) can't do it: a poll is people's opinion, and here the answer is a number.

## 2. What to call it

People don't vote, so it isn't a poll. Proposal:

- **Penghargaan** (ID) / **Awards** (EN) for this feature. Each one is an award with a winner,
  e.g. *Paling banyak menang*.
- **Voting** stays the name for awards people vote on.

So the season gets two cards: **Penghargaan** (counted by tally) and **Voting** (voted by
players). Other names that would work: *Rekor musim* / *Season records*, *Gelar* / *Titles*.
See §9, question 1.

## 3. The awards

Each award is worked out from the season's data, for every player who played in it. Proposed
list, from which opan picks (§9, question 2):

| Award (ID / EN) | Counts | Works for |
|---|---|---|
| **Paling banyak menang** / Most wins | Matches won, plus points-only plays at the full score (§3.1) | every type except counter |
| **Paling rajin** / Most present | Play days attended | every type |
| **Paling banyak main** / Most played | Matches plus points-only plays | every type except counter |
| **Rasio menang terbaik** / Best win rate | Wins ÷ plays, for players with at least half the plays of the busiest player | every type except counter |
| **Pasangan terbaik** / Best pair | Doubles matches won together, per pair | doubles, matches only |
| **Hari terbaik** / Best day | Most points on one play day | every type |

Top points in the season isn't in the list: that's the leaderboard's #1, already on the
leaderboard and its poster.

### 3.1 What counts as a win

- **Match:** the player's side has result `win`. A draw isn't a win.
- **Points-only play** (Poin tab or sheet import, RFC-001): there's no result, only points. In a
  race to a target (continuous format, e.g. 42), a finished game's winner ends with the full
  target plus the season's win bonus. So a points-only play counts as a win when its points are
  at least `target + win bonus`: 42 for the default badminton season. That's the "most 42s" the
  club counts today.
- **Court time ran out.** A match can be saved unfinished (e.g. 38–30), and the side ahead gets
  the win. As a match that counts as a win. As a points-only play, 38 can't be told apart from a
  loss, so it doesn't. If the club means literally "reached 42" rather than "won", the award can
  count that instead, for matches too (§9, question 2).
- Other formats (games to 21, points by result) only have points-only plays through *Tambah
  poin* extras, which aren't plays. Their wins come from matches only.
- Extra points (*Poin tambahan*) are never a play or a win.

### 3.2 Ties and empty awards

- A tie gives **joint winners**, shown side by side like a tied poll (RFC-010). No tie-break,
  unless opan prefers one (§9, question 3).
- An award with no one above zero isn't shown. For example, a counter leaderboard has no wins,
  so *Paling banyak menang* doesn't appear there.
- Each award shows the winner and the next two places with their numbers, so a close race is
  visible.

## 4. How it works

### 4.1 Where it shows

- **Ringkasan**, for the season it shows: a **Penghargaan** card above the Voting card. Players
  see it there (the season page is for admins, RFC-010 §11).
- **Season page** (admins): the same card.
- **Player page:** an award the player holds shows as a badge next to their stats, e.g. "🏆
  Paling banyak menang". Optional, §9, question 5.

### 4.2 While the season runs and after

- While the season is running, the card is titled **Sementara** (*So far*): the current
  leaders, which can change after every play day.
- After the season's end date, or once it's archived, the card shows the winners as final.
- Nothing is stored at the end. The numbers are always counted from the data, so a corrected
  score after the season also corrects the award. If opan wants winners to stay fixed once the
  season ends, that needs a table (§9, question 4).

### 4.3 Winner poster

Reuse the RFC-010 poster (branding, winner large, next two places), with the award name instead
of the poll title, and the number instead of votes ("18 menang"). Only for a finished season.
Either one poster per award, or one poster with all of the season's awards (§9, question 5).

## 5. Model

No new table if every award always shows (§9, question 6). The counts come from what exists:

- `match_sides` (`result`, `points`) joined to the season's `matches`, and who played each side.
- `point_awards` with `kind = 'score'` for points-only plays, against the season's `scoring`
  (`target`, `win_bonus`).
- `round_attendance` for play days present.

One query per season, done when Ringkasan or the season page loads. A season has at most a few
hundred plays, so this is cheap. It can be cached per season later if it isn't.

If admins can switch awards off (§9, question 6), one small table:

```sql
-- Awards an admin turned off for a season. No row = shown.
CREATE TABLE IF NOT EXISTS season_awards_off (
    period_id uuid NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    award     text NOT NULL,
    PRIMARY KEY (period_id, award)
);
```

## 6. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}` (Ringkasan) | who can see the board | **Penghargaan** card for the shown season |
| `GET /t/{slug}/periods/{id}` | admins | The same card |
| `GET /t/{slug}/periods/{id}/awards/poster` | who can see the season, once it's over | The poster (§4.3) |

- The guide (ID and EN) gets a short **Penghargaan** section, with fictional names, explaining
  what each award counts and how it differs from Voting.
- Metrics: `tally.award_posters{award}` when a poster is downloaded. The card itself only reads.

## 7. Risks

- **Points-only plays at the target by a loser.** With deuce scores allowed and no win bonus, a
  loser could reach 42 (e.g. 44–42). Their points-only play would then count as a win. Rare, and
  only for plays without match details. Setting a win bonus removes it.
- **Mixed seasons.** A season with both matches and points-only plays counts both the same way,
  which is what the club expects ("menang" either way).
- **Changing the season's scoring** after plays were entered changes which points-only plays
  count as wins. That's already true for the play limit on the Poin tab.
- **People reading "Sementara" as final.** The card says *Sementara* and has no poster until the
  season ends.

## 8. Not in this RFC

- Awards that need data tally doesn't have (most smashes, longest rally).
- Custom awards an admin defines with their own rule.
- Awards across seasons or the whole club (all-time most wins). Possible later from the same
  counting.

## 9. Questions for opan

1. **Name:** *Penghargaan* / *Awards* (proposed), *Rekor musim* / *Season records*, or another?
2. **Which awards** from §3? Proposal: *Paling banyak menang* and *Paling rajin* first, the
   others if wanted. And does *Paling banyak menang* count wins (a match won 38–30 when time ran
   out counts), or literally plays that reached 42 (§3.1)?
3. **Ties:** joint winners (proposed), or a tie-break (e.g. fewer plays wins, so a better win
   rate)?
4. **Final winners:** always counted from the data (proposed, a corrected score corrects the
   award), or frozen when the season ends?
5. **Poster and badge:** one poster per award, one for all of the season's awards, or none
   for now? A badge on the player page?
6. **Settings:** every award always shows when it has a winner (proposed), or admins can turn
   awards off per season?

## 10. Plan

- [ ] This RFC, with the answers to §9.
- [ ] PR 1: counting, the Penghargaan card on Ringkasan and the season page, guide, tests.
- [ ] PR 2: the poster (and the player-page badge, if wanted).
