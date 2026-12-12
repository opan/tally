package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestCountAwards checks the counting rules (RFC-011 §4) without a database:
// each measure, most and least, minimum plays, tie-breaks, joint places,
// pairs, one play day, and which measures fit which board.
func TestCountAwards(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 10, n, 0, 0, 0, 0, time.UTC) }
	p := func(who, round string, res int8, pts int, side string) awardPlay {
		return awardPlay{Player: who, Round: round, Result: res, Points: pts, Side: side}
	}
	d := &seasonAwardData{
		Names:     map[string]string{"a": "Jacque Oui", "b": "Prabski", "c": "Bahlul", "d": "Mas Gembul", "e": "Si Lob"},
		RoundDate: map[string]time.Time{"r1": day(4), "r2": day(11)},
		Plays: []awardPlay{
			// r1: a & b beat c & d twice, then c & d win one.
			p("a", "r1", resWin, 42, "m1/1"), p("b", "r1", resWin, 42, "m1/1"), p("c", "r1", resLoss, 30, "m1/2"), p("d", "r1", resLoss, 30, "m1/2"),
			p("a", "r1", resWin, 42, "m2/1"), p("b", "r1", resWin, 42, "m2/1"), p("c", "r1", resLoss, 20, "m2/2"), p("d", "r1", resLoss, 20, "m2/2"),
			p("c", "r1", resWin, 42, "m3/1"), p("d", "r1", resWin, 42, "m3/1"), p("a", "r1", resLoss, 40, "m3/2"), p("b", "r1", resLoss, 38, "m3/2"),
			// r2: points-only plays.
			p("e", "r2", resWin, 42, ""), p("e", "r2", resWin, 42, ""), p("e", "r2", resWin, 42, ""),
			p("b", "r2", resWin, 42, ""), p("d", "r2", resLoss, 35, ""),
		},
		Extra:   []awardPoints{{Player: "c", Round: "r2", Points: 10}},
		Present: []awardPresence{{Player: "a", Round: "r2"}},
	}
	type row struct {
		place int
		who   string
	}
	check := func(name string, a *SeasonAward, round string, want []row) {
		t.Helper()
		var got []row
		for _, e := range countAward(a, d, round) {
			who := d.Names[e.PlayerID]
			if e.PartnerID != "" {
				who += " & " + d.Names[e.PartnerID]
			}
			got = append(got, row{e.Place, who})
		}
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", name, got, want)
			}
		}
	}
	tb := func(s ...string) []TieBreak {
		var out []TieBreak
		for _, x := range s {
			t, _ := parseTieBreak(x)
			out = append(out, t)
		}
		return out
	}

	// Wins: Prabski 3 (4 plays), Si Lob 3 (3 plays), Jacque 2. Fewer plays breaks the tie.
	check("wins", &SeasonAward{Metric: "wins", Most: true, TieBreaks: tb("-plays")}, "",
		[]row{{1, "Si Lob"}, {2, "Prabski"}, {3, "Jacque Oui"}})
	// Without a tie-break, Prabski and Si Lob share first.
	check("wins joint", &SeasonAward{Metric: "wins", Most: true}, "",
		[]row{{1, "Prabski"}, {1, "Si Lob"}, {3, "Jacque Oui"}})
	// Least losses with at least 3 plays: Si Lob (0), then Jacque and Prabski (1 each; Jacque fewer plays).
	check("least losses", &SeasonAward{Metric: "losses", Most: false, MinPlays: 3, TieBreaks: tb("-plays")}, "",
		[]row{{1, "Si Lob"}, {2, "Jacque Oui"}, {3, "Prabski"}})
	// Days present: Jacque (r1 played, r2 ticked) and Bahlul (r1, r2 extra points) and others.
	check("days", &SeasonAward{Metric: "days", Most: true, TieBreaks: tb("+points")}, "",
		[]row{{1, "Prabski"}, {2, "Mas Gembul"}, {3, "Jacque Oui"}})
	// Streak: Si Lob 3 in a row; Prabski 2 (r1), loss, then 1.
	check("streak", &SeasonAward{Metric: "streak", Most: true}, "",
		[]row{{1, "Si Lob"}, {2, "Jacque Oui"}, {2, "Prabski"}})
	// Win rate, at least 4 plays: Prabski 3/4, Jacque 2/3 is out.
	check("win rate", &SeasonAward{Metric: "win_rate", Most: true, MinPlays: 4}, "",
		[]row{{1, "Prabski"}, {2, "Mas Gembul"}})
	// Best day: Si Lob 126 on r2; Prabski 122 on r1; Jacque 124 on r1.
	check("best day", &SeasonAward{Metric: "best_day", Most: true}, "",
		[]row{{1, "Si Lob"}, {2, "Jacque Oui"}, {3, "Prabski"}})
	// Pairs: Jacque & Prabski 2 wins, Bahlul & Mas Gembul 1.
	check("pairs", &SeasonAward{Metric: "pair_wins", Most: true, TieBreaks: tb("-pair_plays")}, "",
		[]row{{1, "Jacque Oui & Prabski"}, {2, "Bahlul & Mas Gembul"}})
	// One play day: on r2 Si Lob won 3, Prabski 1.
	check("day", &SeasonAward{Metric: "wins", Most: true}, "r2", []row{{1, "Si Lob"}, {2, "Prabski"}})
	// Points include extra points: Bahlul 30+20+42+10.
	for _, e := range countAward(&SeasonAward{Metric: "points", Most: true}, d, "") {
		if e.PlayerID == "c" && e.Keys[0] != 102 {
			t.Errorf("Bahlul's points = %v, want 102 (extra points count)", e.Keys[0])
		}
	}

	doubles := &Leaderboard{Template: "badminton_doubles"}
	singles := &Leaderboard{Template: "badminton_singles"}
	counter := &Leaderboard{Template: "counter"}
	for _, c := range []struct {
		name  string
		board *Leaderboard
		a     SeasonAward
		want  string
	}{
		{"ok", doubles, SeasonAward{Name: " Paling   banyak menang ", Scope: ScopeSeason, Metric: "wins", Most: true, TieBreaks: tb("-plays", "+points")}, ""},
		{"no name", doubles, SeasonAward{Scope: ScopeSeason, Metric: "wins"}, "err.award_name"},
		{"long name", doubles, SeasonAward{Name: strings.Repeat("x", 41), Scope: ScopeSeason, Metric: "wins"}, "err.award_name"},
		{"bad scope", doubles, SeasonAward{Name: "x", Scope: "year", Metric: "wins"}, "err.award_scope"},
		{"days per play day", doubles, SeasonAward{Name: "x", Scope: ScopeDay, Metric: "days"}, "err.award_metric"},
		{"tie-break only", doubles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "pair_plays"}, "err.award_metric"},
		{"pairs on singles", singles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "pair_wins"}, "err.award_metric"},
		{"wins on counter", counter, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "wins"}, "err.award_metric"},
		{"days on counter", counter, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "days", MinPlays: 5}, ""},
		{"min too high", doubles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "wins", MinPlays: 100}, "err.award_min"},
		{"tie-break is the measure", doubles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "wins", TieBreaks: tb("-wins")}, "err.award_tiebreak"},
		{"player tie-break on pairs", doubles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "pair_wins", TieBreaks: tb("+points")}, "err.award_tiebreak"},
		{"three tie-breaks", doubles, SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "wins", TieBreaks: tb("+plays", "+points", "+days")}, "err.award_tiebreak"},
	} {
		a := c.a
		if got := a.check(c.board); got != c.want {
			t.Errorf("%s: check = %q, want %q", c.name, got, c.want)
		}
		if c.name == "ok" && a.Name != "Paling banyak menang" {
			t.Errorf("name not tidied: %q", a.Name)
		}
		if c.name == "days on counter" && a.MinPlays != 0 {
			t.Errorf("counter boards have no plays, so no minimum")
		}
	}
	if n := len(boardExamples(counter)); n != 2 {
		t.Errorf("counter boards fit 2 examples (present, best day), got %d", n)
	}
	for _, e := range boardExamples(singles) {
		if e.Key == "best_pair" {
			t.Errorf("singles shouldn't offer the pair example")
		}
	}
}

// TestSeasonAwards walks an admin through Penghargaan (RFC-011): build
// awards, see them live, fixed when over, recount, edit, delete.
func TestSeasonAwards(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates(), guard: newSubmitGuard(time.Hour)}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	jacque, _ := s.CreateUser(ctx, "jacque", "x")
	tl, err := s.CreateTally(ctx, owner.ID, Tally{Slug: "club", Name: "Badminton Sampai Pingsan", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddParticipants(ctx, tl.ID, owner.ID, []string{"Jacque Oui", "Prabski", "Bahlul", "Mas Gembul", "Si Lob"}); err != nil {
		t.Fatal(err)
	}
	players, _ := s.ListParticipants(ctx, tl.ID)
	id := map[string]string{}
	var all []string
	for _, p := range players {
		id[p.Name] = p.ID
		all = append(all, p.ID)
	}
	start := today().AddDate(0, 0, -20)
	period, err := s.CreatePeriod(ctx, owner.ID, Period{TallyID: tl.ID, LeaderboardID: defaultBoard(t, s, tl.ID), Name: "Musim 1", StartsOn: start, EndsOn: start.AddDate(0, 3, 0), Scoring: DefaultContinuous})
	if err != nil {
		t.Fatal(err)
	}
	roundID, err := s.CreateRound(ctx, tl.ID, owner.ID, period.ID, start.AddDate(0, 0, 2), 1, all)
	if err != nil {
		t.Fatal(err)
	}
	rd, _ := s.RoundByID(ctx, tl.ID, roundID)
	res := MatchResult{Players: [2][]string{{id["Jacque Oui"], id["Prabski"]}, {id["Bahlul"], id["Mas Gembul"]}}, Games: [2][]int{{42}, {30}}}
	res.Outcome, _ = DefaultContinuous.Score(res.Games[0], res.Games[1])
	if _, err := s.SaveMatch(ctx, tl.ID, owner.ID, rd, nil, res); err != nil {
		t.Fatal(err)
	}
	// Si Lob: two points-only plays at the full 42, one at 41 (a loss).
	for _, n := range []int{42, 42, 41} {
		if err := s.AddScore(ctx, tl.ID, owner.ID, rd, id["Si Lob"], "", n, maxPlaysPerDay); err != nil {
			t.Fatal(err)
		}
	}

	do := func(user *User, method string, h http.HandlerFunc, form url.Values, path map[string]string, query string) *httptest.ResponseRecorder {
		var body *strings.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(method, "/t/club"+query, body)
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.SetPathValue("slug", "club")
		r.SetPathValue("id", period.ID)
		for k, v := range path {
			r.SetPathValue(k, v)
		}
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	board := func(user *User) string {
		return do(user, "GET", app.handleTally, nil, nil, "?season="+period.ID).Body.String()
	}
	menu := func(user *User) string {
		return do(user, "GET", app.handleSeasonAwards, nil, nil, "?season="+period.ID).Body.String()
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := s.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Nothing by default.
	if b := board(nil); strings.Contains(b, `id="penghargaan"`) {
		t.Errorf("no awards yet, so Ringkasan shouldn't show the card")
	}
	if m := menu(nil); !strings.Contains(m, "Belum ada penghargaan") || strings.Contains(m, "Buat penghargaan") {
		t.Errorf("a visitor should see the empty menu page without the create button")
	}

	mostWins := url.Values{"name": {"Paling banyak menang"}, "scope": {"season"}, "metric": {"wins"}, "dir": {"most"},
		"tb1": {"-plays"}, "tb2": {"+points"}, "season": {period.ID}}
	if w := do(jacque, "POST", app.handleCreateSeasonAward, mostWins, nil, ""); w.Code == http.StatusSeeOther {
		t.Errorf("a member created an award")
	}
	// Preview without a name: shows the ranking, saves nothing.
	pv := url.Values{"scope": {"season"}, "metric": {"wins"}, "dir": {"most"}, "season": {period.ID}, "preview": {"1"}}
	if w := do(owner, "POST", app.handleCreateSeasonAward, pv, nil, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Pratinjau") || !strings.Contains(w.Body.String(), "<strong>Si Lob</strong>") {
		t.Errorf("preview: %d", w.Code)
	}
	if n := count(`SELECT count(*) FROM awards`); n != 0 {
		t.Fatalf("a preview saved an award")
	}
	// A measure that doesn't fit a play day is refused.
	bad := url.Values{"name": {"x"}, "scope": {"day"}, "metric": {"days"}, "dir": {"most"}}
	if w := do(owner, "POST", app.handleCreateSeasonAward, bad, nil, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("days per play day: %d", w.Code)
	}
	w := do(owner, "POST", app.handleCreateSeasonAward, mostWins, nil, "")
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=season_award_saved") {
		t.Fatalf("create: %d %s", w.Code, w.Header().Get("Location"))
	}
	winsID := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/penghargaan/")
	king := url.Values{"name": {"Raja mabar"}, "scope": {"day"}, "metric": {"wins"}, "dir": {"most"}, "tb1": {"-plays"}}
	w = do(owner, "POST", app.handleCreateSeasonAward, king, nil, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("create day award: %d", w.Code)
	}
	kingID := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/penghargaan/")
	poster := func(aid, query string) *httptest.ResponseRecorder {
		return do(nil, "GET", app.handleSeasonAwardPoster, nil, map[string]string{"aid": aid}, query)
	}
	player := func(name string) string {
		return do(nil, "GET", app.handlePlayer, nil, map[string]string{"pid": id[name]}, "?season="+period.ID).Body.String()
	}

	// Live season award; the play day is over, so its winner gets fixed on the first load.
	b := board(nil)
	for _, want := range []string{`id="penghargaan"`, "Sementara", "Paling banyak menang", "Si Lob", "2 menang", "Raja mabar"} {
		if !strings.Contains(b, want) {
			t.Errorf("Ringkasan card: missing %q", want)
		}
	}
	if n := count(`SELECT count(*) FROM award_results WHERE round_id = $1`, roundID); n != 1 {
		t.Errorf("the play day's winner should be fixed once, got %d", n)
	}
	if n := count(`SELECT count(*) FROM award_results WHERE target = $1`, period.ID); n != 0 {
		t.Errorf("a running season's award shouldn't be fixed")
	}
	m := menu(owner)
	for _, want := range []string{"Buat penghargaan", "Setiap musim", "Setiap mabar", "<strong>Si Lob</strong>", "Voting"} {
		if !strings.Contains(m, want) {
			t.Errorf("menu page: missing %q", want)
		}
	}
	if p := do(owner, "GET", app.handlePeriodDetail, nil, nil, "").Body.String(); !strings.Contains(p, "/penghargaan?season="+period.ID) {
		t.Errorf("the season page should link to Penghargaan")
	}

	// Posters only once fixed: the play day's is, the running season's isn't.
	if w := poster(winsID, "?season="+period.ID); w.Code != http.StatusNotFound {
		t.Errorf("poster of a live season award: %d", w.Code)
	}
	if w := poster(kingID, ""); w.Code != http.StatusNotFound {
		t.Errorf("mabar poster without a play day: %d", w.Code)
	}
	if w := poster(kingID, "?day="+roundID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Raja mabar") ||
		!strings.Contains(w.Body.String(), `<span class="pw-name">Si Lob</span>`) || !strings.Contains(w.Body.String(), "club-raja-mabar-musim-1-") {
		t.Errorf("mabar poster: %d", w.Code)
	}
	if !strings.Contains(menu(nil), "/penghargaan/"+kingID+"/poster?day="+roundID) {
		t.Errorf("a fixed play day should link to its poster")
	}
	// The player page shows fixed wins only.
	if p := player("Si Lob"); !strings.Contains(p, "playerbadges") || !strings.Contains(p, "Raja mabar") || !strings.Contains(p, "1 mabar") || strings.Contains(p, "Paling banyak menang") {
		t.Errorf("Si Lob's page should show Raja mabar (fixed) but not the live season award")
	}
	if p := player("Bahlul"); strings.Contains(p, "playerbadges") {
		t.Errorf("Bahlul won nothing")
	}

	// The season ends: the first load fixes the season award.
	if _, err := s.pool.Exec(ctx, `UPDATE periods SET ends_on = $2 WHERE id = $1`, period.ID, today().AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if b := board(nil); !strings.Contains(b, "Final") || !strings.Contains(b, "Si Lob") {
		t.Errorf("after the season ends the card should be final with Si Lob")
	}
	if n := count(`SELECT count(*) FROM award_results WHERE target = $1`, period.ID); n != 1 {
		t.Fatalf("season winners stored %d times", n)
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE entity = 'award' AND action = 'fix'`); n != 2 {
		t.Errorf("fixes in the audit log = %d, want 2 (play day, season)", n)
	}
	if w := poster(winsID, "?season="+period.ID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Paling banyak menang") ||
		!strings.Contains(w.Body.String(), "2 menang") || !strings.Contains(w.Body.String(), "pw-runners") {
		t.Errorf("season poster: %d", w.Code)
	}
	if a := do(nil, "GET", app.handleSeasonAward, nil, map[string]string{"aid": winsID}, "?season="+period.ID).Body.String(); !strings.Contains(a, "/poster?season="+period.ID) {
		t.Errorf("a fixed season award should link to its poster")
	}
	if p := player("Si Lob"); !strings.Contains(p, "Paling banyak menang") || !strings.Contains(p, "2 menang") {
		t.Errorf("Si Lob's page should show the fixed season award")
	}

	// A late score doesn't change fixed winners, until an admin recounts.
	for range 3 {
		if _, err := s.pool.Exec(ctx, `INSERT INTO point_awards (period_id, participant_id, round_id, points, kind) VALUES ($1, $2, $3, 42, 'score')`,
			period.ID, id["Jacque Oui"], roundID); err != nil {
			t.Fatal(err)
		}
	}
	award := func() string {
		return do(nil, "GET", app.handleSeasonAward, nil, map[string]string{"aid": winsID}, "?season="+period.ID).Body.String()
	}
	if a := award(); !strings.Contains(a, "<strong>Si Lob</strong>") || !strings.Contains(a, "Final") {
		t.Errorf("fixed winners changed after a late score")
	}
	rc := url.Values{"form_token": {newToken()}, "season": {period.ID}}
	if w := do(jacque, "POST", app.handleRecountSeasonAward, rc, map[string]string{"aid": winsID}, ""); w.Code == http.StatusSeeOther {
		t.Errorf("a member recounted")
	}
	if w := do(owner, "POST", app.handleRecountSeasonAward, rc, map[string]string{"aid": winsID}, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("recount: %d", w.Code)
	}
	if a := award(); !strings.Contains(a, "<strong>Jacque Oui</strong>") || !strings.Contains(a, "4 menang") {
		t.Errorf("after the recount Jacque (1 match + 3 full scores) should lead")
	}

	// Editing clears the stored winners; they're counted again with the new rule.
	edit := url.Values{"name": {"Paling sedikit kalah"}, "scope": {"season"}, "metric": {"losses"}, "dir": {"least"}, "min_plays": {"2"}, "tb1": {"-plays"}}
	if w := do(owner, "POST", app.handleEditSeasonAward, edit, map[string]string{"aid": winsID}, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("edit: %d", w.Code)
	}
	if n := count(`SELECT count(*) FROM award_results WHERE award_id = $1`, winsID); n != 0 {
		t.Errorf("editing should clear the stored winners, %d left", n)
	}
	if a := award(); !strings.Contains(a, "Paling sedikit kalah") || !strings.Contains(a, "<strong>Jacque Oui</strong>") {
		t.Errorf("after the edit Jacque (0 losses, 4 plays) should lead the least-losses award")
	}

	// The end date moves later: the season runs again and its winners are dropped.
	if _, err := s.pool.Exec(ctx, `UPDATE periods SET ends_on = $2 WHERE id = $1`, period.ID, today().AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if a := award(); !strings.Contains(a, "Sementara") {
		t.Errorf("a running season should be live again")
	}
	if n := count(`SELECT count(*) FROM award_results WHERE target = $1`, period.ID); n != 0 {
		t.Errorf("stored season winners should be dropped while the season runs again")
	}
	rc["form_token"] = []string{newToken()}
	if w := do(owner, "POST", app.handleRecountSeasonAward, rc, map[string]string{"aid": winsID}, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("recounting a running season: %d", w.Code)
	}

	// Delete: the award and its winners go.
	if w := do(owner, "POST", app.handleDeleteSeasonAward, url.Values{}, map[string]string{"aid": winsID}, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d", w.Code)
	}
	if n := count(`SELECT count(*) FROM awards WHERE id = $1`, winsID); n != 0 {
		t.Errorf("award not deleted")
	}
	if w := do(nil, "GET", app.handleSeasonAward, nil, map[string]string{"aid": winsID}, ""); w.Code != http.StatusNotFound {
		t.Errorf("a deleted award's page: %d", w.Code)
	}
}
