package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Voting on a season (RFC-010): admins make polls, players with a linked
// account vote once each.

const pollTimeLayout = "2006-01-02T15:04" // <input type="datetime-local">, in WIB

// Nominee scopes on the poll form: everyone who played in the season, all
// of them but the picked players, or only the picked players. Clubs with
// hundreds of players only type the few names that differ.
const (
	scopeAll     = "all"
	scopeExclude = "exclude"
	scopeInclude = "include"
)

// pollForm is the poll form as typed, so a failed save shows it again.
// Picked players come as ids from the picker's chips, or as names typed
// into its box (comma or line separated), which is how the form works
// without JavaScript.
type pollForm struct {
	Title, Desc, ClosesAt string
	Live, Public          bool
	Scope                 string
	Picks                 []string // nominee picks, for exclude or include
	PickText              string
	Blocked               []string
	BlockedText           string
}

func readPollForm(r *http.Request) pollForm {
	_ = r.ParseForm() // callers have limited the body; a bad form reads as empty
	f := pollForm{
		Title:       strings.TrimSpace(r.PostFormValue("title")),
		Desc:        strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("description"), "\r\n", "\n")),
		ClosesAt:    strings.TrimSpace(r.PostFormValue("closes_at")),
		Live:        r.PostFormValue("live_results") == "1",
		Public:      r.PostFormValue("public_votes") == "1",
		Scope:       r.PostFormValue("scope"),
		Picks:       r.PostForm["pick"],
		PickText:    strings.TrimSpace(r.PostFormValue("pick_names")),
		Blocked:     r.PostForm["blocked"],
		BlockedText: strings.TrimSpace(r.PostFormValue("blocked_names")),
	}
	if f.Scope != scopeExclude && f.Scope != scopeInclude {
		f.Scope = scopeAll
	}
	return f
}

// parseCloses reads a closing time typed in WIB; "" is no closing time.
func parseCloses(s string) (*time.Time, bool) {
	if s == "" {
		return nil, true
	}
	t, err := time.ParseInLocation(pollTimeLayout, s, jakarta)
	if err != nil {
		return nil, false
	}
	return &t, true
}

// pollChoices are the players the form's pickers offer.
type pollChoices struct {
	Season  []Participant   // nominees to pick from: the season's players, plus current nominees
	Players []Participant   // voters to block: active players, plus those blocked now
	Voted   map[string]bool // nominees with votes, who must stay nominees
}

func (a *App) loadPollChoices(ctx context.Context, tallyID, periodID string, d *PollDetail) (pollChoices, error) {
	c := pollChoices{Voted: map[string]bool{}}
	var err error
	if c.Season, err = a.store.SeasonPlayers(ctx, periodID); err != nil {
		return c, err
	}
	blocked := map[string]bool{}
	if d != nil {
		have := map[string]bool{}
		for _, p := range c.Season {
			have[p.ID] = true
		}
		for _, n := range d.Nominees {
			if !have[n.ID] { // no longer counts as a season player, but stays pickable
				c.Season = append(c.Season, Participant{ID: n.ID, Name: n.Name})
			}
			if n.Votes > 0 {
				c.Voted[n.ID] = true
			}
		}
		for _, b := range d.Blocked {
			blocked[b.ID] = true
		}
	}
	all, err := a.store.ListParticipants(ctx, tallyID)
	if err != nil {
		return c, err
	}
	for _, p := range all {
		if p.Active || blocked[p.ID] {
			c.Players = append(c.Players, p)
		}
	}
	return c, nil
}

// matchPicks resolves picked ids and typed names against from, in the order
// given and without repeats. Names it can't find come back in unknown.
func matchPicks(ids []string, text string, from []Participant) (out, unknown []string) {
	byID, byName := map[string]bool{}, map[string]string{}
	for _, p := range from {
		byID[p.ID] = true
		byName[strings.ToLower(p.Name)] = p.ID
	}
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range ids {
		if byID[id] {
			add(id)
		}
	}
	for _, n := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if n = normName(n); n == "" {
			continue
		}
		if id, ok := byName[strings.ToLower(n)]; ok {
			add(id)
		} else {
			unknown = append(unknown, n)
		}
	}
	return out, unknown
}

// parse checks the form and works out the nominees from the scope. It
// keeps the resolved picks in f, and any names it couldn't find in the
// text boxes, so the form shows them again.
func (f *pollForm) parse(r *http.Request, c pollChoices) (PollInput, string) {
	in := PollInput{Title: f.Title, Description: f.Desc, LiveResults: f.Live, PublicVotes: f.Public}
	picks, unknown := matchPicks(f.Picks, f.PickText, c.Season)
	blocked, unknownB := matchPicks(f.Blocked, f.BlockedText, c.Players)
	f.Picks, f.PickText, f.Blocked, f.BlockedText = picks, strings.Join(unknown, ", "), blocked, strings.Join(unknownB, ", ")
	switch {
	case f.Title == "":
		return in, tr(r, "err.poll_title")
	case tooLong(f.Title, maxPollTitleLen):
		return in, tr(r, "err.poll_title_long", maxPollTitleLen)
	case tooLong(f.Desc, maxPollDescLen):
		return in, tr(r, "err.poll_desc_long", maxPollDescLen)
	case len(unknown) > 0:
		return in, tr(r, "err.poll_unknown_nominee", strings.Join(unknown, ", "))
	case len(unknownB) > 0:
		return in, tr(r, "err.poll_unknown_voter", strings.Join(unknownB, ", "))
	case f.Scope != scopeAll && len(picks) == 0:
		return in, tr(r, "err.poll_pick_none")
	}
	t, ok := parseCloses(f.ClosesAt)
	if !ok {
		return in, tr(r, "err.poll_closes")
	}
	in.ClosesAt = t
	picked := map[string]bool{}
	for _, id := range picks {
		picked[id] = true
	}
	var dropped []string // nominees with votes the scope would leave out
	for _, p := range c.Season {
		var keep bool
		switch f.Scope {
		case scopeAll:
			keep = true
		case scopeExclude:
			keep = !picked[p.ID]
		case scopeInclude:
			keep = picked[p.ID]
		}
		if keep {
			in.Nominees = append(in.Nominees, p.ID)
		} else if c.Voted[p.ID] {
			dropped = append(dropped, p.Name)
		}
	}
	if len(dropped) > 0 {
		return in, tr(r, "err.poll_nominee_voted_names", strings.Join(dropped, ", "))
	}
	in.Blocked = blocked
	return in, ""
}

// pollFormFrom fills the form from a saved poll, choosing the scope that
// needs the fewest names: all, the season minus a few, or a short list.
func pollFormFrom(p *Poll, nominees []PollNominee, blocked []Participant, season []Participant) pollForm {
	f := pollForm{Title: p.Title, Desc: p.Description, Live: p.LiveResults, Public: p.PublicVotes, Scope: scopeAll}
	if p.ClosesAt != nil {
		f.ClosesAt = p.ClosesAt.In(jakarta).Format(pollTimeLayout)
	}
	nom := map[string]bool{}
	for _, n := range nominees {
		nom[n.ID] = true
	}
	inSeason, extra := map[string]bool{}, false
	var excluded []string
	for _, s := range season {
		inSeason[s.ID] = true
		if !nom[s.ID] {
			excluded = append(excluded, s.ID)
		}
	}
	for _, n := range nominees {
		if !inSeason[n.ID] {
			extra = true
		}
	}
	switch {
	case !extra && len(excluded) == 0:
	case !extra && len(excluded) < len(nominees):
		f.Scope, f.Picks = scopeExclude, excluded
	default:
		f.Scope = scopeInclude
		for _, n := range nominees {
			f.Picks = append(f.Picks, n.ID)
		}
	}
	for _, b := range blocked {
		f.Blocked = append(f.Blocked, b.ID)
	}
	return f
}

// pollErr maps the store's poll errors to a message, or "" for others.
func pollErr(r *http.Request, err error) string {
	switch {
	case errors.Is(err, ErrFewNominees):
		return tr(r, "err.poll_nominees")
	case errors.Is(err, ErrBadNominee):
		return tr(r, "err.poll_people")
	case errors.Is(err, ErrNomineeVoted):
		return tr(r, "err.poll_nominee_voted")
	case errors.Is(err, ErrPollClosesPast):
		return tr(r, "err.poll_closes_past")
	case errors.Is(err, ErrArchived):
		return tr(r, "err.poll_archived")
	}
	return ""
}

type pollFormVM struct {
	tallyCtx
	pollChoices
	Period *Period
	Poll   *Poll // nil while creating
	Form   pollForm
}

// pickedFrom is the players with the given ids, in that order.
func pickedFrom(ids []string, from []Participant) []Participant {
	byID := map[string]Participant{}
	for _, p := range from {
		byID[p.ID] = p
	}
	var out []Participant
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
		}
	}
	return out
}

// PickList and BlockList are the chips the pickers start with.
func (v pollFormVM) PickList() []Participant  { return pickedFrom(v.Form.Picks, v.Season) }
func (v pollFormVM) BlockList() []Participant { return pickedFrom(v.Form.Blocked, v.Players) }

// VotedNames are the nominees who must stay, for the form's note.
func (v pollFormVM) VotedNames() []string {
	var out []string
	for _, p := range v.Season {
		if v.Voted[p.ID] {
			out = append(out, p.Name)
		}
	}
	return out
}

func (a *App) handleNewPollForm(w http.ResponseWriter, r *http.Request) {
	tc, _, p, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	c, err := a.loadPollChoices(r.Context(), tc.Tally.ID, p.ID, nil)
	if err != nil {
		internalError(w, "poll choices", err)
		return
	}
	a.renderStatus(w, r, "poll_edit", pollFormVM{tallyCtx: tc, pollChoices: c, Period: p, Form: pollForm{Scope: scopeAll}}, http.StatusOK)
}

func (a *App) handleCreatePoll(w http.ResponseWriter, r *http.Request) {
	tc, u, p, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	done, ok := a.claimSubmit(w, r, tallyPath(tc.Tally, "/periods/"+p.ID))
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	c, err := a.loadPollChoices(r.Context(), tc.Tally.ID, p.ID, nil)
	if err != nil {
		internalError(w, "poll choices", err)
		return
	}
	f := readPollForm(r)
	in, msg := f.parse(r, c)
	var id string
	if msg == "" {
		id, err = a.store.CreatePoll(r.Context(), tc.Tally.ID, u.ID, p.ID, in)
		msg = pollErr(r, err)
	}
	if msg != "" {
		tc.Err = msg
		a.renderStatus(w, r, "poll_edit", pollFormVM{tallyCtx: tc, pollChoices: c, Period: p, Form: f}, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "create poll", err)
		return
	}
	saved = true
	recordPollEvent(r.Context(), "created")
	if r.PostFormValue("then") == "open" {
		a.openSaved(w, r, tc, u, id)
		return
	}
	redirectOK(w, r, tallyPath(tc.Tally, "/polls/"+id), "poll_created")
}

// openSaved opens a draft right after the form saved it ("Simpan & buka voting").
// If opening fails the poll stays a draft and its page says why.
func (a *App) openSaved(w http.ResponseWriter, r *http.Request, tc tallyCtx, u *User, pollID string) {
	ctx := r.Context()
	err := a.store.SetPollStatus(ctx, tc.Tally.ID, u.ID, pollID, "open", nil)
	if err == nil {
		recordPollEvent(ctx, "opened")
		redirectOK(w, r, tallyPath(tc.Tally, "/polls/"+pollID), "poll_opened")
		return
	}
	msg := pollErr(r, err)
	if msg == "" {
		internalError(w, "open poll", err)
		return
	}
	d, derr := a.store.PollDetail(ctx, tc.Tally.ID, pollID)
	if derr != nil {
		internalError(w, "load poll", derr)
		return
	}
	a.renderPoll(w, r, tc, d, msg, http.StatusUnprocessableEntity)
}

// loadPoll is loadTally plus the poll in the URL, with closed-by-time polls
// settled first. Drafts are 404 to everyone but admins.
func (a *App) loadPoll(w http.ResponseWriter, r *http.Request, tc tallyCtx) (*PollDetail, bool) {
	ctx := r.Context()
	if n, err := a.store.SettlePolls(ctx, tc.Tally.ID); err != nil {
		internalError(w, "settle polls", err)
		return nil, false
	} else if n > 0 {
		recordPollEvent(ctx, "closed_auto", n)
	}
	d, err := a.store.PollDetail(ctx, tc.Tally.ID, r.PathValue("pid"))
	if isNotFound(err) || (err == nil && d.Poll.Draft() && !tc.IsAdmin()) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		internalError(w, "load poll", err)
		return nil, false
	}
	return d, true
}

// adminPoll is loadPoll for admins' pages.
func (a *App) adminPoll(w http.ResponseWriter, r *http.Request) (tallyCtx, *User, *PollDetail, bool) {
	tc, u, ok := a.adminTally(w, r, "periods")
	if !ok {
		return tc, nil, nil, false
	}
	d, ok := a.loadPoll(w, r, tc)
	if !ok {
		return tc, nil, nil, false
	}
	tc.boardOf(d.Period)
	return tc, u, d, true
}

func (a *App) handleEditPollForm(w http.ResponseWriter, r *http.Request) {
	tc, _, d, ok := a.adminPoll(w, r)
	if !ok {
		return
	}
	c, err := a.loadPollChoices(r.Context(), tc.Tally.ID, d.Period.ID, d)
	if err != nil {
		internalError(w, "poll choices", err)
		return
	}
	season, err := a.store.SeasonPlayers(r.Context(), d.Period.ID)
	if err != nil {
		internalError(w, "season players", err)
		return
	}
	f := pollFormFrom(d.Poll, d.Nominees, d.Blocked, season)
	a.renderStatus(w, r, "poll_edit", pollFormVM{tallyCtx: tc, pollChoices: c, Period: d.Period, Poll: d.Poll, Form: f}, http.StatusOK)
}

func (a *App) handleEditPoll(w http.ResponseWriter, r *http.Request) {
	tc, u, d, ok := a.adminPoll(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	c, err := a.loadPollChoices(r.Context(), tc.Tally.ID, d.Period.ID, d)
	if err != nil {
		internalError(w, "poll choices", err)
		return
	}
	f := readPollForm(r)
	in, msg := f.parse(r, c)
	var removed int
	if msg == "" {
		removed, err = a.store.UpdatePoll(r.Context(), tc.Tally.ID, u.ID, d.Poll.ID, in)
		msg = pollErr(r, err)
	}
	if msg != "" {
		tc.Err = msg
		a.renderStatus(w, r, "poll_edit", pollFormVM{tallyCtx: tc, pollChoices: c, Period: d.Period, Poll: d.Poll, Form: f}, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "update poll", err)
		return
	}
	if d.Poll.Draft() && r.PostFormValue("then") == "open" {
		a.openSaved(w, r, tc, u, d.Poll.ID)
		return
	}
	redirectOK(w, r, withQuery(tallyPath(tc.Tally, "/polls/"+d.Poll.ID), "n="+strconv.Itoa(removed)), "poll_saved")
}

// handlePollStatus opens, closes or reopens a poll (action=open|close|reopen).
func (a *App) handlePollStatus(w http.ResponseWriter, r *http.Request) {
	tc, u, d, ok := a.adminPoll(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	action := r.PostFormValue("action")
	back := tallyPath(tc.Tally, "/polls/"+d.Poll.ID)
	var closes *time.Time
	if action == "reopen" {
		if closes, ok = parseCloses(strings.TrimSpace(r.PostFormValue("closes_at"))); !ok {
			a.renderPoll(w, r, tc, d, tr(r, "err.poll_closes"), http.StatusUnprocessableEntity)
			return
		}
	}
	err := a.store.SetPollStatus(r.Context(), tc.Tally.ID, u.ID, d.Poll.ID, action, closes)
	if errors.Is(err, ErrPollState) { // a second tap, or a poll that closed by itself meanwhile
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if msg := pollErr(r, err); msg != "" {
		a.renderPoll(w, r, tc, d, msg, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "poll status", err)
		return
	}
	event := map[string]string{"open": "opened", "close": "closed", "reopen": "reopened"}[action]
	recordPollEvent(r.Context(), event)
	redirectOK(w, r, back, "poll_"+event)
}

func (a *App) handleDeletePoll(w http.ResponseWriter, r *http.Request) {
	tc, u, d, ok := a.adminPoll(w, r)
	if !ok {
		return
	}
	if err := a.store.DeletePoll(r.Context(), tc.Tally.ID, u.ID, d.Poll.ID); err != nil && !isNotFound(err) {
		internalError(w, "delete poll", err)
		return
	}
	recordPollEvent(r.Context(), "deleted")
	redirectOK(w, r, tallyPath(tc.Tally, "/periods/"+d.Period.ID), "poll_deleted")
}

// pollVM is the poll page. What a viewer sees follows RFC-010 §4.5.
type pollVM struct {
	tallyCtx
	*PollDetail
	Choices   []PollNominee // the nominees by name, for the vote form: their order mustn't hint at the count
	MyVote    string        // the nominee the viewer's player picked
	Cant      string        // why the viewer can't vote: login, link, blocked; "" = can
	ShowCount bool
	ShowVotes bool
	Winners   []string
	WinVotes  int
	Total     int
	NoVotes   int // nominees without a vote, left out of the count
	ShareURL  string
	SeasonURL string
	QueueAt   int    // this poll's place among the open polls the viewer may vote in (1-based)
	QueueLen  int    // how many there are; the page shows "Voting 2 dari 3" when it's more than one
	Skip      string // the next of them the viewer hasn't voted in, for Lewati
}

func (a *App) renderPoll(w http.ResponseWriter, r *http.Request, tc tallyCtx, d *PollDetail, errMsg string, status int) {
	ctx := r.Context()
	tc.boardOf(d.Period)
	tc.Err = errMsg
	vm := pollVM{tallyCtx: tc, PollDetail: d, Total: len(d.Votes)}
	vm.Choices = append([]PollNominee(nil), d.Nominees...)
	sort.Slice(vm.Choices, func(i, j int) bool {
		return strings.ToLower(vm.Choices[i].Name) < strings.ToLower(vm.Choices[j].Name)
	})
	switch {
	case currentUser(r) == nil:
		vm.Cant = "login"
	case tc.MeID == "":
		vm.Cant = "link"
	default:
		can, err := a.store.CanVote(ctx, d.Poll.ID, tc.MeID)
		if err != nil {
			internalError(w, "can vote", err)
			return
		}
		if !can {
			vm.Cant = "blocked"
		}
		if vm.MyVote, err = a.store.MyVote(ctx, d.Poll.ID, tc.MeID); err != nil {
			internalError(w, "my vote", err)
			return
		}
		if can && d.Poll.Open() {
			queue, err := a.store.VoteQueue(ctx, tc.Tally.ID, tc.MeID)
			if err != nil {
				internalError(w, "vote queue", err)
				return
			}
			for i, q := range queue {
				if q.ID == d.Poll.ID {
					vm.QueueAt, vm.QueueLen = i+1, len(queue)
				}
			}
			vm.Skip = nextUnvoted(queue, d.Poll.ID)
		}
	}
	vm.ShowCount = tc.IsAdmin() || d.Poll.Closed() || (d.Poll.Open() && d.Poll.LiveResults)
	// Public votes follow the count, so they never give away a hidden result.
	vm.ShowVotes = tc.IsAdmin() || (d.Poll.PublicVotes && vm.ShowCount)
	if d.Poll.Closed() {
		vm.Winners, vm.WinVotes = winners(d.Nominees)
	}
	for _, n := range d.Nominees {
		if n.Votes == 0 {
			vm.NoVotes++
		}
	}
	if d.Poll.Open() { // the share box only shows while voting is open
		vm.ShareURL = a.shareURL(r, tc, tallyPath(tc.Tally, "/polls/"+d.Poll.ID))
	}
	vm.SeasonURL = tallyPath(tc.Tally, "?season="+d.Period.ID)
	if tc.IsAdmin() {
		vm.SeasonURL = tallyPath(tc.Tally, "/periods/"+d.Period.ID)
	}
	a.renderStatus(w, r, "poll", vm, status)
}

func (a *App) handlePoll(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, "overview")
	if !ok {
		return
	}
	d, ok := a.loadPoll(w, r, tc)
	if !ok {
		return
	}
	a.renderPoll(w, r, tc, d, "", http.StatusOK)
}

// handleVote casts or changes the viewer's vote.
func (a *App) handleVote(w http.ResponseWriter, r *http.Request) {
	u := a.requireUser(w, r)
	if u == nil {
		return
	}
	tc, ok := a.loadTally(w, r, "overview")
	if !ok {
		return
	}
	d, ok := a.loadPoll(w, r, tc)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	nominee := r.PostFormValue("nominee")
	if nominee == "" {
		a.renderPoll(w, r, tc, d, tr(r, "err.vote_pick"), http.StatusUnprocessableEntity)
		return
	}
	changed, err := a.store.CastVote(r.Context(), tc.Tally.ID, d.Poll.ID, u.ID, nominee)
	var msg string
	switch {
	case errors.Is(err, ErrPollClosed):
		msg = tr(r, "err.vote_closed")
	case errors.Is(err, ErrNotVoter):
		msg = tr(r, "err.vote_cant")
	case errors.Is(err, ErrBadNominee):
		msg = tr(r, "err.vote_pick")
	case err != nil:
		internalError(w, "cast vote", err)
		return
	}
	if msg != "" {
		if d, ok = a.loadPoll(w, r, tc); ok {
			a.renderPoll(w, r, tc, d, msg, http.StatusConflict)
		}
		return
	}
	recordPollVote(r.Context(), map[bool]string{false: "cast", true: "changed"}[changed])
	here := tallyPath(tc.Tally, "/polls/"+d.Poll.ID)
	if changed {
		redirectOK(w, r, here, "vote_changed")
		return
	}
	// A first vote goes on to the next poll the player hasn't filled, so
	// several awards feel like one ballot.
	queue, err := a.store.VoteQueue(r.Context(), tc.Tally.ID, tc.MeID)
	if err != nil {
		internalError(w, "vote queue", err)
		return
	}
	switch next := nextUnvoted(queue, d.Poll.ID); {
	case next != "":
		redirectOK(w, r, tallyPath(tc.Tally, "/polls/"+next), "vote_next")
	case len(queue) > 1:
		redirectOK(w, r, here, "vote_all_done")
	default:
		redirectOK(w, r, here, "vote_saved")
	}
}

// seasonPolls is a season's polls for its card on the board and the season
// page, after storing any that closed by time.
func (a *App) seasonPolls(r *http.Request, tc tallyCtx, periodID string) ([]PollSummary, error) {
	ctx := r.Context()
	n, err := a.store.SettlePolls(ctx, tc.Tally.ID)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		recordPollEvent(ctx, "closed_auto", n)
	}
	return a.store.SeasonPolls(ctx, tc.Tally.ID, periodID, tc.IsAdmin(), tc.MeID)
}
