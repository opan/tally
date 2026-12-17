# RFC-013: Short links

- **Status:** Accepted (opan, 2026-12-15, PR #57)
- **Author:** opan
- **Created:** 2026-12-15
- **Scope:** every tally, both login modes
- **Related:** RFC-010 (poll share box and reminder), RFC-011 (Penghargaan pages, which get a share
  box here).

## Complexity score: **2 / 10**

One small table, one redirect route, a helper the share boxes call, and a share card on the award
page. No change to who can see what.

## 1. Problem

The links admins paste in the club's WhatsApp group are long. An award link carries two ids, like
`/t/club/penghargaan/6f1c…-…?season=8a2d…-…`, and wraps over several lines in a chat. The award page
also has no share box at all, so admins copy the address bar.

all-in-one has a generic shortener, but tally can't use it without changes to aio: its API needs an
aio login token, which tally doesn't keep. Tally only ever needs to shorten its own pages, which is
simpler, so it gets its own.

## 2. Decided (opan, 2026-12-15)

1. **Built in tally**, not through aio's shortener.
2. **Every share box uses it:** the board, polls (link and reminder text) and the new one on the award
   page.

## 3. How it works

- A short link looks like `https://<tally host>/s/Ab3xK9q`: `/s/` and a 7-character code (base62,
  from `crypto/rand`).
- A link points to a **tally page path**, never a full URL, so it can only send people to pages inside
  tally. There's no way to make one point to another site.
- **One code per page.** The first time an admin opens a page with a share box, tally makes the code
  and stores it; everyone after that gets the same one. Pages with a different `?season=` are
  different pages, so they get their own code.
- **Opening it** (`GET /s/{code}`) redirects (302) to the page. That page checks access as usual: a
  short link to a private tally still needs a login with access. An unknown code is a 404.
- **Old links keep working.** The long address still opens the page; the short one is just another
  way in.
- **If making a code fails** (database error), the share box shows the long link, and the error is
  logged. Sharing never breaks because of this feature.

## 4. Model

```sql
CREATE TABLE IF NOT EXISTS short_links (
    code       text PRIMARY KEY,
    tally_id   uuid NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    path       text NOT NULL,           -- e.g. /t/club/penghargaan/<id>?season=<id>
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tally_id, path)
);
```

- `Store.ShortLink(ctx, tallyID, userID, path)` returns the existing code for that path or makes one
  (`INSERT … ON CONFLICT (tally_id, path) DO NOTHING`, then read; a new random code on the rare
  primary-key clash, a few tries).
- `path` must start with `/t/<that tally's slug>`; anything else is refused in code.
- A tally's slug never changes, so stored paths stay valid. Deleting a tally deletes its links. A
  deleted poll or award leaves a link that redirects to a 404, which is fine.
- Metric `tally.short_links` `{action: created|opened|unknown}` next to the existing counters.

## 5. Pages and routes

| Route / page | Change |
|---|---|
| `GET /s/{code}` | new: 302 to the stored path, 404 if unknown |
| Board (*Ringkasan*), "Bagikan" card (admins) | shows the short link |
| Poll page, share box and reminder text (admins, open polls) | short link |
| Award page (`/t/{slug}/penghargaan/{id}`, with `?season=`) | new "Bagikan" card for admins with the short link to this award and season |

The short link is made with the host the page was opened on (`baseURL`), as the long links are now.
The guide (ID and EN) gets a line under *Penghargaan* about the share card and a note that share links
are short.

## 6. Risks

- **Guessing codes.** 62⁷ ≈ 3.5 trillion codes, and a guessed code only leads to a page that checks
  access anyway. No rate limit needed beyond what the server already has.
- **A GET that writes.** The first admin visit to a page with a share box inserts a row. It's
  idempotent and admin-only, so crawlers and viewers never create links.

## 7. Not in this RFC

- Links to other sites, or choosing your own code (`/s/finalmusim1`). Possible later.
- Click counts per link shown to admins (the metric only counts totals).
- A list of a tally's short links, or turning one off.
- Short links on the posters (they're images; a QR code could come later).

## 8. Plan

- [x] This RFC (#57).
- [ ] One PR: the table, `/s/{code}`, the helper, the three share boxes, the award share card, guide,
  tests.
