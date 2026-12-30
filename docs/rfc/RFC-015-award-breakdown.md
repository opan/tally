# RFC-015: Award breakdown (top 10)

- **Status:** Accepted (opan, 2026-12-30, PR #65)
- **Author:** opan
- **Created:** 2026-12-30
- **Scope:** every tally, both login modes
- **Related:** RFC-011 (Penghargaan; §4.3 ranking, §5.3 fixing, §6 model), RFC-012 (day types),
  RFC-014 (poster preview).

## Complexity score: **3 / 10**

The counting already ranks everyone; it just stops at place 3. This keeps ten places, stores them
when the winners are fixed, and shows them as a table on the award page, including one page per play
day. One small schema change (the place limit), no new table.

## 1. Problem

An award shows its winner and places 2 and 3 (RFC-011 §4.3). Players want to see more: who came
4th, how close they were, and why one player is above another when the numbers look equal. The
tie-break notes explain at most two places, and only at the top.

## 2. Proposal

The award page gets a **breakdown**: the ranking from place 1 to 10, as a table.

- **Who:** everyone who can see the board, as the award page now. Nothing changes for who can
  reach the page.
- **How deep:** places 1 to 10. Rows level on every key share a place, so joint places can go past
  ten rows (still at most 50 rows, as now). For **most**, a count of zero still never places; for
  **least**, the minimum plays rule still applies (RFC-011 §4.3).
- **Columns:** place, name (or the pair), the award's number, then one column per tie-break the
  award uses, with its value ("8 main", "64 poin"). An award with no tie-breaks has only the
  number. The column headings are the tie-break labels ("Lebih sedikit main", "Poin terbanyak").
  For *Hari terbaik* the number keeps its date, as now.
- **The podium stays:** the winner box and the tie-break notes stay at the top as they are. The
  table comes under them and repeats places 1 to 3, so the whole ranking reads in one place.
- **Play days:** on a mabar award, each play day in the list links to that day's page
  (`?day=`), with the same table for that day, its *Sementara* or *Final* badge, and the poster
  links (the final poster, or the admin preview from RFC-014). The days list stays as it is.
- **Sementara and Final:** the live ranking is counted on every load, as now. When the winners are
  fixed, the top ten places are stored instead of the top three, so the breakdown stays as it was on
  the day it was fixed, like the winners (a corrected score doesn't change it; *Hitung ulang* does).

### 2.1 What stays at three

Only the award page and the play-day page show the breakdown. These keep places 1 to 3 (or 1):

- The Penghargaan menu (one card per award, the podium only).
- The Ringkasan card (the winner per award).
- The winner poster and its preview (winners plus places 2 and 3, at most six runners).
- Player badges (first places only).

### 2.2 Results already fixed

Results fixed before this change have only places 1 to 3 stored. Their table shows those three rows
and, for admins, one line under it: *Hasil ini ditetapkan sebelum rincian 10 besar. Hitung ulang
untuk melihat semuanya.* (EN: *Fixed before the top 10 breakdown. Recount to see it all.*) Nothing
is recounted on its own, because a recount uses today's data, which may have changed since (for
example a day marked Sparing).

## 3. Pages and routes

| Route / page | Change |
|---|---|
| `GET /t/{slug}/penghargaan/{id}` | the season card gets the top 10 table under the podium |
| `GET /t/{slug}/penghargaan/{id}?day={round}` | new view for a mabar award: one play day's top 10, badge, poster links; 404 if the round isn't a day of this award |
| Award page, days list (`awarddays`) | each play day links to its `?day=` page |
| Guide (ID and EN) | a line under *Penghargaan* about the breakdown |

The metric `tally.season_awards` gets the action `breakdown_day` (a play-day page view).

## 4. Model

```sql
-- award_places: keep places 1 to 10 (was 1 to 3).
ALTER TABLE award_places DROP CONSTRAINT IF EXISTS award_places_place_check;
ALTER TABLE award_places ADD CONSTRAINT award_places_place_check CHECK (place BETWEEN 1 AND 10);
-- award_results: how many places were kept when it was fixed, so §2.2 can tell old results apart.
ALTER TABLE award_results ADD COLUMN IF NOT EXISTS top smallint NOT NULL DEFAULT 3; -- new fixes store 10
```

- `rankAward` keeps places up to 10 (a constant `maxAwardPlace = 10`), still capped at
  `maxAwardRows = 50`.
- Readers that show three places (menu, Ringkasan, poster, badges) filter `place <= 3` (or `= 1`)
  themselves, instead of relying on what's stored.
- An award with ten places stores up to about ten rows per season or play day: a club with 10
  awards and 40 play days stays well under ten thousand rows.

## 5. Decided (opan, 2026-12-30)

1. **Top 10**, with joint places allowed past ten rows.
2. **Columns:** the award's number and its tie-break values.
3. **Who:** everyone who can see the board.
4. **Play days:** each play day of a mabar award gets its own breakdown.

## 6. Risks

- **Long tables on a phone.** Two tie-break columns plus a name and a number fit at 390px if the
  names wrap and the numbers stay short; tested at 390px before merging.
- **The poster picking up places 4+.** The poster takes every stored place above 1 today; it gets
  an explicit `place <= 3` filter and a test.
- **Old fixed results look short.** Covered by the admin line in §2.2.

## 7. Not in this RFC

- The full ranking past place 10, or a "show all" link.
- Extra stats per row that the award doesn't count (plays, wins, days present for every award).
- Sorting the table by another column.
- A breakdown on the poster.

## 8. Plan

- [x] This RFC (#65).
- [x] One PR (#66, merged 2026-12-30): ten places kept and stored, the schema change, the table on the award page, the
  play-day page, the admin line for old results, poster and menu limits, guide, tests.
