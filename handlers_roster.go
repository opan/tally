package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

// RFC-006 PR 2 on Pemain: search and filters, editing many players at once,
// and importing the member list from Excel.

// playerFilter is the search on Pemain, read from ?q=&level=&gender=&status=.
// noLevel ("-") picks players with that field not set.
type playerFilter struct {
	Q, Level, Gender, Status string
}

func readPlayerFilter(r *http.Request) playerFilter {
	q := r.URL.Query()
	f := playerFilter{Q: normName(q.Get("q")), Level: cleanLevel(q.Get("level")), Gender: q.Get("gender"), Status: q.Get("status")}
	if tooLong(f.Q, maxPlayerNameLen) {
		f.Q = ""
	}
	if tooLong(f.Level, maxLevelLen) {
		f.Level = ""
	}
	if f.Gender != noLevel && !validGender(f.Gender) {
		f.Gender = ""
	}
	if f.Status != noLevel && !validMembership(f.Status) {
		f.Status = ""
	}
	return f
}

func (f playerFilter) On() bool { return f != playerFilter{} }

// Query is the filter as "?q=…" for links and form actions, or "".
func (f playerFilter) Query() string {
	v := url.Values{}
	for k, s := range map[string]string{"q": f.Q, "level": f.Level, "gender": f.Gender, "status": f.Status} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

func (f playerFilter) match(p Participant) bool {
	is := func(want, got string) bool {
		return want == "" || (want == noLevel && got == "") || want == got
	}
	return is(f.Level, p.Level) && is(f.Gender, p.Gender) && is(f.Status, p.Membership) &&
		(f.Q == "" || strings.Contains(strings.ToLower(p.Name), strings.ToLower(f.Q)))
}

// playersBack is Pemain with the filter the request came from.
func playersBack(tc tallyCtx, r *http.Request) string {
	return tallyPath(tc.Tally, "/players") + readPlayerFilter(r).Query()
}

// bulkChoice reads a bulk bar picker: "" keeps each player's value, noLevel
// clears it.
func bulkChoice(v string) *string {
	switch v {
	case "":
		return nil
	case noLevel:
		v = ""
	}
	return &v
}

func (a *App) handleBulkPlayers(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ids, lvl, st := r.PostForm["id"], r.PostFormValue("level"), r.PostFormValue("membership")
	change := ProfileChange{Level: bulkChoice(lvl), Membership: bulkChoice(st)}
	vm := playersVM{tallyCtx: tc, Selected: map[string]bool{}, FBulkLevel: lvl, FBulkStatus: st}
	for _, id := range ids {
		vm.Selected[id] = true
	}
	fail := func(key string, args ...any) {
		vm.Err = tr(r, key, args...)
		a.renderPlayers(w, r, vm, http.StatusUnprocessableEntity)
	}
	switch {
	case len(ids) == 0:
		fail("err.bulk_none")
		return
	case len(ids) > maxRosterBatch:
		fail("err.bulk_too_many", maxRosterBatch)
		return
	case change.empty():
		fail("err.bulk_nothing")
		return
	}
	n, err := a.store.BulkSetProfile(r.Context(), tc.Tally.ID, u.ID, ids, change)
	switch {
	case errors.Is(err, ErrBadProfile), errors.Is(err, ErrUnknownLevel):
		fail("err.profile")
	case err != nil:
		internalError(w, "bulk profile", err)
	default:
		redirectOK(w, r, withQuery(playersBack(tc, r), "n="+strconv.Itoa(n)), "players_saved")
	}
}

// --- Import (RFC-006 §5.3) ---

// rosterPayload is what the preview hands to confirm.
type rosterPayload struct {
	File string
	Rows []RosterRow
}

// rosterDiff is a changed player in the preview, with each field that
// changes as "Level: B → A".
type rosterDiff struct {
	Name    string
	Changes []string
}

type rosterImportVM struct {
	tallyCtx
	Preview bool
	File    string
	Levels  []string
	Columns []string
	New     []Participant
	Changed []rosterDiff
	Same    int
	Skipped []string
	Payload string
}

func (a *App) renderRosterImport(w http.ResponseWriter, r *http.Request, vm rosterImportVM, status int) {
	if vm.Levels == nil {
		levels, err := a.store.TallyLevels(r.Context(), vm.Tally.ID)
		if err != nil {
			internalError(w, "tally levels", err)
			return
		}
		vm.Levels = levels
	}
	a.renderStatus(w, r, "players_import", vm, status)
}

func (a *App) handleRosterImportForm(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	a.renderRosterImport(w, r, rosterImportVM{tallyCtx: tc}, http.StatusOK)
}

// handleRosterSample downloads a member list to start from: the header row
// in the page's language and three made-up players using the tally's levels.
func (a *App) handleRosterSample(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	levels, err := a.store.TallyLevels(r.Context(), tc.Tally.ID)
	if err != nil {
		internalError(w, "load levels", err)
		return
	}
	level := func(i int) string {
		if len(levels) == 0 {
			return ""
		}
		return levels[min(i, len(levels)-1)]
	}
	m, f := tr(r, "gender.m_short"), tr(r, "gender.f_short")
	member, guest := tr(r, "membership.member"), tr(r, "membership.guest")
	data, err := writeXLSX(tr(r, "tab.players"), [][]string{
		{tr(r, "roster.col.name"), tr(r, "roster.col.level"), tr(r, "roster.col.gender"), tr(r, "roster.col.status")},
		{"Jacque Oui", level(0), m, member},
		{"Tante Smash", level(1), f, member},
		{"Si Lob", "", m, guest},
	})
	if err != nil {
		internalError(w, "roster sample", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	h.Set("Content-Disposition", `attachment; filename="`+tc.Tally.Slug+"-"+tr(r, "roster.sample_file")+`.xlsx"`)
	_, _ = w.Write(data)
}

// handleRosterImportPreview reads the uploaded member list and shows what the
// import will add and change.
func (a *App) handleRosterImportPreview(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	vm := rosterImportVM{tallyCtx: tc}
	fail := func(key string, args ...any) {
		vm.Err = tr(r, key, args...)
		a.renderRosterImport(w, r, vm, http.StatusUnprocessableEntity)
	}
	limitBody(w, r, maxSheetBytes+maxFormBytes)
	if err := r.ParseMultipartForm(maxSheetBytes + maxFormBytes); err != nil {
		fail("import.err.too_big", maxSheetBytes>>20)
		return
	}
	f, hdr, err := r.FormFile("sheet")
	if err != nil {
		fail("import.err.no_file")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSheetBytes+1))
	if err != nil || len(data) > maxSheetBytes {
		fail("import.err.too_big", maxSheetBytes>>20)
		return
	}
	g, err := readFirstSheet(data)
	if err != nil {
		fail("import.err.not_xlsx")
		return
	}
	levels, err := a.store.TallyLevels(r.Context(), tc.Tally.ID)
	if err != nil {
		internalError(w, "tally levels", err)
		return
	}
	vm.Levels = levels
	parsed := parseRosterSheet(g, levels)
	switch parsed.Err {
	case "":
	case "too_many":
		fail("roster.err.too_many", maxRosterBatch)
		return
	default:
		fail("roster.err." + parsed.Err)
		return
	}
	plan, err := a.store.PlanRoster(r.Context(), tc.Tally.ID, parsed.Rows)
	if err != nil {
		internalError(w, "plan roster", err)
		return
	}
	vm.Preview, vm.File, vm.Columns = true, filepath.Base(hdr.Filename), parsed.Columns
	for _, s := range parsed.Skipped {
		row := tr(r, "roster.skip.row", s.Row, s.Name)
		if s.Name == "" {
			row = tr(r, "roster.skip.row_blank", s.Row)
		}
		vm.Skipped = append(vm.Skipped, row+tr(r, "roster.skip."+s.Key, s.Args...))
	}
	vm.fill(r, plan)
	b, err := json.Marshal(rosterPayload{File: vm.File, Rows: parsed.Rows})
	if err != nil {
		internalError(w, "roster payload", err)
		return
	}
	vm.Payload = string(b)
	a.renderRosterImport(w, r, vm, http.StatusOK)
}

// fill turns a plan into what the preview lists.
func (vm *rosterImportVM) fill(r *http.Request, plan rosterPlan) {
	for _, it := range plan.New {
		vm.New = append(vm.New, Participant{Name: it.Name, Active: true, Profile: it.After})
	}
	show := func(field, v string) string {
		switch {
		case v == "":
			return tr(r, "profile.unset")
		case field == "level":
			return v
		case field == "gender":
			return tr(r, "gender."+v)
		default:
			return tr(r, "membership."+v)
		}
	}
	for _, it := range plan.Changed {
		d := rosterDiff{Name: it.Name}
		for _, f := range []struct{ field, label, from, to string }{
			{"level", "profile.level", it.Before.Level, it.After.Level},
			{"gender", "profile.gender", it.Before.Gender, it.After.Gender},
			{"status", "profile.status", it.Before.Membership, it.After.Membership},
		} {
			if f.from != f.to {
				d.Changes = append(d.Changes, tr(r, "roster.change", tr(r, f.label), show(f.field, f.from), show(f.field, f.to)))
			}
		}
		vm.Changed = append(vm.Changed, d)
	}
	vm.Same = plan.Same
}

// handleRosterImportConfirm writes the previewed member list.
func (a *App) handleRosterImportConfirm(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	limitBody(w, r, maxPayloadBytes)
	back := tallyPath(tc.Tally, "/players")
	done, ok := a.claimSubmit(w, r, back+"?ok=players_imported")
	if !ok {
		return
	}
	saved := false
	defer done(&saved)

	var pl rosterPayload
	if err := json.Unmarshal([]byte(r.FormValue("payload")), &pl); err != nil || !checkRosterRows(pl.Rows) {
		http.Error(w, "bad import data; upload the sheet again", http.StatusBadRequest)
		return
	}
	plan, err := a.store.ImportRoster(r.Context(), tc.Tally.ID, u.ID, pl.Rows, filepath.Base(pl.File))
	switch {
	case errors.Is(err, ErrUnknownLevel), errors.Is(err, ErrBadProfile):
		vm := rosterImportVM{tallyCtx: tc}
		vm.Err = tr(r, "roster.err.changed")
		a.renderRosterImport(w, r, vm, http.StatusConflict)
		return
	case errors.Is(err, ErrNameTaken):
		vm := rosterImportVM{tallyCtx: tc}
		vm.Err = tr(r, "err.score_retry")
		a.renderRosterImport(w, r, vm, http.StatusConflict)
		return
	case err != nil:
		internalError(w, "import roster", err)
		return
	}
	saved = true
	recordPlayersAdded(r.Context(), len(plan.New))
	redirectOK(w, r, withQuery(back, "n="+strconv.Itoa(len(plan.New)+len(plan.Changed))), "players_imported")
}
