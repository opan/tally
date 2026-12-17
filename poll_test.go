package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestPolls walks a season poll (RFC-010) through draft, open, votes,
// blocking, closing and the closing time, as the admin, voters and visitors.
func TestPolls(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates(), guard: newSubmitGuard(time.Hour)}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	jacque, _ := s.CreateUser(ctx, "jacque", "x")
	prabski, _ := s.CreateUser(ctx, "prabski", "x")
	bahlul, _ := s.CreateUser(ctx, "bahlul", "x")
	stranger, _ := s.CreateUser(ctx, "stranger", "x")
	tl, err := s.CreateTally(ctx, owner.ID, Tally{Slug: "club", Name: "Badminton Sampai Pingsan", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddParticipants(ctx, tl.ID, owner.ID, []string{"Jacque Oui", "Prabski", "Bahlul", "Mas Gembul", "Si Lob"}); err != nil {
		t.Fatal(err)
	}
	players, _ := s.ListParticipants(ctx, tl.ID)
	id := map[string]string{}
	for _, p := range players {
		id[p.Name] = p.ID
	}
	for name, u := range map[string]*User{"Jacque Oui": jacque, "Prabski": prabski, "Bahlul": bahlul} {
		if _, err := s.pool.Exec(ctx, `UPDATE participants SET user_id = $1 WHERE id = $2`, u.ID, id[name]); err != nil {
			t.Fatal(err)
		}
	}
	d := today().AddDate(0, 0, -7)
	period, err := s.CreatePeriod(ctx, owner.ID, Period{TallyID: tl.ID, LeaderboardID: defaultBoard(t, s, tl.ID), Name: "Musim 1", StartsOn: d, EndsOn: d.AddDate(0, 3, 0), Scoring: DefaultContinuous})
	if err != nil {
		t.Fatal(err)
	}
	// Four played; Si Lob didn't.
	if _, err := s.CreateRound(ctx, tl.ID, owner.ID, period.ID, d, 1, []string{id["Jacque Oui"], id["Prabski"], id["Bahlul"], id["Mas Gembul"]}); err != nil {
		t.Fatal(err)
	}

	season, err := s.SeasonPlayers(ctx, period.ID)
	if err != nil || len(season) != 4 {
		t.Fatalf("season players: %v %v", season, err)
	}

	// Store rules for a new poll.
	in := PollInput{Title: "Pemain terbaik", Nominees: []string{id["Jacque Oui"], id["Prabski"], id["Bahlul"], id["Mas Gembul"]}}
	bad := in
	bad.Nominees = []string{id["Jacque Oui"], id["Si Lob"]}
	if _, err := s.CreatePoll(ctx, tl.ID, owner.ID, period.ID, bad); !errors.Is(err, ErrBadNominee) {
		t.Errorf("nominating a player who didn't play: %v", err)
	}
	bad.Nominees = []string{id["Jacque Oui"]}
	if _, err := s.CreatePoll(ctx, tl.ID, owner.ID, period.ID, bad); !errors.Is(err, ErrFewNominees) {
		t.Errorf("one nominee: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	bad = in
	bad.ClosesAt = &past
	if _, err := s.CreatePoll(ctx, tl.ID, owner.ID, period.ID, bad); !errors.Is(err, ErrPollClosesPast) {
		t.Errorf("closing time in the past: %v", err)
	}

	do := func(user *User, method, path string, h http.HandlerFunc, vals map[string]string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.SetPathValue("slug", "club")
		for k, v := range vals {
			r.SetPathValue(k, v)
		}
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	pv := map[string]string{"id": period.ID}

	// The form lists the season's players, all ticked; members can't open it.
	if w := do(jacque, "GET", "/", app.handleNewPollForm, pv, nil); w.Code != http.StatusNotFound {
		t.Errorf("a player opening the new poll form: %d", w.Code)
	}
	body := do(owner, "GET", "/", app.handleNewPollForm, pv, nil).Body.String()
	if !strings.Contains(body, "4 pemain main di musim ini") || !strings.Contains(body, `name="scope" value="all" data-scope checked`) {
		t.Errorf("the new poll form should start with everyone in the season")
	}
	if strings.Count(body, `<option value="`) != 4+5 || !strings.Contains(body, `<option value="Si Lob"`) { // nominee list, then voters to block
		t.Errorf("the pickers should offer the 4 season players and the 5 active players")
	}

	create := url.Values{"form_token": {newToken()}, "title": {"Pemain terbaik musim ini"}, "description": {"Yang paling rajin"},
		"live_results": {"0"}, "public_votes": {"0"}, "scope": {"all"}}
	for _, c := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"scope": {"include"}}, "Pilih paling sedikit satu pemain"},
		{url.Values{"scope": {"include"}, "pick_names": {"Jacque Oui, Si Lob"}}, "tidak main di musim ini: Si Lob"},
		{url.Values{"scope": {"include"}, "pick": {id["Bahlul"]}}, "paling sedikit dua nominasi"},
		{url.Values{"blocked_names": {"Om Netting"}}, "bukan pemain aktif tally ini: Om Netting"},
	} {
		f := url.Values{"form_token": {newToken()}, "title": {"X"}}
		for k, v := range c.form {
			f[k] = v
		}
		if w := do(owner, "POST", "/", app.handleCreatePoll, pv, f); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("create with %v: %d, want %q", c.form, w.Code, c.want)
		}
	}
	// Names typed without JavaScript work like picked chips.
	only := url.Values{"form_token": {newToken()}, "title": {"Dua saja"}, "scope": {"include"}, "pick_names": {"bahlul;  Mas  Gembul"}}
	w := do(owner, "POST", "/", app.handleCreatePoll, pv, only)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("create with typed names: %d %s", w.Code, w.Body.String())
	}
	onlyID := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/polls/")
	if d, _ := s.PollDetail(ctx, tl.ID, onlyID); len(d.Nominees) != 2 {
		t.Errorf("typed names should make two nominees: %+v", d.Nominees)
	}
	ef := do(owner, "GET", "/", app.handleEditPollForm, map[string]string{"pid": onlyID}, nil).Body.String()
	if !strings.Contains(ef, `value="include" data-scope checked`) || strings.Count(ef, `type="hidden" name="pick"`) != 2 {
		t.Errorf("the edit form should show the two picks as Only these")
	}
	if !strings.Contains(ef, `name="then" value="open"`) || !strings.Contains(ef, `name="then" value="draft"`) {
		t.Errorf("a draft's edit form should offer Save and open next to Save as draft")
	}
	// "Simpan & buka voting" on a draft's edit form saves and opens it.
	only.Set("then", "open")
	if w := do(owner, "POST", "/", app.handleEditPoll, map[string]string{"pid": onlyID}, only); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=poll_opened") {
		t.Errorf("save and open from edit: %d %s %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if d, _ := s.PollDetail(ctx, tl.ID, onlyID); !d.Poll.Open() {
		t.Errorf("save and open from edit left the poll %s", d.Poll.Status)
	}
	if ef := do(owner, "GET", "/", app.handleEditPollForm, map[string]string{"pid": onlyID}, nil).Body.String(); strings.Contains(ef, `name="then"`) {
		t.Errorf("an open poll's edit form should only have Save")
	}
	do(owner, "POST", "/", app.handleDeletePoll, map[string]string{"pid": onlyID}, nil)
	// ...and on the new-poll form it creates the poll already open.
	only.Set("form_token", newToken())
	w = do(owner, "POST", "/", app.handleCreatePoll, pv, only)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=poll_opened") {
		t.Fatalf("save and open from new: %d %s %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	onlyID = strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/polls/")
	if d, _ := s.PollDetail(ctx, tl.ID, onlyID); !d.Poll.Open() {
		t.Errorf("save and open from new left the poll %s", d.Poll.Status)
	}
	do(owner, "POST", "/", app.handleDeletePoll, map[string]string{"pid": onlyID}, nil)

	w = do(owner, "POST", "/", app.handleCreatePoll, pv, create)
	loc := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.Contains(loc, "ok=poll_created") {
		t.Fatalf("create poll: %d %s %s", w.Code, loc, w.Body.String())
	}
	pollID := strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/t/club/polls/")
	pp := map[string]string{"pid": pollID}

	// A draft is the admins' only.
	if w := do(jacque, "GET", "/", app.handlePoll, pp, nil); w.Code != http.StatusNotFound {
		t.Errorf("a player seeing a draft: %d", w.Code)
	}
	if w := do(jacque, "POST", "/", app.handleVote, pp, url.Values{"nominee": {id["Prabski"]}}); w.Code != http.StatusNotFound {
		t.Errorf("voting in a draft: %d", w.Code)
	}
	status := func(action string, extra ...string) *httptest.ResponseRecorder {
		f := url.Values{"action": {action}}
		if len(extra) > 0 {
			f.Set("closes_at", extra[0])
		}
		return do(owner, "POST", "/", app.handlePollStatus, pp, f)
	}
	if w := status("open"); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=poll_opened") {
		t.Fatalf("open: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := status("open"); w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "ok=") {
		t.Errorf("a second open should just go back: %d %s", w.Code, w.Header().Get("Location"))
	}

	// The home page asks the linked players to vote.
	if polls, _ := s.PollsToVote(ctx, jacque.ID); len(polls) != 1 || polls[0].PollID != pollID {
		t.Errorf("polls to vote: %+v", polls)
	}

	// The overview card says Pilih only to those who can still vote; everyone else gets Lihat.
	pilih := `class="btn small primary" href="/t/club/polls/` + pollID
	for _, c := range []struct {
		who  string
		u    *User
		want bool
	}{{"a linked player", jacque, true}, {"an account without a player", stranger, false}, {"a visitor", nil, false}} {
		if got := strings.Contains(do(c.u, "GET", "/t/club", app.handleTally, nil, nil).Body.String(), pilih); got != c.want {
			t.Errorf("Pilih on the overview for %s: %v, want %v", c.who, got, c.want)
		}
	}

	vote := func(u *User, nominee string) *httptest.ResponseRecorder {
		return do(u, "POST", "/", app.handleVote, pp, url.Values{"nominee": {nominee}})
	}
	if w := vote(jacque, id["Prabski"]); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=vote_saved") {
		t.Fatalf("vote: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := vote(jacque, id["Jacque Oui"]); !strings.Contains(w.Header().Get("Location"), "ok=vote_changed") {
		t.Errorf("voting for yourself, as a change: %d %s", w.Code, w.Header().Get("Location"))
	}
	if strings.Contains(do(jacque, "GET", "/t/club", app.handleTally, nil, nil).Body.String(), pilih) {
		t.Errorf("after voting the overview should say Lihat, not Pilih")
	}
	if w := vote(prabski, id["Jacque Oui"]); w.Code != http.StatusSeeOther {
		t.Errorf("second voter: %d", w.Code)
	}
	if w := vote(bahlul, id["Si Lob"]); w.Code != http.StatusConflict {
		t.Errorf("voting for someone who isn't a nominee: %d", w.Code)
	}
	if w := vote(stranger, id["Prabski"]); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "tidak bisa memilih") {
		t.Errorf("an account without a player voting: %d", w.Code)
	}
	if w := do(nil, "POST", "/", app.handleVote, pp, url.Values{"nominee": {id["Prabski"]}}); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("voting logged out should go to login: %d", w.Code)
	}
	if polls, _ := s.PollsToVote(ctx, jacque.ID); len(polls) != 0 {
		t.Errorf("a poll you voted in shouldn't be on the home page")
	}

	// Admins see who hasn't voted, and a reminder to paste in the group.
	if d, _ := s.PollDetail(ctx, tl.ID, pollID); !slices.Contains(d.NotVoted, "Bahlul") || slices.Contains(d.NotVoted, "Prabski") || d.Voters-len(d.NotVoted) != 2 {
		t.Errorf("not voted: %v of %d", d.NotVoted, d.Voters)
	}
	if adm := do(owner, "GET", "/", app.handlePoll, pp, nil).Body.String(); !strings.Contains(adm, `id="pollReminder"`) || !strings.Contains(adm, "Yuk isi voting *") || !strings.Contains(adm, "Belum memilih (") {
		t.Errorf("the admin's poll page should have the not-voted list and the reminder")
	} else if m := regexp.MustCompile(`id="pollUrl" value="http://example\.com/s/([0-9A-Za-z]{7})"`).FindStringSubmatch(adm); m == nil || strings.Count(adm, "/s/"+m[1]) != 2 {
		t.Errorf("the poll's share box and reminder should use its short link (RFC-013)")
	} else if path, _ := s.ShortLinkPath(ctx, m[1]); path != "/t/club/polls/"+pollID {
		t.Errorf("the poll's short link leads to %q", path)
	}

	// Results hidden while open: visitors and players see no count, admins do.
	anon := do(nil, "GET", "/", app.handlePoll, pp, nil).Body.String()
	if strings.Contains(anon, `class="pollresult"`) || !strings.Contains(anon, "Hasil muncul setelah voting ditutup") || !strings.Contains(anon, "Masuk dulu untuk memilih") {
		t.Errorf("a visitor should see no count and a login prompt")
	}
	mine := do(jacque, "GET", "/", app.handlePoll, pp, nil).Body.String()
	if strings.Index(mine, ">Bahlul<") > strings.Index(mine, ">Jacque Oui") { // Jacque has the most votes
		t.Errorf("the vote form should list nominees by name, not by votes")
	}
	if strings.Contains(mine, `class="pollresult"`) || !strings.Contains(mine, `value="`+id["Jacque Oui"]+`" required checked`) || !strings.Contains(mine, "Ganti pilihan") {
		t.Errorf("a voter should see their vote ticked and no count")
	}
	adm := do(owner, "GET", "/", app.handlePoll, pp, nil).Body.String()
	if !strings.Contains(adm, `class="pollresult"`) || !strings.Contains(adm, "2 dari 3 pemain sudah memilih") || !strings.Contains(adm, "Siapa memilih siapa") {
		t.Errorf("the admin should see the count, turnout and votes")
	}
	if !strings.Contains(adm, "2 pemain aktif belum terhubung") {
		t.Errorf("the admin should see that Mas Gembul and Si Lob can't vote yet: %s", adm[strings.Index(adm, "Kelola"):][:400])
	}

	// Editing: a nominee with votes stays; blocking a voter removes their vote.
	edit := url.Values{"title": {"Pemain terbaik musim ini"}, "live_results": {"0"}, "public_votes": {"0"},
		"scope": {"exclude"}, "pick": {id["Jacque Oui"]}}
	if w := do(owner, "POST", "/", app.handleEditPoll, pp, edit); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "harus tetap jadi nominasi: Jacque Oui") {
		t.Errorf("leaving out a nominee with votes: %d", w.Code)
	}
	edit["pick"] = []string{id["Mas Gembul"]} // no votes, so it can go
	edit.Set("blocked", id["Prabski"])
	if w := do(owner, "POST", "/", app.handleEditPoll, pp, edit); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "n=1") {
		t.Fatalf("blocking a voter: %d %s %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if w := vote(prabski, id["Jacque Oui"]); w.Code != http.StatusConflict {
		t.Errorf("a blocked player voting: %d", w.Code)
	}
	ef = do(owner, "GET", "/", app.handleEditPollForm, pp, nil).Body.String()
	if !strings.Contains(ef, `value="exclude" data-scope checked`) || !strings.Contains(ef, `name="pick" value="`+id["Mas Gembul"]+`">Mas Gembul`) ||
		!strings.Contains(ef, `name="blocked" value="`+id["Prabski"]+`">Prabski`) || !strings.Contains(ef, "tetap jadi nominasi: Jacque Oui") {
		t.Errorf("the edit form should show All except Mas Gembul, Prabski blocked, and Jacque locked in")
	}
	if !strings.Contains(do(prabski, "GET", "/", app.handlePoll, pp, nil).Body.String(), "Kamu tidak bisa memilih di voting ini") {
		t.Errorf("a blocked player should be told they can't vote")
	}
	if w := vote(bahlul, id["Bahlul"]); w.Code != http.StatusSeeOther {
		t.Errorf("third voter: %d", w.Code)
	}

	// An open poll has no winner poster, even for admins.
	if w := do(owner, "GET", "/", app.handlePollPoster, pp, nil); w.Code != http.StatusNotFound {
		t.Errorf("poster of an open poll: %d", w.Code)
	}

	// Closing: no more votes, and the result is public.
	if w := status("close"); !strings.Contains(w.Header().Get("Location"), "ok=poll_closed") {
		t.Fatalf("close: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := vote(jacque, id["Bahlul"]); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "sudah ditutup") {
		t.Errorf("voting in a closed poll: %d", w.Code)
	}
	anon = do(nil, "GET", "/", app.handlePoll, pp, nil).Body.String()
	if !strings.Contains(anon, `class="pollresult"`) || !strings.Contains(anon, "Pemenang (seri)") || strings.Contains(anon, "Siapa memilih siapa") {
		t.Errorf("after closing a visitor should see the tied result but not who voted for whom")
	}
	if !strings.Contains(anon, `/polls/`+pollID+`/poster"`) {
		t.Errorf("a closed poll should link to its winner poster")
	}
	poster := do(nil, "GET", "/", app.handlePollPoster, pp, nil)
	if body := poster.Body.String(); poster.Code != http.StatusOK || !strings.Contains(body, "Pemenang (seri)") ||
		!strings.Contains(body, `<span class="pw-name">Bahlul</span><span class="pw-amp">&amp;</span><span class="pw-name">Jacque Oui</span>`) ||
		!strings.Contains(body, `data-filename="club-pemain-terbaik-musim-ini-musim-1.png"`) {
		t.Errorf("winner poster: %d", poster.Code)
	}
	board := do(nil, "GET", "/t/club", app.handleTally, nil, nil).Body.String()
	if !strings.Contains(board, `id="voting"`) || !strings.Contains(board, "Bahlul, Jacque Oui") {
		t.Errorf("the overview should list the poll with its winners")
	}

	// Reopen with a closing time; once it passes the poll closes by itself.
	if w := status("reopen", time.Now().In(jakarta).Add(2*time.Hour).Format(pollTimeLayout)); !strings.Contains(w.Header().Get("Location"), "ok=poll_reopened") {
		t.Fatalf("reopen: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := vote(jacque, id["Bahlul"]); w.Code != http.StatusSeeOther {
		t.Errorf("voting after reopening: %d", w.Code)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE polls SET closes_at = now() - interval '1 minute' WHERE id = $1`, pollID); err != nil {
		t.Fatal(err)
	}
	if w := vote(jacque, id["Jacque Oui"]); w.Code != http.StatusConflict {
		t.Errorf("a vote after the closing time: %d", w.Code)
	}
	p, _ := s.PollByID(ctx, tl.ID, pollID)
	if p.Status != PollClosed || p.ClosedAt == nil {
		t.Errorf("a poll past its closing time should be stored closed: %+v", p)
	}

	// A second poll with live results and public votes.
	live := url.Values{"form_token": {newToken()}, "title": {"Paling sportif"}, "live_results": {"1"}, "public_votes": {"1"},
		"scope": {"include"}, "pick": {id["Bahlul"], id["Mas Gembul"]}, "closes_at": {"kemarin"}}
	if w := do(owner, "POST", "/", app.handleCreatePoll, pv, live); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unreadable closing time: %d", w.Code)
	}
	live.Set("form_token", newToken())
	live.Del("closes_at")
	w = do(owner, "POST", "/", app.handleCreatePoll, pv, live)
	pp2 := map[string]string{"pid": strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/polls/")}
	do(owner, "POST", "/", app.handlePollStatus, pp2, url.Values{"action": {"open"}})
	// With a third poll open, a first vote goes on to the next poll not yet filled.
	third := url.Values{"form_token": {newToken()}, "title": {"Paling rajin"}, "scope": {"all"}, "then": {"open"}}
	w = do(owner, "POST", "/", app.handleCreatePoll, pv, third)
	pp3 := map[string]string{"pid": strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/polls/")}
	if pg := do(prabski, "GET", "/", app.handlePoll, pp2, nil).Body.String(); !strings.Contains(pg, "Voting 1 dari 2") || !strings.Contains(pg, `href="/t/club/polls/`+pp3["pid"]+`">Lewati`) {
		t.Errorf("a player with two open polls should see where they are and a Skip link")
	}
	if w := do(jacque, "POST", "/", app.handleVote, pp2, url.Values{"nominee": {id["Mas Gembul"]}}); w.Header().Get("Location") != "/t/club/polls/"+pp3["pid"]+"?ok=vote_next" {
		t.Errorf("a first vote should go on to the next poll: %s", w.Header().Get("Location"))
	}
	if w := do(jacque, "POST", "/", app.handleVote, pp2, url.Values{"nominee": {id["Bahlul"]}}); !strings.Contains(w.Header().Get("Location"), pp2["pid"]+"?ok=vote_changed") {
		t.Errorf("changing a vote should stay on the poll: %s", w.Header().Get("Location"))
	}
	if w := do(jacque, "POST", "/", app.handleVote, pp3, url.Values{"nominee": {id["Prabski"]}}); !strings.Contains(w.Header().Get("Location"), pp3["pid"]+"?ok=vote_all_done") {
		t.Errorf("the last poll should say every poll is done: %s", w.Header().Get("Location"))
	}
	do(jacque, "POST", "/", app.handleVote, pp2, url.Values{"nominee": {id["Mas Gembul"]}})
	anon = do(nil, "GET", "/", app.handlePoll, pp2, nil).Body.String()
	if !strings.Contains(anon, `class="pollresult"`) || !strings.Contains(anon, "Jacque Oui</span><span class=\"muted\">&rarr; Mas Gembul") {
		t.Errorf("live results and public votes should show to visitors")
	}

	// Archiving the season closes its open polls; deleting removes one.
	if err := s.SetPeriodArchived(ctx, tl.ID, owner.ID, period.ID, true); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PollByID(ctx, tl.ID, pp2["pid"]); p.Status != PollClosed {
		t.Errorf("archiving should close the season's open polls: %s", p.Status)
	}
	if w := status("reopen"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("reopening a poll of an archived season: %d", w.Code)
	}
	if w := do(owner, "POST", "/", app.handleDeletePoll, pp, nil); !strings.Contains(w.Header().Get("Location"), "ok=poll_deleted") {
		t.Errorf("delete: %d", w.Code)
	}
	if _, err := s.PollByID(ctx, tl.ID, pollID); !isNotFound(err) {
		t.Errorf("deleted poll still there: %v", err)
	}
	var audits int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'poll'`).Scan(&audits)
	if audits < 8 {
		t.Errorf("poll changes should be in the audit log: %d rows", audits)
	}
}
