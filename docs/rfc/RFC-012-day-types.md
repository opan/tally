# RFC-012: Day types (Mabar, Sparing)

- **Status:** Accepted (opan, 2026-12-13, PR #55)
- **Author:** opan
- **Created:** 2026-12-13
- **Scope:** every tally, both login modes
- **Related:** RFC-011 (Penghargaan: what this filters), RFC-005 step 5 / RFC-008 (the club-vs-club
  Sparing menu, not built yet).

## Complexity score: **3 / 10**

One column on play days, one on awards, a select on two forms, a badge in the day lists, and a
filter in the award counting that already loads every play day.

## 1. Problem

Some play days are a sparing, not a regular mabar. Their games still count for the leaderboard,
but they shouldn't decide awards like *Paling banyak menang*: on a sparing day the line-ups and
opponents are different, and not everyone plays.

Today an admin can't tell tally which days are which, so every award counts every play day.

## 2. Decided (opan, 2026-12-13)

1. **A type on each play day.** For now *Mabar* (the default) and *Sparing*. More types may come,
   so it's a list, not a yes/no flag.
2. **Points still count.** A sparing day's points go on the leaderboard like any other day. The
   type only matters for awards (and the badge).
3. **Per award.** Each award chooses which day types it counts. Default: Mabar only.

## 3. How it works

### 3.1 The play day

- **Mulai hari main** gets a *Jenis* choice: Mabar or Sparing. Default Mabar.
- The day's **Pengaturan** card (courts, who's here) gets the same choice, so it can be changed
  later. The change goes in the audit log.
- Days that aren't Mabar show a small badge (*Sparing*) wherever play days are listed: the board's
  day picker, the season page, the Main page, the player page's day table, and the day's own page.
  Mabar days have no badge, so nothing changes for clubs that never use this.

### 3.2 Awards

- The award form gets **Hari yang dihitung**: a checkbox per day type, Mabar ticked by default. At
  least one has to be ticked.
- Counting skips play days of the other types completely: their wins, plays, points, attendance and
  streaks. Extra points on those days are skipped too.
- A **mabar award** (one winner per play day) only has days of the chosen types. With Mabar only,
  a sparing day gets no *Raja mabar*.
- An award for **one chosen play day** counts that day whatever its type: the admin picked it.
- The rule on the award's page says it when it isn't the default: "… · Mabar dan Sparing".
- *Pratinjau* uses the same filter.
- Existing awards get Mabar only. Since no day is a Sparing yet, nothing changes when this ships.
- A new day type added later isn't counted by existing awards until an admin ticks it.

### 3.3 Changing a day's type after the winners are fixed

The same rule as a corrected score (RFC-011 §5.3):

- **Season awards** that are fixed don't change. *Hitung ulang* counts again with the new types.
- **Mabar awards:** a day that no longer counts loses its stored winner on the next load; a day
  that now counts and is over gets fixed on the next load.
- **Editing an award's day types** clears its stored winners, like any other edit.

## 4. Model

```sql
ALTER TABLE rounds ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'mabar'
    CHECK (kind IN ('mabar', 'sparing'));
ALTER TABLE awards ADD COLUMN IF NOT EXISTS day_kinds text[] NOT NULL DEFAULT '{mabar}';
```

- The types are a list in Go (`dayKinds`), with an i18n label each (`day.kind.mabar`,
  `day.kind.sparing`). A new type is a code change: the list, the CHECK, two labels.
- `Round.Kind`; `SeasonAward.DayKinds`. The award loader reads `rounds.kind` with the play data and
  drops days whose kind isn't in `DayKinds` (unless the award is for one chosen day).
- Award targets for mabar awards only include rounds of the chosen kinds; stored results for rounds
  that are no longer targets are deleted with the existing stale-result clean-up.

## 5. Pages and routes

No new routes.

| Form | Change |
|---|---|
| `POST /t/{slug}/rounds` (Mulai hari main) | new field `kind` |
| `POST /t/{slug}/rounds/{rid}/setup` | new field `kind` |
| `POST /t/{slug}/penghargaan`, `…/{id}/edit` | new field `day_kinds` (repeated) |

The guide (ID and EN) gets a short paragraph under *Main* and one line under *Penghargaan*.

## 6. Risks

- **Forgetting to set the type.** A sparing entered as Mabar counts for awards. The badge makes it
  visible, and the type can be changed afterwards; a fixed season award then needs *Hitung ulang*.
- **Overlap with the Sparing menu (RFC-008).** That menu will record club-vs-club results
  (opponent, partai, scores) and doesn't touch points. This RFC is only a label on a points play
  day. If RFC-008 is built, a sparing there could link to its play day; the two don't conflict.

## 7. Not in this RFC

- Club-defined day types (each tally naming its own). Possible later with a table instead of the
  fixed list.
- Leaving a day type out of the leaderboard's points (decided: points always count).
- Filtering the board or the player page by day type.

## 8. Plan

- [x] This RFC (#55).
- [ ] One PR: the columns, the forms, the badge, the award filter, guide, tests.
