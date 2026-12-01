# RFC-010: Voting per season

- **Status:** Draft, for review
- **Author:** opan
- **Created:** 2026-12-01
- **Scope:** every tally, both login modes
- **Related:** RFC-002 (player links: who can vote), RFC-003 (seasons belong to a leaderboard),
  RFC-005 (RFC-007 to RFC-009 are the tournament steps, so this is RFC-010). Deck card 368.

## Complexity score: **4 / 10**

Three small tables and two pages. A vote is one row per poll and player, so "one vote each" and
"voting again replaces it" come from a primary key. The work is in who may see what: the results
and the individual votes each have their own setting.

## 1. Problem

The club wants awards at the end of a season, such as "Pemain terbaik musim ini" or "Pemain
paling sportif". Today they vote in the WhatsApp group with a poll, where anyone can vote, a
vote can't be tied to a player, and the result is lost in the chat.

## 2. Goals and non-goals

**Goals**

- An admin creates one or more **polls on a season**, each with a title and a list of nominees.
- Each player votes **once per poll** and can change their vote while the poll is open.
- A vote is tied to the player, through their **linked account** (RFC-002).
- The admin decides whether **results** show while voting is open, and whether **who voted for
  whom** is shown to everyone.
- After a poll closes, the winner shows on the season page.

**Non-goals**

- Voting without an account: no group link and no personal links (§3.1).
- Ranked or multiple-choice voting. One poll is one pick.
- Polls outside a season (club-wide questions, picking a play day). Possible later on the same
  tables.
- Putting the winner on the poster. Later, if the club asks (§9).

## 3. Decided (opan, 2026-12-01)

1. **Who can vote:** players with a **linked account** (option B on the Deck card). Logging in
   is easier now that aio has Google login. No group link, no personal links.
2. **Voting for yourself** is allowed.
3. **Who sees each vote:** the tally's admins. A poll can also be made **public**, so everyone
   who can see the season also sees who voted for whom.
4. **Results:** hidden until the poll closes, by default. An admin can choose to show them from
   the start, so everyone watches the count as votes come in.

### 3.1 What "linked account only" means

- A player can vote only after an admin has linked their name to their account (Pemain →
  *Hubungkan ke akun*, RFC-002). Most players aren't linked yet, so the poll page shows the
  admins which nominees can't vote yet, with a link to Pemain to invite them.
- A tally in local login mode (no aio) has accounts too, so this works there as well.
- Admins who aren't linked to a player can't vote. An admin who also plays links their own
  account to their player like everyone else.

## 4. How it works

### 4.1 Admin creates a poll

1. Open the season (**Musim** → a season) and tap **Buat voting**.
2. Fill in:
   - **Judul**, e.g. "Pemain terbaik musim ini". Required, up to 80 characters.
   - **Keterangan**, optional, e.g. "Pilih yang paling rajin datang dan main bagus".
   - **Nominasi:** ticked by default for every player who played in the season (§4.4). The
     admin can untick some or tick other active players.
   - **Hasil:** *Disembunyikan sampai voting ditutup* (default) or *Terlihat sejak awal*.
   - **Pilihan tiap orang:** *Hanya admin* (default) or *Semua yang bisa melihat musim ini*.
3. Save. The poll is a **draft**: only admins see it, and everything can still be changed.
4. Tap **Buka voting**. The poll is now open to voters, and the admin shares its link in the
   WhatsApp group.

A season can have several polls. Each one is opened and closed on its own.

### 4.2 A player votes

1. The player opens the link (or finds the poll on the season page, or on the home page under
   **Mabar saya**, which shows "Ada voting yang belum kamu isi").
2. If they aren't logged in, they log in through aio (Google or password) and come back to the
   poll.
3. They see the title, the description and the nominees, and pick one. Their own name is on
   the list too.
4. They tap **Kirim pilihan**. The page says "Pilihanmu: Prabski", with **Ganti pilihan** while
   the poll is open.

What a player sees instead of the buttons:

| Situation | The poll page says |
|---|---|
| Not logged in | Log in to vote |
| Logged in, not linked to a player in this tally | Ask an admin to link your account (RFC-002) |
| Linked, but not on the voter list (§4.4) | You aren't on this poll's voter list |
| Poll closed | Voting is closed, with the result |

### 4.3 Admin closes the poll

- **Tutup voting** ends it. Nobody can vote or change a vote after that.
- **Buka lagi** reopens a closed poll, for a mistake or a late voter. Votes are kept.
- The poll page shows the admins who has voted, how many haven't, and the nominees without a
  linked account.
- A closed poll shows the result to everyone who can see the season: each nominee with their
  votes, highest first, and the winner on top. A tie gives joint winners.
- **Hapus** removes a poll and its votes. It asks first, because it can't be undone.

### 4.4 Nominees and voters

- **Played in the season** means the player was at a play day of the season or in one of its
  matches.
- **Nominees:** the admin's list from §4.1. Changing it after the poll opens is allowed only for
  nominees with no votes, so no vote ever points at someone removed.
- **Voters:** every **active player** of the tally with a linked account, not only the season's
  players. A player who was injured all season can still vote for the best player. (§9 asks
  whether to limit it to the season's players instead.)

### 4.5 Who sees what

| | Admins | Players and visitors who can see the season |
|---|---|---|
| Draft poll | Yes | No |
| Open poll: title, nominees, own vote | Yes | Yes (voting needs §3.1) |
| Count while open | Yes | Only if *Terlihat sejak awal* |
| Who has voted | Yes | No |
| Who voted for whom | Yes | Only if *Semua yang bisa melihat musim ini* |
| Result after closing | Yes | Yes |

"Can see the season" follows the tally's visibility as today: a public or link-only tally shows
its seasons to anyone with the link; a private one only to its admins and linked players. So a
public poll on a public tally shows who voted for whom to anyone with the link. The form says
that next to the option.

## 5. Model

```sql
-- A poll on one season. status: draft (admins only), open, closed.
CREATE TABLE IF NOT EXISTS polls (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tally_id     uuid        NOT NULL REFERENCES tallies(id) ON DELETE CASCADE,
    period_id    uuid        NOT NULL REFERENCES periods(id) ON DELETE CASCADE,
    title        text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
    description  text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'open', 'closed')),
    live_results boolean     NOT NULL DEFAULT false, -- count visible while open
    public_votes boolean     NOT NULL DEFAULT false, -- who voted for whom visible to viewers
    created_by   uuid        REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    opened_at    timestamptz,
    closed_at    timestamptz
);
CREATE INDEX IF NOT EXISTS polls_period_idx ON polls (period_id, created_at);

CREATE TABLE IF NOT EXISTS poll_nominees (
    poll_id        uuid NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    participant_id uuid NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    PRIMARY KEY (poll_id, participant_id)
);

-- One vote per poll and player; voting again updates the row.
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
```

- **The vote belongs to the player, not the account.** If a player is unlinked and linked to
  another account, their vote stays; `cast_by` records which account sent it.
- A vote always points at a nominee of the same poll (the composite foreign key). Taking a
  nominee with votes off the list is refused in the edit handler (§4.4).
- Deleting a player deletes their votes and nominations, and the votes cast for them, as
  deleting a player does today for attendance. Archiving a season closes its open polls.
- No change to existing tables.

## 6. Pages and routes

| Route | Who | What |
|---|---|---|
| `GET /t/{slug}/periods/{id}` | as today | New **Voting** card: the season's polls with their status, and the winner of closed ones. Admins get **Buat voting** |
| `GET, POST /t/{slug}/periods/{id}/polls/new` | admins | The form in §4.1 |
| `GET /t/{slug}/polls/{pid}` | who can see the season | The poll: vote, own vote, count or result as §4.5 allows |
| `POST /t/{slug}/polls/{pid}/vote` | linked voters | Cast or change a vote |
| `GET, POST /t/{slug}/polls/{pid}/edit` | admins | Edit, open, close, reopen, delete |
| `GET /` (home) | logged in | **Mabar saya** shows open polls the player hasn't voted in yet |

- Every form uses the existing `form_token` double-submit guard.
- Admin actions go to the audit log (create, edit, open, close, reopen, delete). Votes don't:
  the vote table already says who voted, and the admins can see it.
- The guide (ID and EN) gets a **Voting** section with screenshots, using fictional names.

## 7. Metrics

- `tally.polls{action=created|opened|closed|deleted}` and `tally.poll_votes{action=cast|changed}`.
  Counts only, never who voted for whom.

## 8. Risks

- **Few linked players.** Option B only works if players have accounts. Google login helps, but
  each link still needs an admin to send an invite and the player to accept it. The poll page
  lists the nominees who can't vote yet, so the admins know whom to chase. If that's too slow,
  a later RFC can add a link a player opens to claim their own name.
- **Public votes on a public tally.** Who voted for whom is then visible to anyone with the
  link. It's off by default and the form warns about it.
- **Live results nudge votes.** Seeing the count can make people pile on the leader. That's why
  it's off by default.
- **Changing the nominee list after votes.** Refused for nominees with votes (§5).

## 9. Questions for opan

1. **Voters:** every active linked player of the tally (as in §4.4), or only those who played in
   the season?
2. **Nominees:** is "played in the season" the right default, with the admin free to change the
   list?
3. **Poster:** should a closed poll's winner go on the season poster, or is the season page
   enough for now?
4. **Closing:** does an admin always close a poll by hand, or should a poll also have an
   optional closing date and time?

## 10. Plan

- [ ] This RFC, with the answers to §9.
- [ ] PR 1: the tables, creating and editing polls, voting, closing, results, the season card,
      Mabar saya, metrics, guide, tests.
- [ ] Later, if asked: winner on the poster, a closing time, polls outside a season.
