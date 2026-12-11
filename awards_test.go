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
// wins from matches and full-score plays, tie-breaks, joint places, the win
// rate's minimum plays, pairs and the best day.
func TestCountAwards(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 10, n, 0, 0, 0, 0, time.UTC) }
	d := &seasonAwardData{
		Names:  map[string]string{"a": "Jacque Oui", "b": "Prabski", "c": "Bahlul", "d": "Mas Gembul", "e": "Si Lob"},
		Points: map[string]int{"a": 120, "b": 100, "c": 100, "d": 150, "e": 42},
		Plays: []awardPlay{
			{Player: "a", Win: true}, {Player: "a", Win: true}, {Player: "a", Win: true},
			{Player: "b", Win: true}, {Player: "b", Win: true}, {Player: "b", Win: true}, {Player: "b"},
			{Player: "c", Win: true}, {Player: "c", Win: true}, {Player: "c", Win: true}, {Player: "c"},
			{Player: "d", Win: true}, {Player: "d"}, {Player: "d"}, {Player: "d"}, {Player: "d"}, {Player: "d"},
			{Player: "e", Win: true},
		},
		Present: map[string]map[string]bool{
			"a": {"r1": true, "r2": true}, "b": {"r1": true, "r2": true}, "c": {"r1": true}, "d": {"r1": true, "r2": true}, "e": {"r2": true},
		},
		DayPoints: map[string]map[string]int{
			"a": {"r1": 80, "r2": 40}, "b": {"r1": 50, "r2": 50}, "d": {"r1": 70, "r2": 80}, "e": {"r2": 80},
		},
		RoundDate: map[string]time.Time{"r1": day(4), "r2": day(11)},
		Pairs: []awardPairPlay{
			{A: "a", B: "b", Win: true, Points: 42}, {A: "b", B: "a", Win: true, Points: 42},
			{A: "c", B: "d", Win: true, Points: 42}, {A: "c", B: "d", Win: true, Points: 42}, {A: "c", B: "d", Points: 30},
			{A: "e", B: "a", Points: 20},
		},
	}
	type row struct {
		place int
		who   string
	}
	check := func(key string, want []row) {
		t.Helper()
		def, _ := awardDefByKey(key)
		got := countAward(def, d)
		var g []row
		for _, e := range got {
			who := d.Names[e.PlayerID]
			if e.PartnerID != "" {
				who += " & " + d.Names[e.PartnerID]
			}
			g = append(g, row{e.Place, who})
		}
		if len(g) != len(want) {
			t.Fatalf("%s: got %v, want %v", key, g, want)
		}
		for i := range g {
			if g[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", key, g, want)
			}
		}
	}
	// 3 wins each for Jacque (3 plays), Prabski and Bahlul (4 plays, same
	// points): fewer plays puts Jacque first; the other two share second.
	check(AwardMostWins, []row{{1, "Jacque Oui"}, {2, "Bahlul"}, {2, "Prabski"}})
	// 2 days: Mas Gembul has the most plays, then Prabski and Jacque by plays.
	check(AwardMostPresent, []row{{1, "Mas Gembul"}, {2, "Prabski"}, {3, "Jacque Oui"}})
	check(AwardMostPlayed, []row{{1, "Mas Gembul"}, {2, "Bahlul"}, {2, "Prabski"}})
	// The busiest played 6, so 3 plays are needed: Si Lob's 1 of 1 doesn't count.
	check(AwardBestRate, []row{{1, "Jacque Oui"}, {2, "Bahlul"}, {2, "Prabski"}})
	// Jacque & Prabski won 2 of 2; Bahlul & Mas Gembul 2 of 3: fewer together wins.
	check(AwardBestPair, []row{{1, "Jacque Oui & Prabski"}, {2, "Bahlul & Mas Gembul"}})
	// 80 for Jacque, Mas Gembul and Si Lob: season points, then the earlier day.
	check(AwardBestDay, []row{{1, "Mas Gembul"}, {2, "Jacque Oui"}, {3, "Si Lob"}})

	def, _ := awardDefByKey(AwardMostWins)
	e := countAward(def, d)
	if j := tieBreak(e[0].Keys, e[1].Keys); j != 1 {
		t.Errorf("Jacque over Bahlul should be the first tie-break, got %d", j)
	}
	if j := tieBreak(e[1].Keys, e[2].Keys); j != 0 {
		t.Errorf("a joint place has no tie-break, got %d", j)
	}

	counter := &Leaderboard{Template: "counter"}
	if got := len(boardAwards(counter)); got != 2 {
		t.Errorf("a counter board should only offer the present and best-day awards, got %d", got)
	}
	singles := &Leaderboard{Template: "badminton_singles"}
	for _, a := range boardAwards(singles) {
		if a.Key == AwardBestPair {
			t.Errorf("singles shouldn't offer the best pair")
		}
	}
}

// TestSeasonAwards walks Penghargaan through a season: off by default, turned
// on, counted live, fixed when the season ends, recounted, and back to live
// when the end date moves later.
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
	// Si Lob: two points-only plays at the full 42, one at 41 (not a win).
	for _, n := range []int{42, 42, 41} {
		if err := s.AddScore(ctx, tl.ID, owner.ID, rd, id["Si Lob"], "", n, maxPlaysPerDay); err != nil {
			t.Fatal(err)
		}
	}

	do := func(user *User, method string, h http.HandlerFunc, form url.Values, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/t/club"+query, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.SetPathValue("slug", "club")
		r.SetPathValue("id", period.ID)
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	board := func(user *User) string {
		return do(user, "GET", app.handleTally, nil, "?season="+period.ID).Body.String()
	}

	// Off by default: visitors see nothing, admins a pointer to the settings.
	if b := board(nil); strings.Contains(b, `id="penghargaan"`) {
		t.Errorf("a visitor shouldn't see Penghargaan before an admin turns awards on")
	}
	if b := board(owner); !strings.Contains(b, "Belum ada penghargaan") || !strings.Contains(b, "/periods/"+period.ID+"/awards") {
		t.Errorf("an admin should see the empty card with Atur penghargaan")
	}

	// Members can't change the settings; admins can, and unknown keys are dropped.
	save := url.Values{"award": {AwardMostWins, AwardBestPair, "most_smashes"}}
	if w := do(jacque, "POST", app.handleSaveAwards, save, ""); w.Code == http.StatusSeeOther {
		t.Errorf("a member saved the award settings")
	}
	if w := do(owner, "POST", app.handleSaveAwards, save, ""); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=season_awards_saved") {
		t.Fatalf("saving the settings: %d %s", w.Code, w.Header().Get("Location"))
	}
	form := do(owner, "GET", app.handleAwardsForm, nil, "").Body.String()
	if !strings.Contains(form, `value="most_wins" checked`) || !strings.Contains(form, `value="best_pair" checked`) || strings.Contains(form, `value="most_present" checked`) {
		t.Errorf("the settings form should show most wins and best pair ticked")
	}

	// Live while the season runs: Si Lob's two 42s beat one match win.
	b := board(nil)
	for _, want := range []string{"Sementara", "Paling banyak menang", "<strong>Si Lob</strong>", "2 menang", "Pasangan terbaik", "Jacque Oui &amp; Prabski"} {
		if !strings.Contains(b, want) {
			t.Errorf("live card: missing %q", want)
		}
	}
	if strings.Contains(b, "Paling rajin") {
		t.Errorf("an award that's off shouldn't show")
	}

	// The season ends: the first page load fixes the winners.
	if _, err := s.pool.Exec(ctx, `UPDATE periods SET ends_on = $2 WHERE id = $1`, period.ID, today().AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if b := board(nil); !strings.Contains(b, "Final") || !strings.Contains(b, "<strong>Si Lob</strong>") {
		t.Errorf("after the season ends the card should be final with Si Lob")
	}
	var places int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM season_award_places WHERE period_id = $1`, period.ID).Scan(&places)
	if places == 0 {
		t.Fatal("no winners stored at the season's end")
	}
	var fixes int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'season_awards' AND action = 'fix'`).Scan(&fixes)
	if fixes != 1 {
		t.Errorf("fixing should be in the audit log once, got %d", fixes)
	}

	// A late score doesn't change fixed winners, until an admin recounts.
	for range 3 {
		if _, err := s.pool.Exec(ctx, `INSERT INTO point_awards (period_id, participant_id, round_id, points, kind) VALUES ($1, $2, $3, 42, 'score')`,
			period.ID, id["Jacque Oui"], roundID); err != nil {
			t.Fatal(err)
		}
	}
	if b := board(nil); !strings.Contains(b, "<strong>Si Lob</strong>") {
		t.Errorf("fixed winners changed after a late score")
	}
	if w := do(owner, "POST", app.handleRecountAwards, url.Values{"form_token": {newToken()}}, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("recount: %d", w.Code)
	}
	if b := board(nil); !strings.Contains(b, "<strong>Jacque Oui</strong>") || !strings.Contains(b, "4 menang") {
		t.Errorf("after the recount Jacque (1 match + 3 full scores) should lead")
	}

	// The end date moves later: the season runs again and the winners are dropped.
	if _, err := s.pool.Exec(ctx, `UPDATE periods SET ends_on = $2 WHERE id = $1`, period.ID, today().AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if b := board(nil); !strings.Contains(b, "Sementara") {
		t.Errorf("a running season should show the live card again")
	}
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM season_award_places WHERE period_id = $1`, period.ID).Scan(&places)
	if places != 0 {
		t.Errorf("stored winners should be dropped while the season runs again")
	}
	if w := do(owner, "POST", app.handleRecountAwards, url.Values{"form_token": {newToken()}}, ""); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "belum selesai") {
		t.Errorf("recounting a running season: %d", w.Code)
	}

	// An archived season's settings are read-only.
	if err := s.SetPeriodArchived(ctx, tl.ID, owner.ID, period.ID, true); err != nil {
		t.Fatal(err)
	}
	do(owner, "POST", app.handleSaveAwards, url.Values{"award": {AwardMostPresent}}, "")
	var on int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM season_awards_on WHERE period_id = $1`, period.ID).Scan(&on)
	if on != 2 {
		t.Errorf("an archived season's awards changed: %d on", on)
	}
}
