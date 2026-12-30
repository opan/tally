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
	// check compares the podium (places 1 to 3); full compares every place
	// kept (RFC-015).
	compare := func(name string, a *SeasonAward, round string, want []row, podium bool) {
		t.Helper()
		var got []row
		for _, e := range countAward(a, d, round) {
			if podium && e.Place > maxPodiumPlace {
				break
			}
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
	check := func(name string, a *SeasonAward, round string, want []row) {
		t.Helper()
		compare(name, a, round, want, true)
	}
	full := func(name string, a *SeasonAward, round string, want []row) {
		t.Helper()
		compare(name, a, round, want, false)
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
	// Places go on past three, for the breakdown (RFC-015).
	full("wins", &SeasonAward{Metric: "wins", Most: true, TieBreaks: tb("-plays")}, "",
		[]row{{1, "Si Lob"}, {2, "Prabski"}, {3, "Jacque Oui"}, {4, "Bahlul"}, {5, "Mas Gembul"}})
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

// TestAwardDayKinds checks that awards only count the day types they pick
// (RFC-012), and that one chosen play day counts whatever its type.
func TestAwardDayKinds(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 10, n, 0, 0, 0, 0, time.UTC) }
	p := func(who, round string, res int8) awardPlay {
		return awardPlay{Player: who, Round: round, Result: res, Points: 42, Side: ""}
	}
	d := &seasonAwardData{
		Names:     map[string]string{"a": "Jacque Oui", "b": "Prabski", "e": "Si Lob"},
		RoundDate: map[string]time.Time{"r1": day(4), "r2": day(11)},
		RoundKind: map[string]string{"r1": DayMabar, "r2": "sparing"},
		// Jacque wins twice on the mabar; Si Lob three times at the sparing.
		Plays:   []awardPlay{p("a", "r1", resWin), p("a", "r1", resWin), p("b", "r1", resWin), p("e", "r2", resWin), p("e", "r2", resWin), p("e", "r2", resWin)},
		Present: []awardPresence{{Player: "e", Round: "r2"}, {Player: "b", Round: "r1"}},
	}
	top := func(a *SeasonAward, round string) string {
		r := countAward(a, d, round)
		if len(r) == 0 {
			return ""
		}
		return d.Names[r[0].PlayerID]
	}
	mabar := &SeasonAward{Metric: "wins", Most: true}
	if got := top(mabar, ""); got != "Jacque Oui" {
		t.Errorf("default (Mabar only): winner %q, want Jacque Oui (the sparing doesn't count)", got)
	}
	both := &SeasonAward{Metric: "wins", Most: true, DayKinds: []string{DayMabar, "sparing"}}
	if got := top(both, ""); got != "Si Lob" {
		t.Errorf("Mabar and Sparing: winner %q, want Si Lob", got)
	}
	sparing := &SeasonAward{Metric: "days", Most: true, DayKinds: []string{"sparing"}}
	if r := countAward(sparing, d, ""); len(r) != 1 || d.Names[r[0].PlayerID] != "Si Lob" {
		t.Errorf("Sparing only, days present: %v", r)
	}

	// Play-day awards: every play day means the chosen types; one chosen day counts anyway.
	p1 := &Period{ID: "p", EndsOn: day(31)}
	rounds := []AwardRound{{ID: "r2", On: day(11), Kind: "sparing"}, {ID: "r1", On: day(4), Kind: DayMabar}}
	ids := func(awards ...SeasonAward) []string {
		var out []string
		for _, t := range awardTargets(p1, rounds, awards) {
			out = append(out, t.ID)
		}
		return out
	}
	if got := ids(SeasonAward{ID: "k", Scope: ScopeDay, Metric: "wins"}); len(got) != 1 || got[0] != "r1" {
		t.Errorf("every play day, Mabar only: targets %v, want [r1]", got)
	}
	if got := ids(SeasonAward{ID: "k", Scope: ScopeDay, Metric: "wins", DayKinds: []string{DayMabar, "sparing"}}); len(got) != 2 {
		t.Errorf("every play day, both types: targets %v", got)
	}
	if got := ids(SeasonAward{ID: "k", Scope: ScopeDay, RoundID: "r2", Metric: "wins"}); len(got) != 1 || got[0] != "r2" {
		t.Errorf("the chosen sparing day should count: targets %v", got)
	}

	// The form's choice is checked and tidied.
	b := &Leaderboard{Template: "badminton_doubles"}
	for _, c := range []struct {
		kinds []string
		want  string
		after []string
	}{
		{nil, "", []string{DayMabar}},
		{[]string{}, "err.award_day_kinds", nil},
		{[]string{"turnamen"}, "err.award_day_kinds", nil},
		{[]string{"sparing", DayMabar, "sparing"}, "", []string{DayMabar, "sparing"}},
	} {
		a := SeasonAward{Name: "x", Scope: ScopeSeason, Metric: "wins", Most: true, DayKinds: c.kinds}
		if got := a.check(b); got != c.want {
			t.Errorf("kinds %v: check = %q, want %q", c.kinds, got, c.want)
		} else if got == "" && strings.Join(a.DayKinds, ",") != strings.Join(c.after, ",") {
			t.Errorf("kinds %v: tidied to %v, want %v", c.kinds, a.DayKinds, c.after)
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

	// RFC-014: admins get a stamped preview while it's live; viewers don't.
	awardPage := func(user *User, aid string) string {
		return do(user, "GET", app.handleSeasonAward, nil, map[string]string{"aid": aid}, "?season="+period.ID).Body.String()
	}
	preview := func(user *User, aid, query string) *httptest.ResponseRecorder {
		return do(user, "GET", app.handleSeasonAwardPoster, nil, map[string]string{"aid": aid}, query)
	}
	livePoster := "/penghargaan/" + winsID + "/poster?season=" + period.ID
	if a := awardPage(owner, winsID); !strings.Contains(a, livePoster) || !strings.Contains(a, "Pratinjau poster") {
		t.Errorf("an admin should see the preview button on a live season award")
	}
	if a := awardPage(nil, winsID); strings.Contains(a, livePoster) || strings.Contains(a, "Pratinjau poster") {
		t.Errorf("a viewer shouldn't see the preview button")
	}
	if a := awardPage(jacque, winsID); strings.Contains(a, "Pratinjau poster") {
		t.Errorf("a member shouldn't see the preview button")
	}
	pw := preview(owner, winsID, "?season="+period.ID)
	pb := pw.Body.String()
	for _, want := range []string{`class="pz-stamp"`, "Memimpin sementara", "Hasil sementara per " + formatDate("id", rd.PlayedOn),
		"club-paling-banyak-menang-musim-1-sementara.png", `<span class="pw-name">Si Lob</span>`, "Ini pratinjau"} {
		if pw.Code != http.StatusOK || !strings.Contains(pb, want) {
			t.Errorf("season preview (%d): missing %q", pw.Code, want)
		}
	}
	if w := preview(jacque, winsID, "?season="+period.ID); w.Code != http.StatusNotFound {
		t.Errorf("a member opened the preview: %d", w.Code)
	}
	if n := count(`SELECT count(*) FROM award_results WHERE target = $1`, period.ID); n != 0 {
		t.Errorf("a preview fixed the season's winners")
	}
	// A play day that isn't over yet: a preview icon for admins, the plain poster stays out.
	todayID, err := s.CreateRound(ctx, tl.ID, owner.ID, period.ID, today(), 1, all)
	if err != nil {
		t.Fatal(err)
	}
	todayRd, _ := s.RoundByID(ctx, tl.ID, todayID)
	if err := s.AddScore(ctx, tl.ID, owner.ID, todayRd, id["Bahlul"], "", 42, maxPlaysPerDay); err != nil {
		t.Fatal(err)
	}
	dayPreview := "/penghargaan/" + kingID + "/poster?day=" + todayID
	if a := awardPage(owner, kingID); !strings.Contains(a, `class="aw-poster preview" href="/t/club`+dayPreview+`"`) {
		t.Errorf("an admin should get a preview icon for today's play day")
	}
	if a := awardPage(nil, kingID); strings.Contains(a, dayPreview) {
		t.Errorf("a viewer shouldn't get a link to today's poster")
	}
	if w := preview(nil, kingID, "?day="+todayID); w.Code != http.StatusNotFound {
		t.Errorf("a viewer opened today's poster: %d", w.Code)
	}
	if w := preview(owner, kingID, "?day="+todayID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<span class="pw-name">Bahlul</span>`) ||
		!strings.Contains(w.Body.String(), "Hasil sementara per "+formatDate("id", today())) {
		t.Errorf("today's preview: %d", w.Code)
	}
	if w := preview(owner, kingID, "?day="+roundID); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "pz-stamp") {
		t.Errorf("a fixed play day's poster shouldn't be stamped: %d", w.Code)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM rounds WHERE id = $1`, todayID); err != nil {
		t.Fatal(err)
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

	// RFC-015: the breakdown. Points: Jacque, Si Lob, Prabski, then Bahlul and
	// Mas Gembul joint 4th. Ten places are stored; the poster keeps the podium.
	pts := url.Values{"name": {"Poin terbanyak"}, "scope": {"season"}, "metric": {"points"}, "dir": {"most"}, "tb1": {"-plays"}}
	w = do(owner, "POST", app.handleCreateSeasonAward, pts, nil, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("create points award: %d", w.Code)
	}
	ptsID := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/penghargaan/")
	a := awardPage(nil, ptsID)
	for _, want := range []string{"10 besar", `<th class="num">Poin</th><th class="num">Main</th>`,
		`<tr class="top4"><td class="rank">4</td><td class="nm">Bahlul</td>`, `<td class="nm">Mas Gembul</td>`} {
		if !strings.Contains(a, want) {
			t.Errorf("breakdown: missing %q", want)
		}
	}
	if strings.Contains(a, "ditetapkan sebelum rincian") {
		t.Errorf("a result fixed with ten places shouldn't ask for a recount")
	}
	if n := count(`SELECT count(*) FROM award_places WHERE award_id = $1 AND target = $2 AND place = 4`, ptsID, period.ID); n != 2 {
		t.Errorf("stored 4th places = %d, want 2", n)
	}
	if n := count(`SELECT top FROM award_results WHERE award_id = $1 AND target = $2`, ptsID, period.ID); n != maxAwardPlace {
		t.Errorf("stored top = %d", n)
	}
	if w := poster(ptsID, "?season="+period.ID); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Bahlul") || !strings.Contains(w.Body.String(), "Prabski") {
		t.Errorf("the poster should stop at 3rd place: %d", w.Code)
	}
	if m := menu(nil); strings.Contains(m, "Bahlul") {
		t.Errorf("the menu should show the podium only")
	}
	// Fixed before RFC-015: three places kept; admins are told to recount.
	if _, err := s.pool.Exec(ctx, `UPDATE award_results SET top = 3 WHERE award_id = $1`, ptsID); err != nil {
		t.Fatal(err)
	}
	if a := awardPage(owner, ptsID); !strings.Contains(a, "ditetapkan sebelum rincian 10 besar") {
		t.Errorf("an admin should be told to recount an old result")
	}
	if a := awardPage(nil, ptsID); strings.Contains(a, "ditetapkan sebelum rincian") {
		t.Errorf("a viewer shouldn't see the recount hint")
	}
	// One play day's breakdown.
	dayPage := func(aid, day string) *httptest.ResponseRecorder {
		return do(nil, "GET", app.handleSeasonAward, nil, map[string]string{"aid": aid}, "?day="+day)
	}
	if w := dayPage(kingID, roundID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "10 besar") ||
		!strings.Contains(w.Body.String(), dayMonth("id", rd.PlayedOn)+" &middot; Musim 1") || !strings.Contains(w.Body.String(), "/penghargaan/"+kingID+"/poster?day="+roundID) {
		t.Errorf("play day breakdown: %d", w.Code)
	}
	if !strings.Contains(awardPage(nil, kingID), `<a class="d" href="/t/club/penghargaan/`+kingID+`?day=`+roundID+`"`) {
		t.Errorf("the days list should link each play day")
	}
	for _, day := range []string{"nope", "00000000-0000-0000-0000-000000000000"} {
		if w := dayPage(kingID, day); w.Code != http.StatusNotFound {
			t.Errorf("unknown play day %q: %d", day, w.Code)
		}
	}
	if w := dayPage(ptsID, roundID); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "&larr; Tiap mabar") {
		t.Errorf("?day= on a season award should show the season: %d", w.Code)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM awards WHERE id = $1`, ptsID); err != nil {
		t.Fatal(err)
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

// TestDayKinds walks through RFC-012: an admin starts a Sparing day, the
// badge shows, a mabar award skips it, and changing a day's type after its
// winner was fixed clears that winner.
func TestDayKinds(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates(), guard: newSubmitGuard(time.Hour)}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	tl, err := s.CreateTally(ctx, owner.ID, Tally{Slug: "club", Name: "Badminton Sampai Pingsan", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddParticipants(ctx, tl.ID, owner.ID, []string{"Jacque Oui", "Si Lob"}); err != nil {
		t.Fatal(err)
	}
	players, _ := s.ListParticipants(ctx, tl.ID)
	id := map[string]string{}
	for _, p := range players {
		id[p.Name] = p.ID
	}
	start := today().AddDate(0, 0, -20)
	period, err := s.CreatePeriod(ctx, owner.ID, Period{TallyID: tl.ID, LeaderboardID: defaultBoard(t, s, tl.ID), Name: "Musim 1", StartsOn: start, EndsOn: start.AddDate(0, 3, 0), Scoring: DefaultContinuous})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method string, h http.HandlerFunc, form url.Values, path map[string]string, query string) *httptest.ResponseRecorder {
		body := strings.NewReader("")
		if form != nil {
			body = strings.NewReader(form.Encode())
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
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, owner))
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	startDay := func(on time.Time, kind string) (string, int) {
		w := do("POST", app.handleCreateRound, url.Values{"played_on": {on.Format(dateLayout)}, "kind": {kind}}, nil, "")
		return strings.TrimPrefix(w.Header().Get("Location"), "/t/club/rounds/"), w.Code
	}
	if _, code := startDay(start.AddDate(0, 0, 1), "turnamen"); code != http.StatusUnprocessableEntity {
		t.Errorf("unknown day type: %d", code)
	}
	mabarID, _ := startDay(start.AddDate(0, 0, 1), "")
	sparID, code := startDay(start.AddDate(0, 0, 8), "sparing")
	if code != http.StatusSeeOther {
		t.Fatalf("start sparing day: %d", code)
	}
	if rd, _ := s.RoundByID(ctx, tl.ID, sparID); rd.Kind != "sparing" {
		t.Fatalf("kind = %q", rd.Kind)
	}
	if rd, _ := s.RoundByID(ctx, tl.ID, mabarID); rd.Kind != DayMabar {
		t.Fatalf("default kind = %q", rd.Kind)
	}
	// Si Lob wins on the mabar day, Jacque twice at the sparing.
	for rid, who := range map[string][]string{mabarID: {"Si Lob"}, sparID: {"Jacque Oui", "Jacque Oui"}} {
		rd, _ := s.RoundByID(ctx, tl.ID, rid)
		for _, w := range who {
			if err := s.AddScore(ctx, tl.ID, owner.ID, rd, id[w], "", 42, maxPlaysPerDay); err != nil {
				t.Fatal(err)
			}
		}
	}
	if p := do("GET", app.handlePlay, nil, nil, "").Body.String(); !strings.Contains(p, `<span class="badge daykind">Sparing</span>`) {
		t.Errorf("the Main page should mark the sparing day")
	}
	if b := do("GET", app.handleTally, nil, nil, "?season="+period.ID).Body.String(); !strings.Contains(b, " · Sparing</option>") {
		t.Errorf("the board's day picker should mark the sparing day")
	}

	mk := func(form url.Values) string {
		t.Helper()
		w := do("POST", app.handleCreateSeasonAward, form, nil, "")
		if w.Code != http.StatusSeeOther {
			t.Fatalf("create %s: %d", form.Get("name"), w.Code)
		}
		return strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/penghargaan/")
	}
	if w := do("POST", app.handleCreateSeasonAward, url.Values{"name": {"x"}, "scope": {"season"}, "metric": {"wins"}, "day_kinds": {""}}, nil, ""); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "Pilih minimal satu jenis hari") {
		t.Errorf("no day type ticked: %d", w.Code)
	}
	wins := mk(url.Values{"name": {"Paling banyak menang"}, "scope": {"season"}, "metric": {"wins"}, "dir": {"most"}, "day_kinds": {"", "mabar"}})
	all := mk(url.Values{"name": {"Menang di semua hari"}, "scope": {"season"}, "metric": {"wins"}, "dir": {"most"}, "day_kinds": {"", "mabar", "sparing"}})
	king := mk(url.Values{"name": {"Raja mabar"}, "scope": {"day"}, "metric": {"wins"}, "dir": {"most"}, "day_kinds": {"", "mabar"}})

	award := func(aid string) string {
		return do("GET", app.handleSeasonAward, nil, map[string]string{"aid": aid}, "?season="+period.ID).Body.String()
	}
	if a := award(wins); !strings.Contains(a, "<strong>Si Lob</strong>") {
		t.Errorf("Mabar only: Si Lob should lead (Jacque's wins were at the sparing)")
	}
	if a := award(all); !strings.Contains(a, "<strong>Jacque Oui</strong>") || !strings.Contains(a, "hari: Mabar dan Sparing") {
		t.Errorf("both types: Jacque should lead, and the rule should say which days")
	}
	if a := award(king); strings.Count(a, `<a class="d"`) != 1 {
		t.Errorf("Raja mabar should only list the mabar day")
	}
	count := func(q string, args ...any) int {
		var n int
		if err := s.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM award_results WHERE award_id = $1`, king); n != 1 {
		t.Fatalf("the mabar day's winner should be fixed, got %d", n)
	}

	// The mabar day turns out to be a sparing: its fixed winner goes.
	if p := do("GET", app.handleRound, nil, map[string]string{"rid": mabarID}, "?tab=poin").Body.String(); !strings.Contains(p, `/rounds/`+mabarID+`/kind"`) {
		t.Errorf("the type should be editable on the Input poin tab too")
	}
	if w := do("POST", app.handleRoundKind, url.Values{"kind": {"sparing"}}, map[string]string{"rid": mabarID}, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("kind: %d", w.Code)
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE entity = 'round' AND entity_id = $1 AND action = 'update' AND after->>'kind' = 'sparing'`, mabarID); n != 1 {
		t.Errorf("the type change should be in the audit log, got %d", n)
	}
	if a := award(king); !strings.Contains(a, "Belum ada mabar") && strings.Count(a, `<span class="d">`) != 0 {
		t.Errorf("no mabar day left, so no Raja mabar")
	}
	if n := count(`SELECT count(*) FROM award_results WHERE award_id = $1`, king); n != 0 {
		t.Errorf("the stored winner of a day that's now a sparing should go, %d left", n)
	}
	if w := do("POST", app.handleRoundKind, url.Values{"kind": {"turnamen"}}, map[string]string{"rid": mabarID}, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown type: %d", w.Code)
	}
}

// TestAwardPlacesUpgrade: a database from before RFC-015 (places 1 to 3)
// takes ten places after the schema runs again.
func TestAwardPlacesUpgrade(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `ALTER TABLE award_places DROP CONSTRAINT award_places_place_check;
		ALTER TABLE award_places ADD CONSTRAINT award_places_place_check CHECK (place BETWEEN 1 AND 3)`); err != nil {
		t.Fatal(err)
	}
	for range 2 { // and again, once it's done
		if _, err := s.pool.Exec(ctx, schemaSQL); err != nil {
			t.Fatal(err)
		}
	}
	var def string
	if err := s.pool.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'award_places_place_check'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, "<= 10") {
		t.Errorf("constraint after upgrade: %s", def)
	}
}
