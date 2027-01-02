package main

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Turnamen internal (RFC-009), PR 1: the list, the tournament and category
// forms, players and teams, the team draw with its live reveal, and the
// public page's Tim tab.

const tabTournaments = "turnamen"

// ---- Loading ----------------------------------------------------------------

func (a *App) loadTournament(w http.ResponseWriter, r *http.Request, tc tallyCtx) (*Tournament, bool) {
	t, err := a.store.TournamentByID(r.Context(), tc.Tally.ID, r.PathValue("tid"))
	if isNotFound(err) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		internalError(w, "load tournament", err)
		return nil, false
	}
	return t, true
}

func (a *App) loadCategory(w http.ResponseWriter, r *http.Request, t *Tournament) (*TCategory, bool) {
	c, err := a.store.CategoryByID(r.Context(), t.ID, r.PathValue("cid"))
	if isNotFound(err) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		internalError(w, "load category", err)
		return nil, false
	}
	return c, true
}

func tournamentPath(tc tallyCtx, t *Tournament, sub string) string {
	return tallyPath(tc.Tally, "/turnamen/"+t.ID+sub)
}

func categoryPath(tc tallyCtx, t *Tournament, c *TCategory, sub string) string {
	return tournamentPath(tc, t, "/k/"+c.ID+sub)
}

// newRand is a draw's random source, seeded from the OS.
func newRand() *rand.Rand {
	var b [16]byte
	_, _ = crand.Read(b[:])
	return rand.New(rand.NewPCG(binary.LittleEndian.Uint64(b[:8]), binary.LittleEndian.Uint64(b[8:])))
}

// ---- The list ---------------------------------------------------------------

type tournamentsVM struct {
	tallyCtx
	List []Tournament
}

func (a *App) handleTournaments(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, tabTournaments)
	if !ok {
		return
	}
	list, err := a.store.ListTournaments(r.Context(), tc.Tally.ID)
	if err != nil {
		internalError(w, "list tournaments", err)
		return
	}
	a.render(w, r, "turnamen", tournamentsVM{tallyCtx: tc, List: list})
}

// ---- The tournament form ----------------------------------------------------

type tournamentFormVM struct {
	tallyCtx
	T       Tournament
	Editing bool
	Action  string
	Cancel  string
}

func (a *App) handleNewTournament(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	d := today()
	a.renderTournamentForm(w, r, tc, Tournament{StartsOn: d, EndsOn: d}, false, http.StatusOK)
}

func (a *App) renderTournamentForm(w http.ResponseWriter, r *http.Request, tc tallyCtx, t Tournament, editing bool, status int) {
	vm := tournamentFormVM{tallyCtx: tc, T: t, Editing: editing, Action: tallyPath(tc.Tally, "/turnamen"), Cancel: tallyPath(tc.Tally, "/turnamen")}
	if editing {
		vm.Action = tournamentPath(tc, &t, "/edit")
		vm.Cancel = tournamentPath(tc, &t, "")
	}
	a.renderStatus(w, r, "turnamen_form", vm, status)
}

// parseTournamentForm reads the form into t; it returns a locale key on a bad value.
func parseTournamentForm(r *http.Request, t *Tournament) string {
	t.Name = strings.Join(strings.Fields(r.PostFormValue("name")), " ")
	t.Venue = strings.Join(strings.Fields(r.PostFormValue("venue")), " ")
	t.Note = strings.TrimSpace(r.PostFormValue("note"))
	start, err1 := time.Parse(dateLayout, r.PostFormValue("starts_on"))
	end, err2 := time.Parse(dateLayout, r.PostFormValue("ends_on"))
	if err2 != nil || r.PostFormValue("ends_on") == "" {
		end, err2 = start, nil
	}
	t.StartsOn, t.EndsOn = start, end
	switch {
	case t.Name == "" || utf8.RuneCountInString(t.Name) > maxTournamentName:
		return "tour.err_name"
	case err1 != nil || err2 != nil:
		return "tour.err_date"
	case end.Before(start):
		return "tour.err_dates"
	case utf8.RuneCountInString(t.Venue) > maxTournamentVenue || utf8.RuneCountInString(t.Note) > maxTournamentNote:
		return "tour.err_long"
	}
	return ""
}

func (a *App) handleCreateTournament(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	t := Tournament{TallyID: tc.Tally.ID}
	if key := parseTournamentForm(r, &t); key != "" {
		tc.Err = tr(r, key)
		a.renderTournamentForm(w, r, tc, t, false, http.StatusUnprocessableEntity)
		return
	}
	done, ok := a.claimSubmit(w, r, tallyPath(tc.Tally, "/turnamen"))
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	if err := a.store.CreateTournament(r.Context(), u.ID, &t); err != nil {
		internalError(w, "create tournament", err)
		return
	}
	saved = true
	recordTournamentEvent(r.Context(), "created")
	redirectOK(w, r, tournamentPath(tc, &t, ""), "tournament_saved")
}

func (a *App) handleEditTournamentForm(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	a.renderTournamentForm(w, r, tc, *t, true, http.StatusOK)
}

func (a *App) handleEditTournament(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if key := parseTournamentForm(r, t); key != "" {
		tc.Err = tr(r, key)
		a.renderTournamentForm(w, r, tc, *t, true, http.StatusUnprocessableEntity)
		return
	}
	if err := a.store.UpdateTournament(r.Context(), u.ID, t); err != nil {
		internalError(w, "update tournament", err)
		return
	}
	redirectOK(w, r, tournamentPath(tc, t, ""), "tournament_saved")
}

func (a *App) handleDeleteTournament(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	err := a.store.DeleteTournament(r.Context(), u.ID, t)
	if errors.Is(err, ErrNotSetup) {
		a.tournamentError(w, r, tc, t, nil, "tour.err_started")
		return
	}
	if err != nil && !isNotFound(err) {
		internalError(w, "delete tournament", err)
		return
	}
	redirectOK(w, r, tallyPath(tc.Tally, "/turnamen"), "tournament_deleted")
}

// ---- The category form ------------------------------------------------------

type categoryFormVM struct {
	tallyCtx
	T       *Tournament
	C       TCategory
	Pools   string
	Quota   string
	Editing bool
	Action  string
	Cancel  string
}

func (a *App) renderCategoryForm(w http.ResponseWriter, r *http.Request, tc tallyCtx, t *Tournament, c TCategory, pools, quota string, editing bool, status int) {
	vm := categoryFormVM{tallyCtx: tc, T: t, C: c, Pools: pools, Quota: quota, Editing: editing,
		Action: tournamentPath(tc, t, "/k"), Cancel: tournamentPath(tc, t, "")}
	if editing {
		vm.Action = categoryPath(tc, t, &c, "/edit")
		vm.Cancel = categoryPath(tc, t, &c, "/atur")
	}
	a.renderStatus(w, r, "turnamen_kategori", vm, status)
}

func (a *App) handleNewCategory(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c := TCategory{TeamSize: 2, Partai: 1, Advance: 2, AllPartai: true}
	if r.URL.Query().Get("format") == "beregu" {
		c.TeamSize, c.Partai = 6, 3
	}
	a.renderCategoryForm(w, r, tc, t, c, "2", "", false, http.StatusOK)
}

// parseCategoryForm reads the form into c; it returns a locale key on a bad value.
func parseCategoryForm(r *http.Request, c *TCategory) string {
	c.Name = strings.Join(strings.Fields(r.PostFormValue("name")), " ")
	c.Kind = r.PostFormValue("kind")
	c.AllPartai = r.PostFormValue("all_partai") != ""
	c.Advance, _ = strconv.Atoi(r.PostFormValue("advance"))
	if r.PostFormValue("format") == "beregu" {
		c.TeamSize, _ = strconv.Atoi(r.PostFormValue("team_size"))
		c.Partai, _ = strconv.Atoi(r.PostFormValue("partai"))
	} else {
		c.TeamSize, c.Partai = 2, 1
	}
	q, qerr := parseQuota(r.PostFormValue("quota"))
	c.Quota = q
	pools, pok := parsePools(r.PostFormValue("pools"), tr(r, "tour.pool_prefix"))
	c.Pools = pools
	switch {
	case c.Name == "" || utf8.RuneCountInString(c.Name) > maxCategoryName:
		return "tour.err_cat_name"
	case c.TeamSize < 2 || c.TeamSize > maxTeamSize:
		return "tour.err_team_size"
	case c.Partai != 1 && c.Partai != 3 && c.Partai != 5:
		return "tour.err_partai"
	case c.Partai*2 > c.TeamSize && c.Partai > 1:
		return "tour.err_partai_size"
	case qerr != nil:
		return "tour.err_quota"
	case len(c.Quota) > 0 && c.QuotaTotal() != c.TeamSize:
		return "tour.err_quota_size"
	case !pok:
		return "tour.err_pools"
	case c.Advance < 1 || c.Advance > 4:
		return "tour.err_advance"
	case c.Kind != "" && c.Kind != "md" && c.Kind != "wd" && c.Kind != "xd" && c.Kind != "open":
		return "tour.err_kind"
	}
	return ""
}

func (a *App) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	c := TCategory{TournamentID: t.ID}
	if key := parseCategoryForm(r, &c); key != "" {
		tc.Err = tr(r, key)
		a.renderCategoryForm(w, r, tc, t, c, r.PostFormValue("pools"), r.PostFormValue("quota"), false, http.StatusUnprocessableEntity)
		return
	}
	done, ok := a.claimSubmit(w, r, tournamentPath(tc, t, ""))
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	err := a.store.CreateCategory(r.Context(), tc.Tally.ID, u.ID, &c)
	if errors.Is(err, ErrTooMany) {
		tc.Err = tr(r, "tour.err_too_many_cats", maxCategories)
		a.renderCategoryForm(w, r, tc, t, c, r.PostFormValue("pools"), r.PostFormValue("quota"), false, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "create category", err)
		return
	}
	saved = true
	redirectOK(w, r, categoryPath(tc, t, &c, "/atur"), "category_saved")
}

func (a *App) handleEditCategoryForm(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return
	}
	a.renderCategoryForm(w, r, tc, t, *c, strings.Join(c.Pools, ", "), c.QuotaString(), true, http.StatusOK)
}

func (a *App) handleEditCategory(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if key := parseCategoryForm(r, c); key != "" {
		tc.Err = tr(r, key)
		a.renderCategoryForm(w, r, tc, t, *c, r.PostFormValue("pools"), r.PostFormValue("quota"), true, http.StatusUnprocessableEntity)
		return
	}
	err := a.store.UpdateCategory(r.Context(), tc.Tally.ID, u.ID, c)
	if errors.Is(err, ErrTeamsFixed) || errors.Is(err, ErrNotSetup) {
		tc.Err = tr(r, "tour.err_fixed_settings")
		a.renderCategoryForm(w, r, tc, t, *c, r.PostFormValue("pools"), r.PostFormValue("quota"), true, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "update category", err)
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur"), "category_saved")
}

func (a *App) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return
	}
	err := a.store.DeleteCategory(r.Context(), tc.Tally.ID, u.ID, c)
	if errors.Is(err, ErrNotSetup) {
		a.tournamentError(w, r, tc, t, c, "tour.err_started")
		return
	}
	if err != nil && !isNotFound(err) {
		internalError(w, "delete category", err)
		return
	}
	redirectOK(w, r, tournamentPath(tc, t, ""), "category_deleted")
}

// ---- The public page --------------------------------------------------------

type tournamentVM struct {
	tallyCtx
	T        *Tournament
	Cats     []TCategory
	Cat      *TCategory
	Players  []TPlayer // not in a team yet (before the draw)
	Teams    []TTeam
	Pools    []poolTeams
	ShareURL string
}

// poolTeams is one pool's teams on the Tim tab.
type poolTeams struct {
	Name  string
	Teams []TTeam
}

// CatPath links a category on the public page.
func (v tournamentVM) CatPath(c TCategory) string {
	return withQuery(tournamentPath(v.tallyCtx, v.T, ""), "k="+c.ID)
}

// SetupPath links a category's admin page.
func (v tournamentVM) SetupPath(c *TCategory) string {
	return categoryPath(v.tallyCtx, v.T, c, "/atur")
}

func (a *App) handleTournament(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	a.renderTournament(w, r, tc, t, r.URL.Query().Get("k"), http.StatusOK)
}

func (a *App) renderTournament(w http.ResponseWriter, r *http.Request, tc tallyCtx, t *Tournament, catID string, status int) {
	ctx := r.Context()
	cats, err := a.store.ListCategories(ctx, t.ID)
	if err != nil {
		internalError(w, "list categories", err)
		return
	}
	vm := tournamentVM{tallyCtx: tc, T: t, Cats: cats}
	for i := range cats {
		if cats[i].ID == catID || (catID == "" && i == 0) {
			vm.Cat = &cats[i]
		}
	}
	if vm.Cat == nil && len(cats) > 0 {
		vm.Cat = &cats[0]
	}
	if c := vm.Cat; c != nil {
		players, err := a.store.CategoryPlayers(ctx, c)
		if err != nil {
			internalError(w, "category players", err)
			return
		}
		if c.Fixed() || tc.IsAdmin() {
			if vm.Teams, err = a.store.CategoryTeams(ctx, c, players); err != nil {
				internalError(w, "category teams", err)
				return
			}
			labelTeams(r, vm.Teams)
			for i, name := range c.Pools {
				pt := poolTeams{Name: name}
				for _, tm := range vm.Teams {
					if tm.Pool == i {
						pt.Teams = append(pt.Teams, tm)
					}
				}
				vm.Pools = append(vm.Pools, pt)
			}
		}
		if !c.Fixed() {
			vm.Players = players // the draw hasn't been fixed: everyone sees who's in, by level
		}
	}
	if tc.IsAdmin() {
		sub := ""
		if vm.Cat != nil {
			sub = "?k=" + vm.Cat.ID
		}
		vm.ShareURL = a.shareURL(r, tc, tournamentPath(tc, t, sub))
	}
	a.renderStatus(w, r, "turnamen_lihat", vm, status)
}

// tournamentError shows the tournament page with an error, for actions whose
// page is the tournament's.
func (a *App) tournamentError(w http.ResponseWriter, r *http.Request, tc tallyCtx, t *Tournament, c *TCategory, key string) {
	tc.Err = tr(r, key)
	id := ""
	if c != nil {
		id = c.ID
	}
	a.renderTournament(w, r, tc, t, id, http.StatusUnprocessableEntity)
}

// ---- The category's admin page (Atur) ---------------------------------------

type setupVM struct {
	tallyCtx
	T          *Tournament
	C          *TCategory
	Players    []TPlayer
	Teams      []TTeam
	Problems   []quotaProblem
	Unassigned int
	Full       bool // every team full and every player in a team: can be fixed
	Levels     []string
	Paste      string
	PasteLevel string
}

func (a *App) handleCategorySetup(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return
	}
	a.renderSetup(w, r, tc, t, c, setupVM{}, http.StatusOK)
}

func (a *App) renderSetup(w http.ResponseWriter, r *http.Request, tc tallyCtx, t *Tournament, c *TCategory, vm setupVM, status int) {
	ctx := r.Context()
	players, err := a.store.CategoryPlayers(ctx, c)
	if err != nil {
		internalError(w, "category players", err)
		return
	}
	teams, err := a.store.CategoryTeams(ctx, c, players)
	if err != nil {
		internalError(w, "category teams", err)
		return
	}
	labelTeams(r, teams)
	vm.tallyCtx, vm.T, vm.C, vm.Players, vm.Teams = tc, t, c, players, teams
	vm.Levels = c.QuotaLevels()
	if len(c.Quota) > 0 {
		vm.Problems = checkQuota(c.Quota, len(teams), players)
	}
	vm.Full = len(teams) >= 2
	for _, p := range players {
		if p.TeamID == "" {
			vm.Unassigned++
			vm.Full = false
		}
	}
	for _, tm := range teams {
		if len(tm.Players) != c.TeamSize {
			vm.Full = false
		}
	}
	a.renderStatus(w, r, "turnamen_atur", vm, status)
}

// setupAction is the common start of the Atur page's POSTs.
func (a *App) setupAction(w http.ResponseWriter, r *http.Request) (tallyCtx, *User, *Tournament, *TCategory, bool) {
	tc, u, ok := a.adminTally(w, r, tabTournaments)
	if !ok {
		return tc, nil, nil, nil, false
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return tc, nil, nil, nil, false
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return tc, nil, nil, nil, false
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return tc, nil, nil, nil, false
	}
	return tc, u, t, c, true
}

// setupErr re-renders the Atur page for a store error it knows, or writes a 500.
func (a *App) setupErr(w http.ResponseWriter, r *http.Request, tc tallyCtx, t *Tournament, c *TCategory, err error, vm setupVM) {
	key := ""
	switch {
	case errors.Is(err, ErrTeamsFixed):
		key = "tour.err_fixed"
	case errors.Is(err, ErrNotSetup):
		key = "tour.err_started"
	case errors.Is(err, ErrTeamsUneven):
		key = "tour.err_uneven"
	case errors.Is(err, ErrQuota):
		key = "tour.err_draw_quota"
	case errors.Is(err, ErrNoQuota):
		key = "tour.err_no_quota"
	case errors.Is(err, ErrSwapLevel):
		key = "tour.err_swap"
	case errors.Is(err, ErrTooMany):
		key = "tour.err_too_many"
	case isNotFound(err):
		key = "tour.err_gone"
	default:
		internalError(w, "tournament setup", err)
		return
	}
	tc.Err = tr(r, key)
	if cur, e := a.store.CategoryByID(r.Context(), t.ID, c.ID); e == nil {
		c = cur
	}
	a.renderSetup(w, r, tc, t, c, vm, http.StatusUnprocessableEntity)
}

// parsePlayerLines reads "Name, A" lines (also tab, semicolon or " - "
// between); a line without a level takes def. Numbering like "1." and
// marks like "✅" are dropped, so a pasted sign-up list works.
func parsePlayerLines(s, def string) ([]PlayerEntry, string) {
	var out []PlayerEntry
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r == '✅' || r == '✔' || r == '️' {
				return -1
			}
			return r
		}, line))
		if i := strings.IndexAny(line, ".)"); i > 0 && i <= 3 {
			if _, err := strconv.Atoi(line[:i]); err == nil {
				line = strings.TrimSpace(line[i+1:])
			}
		}
		if line == "" {
			continue
		}
		name, level := line, def
		for _, sep := range []string{"\t", ";", ",", " - "} {
			if i := strings.LastIndex(line, sep); i > 0 {
				name, level = line[:i], line[i+len(sep):]
				break
			}
		}
		name = strings.Join(strings.Fields(name), " ")
		level = cleanTLevel(level)
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > maxPlayerNameLen || utf8.RuneCountInString(level) > maxLevel {
			return nil, "tour.err_line"
		}
		if k := strings.ToLower(name); !seen[k] {
			seen[k] = true
			out = append(out, PlayerEntry{Name: name, Level: level})
		}
	}
	return out, ""
}

func (a *App) handleAddCategoryPlayers(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	vm := setupVM{Paste: r.PostFormValue("names"), PasteLevel: r.PostFormValue("level")}
	entries, key := parsePlayerLines(vm.Paste, cleanTLevel(vm.PasteLevel))
	if key == "" && len(entries) == 0 {
		key = "tour.err_no_names"
	}
	if key != "" {
		tc.Err = tr(r, key)
		a.renderSetup(w, r, tc, t, c, vm, http.StatusUnprocessableEntity)
		return
	}
	if _, err := a.store.AddCategoryPlayers(r.Context(), tc.Tally.ID, u.ID, c, entries); err != nil {
		a.setupErr(w, r, tc, t, c, err, vm)
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#pemain"), "tour_players_saved")
}

func (a *App) handleSaveCategoryPlayers(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	var edits []PlayerEdit
	for _, id := range r.PostForm["pid"] {
		lv := cleanTLevel(r.PostFormValue("level_" + id))
		if utf8.RuneCountInString(lv) > maxLevel {
			lv = string([]rune(lv)[:maxLevel])
		}
		edits = append(edits, PlayerEdit{ParticipantID: id, Level: lv, TeamID: r.PostFormValue("team_" + id), Remove: r.PostFormValue("remove_"+id) != ""})
	}
	if err := a.store.SaveCategoryPlayers(r.Context(), tc.Tally.ID, u.ID, c, edits); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#pemain"), "tour_players_saved")
}

func (a *App) handleTeamCount(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PostFormValue("teams"))
	if err != nil {
		n = -1
	}
	if err := a.store.SetTeamCount(r.Context(), tc.Tally.ID, u.ID, c, n); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#tim"), "tour_teams_saved")
}

func (a *App) handleSaveTeams(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	var edits []TeamEdit
	for _, id := range r.PostForm["tid"] {
		name := strings.Join(strings.Fields(r.PostFormValue("name_"+id)), " ")
		if utf8.RuneCountInString(name) > maxTeamName {
			tc.Err = tr(r, "tour.err_team_name")
			a.renderSetup(w, r, tc, t, c, setupVM{}, http.StatusUnprocessableEntity)
			return
		}
		pool, _ := strconv.Atoi(r.PostFormValue("pool_" + id))
		edits = append(edits, TeamEdit{ID: id, Name: name, Pool: pool, CaptainID: r.PostFormValue("captain_" + id)})
	}
	if err := a.store.SaveTeams(r.Context(), tc.Tally.ID, u.ID, c, edits); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#tim"), "tour_teams_saved")
}

func (a *App) handleDrawTeams(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	done, ok := a.claimSubmit(w, r, categoryPath(tc, t, c, "/undi"))
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	if _, err := a.store.DrawTeams(r.Context(), tc.Tally.ID, u.ID, c, newRand()); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	saved = true
	recordTournamentEvent(r.Context(), "drawn")
	http.Redirect(w, r, categoryPath(tc, t, c, "/undi"), http.StatusSeeOther)
}

func (a *App) handleSwapPlayers(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	if err := a.store.SwapPlayers(r.Context(), tc.Tally.ID, u.ID, c, r.PostFormValue("a"), r.PostFormValue("b")); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#tim"), "tour_swapped")
}

func (a *App) handleFixTeams(w http.ResponseWriter, r *http.Request) {
	tc, u, t, c, ok := a.setupAction(w, r)
	if !ok {
		return
	}
	fix := r.PostFormValue("fix") != "0"
	if err := a.store.FixTeams(r.Context(), tc.Tally.ID, u.ID, c, fix); err != nil {
		a.setupErr(w, r, tc, t, c, err, setupVM{})
		return
	}
	key := "tour_teams_fixed"
	if !fix {
		recordTournamentEvent(r.Context(), "unfixed")
		key = "tour_teams_unfixed"
	} else {
		recordTournamentEvent(r.Context(), "fixed")
	}
	redirectOK(w, r, categoryPath(tc, t, c, "/atur#tim"), key)
}

// ---- The live reveal (Undi) -------------------------------------------------

type revealVM struct {
	tallyCtx
	T     *Tournament
	C     *TCategory
	Teams []TTeam
	Steps []revealStep
	Back  string
}

// revealStep is one name the reveal shows: which team it lands in.
type revealStep struct {
	Order int
	Name  string
	Level string
	Team  int // index into Teams
}

// handleDrawReveal shows the last draw, one name at a time for a live
// stream. Admins see it before the teams are fixed; once fixed, anyone who
// can see the tally can replay it.
func (a *App) handleDrawReveal(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, tabTournaments)
	if !ok {
		return
	}
	t, ok := a.loadTournament(w, r, tc)
	if !ok {
		return
	}
	c, ok := a.loadCategory(w, r, t)
	if !ok {
		return
	}
	if c.DrawnAt == nil || (!c.Fixed() && !tc.IsAdmin()) {
		a.notFound(w, r)
		return
	}
	players, err := a.store.CategoryPlayers(r.Context(), c)
	if err != nil {
		internalError(w, "category players", err)
		return
	}
	teams, err := a.store.CategoryTeams(r.Context(), c, players)
	if err != nil {
		internalError(w, "category teams", err)
		return
	}
	labelTeams(r, teams)
	vm := revealVM{tallyCtx: tc, T: t, C: c, Teams: teams, Back: withQuery(tournamentPath(tc, t, ""), "k="+c.ID)}
	if tc.IsAdmin() {
		vm.Back = categoryPath(tc, t, c, "/atur")
	}
	idx := map[string]int{}
	for i, tm := range teams {
		idx[tm.ID] = i
	}
	for _, p := range players {
		if i, ok := idx[p.TeamID]; ok && p.DrawOrder > 0 {
			vm.Steps = append(vm.Steps, revealStep{Order: p.DrawOrder, Name: p.Name, Level: p.Level, Team: i})
		}
	}
	sortSteps(vm.Steps)
	a.render(w, r, "turnamen_undi", vm)
}

func sortSteps(s []revealStep) {
	slices.SortFunc(s, func(a, b revealStep) int { return a.Order - b.Order })
}

// labelTeams fills each team's Display name: its own, its players' for a
// pair, else "Tim 3".
func labelTeams(r *http.Request, teams []TTeam) {
	for i := range teams {
		teams[i].Display = teams[i].Label(tr(r, "tour.team_n", i+1))
	}
}
