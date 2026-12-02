# RFC-010: Voting per season

- **Status:** Accepted (opan, 2026-12-01, PR #41). PR 1 in review.
- **Author:** opan
- **Created:** 2026-12-01
- **Scope:** every tally, both login modes
- **Related:** RFC-002 (player links: who can vote), RFC-003 (seasons belong to a leaderboard),
  RFC-005 (RFC-007 to RFC-009 are the tournament steps, so this is RFC-010). Deck card 368.

## Complexity score: **5 / 10**

Four small tables, two pages and a winner poster. A vote is one row per poll and player, so "one vote each" and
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
- A poll can close **by itself at a set time**, or the admin closes it by hand.
- After a poll closes, the winner shows on the season page and on a **winner poster** the
  admin can download and share.

**Non-goals**

- Voting without an account: no group link and no personal links (§3.1).
- Ranked or multiple-choice voting. One poll is one pick.
- Polls outside a season (club-wide questions, picking a play day). Possible later on the same
  tables.
- Nominating players who didn't play in the season (§3, decision 6).
- Putting the winner on the leaderboard poster. The winner gets its own poster (§4.6).

## 3. Decided (opan, 2026-12-01)

1. **Who can vote:** players with a **linked account** (option B on the Deck card). Logging in
   is easier now that aio has Google login. No group link, no personal links.
2. **Voting for yourself** is allowed.
3. **Who sees each vote:** the tally's admins. A poll can also be made **public**, so everyone
   who can see the season also sees who voted for whom.
4. **Results:** hidden until the poll closes, by default. An admin can choose to show them from
   the start, so everyone watches the count as votes come in.

Answers to §9, also 2026-12-01:

5. **Voters:** every active player with a linked account, not only the season's players. An
   admin can block particular players from voting in a poll when there's a reason to.
6. **Nominees:** only players who played in the season. Nominating someone who didn't play
   makes no sense, so the admin can untick nominees but not add others.
7. **Poster:** the winner of a poll gets its own poster, separate from the leaderboard poster.
8. **Closing:** the admin can set a closing time. Without one, the admin closes the poll by
   hand.

### 3.1 What "linked account only" means

- A player can vote only after an admin has linked their name to their account (Pemain →
  *Hubungkan ke akun*, RFC-002). Most players aren't linked yet, so the poll page shows the
  admins which active players can't vote yet, with a link to Pemain to invite them.
- A tally in local login mode (no aio) has accounts too, so this works there as well.
- Admins who aren't linked to a player can't vote. An admin who also plays links their own
  account to their player like everyone else.

## 4. How it works

### 4.1 Admin creates a poll

1. Open the season (**Musim** → a season) and tap **Buat voting**.
2. Fill in:
   - **Judul**, e.g. "Pemain terbaik musim ini". Required, up to 80 characters.
   - **Keterangan**, optional, e.g. "Pilih yang paling rajin datang dan main bagus".
   - **Nominasi:** every player who played in the season (§4.4), all ticked. The admin can
     untick some. Players who didn't play aren't on the list.
   - **Ditutup otomatis:** an optional date and time (WIB). Empty means the admin closes it by
     hand.
   - **Tidak boleh memilih** (collapsed, rarely used): players blocked from voting in this
     poll, picked from the tally's active players.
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
| Linked, but inactive or blocked for this poll (§4.4) | You can't vote in this poll |
| Poll closed | Voting is closed, with the result |

An open poll with a closing time shows it: "Ditutup Sabtu, 20 Des 21.00 WIB".

### 4.3 Admin closes the poll

- A poll with a closing time closes by itself at that time. **Tutup voting** ends any open poll
  early. Nobody can vote or change a vote after that.
- The closing time can be changed or removed while the poll is open.
- **Buka lagi** reopens a closed poll, for a mistake or a late voter. Votes are kept. If its
  closing time has passed, the admin sets a new one or leaves it empty.
- The poll page shows the admins who has voted, how many haven't, and the active players without a
  linked account.
- A closed poll shows the result to everyone who can see the season: each nominee with their
  votes, highest first, and the winner on top. A tie gives joint winners.
- **Hapus** removes a poll and its votes. It asks first, because it can't be undone.

### 4.4 Nominees and voters

- **Played in the season** means the player was at a play day of the season or in one of its
  matches.
- **Nominees:** players who played in the season, minus any the admin unticks. Ticking one back
  is always allowed. Unticking after the poll opens is allowed only for nominees with no votes,
  so no vote ever points at someone removed.
- The list is saved with the poll. A player who first plays after that (the season is still
  running) shows in the edit form unticked, so the admin can add them.
- **Voters:** every **active player** of the tally with a linked account, not only the season's
  players. A player who was injured all season can still vote for the best player.
- **Blocked voters:** an admin can block particular players from voting in one poll. Blocking
  a player who already voted removes their vote, and the form says so first. Unblocking lets
  them vote again.

### 4.5 Who sees what

| | Admins | Players and visitors who can see the season |
|---|---|---|
| Draft poll | Yes | No |
| Open poll: title, nominees, own vote | Yes | Yes (voting needs §3.1) |
| Count while open | Yes | Only if *Terlihat sejak awal* |
| Who has voted | Yes | No |
| Who voted for whom | Yes | Only if *Semua yang bisa melihat musim ini* |
| Blocked voters | Yes | No (a blocked player only sees that they can't vote) |
| Result after closing | Yes | Yes |
| Winner poster | Yes | Yes, once closed |

"Can see the season" follows the tally's visibility as today: a public or link-only tally shows
its seasons to anyone with the link; a private one only to its admins and linked players. So a
public poll on a public tally shows who voted for whom to anyone with the link. The form says
that next to the option.

### 4.6 Winner poster

Each closed poll gets **Unduh poster pemenang**, next to the result. It's a separate page from
the leaderboard poster, built the same way: the tally's branding (titles, badge, footer, logo),
drawn in the browser and saved as a PNG.

- **On it:** the poll title, the season name, the winner's name large (joint winners side by
  side), and the runners-up to third place with their vote counts.
- **Not on it:** who voted for whom, even when the poll is public.
- **File name:** `<tally>-<poll title>-<season>.png`, e.g.
  `badminton-sampai-pingsan-pemain-terbaik-musim-1.png`.
- An open poll has no poster, even with live results, so a winner is never announced early.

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
    closes_at    timestamptz,                         -- NULL = closed by hand only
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

-- Players an admin blocked from voting in a poll.
CREATE TABLE IF NOT EXISTS poll_blocked_voters (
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

- **Closing time without a job.** A poll is closed when `status = 'closed'` or `closes_at <=
  now()`, checked on every read and inside the vote's transaction, the way invite expiry works
  in RFC-002. Nothing has to run at the closing time. When an admin next opens a poll whose
  time has passed, it's stored as `closed` with `closed_at = closes_at`.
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
| `GET, POST /t/{slug}/polls/{pid}/edit` | admins | Edit, open, close, reopen, delete, block voters |
| `GET /t/{slug}/polls/{pid}/poster` | who can see the season, once closed | The winner poster (§4.6) |
| `GET /` (home) | logged in | **Mabar saya** shows open polls the player hasn't voted in yet |

- Every form uses the existing `form_token` double-submit guard.
- Admin actions go to the audit log (create, edit, open, close, reopen, delete, block and
  unblock a voter). Votes don't:
  the vote table already says who voted, and the admins can see it.
- The guide (ID and EN) gets a **Voting** section with screenshots, using fictional names.

## 7. Metrics

- `tally.polls{action=created|opened|closed|closed_auto|deleted}` and `tally.poll_votes{action=cast|changed}`.
  Counts only, never who voted for whom.

## 8. Risks

- **Few linked players.** Option B only works if players have accounts. Google login helps, but
  each link still needs an admin to send an invite and the player to accept it. The poll page
  lists the active players who can't vote yet, so the admins know whom to chase. If that's too slow,
  a later RFC can add a link a player opens to claim their own name.
- **Public votes on a public tally.** Who voted for whom is then visible to anyone with the
  link. It's off by default and the form warns about it.
- **Live results nudge votes.** Seeing the count can make people pile on the leader. That's why
  it's off by default.
- **Changing the nominee list after votes.** Refused for nominees with votes (§5).
- **Closing time and late votes.** The vote's transaction checks `closes_at` itself, so a vote
  sent a second after the closing time is refused even if the page was loaded before it.
- **Blocking someone after they voted** removes their vote. It's in the audit log with the
  vote it removed, so a mistake can be seen.

## 9. Questions for opan (answered 2026-12-01)

1. **Voters:** every active linked player; an admin can block particular players (§3, decision 5).
2. **Nominees:** only players who played in the season (§3, decision 6).
3. **Poster:** a separate winner poster (§4.6).
4. **Closing:** an optional closing time; without one, the admin closes by hand (§3, decision 8).

## 10. Plan

- [x] This RFC, with the answers to §9.
- [x] PR 1: the tables, creating and editing polls, voting, closing (by hand and at a set
      time), blocked voters, results, the season card, Mabar saya, metrics, guide, tests (§11).
- [x] PR 2: the winner poster (§4.6), with its guide section (§12).
- [ ] Later, if asked: polls outside a season.

## 11. As built (PR 1)

What shipped matches §4 to §7, with these differences:

- **Where players find polls.** The season page (`/periods/{id}`) is for admins only, so players
  see the **Voting** card on **Ringkasan**, for the season it shows. Admins also get the card,
  with **Buat voting**, on the season page. The card lists drafts to admins only.
- **"Played in the season"** means points in the season or being ticked present at one of its
  play days.
- **At least two nominees.** A poll with one nominee is refused.
- **Choosing nominees** (opan, after a first look): instead of a checkbox per player, the form
  has a scope, *Semua pemain musim ini* (default), *Semua, kecuali pemain di bawah* or *Hanya
  pemain di bawah*, and a name picker: type a name, pick it, and it becomes a chip. Blocked
  voters use the same picker. Without JavaScript the picker box takes names separated by
  commas. The edit form picks whichever scope needs fewer names. A club with hundreds of
  players only types the few that differ.
- **Save and open in one step** (opan): the new-poll form, and a draft's edit form, have
  **Simpan & buka voting** next to **Simpan sebagai draf**, so a poll that's ready doesn't
  need a second tap on **Buka voting**. An open or closed poll's edit form only has **Simpan**.
- **Long lists elsewhere:** the vote form gets a name filter above 12 nominees, smaller rows above
  30 (one name per row on a phone, so long names fit; more columns on wider screens), and its button stays on screen while the list
  scrolls, and the count
  lists only nominees with votes, with one line for how many have none.
- **Several polls at once** (opan, after a look at how club award votes run): each poll stays
  its own page, but a player's first vote goes straight on to the next open poll they haven't
  filled, with *Voting 2 dari 3* and *Lewati* at the top; after the last one the notice says
  every poll is done. Changing a vote stays on the poll.
- **Reminding non-voters:** tally sends no messages, so *Kelola voting* lists who hasn't voted
  (*Belum memilih*) and has **Salin pengingat**: a message with the poll title, closing time,
  their names and the link, ready to paste in the WhatsApp group.
- **Public votes follow the count.** When *Semua yang bisa melihat musim ini* is on but the
  result is still hidden, who voted for whom stays hidden too, since it would give the count
  away. It shows once the count does.
- **The vote form lists nominees by name,** never by votes, so its order doesn't hint at a
  hidden result.
- **Closing by time.** `SettlePolls` stores polls past their time as closed whenever a tally's
  polls are read (Ringkasan, the season page, a poll page), with `closed_at = closes_at`. A
  vote checks the time inside its own transaction, so it's refused even if nothing has
  settled the poll yet. The home page leaves out polls past their time.
- **Nominees with votes** are named under the picker as staying; a scope that would leave
  one out is refused with their names, and the store refuses it too.
- **Blocking a voter who voted** is explained in the form's help text rather than a separate
  question; the removed votes are in the audit log and the notice says how many.
- **Archived seasons:** archiving closes the season's open polls; new polls and reopening are
  refused until the season is unarchived.
- **Routes:** creating posts to `/periods/{id}/polls/new`; opening, closing and reopening post
  to `/polls/{pid}/status`; deleting posts to `/polls/{pid}/delete`.
- **Metrics:** `tally.polls{action=created|opened|closed|closed_auto|reopened|deleted}` and
  `tally.poll_votes{action=cast|changed}`.
- **Guide:** a **Voting** section in ID and EN, after *Menghubungkan pemain ke akun*, with five
  screenshots (`poll-new`, `poll-home`, `poll-vote`, `poll-manage`, `poll-result`).

## 12. As built (PR 2)

- **Page:** `GET /t/{slug}/polls/{pid}/poster`, for anyone who can see the poll. It's 404 for
  an open poll (live results or not) and for a closed poll without votes. The poll's result
  card links to it as **Poster pemenang**.
- **Layout:** the leaderboard poster's frame, branding and export (`poster.js`, PNG 1024×1536):
  titles, badge or logo, season and footer; then a card with the poll title, a trophy,
  *Pemenang* and the winner large with the vote count; then *Runner-up*, the nominees ranked
  2 and 3 with votes (at most six, for ties).
- **Ties:** *Pemenang (seri)* with the names stacked and an "&" between them, all at one size;
  a name over 16 characters makes every winner's name smaller.
- **File name:** `<tally slug>-<poll title>-<season>.png`, the parts slugged like tally links.
- **Guide:** a paragraph and the `poll-poster` screenshot after the result.
