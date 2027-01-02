package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestParseQuota(t *testing.T) {
	for in, want := range map[string]string{
		"A 1, B 3, C 2": "A 1, B 3, C 2",
		"a1 ; b3; c2":   "A 1, B 3, C 2",
		"A:1, B:3":      "A 1, B 3",
		"":              "",
	} {
		q, err := parseQuota(in)
		if err != nil || quotaString(q) != want {
			t.Errorf("parseQuota(%q) = %q, %v; want %q", in, quotaString(q), err, want)
		}
	}
	for _, bad := range []string{"A", "A 0", "A 1, A 2", "A 1 2", "1", "A 11"} {
		if _, err := parseQuota(bad); err == nil {
			t.Errorf("parseQuota(%q) should fail", bad)
		}
	}
}

func TestParsePools(t *testing.T) {
	if p, ok := parsePools("Eropa, Asia", "Grup"); !ok || strings.Join(p, "|") != "Eropa|Asia" {
		t.Errorf("names: %v %v", p, ok)
	}
	if p, ok := parsePools("3", "Grup"); !ok || strings.Join(p, "|") != "Grup A|Grup B|Grup C" {
		t.Errorf("number: %v %v", p, ok)
	}
	if p, ok := parsePools("", "Grup"); !ok || len(p) != 1 {
		t.Errorf("empty: %v %v", p, ok)
	}
	for _, bad := range []string{"Eropa, eropa", "9", "0"} {
		if _, ok := parsePools(bad, "Grup"); ok {
			t.Errorf("parsePools(%q) should fail", bad)
		}
	}
}

func TestParsePlayerLines(t *testing.T) {
	in := "1. Jacque Oui, a\n2. Prabski ✅\n\n3.  Si Lob\tC\nMas Gembul - B\njacque oui, B\n10. Mbak Servis; C"
	got, key := parsePlayerLines(in, "B")
	want := []PlayerEntry{{"Jacque Oui", "A"}, {"Prabski", "B"}, {"Si Lob", "C"}, {"Mas Gembul", "B"}, {"Mbak Servis", "C"}}
	if key != "" || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v %q, want %v", got, key, want)
	}
	if _, key := parsePlayerLines(strings.Repeat("x", 41), ""); key == "" {
		t.Errorf("a long name should be refused")
	}
}

// quotaPlayers makes players for 8 teams of A 1, B 3, C 2.
func quotaPlayers(teams int, quota []QuotaLevel) []TPlayer {
	var ps []TPlayer
	for _, q := range quota {
		for i := range q.N * teams {
			ps = append(ps, TPlayer{ParticipantID: fmt.Sprintf("%s-%02d", q.Level, i), Level: q.Level})
		}
	}
	return ps
}

func TestDrawTeams(t *testing.T) {
	quota, _ := parseQuota("A 1, B 3, C 2")
	var teams []TTeam
	for i := range 8 {
		teams = append(teams, TTeam{ID: fmt.Sprint("t", i)})
	}
	players := quotaPlayers(8, quota)
	if p := checkQuota(quota, 8, players); len(p) != 0 {
		t.Fatalf("quota should fit: %v", p)
	}
	if p := checkQuota(quota, 8, players[1:]); len(p) != 1 || p[0] != (quotaProblem{"A", 7, 8}) {
		t.Errorf("one A short: %v", p)
	}
	if p := checkQuota(quota, 8, append(players, TPlayer{ParticipantID: "x", Level: "D"})); len(p) != 1 || p[0] != (quotaProblem{"D", 1, 0}) {
		t.Errorf("a level outside the quota: %v", p)
	}

	as := drawTeams(quota, teams, players, rand.New(rand.NewPCG(1, 2)))
	if len(as) != 48 {
		t.Fatalf("assigned %d, want 48", len(as))
	}
	level := map[string]string{}
	for _, p := range players {
		level[p.ParticipantID] = p.Level
	}
	per := map[string]map[string]int{}
	seen := map[string]bool{}
	for i, a := range as {
		if a.Order != i+1 || seen[a.ParticipantID] {
			t.Fatalf("step %d: order %d, seen %v", i, a.Order, seen[a.ParticipantID])
		}
		seen[a.ParticipantID] = true
		if per[a.TeamID] == nil {
			per[a.TeamID] = map[string]int{}
		}
		per[a.TeamID][level[a.ParticipantID]]++
	}
	for _, tm := range teams {
		if c := per[tm.ID]; c["A"] != 1 || c["B"] != 3 || c["C"] != 2 {
			t.Errorf("team %s: %v", tm.ID, c)
		}
	}
	// Level A is revealed first, then B, then C.
	if level[as[0].ParticipantID] != "A" || level[as[8].ParticipantID] != "B" || level[as[47].ParticipantID] != "C" {
		t.Errorf("reveal order isn't level by level")
	}
	// Another seed gives another draw; the same seed the same one.
	again := drawTeams(quota, teams, players, rand.New(rand.NewPCG(1, 2)))
	other := drawTeams(quota, teams, players, rand.New(rand.NewPCG(3, 4)))
	if fmt.Sprint(again) != fmt.Sprint(as) || fmt.Sprint(other) == fmt.Sprint(as) {
		t.Errorf("the draw should depend on the seed only")
	}
}

// TestTournamentSetup walks through PR 1: a team category for 48 players in
// 8 teams of A 1, B 3, C 2 in two pools, the draw, the reveal and fixing.
func TestTournamentSetup(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates(), guard: newSubmitGuard(time.Hour)}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	member, _ := s.CreateUser(ctx, "member", "x")
	tl, err := s.CreateTally(ctx, owner.ID, Tally{Slug: "cup", Name: "Badminton Sampai Pingsan", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddParticipants(ctx, tl.ID, owner.ID, []string{"Jacque Oui"}); err != nil {
		t.Fatal(err)
	}

	do := func(user *User, method string, h http.HandlerFunc, form url.Values, path map[string]string, target string) *httptest.ResponseRecorder {
		t.Helper()
		body := strings.NewReader("")
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		r := httptest.NewRequest(method, "/t/cup"+target, body)
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.SetPathValue("slug", "cup")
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
	idFrom := func(w *httptest.ResponseRecorder, prefix string) string {
		t.Helper()
		loc := w.Header().Get("Location")
		if w.Code != http.StatusSeeOther || !strings.HasPrefix(loc, prefix) {
			t.Fatalf("redirect: %d %q, want prefix %q; body %s", w.Code, loc, prefix, w.Body.String())
		}
		return strings.SplitN(strings.SplitN(strings.TrimPrefix(loc, prefix), "/", 2)[0], "?", 2)[0]
	}

	// The list: empty; members can't create.
	if w := do(nil, "GET", app.handleTournaments, nil, nil, "/turnamen"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Belum ada turnamen") {
		t.Errorf("empty list: %d", w.Code)
	}
	tf := url.Values{"name": {"Piala Beregu 2027"}, "starts_on": {"2027-01-17"}, "venue": {"GOR Sampai Pingsan"}, "form_token": {newToken()}}
	if w := do(member, "POST", app.handleCreateTournament, tf, nil, "/turnamen"); w.Code == http.StatusSeeOther {
		t.Fatalf("a member created a tournament")
	}
	if w := do(owner, "POST", app.handleCreateTournament, url.Values{"name": {"x"}, "starts_on": {"2027-01-17"}, "ends_on": {"2027-01-16"}}, nil, "/turnamen"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("end before start: %d", w.Code)
	}
	tid := idFrom(do(owner, "POST", app.handleCreateTournament, tf, nil, "/turnamen"), "/t/cup/turnamen/")
	tp := map[string]string{"tid": tid}

	// A team category: 6 players, 3 partai, quota A 1 B 3 C 2, pools Eropa and Asia.
	cf := url.Values{"name": {"Beregu"}, "format": {"beregu"}, "team_size": {"6"}, "partai": {"3"}, "quota": {"A 1, B 3, C 2"},
		"pools": {"Eropa, Asia"}, "advance": {"2"}, "all_partai": {"1"}, "form_token": {newToken()}}
	bad := url.Values{"name": {"x"}, "format": {"beregu"}, "team_size": {"6"}, "partai": {"3"}, "quota": {"A 1, B 3"}, "pools": {"2"}, "advance": {"2"}}
	if w := do(owner, "POST", app.handleCreateCategory, bad, tp, ""); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "sama dengan pemain per tim") {
		t.Errorf("a quota that doesn't add up: %d", w.Code)
	}
	cid := idFrom(do(owner, "POST", app.handleCreateCategory, cf, tp, ""), "/t/cup/turnamen/"+tid+"/k/")
	cp := map[string]string{"tid": tid, "cid": cid}
	cat, err := s.CategoryByID(ctx, tid, cid)
	if err != nil || cat.TeamSize != 6 || cat.Partai != 3 || cat.QuotaString() != "A 1, B 3, C 2" || strings.Join(cat.Pools, ",") != "Eropa,Asia" {
		t.Fatalf("category: %+v %v", cat, err)
	}

	// 48 players pasted as a sign-up list; Jacque Oui is already on the list.
	var lines []string
	lines = append(lines, "1. Jacque Oui, A")
	for i := 2; i <= 8; i++ {
		lines = append(lines, fmt.Sprintf("%d. Pemain A%d, A", i, i))
	}
	for i := 1; i <= 24; i++ {
		lines = append(lines, fmt.Sprintf("Pemain B%d ✅", i))
	}
	for i := 1; i <= 16; i++ {
		lines = append(lines, fmt.Sprintf("Pemain C%d, C", i))
	}
	add := url.Values{"names": {strings.Join(lines, "\n")}, "level": {"b"}}
	if w := do(owner, "POST", app.handleAddCategoryPlayers, add, cp, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("add players: %d %s", w.Code, w.Body.String())
	}
	var guests, jacque int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE membership = 'guest'), count(*) FILTER (WHERE display_name = 'Jacque Oui') FROM participants WHERE tally_id = $1`, tl.ID).Scan(&guests, &jacque); err != nil {
		t.Fatal(err)
	}
	if guests != 47 || jacque != 1 {
		t.Errorf("guests %d (want 47), Jacque rows %d (want 1)", guests, jacque)
	}

	setup := func() string { return do(owner, "GET", app.handleCategorySetup, nil, cp, "").Body.String() }
	if p := setup(); !strings.Contains(p, "Level A: 8 pemain, butuh 0") && !strings.Contains(p, "Jumlah tim") {
		t.Errorf("setup page")
	}
	// No teams yet: the draw refuses.
	if w := do(owner, "POST", app.handleDrawTeams, url.Values{"form_token": {newToken()}}, cp, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("draw without teams: %d", w.Code)
	}
	if w := do(owner, "POST", app.handleTeamCount, url.Values{"teams": {"8"}}, cp, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("team count: %d", w.Code)
	}
	if p := setup(); !strings.Contains(p, "Pas: 8 tim × A 1, B 3, C 2.") {
		t.Errorf("the quota should fit now")
	}
	// Viewers see who's in before the draw, no teams and no reveal.
	public := func(u *User) *httptest.ResponseRecorder { return do(u, "GET", app.handleTournament, nil, tp, "") }
	if b := public(nil).Body.String(); !strings.Contains(b, "Tim belum ditetapkan. 48 pemain terdaftar") || strings.Contains(b, "teamcard") {
		t.Errorf("public page before the draw")
	}
	if w := do(nil, "GET", app.handleDrawReveal, nil, cp, ""); w.Code != http.StatusNotFound {
		t.Errorf("reveal before a draw: %d", w.Code)
	}

	// The draw.
	if w := do(owner, "POST", app.handleDrawTeams, url.Values{"form_token": {newToken()}}, cp, ""); w.Code != http.StatusSeeOther ||
		!strings.HasSuffix(w.Header().Get("Location"), "/undi") {
		t.Fatalf("draw: %d %s", w.Code, w.Body.String())
	}
	cat, _ = s.CategoryByID(ctx, tid, cid)
	players, _ := s.CategoryPlayers(ctx, cat)
	teams, _ := s.CategoryTeams(ctx, cat, players)
	for _, tm := range teams {
		if tm.Levels() != "A B B B C C" {
			t.Errorf("team %d levels %q", tm.Position, tm.Levels())
		}
	}
	rv := do(owner, "GET", app.handleDrawReveal, nil, cp, "")
	if rv.Code != http.StatusOK || strings.Count(rv.Body.String(), `<li data-team=`) != 48 || !strings.Contains(rv.Body.String(), "/static/draw.js") {
		t.Errorf("reveal for the admin: %d", rv.Code)
	}
	if w := do(nil, "GET", app.handleDrawReveal, nil, cp, ""); w.Code != http.StatusNotFound {
		t.Errorf("a viewer saw the draw before it was fixed: %d", w.Code)
	}

	// Swap two B players of different teams; two of different levels can't.
	var b1, b2, a1 string
	for _, p := range players {
		switch {
		case p.Level == "A" && a1 == "":
			a1 = p.ParticipantID
		case p.Level == "B" && b1 == "":
			b1 = p.ParticipantID
		}
	}
	for _, p := range players {
		if p.Level == "B" && b2 == "" && p.TeamID != teamOf(players, b1) {
			b2 = p.ParticipantID
		}
	}
	if w := do(owner, "POST", app.handleSwapPlayers, url.Values{"a": {b1}, "b": {a1}}, cp, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("swap across levels: %d", w.Code)
	}
	if w := do(owner, "POST", app.handleSwapPlayers, url.Values{"a": {b1}, "b": {b2}}, cp, ""); w.Code != http.StatusSeeOther {
		t.Errorf("swap: %d", w.Code)
	}
	after, _ := s.CategoryPlayers(ctx, cat)
	if teamOf(after, b1) != teamOf(players, b2) || teamOf(after, b2) != teamOf(players, b1) {
		t.Errorf("the swap didn't swap")
	}

	// Names, pools and a captain, from the teams as they are after the swap.
	teams, _ = s.CategoryTeams(ctx, cat, after)
	tv := url.Values{}
	for i, tm := range teams {
		tv.Add("tid", tm.ID)
		tv.Set("name_"+tm.ID, []string{"Denmark", "England", "France", "Spain", "Indonesia", "China", "Korea", "Malaysia"}[i])
		tv.Set("pool_"+tm.ID, fmt.Sprint(i/4))
	}
	tv.Set("captain_"+teams[0].ID, teams[0].Players[0].ParticipantID)
	tv.Set("captain_"+teams[1].ID, teams[0].Players[1].ParticipantID) // not in that team: ignored
	if w := do(owner, "POST", app.handleSaveTeams, tv, cp, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("save teams: %d", w.Code)
	}
	teams, _ = s.CategoryTeams(ctx, cat, after)
	if teams[0].Name != "Denmark" || teams[7].Pool != 1 || teams[0].CaptainID == "" || teams[1].CaptainID != "" {
		t.Errorf("teams: %+v", teams[:2])
	}

	// Fix: the teams show for everyone, the reveal can be replayed, no redraw.
	if w := do(member, "POST", app.handleFixTeams, url.Values{"fix": {"1"}}, cp, ""); w.Code == http.StatusSeeOther {
		t.Errorf("a member fixed the teams")
	}
	if w := do(owner, "POST", app.handleFixTeams, url.Values{"fix": {"1"}}, cp, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("fix: %d %s", w.Code, w.Body.String())
	}
	b := public(nil).Body.String()
	for _, want := range []string{"Eropa", "Asia", "Denmark", "Malaysia", "Tim ditetapkan", `class="badge cap"`} {
		if !strings.Contains(b, want) {
			t.Errorf("public page after fixing: missing %q", want)
		}
	}
	if w := do(nil, "GET", app.handleDrawReveal, nil, cp, ""); w.Code != http.StatusOK {
		t.Errorf("replaying a fixed draw: %d", w.Code)
	}
	if w := do(owner, "POST", app.handleDrawTeams, url.Values{"form_token": {newToken()}}, cp, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a redraw after fixing: %d", w.Code)
	}
	if w := do(owner, "POST", app.handleEditCategory, url.Values{"name": {"Beregu"}, "format": {"beregu"}, "team_size": {"6"}, "partai": {"3"},
		"quota": {"A 2, B 2, C 2"}, "pools": {"Eropa, Asia"}, "advance": {"2"}}, cp, ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("changing the quota after fixing: %d", w.Code)
	}
	// A player in a tournament can't be deleted.
	if err := s.DeleteParticipant(ctx, tl.ID, owner.ID, a1); !errors.Is(err, ErrInUse) {
		t.Errorf("deleting a tournament player: %v", err)
	}
	// Open again, then the audit log has the whole story.
	if w := do(owner, "POST", app.handleFixTeams, url.Values{"fix": {"0"}}, cp, ""); w.Code != http.StatusSeeOther {
		t.Errorf("unfix: %d", w.Code)
	}
	var actions string
	if err := s.pool.QueryRow(ctx, `SELECT string_agg(action, ',' ORDER BY id) FROM audit_log WHERE entity = 'tournament_category'`).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != "create,add_players,team_count,draw,swap,save_teams,fix_teams,unfix_teams" {
		t.Errorf("audit: %s", actions)
	}

	// The menu has Turnamen; a tally with no season opens the tournaments.
	if b := public(owner).Body.String(); !strings.Contains(b, `href="/t/cup/turnamen"`) {
		t.Errorf("the admin menu should link Turnamen")
	}
	if w := do(nil, "GET", app.handleTally, nil, nil, ""); w.Code != http.StatusFound || w.Header().Get("Location") != "/t/cup/turnamen" {
		t.Errorf("tournament-only home: %d %q", w.Code, w.Header().Get("Location"))
	}

	// A private tally hides the tournament from visitors.
	if _, err := s.pool.Exec(ctx, `UPDATE tallies SET visibility = 'private' WHERE id = $1`, tl.ID); err != nil {
		t.Fatal(err)
	}
	if w := public(nil); w.Code != http.StatusNotFound {
		t.Errorf("a private tally's tournament: %d", w.Code)
	}
}

func teamOf(ps []TPlayer, id string) string {
	for _, p := range ps {
		if p.ParticipantID == id {
			return p.TeamID
		}
	}
	return ""
}
