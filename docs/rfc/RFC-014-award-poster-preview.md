# RFC-014: Award poster preview

- **Status:** Draft
- **Author:** opan
- **Created:** 2026-12-29
- **Scope:** every tally, both login modes
- **Related:** RFC-011 (Penghargaan; §5.4 winner poster, §8 "People reading *Sementara* as final"),
  RFC-010 (the poster layout), RFC-013 (short links, the award share card).

## Complexity score: **2 / 10**

One flag on the existing poster page, a stamp on the image, and a button on the award page. No new
table, no new route.

## 1. Problem

The winner poster only exists once an award's winners are fixed (RFC-011 §5.4): after the season
ends, or the day after a play day. Until then admins can't see what the poster will look like, so
they can't check the branding, the award name or long player names in advance. They also can't post
a "who's leading" teaser in the group mid-season.

RFC-011 left the poster out of *Sementara* on purpose, so a provisional result isn't shared as the
final one. A preview has to keep that promise: it must not pass for the real poster.

## 2. Proposal

Admins get a **preview poster** while an award is still *Sementara*. It's the same poster with the
current standings, stamped so nobody can mistake it for the final one.

- **Who:** admins of the tally only. Viewers and players see what they see now: no poster until the
  winners are fixed (the poster URL stays a 404 for them).
- **Where:** on the award page, a *Pratinjau poster* button next to the live ranking, for the season
  and for each play day that isn't fixed yet. Once the winners are fixed the button is replaced by
  the normal poster link, as now.
- **What's on it:** the same layout, winners and runners-up as the final poster, with the counts as
  they stand when the page opens. Three things differ:
  1. A **SEMENTARA** ribbon across the top corner (EN: PROVISIONAL), in a colour that stands out
     from the branding.
  2. Under the winners' numbers: *Hasil sementara per {date}* (EN: *Standings as of {date}*), with
     the date of the latest play day counted.
  3. The label above the names reads *Memimpin sementara* (EN: *Leading so far*) instead of
     *Pemenang* / *Winner*.
- **Download and share:** they work, so admins can post a teaser. The stamp is part of the image,
  and the file name ends in `-sementara.png`.
- **Nothing gets fixed or stored.** Opening a preview doesn't fix the winners early and doesn't write
  anything; the counts are read like the live ranking on the award page.

## 3. Pages and routes

| Route / page | Change |
|---|---|
| `GET /t/{slug}/penghargaan/{id}/poster` (`?season=` or `?day=`) | for admins, a result that isn't fixed draws the stamped preview instead of a 404; viewers unchanged |
| Award page (`/t/{slug}/penghargaan/{id}`) | admins: *Pratinjau poster* button for the live season result and each live play day |
| Guide (ID and EN) | a line under *Penghargaan* about the preview and its stamp |

The metric `tally.season_awards` gets the action `poster_preview`.

## 4. Decisions for opan

1. **Download allowed on the preview?** Proposed: yes, stamped. The alternative is view-only (no
   download or share buttons), which keeps the preview inside tally but rules out a teaser post.
2. **The stamp:** a corner ribbon plus the "as of" line, as above. The alternative is a large
   diagonal watermark across the whole poster, which can't be cropped out but hides more of it.
3. **Players' pages:** no badge for a provisional leader (unchanged). Proposed to keep it that way.

## 5. Risks

- **A cropped screenshot.** Someone could crop the ribbon off. The "as of" line and *Memimpin
  sementara* label stay in the middle of the poster, so a cropped image still reads as provisional.
- **An empty result.** A season or play day with nothing counted yet has no leader; the button
  doesn't show, and the URL stays a 404, as for the final poster.

## 6. Not in this RFC

- A preview for viewers.
- Choosing the stamp text or colour in the settings.
- A preview for polls (an open poll's poster); polls keep RFC-010's rule.

## 7. Plan

- [ ] This RFC.
- [ ] One PR: the preview flag and stamp, the award page button, guide, tests.
